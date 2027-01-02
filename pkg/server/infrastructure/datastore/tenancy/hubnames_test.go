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

	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"

	"github.com/kubevela/velaux/pkg/chart/charttest"
	"github.com/kubevela/velaux/pkg/server/domain/hubidentity"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/utils"
)

func TestMembersAreKeptUnderTheNameTheHubKnows(t *testing.T) {
	hubidentity.Connectors = map[string]hubidentity.Connector{"corp": {UsernameClaim: "email"}}
	t.Cleanup(func() { hubidentity.Connectors = nil })
	ctx, c, ds := shop(t)
	_, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	s := &Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c}
	ann := &model.ProjectUser{Username: "ann", ProjectName: "shop", UserRoles: []string{"project-viewer"}}
	require.ErrorContains(t, s.Put(ctx, ann), "forbidden", "a write nobody asked for is no admin's")
	ctx = utils.AsVelaUXAdmin(ctx) // as at a sign-in
	for name, onHub := range map[string]string{"ann": "", "bob": "oidc:bob", "cat": "oidc:cat"} {
		require.NoError(t, ds.Add(ctx, &model.User{Name: name, HubName: onHub, HubNameVia: "corp"}))
	}
	project := func() *v1alpha1.Project {
		var ps v1alpha1.ProjectList
		require.NoError(t, c.List(ctx, &ps))
		require.Len(t, ps.Items, 1)
		return &ps.Items[0]
	}
	onHub := func() map[string]v1alpha1.ProjectRole {
		out := map[string]v1alpha1.ProjectRole{}
		for _, m := range project().Spec.Members {
			out[m.Subject.Name] = m.Role
		}
		return out
	}

	require.NoError(t, s.Add(ctx, &model.ProjectUser{Username: "cat", ProjectName: "shop", UserRoles: []string{"app-developer", "deployer"}}))
	require.Equal(t, map[string]v1alpha1.ProjectRole{"ann": "admin", "bob": "developer", "oidc:cat": "developer"}, onHub(), "only somebody new is under their hub name")
	cat := &model.ProjectUser{Username: "cat", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, cat))
	require.ElementsMatch(t, []string{"app-developer", "deployer"}, cat.UserRoles)

	bob := &model.ProjectUser{Username: "bob", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, bob))
	bob.UserRoles = []string{"project-viewer"}
	require.NoError(t, s.Put(ctx, bob))
	require.Equal(t, v1alpha1.ProjectRole("viewer"), onHub()["bob"], "one there under their old name stays until they are moved")
	require.NotContains(t, onHub(), "oidc:bob")

	p := project()
	p.Spec.Members = append(p.Spec.Members, v1alpha1.Member{Role: "developer", Subject: rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "oidc:bob"}})
	require.NoError(t, c.Update(ctx, p))
	all, err := s.List(ctx, &model.ProjectUser{ProjectName: "shop"}, nil)
	require.NoError(t, err)
	require.Len(t, all, 3, "somebody named both ways is one member")
	require.NoError(t, s.Get(ctx, bob))
	require.ElementsMatch(t, []string{"project-viewer", "app-developer"}, bob.UserRoles)

	require.NoError(t, s.Delete(ctx, cat))
	require.NotContains(t, onHub(), "oidc:cat")
}

func TestAUserPickedForATenantIsTheHubs(t *testing.T) {
	n := hubNames{onHub: map[string]string{"bob": "oidc:bob"}}
	for _, c := range []struct {
		in   rbacv1.Subject
		want string
	}{
		{rbacv1.Subject{Kind: rbacv1.UserKind, Name: "bob"}, "oidc:bob"},
		{rbacv1.Subject{Kind: rbacv1.UserKind, Name: "oidc:bob"}, "oidc:bob"},
		{rbacv1.Subject{Kind: rbacv1.UserKind, Name: "ann"}, "ann"},
		{rbacv1.Subject{Kind: rbacv1.GroupKind, Name: "bob"}, "bob"},
	} {
		n.subject(&c.in)
		require.Equal(t, c.want, c.in.Name)
	}
}
