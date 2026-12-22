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

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
)

const (
	web, rds, pg, objects = "vela:definitions:components:vela-system.webservice", "vela:definitions:components:vela-system.aws-rds",
		"vela:definitions:components:vela-system.postgres", "vela:definitions:components:vela-system.k8s-objects"
	databases, kubeRead, kubeWrite, kubeAll = "vela:definitions:category:databases", "vela:packages:kube-5a8b8be1:read", "vela:packages:kube-5a8b8be1:write", "vela:packages:kube-5a8b8be1:all"
	get, apply, del                         = "vela:packages:kube-5a8b8be1:functions:Get", "vela:packages:kube-5a8b8be1:functions:Apply", "vela:packages:kube-5a8b8be1:functions:Delete"
)

// catalogued is acme's hub with a few definitions and a package, whose default gives every project what def names.
func catalogued(t *testing.T, def string) (context.Context, *Store) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	s.Allowed = func(string, string, string) bool { return true }
	role := func(name string, labels map[string]string, shown, group, resource string, verb string, things ...string) {
		if labels == nil {
			labels = map[string]string{}
		}
		labels[roles.LabelManaged] = "true"
		r := &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: name, Labels: labels}, Rules: []rbacv1.PolicyRule{{Verbs: []string{verb}, APIGroups: []string{group}, Resources: []string{resource}, ResourceNames: things}}}
		if shown != "" {
			r.Annotations = map[string]string{roles.AnnotationName: shown}
		}
		require.NoError(t, s.Client.Create(ctx, r))
	}
	core, cue, comps, fns := roles.GroupCore, roles.GroupCue, "componentdefinitions", roles.ResourceFunctions
	def1 := func(name, n string, more map[string]string) {
		l := map[string]string{roles.LabelKind: "componentdefinition"}
		for k, v := range more {
			l[k] = v
		}
		role(name, l, "vela-system/"+n, core, comps, "use", "vela-system."+n)
	}
	def1(web, "webservice", nil)
	def1(rds, "aws-rds", map[string]string{roles.LabelCategory: "databases"})
	def1(pg, "postgres", map[string]string{roles.LabelCategory: "databases"})
	def1(objects, "k8s-objects", map[string]string{roles.LabelPrivileged: "true"})
	role(databases, nil, "", core, comps, "use", "vela-system.aws-rds", "vela-system.postgres")
	role(roles.RoleDefinitionsStandard, nil, "", core, comps, "use", "vela-system.webservice", "vela-system.aws-rds", "vela-system.postgres")
	role(roles.RoleDefinitionsAll, nil, "", core, comps, "use")
	role("vela:packages:base64-1:none", nil, "vela/base64", cue, fns, "use", "vela/base64.#Encode")
	role(kubeRead, nil, "vela/kube", cue, fns, "use", "vela/kube.#Get")
	role(kubeWrite, nil, "vela/kube", cue, fns, "use", "vela/kube.#Apply", "vela/kube.#Delete")
	role(kubeAll, nil, "vela/kube", cue, fns, "use", "vela/kube.#Get", "vela/kube.#Apply", "vela/kube.#Delete")
	role(roles.RolePackagesAll, nil, "", cue, fns, "use")
	role(roles.RoleClustersAll, nil, "", roles.GroupCluster, "virtualclusters", "use")
	role(roles.RoleOperationsAll, nil, "", core, "operationtemplates", "invoke")
	require.NoError(t, s.Client.Create(ctx, &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: roles.RoleAll, Labels: map[string]string{roles.LabelManaged: "true"}},
		Rules: []rbacv1.PolicyRule{{Verbs: []string{"use", "invoke"}, APIGroups: []string{core, cue, roles.GroupCluster}, Resources: []string{"*"}}}}))
	if def != "" {
		require.NoError(t, s.Client.Create(ctx, &rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: roles.DefaultGrantBinding}, RoleRef: rbacv1.RoleRef{Kind: "ClusterRole", Name: def}}))
	}
	return ctx, s
}

func accessOf(t *testing.T, ctx context.Context, s *Store, tenant, project string) map[string]Thing {
	t.Helper()
	a, err := s.Access(ctx, "eve", nil, true, tenant, project)
	require.NoError(t, err)
	out := map[string]Thing{}
	for _, x := range a.Things {
		out[x.Role] = x
	}
	return out
}

func tenantOf(t *testing.T, ctx context.Context, s *Store, name string) *v1alpha1.Tenant {
	tn := &v1alpha1.Tenant{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: name}, tn))
	return tn
}

func TestAccessOnAHubThatGivesEverything(t *testing.T) {
	ctx, s := catalogued(t, roles.RoleAll)
	set := func(state string, things ...string) error {
		return s.SetAccess(ctx, "eve", nil, "retail", "", things, state)
	}
	all := accessOf(t, ctx, s, "retail", "")
	require.Len(t, all, 7, "each thing once, and no level or cluster among them")
	require.Equal(t, Thing{Role: objects, Kind: "componentdefinition", Name: "k8s-objects", Privileged: true, State: AccessGiven, Why: "The hub gives it to every project", AllowedAbove: true, GivenAbove: true}, all[objects])
	require.ErrorContains(t, set(AccessCanBeGiven, objects), "k8s-objects cannot be held back", "nobody can hold back what the hub gives all")

	require.NoError(t, set(AccessNotAllowed, objects))
	require.Equal(t, []string{roles.RoleClustersAll, roles.RoleOperationsAll, roles.RoleDefinitionsStandard, roles.RolePackagesAll}, tenantOf(t, ctx, s, "retail").Spec.Ceiling,
		"the widest roles that leave it out, and nothing else limited")
	after := accessOf(t, ctx, s, "retail", "")
	require.Equal(t, []string{AccessNotAllowed, AccessGiven, AccessGiven}, []string{after[objects].State, after[web].State, after[apply].State})
	require.Equal(t, []string{"#Apply", "vela/kube", "write"}, []string{after[apply].Name, after[apply].Group, after[apply].Effect})
	below := accessOf(t, ctx, s, "shop", "")[objects]
	require.Equal(t, []interface{}{AccessNotAllowed, false, "Not allowed for Retail"}, []interface{}{below.State, below.AllowedAbove, below.Why}, "it holds below, where it cannot be undone")
	require.ErrorIs(t, s.SetAccess(ctx, "eve", nil, "shop", "", []string{objects}, AccessGiven), ErrNotAllowed)
	require.Empty(t, tenantOf(t, ctx, s, "acme").Spec.Ceiling)

	require.NoError(t, set(AccessNotAllowed, del))
	require.Equal(t, []string{roles.RoleClustersAll, roles.RoleOperationsAll, roles.RoleDefinitionsStandard, kubeRead, apply}, tenantOf(t, ctx, s, "retail").Spec.Ceiling,
		"one function left out names the others of its effect")
	require.NoError(t, set(AccessNotAllowed, rds, apply))
	require.ElementsMatch(t, []string{roles.RoleClustersAll, roles.RoleOperationsAll, pg, web, kubeRead}, tenantOf(t, ctx, s, "retail").Spec.Ceiling)
	require.NoError(t, set(AccessGiven, objects, rds, apply, del))
	require.Nil(t, tenantOf(t, ctx, s, "retail").Spec.Ceiling, "with nothing left out there is no limit")
	require.Empty(t, tenantOf(t, ctx, s, "retail").Spec.Grants, "what the hub gives is not given again")
}

func TestAccessOnAHubThatGivesTheStandardSet(t *testing.T) {
	ctx, s := catalogued(t, roles.RoleDefinitionsStandard)
	require.Equal(t, AccessCanBeGiven, accessOf(t, ctx, s, "retail", "")[objects].State)
	require.NoError(t, s.SetAccess(ctx, "cat", nil, "retail", "store", []string{objects}, AccessGiven))
	p := &v1alpha1.Project{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-retail", Name: "store"}, p))
	require.Equal(t, []string{objects}, p.Spec.Grants)
	require.Equal(t, AccessCanBeGiven, accessOf(t, ctx, s, "retail", "")[objects].State, "one project has it, not all")
	has := accessOf(t, ctx, s, "retail", "store")
	require.Equal(t, []string{AccessGiven, "Given to this project"}, []string{has[objects].State, has[objects].Why})
	require.Equal(t, AccessCanBeGiven, has[apply].State)

	require.NoError(t, s.SetAccess(ctx, "cat", nil, "retail", "", []string{get, apply, del}, AccessGiven))
	require.Equal(t, []string{roles.RolePackagesAll}, tenantOf(t, ctx, s, "retail").Spec.Grants)
	given := accessOf(t, ctx, s, "retail", "store")[apply]
	require.Equal(t, []interface{}{AccessGiven, true, "Retail gives it to all its projects"}, []interface{}{given.State, given.GivenAbove, given.Why})
	require.ErrorIs(t, s.SetAccess(ctx, "cat", nil, "retail", "store", []string{apply}, AccessCanBeGiven), ErrNotAllowed)
	require.Equal(t, AccessGiven, accessOf(t, ctx, s, "shop", "")[apply].State, "a Tenant's grant reaches those below it")

	require.NoError(t, s.SetAccess(ctx, "cat", nil, "retail", "", []string{apply}, AccessNotAllowed))
	require.Equal(t, []string{kubeRead, del}, tenantOf(t, ctx, s, "retail").Spec.Grants, "what is not allowed is no longer given")
	require.NoError(t, s.SetAccess(ctx, "cat", nil, "retail", "store", []string{objects}, AccessCanBeGiven))
	require.NoError(t, s.Client.Get(ctx, client.ObjectKeyFromObject(p), p))
	require.Empty(t, p.Spec.Grants)

	_, err := s.Access(ctx, "cat", nil, false, "blog", "")
	require.ErrorIs(t, err, ErrNotReached)
	_, err = s.Access(ctx, "cat", nil, false, "retail", "arena")
	require.ErrorIs(t, err, ErrNotReached, "another Tenant's project")
}
