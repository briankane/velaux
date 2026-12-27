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
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	"github.com/oam-dev/kubevela/pkg/tenancy/grants"
)

func TestOperationsAreATreeOfTheirOwn(t *testing.T) {
	const backup, failover, postgres, data = "vela:operations:vela-system.pg-backup", "vela:operations:vela-system.pg-failover", "vela:operations:module:postgres", "vela:operations:category:database"
	operations = []roles.OperationTemplate{{Namespace: "vela-system", Name: "pg-backup", Module: "postgres", Category: "database", Impact: "safe"},
		{Namespace: "vela-system", Name: "pg-failover", Module: "postgres", Impact: "irreversible"}, {Namespace: "vela-system", Name: "restart", Module: "workflow", Impact: "safe"},
		{Namespace: "shop-web", Name: "own", Impact: "safe"}}
	defer func() { operations = nil }()
	ctx, s := generated(t, roles.FreshInstall())
	a, by := accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.Equal(t, Node{Level: Level{Tree: grants.TreeOperations, Module: "postgres", Type: "safe", Groups: []string{"database"}, Name: "pg-backup"}, Role: backup}, by[backup])
	require.Equal(t, Level{Tree: grants.TreeOperations, Module: "postgres"}, by[postgres].Level)
	require.Equal(t, Level{Tree: grants.TreeOperations}, by[roles.RoleOperationsAll].Level)
	require.True(t, by[data].Covers(by[backup].Level))
	for role := range by {
		require.NotContains(t, role, "impact", "project roles are bound to those, and nobody ticks them")
		require.NotContains(t, role, "shop-web")
	}
	require.Contains(t, a.Above, Source{Level: Level{Tree: grants.TreeOperations}, From: "the hub"}, "no access-roles Config is everything")

	require.NoError(t, tick(ctx, s, "retail", ScopeTenant, "", a.Ticked, append(a.Ticked, web, postgres, backup)...))
	tn := tenantOf(t, ctx, s, "retail")
	require.Equal(t, []string{postgres}, tn.Spec.Operations)
	require.Contains(t, tn.Spec.Grants, web)
	require.NotContains(t, tn.Spec.Grants, postgres)
	p, _ := accessAt(t, ctx, s, "retail", ScopeProject, "store")
	require.Contains(t, p.Above, Source{Level: Level{Tree: grants.TreeOperations, Module: "postgres"}, From: "Retail"})
	require.NoError(t, tick(ctx, s, "retail", ScopeProject, "store", p.Ticked, append(p.Ticked, data)...))
	require.Equal(t, []string{data}, projectOf(t, s, "retail", "store").Spec.Operations)

	limit, _ := accessAt(t, ctx, s, "retail", ScopeLimit, "")
	require.NoError(t, tick(ctx, s, "retail", ScopeLimit, "", limit.Ticked, web, backup))
	require.NotContains(t, tenantOf(t, ctx, s, "retail").Spec.Ceiling, roles.RoleOperationsAll)
	_, by = accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.NotContains(t, by, failover, "nor told of one it may not have")
}

func TestWhatRunsInNoProjectIsNotListed(t *testing.T) {
	operations = []roles.OperationTemplate{{Namespace: "vela-system", Name: "offboard", Module: "platform", Impact: "safe"}, {Namespace: "vela-system", Name: "to-gcp", Module: "storage", Impact: "safe"}}
	defer func() { operations = nil }()
	ctx, s := generated(t, roles.FreshInstall())
	for name, scope := range map[string]string{"offboard": "Tenant", "to-gcp": "Component"} {
		r := &rbacv1.ClusterRole{}
		require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: "vela:operations:vela-system." + name}, r))
		r.Labels[grants.LabelOperationScope] = scope
		require.NoError(t, s.Client.Update(ctx, r))
	}
	_, by := accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.Contains(t, by, "vela:operations:vela-system.to-gcp", "a migration is approved by the project's people")
	require.NotContains(t, by, "vela:operations:vela-system.offboard")
	require.NotContains(t, by, "vela:operations:module:platform", "nor a level with nothing else in it")
}

func projectOf(t *testing.T, s *Store, tenant, name string) *v1alpha1.Project {
	p := &v1alpha1.Project{}
	require.NoError(t, s.Client.Get(t.Context(), client.ObjectKey{Namespace: "vela-tenant-" + tenant, Name: name}, p))
	return p
}

func TestWhoOperates(t *testing.T) {
	ctx, s := generated(t, roles.FreshInstall())
	read := func(tenant, project string) *Operators {
		t.Helper()
		o, err := s.Operators(ctx, "eve", nil, true, tenant, project)
		require.NoError(t, err)
		return o
	}
	all := []string{"safe", "disruptive", "irreversible"}
	was := read("retail", "").Roles
	require.Equal(t, []OperatingRole{{Role: "admin", Run: all, Approve: all}, {Role: "developer", Run: all[:2], Approve: []string{}}, {Role: "operator", Run: all[:2], Approve: []string{}}}, was)
	now := []OperatingRole{{Role: "admin", Run: all, Approve: []string{}}, {Role: "developer", Run: all[:2], Approve: []string{}}, {Role: "operator", Run: all[:2], Approve: all[:1]}}
	require.NoError(t, s.SetOperatingRoles(ctx, "eve", nil, "retail", was, now))
	pr := tenantOf(t, ctx, s, "retail").Spec.ProjectRoles
	require.Equal(t, v1alpha1.ProjectRoleSettings{ApproveImpact: []v1alpha1.OperationImpact{}}, pr["admin"], "none, and what admins run is not written")
	require.NotContains(t, pr, v1alpha1.ProjectRole("developer"))
	require.Equal(t, now, read("retail", "").Roles)
	require.ErrorIs(t, s.SetOperatingRoles(ctx, "eve", nil, "retail", was, now), ErrAccessChanged)
	require.NoError(t, s.SetPolicies(ctx, "eve", nil, "retail", Policies{}))
	require.Equal(t, now, read("retail", "").Roles, "the policies page leaves it")
	require.NoError(t, s.SetOperatingRoles(ctx, "eve", nil, "retail", now, was))
	require.Empty(t, tenantOf(t, ctx, s, "retail").Spec.ProjectRoles, "back to following the level above")

	p := projectOf(t, s, "retail", "store")
	p.Status.Destinations = []string{"prod/retail-store", "dev/retail-store"}
	require.NoError(t, s.Client.Update(ctx, p))
	every := []string{"admin", "developer", "operator"}
	there := []OperatedCluster{{Name: "local", Roles: every}, {Name: "dev", Roles: every}, {Name: "prod", Roles: every}}
	require.Equal(t, there, read("retail", "store").Clusters)
	set := func(was, now []OperatedCluster) error {
		return s.SetOperatedClusters(ctx, "eve", nil, "retail", "store", was, now)
	}
	narrowed := []OperatedCluster{{Name: "local", Roles: every}, {Name: "dev", Roles: every}, {Name: "prod", Roles: every[:1]}}
	require.NoError(t, set(there, narrowed))
	require.Equal(t, map[v1alpha1.ProjectRole][]string{"admin": {"prod"}}, projectOf(t, s, "retail", "store").Spec.OperateClusters)
	require.Equal(t, narrowed, read("retail", "store").Clusters)
	require.ErrorIs(t, set(there, there), ErrAccessChanged)
	require.ErrorIs(t, set(narrowed, []OperatedCluster{{Name: "prod", Roles: nil}}), ErrNotAllowed, "none named is everybody")
	require.ErrorIs(t, set(narrowed, []OperatedCluster{{Name: "elsewhere", Roles: every[:1]}}), ErrNotAllowed)
	require.NoError(t, set(narrowed, there))
	require.Empty(t, projectOf(t, s, "retail", "store").Spec.OperateClusters)
	_, err := s.Operators(ctx, "eve", nil, true, "retail", "nosuch")
	require.ErrorIs(t, err, ErrNotReached)
}
