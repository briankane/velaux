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

package api

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servercfg "github.com/kubevela/velaux/pkg/server/config"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagecatalog"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// fakeCatalog answers with one System, recording what it was asked for.
type fakeCatalog struct {
	service.BackstageCatalogService
	asked     *service.CatalogRead
	err       error
	publicURL string
}

func (f fakeCatalog) LinkBase(asked string) string {
	if f.publicURL != "" {
		return f.publicURL
	}
	return asked
}

// activeUsers knows every user, none disabled.
type activeUsers struct{ service.UserService }

func (activeUsers) GetUser(_ context.Context, name string) (*model.User, error) {
	return &model.User{Name: name}, nil
}

func (f fakeCatalog) HubEntities(_ context.Context, read service.CatalogRead) ([]backstagecatalog.Entity, error) {
	*f.asked = read
	if f.err != nil {
		return nil, f.err
	}
	return []backstagecatalog.Entity{{APIVersion: "backstage.io/v1alpha1", Kind: "System",
		Metadata: &backstagecatalog.EntityMeta{Name: "shop", Namespace: "shop"}, Spec: map[string]interface{}{"owner": "group:default/kubevela"}}}, nil
}

func catalogCall(t *testing.T, ws *restful.WebService, path string, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	container := restful.NewContainer()
	container.Add(ws)
	req := httptest.NewRequest(http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	container.ServeHTTP(rec, req)
	return rec
}

func hubCatalogRoute(t *testing.T, err error) (*restful.WebService, *service.CatalogRead) {
	t.Helper()
	withSessions(t, parsingSessions{})
	asked := &service.CatalogRead{}
	return (&backstageCatalog{mode: servercfg.ModeHub, CatalogService: fakeCatalog{asked: asked, err: err}, RbacService: permAsker{}}).GetWebServiceRoute(), asked
}

const catalogPath = "/api/v1/catalog/backstage/catalog-info.yaml"

func TestAHubServesItsCatalogAsYAML(t *testing.T) {
	ws, asked := hubCatalogRoute(t, nil)
	rec := catalogCall(t, ws, catalogPath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/yaml", rec.Header().Get("Content-Type"))
	assert.Equal(t, "---\napiVersion: backstage.io/v1alpha1\nkind: System\nmetadata:\n  name: shop\n  namespace: shop\nspec:\n  owner: group:default/kubevela\n", rec.Body.String())
	assert.Equal(t, service.CatalogRead{ExcludeNamespaces: []string{"vela-system"}}, *asked, "vela-system is left out unless asked")
}

func TestAHubServesItsCatalogAsJSONWhenAsked(t *testing.T) {
	ws, _ := hubCatalogRoute(t, nil)
	rec := catalogCall(t, ws, catalogPath, map[string]string{"Accept": "application/json"})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	var got []backstagecatalog.Entity
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Equal(t, "shop", got[0].Metadata.Name)
}

func TestTheCatalogReadIsShapedByItsQuery(t *testing.T) {
	ws, asked := hubCatalogRoute(t, nil)
	rec := catalogCall(t, ws, catalogPath+"?excludeNamespaces=a,%20b&linkBase=https://velaux.example.com&hub=eu", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, service.CatalogRead{ExcludeNamespaces: []string{"a", "b"}, LinkBase: "https://velaux.example.com", Hub: "eu"}, *asked)

	rec = catalogCall(t, ws, catalogPath+"?excludeNamespaces=", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, asked.ExcludeNamespaces, "asked for empty, every namespace")
}

func TestABadCatalogQueryIsRefused(t *testing.T) {
	ws, _ := hubCatalogRoute(t, nil)
	for _, q := range []string{"?hub=eu.west", "?hub=EU", "?linkBase=javascript:alert(1)", "?linkBase=https://", "?excludeNamespaces=a/b"} {
		rec := catalogCall(t, ws, catalogPath+q, nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
}

func TestAnUnchangedCatalogIsNotSentAgain(t *testing.T) {
	ws, _ := hubCatalogRoute(t, nil)
	rec := catalogCall(t, ws, catalogPath, nil)
	etag := rec.Header().Get("ETag")
	require.NotEmpty(t, etag)
	again := catalogCall(t, ws, catalogPath, map[string]string{"If-None-Match": etag})
	assert.Equal(t, http.StatusNotModified, again.Code)
	assert.Empty(t, again.Body.String())
	other := catalogCall(t, ws, catalogPath, map[string]string{"If-None-Match": `"other"`})
	assert.Equal(t, http.StatusOK, other.Code)
	asJSON := catalogCall(t, ws, catalogPath, map[string]string{"Accept": "application/json"})
	assert.NotEqual(t, etag, asJSON.Header().Get("ETag"), "each form has its own tag")
}

func TestTheCatalogIsGzippedWhenAsked(t *testing.T) {
	ws, _ := hubCatalogRoute(t, nil)
	rec := catalogCall(t, ws, catalogPath, map[string]string{"Accept-Encoding": "gzip, deflate"})
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "gzip", rec.Header().Get("Content-Encoding"))
	zr, err := gzip.NewReader(rec.Body)
	require.NoError(t, err)
	body, err := io.ReadAll(zr)
	require.NoError(t, err)
	assert.True(t, strings.HasPrefix(string(body), "---\napiVersion"))
}

func TestARefusedCatalogReadIsAnError(t *testing.T) {
	ws, _ := hubCatalogRoute(t, bcode.ErrForbidden)
	rec := catalogCall(t, ws, catalogPath, nil)
	assert.Equal(t, http.StatusForbidden, rec.Code)
}

func TestAHubHasNoPerHubCatalog(t *testing.T) {
	ws, _ := hubCatalogRoute(t, nil)
	rec := catalogCall(t, ws, "/api/v1/catalog/backstage/hubs/eu/catalog-info.yaml", nil)
	assert.Equal(t, http.StatusNotFound, rec.Code)
}

// fakePortal is a portal's hubs, eu answering and us down, recording reads.
type fakePortal struct {
	service.AllHubsService
	hubs  []string
	asked *service.CatalogRead
	err   map[string]error
}

func (f fakePortal) CatalogHubs(context.Context, string) ([]string, error) { return f.hubs, nil }

func (f fakePortal) HubCatalog(_ context.Context, _, hub string, read service.CatalogRead) ([]backstagecatalog.Entity, error) {
	*f.asked = read
	if err := f.err[hub]; err != nil {
		return nil, err
	}
	return []backstagecatalog.Entity{backstagecatalog.HubDomain(hub, "", read.LinkBase)}, nil
}

func portalCatalogRoute(t *testing.T, hubs []string, errs map[string]error) (*restful.WebService, *service.CatalogRead) {
	t.Helper()
	withSessions(t, parsingSessions{})
	asked := &service.CatalogRead{}
	b := &backstageCatalog{mode: servercfg.ModePortal, CatalogService: fakeCatalog{asked: &service.CatalogRead{}}, RbacService: permAsker{},
		AllHubsService: fakePortal{hubs: hubs, asked: asked, err: errs}, UserService: activeUsers{}}
	return b.GetWebServiceRoute(), asked
}

// Each hub is a Location of its own: Backstage keeps a Location's whole read
// when one of its targets fails, so a hub that is down must not hold back the rest.
func TestAPortalsCatalogIsAnIndexOfItsHubs(t *testing.T) {
	ws, _ := portalCatalogRoute(t, []string{"eu", "us"}, nil)
	rec := catalogCall(t, ws, catalogPath+"?excludeNamespaces=", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, `---
apiVersion: backstage.io/v1alpha1
kind: Location
metadata:
  description: Hub eu of this VelaUX Global Portal.
  name: kubevela-hub-eu
spec:
  target: ./hubs/eu/catalog-info.yaml?excludeNamespaces=
  type: url
---
apiVersion: backstage.io/v1alpha1
kind: Location
metadata:
  description: Hub us of this VelaUX Global Portal.
  name: kubevela-hub-us
spec:
  target: ./hubs/us/catalog-info.yaml?excludeNamespaces=
  type: url
`, rec.Body.String(), "each target keeps the read's own query")
	assert.NotEmpty(t, rec.Header().Get("ETag"))
}

// An index of no hubs would have Backstage drop every hub's entities, so it
// is refused instead.
func TestAPortalWithNoHubsToReadIsRefused(t *testing.T) {
	ws, _ := portalCatalogRoute(t, []string{}, nil)
	assert.Equal(t, http.StatusForbidden, catalogCall(t, ws, catalogPath, nil).Code)
}

func TestAPortalServesAHubsCatalog(t *testing.T) {
	ws, asked := portalCatalogRoute(t, []string{"eu"}, nil)
	rec := catalogCall(t, ws, "/api/v1/catalog/backstage/hubs/eu/catalog-info.yaml?linkBase=https://portal.example.com", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Contains(t, rec.Body.String(), "kind: Domain\nmetadata:\n  annotations:\n    kubevela.io/hub: eu\n")
	assert.Equal(t, service.CatalogRead{ExcludeNamespaces: []string{"vela-system"}, LinkBase: "https://portal.example.com"}, *asked)
}

func TestAPortalsOwnAddressWinsForTheLinks(t *testing.T) {
	asked := &service.CatalogRead{}
	b := &backstageCatalog{mode: servercfg.ModePortal, CatalogService: fakeCatalog{asked: &service.CatalogRead{}, publicURL: "https://portal.internal"},
		RbacService: permAsker{}, AllHubsService: fakePortal{hubs: []string{"eu"}, asked: asked}, UserService: activeUsers{}}
	rec := catalogCall(t, b.GetWebServiceRoute(), "/api/v1/catalog/backstage/hubs/eu/catalog-info.yaml?linkBase=https://asked.example.com", nil)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "https://portal.internal", asked.LinkBase)
}

func TestAHubThatCannotBeReadIsUnavailable(t *testing.T) {
	busy := fmt.Errorf("%w: %w", bcode.ErrBackstageCatalogHubUnreachable, &service.HubBusyError{Wait: 30 * time.Second})
	ws, _ := portalCatalogRoute(t, []string{"eu", "us", "ap"}, map[string]error{
		"us": bcode.ErrBackstageCatalogHubUnreachable.SetMessage("hub us is unreachable"),
		"ap": busy,
	})
	rec := catalogCall(t, ws, "/api/v1/catalog/backstage/hubs/us/catalog-info.yaml", nil)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Contains(t, rec.Body.String(), "hub us is unreachable")
	rec = catalogCall(t, ws, "/api/v1/catalog/backstage/hubs/ap/catalog-info.yaml", nil)
	assert.Equal(t, http.StatusServiceUnavailable, rec.Code)
	assert.Equal(t, "30", rec.Header().Get("Retry-After"))
	rec = catalogCall(t, ws, "/api/v1/catalog/backstage/hubs/eu/catalog-info.yaml", nil)
	assert.Equal(t, http.StatusOK, rec.Code, "another hub carries on")
}

func TestAPortalRefusesAMalformedHub(t *testing.T) {
	ws, _ := portalCatalogRoute(t, []string{"eu"}, nil)
	assert.Equal(t, http.StatusBadRequest, catalogCall(t, ws, "/api/v1/catalog/backstage/hubs/EU.x/catalog-info.yaml", nil).Code)
}
