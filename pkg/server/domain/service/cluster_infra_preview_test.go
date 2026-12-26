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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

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
