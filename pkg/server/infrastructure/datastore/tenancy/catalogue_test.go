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
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

const (
	web, rds, iam, objects = "vela:definitions:components:vela-system.webservice", "vela:definitions:components:vela-system.aws-rds",
		"vela:definitions:traits:vela-system.aws-iam", "vela:definitions:components:vela-system.k8s-objects"
	aws, databases = "vela:definitions:module:aws", "vela:definitions:category:database"
	kube           = "vela:packages:kube-5a8b8be1:"
	apply, del     = kube + "functions:Apply", kube + "functions:Delete"
)

// operations are the operation templates of a hub that generated makes.
var operations []roles.OperationTemplate

// templates are the application templates of a hub that generated makes.
var templates []roles.ApplicationTemplate

// generated is acme's hub with the roles KubeVela writes for a few definitions and packages, as config shapes them.
func generated(t *testing.T, config roles.Config) (context.Context, *Store) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	s.Allowed = func(string, string, string) bool { return true }
	comp, trait := roles.DefinitionKinds[0], roles.DefinitionKinds[1]
	def := func(k roles.DefinitionKind, ns, name, module, category string) roles.Definition {
		return roles.Definition{Kind: k, Namespace: ns, Name: name, Module: module, Category: category}
	}
	written := func(d roles.Definition, as string) roles.Definition {
		d.Type = as
		return d
	}
	old := def(comp, "vela-system", "raw", "", "")
	old.Deprecated = true
	fn := func(name, effect string, groups ...string) roles.Function {
		return roles.Function{Name: name, Effect: effect, Groups: groups}
	}
	out := roles.Desired(roles.Inputs{SystemNamespace: "vela-system", Config: config,
		Definitions: []roles.Definition{def(comp, "vela-system", "webservice", "", ""), written(def(comp, "vela-system", "aws-rds", "aws", "Database"), "aws/v1/rds"), def(trait, "vela-system", "aws-iam", "aws", "Security"),
			def(comp, "vela-system", "k8s-objects", "", ""), old, def(comp, "shop-web", "mine", "", "")},
		Packages: []roles.Package{
			{Path: "vela/kube", Catalog: true, Functions: []roles.Function{fn("#Get", "read", "objects"), fn("#Apply", "write", "objects"), fn("#Delete", "write", "objects")}},
			{Path: "vela/op", Catalog: true, Deprecated: "Use vela/kube", Functions: []roles.Function{fn("#Read", "read", "objects"), fn("#Log", "none")}},
			{Path: "vela/util", Catalog: true, Functions: []roles.Function{fn("#Log", "none")}},
			{Path: "ext/pager", Functions: []roles.Function{fn("#Page", "read", "objects")}}},
		ApplicationTemplates: templates, OperationTemplates: operations})
	for i := range out.Roles {
		r := out.Roles[i].DeepCopy()
		if r.AggregationRule != nil {
			for _, sel := range r.AggregationRule.ClusterRoleSelectors {
				m, err := metav1.LabelSelectorAsSelector(&sel)
				require.NoError(t, err)
				for _, o := range out.Roles {
					if m.Matches(labels.Set(o.Labels)) {
						r.Rules = append(r.Rules, o.Rules...)
					}
				}
			}
		}
		require.NoError(t, s.Client.Create(ctx, r))
	}
	for i := range out.Bindings {
		require.NoError(t, s.Client.Create(ctx, out.Bindings[i].DeepCopy()))
	}
	return ctx, s
}

func accessAt(t *testing.T, ctx context.Context, s *Store, tenant, scope, project string) (*Access, map[string]Node) {
	t.Helper()
	a, err := s.Access(ctx, "eve", nil, true, tenant, scope, project)
	require.NoError(t, err)
	by := map[string]Node{}
	for _, n := range a.Nodes {
		by[n.Role] = n
	}
	return a, by
}

func tick(ctx context.Context, s *Store, tenant, scope, project string, was []string, now ...string) error {
	return s.SetAccess(ctx, "eve", nil, tenant, AccessChange{Scope: scope, Project: project, Was: was, Ticked: now, Limited: true})
}

func tenantOf(t *testing.T, ctx context.Context, s *Store, name string) *v1alpha1.Tenant {
	tn := &v1alpha1.Tenant{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: name}, tn))
	return tn
}

func TestTheAccessTree(t *testing.T) {
	ctx, s := generated(t, roles.FreshInstall())
	a, by := accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.Equal(t, Node{Level: Level{Tree: TreeDefinitions, Module: "aws", Type: "components", Groups: []string{"database"}, Set: "standard", Version: "v1", Name: "aws/v1/rds"}, Role: rds}, by[rds])
	require.Equal(t, Level{Tree: TreeDefinitions, Module: "aws"}, by[aws].Level)
	require.Equal(t, Level{Tree: TreeDefinitions, Type: "components", Module: "aws", Groups: []string{"database"}}, by["vela:definitions:components:module:aws:category:database"].Level)
	require.Equal(t, Node{Level: Level{Tree: TreePackages, Module: "vela/kube", Type: "write", Groups: []string{"objects"}, Set: setCatalog, Name: "#Apply"}, Role: apply}, by[apply])
	require.Equal(t, Level{Tree: TreePackages, Type: "read", Set: setCatalog}, by["vela:packages:read"].Level)
	require.Equal(t, "Use vela/kube", by["vela:packages:op-4975a450:all"].Deprecated)
	require.Equal(t, "true", by["vela:definitions:components:vela-system.raw"].Deprecated)
	for role := range by {
		require.NotContains(t, role, "util", "a package that reaches nothing is never checked")
		require.NotContains(t, role, "mine", "another project's own definition is not to be told of")
		require.NotContains(t, role, "vela:clusters")
	}
	require.Equal(t, []Source{{Level: Level{Tree: TreeDefinitions, Set: "standard"}, From: "the hub"}}, a.Above)

	covers := func(a, b string) bool { return by[a].covers(by[b].Level) }
	require.True(t, covers(aws, rds))
	require.True(t, covers(aws, "vela:definitions:components:module:aws"))
	require.True(t, covers(databases, rds))
	require.False(t, covers(databases, aws))
	require.False(t, covers(rds, aws))
	require.False(t, covers(aws, aws))
	require.True(t, covers("vela:packages:read", kube+"read"))
	pager := "vela:packages:" + roles.PackageRoleSegment("ext/pager") + ":"
	require.False(t, covers("vela:packages:read", pager+"read"), "a level across packages is the hub's catalogue alone")
	for a, x := range by {
		for b, y := range by {
			if x.covers(y.Level) {
				c, err := s.catalogue(ctx)
				require.NoError(t, err)
				require.True(t, c.holds([]string{a}, b), "%s is drawn over %s, so its role must hold it", a, b)
			}
		}
	}
}

func TestTicksAreWrittenAsTheyAre(t *testing.T) {
	ctx, s := generated(t, roles.FreshInstall())
	require.NoError(t, tick(ctx, s, "retail", ScopeTenant, "", nil, aws, rds, kube+"write"))
	require.Equal(t, []string{aws, kube + "write"}, tenantOf(t, ctx, s, "retail").Spec.Grants, "the levels chosen, and not what follows from them")
	require.ErrorIs(t, tick(ctx, s, "retail", ScopeTenant, "", nil, databases), ErrAccessChanged, "from what was there before")

	a, _ := accessAt(t, ctx, s, "retail", ScopeProject, "store")
	require.Contains(t, a.Above, Source{Level: Level{Tree: TreeDefinitions, Module: "aws"}, From: "Retail"})
	require.NoError(t, tick(ctx, s, "retail", ScopeProject, "store", nil, objects, del))
	p := &v1alpha1.Project{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-retail", Name: "store"}, p))
	require.ElementsMatch(t, []string{objects, del}, p.Spec.Grants)

	tn := tenantOf(t, ctx, s, "retail")
	tn.Spec.Grants = append(tn.Spec.Grants, "vela:clusters:prod")
	require.NoError(t, s.Client.Update(ctx, tn))
	require.NoError(t, tick(ctx, s, "retail", ScopeTenant, "", []string{aws, kube + "write"}))
	require.Equal(t, []string{"vela:clusters:prod"}, tenantOf(t, ctx, s, "retail").Spec.Grants, "what the page does not show stays")
	require.ErrorIs(t, tick(ctx, s, "retail", ScopeTenant, "", nil, "vela:clusters:all"), ErrNotAllowed)
}

func TestWhatIsNotAllowedIsNotTold(t *testing.T) {
	ctx, s := generated(t, roles.Parity())
	a, _ := accessAt(t, ctx, s, "retail", ScopeLimit, "")
	require.False(t, a.Limited)
	require.ElementsMatch(t, []string{roles.RoleDefinitionsAll, roles.RolePackagesAll}, a.Ticked, "no limit is everything")
	require.NoError(t, tick(ctx, s, "retail", ScopeLimit, "", a.Ticked, "vela:definitions:components:module:aws", web, kube+"all"))
	require.Equal(t, []string{roles.RoleClustersAll, "vela:clusters:all:operate", roles.RoleOperationsAll, roles.RoleTemplatesAll, "vela:definitions:components:module:aws", web, kube + "all"}, tenantOf(t, ctx, s, "retail").Spec.Ceiling)

	for _, at := range []struct{ tenant, scope, project string }{{"retail", ScopeTenant, ""}, {"retail", ScopeProject, "store"}, {"shop", ScopeTenant, ""}, {"shop", ScopeLimit, ""}} {
		a, by := accessAt(t, ctx, s, at.tenant, at.scope, at.project)
		require.Contains(t, by, rds)
		require.Contains(t, by, apply)
		require.Contains(t, by, aws, "a level is there for what of it is allowed")
		for _, hidden := range []string{objects, iam, "vela:definitions:category:security", "vela:definitions:traits:all", "vela:definitions:privileged", "vela:packages:op-4975a450:all"} {
			require.NotContains(t, by, hidden, "%v", at)
			err := tick(ctx, s, at.tenant, at.scope, at.project, a.Ticked, hidden)
			require.ErrorContains(t, err, "is not one there is to tick", "%v", at)
			require.NotContains(t, err.Error(), "allow", "it is refused as something that does not exist is")
		}
		if at.scope != ScopeLimit {
			require.False(t, a.Limited, "nor that there is a limit")
		}
	}
	s.Allowed = func(verb, resource, name string) bool { return name == "retail" }
	_, err := s.Access(ctx, "cat", nil, false, "retail", ScopeLimit, "")
	require.ErrorIs(t, err, ErrNotReached, "a Tenant's own admins are not shown its limit")

	s.Allowed = func(string, string, string) bool { return true }
	a, _ = accessAt(t, ctx, s, "retail", ScopeLimit, "")
	require.True(t, a.Limited)
	require.NoError(t, s.SetAccess(ctx, "eve", nil, "retail", AccessChange{Scope: ScopeLimit, Was: a.Ticked}))
	require.Nil(t, tenantOf(t, ctx, s, "retail").Spec.Ceiling)
}

func TestWhatATenantsProjectsRead(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	s.Allowed = func(string, string, string) bool { return true }
	platform, project := kvtenancy.PlatformObjects()
	config := func(ns, name string, private bool) *configv1alpha1.Config {
		c := &configv1alpha1.Config{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name}, Spec: configv1alpha1.ConfigSpec{TemplateRef: &configv1alpha1.ConfigTemplateReference{Name: "registry"}}}
		if private {
			c.Labels = map[string]string{access.LabelPrivate: "true"}
		}
		return c
	}
	role := &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Namespace: "studio-arena", Name: "share"}, Rules: []rbacv1.PolicyRule{
		{Verbs: []string{"get"}, APIGroups: []string{""}, Resources: []string{"secrets"}, ResourceNames: []string{"key"}}, {Verbs: []string{"get"}, APIGroups: []string{""}, Resources: []string{"configmaps"}}}}
	bind := func(ns, name, kind, to string) *rbacv1.RoleBinding {
		return &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: map[string]string{kvtenancy.LabelManaged: "true"}}, RoleRef: rbacv1.RoleRef{Kind: kind, Name: to},
			Subjects: []rbacv1.Subject{{Kind: rbacv1.ServiceAccountKind, Namespace: "retail-store", Name: access.ProjectServiceAccount}}}
	}
	for _, o := range []client.Object{platform, project, config("vela-system", "hub-registry", false), config("vela-system", "access-roles", true), config("acme", "shared", false), config("acme", "acme-only", true),
		config("retail", "rates", false), config("retail", "keys", true), config("shop", "below", false), role, bind("studio-arena", "share", "Role", "share"), bind("shop-web", "reads", "ClusterRole", kvtenancy.RoleProjectReader),
		bind("retail-store", "own", "ClusterRole", kvtenancy.RoleProjectReader)} {
		require.NoError(t, s.Client.Create(ctx, o))
	}
	read := func(project string) map[string]Readable {
		rs, may, err := s.Readables(ctx, "eve", nil, true, "retail", project)
		require.NoError(t, err)
		require.Equal(t, project == "", may)
		out := map[string]Readable{}
		for _, r := range rs {
			out[r.Kind+"/"+r.Name] = r
		}
		return out
	}
	all := read("")
	require.Len(t, all, 4, "its own, private ones too, and what those above share")
	require.Equal(t, Readable{Kind: KindConfig, Name: "keys", Template: "registry", From: "Retail", Namespace: "retail", Private: true, Own: true}, all["Config/keys"])
	require.False(t, all["Config/shared"].Own)
	one := read("store")
	require.NotContains(t, one, "Config/keys", "a private one is nobody else's to see")
	require.Equal(t, "studio-arena", one["Secret/key"].From)
	require.Equal(t, KindProject, one["Project/web"].Kind)
	require.Contains(t, one, "ConfigMap/*", "a share of a whole kind names nothing, and is every one")
	require.Len(t, one, 6)

	require.NoError(t, s.SetPrivate(ctx, "eve", nil, "retail", KindConfig, "keys", false))
	require.False(t, read("")["Config/keys"].Private)
	require.NoError(t, s.SetPrivate(ctx, "eve", nil, "retail", KindConfig, "rates", true))
	require.NotContains(t, read("store"), "Config/rates")
	require.Error(t, s.SetPrivate(ctx, "eve", nil, "retail", KindConfig, "shared", true), "acme's is acme's to change")
}

func TestAModuleIsTickedByVersionAndApartFromItsPrereleases(t *testing.T) {
	v1 := Level{Tree: TreeDefinitions, Module: "aws", Type: "components", Version: "v1", Name: "aws/v1/s3"}
	alpha := Level{Tree: TreeDefinitions, Module: "aws", Type: "components", Version: "v2alpha1", Prerelease: true, Name: "aws/v2alpha1/s3"}
	for name, want := range map[string]struct{ v1, alpha bool }{
		"module:aws": {true, false}, "components:module:aws": {true, false}, "module:aws:v1": {true, false},
		"module:aws:v2alpha1": {false, true}, "module:aws:prerelease": {false, true}, "traits:module:aws:prerelease": {false, false},
		"all": {true, true}, "components:standard": {false, false},
	} {
		l, ok := definitionLevel(strings.Split(name, ":"))
		require.True(t, ok, name)
		require.Equal(t, want.v1, l.covers(v1), name)
		require.Equal(t, want.alpha, l.covers(alpha), name)
	}
	level := func(name string) Level { l, _ := definitionLevel(strings.Split(name, ":")); return l }
	require.True(t, level("module:aws").covers(level("module:aws:v1")))
	require.False(t, level("module:aws").covers(level("module:aws:v2alpha1")))
	require.False(t, level("module:aws").covers(level("module:aws:prerelease")))
	require.True(t, level("module:aws:prerelease").covers(level("module:aws:v2alpha1")))
	require.True(t, level("all").covers(level("module:aws:prerelease")))
	require.False(t, level("module:aws:v1").covers(level("module:aws")))
	require.False(t, level("module:aws").covers(level("module:aws")))
	_, ok := definitionLevel([]string{"module", "aws", "s3"})
	require.False(t, ok)
}

func TestTemplatesAreATreeOfTheirOwn(t *testing.T) {
	const redis, small, data = "vela:templates:vela-system.redis", "vela:templates:vela-system.redis-small", "vela:templates:category:database"
	ctx, s := generated(t, roles.FreshInstall())
	_, by := accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.NotContains(t, by, roles.RoleTemplatesAll, "a hub with no templates is not asked about them")
	require.NoError(t, tick(ctx, s, "retail", ScopeLimit, "", widest(mustNodes(t, ctx, s)), aws))
	require.Contains(t, tenantOf(t, ctx, s, "retail").Spec.Ceiling, roles.RoleTemplatesAll, "a first limit leaves what the page does not show")

	templates = []roles.ApplicationTemplate{{Namespace: "vela-system", Name: "redis", Category: "Database"}, {Namespace: "vela-system", Name: "redis-small", Category: "database"},
		{Namespace: "vela-system", Name: "preview"}, {Namespace: "vela-tenant-acme", Name: "secret-plan"}}
	defer func() { templates = nil }()
	ctx, s = generated(t, roles.FreshInstall())
	a, by := accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.Equal(t, Node{Level: Level{Tree: TreeTemplates, Groups: []string{"database"}, Name: "redis"}, Role: redis}, by[redis])
	require.Equal(t, Level{Tree: TreeTemplates}, by[roles.RoleTemplatesAll].Level)
	require.Equal(t, Level{Tree: TreeTemplates, Groups: []string{"database"}}, by[data].Level)
	require.True(t, by[data].covers(by[small].Level))
	require.False(t, by[databases].covers(by[small].Level), "a category of definitions is another thing")
	for role := range by {
		require.NotContains(t, role, "secret-plan")
	}
	require.NoError(t, tick(ctx, s, "retail", ScopeTenant, "", a.Ticked, append(a.Ticked, data, small)...))
	require.Contains(t, tenantOf(t, ctx, s, "retail").Spec.Grants, data)
	require.NotContains(t, tenantOf(t, ctx, s, "retail").Spec.Grants, small, "its category holds it")

	limit, _ := accessAt(t, ctx, s, "retail", ScopeLimit, "")
	require.NoError(t, tick(ctx, s, "retail", ScopeLimit, "", limit.Ticked, aws, small))
	require.NotContains(t, tenantOf(t, ctx, s, "retail").Spec.Ceiling, roles.RoleTemplatesAll)
	_, by = accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.Contains(t, by, small)
	require.NotContains(t, by, redis, "nor told of one it may not have")
}

func mustNodes(t *testing.T, ctx context.Context, s *Store) []Node {
	t.Helper()
	a, err := s.Access(ctx, "eve", nil, true, "retail", ScopeLimit, "")
	require.NoError(t, err)
	return a.Nodes
}
