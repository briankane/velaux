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
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// sharing is published with vpc-eu, which the pool web, zone-eu and data-eu use, the last by a parameter of its networking, and one
// of its name in another namespace.
func sharing(t *testing.T) []client.Object {
	vpc := &v1beta1.SharedInfrastructure{ObjectMeta: fleetMeta("vpc-eu"), Spec: v1beta1.SharedInfrastructureSpec{Plane: v1beta1.SharedPlaneSpec{Namespace: "networks",
		Components: []common.ApplicationComponent{fleetComponent("vpc", "k8s-objects", `{"cidr":"10.0.0.0/16","password":"`+neverShown+`"}`)},
		Outputs:    []v1beta1.ClusterPlaneOutput{{Name: "id", ValueFrom: v1beta1.ClusterPlaneOutputFrom{Component: "vpc", FieldPath: "data.id"}}}}}}
	vpc.Status = v1beta1.SharedInfrastructureStatus{Health: &v1beta1.SpokeClusterHealth{Status: v1beta1.SpokeHealthy}, Phase: v1beta1.SpokePlaneHealthy, Outputs: map[string]string{"id": "vpc-1"},
		Run: &v1beta1.SpokeClusterPlaneRun{Name: "vpc-eu-plane", Version: "p1", Generation: 1}}
	other := &v1beta1.SharedInfrastructure{ObjectMeta: metav1.ObjectMeta{Namespace: "elsewhere", Name: "vpc-eu", UID: "other"}, Spec: v1beta1.SharedInfrastructureSpec{DeletionPolicy: v1beta1.SharedDeletionPolicyOrphan}}
	net := map[string]v1beta1.SharedInfrastructureReference{"net": {Name: "vpc-eu"}}
	zone := &v1beta1.SharedInfrastructure{ObjectMeta: fleetMeta("zone-eu"), Spec: v1beta1.SharedInfrastructureSpec{Shared: net, Plane: v1beta1.SharedPlaneSpec{
		Components: []common.ApplicationComponent{fleetComponent("zone", "k8s-objects", `{"vpc":"$(context.shared.net.id)"}`)}}}}
	objs := published()
	for _, o := range objs {
		switch o := o.(type) {
		case *v1beta1.SpokeCluster:
			if o.Name == "data-eu" {
				o.Spec.Shared, o.Spec.Properties = net, raw(`{"networking":{"vpc":"$(context.shared.net.id)","password":"`+neverShown+`"}}`)
				o.Status.Shared = []v1beta1.SharedInfrastructureUse{{Name: "net", Infrastructure: "vpc-eu", Ready: true, Outputs: map[string]string{"id": "vpc-1"}}}
			}
		case *v1beta1.ClusterPool:
			if o.Name == "web" {
				o.Spec.Template.Spec.Shared = net
			}
		}
	}
	made := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "networks", Name: "vpc-eu"}}
	record := trackerOf(t, "vpc-eu", v1beta1.SharedInfrastructurePlane, "", made)
	for i := range record.Spec.ManagedResources {
		record.Spec.ManagedResources[i].Cluster = ""
	}
	return append(objs, vpc, other, zone, record, made,
		planeRevision("networking", "1.0.0", fleetComponent("cni", "helmchart", `{"vpc":"$(parameter.vpc)"}`)))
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
	require.Equal(t, []string{"vpc-eu", "vpc-eu", "zone-eu"}, clusterNames(got.SharedInfrastructure))
	other, vpc := got.SharedInfrastructure[0], got.SharedInfrastructure[1]
	assert.Equal(t, v1beta1.SharedDeletionPolicyOrphan, other.Shared.DeletionPolicy)
	assert.Equal(t, []apisv1.SharedInfrastructureUser{}, other.Shared.UsedBy, "nothing in its namespace uses it")
	assert.Equal(t, v1beta1.SharedInfrastructureKind, vpc.Kind)
	assert.Nil(t, vpc.Blueprint)
	assert.Equal(t, v1beta1.SharedDeletionPolicyDelete, vpc.Shared.DeletionPolicy)
	assert.Equal(t, "k8s-objects", vpc.Shared.Plane.Components[0].Type)
	assert.Equal(t, []apisv1.ClusterPlaneOutput{{Name: "id", Component: "vpc"}}, vpc.Shared.Plane.Outputs)
	assert.Equal(t, map[string]string{"id": "vpc-1"}, vpc.Status.Planes[0].Outputs)
	assert.Equal(t, []apisv1.SharedInfrastructureUser{{Name: "data-eu"}, {Name: "web", Kind: "ClusterPool"}, {Name: "zone-eu", Kind: v1beta1.SharedInfrastructureKind}}, vpc.Shared.UsedBy)
}

func TestWhatAClusterAndAPoolShare(t *testing.T) {
	h := aFleetHub(t, sharing(t)...)
	data, err := h.svc.DetailCluster(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	assert.Equal(t, "vpc-eu", data.Spec.Shared["net"].Name)
	assert.Equal(t, map[string][]string{"networking": {"password", "vpc"}}, data.Spec.Properties, "the names of what it sets, and no values")
	assert.True(t, data.Status.Shared[0].Ready)

	web, err := h.svc.DetailClusterPool(visiting("niamh"), fleetNamespace, "web")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"vcluster": {"token"}}, web.Spec.Template.Spec.Properties)
	assert.Equal(t, []v1beta1.SharedInfrastructureUse{{Name: "net", Infrastructure: "vpc-eu", Ready: true, Outputs: map[string]string{"id": "vpc-1"}}}, web.Shared)
	assert.Equal(t, "llm-v1.10.0", web.Revision, "a new cluster starts on the newest")
	assert.Equal(t, v1beta1.ClusterPlaneDeploy, web.Blueprint.Planes[0].Stage)
	assert.NotContains(t, shownAs(t, []interface{}{data, web}), neverShown)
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
	from := apisv1.PlaneFlowEnd{Of: "vpc-eu", Plane: v1beta1.SharedInfrastructurePlane}
	cluster := apisv1.PlaneFlow{From: from, To: apisv1.PlaneFlowEnd{Of: "data-eu", Plane: "networking"},
		Items: []apisv1.PlaneFlowItem{{Read: "context.shared.net.id", Property: "parameter.vpc", Value: "vpc-1"}}}
	other := apisv1.PlaneFlow{From: from, To: apisv1.PlaneFlowEnd{Of: "zone-eu", Plane: v1beta1.SharedInfrastructurePlane},
		Items: []apisv1.PlaneFlowItem{{Read: "context.shared.net.id", Property: "zone.vpc"}}}
	got, err := h.svc.SharedInfrastructureGraph(visiting("niamh"), fleetNamespace, "vpc-eu")
	require.NoError(t, err)
	assert.Equal(t, []string{"data-eu", "vpc-eu", "zone-eu"}, clusterNames(got.Clusters), "the one in another namespace is not near")
	assert.Contains(t, got.Flows, cluster)
	assert.Contains(t, got.Flows, other, "what one reads of another")

	all, err := h.svc.Graph(visiting("niamh"), "")
	require.NoError(t, err)
	assert.Contains(t, clusterNames(all.Clusters), "vpc-eu")
	assert.Contains(t, all.Flows, cluster)
	data, err := h.svc.Graph(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	assert.Equal(t, []string{"data-eu", "llm-eu", "vpc-eu"}, clusterNames(data.Clusters))
}

func TestWhatSharedInfrastructureMadeIsOnTheHub(t *testing.T) {
	got, err := aFleetHub(t, sharing(t)...).svc.ListSharedInfrastructureResources(visiting("niamh"), fleetNamespace, "vpc-eu")
	require.NoError(t, err)
	require.Len(t, got.Resources, 1)
	assert.Equal(t, []string{"plane", "ConfigMap", "vpc-eu", "local"}, []string{got.Resources[0].Plane, got.Resources[0].Kind, got.Resources[0].Name, got.Resources[0].Cluster})
	assert.False(t, got.Resources[0].Missing || got.Resources[0].Unread)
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
