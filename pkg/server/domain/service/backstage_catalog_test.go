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
	"net/http"
	"net/http/httptest"
	"sort"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagecatalog"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"
)

// projectReader allows the detail of the applications of its projects alone.
type projectReader struct {
	RBACService
	projects map[string]bool
}

func (r projectReader) Allows(_ context.Context, resource string, pathParameter func(string) string, actions ...string) (bool, error) {
	if resource != "application" || len(actions) != 1 || actions[0] != "detail" || pathParameter("appName") != "" {
		return false, nil
	}
	return r.projects[pathParameter("projectName")], nil
}

func catalogCR(name, namespace string, annotations map[string]string, comps ...string) *v1beta1.Application {
	app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace, Annotations: annotations}}
	for _, c := range comps {
		app.Spec.Components = append(app.Spec.Components, common.ApplicationComponent{Name: c, Type: "webservice"})
	}
	app.Status.Phase = common.ApplicationRunning
	app.Status.Workflow = &common.WorkflowStatus{Phase: "succeeded"}
	return app
}

// catalogHub is a hub with shop (retail) and billing (finance) synced from
// the CLI, a VelaUX-made app deployed as cart-prod, web in two namespaces
// (the second synced as web-b), an opted-out app, an addon's, and a CR the
// sync has not put in a project yet.
func catalogHub(t *testing.T, projects ...string) *backstageCatalogServiceImpl {
	t.Helper()
	ctx := context.Background()
	cart := catalogCR("cart-prod", "shop", map[string]string{oam.AnnotationAppName: "cart"}, "ui")
	cart.Labels = map[string]string{"app.oam.dev/source-of-truth": "from-ux"}
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(
		catalogCR("shop", "shop", nil, "frontend", "api"),
		catalogCR("billing", "finance", nil, "ledger"),
		cart,
		catalogCR("web", "a", nil, "site"),
		catalogCR("web", "b", nil, "site"),
		catalogCR("hidden", "shop", map[string]string{backstagecatalog.AnnCatalog: "false"}, "x"),
		catalogCR("addon-fluxcd", "vela-system", nil, "fluxcd"),
		catalogCR("fresh", "shop", nil, "y"),
	).Build()
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, cli)
	require.NoError(t, err)
	for _, a := range []*model.Application{
		{Name: "shop", Project: "retail", Labels: map[string]string{model.LabelSyncNamespace: "shop"}},
		{Name: "billing", Project: "finance", Labels: map[string]string{model.LabelSyncNamespace: "finance"}},
		{Name: "cart", Project: "retail"},
		{Name: "web", Project: "retail", Labels: map[string]string{model.LabelSyncNamespace: "a"}},
		{Name: "web-b", Project: "retail", Labels: map[string]string{model.LabelSyncNamespace: "b"}},
		{Name: "hidden", Project: "retail", Labels: map[string]string{model.LabelSyncNamespace: "shop"}},
		{Name: "addon-fluxcd", Project: "addons", Labels: map[string]string{model.LabelSyncNamespace: "vela-system"}},
	} {
		require.NoError(t, store.Add(ctx, a))
	}
	for _, p := range []string{"retail", "finance", "addons"} {
		require.NoError(t, store.Add(ctx, &model.Project{Name: p}))
	}
	allowed := map[string]bool{}
	for _, p := range projects {
		allowed[p] = true
	}
	return &backstageCatalogServiceImpl{Store: store, KubeClient: cli, RbacService: projectReader{projects: allowed}, now: time.Now}
}

func refs(entities []backstagecatalog.Entity) []string {
	var out []string
	for _, e := range entities {
		out = append(out, e.Kind+":"+e.Metadata.Namespace+"/"+e.Metadata.Name)
	}
	sort.Strings(out)
	return out
}

func TestAHubsCatalogHoldsTheApplicationsTheCallerMayRead(t *testing.T) {
	svc := catalogHub(t, "retail", "finance")
	got, err := svc.HubEntities(context.Background(), CatalogRead{ExcludeNamespaces: []string{"vela-system"}})
	require.NoError(t, err)
	assert.Equal(t, []string{
		"Component:a/web-site", "Component:b/web-site", "Component:finance/billing-ledger",
		"Component:shop/cart-prod-ui", "Component:shop/shop-api", "Component:shop/shop-frontend",
		"System:a/web", "System:b/web", "System:finance/billing", "System:shop/cart-prod", "System:shop/shop",
	}, refs(got), "no opted-out app, no vela-system, nothing the sync has not put in a project")

	svc = catalogHub(t, "retail")
	got, err = svc.HubEntities(context.Background(), CatalogRead{ExcludeNamespaces: []string{"vela-system"}})
	require.NoError(t, err)
	for _, r := range refs(got) {
		assert.NotContains(t, r, "billing", "finance is not the caller's")
	}
}

func TestEmptyExcludeListsEveryNamespace(t *testing.T) {
	svc := catalogHub(t, "retail", "finance", "addons")
	got, err := svc.HubEntities(context.Background(), CatalogRead{})
	require.NoError(t, err)
	assert.Contains(t, refs(got), "System:vela-system/addon-fluxcd")
}

// A caller who may read no project is refused, so a revoked grant reads as
// an error to Backstage, never as a hub with no Applications.
func TestACallerWhoMayReadNoProjectIsRefused(t *testing.T) {
	svc := catalogHub(t)
	_, err := svc.HubEntities(context.Background(), CatalogRead{})
	assert.ErrorIs(t, err, bcode.ErrForbidden)
}

// Each link opens the Application by the name VelaUX knows it by.
func TestTheCatalogLinksByVelaUXsName(t *testing.T) {
	svc := catalogHub(t, "retail")
	got, err := svc.HubEntities(context.Background(), CatalogRead{LinkBase: "https://velaux.example.com"})
	require.NoError(t, err)
	links := map[string]string{}
	for _, e := range got {
		if e.Kind == "System" {
			links[e.Metadata.Namespace+"/"+e.Metadata.Name] = e.Metadata.Links[0].URL
		}
	}
	assert.Equal(t, "https://velaux.example.com/applications/cart", links["shop/cart-prod"], "made in VelaUX")
	assert.Equal(t, "https://velaux.example.com/applications/web", links["a/web"])
	assert.Equal(t, "https://velaux.example.com/applications/web-b", links["b/web"], "renamed by the sync")
}

func TestTheServersPublicURLWinsOverTheLinkBaseAsked(t *testing.T) {
	svc := catalogHub(t, "retail")
	svc.PublicURL = "https://velaux.internal.example.com"
	got, err := svc.HubEntities(context.Background(), CatalogRead{LinkBase: "https://asked.example.com"})
	require.NoError(t, err)
	for _, e := range got {
		for _, l := range e.Metadata.Links {
			assert.Contains(t, l.URL, "https://velaux.internal.example.com/applications/", e.Metadata.Name)
		}
	}
}

func TestAHubQualifiesWhenAsked(t *testing.T) {
	svc := catalogHub(t, "retail")
	got, err := svc.HubEntities(context.Background(), CatalogRead{Hub: "eu", LinkBase: "https://portal.example.com"})
	require.NoError(t, err)
	assert.Contains(t, refs(got), "System:shop/eu.shop")
	for _, e := range got {
		if e.Metadata.Name == "eu.shop" {
			assert.Equal(t, "https://portal.example.com/hubs/eu/applications/shop", e.Metadata.Links[0].URL)
			assert.Equal(t, "healthy", e.Metadata.Annotations[backstagecatalog.AnnHealth])
			assert.Equal(t, "succeeded", e.Metadata.Annotations[backstagecatalog.AnnWorkflowPhase])
		}
	}
}

// The Applications and VelaUX's records are read once and shared for a
// while; each caller's projects are still checked on every read.
func TestTheHubsApplicationsAreReadOnceAWhile(t *testing.T) {
	svc := catalogHub(t, "retail")
	now := time.Now()
	svc.now = func() time.Time { return now }
	ctx := context.Background()
	first, err := svc.HubEntities(ctx, CatalogRead{})
	require.NoError(t, err)
	require.NoError(t, svc.KubeClient.Create(ctx, catalogCR("late", "shop", nil, "z")))
	require.NoError(t, svc.Store.Add(ctx, &model.Application{Name: "late", Project: "retail", Labels: map[string]string{model.LabelSyncNamespace: "shop"}}))

	again, err := svc.HubEntities(ctx, CatalogRead{})
	require.NoError(t, err)
	assert.Equal(t, refs(first), refs(again), "within the window the same read is shared")

	svc.RbacService = projectReader{projects: map[string]bool{}}
	_, err = svc.HubEntities(ctx, CatalogRead{})
	assert.ErrorIs(t, err, bcode.ErrForbidden, "but not the caller's rights")

	svc.RbacService = projectReader{projects: map[string]bool{"retail": true}}
	now = now.Add(catalogReadFor + time.Second)
	later, err := svc.HubEntities(ctx, CatalogRead{})
	require.NoError(t, err)
	assert.Contains(t, refs(later), "System:shop/late")
}

func TestCatalogReaderMayReadAnApplicationsDetail(t *testing.T) {
	assert.True(t, setAllows(t, "catalog-reader", "project:shop/application:*", "detail"))
	assert.True(t, setAllows(t, "catalog-reader", "project:shop/application:*", "list"))
}

// A hub serving the catalog says so in its system info; the portal keeps
// what it last heard while the hub is down.
func TestAHubsHealthSaysWhetherItServesTheCatalog(t *testing.T) {
	ctx := context.Background()
	svc, _ := hubs(t)
	var up atomic.Bool
	up.Store(true)
	serve := func(info string) *httptest.Server {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if !up.Load() {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_, _ = w.Write([]byte(info))
		}))
		t.Cleanup(s.Close)
		return s
	}
	eu := serve(`{"systemVersion":{"kubeVelaVersion":"1.12.0"},"features":{"backstageCatalog":true}}`)
	us := serve(`{"systemVersion":{"kubeVelaVersion":"1.12.0"}}`)
	_, err := svc.CreateHub(ctx, apisv1.CreateHubRequest{Name: "eu", URL: eu.URL, Key: euKey})
	require.NoError(t, err)
	_, err = svc.CreateHub(ctx, apisv1.CreateHubRequest{Name: "us", URL: us.URL, Key: euKey})
	require.NoError(t, err)

	svc.CheckHubs(ctx)
	assert.True(t, healthOf(t, svc, "eu").BackstageCatalog)
	assert.False(t, healthOf(t, svc, "us").BackstageCatalog, "an older VelaUX says nothing")

	up.Store(false)
	svc.CheckHubs(ctx)
	h := healthOf(t, svc, "eu")
	assert.False(t, h.Reachable)
	assert.True(t, h.BackstageCatalog, "a hub that is down still serves it once back")
}

func TestSystemInfoSaysItServesTheCatalog(t *testing.T) {
	assert.True(t, serverFeatures().BackstageCatalog)
}

// Asked for by a Global Portal, the links open the portal, whatever this
// hub's own address.
func TestAPortalsLinkBaseWinsWhenItAsks(t *testing.T) {
	svc := catalogHub(t, "retail")
	svc.PublicURL = "https://velaux-eu.example.com"
	got, err := svc.HubEntities(context.Background(), CatalogRead{Hub: "eu", LinkBase: "https://portal.example.com"})
	require.NoError(t, err)
	for _, e := range got {
		for _, l := range e.Metadata.Links {
			assert.Contains(t, l.URL, "https://portal.example.com/hubs/eu/applications/", e.Metadata.Name)
		}
	}
}
