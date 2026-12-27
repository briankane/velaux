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

package sync

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	v1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

func TestAnApplicationIsInTheProjectHoldingItsNamespace(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "web"},
			Spec: v1alpha1.ProjectSpec{Environments: []v1alpha1.ProjectEnvironment{{Name: "aaa", Clusters: []string{"local"}}, {Name: "live", Namespace: "web-live"}}},
			Status: v1alpha1.ProjectStatus{Namespace: "retail-web", Phase: v1alpha1.NamespaceReady,
				Environments: []v1alpha1.EnvironmentStatus{{Name: "live", Namespace: "web-live", Phase: v1alpha1.NamespaceReady}}}},
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	ts := &tenancy.Store{DataStore: ds, Client: c}
	ux := &CR2UX{ds: ts, cli: c}
	for ns, want := range map[string][]string{"retail-web": {"web", "web-default"}, "web-live": {"web", "live"}} {
		app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "cart"}}
		got, err := ux.ConvertApp2DatastoreApp(ctx, app)
		require.NoError(t, err)
		require.Equal(t, want, []string{got.AppMeta.Project, got.Env.Name}, ns)
	}
	require.ErrorContains(t, StoreProject(ctx, v1.CreateProjectRequest{Name: "default", Namespace: "loose"}, ts, nil, nil), "vela access migrate",
		"the sync makes no project")
	var ps v1alpha1.ProjectList
	require.NoError(t, c.List(ctx, &ps))
	require.Len(t, ps.Items, 1)
}

func TestAnApplicationInNoProjectWaitsForOne(t *testing.T) {
	ctx := context.Background()
	loose := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "loose", Name: "cart"}}
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(loose, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}}).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	// VelaUX showed it in its default project before Tenants.
	require.NoError(t, ds.Add(ctx, &model.Application{Name: "cart", Project: "default", Labels: map[string]string{model.LabelSyncNamespace: "loose", model.LabelSyncRevision: ""}}))
	ts := &tenancy.Store{DataStore: ds, Client: c}
	ux := &CR2UX{ds: ts, cli: c, targetService: service.NewTestTargetService(ts, c), envService: service.NewTestEnvService(ts, c)}
	require.NoError(t, ux.initCache(ctx))

	require.ErrorIs(t, ux.AddOrUpdate(ctx, loose), errInNoProject)
	project := func() string {
		app := &model.Application{Name: "cart"}
		require.NoError(t, ts.Get(ctx, app))
		return app.Project
	}
	require.Empty(t, project(), "no project's people see it")
	newer := loose.DeepCopy()
	require.NoError(t, ux.AddOrUpdate(ctx, newer), "one waits for each Application, however often it changes")
	require.ErrorIs(t, ux.AddOrUpdate(ctx, loose), errInNoProject, "and goes on waiting")
	got, err := ts.InNoProject(ctx)
	require.NoError(t, err)
	require.Equal(t, map[string][]string{"loose": {"cart"}}, got)

	require.NoError(t, c.Create(ctx, &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "web"}, Spec: v1alpha1.ProjectSpec{Namespace: "loose"},
		Status: v1alpha1.ProjectStatus{Namespace: "loose", Phase: v1alpha1.NamespaceReady}}))
	require.NoError(t, ux.AddOrUpdate(ctx, loose))
	require.Equal(t, "web", project())
	got, err = ts.InNoProject(ctx)
	require.NoError(t, err)
	require.Empty(t, got)
}

func TestTheTemplateAnApplicationIsMadeFromIsKept(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "cache"},
		Spec: v1beta1.ApplicationSpec{Template: &v1beta1.ApplicationTemplateRef{Name: "redis", Version: "1.2.0"},
			Parameters: &runtime.RawExtension{Raw: []byte(`{"password":"hunter2"}`)}}}
	got, err := (&CR2UX{ds: ds, cli: c}).ConvertApp2DatastoreApp(ctx, app)
	require.NoError(t, err)
	require.NoError(t, ds.Add(ctx, got.AppMeta))
	kept := &model.Application{Name: "cache"}
	require.NoError(t, ds.Get(ctx, kept))
	require.Equal(t, app.Spec.Template, kept.Template)
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "hunter2")
}
