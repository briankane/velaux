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

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
)

func user(name string) v1alpha1.Member {
	return v1alpha1.Member{Subject: rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: name}, Role: "developer"}
}

// acme is a hub with tenants acme > retail > shop, acme > blog and studio > games: acme owns a project of its own
// besides its home, retail and studio own only their homes.
func acme(t *testing.T) (context.Context, *Store) {
	ctx := context.Background()
	tenant := func(name, parent, alias string, members ...v1alpha1.Member) *v1alpha1.Tenant {
		return &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: name, Annotations: map[string]string{kvtenancy.AnnotationAlias: alias}},
			Spec: v1alpha1.TenantSpec{Parent: parent, Members: members, Namespace: name}}
	}
	project := func(name, tenant string, members ...v1alpha1.Member) *v1alpha1.Project {
		p := kvtenancy.AdoptingProject(name, tenant)
		p.Spec.Members = members
		return p
	}
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		tenant("acme", "", "Acme"), project("acme", "acme"), project("acme-tools", "acme"),
		tenant("retail", "acme", "Retail"), project("retail", "retail"),
		tenant("shop", "retail", "Shop", user("cat")), project("shop", "shop"), project("shop-dev", "shop"),
		tenant("blog", "acme", "Blog"), project("blog", "blog"), project("blog-live", "blog", user("dan")),
		tenant("studio", "", "Studio"), project("studio", "studio"),
		tenant("solo", "", "Solo", user("cat")), project("solo", "solo"),
		tenant("games", "studio", "Games", user("cat")), project("games", "games"),
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	return ctx, &Store{DataStore: ds, Client: c}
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

func TestATenantIsATenantWithChildrenAndALeafIsAProject(t *testing.T) {
	ctx, s := acme(t)
	require.ElementsMatch(t, []string{"acme", "shop", "blog", "games", "solo"}, names(t, s, ctx),
		"retail and studio own only their homes, so they are tenants alone; acme owns acme-tools, so it is a project too")
}

func TestATenantNarrowsTheProjectsListed(t *testing.T) {
	ctx, s := acme(t)
	require.ElementsMatch(t, []string{"acme", "shop", "blog"}, names(t, s, WithTenant(ctx, "acme")))
	require.ElementsMatch(t, []string{"shop"}, names(t, s, WithTenant(ctx, "retail")))
	require.ElementsMatch(t, []string{"games"}, names(t, s, WithTenant(ctx, "studio")))
	require.Empty(t, names(t, s, WithTenant(ctx, "nobody")))

	p := &model.Project{Name: "games"}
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
	require.Equal(t, []string{"acme", "retail", "solo", "studio"}, offered("cat", false),
		"a member of shop reaches retail and acme above it; solo, with no parent and no children, is its own tenant")
	require.Equal(t, []string{"acme"}, offered("dan", false), "a member of a Project reaches its tenant's parents")
	require.Empty(t, offered("eve", false))
	require.Equal(t, []string{"acme", "retail", "solo", "studio"}, offered("eve", true), "a platform admin is offered every tenant")

	ts, err := s.Tenants(ctx, "cat", nil, false)
	require.NoError(t, err)
	require.Equal(t, []string{"Acme", "Retail"}, ts[1].Path)
	require.ElementsMatch(t, []string{"shop"}, ts[1].Projects)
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
	require.ElementsMatch(t, []string{"shop", "games", "solo"}, member(ctx))
	require.ElementsMatch(t, []string{"shop"}, member(WithTenant(ctx, "acme")))
	require.ElementsMatch(t, []string{"games"}, member(WithTenant(ctx, "studio")))
}

func TestAHubWithNoNestedTenantsOffersNone(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "shop"}, Spec: v1alpha1.TenantSpec{Members: []v1alpha1.Member{user("cat")}}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "blog"}, Spec: v1alpha1.TenantSpec{Members: []v1alpha1.Member{user("cat")}}},
	).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	ts, err := (&Store{DataStore: ds, Client: c}).Tenants(ctx, "cat", nil, true)
	require.NoError(t, err)
	require.Empty(t, ts, "projects alone need no switcher")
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
		require.NoError(t, s.Client.Update(ctx, tn))
	}
	us, err := s.List(ctx, &model.ProjectUser{ProjectName: "shop"}, nil)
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

	require.NoError(t, s.Put(ctx, &model.ProjectUser{ProjectName: "shop", Username: "sue", UserRoles: []string{"project-admin"}, GroupRoles: []string{"project-viewer"}}))
	shop := &v1alpha1.Tenant{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: "shop"}, shop))
	require.Len(t, shop.Spec.Members, 1, "signing in makes an admin no member")
	require.ErrorContains(t, s.Delete(ctx, &model.ProjectUser{ProjectName: "shop", Username: "tim"}), "Tenant settings")
	require.NoError(t, s.Delete(ctx, &model.ProjectUser{ProjectName: "shop", Username: "cat"}), "their membership goes")
}
