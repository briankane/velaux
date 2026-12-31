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
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

func rawJSON(s string) *runtime.RawExtension { return &runtime.RawExtension{Raw: []byte(s)} }

// planned is acme's hub with blueprint standard of planes quotas and logs at two versions, and pci with one more value.
func planned(t *testing.T) (context.Context, *Store) {
	t.Helper()
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	s.Allowed = func(string, string, string) bool { return true }
	scope := func(names ...string) *v1alpha1.PlaneScope {
		out := &v1alpha1.PlaneScope{}
		for _, n := range names {
			out.Components = append(out.Components, common.ApplicationComponent{Name: n, Type: "secret-type"})
		}
		return out
	}
	at := func(name string, notes map[string]string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Namespace: "vela-system", Name: name, Annotations: notes}
	}
	quotas := v1alpha1.TenantPlaneSpec{Description: "How much a project may use", Parameter: `cpu: *"20" | string, pods?: int`,
		Scopes: v1alpha1.PlaneScopes{Project: scope("limits", "hook"), Destination: scope("quota")},
		Expose: map[string]v1alpha1.PlaneExposure{"quota": v1alpha1.PlaneDetail, "hook": v1alpha1.PlaneHidden}}
	logs := v1alpha1.TenantPlaneSpec{Scopes: v1alpha1.PlaneScopes{Tenant: scope("index")}}
	planes := func(cpu string) []v1alpha1.BlueprintPlane {
		return []v1alpha1.BlueprintPlane{{Name: "logs", Ref: v1alpha1.PlaneRef{Name: "logs", Revision: "logs-v1.0.0"}},
			{Name: "quotas", Ref: v1alpha1.PlaneRef{Name: "quotas", Revision: "quotas-v2.0.0"}, DependsOn: []string{"logs"}, Values: rawJSON(`{"cpu":"` + cpu + `"}`)}}
	}
	rev := func(name, version, cpu string) *v1alpha1.TenantBlueprintRevision {
		return &v1alpha1.TenantBlueprintRevision{ObjectMeta: at(kvtenancy.RevisionName(name, version), nil),
			Spec: v1alpha1.TenantBlueprintRevisionSpec{Version: version, Blueprint: v1alpha1.TenantBlueprintSpec{Planes: planes(cpu)}}}
	}
	for _, o := range []client.Object{
		&v1alpha1.TenantPlane{ObjectMeta: at("quotas", map[string]string{kvtenancy.AnnotationAlias: "Quotas"}), Spec: quotas, Status: v1alpha1.PublishedStatus{LatestRevision: "quotas-v2.0.0"}},
		&v1alpha1.TenantPlane{ObjectMeta: at("logs", nil), Spec: logs, Status: v1alpha1.PublishedStatus{LatestRevision: "logs-v1.0.0"}},
		&v1alpha1.TenantPlaneRevision{ObjectMeta: at("quotas-v2.0.0", nil), Spec: v1alpha1.TenantPlaneRevisionSpec{Version: "2.0.0", Plane: quotas}},
		&v1alpha1.TenantPlaneRevision{ObjectMeta: at("logs-v1.0.0", nil), Spec: v1alpha1.TenantPlaneRevisionSpec{Version: "1.0.0", Plane: logs}},
		&v1alpha1.TenantBlueprint{ObjectMeta: at("standard", map[string]string{kvtenancy.AnnotationAlias: "Standard Team"}), Spec: v1alpha1.TenantBlueprintSpec{Description: "For everyone"},
			Status: v1alpha1.PublishedStatus{LatestRevision: "standard-v1.10.0"}},
		&v1alpha1.TenantBlueprint{ObjectMeta: at("pci", nil), Status: v1alpha1.PublishedStatus{LatestRevision: "pci-v1.0.0"}},
		&v1alpha1.TenantBlueprint{ObjectMeta: at("draft", nil)},
		rev("standard", "1.9.0", "25"), rev("standard", "1.10.0", "30"), rev("pci", "1.0.0", "10"),
	} {
		require.NoError(t, s.Client.Create(ctx, o))
	}
	return ctx, s
}

func (s *Store) tenantNow(t *testing.T, ctx context.Context, name string) *v1alpha1.Tenant {
	t.Helper()
	out := &v1alpha1.Tenant{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: name}, out))
	return out
}

func followedBy(b *Blueprints, name string) TenantFollows {
	for _, t := range b.Tenants {
		if t.Name == name {
			return t
		}
	}
	return TenantFollows{}
}

func TestBlueprintsAreThePlatformsToSee(t *testing.T) {
	ctx, s := planned(t)
	_, err := s.Blueprints(ctx, false)
	require.ErrorIs(t, err, ErrNotReached)
	b, err := s.Blueprints(ctx, true)
	require.NoError(t, err)
	require.Nil(t, b.Default)
	var names []string
	for _, x := range b.Blueprints {
		names = append(names, x.Title)
	}
	require.Equal(t, []string{"pci", "Standard Team"}, names, "a draft can be followed by nobody")
	std := b.Blueprints[1]
	require.Equal(t, []string{"1.10.0", "1.9.0"}, []string{std.Revisions[0].Version, std.Revisions[1].Version}, "the newest first")
	require.Equal(t, BlueprintPlane{Name: "quotas", Title: "Quotas", Version: "2.0.0", After: []string{"logs"},
		Sets: []PlaneSets{{Scope: "project", Components: []string{"limits", "hook"}, Exposed: map[string]string{"hook": "Hidden"}}, {Scope: "destination", Components: []string{"quota"}, Exposed: map[string]string{"quota": "Detail"}}}}, std.Revisions[0].Planes[1])
	require.Len(t, b.Planes, 2)
	require.Equal(t, []string{"Standard Team", "pci"}, b.Planes[1].UsedBy)
}

func TestTheDefaultIsForEveryTenant(t *testing.T) {
	ctx, s := planned(t)
	require.ErrorIs(t, s.SetDefaultBlueprint(ctx, "u", nil, false, DefaultChange{To: &Ref{Name: "standard"}}), ErrNotReached)
	require.ErrorIs(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "draft"}}), ErrNotAllowed)
	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "standard"}}))
	require.ErrorIs(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "pci"}}), ErrAccessChanged, "someone set one meanwhile")
	b, err := s.Blueprints(ctx, true)
	require.NoError(t, err)
	require.Equal(t, &Ref{Name: "standard"}, b.Default)
	shop := followedBy(b, "shop")
	require.Equal(t, "Standard Team", shop.Title)
	require.True(t, shop.FromDefault)
	require.Nil(t, shop.Own)
	require.Equal(t, 2, shop.Depth)

	require.NoError(t, s.SetTenantBlueprint(ctx, "u", nil, true, TenantBlueprintChange{Tenant: "acme", To: &Ref{Name: "pci", Version: "1.0.0"}}))
	b, err = s.Blueprints(ctx, true)
	require.NoError(t, err)
	require.Equal(t, "Acme", followedBy(b, "shop").From)
	require.Equal(t, "pci", followedBy(b, "shop").Title)
	require.True(t, followedBy(b, "studio").FromDefault)

	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{Was: &Ref{Name: "standard"}}))
	b, err = s.Blueprints(ctx, true)
	require.NoError(t, err)
	require.Nil(t, b.Default)
	require.Empty(t, followedBy(b, "studio").Title)
}

func TestTheDefaultIsWrittenFromItsTemplate(t *testing.T) {
	ctx, s := planned(t)
	at := client.ObjectKey{Namespace: "vela-system", Name: "tenancy"}
	written := func(ch DefaultChange) *configv1alpha1.Config {
		t.Helper()
		require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, ch))
		cfg := &configv1alpha1.Config{}
		require.NoError(t, s.Client.Get(ctx, at, cfg))
		return cfg
	}
	standard, pci := &Ref{Name: "standard"}, &Ref{Name: "pci"}
	require.Nil(t, written(DefaultChange{To: standard}).Spec.TemplateRef, "a hub from before the template")
	require.NoError(t, s.Client.Create(ctx, &configv1alpha1.ConfigTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: at.Namespace, Name: at.Name}}))
	require.Equal(t, &configv1alpha1.ConfigTemplateReference{Name: "tenancy", Namespace: "vela-system"}, written(DefaultChange{Was: standard, To: pci}).Spec.TemplateRef)
}

func TestATenantsValuesAreWhatDiffers(t *testing.T) {
	ctx, s := planned(t)
	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "standard"}}))
	form := func(tenant string, ref *Ref) []PlaneForm {
		f, _, err := s.BlueprintForm(ctx, true, tenant, ref)
		require.NoError(t, err)
		return f
	}
	f := form("shop", nil)
	require.Len(t, f, 1, "a plane with nothing to set is left out")
	require.Equal(t, "Quotas", f[0].Title)
	require.Equal(t, "30", f[0].Inherited["cpu"])

	set := func(values map[string]map[string]any) error {
		return s.SetTenantBlueprint(ctx, "u", nil, true, TenantBlueprintChange{Tenant: "shop", WasValues: valuesOf(s.tenantNow(t, ctx, "shop")), Values: values})
	}
	require.NoError(t, set(map[string]map[string]any{"quotas": {"cpu": "30", "pods": 5.0}}))
	var got map[string]any
	require.NoError(t, json.Unmarshal(s.tenantNow(t, ctx, "shop").Spec.Values.Raw, &got))
	require.Equal(t, map[string]any{"quotas": map[string]any{"pods": 5.0}}, got, "what the blueprint gives already goes on following it")
	require.Equal(t, map[string]any{"pods": 5.0}, form("shop", nil)[0].Values)

	require.ErrorIs(t, set(map[string]map[string]any{"quotas": {"cpu": 7.0}}), ErrNotAllowed, "it does not fit the plane")
	require.ErrorIs(t, set(map[string]map[string]any{"none": {"x": 1.0}}), ErrNotAllowed)
	require.ErrorIs(t, s.SetTenantBlueprint(ctx, "u", nil, true, TenantBlueprintChange{Tenant: "shop", Values: map[string]map[string]any{"quotas": {"cpu": "1"}}}), ErrAccessChanged)
	require.NoError(t, set(nil))
	require.Nil(t, s.tenantNow(t, ctx, "shop").Spec.Values)

	require.Equal(t, "10", form("shop", &Ref{Name: "pci"})[0].Inherited["cpu"], "the form follows the blueprint picked")
}

func TestATenantSeesWhatWasSetUpForIt(t *testing.T) {
	ctx, s := planned(t)
	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "standard"}}))
	got, err := s.SetUpFor(ctx, "u", nil, true, "shop")
	require.NoError(t, err)
	require.Empty(t, got, "nothing is known until KubeVela says")
	set := func(name string, planes ...v1alpha1.PlaneStatus) {
		x := s.tenantNow(t, ctx, name)
		x.Status.Blueprint = &v1alpha1.BlueprintStatus{Name: "standard", Namespace: "vela-system", Revision: "standard-v1.10.0", From: "default", Planes: planes}
		require.NoError(t, s.Client.Update(ctx, x))
	}
	set("acme", v1alpha1.PlaneStatus{Name: "logs", Scope: "tenant", Revision: "logs-v1.0.0", Places: 1, Healthy: 1})
	set("shop", v1alpha1.PlaneStatus{Name: "quotas", Scope: "project", Revision: "quotas-v2.0.0", Places: 2, Healthy: 2},
		v1alpha1.PlaneStatus{Name: "quotas", Scope: "destination", Revision: "quotas-v2.0.0", Places: 3, Healthy: 2, Unhealthy: []v1alpha1.UnhealthyPlace{{Place: "eu/shop-web", Message: "definition secret-type not found"}}})
	got, err = s.SetUpFor(ctx, "u", nil, true, "shop")
	require.NoError(t, err)
	require.Len(t, got, 2)
	require.Equal(t, "Acme", got[0].SharedWith)
	require.Equal(t, []string{"eu/shop-web"}, got[1].NotReady)
	require.Equal(t, "30", got[1].Params["cpu"], "what the blueprint's values came to")
	require.Equal(t, []string{"limits", "hook"}, got[1].Sets[0].Components)

	mine, err := s.SetUpFor(ctx, "cat", nil, false, "shop")
	require.NoError(t, err)
	require.Equal(t, []PlaneSets{{Scope: "project", Components: []string{"limits"}}, {Scope: "destination", Components: []string{"quota"}}}, mine[1].Sets, "what is hidden is not told of")

	var logs v1alpha1.TenantPlaneRevision
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Namespace: "vela-system", Name: "logs-v1.0.0"}, &logs))
	logs.Spec.Plane.Expose = map[string]v1alpha1.PlaneExposure{"index": v1alpha1.PlaneHidden}
	require.NoError(t, s.Client.Update(ctx, &logs))
	mine, err = s.SetUpFor(ctx, "cat", nil, false, "shop")
	require.NoError(t, err)
	require.Len(t, mine, 1, "nor a plane that shows nothing")
	all, err := s.SetUpFor(ctx, "u", nil, true, "shop")
	require.NoError(t, err)
	require.True(t, all[0].Hidden, "which the Platform is told")
	g, err := s.TenantGraph(ctx, "cat", nil, false, "shop")
	require.NoError(t, err)
	for _, pl := range g.Places {
		for _, x := range pl.Planes {
			require.NotEqual(t, "logs", x.Name)
			require.NotContains(t, x.After, "logs", "nor that another waits for it")
		}
	}
	_, err = s.SetUpFor(ctx, "nobody", nil, false, "shop")
	require.ErrorIs(t, err, ErrNotReached)
	b, err := s.Blueprints(ctx, true)
	require.NoError(t, err)
	require.Equal(t, 1, followedBy(b, "shop").NotReady)
}
