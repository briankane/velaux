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
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func TestDefinitionsAreUnusableWhereTheProjectsViewLeavesThemOut(t *testing.T) {
	view := func(home, name string) unstructured.Unstructured {
		return unstructured.Unstructured{Object: map[string]interface{}{"spec": map[string]interface{}{"home": home, "name": name, "kind": "component"}}}
	}
	var asked []client.ListOption
	c := fake.NewClientBuilder().WithInterceptorFuncs(interceptor.Funcs{List: func(_ context.Context, _ client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		asked = opts
		l := list.(*unstructured.UnstructuredList)
		lo := &client.ListOptions{}
		lo.ApplyOptions(opts)
		switch lo.Namespace {
		case "shop-dev":
			l.Items = []unstructured.Unstructured{view("vela-system", "webservice"), view("shop", "shop-api")}
		case "shop-prod":
			l.Items = []unstructured.Unstructured{view("vela-system", "webservice")}
		default:
			return errors.New("the server could not find the requested resource")
		}
		return nil
	}}).Build()
	defs := []*apisv1.DefinitionBase{{Name: "webservice", Namespace: "vela-system"}, {Name: "shop-api", Namespace: "shop"}, {Name: "k8s-objects", Namespace: "vela-system"}}

	rest := markUnusableByView(context.Background(), c, defs, []string{"shop-dev", "shop-prod", "plain"}, "component")
	require.Equal(t, []string{"plain"}, rest, "a namespace with no view is left to the restrictions")
	require.Empty(t, defs[0].UnusableIn)
	require.Equal(t, []string{"shop-prod"}, defs[1].UnusableIn)
	require.Equal(t, []string{"shop-dev", "shop-prod"}, defs[2].UnusableIn, "what no grant reaches")
	lo := &client.ListOptions{}
	lo.ApplyOptions(asked)
	require.Equal(t, "vela.oam.dev/kind=component", lo.LabelSelector.String(), "the view is listed by kind")
}

// limitedShop is projectDefinitionFixture on Tenants, where the hub says the shop project may use webservice alone.
func limitedShop(t *testing.T, refuse error) *definitionServiceImpl {
	t.Helper()
	d, cli := projectDefinitionFixture(t)
	require.NoError(t, cli.Create(context.Background(), &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}}))
	require.NoError(t, cli.Create(context.Background(), &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "shop"},
		Status: v1alpha1.ProjectStatus{Phase: v1alpha1.NamespaceReady, Namespace: "shop"}}))
	viewed := interceptor.NewClient(cli.(client.WithWatch), interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		l, ok := list.(*unstructured.UnstructuredList)
		if !ok || l.GroupVersionKind().Group != "vela.oam.dev" {
			return c.List(ctx, list, opts...)
		}
		if refuse != nil {
			return refuse
		}
		l.Items = []unstructured.Unstructured{{Object: map[string]interface{}{"spec": map[string]interface{}{"home": "vela-system", "name": "webservice", "kind": "component"}}}}
		return nil
	}})
	d.Store, d.KubeClient, d.ServerKubeClient = &tenancy.Store{DataStore: d.Store, Client: cli}, viewed, viewed
	return d
}

func TestAProjectIsNotToldOfDefinitionsItMayNotUse(t *testing.T) {
	d := limitedShop(t, nil)
	ctx := context.Background()
	for _, all := range []bool{true, false} {
		defs, err := d.ListDefinitions(ctx, DefinitionQueryOption{Type: "component", QueryAll: all, Project: "shop"})
		require.NoError(t, err)
		require.NotContains(t, keys(byPlace(defs)), "vela-system/worker")
		require.Contains(t, keys(byPlace(defs)), "shop/webservice", "its own is always its to see")
	}
	defs, err := d.ListDefinitions(ctx, DefinitionQueryOption{Type: "component", QueryAll: true})
	require.NoError(t, err)
	require.Contains(t, keys(byPlace(defs)), "vela-system/worker", "the hub's own list is whole")

	for _, scope := range []string{"", "global"} {
		in := WithDefinitionScope(ctx, DefinitionScope{Project: "shop", Scope: scope})
		_, unknown := d.DetailDefinition(in, "no-such", "component")
		_, hidden := d.DetailDefinition(in, "worker", "component")
		require.ErrorIs(t, hidden, bcode.ErrDefinitionNotFound)
		require.Equal(t, unknown, hidden, "the same answer as a name no definition has")
		_, err = d.DefinitionCUE(in, "worker", "component")
		require.ErrorIs(t, err, bcode.ErrDefinitionNotFound)
		_, err = d.DefinitionDoc(in, "worker", "component", "en")
		require.ErrorIs(t, err, bcode.ErrDefinitionNotFound)
		_, err = d.ListDefinitionRevisions(in, "worker", "component")
		require.ErrorIs(t, err, bcode.ErrDefinitionNotFound)
		_, err = d.DefinitionUsage(in, "worker", "component")
		require.ErrorIs(t, err, bcode.ErrDefinitionNotFound)
		_, err = d.DetailDefinition(in, "webservice", "component")
		require.NoError(t, err)
	}
}

func TestAProjectWithNoNamespaceYetIsToldOfNoDefinition(t *testing.T) {
	d := limitedShop(t, nil)
	ctx := context.Background()
	p := &v1alpha1.Project{}
	c := d.Store.(*tenancy.Store).Client
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-retail", Name: "shop"}, p))
	p.Status.Phase, p.Status.Namespace = v1alpha1.NamespacePending, ""
	require.NoError(t, c.Update(ctx, p))
	defs, err := d.ListDefinitions(ctx, DefinitionQueryOption{Type: "component", QueryAll: true, Project: "shop"})
	require.NoError(t, err)
	require.Empty(t, defs)
	_, err = d.DetailDefinition(WithDefinitionScope(ctx, DefinitionScope{Project: "shop"}), "webservice", "component")
	require.ErrorIs(t, err, bcode.ErrDefinitionNotFound)
}

func TestAHubThatCannotSayWhatAProjectMayUseListsNothing(t *testing.T) {
	d := limitedShop(t, errors.New("the server is currently unable to handle the request"))
	_, err := d.ListDefinitions(context.Background(), DefinitionQueryOption{Type: "component", QueryAll: true, Project: "shop"})
	require.Error(t, err)

	d = limitedShop(t, apierrors.NewNotFound(schema.GroupResource{Resource: "namespaces"}, "shop"))
	defs, err := d.ListDefinitions(context.Background(), DefinitionQueryOption{Type: "component", QueryAll: true, Project: "shop"})
	require.NoError(t, err, "a namespace the hub has not seen yet may use none")
	require.NotContains(t, keys(byPlace(defs)), "vela-system/webservice")

	d = limitedShop(t, &meta.NoKindMatchError{GroupKind: definitionView.GroupKind()})
	defs, err = d.ListDefinitions(context.Background(), DefinitionQueryOption{Type: "component", QueryAll: true, Project: "shop"})
	require.NoError(t, err, "a hub that serves no views holds nobody by them")
	require.Contains(t, keys(byPlace(defs)), "vela-system/worker")
}

func TestAReportIsNotToldOfDefinitionsItsProjectMayNotUse(t *testing.T) {
	d := limitedShop(t, nil)
	s := &projectSource{r: &reportServiceImpl{Store: d.Store, ServerKubeClient: d.ServerKubeClient}, project: "shop"}
	defs, err := s.Definitions(context.Background())
	require.NoError(t, err)
	require.Len(t, defs, 1)
	require.Equal(t, "webservice", defs[0].Name)
}

// tenantShop is limitedShop with definitions of its Tenant's, one of them over the hub's worker and one privileged, which
// the hub's view leaves out.
func tenantShop(t *testing.T) *definitionServiceImpl {
	t.Helper()
	d := limitedShop(t, nil)
	ctx := context.Background()
	c := d.Store.(*tenancy.Store).Client
	require.NoError(t, c.Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "shop"}}))
	for _, name := range []string{"worker", "ledger", "raw", "webservice"} {
		require.NoError(t, c.Create(ctx, &v1beta1.ComponentDefinition{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: name}}))
	}
	seen := func(home, name string) unstructured.Unstructured {
		return unstructured.Unstructured{Object: map[string]interface{}{"spec": map[string]interface{}{"home": home, "name": name, "kind": "component"}}}
	}
	viewed := interceptor.NewClient(c.(client.WithWatch), interceptor.Funcs{List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		if l, ok := list.(*unstructured.UnstructuredList); ok && l.GroupVersionKind().Group == "vela.oam.dev" {
			l.Items = []unstructured.Unstructured{seen("shop", "webservice"), seen("vela-system", "worker"), seen("vela-system", "webservice"),
				seen("vela-tenant-retail", "worker"), seen("vela-tenant-retail", "ledger"), seen("vela-tenant-retail", "webservice")}
			return nil
		}
		return c.List(ctx, list, opts...)
	}})
	d.KubeClient, d.ServerKubeClient = viewed, viewed
	return d
}

func TestAProjectIsToldOfItsTenantsDefinitions(t *testing.T) {
	d, ctx := tenantShop(t), context.Background()
	defs, err := d.ListDefinitions(ctx, DefinitionQueryOption{Type: "component", QueryAll: true, Project: "shop"})
	require.NoError(t, err)
	got := byPlace(defs)
	require.ElementsMatch(t, []string{"shop/webservice", "vela-tenant-retail/worker", "vela-tenant-retail/ledger", "vela-tenant-retail/webservice",
		"vela-system/webservice", "vela-system/worker"}, keys(got), "all but the privileged one nobody granted")
	require.Equal(t, "tenant", got["vela-tenant-retail/ledger"].Scope)
	require.False(t, got["vela-tenant-retail/worker"].Overridden)
	require.True(t, got["vela-tenant-retail/webservice"].Overridden, "by the project's")
	require.True(t, got["vela-system/worker"].Overridden, "by the Tenant's")

	defs, err = d.ListDefinitions(ctx, DefinitionQueryOption{Type: "component", Project: "shop", Namespaces: []string{"shop"}})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"shop/webservice", "vela-tenant-retail/worker", "vela-tenant-retail/ledger"}, keys(byPlace(defs)),
		"a picker offers one of each name, the nearest, as KubeVela finds it")
	for _, def := range defs {
		require.Empty(t, def.UnusableIn, def.Name)
	}

	for where, want := range map[string]string{"": "vela-tenant-retail", "tenant": "vela-tenant-retail", "global": "vela-system"} {
		detail, err := d.DetailDefinition(WithDefinitionScope(ctx, DefinitionScope{Project: "shop", Scope: where}), "worker", "component")
		require.NoError(t, err)
		require.Equal(t, want, detail.Namespace, "where=%s", where)
	}
	detail, err := d.DetailDefinition(WithDefinitionScope(ctx, DefinitionScope{Project: "shop"}), "ledger", "component")
	require.NoError(t, err)
	require.Equal(t, "tenant", detail.Scope)
	for _, where := range []string{"", "tenant"} {
		_, err = d.DetailDefinition(WithDefinitionScope(ctx, DefinitionScope{Project: "shop", Scope: where}), "raw", "component")
		require.ErrorIs(t, err, bcode.ErrDefinitionNotFound)
	}
}
