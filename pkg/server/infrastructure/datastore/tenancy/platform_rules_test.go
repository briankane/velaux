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
	"github.com/oam-dev/kubevela/apis/core.oam.dev/condition"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	corev1 "k8s.io/api/core/v1"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
)

func rulesConfig(name, template, raw string) *configv1alpha1.Config {
	return &configv1alpha1.Config{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}, Spec: configv1alpha1.ConfigSpec{
		TemplateRef: &configv1alpha1.ConfigTemplateReference{Name: template}, Properties: &runtime.RawExtension{Raw: []byte(raw)}}}
}

// ruled is acme's hub with the Platform's rules: storage for acme and all below it, crossplane for shop, roles for the
// project shop/web alone, spare for nobody and theirs for another Tenant.
func ruled(t *testing.T) (context.Context, *Store) {
	t.Helper()
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	s.Allowed = func(string, string, string) bool { return true }
	for _, o := range []client.Object{
		rulesConfig("cluster", "cluster-scoped-access", `{"rules":[
			{"name":"storage","title":"Storage classes","tenants":["acme"],"write":[{"kind":"StorageClass.v1.storage.k8s.io","names":["*"]}]},
			{"name":"crossplane","tenants":["shop"],"clusters":["eu"],"enforceTenantPrefix":true,"write":[{"kind":"*.aws.upbound.io","names":["*"]}],"read":["Namespace.v1"]},
			{"name":"roles","projects":["shop/web"],"write":[{"kind":"ClusterRole.v1.rbac.authorization.k8s.io","names":["search-reader"]}]},
			{"name":"spare","tenants":[],"write":[{"kind":"CustomResourceDefinition.v1.apiextensions.k8s.io","names":["*"]}]},
			{"name":"theirs","tenants":["other"],"read":["Node.v1"]},
			{"name":"old","namespaces":{"names":["team-a"]},"read":["Node.v1"]}]}`),
		rulesConfig("namespaces", "platform-namespace-access", `{"rules":[{"name":"monitoring","title":"Monitoring","tenants":["shop"],"namespaces":["monitoring"],"configMaps":true,
			"rules":[{"kinds":["ServiceMonitor.v1.monitoring.coreos.com"],"verbs":["get","create"]},{"kinds":["Prometheus.v1.monitoring.coreos.com"],"verbs":["get","list"]}]}]}`),
		rulesConfig("broken", "cluster-scoped-access", `{"rules":[{"nome":"x"}]}`),
	} {
		require.NoError(t, s.Client.Create(ctx, o))
	}
	return ctx, s
}

func TestThePlatformsRulesAreListedInOnePlace(t *testing.T) {
	ctx, s := ruled(t)
	rules, err := s.PlatformRules(ctx, true)
	require.NoError(t, err)
	var names []string
	for _, r := range rules {
		names = append(names, r.Kind+"/"+r.Name)
	}
	require.Equal(t, []string{"cluster/crossplane", "cluster/roles", "cluster/spare", "cluster/storage", "cluster/theirs", "namespace/monitoring"}, names,
		"one selecting namespaces is not about Tenants")
	require.Equal(t, PlatformRule{Kind: RuleCluster, Config: "cluster", Name: "crossplane", Write: []RuleKind{{Kind: "*.aws.upbound.io", Names: []string{"*"}}},
		Read: []string{"Namespace.v1"}, Clusters: []string{"eu"}, OwnNames: true, Tenants: []string{"shop"}, Projects: []string{}}, rules[0])
	m := rules[5]
	require.Equal(t, []RuleKind{{Kind: "ServiceMonitor.v1.monitoring.coreos.com"}}, m.Write)
	require.Equal(t, []string{"ConfigMap.v1", "Prometheus.v1.monitoring.coreos.com"}, m.Read)
	require.Equal(t, []string{"monitoring"}, m.Namespaces)
	require.True(t, s.MaySetRules(ctx, "root", nil))
	s.Allowed = func(verb, resource, _ string) bool { return verb+" "+resource != "update configs" }
	require.False(t, s.MaySetRules(ctx, "root", nil), "the hub decides it")
	places, err := s.RulePlaces(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"acme", "blog", "retail", "shop", "solo", "studio", "games"}, func() (out []string) {
		for _, p := range places {
			out = append(out, p.Name)
		}
		return out
	}())
	require.Equal(t, RulePlace{Name: "shop", Alias: "Shop", Parent: "retail", Projects: []string{"dev", "web"}}, places[3])
	_, err = s.PlatformRules(ctx, false)
	require.ErrorIs(t, err, ErrNotReached, "the Platform's own")
}

func TestThePlatformSaysWhomARuleIsFor(t *testing.T) {
	ctx, s := ruled(t)
	ch := RuleFor{Kind: RuleCluster, Config: "cluster", Name: "crossplane", WasTenants: []string{"shop"}, Tenants: []string{}, Projects: []string{"shop/web"}}
	require.NoError(t, s.SetRuleFor(ctx, "root", nil, true, ch))
	require.ErrorIs(t, s.SetRuleFor(ctx, "root", nil, true, ch), ErrAccessChanged, "from what it no longer is")
	ch.WasTenants, ch.WasProjects, ch.Projects = nil, []string{"shop/web"}, nil
	require.NoError(t, s.SetRuleFor(ctx, "root", nil, true, ch), "for nobody")
	rules, err := s.PlatformRules(ctx, true)
	require.NoError(t, err)
	require.Empty(t, rules[0].Tenants)
	require.True(t, rules[0].OwnNames, "the rest of it stays")
	require.Len(t, rules, 6, "and so do the others")

	ch.WasProjects, ch.Tenants = nil, []string{"no-such"}
	require.ErrorContains(t, s.SetRuleFor(ctx, "root", nil, true, ch), "no-such")
	ch.Tenants, ch.Name = []string{"shop"}, "gone"
	require.Error(t, s.SetRuleFor(ctx, "root", nil, true, ch))
	ch.Name = "crossplane"
	require.ErrorIs(t, s.SetRuleFor(ctx, "lee", nil, false, ch), ErrNotReached)
}

func TestATenantChoosesAmongTheRulesItWasGiven(t *testing.T) {
	ctx, s := ruled(t)
	at := func(scope, project string) map[string]string {
		c, err := s.TenantRules(ctx, "root", nil, true, "shop", scope, project)
		require.NoError(t, err)
		require.True(t, c.Can)
		out := map[string]string{}
		for _, r := range c.Rules {
			require.Empty(t, r.Tenants, "whom else a rule is for is not told")
			require.Empty(t, r.Projects)
			require.Empty(t, r.Config)
			state := "-"
			if r.Taken {
				state = "taken"
			}
			if r.From != "" {
				state = "from " + r.From
			}
			out[r.ID()] = state
		}
		return out
	}
	require.Equal(t, map[string]string{"cluster/crossplane": "-", "cluster/storage": "-", "namespace/monitoring": "-"}, at(ScopeTenant, ""))
	require.Equal(t, map[string]string{"cluster/crossplane": "-", "cluster/storage": "-", "namespace/monitoring": "-", "cluster/roles": "from the Platform"}, at(ScopeProject, "web"))

	require.NoError(t, s.SetTenantRules(ctx, "root", nil, "shop", RulesChange{Scope: ScopeTenant, Taken: []string{"cluster/crossplane", "namespace/monitoring"}}))
	require.Equal(t, map[string]string{"cluster/crossplane": "taken", "cluster/storage": "-", "namespace/monitoring": "taken"}, at(ScopeTenant, ""))
	tn := &v1alpha1.Tenant{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: "shop"}, tn))
	require.Equal(t, []string{"crossplane"}, tn.Spec.ClusterScopedRules)
	require.Equal(t, []string{"monitoring"}, tn.Spec.PlatformNamespaceRules)
	got := at(ScopeProject, "web")
	require.Equal(t, "from "+alias(tn), got["cluster/crossplane"], "the project has it already")

	require.NoError(t, s.SetTenantRules(ctx, "root", nil, "shop", RulesChange{Scope: ScopeProject, Project: "web", Taken: []string{"cluster/storage"}}))
	require.Equal(t, "taken", at(ScopeProject, "web")["cluster/storage"])
	require.Equal(t, "-", at(ScopeTenant, "")["cluster/storage"])
	require.ErrorIs(t, s.SetTenantRules(ctx, "root", nil, "shop", RulesChange{Scope: ScopeTenant, Taken: nil}), ErrAccessChanged)
	hidden := s.SetTenantRules(ctx, "root", nil, "shop", RulesChange{Scope: ScopeTenant, Was: []string{"cluster/crossplane", "namespace/monitoring"}, Taken: []string{"cluster/theirs"}})
	missing := s.SetTenantRules(ctx, "root", nil, "shop", RulesChange{Scope: ScopeTenant, Was: []string{"cluster/crossplane", "namespace/monitoring"}, Taken: []string{"cluster/no-such"}})
	require.EqualError(t, hidden, "cluster/theirs is not one there is to tick")
	require.EqualError(t, missing, "cluster/no-such is not one there is to tick")
}

func TestApplicationsUsingWhatWasTakenBackAreListed(t *testing.T) {
	ctx, s := ruled(t)
	h, err := s.read(ctx)
	require.NoError(t, err)
	var ns string
	for i := range h.projects {
		if h.projects[i].Name == "web" {
			ns = namespaces(&h.projects[i])[0]
		}
	}
	require.NotEmpty(t, ns)
	add := func(name string, conds ...condition.Condition) {
		a := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns}}
		a.Status.SetConditions(conds...)
		require.NoError(t, s.Client.Create(ctx, a))
	}
	since := metav1.NewTime(time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC))
	add("fine")
	add("back", condition.Condition{Type: "AccessWithdrawn", Status: corev1.ConditionFalse})
	add("lost", condition.Condition{Type: "AccessWithdrawn", Status: corev1.ConditionTrue, LastTransitionTime: since,
		Message: "Its project may no longer use: component type aws-rds; StorageClass fast on cluster eu"})
	got, err := s.StillInUse(ctx, true)
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.Equal(t, "lost", got[0].Application)
	require.Equal(t, "shop/web", got[0].Project)
	require.Equal(t, []string{"component type aws-rds", "StorageClass fast on cluster eu"}, got[0].Uses)
	require.True(t, since.Time.Equal(got[0].Since))
	_, err = s.StillInUse(ctx, false)
	require.ErrorIs(t, err, ErrNotReached)
}
