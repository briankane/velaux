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

// catalogHubServer is a fake hub's catalog, answering only its own key as
// JSON, with what the portal asked recorded; status other than 200 answers so.
type catalogHubServer struct {
	*httptest.Server
	calls  atomic.Int32
	mu     sync.Mutex
	asked  []*http.Request
	status atomic.Int32
}

func newCatalogHubServer(t *testing.T, key, body string) *catalogHubServer {
	t.Helper()
	h := &catalogHubServer{}
	h.status.Store(http.StatusOK)
	h.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h.calls.Add(1)
		h.mu.Lock()
		h.asked = append(h.asked, r.Clone(context.Background()))
		h.mu.Unlock()
		switch {
		case r.Header.Get("Authorization") != "Bearer "+key:
			w.WriteHeader(http.StatusUnauthorized)
		case r.URL.Path == "/api/v1/system_info":
			_, _ = w.Write([]byte(`{"features":{"backstageCatalog":true}}`))
		case r.URL.Path != "/api/v1/catalog/backstage/catalog-info.yaml" || r.Header.Get("Accept") != "application/json":
			w.WriteHeader(http.StatusNotFound)
		case h.status.Load() == http.StatusTooManyRequests:
			w.Header().Set("Retry-After", "30")
			w.WriteHeader(http.StatusTooManyRequests)
		case h.status.Load() == http.StatusForbidden:
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(`{"BusinessCode":403,"Message":"403 Forbidden"}`))
		case h.status.Load() != http.StatusOK:
			w.WriteHeader(int(h.status.Load()))
		default:
			_, _ = w.Write([]byte(body))
		}
	}))
	t.Cleanup(h.Close)
	return h
}

func (h *catalogHubServer) last() *http.Request {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.asked[len(h.asked)-1]
}

const euCatalog = `[{"apiVersion":"backstage.io/v1alpha1","kind":"System","metadata":{"name":"eu.shop","namespace":"shop"},"spec":{"owner":"group:default/kubevela","domain":"domain:default/eu"}}]`

func catalogPortal(t *testing.T) (*allHubsServiceImpl, *hubServiceImpl, *catalogHubServer) {
	t.Helper()
	hubSvc, _ := hubs(t)
	svc := &allHubsServiceImpl{HubService: hubSvc, cache: newHubReadCache()}
	eu := newCatalogHubServer(t, euKey, euCatalog)
	_, err := hubSvc.CreateHub(context.Background(), apisv1.CreateHubRequest{Name: "eu", Alias: "eu-west", URL: eu.URL, Key: euKey, Labels: map[string]string{"region": "eu"}})
	require.NoError(t, err)
	return svc, hubSvc, eu
}

func TestAPortalsCatalogIndexListsItsHubs(t *testing.T) {
	ctx := context.Background()
	svc, hubSvc, _ := catalogPortal(t)
	old := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"systemVersion":{"kubeVelaVersion":"1.11.2"}}`))
	}))
	t.Cleanup(old.Close)
	us := newCatalogHubServer(t, euKey, `[]`)
	for name, url := range map[string]string{"old": old.URL, "down": "http://127.0.0.1:1", "us": us.URL} {
		_, err := hubSvc.CreateHub(ctx, apisv1.CreateHubRequest{Name: name, URL: url, Key: euKey, Labels: map[string]string{"region": name}})
		require.NoError(t, err)
	}
	hubs, err := svc.CatalogHubs(ctx, "backstage")
	require.NoError(t, err)
	assert.Equal(t, []string{"down", "eu", "old", "us"}, hubs, "before any health check, every hub")

	hubSvc.CheckHubs(ctx)
	hubs, err = svc.CatalogHubs(ctx, "backstage")
	require.NoError(t, err)
	assert.Equal(t, []string{"down", "eu", "us"}, hubs, "a hub seen without the catalog is left out; one down stays in")

	hubs, err = svc.CatalogHubs(WithHubLabels(ctx, []string{"region=eu"}), "backstage")
	require.NoError(t, err)
	assert.Equal(t, []string{"eu"}, hubs, "a key held to some hubs lists those alone")
}

func TestAPortalServesAHubsCatalogWithItsDomain(t *testing.T) {
	svc, _, eu := catalogPortal(t)
	got, err := svc.HubCatalog(context.Background(), "backstage", "eu", CatalogRead{LinkBase: "https://portal.example.com", ExcludeNamespaces: []string{"vela-system"}})
	require.NoError(t, err)
	require.Len(t, got, 2)
	assert.Equal(t, "Domain", got[0].Kind)
	assert.Equal(t, "eu", got[0].Metadata.Name)
	assert.Equal(t, "eu-west", got[0].Metadata.Title)
	assert.Equal(t, "https://portal.example.com/hubs/eu/applications", got[0].Metadata.Links[0].URL)
	assert.Equal(t, "eu.shop", got[1].Metadata.Name)

	q := eu.last().URL.Query()
	assert.Equal(t, "eu", q.Get("hub"), "the hub qualifies its own names")
	assert.Equal(t, "https://portal.example.com", q.Get("linkBase"), "and links to the portal")
	assert.Equal(t, "vela-system", q.Get("excludeNamespaces"))
	assert.Equal(t, "backstage", eu.last().Header.Get("X-VelaUX-Identity"), "as the caller")
}

func TestAHubThatIsDownFailsOnlyItsOwnCatalog(t *testing.T) {
	ctx := context.Background()
	svc, hubSvc, _ := catalogPortal(t)
	_, err := hubSvc.CreateHub(ctx, apisv1.CreateHubRequest{Name: "us", URL: "http://127.0.0.1:1", Key: euKey})
	require.NoError(t, err)
	_, err = svc.HubCatalog(ctx, "backstage", "us", CatalogRead{})
	assertCode(t, err, bcode.ErrBackstageCatalogHubUnreachable)
	_, err = svc.HubCatalog(ctx, "backstage", "eu", CatalogRead{})
	assert.NoError(t, err)
}

func TestABusyHubAsksToBeReadAgainLater(t *testing.T) {
	svc, _, eu := catalogPortal(t)
	eu.status.Store(http.StatusTooManyRequests)
	_, err := svc.HubCatalog(context.Background(), "backstage", "eu", CatalogRead{})
	assertCode(t, err, bcode.ErrBackstageCatalogHubUnreachable)
	var busy *HubBusyError
	require.True(t, errors.As(err, &busy), "%v", err)
	assert.Equal(t, 30*time.Second, busy.Wait)
}

func TestAHubRefusingTheCallerIsForbidden(t *testing.T) {
	svc, _, eu := catalogPortal(t)
	eu.status.Store(http.StatusForbidden)
	_, err := svc.HubCatalog(context.Background(), "backstage", "eu", CatalogRead{})
	assertCode(t, err, bcode.ErrForbidden)
}

func TestAHubAnsweringWithAnErrorIsABadGateway(t *testing.T) {
	svc, _, eu := catalogPortal(t)
	eu.status.Store(http.StatusInternalServerError)
	_, err := svc.HubCatalog(context.Background(), "backstage", "eu", CatalogRead{})
	assertCode(t, err, bcode.ErrBackstageCatalogHub)
}

func TestAHubOutsideTheKeysLabelsIsNotFound(t *testing.T) {
	svc, _, _ := catalogPortal(t)
	_, err := svc.HubCatalog(WithHubLabels(context.Background(), []string{"region=us"}), "backstage", "eu", CatalogRead{})
	assertCode(t, err, bcode.ErrHubNotFound)
}

// Each hub's catalog goes through the All Hubs cache: kept per key limit,
// so two keys never share an answer, and one key's reads share one call.
func TestAHubsCatalogIsCachedPerKey(t *testing.T) {
	svc, _, eu := catalogPortal(t)
	ctx := WithKeyLimit(context.Background(), []string{"catalog-reader"}, nil)
	for range 3 {
		_, err := svc.HubCatalog(ctx, "backstage", "eu", CatalogRead{})
		require.NoError(t, err)
	}
	assert.Equal(t, int32(1), eu.calls.Load())
	_, err := svc.HubCatalog(WithKeyLimit(context.Background(), []string{"applications-read"}, nil), "backstage", "eu", CatalogRead{})
	require.NoError(t, err)
	assert.Equal(t, int32(2), eu.calls.Load())
	assert.Equal(t, "catalog-reader", eu.asked[0].Header.Get(KeyLimitHeader), "each hub holds the call to the key's sets too")
}

// assertCode asserts err is, or wraps, the business code want, whatever its message.
func assertCode(t *testing.T, err error, want *bcode.Bcode) {
	t.Helper()
	var got *bcode.Bcode
	if assert.True(t, errors.As(err, &got), "%v is no business code", err) {
		assert.Equal(t, want.BusinessCode, got.BusinessCode, got.Message)
	}
}
