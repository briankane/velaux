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
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/chart/charttest"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/repository"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// tenantHub is a hub with the Tenant retail, allowed the cluster eu, and the person ada working in it.
func tenantHub(t *testing.T) (context.Context, client.Client, *tenancy.Store) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}, Spec: v1alpha1.TenantSpec{
			AllowedDestinations: []v1alpha1.DestinationSelector{{Clusters: []string{"local", "eu"}, Envs: []string{"*"}}}}},
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	ts := &tenancy.Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c, As: func(string, []string) (client.Client, error) { return c, nil }}
	require.NoError(t, ts.Add(ctx, &model.User{Name: "ada"}))
	return tenancy.WithTenant(utils.WithUsername(ctx, "ada"), "retail"), c, ts
}

func TestProjectsOnTenantsLeaveNamespacesAndAccessToKubeVela(t *testing.T) {
	ctx, c, ts := tenantHub(t)
	ps := NewTestProjectService(ts, c)
	es := NewTestEnvService(ts, c)
	tg := NewTestTargetService(ts, c)

	p, err := ps.CreateProject(ctx, apisv1.CreateProjectRequest{Name: "web", Owner: "ada"})
	require.NoError(t, err)
	require.Equal(t, "retail-web", p.Namespace)
	_, err = ps.CreateProject(ctx, apisv1.CreateProjectRequest{Name: "web", Owner: "ada"})
	require.ErrorIs(t, err, bcode.ErrProjectIsExist)
	prod, err := es.CreateEnv(ctx, apisv1.CreateEnvRequest{Name: "prod", Project: "web", Clusters: []string{"local", "eu"}})
	require.NoError(t, err)
	require.Equal(t, []interface{}{"web-prod", "prod", []string{"local", "eu"}}, []interface{}{prod.Name, prod.Alias, prod.Clusters})
	require.Len(t, prod.Targets, 2)
	_, err = tg.CreateTarget(ctx, apisv1.CreateTargetRequest{Name: "sys", Project: "web", Cluster: &apisv1.ClusterTarget{ClusterName: "eu", Namespace: "kube-system"}})
	require.NoError(t, err, "a target nothing uses reaches nothing")
	_, err = es.UpdateEnv(ctx, "web-prod", apisv1.UpdateEnvRequest{Clusters: []string{"eu"}})
	require.NoError(t, err)

	live, err := tg.CreateTarget(ctx, apisv1.CreateTargetRequest{Name: "live", Project: "web", Environment: "web-prod"})
	require.NoError(t, err)
	require.Equal(t, []interface{}{"web-live", "web-prod", false}, []interface{}{live.Name, live.Environment, live.Fixed})
	for size, want := range map[int]int{0: 3, 10: 2} {
		all, err := tg.ListTargets(ctx, 1, size, "web")
		require.NoError(t, err)
		require.Len(t, all.Targets, want, "a page shows sys and live, not the ones the envs were given")
		require.Equal(t, int64(want), all.Total)
	}
	require.NoError(t, tg.DeleteTarget(ctx, "web-live"), "its env goes on without it")

	var nl corev1.NamespaceList
	require.NoError(t, c.List(ctx, &nl))
	for _, n := range nl.Items {
		require.Contains(t, []string{"kubevela", "vela-tenant-retail"}, n.Name, "the controller makes a project's namespaces")
	}
	var rbl rbacv1.RoleBindingList
	require.NoError(t, c.List(ctx, &rbl))
	require.Empty(t, rbl.Items, "and grants its people")

	require.NoError(t, ps.DeleteProject(ctx, "web"), "its envs and targets go with it")
	require.True(t, client.IgnoreNotFound(c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-retail", Name: "web"}, &v1alpha1.Project{})) == nil)
}

func TestEnvsSharingANamespaceKeepTheirApplicationsApart(t *testing.T) {
	ctx, c, ts := tenantHub(t)
	es := NewTestEnvService(ts, c)
	eb := &envBindingServiceImpl{Store: ts, KubeClient: c}
	require.NoError(t, ts.Add(ctx, &model.Project{Name: "web"}))
	_, err := es.CreateEnv(ctx, apisv1.CreateEnvRequest{Name: "dev", Project: "web"})
	require.NoError(t, err)
	deploy := func(app, envName string) string {
		env := &model.Env{Name: envName}
		require.NoError(t, ts.Get(ctx, env))
		require.Equal(t, "retail-web", env.Namespace)
		name, err := eb.deployName(ctx, &model.Application{Name: app, Project: "web"}, env)
		require.NoError(t, err)
		require.NoError(t, ts.Add(ctx, &model.EnvBinding{AppPrimaryKey: app, Name: envName, AppDeployName: name}))
		return name
	}
	require.Equal(t, "cart", deploy("cart", "web-default"))
	require.Equal(t, "cart-dev", deploy("cart", "web-dev"))
	require.Equal(t, "cart-dev-2", deploy("cart-dev", "web-default"), "an app that happens to be called that")

	require.NoError(t, c.Create(ctx, &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "retail-web", Name: "cart", Labels: map[string]string{types.LabelSourceOfTruth: types.FromUX}}}))
	require.NoError(t, es.DeleteEnv(ctx, "web-dev"), "the default env's Application is not this one's")
	_, err = es.CreateEnv(ctx, apisv1.CreateEnvRequest{Name: "dev", Project: "web"})
	require.NoError(t, err)
	require.NoError(t, c.Create(ctx, &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "retail-web", Name: "cart-dev", Labels: map[string]string{types.LabelSourceOfTruth: types.FromUX}}}))
	require.ErrorIs(t, es.DeleteEnv(ctx, "web-dev"), bcode.ErrDeleteEnvButAppExist)
}

func TestAnAppGoesWhereItsEnvIsEditedToGo(t *testing.T) {
	ctx, c, ts := tenantHub(t)
	es := NewTestEnvService(ts, c)
	eb := &envBindingServiceImpl{Store: ts, KubeClient: c}
	require.NoError(t, ts.Add(ctx, &model.Project{Name: "web"}))
	_, err := es.CreateEnv(ctx, apisv1.CreateEnvRequest{Name: "prod", Project: "web", Clusters: []string{"local"}})
	require.NoError(t, err)
	apps := []*model.Application{{Name: "cart", Project: "web"}, {Name: "pay", Project: "web"}}
	require.NoError(t, ts.Add(ctx, apps[0]))
	require.NoError(t, ts.Add(ctx, apps[1]))
	require.NoError(t, eb.BatchCreateEnvBinding(ctx, apps[0], apisv1.EnvBindingList{{Name: "web-prod"}}))
	_, err = eb.CreateEnvBinding(ctx, apps[1], apisv1.CreateApplicationEnvbindingRequest{EnvBinding: apisv1.EnvBinding{Name: "web-prod"}})
	require.NoError(t, err)
	_, err = es.UpdateEnv(ctx, "web-prod", apisv1.UpdateEnvRequest{Clusters: []string{"local", "eu"}})
	require.NoError(t, err)
	for _, app := range apps {
		w, err := repository.GetWorkflowForApp(ctx, ts, app, "workflow-web-prod")
		require.NoError(t, err)
		require.Len(t, w.Steps, 2, app.Name)
	}
}

func TestASignInGivesWhatItsGroupsMapToOnTenants(t *testing.T) {
	ctx, c, ts := tenantHub(t)
	ts.Admin = c
	require.NoError(t, c.Create(ctx, &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "web"}}))
	require.NoError(t, c.Create(ctx, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: GroupMappingConfigMapName},
		Data: map[string]string{GroupMappingConfigMapKey: "groups:\n  leads:\n  - project: web\n    role: app-developer\n"}}))
	g := &groupMappingServiceImpl{Store: ts, KubeClient: c}
	// Nobody is on the request yet.
	require.NoError(t, g.SyncUserGroupMappings(context.Background(), "ada", []string{"leads"}))
	p := &v1alpha1.Project{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-retail", Name: "web"}, p))
	require.Len(t, p.Spec.Members, 1)
	require.Equal(t, "ada", p.Spec.Members[0].Subject.Name)
}
