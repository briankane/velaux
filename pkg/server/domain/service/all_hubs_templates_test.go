/*
Copyright 2026 The KubeVela Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package service

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// templatesHubServer is a fake hub serving its templates as JSON to its own
// key, saying so in its system info when serves is set; status other than
// 200 answers so.
type templatesHubServer struct {
	*httptest.Server
	mu     sync.Mutex
	asked  *http.Request
	status atomic.Int32
}

const euTemplates = `[{"apiVersion":"scaffolder.backstage.io/v1beta3","kind":"Template","metadata":{"name":"eu.kubevela-webservice"},"spec":{"type":"service","owner":"group:default/kubevela"}}]`

func newTemplatesHubServer(t *testing.T, serves bool) *templatesHubServer {
	t.Helper()
	h := &templatesHubServer{}
	h.status.Store(http.StatusOK)
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Get("Authorization") != "Bearer "+euKey:
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/api/v1/system_info":
			if serves {
				_, _ = w.Write([]byte(`{"features":{"backstageCatalog":true,"backstageTemplates":true}}`))
			} else {
				_, _ = w.Write([]byte(`{"features":{"backstageCatalog":true}}`))
			}
		case r.URL.Path != hubTemplatesPath || r.Header.Get("Accept") != "application/json":
			w.WriteHeader(http.StatusNotFound)
		default:
			h.mu.Lock()
			h.asked = r.Clone(context.Background())
			h.mu.Unlock()
			switch h.status.Load() {
			case http.StatusOK:
				_, _ = w.Write([]byte(euTemplates))
			case http.StatusTooManyRequests:
				w.Header().Set("Retry-After", "30")
				w.WriteHeader(http.StatusTooManyRequests)
			case http.StatusForbidden:
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"BusinessCode":403,"Message":"reading templates needs definition schemas: grant schema-reader"}`))
			case keyRefused:
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte(`{"BusinessCode":26016,"Message":"none of this key's permission sets allows that"}`))
			default:
				w.WriteHeader(int(h.status.Load()))
			}
		}
	}))
	t.Cleanup(h.Close)
	return h
}

// keyRefused is the hub refusing the caller's key, as its route check does
// for a key with no set that may list definitions.
const keyRefused = 1403

func templatesPortal(t *testing.T) (*allHubsServiceImpl, *hubServiceImpl, *templatesHubServer) {
	t.Helper()
	hubSvc, _ := hubs(t)
	svc := &allHubsServiceImpl{HubService: hubSvc, cache: newHubReadCache()}
	eu := newTemplatesHubServer(t, true)
	_, err := hubSvc.CreateHub(context.Background(), apisv1.CreateHubRequest{Name: "eu", URL: eu.URL, Key: euKey, Labels: map[string]string{"region": "eu"}})
	require.NoError(t, err)
	return svc, hubSvc, eu
}

func TestAPortalsTemplatesIndexListsTheHubsServingThem(t *testing.T) {
	ctx := context.Background()
	svc, hubSvc, _ := templatesPortal(t)
	older := newTemplatesHubServer(t, false)
	for name, url := range map[string]string{"older": older.URL, "down": "http://127.0.0.1:1"} {
		_, err := hubSvc.CreateHub(ctx, apisv1.CreateHubRequest{Name: name, URL: url, Key: euKey, Labels: map[string]string{"region": name}})
		require.NoError(t, err)
	}
	hubs, err := svc.TemplateHubs(ctx, "backstage")
	require.NoError(t, err)
	assert.Equal(t, []string{"down", "eu", "older"}, hubs, "before any health check, every hub")

	hubSvc.CheckHubs(ctx)
	hubs, err = svc.TemplateHubs(ctx, "backstage")
	require.NoError(t, err)
	assert.Equal(t, []string{"down", "eu"}, hubs, "a hub seen without templates is left out; one down stays in")
	catalog, err := svc.CatalogHubs(ctx, "backstage")
	require.NoError(t, err)
	assert.Equal(t, []string{"down", "eu", "older"}, catalog, "its catalog is still read")
}

func TestAPortalServesAHubsTemplates(t *testing.T) {
	svc, _, eu := templatesPortal(t)
	got, err := svc.HubTemplates(context.Background(), "backstage", "eu", TemplateRead{
		Components: []string{"webservice", "worker"}, Traits: []string{"*"}, LinkBase: "https://portal.example.com", ExcludeNamespaces: []string{"vela-system"}})
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.JSONEq(t, euTemplates, "["+string(got[0])+"]")

	eu.mu.Lock()
	q := eu.asked.URL.Query()
	identity := eu.asked.Header.Get("X-VelaUX-Identity")
	eu.mu.Unlock()
	assert.Equal(t, "eu", q.Get("hub"), "the hub qualifies its own names")
	assert.Equal(t, "webservice,worker", q.Get("components"))
	assert.Equal(t, "*", q.Get("traits"))
	assert.Equal(t, "vela-system", q.Get("excludeNamespaces"))
	assert.Equal(t, "https://portal.example.com", q.Get("linkBase"))
	assert.Equal(t, "backstage", identity, "as the caller")
}

func TestAHubThatCannotServeItsTemplatesFailsAlone(t *testing.T) {
	ctx := context.Background()
	svc, hubSvc, _ := templatesPortal(t)
	_, err := hubSvc.CreateHub(ctx, apisv1.CreateHubRequest{Name: "us", URL: "http://127.0.0.1:1", Key: euKey})
	require.NoError(t, err)
	_, err = svc.HubTemplates(ctx, "backstage", "us", TemplateRead{})
	assertCode(t, err, bcode.ErrBackstageCatalogHubUnreachable)
	_, err = svc.HubTemplates(ctx, "backstage", "eu", TemplateRead{})
	require.NoError(t, err, "another hub carries on")

	busy, _, eu2 := templatesPortal(t)
	eu2.status.Store(http.StatusTooManyRequests)
	_, err = busy.HubTemplates(ctx, "backstage", "eu", TemplateRead{})
	var wait *HubBusyError
	require.True(t, errors.As(err, &wait), "%v", err)
	assert.Equal(t, 30*time.Second, wait.Wait)

	refused, _, eu3 := templatesPortal(t)
	eu3.status.Store(http.StatusForbidden)
	_, err = refused.HubTemplates(ctx, "backstage", "eu", TemplateRead{})
	assertCode(t, err, bcode.ErrForbidden)

	keyLimited, _, eu4 := templatesPortal(t)
	eu4.status.Store(keyRefused)
	_, err = keyLimited.HubTemplates(ctx, "backstage", "eu", TemplateRead{})
	var code *bcode.Bcode
	require.True(t, errors.As(err, &code), "%v", err)
	assert.Equal(t, int32(http.StatusForbidden), code.HTTPCode, "a refusal, not a hub that failed")
	assert.Contains(t, code.Message, "hub eu")
	assert.Contains(t, code.Message, "schema-reader")
}
