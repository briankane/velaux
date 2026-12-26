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
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

func TestTheTenantGraph(t *testing.T) {
	ctx, s := planned(t)
	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "standard"}}))
	var web v1alpha1.Project
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-shop", Name: "web"}, &web))
	web.Status = v1alpha1.ProjectStatus{Namespace: "shop-web", Phase: v1alpha1.NamespaceReady, Destinations: []string{"eu/shop-web"}}
	require.NoError(t, s.Client.Update(ctx, &web))
	set := func(name string, planes ...v1alpha1.PlaneStatus) {
		x := s.tenantNow(t, ctx, name)
		x.Status.Blueprint = &v1alpha1.BlueprintStatus{Name: "standard", Namespace: "vela-system", Revision: "standard-v1.10.0", From: "default", Planes: planes}
		require.NoError(t, s.Client.Update(ctx, x))
	}
	set("acme", v1alpha1.PlaneStatus{Name: "logs", Scope: "tenant", Places: 1, Healthy: 1})
	set("shop", v1alpha1.PlaneStatus{Name: "quotas", Scope: "project", Places: 1, Healthy: 1},
		v1alpha1.PlaneStatus{Name: "quotas", Scope: "destination", Places: 2, Healthy: 1, Unhealthy: []v1alpha1.UnhealthyPlace{{Place: "eu/shop-web", Message: "definition secret-type not found"}}})

	g, err := s.TenantGraph(ctx, "u", nil, true, "shop")
	require.NoError(t, err)
	require.Equal(t, "Shop", g.Alias)
	quotas := func(health, message string) GraphPlane {
		return GraphPlane{Name: "quotas", Title: "Quotas", Version: "2.0.0", After: []string{"logs"}, Health: health, Message: message}
	}
	require.Equal(t, []GraphPlace{
		{Place: "local/shop", SharedWith: "Acme", Planes: []GraphPlane{{Name: "logs", Title: "logs", Version: "1.0.0", Health: PlaneHealthy}}},
		{Place: "local/shop-web", Project: "web", Planes: []GraphPlane{quotas(PlaneHealthy, "")}},
		{Place: "eu/shop-web", Project: "web", Planes: []GraphPlane{quotas(PlaneNotReady, "definition secret-type not found")}},
	}, sharedAt(g.Places, "local/shop"))

	mine, err := s.TenantGraph(ctx, "cat", nil, false, "shop")
	require.NoError(t, err)
	require.Empty(t, mine.Places[2].Planes[0].Message, "why is not told to those it may tell too much")

	top, err := s.TenantGraph(ctx, "u", nil, true, "acme")
	require.NoError(t, err)
	require.Equal(t, []TenantName{{Name: "blog", Alias: "Blog"}, {Name: "retail", Alias: "Retail"}}, top.Children)
	require.Empty(t, top.Places[0].SharedWith)
	_, err = s.TenantGraph(ctx, "nobody", nil, false, "shop")
	require.ErrorIs(t, err, ErrNotReached)
}

// sharedAt gives the shared place a known name, as where the Tenant above keeps it is not the point.
func sharedAt(places []GraphPlace, name string) []GraphPlace {
	for i := range places {
		if places[i].SharedWith != "" {
			places[i].Place = name
		}
	}
	return places
}

func TestATenantsResources(t *testing.T) {
	ctx, s := planned(t)
	labels := map[string]string{kvtenancy.LabelPlane: "vela-system.quotas", kvtenancy.LabelScope: "project", kvtenancy.LabelProject: "shop-web"}
	made := func(name string) *corev1.ConfigMap {
		notes := map[string]string{}
		if name == "limits" || name == "private" {
			notes[kvtenancy.AnnotationExpose] = map[string]string{"limits": "Detail", "private": "Hidden"}[name]
		}
		return &corev1.ConfigMap{TypeMeta: metav1.TypeMeta{APIVersion: "v1", Kind: "ConfigMap"}, ObjectMeta: metav1.ObjectMeta{Namespace: "shop-web", Name: name, Labels: labels, Annotations: notes}}
	}
	require.NoError(t, s.Client.Create(ctx, made("limits")))
	record := func(name string) v1beta1.ManagedResource {
		return v1beta1.ManagedResource{ClusterObjectReference: common.ClusterObjectReference{Cluster: "local", ObjectReference: corev1.ObjectReference{APIVersion: "v1", Kind: "ConfigMap", Namespace: "shop-web", Name: name}},
			OAMObjectReference: common.OAMObjectReference{Component: "limits"}, Data: &runtime.RawExtension{Object: made(name)}}
	}
	require.NoError(t, s.Client.Create(ctx, &v1beta1.ResourceTracker{ObjectMeta: metav1.ObjectMeta{Name: "rt", Labels: map[string]string{"owner.oam.dev/kind": "Tenant", "owner.oam.dev/name": "shop"}},
		Spec: v1beta1.ResourceTrackerSpec{ManagedResources: []v1beta1.ManagedResource{record("limits"), record("gone"), record("private")}}}))
	require.NoError(t, s.Client.Create(ctx, &v1beta1.ResourceTracker{ObjectMeta: metav1.ObjectMeta{Name: "theirs", Labels: map[string]string{"owner.oam.dev/kind": "Tenant", "owner.oam.dev/name": "blog"}},
		Spec: v1beta1.ResourceTrackerSpec{ManagedResources: []v1beta1.ManagedResource{record("limits")}}}))

	got, err := s.TenantResources(ctx, "u", nil, true, "shop")
	require.NoError(t, err)
	require.Len(t, got, 3)
	require.Equal(t, []string{"Name", "Detail", "Hidden"}, []string{got[0].Exposed, got[1].Exposed, got[2].Exposed})
	require.Equal(t, "web", got[1].ReadAs)
	mine, err := s.TenantResources(ctx, "cat", nil, false, "shop")
	require.NoError(t, err)
	require.Len(t, mine, 2, "what is hidden is not told of")
	require.Equal(t, "Quotas", got[0].Plane)
	require.Equal(t, "limits", got[0].Component)
	require.Equal(t, "web", got[0].Project, "whose it is, for reading it as them")
	require.Equal(t, "limits", got[1].Tree.Name)
	require.NotNil(t, got[1].Tree.Object)
	require.True(t, got[0].Missing, "one that went is shown as gone, not left out")
	_, err = s.TenantResources(ctx, "nobody", nil, false, "shop")
	require.ErrorIs(t, err, ErrNotReached)
}
