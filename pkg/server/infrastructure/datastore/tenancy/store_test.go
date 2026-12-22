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

package tenancy

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
)

// shop is VelaUX's datastore as an install has it: project shop with envs dev (on the hub) and prod (on eu), a
// custom role and a platform admin.
func shop(t *testing.T) (context.Context, client.Client, datastore.DataStore) {
	t.Helper()
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	for _, e := range []datastore.Entity{
		&model.Project{Name: "shop", Alias: "Shop", Owner: "ann", Namespace: "shop"},
		&model.Env{Name: "dev", Alias: "Development", Project: "shop", Namespace: "shop-dev", Targets: []string{"hub-dev"}},
		&model.Env{Name: "prod", Project: "shop", Namespace: "shop-prod", Targets: []string{"eu"}},
		&model.Target{Name: "hub-dev", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "local", Namespace: "shop-dev"}},
		&model.Target{Name: "eu", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "shop"}},
		&model.ProjectUser{Username: "ann", ProjectName: "shop", UserRoles: []string{"project-admin"}},
		&model.ProjectUser{Username: "bob", ProjectName: "shop", UserRoles: []string{"app-developer", "deployer"}},
		&model.Role{Name: "deployer", Project: "shop", Permissions: []string{"app-management"}},
		&model.User{Name: "admin", UserRoles: []string{"admin"}},
	} {
		require.NoError(t, ds.Add(ctx, e))
	}
	return ctx, c, ds
}

func TestMigrateWritesTenantsOnce(t *testing.T) {
	ctx, c, ds := shop(t)
	m, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	require.Equal(t, []string{"shop"}, m.Tenants)
	require.Equal(t, []string{"shop", "dev", "prod"}, m.Projects, "named in their Tenant, holding namespaces shop, shop-dev and shop-prod")
	require.Contains(t, m.Report, "user bob holds custom role deployer in VelaUX project shop (permissions app-management): VelaUX keeps it, tenancy does not; give them a project role on Tenant shop")
	require.Contains(t, m.Report, "user admin holds VelaUX platform roles admin: there is no hub membership to map them to yet; bind them as hub admins are bound today")

	home := &corev1.Namespace{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "vela-tenant-shop"}, home), "a hub refuses a Project in a namespace that is not there")
	require.Equal(t, "shop", home.Labels[kvtenancy.LabelTenantNamespace])
	require.Equal(t, model.AutoGenDesc, kvtenancy.VelaUXSyncedDescription, "KubeVela knows a synced record by VelaUX's own mark")

	prod := &v1alpha1.Project{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "prod"}, prod))
	require.Equal(t, []v1alpha1.DestinationSelector{{Clusters: []string{"eu"}, Envs: []string{"shop"}}}, prod.Spec.AllowedDestinations)
	require.Equal(t, "shop-prod", prod.Spec.Namespace, "the env's namespace is adopted in place")

	require.NoError(t, c.Delete(ctx, prod))
	again, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	require.Equal(t, m.Projects, again.Projects, "a second start reads the record")
	require.True(t, apierrors.IsNotFound(c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "prod"}, &v1alpha1.Project{})), "and writes nothing again")
}

// migrated is shop after migration, read through the Store.
func migrated(t *testing.T) (context.Context, client.Client, *Store) {
	t.Helper()
	ctx, c, ds := shop(t)
	_, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	return ctx, c, &Store{DataStore: ds, Client: c}
}

func TestStoreReadsVelaUXRecordsFromTenants(t *testing.T) {
	ctx, _, s := migrated(t)
	p := &model.Project{Name: "shop"}
	require.NoError(t, s.Get(ctx, p))
	require.Equal(t, model.Project{BaseModel: p.BaseModel, Name: "shop", Alias: "Shop", Owner: "ann", Namespace: "shop"}, *p)

	envs, err := s.List(ctx, &model.Env{Project: "shop"}, &datastore.ListOptions{SortBy: []datastore.SortOption{{Key: "name", Order: datastore.SortOrderAscending}}})
	require.NoError(t, err)
	require.Len(t, envs, 3, "every Project is an env, the one sharing its Tenant's namespace too")
	dev := envs[0].(*model.Env)
	require.Equal(t, []interface{}{"dev", "Development", "shop-dev", []string{"hub-dev"}}, []interface{}{dev.Name, dev.Alias, dev.Namespace, dev.Targets})

	n, err := s.Count(ctx, &model.Target{Project: "shop"}, nil)
	require.NoError(t, err)
	require.Equal(t, int64(2), n)
	eu := &model.Target{Name: "eu"}
	require.NoError(t, s.Get(ctx, eu))
	require.Equal(t, &model.ClusterTarget{ClusterName: "eu", Namespace: "shop"}, eu.Cluster)

	bob := &model.ProjectUser{Username: "bob", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, bob))
	require.Equal(t, []string{"app-developer", "deployer"}, bob.UserRoles, "custom roles stay VelaUX's")

	page, err := s.List(ctx, &model.ProjectUser{ProjectName: "shop"}, &datastore.ListOptions{Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, "bob", page[0].(*model.ProjectUser).Username)

	require.ErrorIs(t, s.Get(ctx, &model.Env{Name: "gone"}), datastore.ErrRecordNotExist)
}

func TestStoreWritesVelaUXRecordsAsTenants(t *testing.T) {
	ctx, c, s := migrated(t)
	require.ErrorIs(t, s.Add(ctx, &model.Env{Name: "dev", Project: "shop", Namespace: "elsewhere"}), datastore.ErrRecordExist)

	require.NoError(t, s.Add(ctx, &model.Env{Name: "qa", Project: "shop", Namespace: "shop-qa", Targets: []string{"eu"}}))
	qa := &v1alpha1.Project{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "qa"}, qa))
	require.Equal(t, "shop-qa", qa.Spec.Namespace)
	require.Equal(t, []v1alpha1.DestinationSelector{{Clusters: []string{"eu"}, Envs: []string{"shop"}}}, qa.Spec.AllowedDestinations)

	require.NoError(t, s.Put(ctx, &model.Target{Name: "eu", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu-west", Namespace: "shop"}}))
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "qa"}, qa))
	require.Equal(t, []v1alpha1.DestinationSelector{{Clusters: []string{"eu-west"}, Envs: []string{"shop"}}}, qa.Spec.AllowedDestinations, "an env follows its target")

	require.NoError(t, s.Put(ctx, &model.ProjectUser{Username: "bob", ProjectName: "shop", UserRoles: []string{"project-viewer"}}))
	require.NoError(t, s.Add(ctx, &model.ProjectUser{Username: "cat", ProjectName: "shop", UserRoles: []string{"app-developer"}}))
	tenant := &v1alpha1.Tenant{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "shop"}, tenant))
	require.ElementsMatch(t, []v1alpha1.Member{
		{Role: v1alpha1.ProjectRoleAdmin, Subject: rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: "ann"}},
		{Role: v1alpha1.ProjectRoleViewer, Subject: rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: "bob"}},
		{Role: v1alpha1.ProjectRoleDeveloper, Subject: rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: "cat"}},
	}, tenant.Spec.Members)
	_, kept := tenant.Annotations[kvtenancy.AnnotationVelaUXMemberRoles]
	require.False(t, kept, "bob's custom role went with his change")

	require.NoError(t, s.Add(ctx, &model.ProjectUser{Username: "dan", ProjectName: "shop", GroupRoles: []string{"project-viewer"}}))
	dan := &model.ProjectUser{Username: "dan", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, dan))
	require.Equal(t, []string{"project-viewer"}, dan.GroupRoles, "roles through groups stay VelaUX's until sign-in sets them again")

	require.NoError(t, s.Delete(ctx, &model.Env{Name: "qa"}))
	require.True(t, apierrors.IsNotFound(c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "qa"}, &v1alpha1.Project{})))

	require.NoError(t, s.Add(ctx, &model.Project{Name: "blog", Owner: "cat", Namespace: "blog"}))
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-blog", Name: "blog"}, &v1alpha1.Project{}), "a project given a namespace shares it with its Tenant's one Project")
	blog := &v1alpha1.Tenant{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "blog"}, blog))
	require.Equal(t, "blog", blog.Spec.Namespace)
	require.NoError(t, s.Delete(ctx, &model.Project{Name: "blog"}))
	require.True(t, apierrors.IsNotFound(c.Get(ctx, client.ObjectKey{Name: "blog"}, &v1alpha1.Tenant{})))
	require.True(t, apierrors.IsNotFound(c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-blog", Name: "blog"}, &v1alpha1.Project{})))
}

func TestStoreLeavesOtherTablesToTheDatastore(t *testing.T) {
	ctx, _, s := migrated(t)
	require.NoError(t, s.Add(ctx, &model.Application{Name: "web", Project: "shop"}))
	app := &model.Application{Name: "web"}
	require.NoError(t, s.DataStore.Get(ctx, app))
	require.Equal(t, "shop", app.Project)

	require.NoError(t, s.Put(ctx, &model.Project{Name: "shop", Alias: "The Shop", Owner: "ann", Namespace: "shop"}))
	old := &model.Project{Name: "shop"}
	require.NoError(t, s.DataStore.Get(ctx, old))
	require.Equal(t, "Shop", old.Alias, "the datastore's own records stay as they were")
}

func TestStoreReadsAnEnvInItsProjectsOwnNamespace(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	require.NoError(t, ds.Add(ctx, &model.Project{Name: "default", Owner: "admin", Namespace: "default"}))
	require.NoError(t, ds.Add(ctx, &model.Env{Name: "default", Project: "default", Namespace: "default"}))
	_, err = Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	s := &Store{DataStore: ds, Client: c}

	envs, err := s.List(ctx, &model.Env{Project: "default"}, nil)
	require.NoError(t, err)
	require.Len(t, envs, 1, "VelaUX's own default env shares its project's namespace")
	require.Equal(t, "default", envs[0].(*model.Env).Namespace)

	require.NoError(t, s.Delete(ctx, &model.Env{Name: "default"}))
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "default"}, &v1alpha1.Tenant{}), "the Tenant keeps its namespace")
	envs, err = s.List(ctx, &model.Env{Project: "default"}, nil)
	require.NoError(t, err)
	require.Empty(t, envs)
	require.NoError(t, s.Add(ctx, &model.Env{Name: "default", Project: "default", Namespace: "default"}), "and it can be an env again")
}

func TestAMemberWhoMayOnlyAssumeIsAMemberAndKeepsIt(t *testing.T) {
	ctx, c, s := migrated(t)
	tenant := &v1alpha1.Tenant{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "shop"}, tenant))
	eve := rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: "eve"}
	tenant.Spec.Members = append(tenant.Spec.Members, v1alpha1.Member{Subject: eve, Assume: []v1alpha1.ProjectRole{v1alpha1.ProjectRoleDeveloper}})
	require.NoError(t, c.Update(ctx, tenant))

	pu := &model.ProjectUser{Username: "eve", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, pu), "listed though she holds nothing standing")
	require.Empty(t, pu.UserRoles)

	require.NoError(t, s.Put(ctx, &model.ProjectUser{Username: "eve", ProjectName: "shop", UserRoles: []string{"project-viewer"}}))
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "shop"}, tenant))
	var hers []v1alpha1.Member
	for _, m := range tenant.Spec.Members {
		if m.Subject.Name == "eve" {
			hers = append(hers, m)
		}
	}
	require.ElementsMatch(t, []v1alpha1.Member{
		{Subject: eve, Assume: []v1alpha1.ProjectRole{v1alpha1.ProjectRoleDeveloper}},
		{Subject: eve, Role: v1alpha1.ProjectRoleViewer},
	}, hers, "a VelaUX role change leaves what she may assume")
}

func TestMigrateTakesOnlyWhatVelaUXMade(t *testing.T) {
	ctx, c, ds := shop(t)
	for _, e := range []datastore.Entity{
		&model.Env{Name: model.AutoGenEnvNamePrefix + "orders", Project: "shop", Namespace: "orders", Description: model.AutoGenDesc,
			Targets: []string{model.AutoGenTargetNamePrefix + "eu-orders"}},
		&model.Target{Name: model.AutoGenTargetNamePrefix + "eu-orders", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "orders"}},
	} {
		require.NoError(t, ds.Add(ctx, e))
	}
	m, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	require.Equal(t, []string{"shop", "dev", "prod"}, m.Projects, "the env synced from namespace orders is left out")
	require.Contains(t, m.Report, "env "+model.AutoGenEnvNamePrefix+"orders (namespace orders) was synced from its Applications, not made in VelaUX: run vela access migrate for it")
	require.Contains(t, m.Report, "target "+model.AutoGenTargetNamePrefix+"eu-orders was synced from Applications, not made in VelaUX: run vela access migrate for it")
}

func TestTenancyWaitsForAMigration(t *testing.T) {
	ctx, c, ds := shop(t)
	on, why, err := Ready(ctx, c, "vela-system", false)
	require.NoError(t, err)
	require.False(t, on, "nothing migrated: VelaUX stays on its datastore")
	require.Contains(t, why, "--tenancy-migrate")

	platform, _ := kvtenancy.PlatformObjects()
	require.NoError(t, c.Create(ctx, platform))
	on, _, _ = Ready(ctx, c, "vela-system", false)
	require.False(t, on, "the Platform Tenant is KubeVela's own, not a migration")

	on, _, _ = Ready(ctx, c, "vela-system", true)
	require.True(t, on, "--tenancy-migrate migrates")

	_, err = Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	on, _, _ = Ready(ctx, c, "vela-system", false)
	require.True(t, on, "once migrated, it stays on")

	ctx, c, _ = shop(t)
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "migrated"}}))
	on, _, _ = Ready(ctx, c, "vela-system", false)
	require.True(t, on, "Tenants written by vela access migrate")
}

func TestEnvNamesStayUniqueAcrossTenants(t *testing.T) {
	ctx, c, s := migrated(t)
	for _, o := range []client.Object{
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "blog"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-blog", Name: "prod"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-blog", Name: "edge"}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "news"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-news", Name: "edge"}},
	} {
		require.NoError(t, c.Create(ctx, o))
	}
	envs, err := s.List(ctx, &model.Env{}, nil)
	require.NoError(t, err)
	byName := map[string]string{}
	for _, e := range envs {
		v := e.(*model.Env)
		require.NotContains(t, byName, v.Name, "env names are VelaUX's keys")
		byName[v.Name] = v.Project + " " + v.Namespace
	}
	require.Equal(t, "shop shop-prod", byName["prod"], "the env VelaUX made keeps its name")
	require.Equal(t, "blog blog-prod", byName["blog-prod"], "a name another env holds becomes the namespace")
	require.Equal(t, "blog blog-edge", byName["blog-edge"], "and so does one two Projects share")
	require.Equal(t, "news news-edge", byName["news-edge"])

	got := &model.Env{Name: "blog-prod"}
	require.NoError(t, s.Get(ctx, got), "and reads back by it")
	require.Equal(t, "blog-prod", got.Namespace)
}

func TestAProjectGivenNoNamespaceUsesItsTenants(t *testing.T) {
	ctx, c, s := migrated(t)
	for _, ns := range []string{"", "vela-tenant-news"} {
		require.NoError(t, s.Add(ctx, &model.Project{Name: "news", Owner: "cat", Namespace: ns}))
		var pl v1alpha1.ProjectList
		require.NoError(t, c.List(ctx, &pl, client.InNamespace("vela-tenant-news")))
		require.Empty(t, pl.Items, "no Project is made for it")
		p := &model.Project{Name: "news"}
		require.NoError(t, s.Get(ctx, p))
		require.Equal(t, "vela-tenant-news", p.Namespace)
		require.NoError(t, s.Delete(ctx, &model.Project{Name: "news"}))
	}
}

func TestAProjectsNamespaceIsTheOneItsTenantClaimed(t *testing.T) {
	ctx, c, s := migrated(t)
	tn := &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "late"}, Spec: v1alpha1.TenantSpec{Namespace: "shop"},
		Status: v1alpha1.TenantStatus{Namespace: "vela-tenant-late"}}
	require.NoError(t, c.Create(ctx, tn))
	p := &model.Project{Name: "late"}
	require.NoError(t, s.Get(ctx, p))
	require.Equal(t, "vela-tenant-late", p.Namespace, "shop is another Tenant's")
}

func TestASyncedEnvIsVelaUXsAloneUntilItsNamespaceIsMigrated(t *testing.T) {
	ctx, c, s := migrated(t)
	synced := func() *model.Env {
		return &model.Env{Name: "syc-orders", Project: "shop", Namespace: "orders", Description: model.AutoGenDesc, Targets: []string{"syc-eu-orders"}}
	}
	count := func() int {
		var pl v1alpha1.ProjectList
		require.NoError(t, c.List(ctx, &pl))
		return len(pl.Items)
	}
	before := count()
	require.NoError(t, s.Add(ctx, &model.Target{Name: "syc-eu-orders", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "orders"}}))
	require.NoError(t, s.Add(ctx, synced()))
	require.Equal(t, before, count(), "the sync adopts nothing")
	tn := &v1alpha1.Tenant{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "shop"}, tn))
	require.NotContains(t, tn.Annotations[kvtenancy.AnnotationVelaUXTargets], "syc-")

	got := &model.Env{Name: "syc-orders"}
	require.NoError(t, s.Get(ctx, got), "VelaUX still shows it")
	require.Equal(t, "orders", got.Namespace)
	require.NoError(t, s.Get(ctx, &model.Target{Name: "syc-eu-orders"}))
	again := synced()
	again.Alias = "Orders"
	require.NoError(t, s.Put(ctx, again))
	require.NoError(t, s.Get(ctx, got))
	require.Equal(t, "Orders", got.Alias)

	require.NoError(t, s.Add(ctx, &model.Env{Name: "eu", Project: "shop", Namespace: "shop-eu", Targets: []string{"syc-eu-orders"}}))
	eu := &v1alpha1.Project{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "eu"}, eu))
	require.Equal(t, []v1alpha1.DestinationSelector{{Clusters: []string{"eu"}, Envs: []string{"orders"}}}, eu.Spec.AllowedDestinations, "an env may use a synced target")

	require.NoError(t, c.Create(ctx, kvtenancy.AdoptingProject("orders", "risk")))
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "risk"}}))
	envs, err := s.List(ctx, &model.Env{Namespace: "orders"}, nil)
	require.NoError(t, err)
	require.Len(t, envs, 1)
	require.Equal(t, "risk", envs[0].(*model.Env).Project, "once a Project holds the namespace, it is the env")
	require.ErrorIs(t, s.Add(ctx, &model.Env{Name: "mine", Project: "shop", Namespace: "orders"}), datastore.ErrRecordExist)
}

func TestAProjectThatHoldsNoNamespaceIsNoEnv(t *testing.T) {
	ctx, c, s := migrated(t)
	p := kvtenancy.AdoptingProject("shop-dev", "risk")
	p.Status.Phase = v1alpha1.NamespaceConflict
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "risk"}}))
	require.NoError(t, c.Create(ctx, p))
	envs, err := s.List(ctx, &model.Env{Namespace: "shop-dev"}, nil)
	require.NoError(t, err)
	require.Len(t, envs, 1)
}
