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
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// sharing is published with vpc-eu, which data-eu and the pool web require, and one of its name in another namespace.
func sharing(t *testing.T) []client.Object {
	vpc := &v1beta1.SharedInfrastructure{ObjectMeta: fleetMeta("vpc-eu"), Spec: v1beta1.SharedInfrastructureSpec{
		BlueprintRef: v1beta1.BlueprintReference{Name: "network"},
		Values:       &runtime.RawExtension{Raw: []byte(`{"vpc":{"cidr":"10.0.0.0/16","password":"` + neverShown + `"},"dns":{}}`)}}}
	vpc.Status = v1beta1.SharedInfrastructureStatus{AssignedBlueprint: &v1beta1.BlueprintReference{Name: "network", Revision: "network-v1.0.0"}, DispatchedRevision: "network-v1.0.0",
		Health: &v1beta1.SpokeClusterHealth{Status: v1beta1.SpokeHealthy},
		Planes: []v1beta1.SpokeClusterPlane{{Name: "vpc", Revision: "vpc-v1.0.0", Phase: v1beta1.SpokePlaneHealthy, Outputs: map[string]string{"id": "vpc-1"}}}}
	other := &v1beta1.SharedInfrastructure{ObjectMeta: metav1.ObjectMeta{Namespace: "elsewhere", Name: "vpc-eu", UID: "other"},
		Spec: v1beta1.SharedInfrastructureSpec{BlueprintRef: v1beta1.BlueprintReference{Name: "network"}, DeletionPolicy: v1beta1.SharedDeletionPolicyOrphan}}
	needs := func(revision string) v1beta1.SpokeClusterRequirement {
		return v1beta1.SpokeClusterRequirement{Name: "net", Revision: revision, Blueprint: "network", Version: "^1.0", Use: v1beta1.RequireOne, Met: true,
			Clusters: []v1beta1.SpokeRequiredCluster{{Name: "vpc-eu", Kind: v1beta1.SharedInfrastructureKind, Planes: []v1beta1.SpokeRequiredPlane{{Name: "vpc", Outputs: map[string]string{"id": "vpc-1"}}}}}}
	}
	objs := published()
	for _, o := range objs {
		switch o := o.(type) {
		case *v1beta1.SpokeCluster:
			if o.Name == "data-eu" {
				o.Status.Requirements = []v1beta1.SpokeClusterRequirement{needs("persistence-v2.1.0")}
			}
		case *v1beta1.ClusterPool:
			if o.Name == "web" {
				o.Status.Requirements = []v1beta1.SpokeClusterRequirement{needs("llm-v1.3.0")}
				o.Status.Members = []v1beta1.ClusterPoolMember{{Name: "web-1", Phase: v1beta1.PoolMemberCreating, Requires: []string{"vpc-eu"}}}
			}
		}
	}
	made := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "networks", Name: "vpc-eu"}}
	vpc.Status.Planes = planeDeployed(vpc.Status.Planes, "vpc-eu", "vpc", "p1", common.AppStatus{})
	record := trackerOf(t, "vpc-eu", "vpc", "", made)
	for i := range record.Spec.ManagedResources {
		record.Spec.ManagedResources[i].Cluster = ""
	}
	return append(objs, vpc, other, record, made,
		&v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("network")}, blueprintRevision("network", "1.0.0", nil, planeAt("vpc", "1.0.0")), blueprintRevision("network", "2.0.0", nil, planeAt("vpc", "2.0.0")),
		&v1beta1.ClusterPlane{ObjectMeta: fleetMeta("vpc")}, planeRevision("vpc", "1.0.0", fleetComponent("vpc", "k8s-objects", `{}`)),
		planeRevision("networking", "1.0.0", fleetComponent("cni", "helmchart", `{"vpc":"$(context.requires.net.planes.vpc.id)"}`)))
}

func TestSharedInfrastructureIsNotACluster(t *testing.T) {
	h := aFleetHub(t, sharing(t)...)
	clusters, err := h.svc.ListClusters(visiting("niamh"))
	require.NoError(t, err)
	assert.NotContains(t, clusterNames(clusters.Clusters), "vpc-eu")
	_, err = h.svc.DetailCluster(visiting("niamh"), "vpc-eu")
	assert.ErrorIs(t, err, bcode.ErrSpokeClusterNotExist)

	got, err := h.svc.ListSharedInfrastructure(visiting("niamh"))
	require.NoError(t, err)
	require.Equal(t, []string{"vpc-eu", "vpc-eu"}, clusterNames(got.SharedInfrastructure))
	other, vpc := got.SharedInfrastructure[0], got.SharedInfrastructure[1]
	assert.Equal(t, &apisv1.SharedInfrastructure{DeletionPolicy: v1beta1.SharedDeletionPolicyOrphan, RequiredBy: []apisv1.BlueprintBreak{}}, other.Shared, "nothing in its namespace requires it")
	assert.Equal(t, v1beta1.SharedInfrastructureKind, vpc.Kind)
	assert.Equal(t, "vpc-v1.0.0", vpc.Blueprint.Planes[0].Ref.Revision)
	assert.Equal(t, &apisv1.SharedInfrastructure{DeletionPolicy: v1beta1.SharedDeletionPolicyDelete, Settings: map[string][]string{"vpc": {"cidr", "password"}},
		RequiredBy: []apisv1.BlueprintBreak{{Cluster: "data-eu", Blueprint: "persistence", Version: "^1.0"}, {Cluster: "web", Kind: "ClusterPool", Blueprint: "llm", Version: "^1.0"}, {Cluster: "web-1"}}}, vpc.Shared,
		"a member with no SpokeCluster yet counts too")
}

func TestOneSharedInfrastructure(t *testing.T) {
	h := aFleetHub(t, sharing(t)...)
	ctx := visiting("niamh")
	got, err := h.svc.DetailSharedInfrastructure(ctx, "elsewhere", "vpc-eu")
	require.NoError(t, err)
	assert.Equal(t, "elsewhere", got.Metadata.Namespace)

	for name, read := range map[string]func(namespace, name string) error{
		"detail":    func(ns, n string) error { _, err := h.svc.DetailSharedInfrastructure(ctx, ns, n); return err },
		"graph":     func(ns, n string) error { _, err := h.svc.SharedInfrastructureGraph(ctx, ns, n); return err },
		"resources": func(ns, n string) error { _, err := h.svc.ListSharedInfrastructureResources(ctx, ns, n); return err },
	} {
		assert.ErrorIs(t, read(fleetNamespace, "data-eu"), bcode.ErrNoSuchSharedInfrastructure, "%s of a cluster", name)
		assert.ErrorIs(t, read("nowhere", "vpc-eu"), bcode.ErrNoSuchSharedInfrastructure, name)
	}
}

func TestTheGraphHasSharedInfrastructure(t *testing.T) {
	h := aFleetHub(t, sharing(t)...)
	flow := apisv1.PlaneFlow{From: apisv1.PlaneFlowEnd{Of: "vpc-eu", Plane: "vpc"}, To: apisv1.PlaneFlowEnd{Of: "data-eu", Plane: "networking"},
		Items: []apisv1.PlaneFlowItem{{Read: "net.planes.vpc.id", Property: "cni.vpc", Value: "vpc-1"}}}
	got, err := h.svc.SharedInfrastructureGraph(visiting("niamh"), fleetNamespace, "vpc-eu")
	require.NoError(t, err)
	assert.Equal(t, []string{"data-eu", "vpc-eu"}, clusterNames(got.Clusters), "the one in another namespace is not near")
	assert.Contains(t, got.Flows, flow)

	all, err := h.svc.Graph(visiting("niamh"), "")
	require.NoError(t, err)
	assert.Contains(t, clusterNames(all.Clusters), "vpc-eu")
	assert.Contains(t, all.Flows, flow)
	data, err := h.svc.Graph(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	assert.Equal(t, []string{"data-eu", "llm-eu", "vpc-eu"}, clusterNames(data.Clusters))
}

func TestWhatSharedInfrastructureMadeIsOnTheHub(t *testing.T) {
	got, err := aFleetHub(t, sharing(t)...).svc.ListSharedInfrastructureResources(visiting("niamh"), fleetNamespace, "vpc-eu")
	require.NoError(t, err)
	require.Len(t, got.Resources, 1)
	assert.Equal(t, []string{"vpc", "ConfigMap", "vpc-eu", "local"}, []string{got.Resources[0].Plane, got.Resources[0].Kind, got.Resources[0].Name, got.Resources[0].Cluster})
	assert.False(t, got.Resources[0].Missing || got.Resources[0].Unread)
}

func TestBlueprintsAndPlanesOfSharedInfrastructure(t *testing.T) {
	h := aFleetHub(t, sharing(t)...)
	network, err := h.svc.DetailClusterBlueprint(visiting("niamh"), fleetNamespace, "network")
	require.NoError(t, err)
	assert.Equal(t, []apisv1.BlueprintCluster{{Name: "vpc-eu", Kind: v1beta1.SharedInfrastructureKind, Revision: "network-v1.0.0", Health: "Healthy"}}, network.Clusters)
	assert.Equal(t, []apisv1.BlueprintBreak{{Cluster: "data-eu", Blueprint: "persistence", Version: "^1.0"}, {Cluster: "web", Kind: "ClusterPool", Blueprint: "llm", Version: "^1.0"}}, network.Revisions[0].Breaks)
	assert.Empty(t, network.Revisions[1].Breaks)

	vpc, err := h.svc.DetailClusterPlane(visiting("niamh"), fleetNamespace, "vpc")
	require.NoError(t, err)
	assert.Equal(t, []apisv1.PlaneCluster{{Name: "vpc-eu", Kind: v1beta1.SharedInfrastructureKind, Revision: "vpc-v1.0.0"}}, vpc.Clusters)

	pools, err := h.svc.ListClusterPools(visiting("niamh"))
	require.NoError(t, err)
	assert.Equal(t, "net", pools.Pools[1].Status.Requirements[0].Name)
}

func TestNoValueLeavesWithSharedInfrastructure(t *testing.T) {
	h := aFleetHub(t, sharing(t)...)
	ctx := visiting("niamh")
	for name, read := range map[string]func() (interface{}, error){
		"the list":  func() (interface{}, error) { return h.svc.ListSharedInfrastructure(ctx) },
		"one":       func() (interface{}, error) { return h.svc.DetailSharedInfrastructure(ctx, fleetNamespace, "vpc-eu") },
		"the graph": func() (interface{}, error) { return h.svc.Graph(ctx, "") },
	} {
		got, err := read()
		require.NoError(t, err, name)
		raw, err := json.Marshal(got)
		require.NoError(t, err, name)
		assert.NotContains(t, string(raw), neverShown, name)
	}
}

func TestAKubeVelaWithoutSharedInfrastructure(t *testing.T) {
	h := aFleetHub(t, aFleet()...)
	h.fail = func(_, kind string) error {
		if kind == "SharedInfrastructureList" {
			return &meta.NoKindMatchError{GroupKind: v1beta1.SchemeGroupVersion.WithKind(v1beta1.SharedInfrastructureKind).GroupKind()}
		}
		return nil
	}
	clusters, err := h.svc.ListClusters(visiting("niamh"))
	require.NoError(t, err)
	assert.NotEmpty(t, clusters.Clusters)
	shared, err := h.svc.ListSharedInfrastructure(visiting("niamh"))
	require.NoError(t, err)
	assert.Empty(t, shared.SharedInfrastructure)
}
