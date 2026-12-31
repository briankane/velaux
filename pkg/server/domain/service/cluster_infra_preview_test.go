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
package service

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func TestWhatARolloutWouldDo(t *testing.T) {
	made := func(name, on string, change func(*v1beta1.SpokeCluster)) *v1beta1.SpokeCluster {
		sc := spokeOn(name, "gpu", on)
		sc.Spec.Mode = v1beta1.SpokeClusterModeProvision
		sc.Status.Planes = []v1beta1.SpokeClusterPlane{{Name: "nodes", Stage: v1beta1.ClusterPlaneProvision, Revision: "nodes-v1.0.0", Phase: v1beta1.SpokePlaneHealthy}}
		if change != nil {
			change(sc)
		}
		return sc
	}
	in := func(pool string) func(*v1beta1.SpokeCluster) {
		return func(sc *v1beta1.SpokeCluster) {
			sc.OwnerReferences = []metav1.OwnerReference{{APIVersion: "core.oam.dev/v1beta1", Kind: "ClusterPool", Name: pool, UID: fleetMeta(pool).UID, Controller: ptr.To(true)}}
		}
	}
	pool := func(name string, how v1beta1.ClusterPoolUpdateStrategyType) *v1beta1.ClusterPool {
		return &v1beta1.ClusterPool{ObjectMeta: fleetMeta(name), Spec: v1beta1.ClusterPoolSpec{UpdateStrategy: &v1beta1.ClusterPoolUpdateStrategy{Type: how}}}
	}
	nodes := func(version string) *v1beta1.ClusterPlaneRevision {
		r := planeRevision("nodes", version, common.ApplicationComponent{Name: "n", Type: "vcluster"})
		r.Spec.Plane.Stage = v1beta1.ClusterPlaneProvision
		return r
	}
	newer := planeRevision("serve", "3.0.0", common.ApplicationComponent{Name: "s", Type: "webservice"})
	newer.Spec.Plane.Requirements = &v1beta1.ClusterPlaneRequirements{Kubernetes: &v1beta1.KubernetesRequirement{MinVersion: "1.33"}}
	shares := func(name string) *v1beta1.ClusterBlueprintRevision {
		return blueprintRevision("gpu", "4.0.0", nil, planeAt("nodes", "1.0.0"), setTo(planeAt("serve", "3.0.0"), `{"zone":"$(context.shared.net.zone)"}`))
	}("net")
	objs := []client.Object{
		&v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("gpu")}, nodes("1.0.0"), nodes("2.0.0"), newer, shares,
		blueprintRevision("gpu", "1.0.0", nil, planeAt("nodes", "1.0.0")),
		blueprintRevision("gpu", "2.0.0", nil, planeAt("nodes", "1.0.0"), planeAt("serve", "3.0.0")),
		blueprintRevision("gpu", "3.0.0", nil, planeAt("nodes", "2.0.0")),
		pool("llm", v1beta1.PoolRollingUpdate), pool("kept", v1beta1.PoolOnDelete),
		made("llm-1", "gpu-v1.0.0", in("llm")), made("llm-2", "gpu-v1.0.0", in("llm")), made("llm-3", "gpu-v2.0.0", in("llm")), made("kept-1", "gpu-v1.0.0", in("kept")),
		made("alone", "gpu-v1.0.0", nil), made("held", "gpu-v1.0.0", func(sc *v1beta1.SpokeCluster) { sc.Spec.BlueprintRef.Revision = "gpu-v1.0.0" }),
		made("old", "gpu-v1.0.0", func(sc *v1beta1.SpokeCluster) { sc.Status.ClusterInfo.KubernetesVersion = "v1.31.0" }),
		spokeOn("another", "llm", "llm-v1.3.0"),
	}
	h := aFleetHub(t, objs...)
	preview := func(revision string) []apisv1.ClusterRolloutPreviewChange {
		got, err := h.svc.PreviewClusterRollout(visiting("niamh"), apisv1.PreviewClusterRolloutRequest{Namespace: fleetNamespace, Targets: []v1beta1.ClusterRolloutTarget{{Name: "gpu", Revision: revision}}})
		require.NoError(t, err)
		return got.Changes
	}
	type row struct {
		name     string
		clusters int
		from     string
		what     apisv1.ClusterRolloutPreviewAction
	}
	rows := func(all []apisv1.ClusterRolloutPreviewChange) (out []row) {
		for _, c := range all {
			assert.Equal(t, "gpu", c.Blueprint)
			assert.Equal(t, c.Name == "llm" || c.Name == "kept", c.Kind == clusterPoolKind, c.Name)
			assert.Equal(t, c.What == apisv1.RolloutUpdates, c.Why == "", "%s: %s", c.Name, c.Why)
			out = append(out, row{c.Name, c.Clusters, c.From, c.What})
		}
		return out
	}
	assert.Equal(t, []row{{"alone", 1, "1.0.0", apisv1.RolloutUpdates}, {"held", 1, "1.0.0", apisv1.RolloutSkips}, {"kept", 1, "1.0.0", apisv1.RolloutUpdates},
		{"llm", 2, "1.0.0", apisv1.RolloutUpdates}, {"llm", 1, "2.0.0", apisv1.RolloutSkips}, {"old", 1, "1.0.0", apisv1.RolloutFails}}, rows(preview("gpu-v2.0.0")), "a plane that runs on the cluster is added to it")
	assert.Equal(t, []row{{"alone", 1, "1.0.0", apisv1.RolloutSkips}, {"held", 1, "1.0.0", apisv1.RolloutSkips}, {"kept", 1, "1.0.0", apisv1.RolloutSkips},
		{"llm", 2, "1.0.0", apisv1.RolloutReplaces}, {"llm", 1, "2.0.0", apisv1.RolloutReplaces}, {"old", 1, "1.0.0", apisv1.RolloutSkips}}, rows(preview("gpu-v3.0.0")), "only a pool can replace one")
	for _, c := range preview("") {
		if c.Name == "alone" {
			assert.Equal(t, apisv1.RolloutWaits, c.What, "the newest reads what it does not share")
			assert.Contains(t, c.Why, "context.shared.net")
		}
	}
	_, err := h.svc.PreviewClusterRollout(visiting("niamh"), apisv1.PreviewClusterRolloutRequest{Namespace: fleetNamespace, Targets: []v1beta1.ClusterRolloutTarget{{Name: "gpu", Revision: "gpu-v9.0.0"}}})
	assert.ErrorIs(t, err, bcode.ErrClusterBlueprintNotExist)
}

func TestWhichRolloutsOneWouldWaitFor(t *testing.T) {
	g1, g2 := spokeOn("g1", "gpu", "gpu-v1.0.0"), spokeOn("g2", "gpu", "gpu-v1.0.0")
	g1.Status.Rollout = &v1beta1.SpokeClusterRollout{Name: "canary", UID: "canary"}
	running := &v1beta1.ClusterRollout{ObjectMeta: fleetMeta("canary")}
	running.UID, running.Status.Phase = "canary", v1beta1.RolloutPaused
	queued := &v1beta1.ClusterRollout{ObjectMeta: fleetMeta("next"), Spec: v1beta1.ClusterRolloutSpec{TargetBlueprint: &v1beta1.ClusterRolloutTarget{Name: "gpu"}}}
	queued.UID, queued.Status.Phase, queued.Status.WaitsFor = "next", v1beta1.RolloutPending, []string{"canary"}
	h := aFleetHub(t, &v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("gpu")}, blueprintRevision("gpu", "1.0.0", nil), blueprintRevision("gpu", "2.0.0", nil), g1, g2, running, queued)
	got, err := h.svc.PreviewClusterRollout(visiting("niamh"), apisv1.PreviewClusterRolloutRequest{Namespace: fleetNamespace, Targets: []v1beta1.ClusterRolloutTarget{{Name: "gpu", Revision: "gpu-v2.0.0"}}})
	require.NoError(t, err)
	assert.Equal(t, []apisv1.ClusterRolloutPreviewAhead{{Name: "canary", Phase: v1beta1.RolloutPaused, Clusters: []string{"g1"}}, {Name: "next", Phase: v1beta1.RolloutPending}}, got.WaitsFor)
}

// placedOn is an Application with something on each of clusters, and a component whose definition needs plane.
func placedOn(namespace, name, plane string, clusters ...string) []client.Object {
	app := deployedApp(namespace, name, common.ApplicationRunning)
	app.Status.LatestRevision = &common.Revision{Name: name + "-v1"}
	rev := &v1beta1.ApplicationRevision{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name + "-v1"}}
	d := &v1beta1.ComponentDefinition{}
	d.Spec.Requirements = &v1beta1.DefinitionRequirements{Planes: []string{plane}}
	rev.Spec.ComponentDefinitions = map[string]*v1beta1.ComponentDefinition{"llm-service": d}
	rt := &v1beta1.ResourceTracker{ObjectMeta: metav1.ObjectMeta{Name: namespace + "-" + name, Labels: map[string]string{oam.LabelAppNamespace: namespace, oam.LabelAppName: name, oam.LabelAppUID: name}}}
	for _, c := range clusters {
		rt.Spec.ManagedResources = append(rt.Spec.ManagedResources, v1beta1.ManagedResource{ClusterObjectReference: common.ClusterObjectReference{Cluster: c}})
	}
	return []client.Object{app, rev, rt}
}

func TestARolloutThatTakesAPlaneAway(t *testing.T) {
	on := func(name string) *v1beta1.SpokeCluster {
		sc := spokeOn(name, "gpu", "gpu-v1.0.0")
		sc.Status.Planes = []v1beta1.SpokeClusterPlane{{Name: "gpu-net", Phase: v1beta1.SpokePlaneHealthy}, {Name: "gpu-serve", Phase: v1beta1.SpokePlaneHealthy}}
		return sc
	}
	pinned := on("g3")
	pinned.Spec.BlueprintRef.Revision = "gpu-v1.0.0"
	objs := []client.Object{&v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("gpu")}, on("g1"), on("g2"), pinned,
		planeRevision("gpu-net", "1.0.0"), planeRevision("gpu-serve", "1.0.0"),
		blueprintRevision("gpu", "1.0.0", nil, planeAt("gpu-net", "1.0.0"), planeAt("gpu-serve", "1.0.0")),
		blueprintRevision("gpu", "2.0.0", nil, planeAt("gpu-net", "1.0.0")),
		blueprintRevision("gpu", "3.0.0", nil, planeAt("gpu-net", "1.0.0"), planeAt("gpu-serve", "1.0.0"))}
	for _, a := range [][]client.Object{placedOn("shop-prod", "cart-live", "gpu-serve", "g1", "g2", "g3"), placedOn("shop-prod", "web", "gpu-net", "g1"), placedOn("bank-prod", "ledger", "gpu-serve", "g1")} {
		objs = append(objs, a...)
	}
	h := withApplications(t, objs...)
	preview := func(revision string) *apisv1.ClusterRolloutPreview {
		got, err := h.svc.PreviewClusterRollout(signedIn("niamh"), apisv1.PreviewClusterRolloutRequest{Namespace: fleetNamespace, Targets: []v1beta1.ClusterRolloutTarget{{Name: "gpu", Revision: revision}}})
		require.NoError(t, err)
		return got
	}
	got := preview("gpu-v2.0.0")
	assert.Equal(t, []apisv1.ClusterRolloutPreviewLoss{{Name: "cart", Alias: "Shopping Cart", Env: "prod", Planes: []string{"gpu-serve"}, Clusters: []string{"g1", "g2"}}}, got.Losses)
	assert.Equal(t, 1, got.HiddenLosses, "one of a project that niamh may not list")
	assert.Len(t, got.Changes, 3)
	got = preview("gpu-v3.0.0")
	assert.Empty(t, got.Losses)
	assert.Zero(t, got.HiddenLosses)
}

func TestAPreviewSaysWhatItBreaksAndWhatItCouldNotCheck(t *testing.T) {
	db := []v1beta1.ClusterBlueprintRequirement{{Name: "db", Blueprint: "store", Version: "<2.0.0", Use: v1beta1.RequireOne}}
	web := spokeOn("front-eu", "front", "front-v1.0.0")
	web.Status.Requirements = []v1beta1.SpokeClusterRequirement{{Name: "db", Revision: "front-v1.0.0", Blueprint: "store", Version: "<2.0.0", Use: v1beta1.RequireOne, Met: true,
		Clusters: []v1beta1.SpokeRequiredCluster{{Name: "store-eu", Revision: "store-v1.0.0"}}}}
	data := spokeOn("store-eu", "store", "store-v1.0.0")
	data.Status.Planes = []v1beta1.SpokeClusterPlane{{Name: "postgres", Phase: v1beta1.SpokePlaneHealthy}}
	h := withApplications(t, web, data, planeRevision("postgres", "1.0.0"), blueprintRevision("front", "1.0.0", db), blueprintRevision("store", "1.0.0", nil, planeAt("postgres", "1.0.0")),
		blueprintRevision("store", "1.1.0", nil, planeAt("postgres", "1.0.0")), blueprintRevision("store", "2.0.0", nil))
	h.fail = func(verb, kind string) error {
		if verb == "list" && kind == "ResourceTrackerList" {
			return apierrors.NewForbidden(schema.GroupResource{Resource: "resourcetrackers"}, "", nil)
		}
		return nil
	}
	preview := func(revision string) *apisv1.ClusterRolloutPreview {
		got, err := h.svc.PreviewClusterRollout(signedIn("niamh"), apisv1.PreviewClusterRolloutRequest{Namespace: fleetNamespace, Targets: []v1beta1.ClusterRolloutTarget{{Name: "store", Revision: revision}}})
		require.NoError(t, err)
		return got
	}
	got := preview("store-v2.0.0")
	assert.Equal(t, []apisv1.ClusterRolloutPreviewBreak{{Cluster: "front-eu", Blueprint: "front", Requires: "store", Version: "<2.0.0"}}, got.Breaks)
	assert.True(t, got.LossesUnknown)
	got = preview("store-v1.1.0")
	assert.Empty(t, got.Breaks)
	assert.False(t, got.LossesUnknown, "it takes no plane away, so there was nothing to check")
}

func TestDeleteProvisionedCluster(t *testing.T) {
	made := func(name string, policy v1beta1.ProvisionDeletionPolicy) *v1beta1.SpokeCluster {
		sc := spokeOn(name, "gpu", "gpu-v1.0.0")
		sc.Spec.Mode, sc.Spec.Provision = v1beta1.SpokeClusterModeProvision, &v1beta1.SpokeClusterProvision{DeletionPolicy: policy}
		return sc
	}
	member := made("member", v1beta1.ProvisionDeletionPolicyDelete)
	member.OwnerReferences = []metav1.OwnerReference{{APIVersion: "core.oam.dev/v1beta1", Kind: "ClusterPool", Name: "llm", UID: "llm", Controller: ptr.To(true)}}
	busy, over := made("busy", v1beta1.ProvisionDeletionPolicyDelete), made("over", v1beta1.ProvisionDeletionPolicyDelete)
	over.Annotations = map[string]string{v1beta1.AnnotationBreakRequirements: "true"}
	objs := []client.Object{member, busy, over, made("free", v1beta1.ProvisionDeletionPolicyDelete), made("stays", v1beta1.ProvisionDeletionPolicyOrphan), spokeOn("joined", "gpu", "gpu-v1.0.0")}
	h := aFleetHub(t, append(objs, placedOn("shop-prod", "cart", "serve", "busy", "over", "stays")...)...)
	for name, want := range map[string]*bcode.Bcode{"member": bcode.ErrSpokeClusterNotDeletable, "joined": bcode.ErrSpokeClusterNotDeletable, "busy": bcode.ErrSpokeClusterOccupied,
		"none": bcode.ErrSpokeClusterNotExist, "free": nil, "over": nil, "stays": nil} {
		err := h.svc.DeleteProvisionedCluster(visiting("niamh"), name, false)
		if want != nil {
			isCode(t, want, err, name)
			continue
		}
		require.NoError(t, err, name)
		_, err = h.svc.spoke(visiting("niamh"), name)
		isCode(t, bcode.ErrSpokeClusterNotExist, err, name)
	}
}

func TestDataHoldsACluster(t *testing.T) {
	made := func(name string, policy v1beta1.ProvisionDeletionPolicy) *v1beta1.SpokeCluster {
		sc := spokeOn(name, "gpu", "gpu-v1.0.0")
		sc.Spec.Mode, sc.Spec.Provision = v1beta1.SpokeClusterModeProvision, &v1beta1.SpokeClusterProvision{DeletionPolicy: policy}
		return sc
	}
	h := aFleetHub(t, made("db", v1beta1.ProvisionDeletionPolicyDelete), made("stays", v1beta1.ProvisionDeletionPolicyOrphan), boundClaim("pg-1"))
	h.refuse = claimsRefused
	data := func(name string) []apisv1.ClusterData {
		on, err := h.svc.ClusterData(visiting("niamh"), name)
		require.NoError(t, err)
		return on.Data
	}
	assert.Equal(t, []apisv1.ClusterData{{Cluster: "db", Claims: []string{"shop/pg-1"}}}, data("db"))
	assert.Empty(t, data("stays"), "the cluster is kept, so its data is too")
	var why *bcode.Bcode
	require.ErrorAs(t, h.svc.DeleteProvisionedCluster(visiting("niamh"), "db", false), &why)
	assert.Equal(t, bcode.ErrClusterHasData.BusinessCode, why.BusinessCode)
	require.NoError(t, h.svc.DeleteProvisionedCluster(visiting("niamh"), "db", true))
	_, err := h.svc.ClusterData(visiting("niamh"), "db")
	isCode(t, bcode.ErrSpokeClusterNotExist, err)
}
