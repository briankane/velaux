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
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/chart/charttest"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/utils"
)

func user(name string) v1alpha1.Member {
	return v1alpha1.Member{Subject: rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: name}, Role: "developer"}
}

// acme is a hub with Tenants acme > retail > shop, acme > blog, studio > games and solo; studio has no project itself.
func acme(t *testing.T) (context.Context, *Store) {
	ctx := context.Background()
	tenant := func(name, parent, alias string, members ...v1alpha1.Member) *v1alpha1.Tenant {
		return &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: map[string]string{kvtenancy.AnnotationAlias: alias}},
			Spec: v1alpha1.TenantSpec{Parent: parent, Members: members, Namespace: name}}
	}
	project := func(tenant, name string, members ...v1alpha1.Member) *v1alpha1.Project {
		return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: kvtenancy.TenantNamespace(tenant), Name: name}, Spec: v1alpha1.ProjectSpec{Members: members}}
	}
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		tenant("acme", "", "Acme"), project("acme", "tools"),
		tenant("retail", "acme", "Retail"), project("retail", "store"),
		tenant("shop", "retail", "Shop", user("cat")), project("shop", "web"), project("shop", "dev"),
		tenant("blog", "acme", "Blog"), project("blog", "live", user("dan")),
		tenant("studio", "", "Studio"),
		tenant("solo", "", "Solo", user("cat")), project("solo", "one"),
		tenant("games", "studio", "Games", user("cat")), project("games", "arena"),
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	return ctx, &Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c}
}

func names(t *testing.T, s *Store, ctx context.Context) []string {
	ps, err := s.List(ctx, &model.Project{}, nil)
	require.NoError(t, err)
	var out []string
	for _, p := range ps {
		out = append(out, p.(*model.Project).Name)
	}
	return out
}

func TestEveryProjectIsAProjectAndNoTenantIs(t *testing.T) {
	ctx, s := acme(t)
	require.ElementsMatch(t, []string{"tools", "store", "web", "dev", "live", "one", "arena"}, names(t, s, ctx))
}

func TestATenantNarrowsTheProjectsListed(t *testing.T) {
	ctx, s := acme(t)
	require.ElementsMatch(t, []string{"tools", "store", "web", "dev", "live"}, names(t, s, WithTenant(ctx, "acme")))
	require.ElementsMatch(t, []string{"store", "web", "dev"}, names(t, s, WithTenant(ctx, "retail")))
	require.ElementsMatch(t, []string{"arena"}, names(t, s, WithTenant(ctx, "studio")))
	require.Empty(t, names(t, s, WithTenant(ctx, "nobody")))

	p := &model.Project{Name: "arena"}
	require.NoError(t, s.Get(WithTenant(ctx, "acme"), p), "the scope narrows lists, never a lookup")
}

func TestAPersonIsOfferedEveryTenantTheyReachInside(t *testing.T) {
	ctx, s := acme(t)
	offered := func(user string, admin bool) []string {
		ts, err := s.Tenants(ctx, user, nil, admin)
		require.NoError(t, err)
		var out []string
		for _, t := range ts {
			out = append(out, t.Name)
		}
		return out
	}
	require.Equal(t, []string{"acme", "retail", "shop", "solo", "studio", "games"}, offered("cat", false),
		"a member of shop reaches it, and retail and acme above it")
	require.Equal(t, []string{"acme", "blog"}, offered("dan", false), "a member of a Project reaches its Tenant and those above")
	require.Empty(t, offered("eve", false))
	require.Equal(t, []string{"acme", "blog", "retail", "shop", "solo", "studio", "games"}, offered("eve", true), "a platform admin is offered every tenant")

	ts, err := s.Tenants(ctx, "cat", nil, false)
	require.NoError(t, err)
	require.Equal(t, []string{"Acme", "Retail"}, ts[1].Path)
	require.Equal(t, []string{"dev", "store", "web"}, ts[1].Projects)
}

func TestATenantNarrowsAPersonsProjects(t *testing.T) {
	ctx, s := acme(t)
	member := func(ctx context.Context) []string {
		us, err := s.List(ctx, &model.ProjectUser{Username: "cat"}, nil)
		require.NoError(t, err)
		var out []string
		for _, u := range us {
			out = append(out, u.(*model.ProjectUser).ProjectName)
		}
		return out
	}
	require.ElementsMatch(t, []string{"web", "dev", "arena", "one"}, member(ctx), "a Tenant's members are in each of its projects")
	require.ElementsMatch(t, []string{"web", "dev"}, member(WithTenant(ctx, "acme")))
	require.ElementsMatch(t, []string{"arena"}, member(WithTenant(ctx, "studio")))
}

func TestTenantsWithNoneBelowThemAreOffered(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "shop"}, Spec: v1alpha1.TenantSpec{Members: []v1alpha1.Member{user("cat")}}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "blog"}},
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	ts, err := (&Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c}).Tenants(ctx, "cat", nil, false)
	require.NoError(t, err)
	require.Len(t, ts, 1)
	require.Equal(t, "shop", ts[0].Name)
}

func TestATenantsAdminsAreAdminsOfItsProjects(t *testing.T) {
	ctx, s := acme(t)
	admin := func(kind, name string, assume bool) v1alpha1.TenantAdmin {
		return v1alpha1.TenantAdmin{Subject: rbacv1.Subject{Kind: kind, APIGroup: rbacv1.GroupName, Name: name}, Assume: assume}
	}
	for name, admins := range map[string][]v1alpha1.TenantAdmin{
		"acme": {admin("User", "ann", false)},
		"shop": {admin("User", "sue", false), admin("User", "tim", true), admin("User", "cat", false), admin("Group", "ops", false)},
	} {
		tn := &v1alpha1.Tenant{}
		require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: name}, tn))
		tn.Spec.Admins = admins
		require.NoError(t, s.Admin.Update(ctx, tn))
	}
	us, err := s.List(ctx, &model.ProjectUser{ProjectName: "web"}, nil)
	require.NoError(t, err)
	got := map[string][]string{}
	for _, u := range us {
		got[u.(*model.ProjectUser).Username] = u.(*model.ProjectUser).UserRoles
	}
	require.Equal(t, map[string][]string{
		"ann": {"project-admin"},                  // an admin above
		"sue": {"project-admin"},                  // its own
		"tim": nil,                                // only during a session
		"cat": {"app-developer", "project-admin"}, // a member too
	}, got)

	ctx = utils.AsVelaUXAdmin(ctx) // as at a sign-in
	members := func() []v1alpha1.Member {
		p := &v1alpha1.Project{}
		require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "web"}, p))
		return p.Spec.Members
	}
	require.NoError(t, s.Put(ctx, &model.ProjectUser{ProjectName: "web", Username: "sue", UserRoles: []string{"project-admin"}, GroupRoles: []string{"project-viewer"}}))
	require.Empty(t, members(), "signing in makes an admin no member")
	for _, name := range []string{"tim", "cat"} {
		require.ErrorContains(t, s.Delete(ctx, &model.ProjectUser{ProjectName: "web", Username: name}), "Tenant settings")
	}
	require.NoError(t, s.Put(ctx, &model.ProjectUser{ProjectName: "web", Username: "cat", UserRoles: []string{"app-developer", "project-admin", "project-viewer"}}))
	require.Len(t, members(), 1, "a role given in the project is the project's; those from the Tenant stay the Tenant's")
	require.NoError(t, s.Delete(ctx, &model.ProjectUser{ProjectName: "web", Username: "cat"}))
	require.Empty(t, members())
}

func TestATenantsPeopleReachThoseBelowIt(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "acme"}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "shop"}, Spec: v1alpha1.TenantSpec{Parent: "acme", Admins: []v1alpha1.TenantAdmin{{Subject: user("cat").Subject, Assume: true}}}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "till"}, Spec: v1alpha1.TenantSpec{Parent: "shop"}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "blog"}, Spec: v1alpha1.TenantSpec{Parent: "acme"}},
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	ts, err := (&Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c}).Tenants(ctx, "cat", nil, false)
	require.NoError(t, err)
	got := make([]string, 0, len(ts))
	for _, x := range ts {
		got = append(got, x.Name)
	}
	require.Equal(t, []string{"acme", "shop", "till"}, got)
}

func TestTemplatesAreShownToHubAdminsAloneAndSettingsToNobody(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "shop"}, Spec: v1alpha1.TenantSpec{Admins: []v1alpha1.TenantAdmin{{Subject: user("cat").Subject}}}},
		&configv1alpha1.Config{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-shop", Name: "keys"}},
		&configv1alpha1.ConfigTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-shop", Name: "registry"}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "vela-system"}},
		&configv1alpha1.Config{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "tenancy"}},
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	s := &Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c, As: func(string, []string) (client.Client, error) { return c, nil }, Allowed: func(string, string, string) bool { return true }}
	kinds := func(who string, admin bool) []string {
		items, _, err := s.Readables(ctx, who, nil, admin, "shop", "")
		require.NoError(t, err)
		var out []string
		for _, x := range items {
			out = append(out, x.Kind)
		}
		return out
	}
	require.Equal(t, []string{KindConfig}, kinds("cat", false))
	require.Equal(t, []string{KindConfig, KindTemplate}, kinds("eve", true))
}
