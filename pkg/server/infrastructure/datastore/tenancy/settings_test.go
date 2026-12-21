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
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

func TestTenantSettingsShowOnlyWhatThePersonReachesAndMayChange(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	// cat may update retail (its own admin, say) but not acme above it.
	s.Allowed = func(verb, resource, name string) bool {
		return (verb == "update" && resource == "tenants" && name == "retail") || (verb == "create" && resource == "projects")
	}

	got, err := s.TenantSettings(ctx, "cat", nil, false, "retail")
	require.NoError(t, err)
	require.Equal(t, []string{"Acme", "Retail"}, got.Path)
	require.Equal(t, []Child{{Name: "shop", Alias: "Shop", Projects: 1}}, got.Children)
	require.Equal(t, []string{"retail"}, got.Projects)
	require.Equal(t, Can{People: true, Children: true, Projects: true, Policies: false}, got.Can,
		"a Tenant's admins run its people and what is below it; what it may reach is acme's")

	_, err = s.TenantSettings(ctx, "cat", nil, false, "blog")
	require.ErrorIs(t, err, ErrNotReached, "cat is in no part of blog")
	_, err = s.TenantSettings(ctx, "eve", nil, true, "blog")
	require.NoError(t, err, "a platform admin reaches every Tenant")
}

func TestTenantWritesKeepWhatTheyDoNotChange(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	shop := func() *v1alpha1.Tenant {
		tn := &v1alpha1.Tenant{}
		require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: "shop"}, tn))
		return tn
	}
	tn := shop()
	tn.Spec.ProjectRoles = map[v1alpha1.ProjectRole]v1alpha1.ProjectRoleSettings{
		v1alpha1.ProjectRoleAdmin: {OperationImpact: []v1alpha1.OperationImpact{"Disruptive"}}}
	require.NoError(t, s.Client.Update(ctx, tn))

	admins := []v1alpha1.TenantAdmin{{Subject: rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "ann"}}}
	require.NoError(t, s.SetPeople(ctx, "ann", nil, "shop", admins, []v1alpha1.Member{user("cat"), user("dan")}))
	require.Equal(t, admins, shop().Spec.Admins)
	require.Len(t, shop().Spec.Members, 2)

	dev := &v1alpha1.SessionLimits{MaxDuration: metav1.Duration{Duration: 15 * time.Minute}, RequireReason: true}
	require.NoError(t, s.SetPolicies(ctx, "ada", nil, "shop", Policies{
		Sessions:   map[v1alpha1.ProjectRole]*v1alpha1.SessionLimits{v1alpha1.ProjectRoleDeveloper: dev},
		Attributes: map[string]string{"costCentre": "retail-42"}}))
	got := shop()
	require.Equal(t, dev, got.Spec.ProjectRoles[v1alpha1.ProjectRoleDeveloper].Sessions)
	require.Equal(t, []v1alpha1.OperationImpact{"Disruptive"}, got.Spec.ProjectRoles[v1alpha1.ProjectRoleAdmin].OperationImpact,
		"a role's other settings stay")
	require.Equal(t, "retail-42", got.Spec.Attributes["costCentre"])
	require.Len(t, got.Spec.Members, 2, "policies leave the people alone")

	require.ErrorIs(t, s.Remove(ctx, "ann", nil, "retail", &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "games"}}), ErrNotReached,
		"only a Tenant's own children are removed through it")
	require.NoError(t, s.AddChild(ctx, "ann", nil, "retail", "outlet", "Outlet"))
	require.NoError(t, s.Remove(ctx, "ann", nil, "retail", &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "outlet"}}))
}

func TestOnlyHubAdminsChooseThePlatformsPeople(t *testing.T) {
	ctx, s := acme(t)
	platform, project := kvtenancy.PlatformObjects()
	platform.Spec.Admins = []v1alpha1.TenantAdmin{{Subject: rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "ann"}}}
	require.NoError(t, s.Client.Create(ctx, platform))
	require.NoError(t, s.Client.Create(ctx, project))
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	// ann may update the Platform by name and create Projects, as its admin; only a hub admin updates every Tenant.
	s.Allowed = func(verb, resource, name string) bool {
		return (verb == "update" && name == platform.Name) || (verb == "create" && resource == "projects")
	}

	tenants, err := s.Tenants(ctx, "eve", nil, true)
	require.NoError(t, err)
	for _, tn := range tenants {
		require.Equal(t, tn.Name == platform.Name, tn.Platform, "only the Platform is marked: %s", tn.Name)
	}

	got, err := s.TenantSettings(ctx, "ann", nil, false, platform.Name)
	require.NoError(t, err)
	require.True(t, got.Platform)
	require.Equal(t, Can{}, got.Can, "the Platform's people are a hub admin's, and nothing goes under it")
}
