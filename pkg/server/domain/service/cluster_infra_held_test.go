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
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	workflowv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

func clusterHook(name, step, title string, hook v2alpha1.OperationHook) *v2alpha1.OperationTemplate {
	t := &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name},
		Spec: v2alpha1.OperationTemplateSpec{Attach: v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeCluster, Hook: &hook}}}
	t.Spec.Workflow.Steps = []workflowv1alpha1.WorkflowStep{{WorkflowStepBase: workflowv1alpha1.WorkflowStepBase{Name: "it", Type: step, Meta: &workflowv1alpha1.WorkflowStepMeta{Alias: title}}}}
	return t
}

// clusterHooks run before a cluster is removed, and before one on workload moves to 3.2.0 or later.
func clusterHooks() []client.Object {
	return []client.Object{
		clusterHook("keep-data", oamoperation.RemoveStepType, "Remove the Cluster", v2alpha1.OperationHook{Remove: &v2alpha1.OperationRemoval{}}),
		clusterHook("drain", oamoperation.UpgradeStepType, "Move the Cluster", v2alpha1.OperationHook{Upgrade: &v2alpha1.OperationUpgrade{Blueprint: "workload", Namespace: fleetNamespace, To: ">=3.2.0"}}),
	}
}

func says(kind, reason, message string) []metav1.Condition {
	return []metav1.Condition{{Type: kind, Status: metav1.ConditionTrue, Reason: reason, Message: message, LastTransitionTime: metav1.NewTime(time.Unix(1700000000, 0))}}
}

func TestAClusterSaysWhatItsUpgradeWaitsFor(t *testing.T) {
	moving := func() *v1beta1.SpokeCluster {
		sc := spokeOn("moving", "llm", "llm-v1.3.0")
		sc.Spec.BlueprintRef.Revision = "llm-v1.4.0"
		return sc
	}
	op := oamoperation.NewUpgrade("drain", moving(), v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetCluster, Name: "moving"},
		v2alpha1.OperationUpgraded{UID: "moving", Namespace: fleetNamespace, From: "1.3.0", To: "1.4.0", Revision: "llm-v1.3.0", Clusters: []string{"moving"}, Cluster: &v2alpha1.OperationUpgradedCluster{Blueprint: "llm"}}, nil)
	for name, tc := range map[string]struct {
		reason, message string
		change          func(*v1beta1.SpokeCluster)
		without         bool
		want            *apisv1.ClusterUpgrade
	}{
		"nothing":         {},
		"its Operation":   {reason: kvtenancy.RemovalWaitingForOperation, message: "waits for Operation platform/x", want: &apisv1.ClusterUpgrade{State: "Running", Operation: op.Name}},
		"one that failed": {reason: kvtenancy.RemovalOperationFailed, want: &apisv1.ClusterUpgrade{State: "Failed", Operation: op.Name}},
		"to be connected": {reason: kvtenancy.RemovalWaitingForOthers, message: "waits for the cluster to be connected", without: true, want: &apisv1.ClusterUpgrade{State: "Waiting", Reason: "waits for the cluster to be connected"}},
		"the Operation of the upgrade before": {reason: kvtenancy.RemovalWaitingForOperation, message: "waits for Operation platform/y, of its upgrade to 1.3.0", without: true,
			want: &apisv1.ClusterUpgrade{State: "Running", Reason: "waits for Operation platform/y, of its upgrade to 1.3.0"}},
		"nothing once it is to stay": {reason: kvtenancy.RemovalWaitingForOperation, change: func(sc *v1beta1.SpokeCluster) { sc.Spec.BlueprintRef.Revision = "llm-v1.3.0" }},
	} {
		t.Run(name, func(t *testing.T) {
			sc := moving()
			if tc.reason != "" {
				sc.Status.Conditions = says(kvtenancy.ConditionUpgradeHeld, tc.reason, tc.message)
			}
			if tc.change != nil {
				tc.change(sc)
			}
			objs := append(aFleet(), sc)
			if !tc.without {
				objs = append(objs, op.DeepCopy())
			}
			h := aFleetHub(t, objs...)
			one, err := h.svc.DetailCluster(visiting("niamh"), "moving")
			require.NoError(t, err)
			all, err := h.svc.ListClusters(visiting("niamh"))
			require.NoError(t, err)
			for _, c := range append(all.Clusters, one) {
				if c.Metadata.Name != "moving" || tc.want == nil {
					assert.Nil(t, c.Upgrade, c.Metadata.Name)
					continue
				}
				require.NotNil(t, c.Upgrade)
				got := *c.Upgrade
				got.Started = time.Time{}
				want := *tc.want
				want.From, want.To = "1.3.0", "1.4.0"
				assert.Equal(t, want, got)
			}
		})
	}
}

func TestAClusterSaysWhatItsRemovalWaitsFor(t *testing.T) {
	op := oamoperation.NewRemoval("", v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetCluster, Name: "going"}, v2alpha1.OperationRemoved{UID: "going"}).Name
	for name, tc := range map[string]struct {
		reason, message string
		want            apisv1.Removal
	}{
		"nothing":                   {want: apisv1.Removal{State: "Going"}},
		"its Operation":             {reason: kvtenancy.RemovalWaitingForOperation, want: apisv1.Removal{State: "Running", Operation: op}},
		"one that failed":           {reason: kvtenancy.RemovalOperationFailed, want: apisv1.Removal{State: "Failed", Operation: op}},
		"one that can't be started": {reason: kvtenancy.RemovalOperationRefused, message: "two templates", want: apisv1.Removal{State: "Waiting", Reason: "two templates"}},
	} {
		t.Run(name, func(t *testing.T) {
			now := metav1.Now()
			sc := spokeOn("going", "llm", "llm-v1.3.0")
			sc.DeletionTimestamp, sc.Finalizers = &now, []string{v1beta1.SpokeClusterRemovalFinalizer}
			if tc.reason != "" {
				sc.Status.Conditions = says(kvtenancy.ConditionRemovalHeld, tc.reason, tc.message)
			}
			got, err := aFleetHub(t, append(append(aFleet(), clusterHooks()...), sc)...).svc.DetailCluster(visiting("niamh"), "going")
			require.NoError(t, err)
			require.NotNil(t, got.Removal)
			assert.Nil(t, got.RemovalHook, "it is under way")
			got.Removal.Deleted = time.Time{}
			assert.Equal(t, tc.want, *got.Removal)
		})
	}
}

func TestAClusterSaysWhatRunsFirst(t *testing.T) {
	held := spokeOn("held", "workload", "workload-v3.1.0")
	held.Finalizers = []string{v1beta1.SpokeClusterRemovalFinalizer}
	h := aFleetHub(t, append(append(aFleet(), clusterHooks()...), held, &v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("workload")},
		blueprintRevision("workload", "3.2.0", nil, planeAt("run", "1.0.0")), blueprintRevision("workload", "3.10.0", nil, planeAt("run", "1.0.0")))...)

	got, err := h.svc.DetailCluster(visiting("niamh"), "held")
	require.NoError(t, err)
	assert.Nil(t, got.Removal)
	assert.Equal(t, &apisv1.RemovalHook{Template: "keep-data", Step: "Remove the Cluster"}, got.RemovalHook)
	free, err := h.svc.DetailCluster(visiting("niamh"), "bare")
	require.NoError(t, err)
	assert.Nil(t, free.RemovalHook, "KubeVela does not hold it")

	choices, err := h.svc.ListBlueprintChoices(visiting("niamh"), "held")
	require.NoError(t, err)
	before := map[string]*apisv1.UpgradeHook{}
	for _, b := range choices.Blueprints {
		for _, r := range b.Revisions {
			before[r.Name] = r.UpgradeHook
		}
	}
	assert.Equal(t, map[string]*apisv1.UpgradeHook{
		"workload-v3.10.0": {Template: "drain", Step: "Move the Cluster", From: "3.1.0", To: "3.10.0"},
		"workload-v3.2.0":  {Template: "drain", Step: "Move the Cluster", From: "3.1.0", To: "3.2.0"},
		"workload-v3.1.0":  nil, "persistence-v2.1.0": nil, "llm-v1.10.0": nil, "llm-v1.4.0": nil, "llm-v1.3.0": nil,
	}, before)

	for name, revision := range map[string]string{"the newest": "", "one": "workload-v3.2.0"} {
		does, err := h.svc.PreviewClusterRollout(visiting("niamh"), apisv1.PreviewClusterRolloutRequest{Namespace: fleetNamespace, Targets: []v1beta1.ClusterRolloutTarget{{Name: "workload", Revision: revision}}})
		require.NoError(t, err)
		first := map[string]string{}
		for _, c := range does.Changes {
			first[c.Name] = c.RunsFirst
		}
		assert.Equal(t, "drain", first["held"], name)
	}
}

func TestAPoolSaysWhatItsClustersWaitFor(t *testing.T) {
	now := metav1.Now()
	objs := published()
	for _, o := range objs {
		if sc, ok := o.(*v1beta1.SpokeCluster); ok && sc.Name == "data-eu" {
			sc.DeletionTimestamp, sc.Finalizers = &now, []string{v1beta1.SpokeClusterRemovalFinalizer}
			sc.Status.Conditions = says(kvtenancy.ConditionRemovalHeld, kvtenancy.RemovalOperationFailed, "")
		}
	}
	h := aFleetHub(t, objs...)
	one, err := h.svc.DetailClusterPool(visiting("niamh"), fleetNamespace, "stores")
	require.NoError(t, err)
	all, err := h.svc.ListClusterPools(visiting("niamh"))
	require.NoError(t, err)
	cluster, err := h.svc.DetailCluster(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	require.Equal(t, "Failed", cluster.Removal.State)
	for _, p := range []*apisv1.ClusterPool{one, all.Pools[0]} {
		assert.Equal(t, cluster.Removal, p.Status.Members[0].Removal, "as the cluster's own page has it")
		assert.Nil(t, p.Status.Members[0].Upgrade)
	}
}
