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
	"context"
	"encoding/json"
	"testing"
	"time"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func setTo(p v1beta1.ClusterBlueprintPlane, values string) v1beta1.ClusterBlueprintPlane {
	p.Properties = &runtime.RawExtension{Raw: []byte(values)}
	return p
}

func outputsOf(r *v1beta1.ClusterPlaneRevision, names ...string) *v1beta1.ClusterPlaneRevision {
	for _, n := range names {
		r.Spec.Plane.Outputs = append(r.Spec.Plane.Outputs, v1beta1.ClusterPlaneOutput{Name: n, ValueFrom: v1beta1.ClusterPlaneOutputFrom{Component: "db", FieldPath: neverShown}})
	}
	return r
}

func sourcesOf(r *v1beta1.ClusterPlaneRevision, all ...v1beta1.ClusterPlaneSource) *v1beta1.ClusterPlaneRevision {
	for _, s := range all {
		s.Properties = raw(`{"name":"` + neverShown + `"}`)
		r.Spec.Plane.Sources = append(r.Spec.Plane.Sources, s)
	}
	return r
}

func triggersOf(r *v1beta1.ClusterPlaneRevision, all ...v1beta1.ClusterPlaneTrigger) *v1beta1.ClusterPlaneRevision {
	for _, x := range all {
		x.Source.Properties = raw(`{"schedule":"` + neverShown + `"}`)
		x.Operation.Parameters = raw(`{"password":"` + neverShown + `"}`)
		r.Spec.Plane.Triggers = append(r.Spec.Plane.Triggers, x)
	}
	return r
}

// published is aFleet with more versions around it: persistence goes back to 1.9.0, workload requires every llm, and web is a
// pool of a fixed size and stores one that is sized by use.
func published() []client.Object {
	pinned := spokeOn("data-pinned", "persistence", "persistence-v2.1.0")
	pinned.Spec.BlueprintRef.Revision = "persistence-v2.1.0"
	down := spokeOn("data-down", "persistence", "")
	down.Status.Connection = v1beta1.ConnectionStateDisconnected
	down.Status.Health = &v1beta1.SpokeClusterHealth{Status: v1beta1.SpokeHealthy}
	arriving := spokeOn("arriving", "persistence", "llm-v1.3.0")
	arriving.Status.Health = &v1beta1.SpokeClusterHealth{Status: v1beta1.SpokeProgressing}
	needs := func(blueprint, version string) []v1beta1.ClusterBlueprintRequirement {
		return []v1beta1.ClusterBlueprintRequirement{{Name: "models", Blueprint: blueprint, Version: version, Use: v1beta1.RequireAll}}
	}
	template := v1beta1.ClusterPoolTemplate{Spec: spokeOn("any", "llm", "").Spec}
	template.Spec.Mode, template.Spec.Properties = v1beta1.SpokeClusterModeProvision, raw(`{"vcluster":{"token":"`+neverShown+`"},"serve":{}}`)
	pool := func(name string, spec v1beta1.ClusterPoolSpec) *v1beta1.ClusterPool {
		p := &v1beta1.ClusterPool{ObjectMeta: fleetMeta(name), Spec: spec}
		p.Annotations = map[string]string{"kubectl.kubernetes.io/last-applied-configuration": neverShown}
		p.Spec.Template = template
		return p
	}
	replacing := &v1beta1.ClusterPoolUpdateStrategy{Type: v1beta1.PoolRollingUpdate, MaxSurge: ptr.To(intstr.FromInt32(2)), MaxUnavailable: ptr.To(intstr.FromString("25%"))}
	stores := pool("stores", v1beta1.ClusterPoolSpec{UpdateStrategy: replacing, Autoscaling: &v1beta1.ClusterPoolAutoscaling{MinReplicas: 1, MaxReplicas: 3, ScaleDownAfter: &metav1.Duration{Duration: 10 * time.Minute},
		Metrics: []v1beta1.ClusterPoolMetric{{Type: "Utilization", Resource: "cpu", Target: 60}}}})
	stores.Status = v1beta1.ClusterPoolStatus{Replicas: 1, ReadyReplicas: 1, DesiredReplicas: 2, OutdatedReplicas: 1, Members: []v1beta1.ClusterPoolMember{{Name: "data-eu", Index: ptr.To(int32(0)), Phase: v1beta1.PoolMemberReady, Outdated: true}}}
	stores.Spec.Operations = []v1beta1.ClusterPoolOperation{{When: v1beta1.PoolJoin, Template: "smoke-test", ServiceAccountName: "ops", Timeout: &metav1.Duration{Duration: time.Minute}, Parameters: raw(`{"token":"` + neverShown + `"}`)}}
	return append(aFleet(), pinned, down, arriving,
		&v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("workload")}, &v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("draft")},
		blueprintRevision("persistence", "1.9.0", nil, setTo(planeAt("postgres", "15.0.0"), `{"password":"`+neverShown+`","size":{"a":1,"b":2}}`)),
		blueprintRevision("persistence", "2.0.0", nil, setTo(planeAt("postgres", "15.0.0"), `{"password":"`+neverShown+`-changed","size":{"b":2, "a":1}}`)),
		blueprintRevision("workload", "3.2.0", needs("llm", ">=1.3.0"), planeAt("run", "1.0.0")),
		planeRevision("postgres", "15.0.0", fleetComponent("db", "helmchart", `{}`)),
		outputsOf(planeRevision("serve", "2.0.0", fleetComponent("api", "webservice", `{"env":"$(context.requires.db.planes.postgres.host)","all":"$(context.requires.db)"}`)), "url", "model"),
		&v1beta1.ClusterPlane{ObjectMeta: fleetMeta("postgres"), Spec: v1beta1.ClusterPlaneSpec{Parameter: neverShown}},
		&v1beta1.ClusterPlane{ObjectMeta: fleetMeta("unused")},
		pool("web", v1beta1.ClusterPoolSpec{UpdateStrategy: replacing, Replicas: ptr.To(int32(2))}), stores,
	)
}

func revisionNames(b *apisv1.ClusterBlueprint) []string {
	out := []string{}
	for _, r := range b.Revisions {
		out = append(out, r.Name)
	}
	return out
}

func detailBlueprint(t *testing.T, name string, objs ...client.Object) *apisv1.ClusterBlueprint {
	t.Helper()
	got, err := aFleetHub(t, objs...).svc.DetailClusterBlueprint(visiting("niamh"), fleetNamespace, name)
	require.NoError(t, err)
	return got
}

func TestABlueprintWithItsVersionsAndClusters(t *testing.T) {
	objs := published()
	for _, o := range objs {
		if b, ok := o.(*v1beta1.ClusterBlueprint); ok && b.Name == "llm" {
			b.Status.LatestRevision = "llm-v1.10.0"
		}
	}
	got := detailBlueprint(t, "llm", objs...)
	assert.Equal(t, "llm-v1.10.0", got.Latest)
	assert.Equal(t, []string{"llm-v1.10.0", "llm-v1.4.0", "llm-v1.3.0"}, revisionNames(got), "the newest first, by version")
	assert.Equal(t, "1.4.0", got.Revisions[1].Version)
	assert.Equal(t, "serve-v2.0.0", got.Revisions[1].Spec.Planes[0].Ref.Revision)
	assert.Equal(t, "llm-v1-4-0", got.Rollout)
	assert.Equal(t, []apisv1.BlueprintCluster{{Name: "llm-eu", Revision: "llm-v1.3.0"}}, got.Clusters, "the one it is on, not the one it is going to")
	assert.Equal(t, []apisv1.BlueprintRequiredBy{{Blueprint: "workload", Version: ">=1.3.0", Clusters: 1}}, got.RequiredBy)

	data := detailBlueprint(t, "persistence", objs...)
	assert.Empty(t, data.Rollout)
	assert.Equal(t, []apisv1.BlueprintCluster{{Name: "arriving", Health: "Progressing"}, {Name: "data-down", Health: "Disconnected"}, {Name: "data-eu", Revision: "persistence-v2.1.0"},
		{Name: "data-pinned", Revision: "persistence-v2.1.0", Pinned: true}}, data.Clusters, "a cluster on another blueprint's revision is on none of this one's")

	draft := detailBlueprint(t, "draft", objs...)
	assert.Equal(t, []apisv1.ClusterBlueprintRevision{}, draft.Revisions)
	assert.Equal(t, []apisv1.BlueprintCluster{}, draft.Clusters)
}

func TestARolloutThatIsOverMovesNothing(t *testing.T) {
	objs := published()
	for _, o := range objs {
		if r, ok := o.(*v1beta1.ClusterRollout); ok {
			r.Spec.TargetBlueprint = nil
		}
	}
	assert.Empty(t, detailBlueprint(t, "llm", objs...).Rollout, "one that is for no blueprint of its own")
	later := &v1beta1.ClusterRollout{ObjectMeta: fleetMeta("later"), Spec: v1beta1.ClusterRolloutSpec{TargetBlueprint: &v1beta1.ClusterRolloutTarget{Name: "llm"}}}
	later.Status.Phase = v1beta1.RolloutPaused
	assert.Equal(t, "later", detailBlueprint(t, "llm", append(objs, later)...).Rollout)
	later.Status.Phase = v1beta1.RolloutFailed
	assert.Empty(t, detailBlueprint(t, "llm", append(objs, later)...).Rollout)
}

func TestWhatMovingABlueprintsClustersWouldBreak(t *testing.T) {
	at := func(b *apisv1.ClusterBlueprint) map[string][]apisv1.BlueprintBreak {
		out := map[string][]apisv1.BlueprintBreak{}
		for _, r := range b.Revisions {
			out[r.Version] = r.Breaks
		}
		return out
	}
	lost := []apisv1.BlueprintBreak{{Cluster: "llm-eu", Blueprint: "llm", Version: ">=2.0.0"}}
	assert.Equal(t, map[string][]apisv1.BlueprintBreak{"2.1.0": nil, "2.0.0": nil, "1.9.0": lost}, at(detailBlueprint(t, "persistence", published()...)))

	for name, change := range map[string]func(*v1beta1.SpokeCluster){
		"a pinned cluster is not moved":            func(sc *v1beta1.SpokeCluster) { sc.Spec.BlueprintRef.Revision = "persistence-v2.1.0" },
		"nor one that is to be there":              func(sc *v1beta1.SpokeCluster) { sc.Status.AssignedBlueprint.Revision = "persistence-v1.9.0" },
		"nor one that follows another blueprint":   func(sc *v1beta1.SpokeCluster) { sc.Spec.BlueprintRef.Name = "llm" },
		"one out of the range is not put out more": func(sc *v1beta1.SpokeCluster) { sc.Status.DispatchedRevision = "persistence-v1.8.0" },
	} {
		t.Run(name, func(t *testing.T) {
			objs := published()
			for _, o := range objs {
				if sc, ok := o.(*v1beta1.SpokeCluster); ok && sc.Name == "data-eu" {
					change(sc)
				}
			}
			assert.Empty(t, at(detailBlueprint(t, "persistence", objs...))["1.9.0"])
		})
	}
}

func TestSettingsSayWhatDiffersAndNotWhatTheyAre(t *testing.T) {
	got := detailBlueprint(t, "persistence", published()...)
	of := func(i int) map[string]int {
		return got.Revisions[i].Spec.Planes[len(got.Revisions[i].Spec.Planes)-1].Settings
	}
	assert.Equal(t, map[string]int{"password": 1, "size": 1}, of(2))
	assert.Equal(t, map[string]int{"password": 2, "size": 1}, of(1), "one password differs, and the same size is written another way")
	assert.Equal(t, map[string]int{"password": 1}, of(0), "2.1.0 is back on the first password")
}

func TestWhatBlueprintsReadOfEachOther(t *testing.T) {
	flow := func(of, plane, to, into string, items ...apisv1.PlaneFlowItem) apisv1.PlaneFlow {
		return apisv1.PlaneFlow{From: apisv1.PlaneFlowEnd{Of: of, Plane: plane}, To: apisv1.PlaneFlowEnd{Of: to, Plane: into}, Items: items}
	}
	item := func(read, property string) apisv1.PlaneFlowItem {
		return apisv1.PlaneFlowItem{Read: read, Property: property}
	}
	objs := published()
	for _, o := range objs {
		if r, ok := o.(*v1beta1.ClusterPlaneRevision); ok && r.Name == "postgres-v16.0.0" {
			outputsOf(r, "host", "port")
		}
	}
	toLLM := flow("persistence", "postgres", "llm", "serve", item("db.planes.postgres.host", "api.all"), item("db.planes.postgres.port", "api.all"), item("db.planes.postgres.host", "api.env"))
	toWorkload := flow("llm", "serve", "workload", "run", item("models[*].planes.serve.url", "config.models"), item("models[*].planes.serve.model", "config.models"))

	llm := detailBlueprint(t, "llm", objs...)
	assert.Equal(t, []apisv1.PlaneFlow{toLLM, toWorkload}, llm.Revisions[0].Flows)
	was := flow("persistence", "postgres", "llm", "serve", item("db.planes.postgres.host", "api.env.0.value"), item("db.planes.postgres.port", "api.env.0.value"))
	assert.Equal(t, []apisv1.PlaneFlow{was}, llm.Revisions[2].Flows, "1.3.0 has a serve that puts nothing out")

	data := detailBlueprint(t, "persistence", objs...)
	assert.Equal(t, []apisv1.PlaneFlow{toLLM}, data.Revisions[0].Flows)
	assert.Equal(t, []apisv1.PlaneFlow{flow("persistence", "postgres", "llm", "serve", item("db.planes.postgres.host", "api.env"))}, data.Revisions[2].Flows,
		"1.9.0 has a postgres that puts nothing out, so only what is named is read")

	all, err := aFleetHub(t, objs...).svc.ListClusterBlueprints(visiting("niamh"))
	require.NoError(t, err)
	names := []string{}
	for _, b := range all.Blueprints {
		names = append(names, b.Metadata.Name)
		for _, r := range b.Revisions {
			assert.Nil(t, r.Flows)
		}
	}
	assert.Equal(t, []string{"draft", "llm", "llm-v1.0.0", "persistence", "workload"}, names)
}

func TestAPlaneWithWhereItIsUsed(t *testing.T) {
	h := aFleetHub(t, published()...)
	got, err := h.svc.DetailClusterPlane(visiting("niamh"), fleetNamespace, "postgres")
	require.NoError(t, err)
	require.Len(t, got.Revisions, 2)
	assert.Equal(t, "postgres-v16.0.0", got.Revisions[0].Name)
	assert.Equal(t, []apisv1.ClusterPlaneComponent{{PlaneComponent: apisv1.PlaneComponent{Name: "db", Type: "helmchart"}}}, got.Revisions[0].Spec.Components)
	assert.Equal(t, &apisv1.ClusterPlaneWorkflow{Mode: "DAG", Steps: []apisv1.PlaneWorkflowStep{{PlaneWorkflowStepBase: apisv1.PlaneWorkflowStepBase{Name: "db", Type: "apply-component"}}}},
		got.Revisions[0].Spec.Workflow)
	assert.Equal(t, []apisv1.PlaneSource{{Name: "sizes", Type: "configmap-local"}, {Name: "notice", Type: "http-get", AutoUpdate: true}}, got.Revisions[0].Spec.Sources)
	assert.Empty(t, got.Revisions[1].Spec.Sources)
	assert.Equal(t, []apisv1.PlaneTrigger{{Name: "nightly", Type: "cronjob", Template: "backup", ServiceAccount: "database-operations"}}, got.Revisions[0].Spec.Triggers)
	assert.Equal(t, []apisv1.PlaneUse{{Blueprint: "persistence", Revision: "persistence-v2.1.0", Newest: true, Plane: "postgres-v16.0.0"},
		{Blueprint: "persistence", Revision: "persistence-v2.0.0", Plane: "postgres-v15.0.0"}, {Blueprint: "persistence", Revision: "persistence-v1.9.0", Plane: "postgres-v15.0.0"}}, got.UsedBy)
	assert.Empty(t, got.Clusters, "no cluster was sent a revision of it yet")

	objs := published()
	for _, o := range objs {
		if sc, ok := o.(*v1beta1.SpokeCluster); ok && sc.Name == "data-eu" {
			sc.Status.Planes[1].Revision = "postgres-v16.0.0"
		}
	}
	all, err := aFleetHub(t, objs...).svc.ListClusterPlanes(visiting("niamh"))
	require.NoError(t, err)
	require.Len(t, all.Planes, 2)
	assert.Equal(t, []apisv1.PlaneCluster{{Name: "data-eu", Revision: "postgres-v16.0.0"}}, all.Planes[0].Clusters)
	assert.Equal(t, &apisv1.ClusterPlane{Metadata: all.Planes[1].Metadata, Revisions: []apisv1.ClusterPlaneRevision{}, UsedBy: []apisv1.PlaneUse{}, Clusters: []apisv1.PlaneCluster{},
		Unpublished: apisv1.UnpublishedClusterPlane{ClusterSpecPublication: apisv1.ClusterSpecPublication{Changed: true},
			Spec: apisv1.ClusterPlaneSpec{Stage: v1beta1.ClusterPlaneDeploy, Components: []apisv1.ClusterPlaneComponent{}, Workflow: &apisv1.ClusterPlaneWorkflow{Mode: "DAG", Steps: []apisv1.PlaneWorkflowStep{}}}}}, all.Planes[1])
}

func TestAPublishedPlaneWithAWorkflowOfItsOwn(t *testing.T) {
	step := func(name, kind, props string) wfTypesv1alpha1.WorkflowStep {
		return wfTypesv1alpha1.WorkflowStep{WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: name, Type: kind, Properties: &runtime.RawExtension{Raw: []byte(props)}}}
	}
	objs := published()
	for _, o := range objs {
		if r, ok := o.(*v1beta1.ClusterPlaneRevision); ok && r.Name == "postgres-v16.0.0" {
			plane := &r.Spec.Plane
			plane.Components = append(plane.Components, common.ApplicationComponent{Name: "users", Type: "k8s-objects", DependsOn: []string{"db"},
				Properties: &runtime.RawExtension{Raw: []byte(`{"size":"$(source.sizes.data.small)"}`)}, Traits: []common.ApplicationTrait{{Type: "labels"}}})
			plane.Policies = []v1beta1.AppPolicy{{Name: "keep", Type: "garbage-collect"}}
			plane.Workflow = &v1beta1.Workflow{Steps: []wfTypesv1alpha1.WorkflowStep{step("install", "apply-component", `{"component":"db"}`),
				step("approve", "suspend", `{"message":"`+neverShown+`"}`), step("people", "apply-component", `{"component":"users"}`)}}
		}
	}
	got, err := aFleetHub(t, objs...).svc.DetailClusterPlane(visiting("niamh"), fleetNamespace, "postgres")
	require.NoError(t, err)
	spec := got.Revisions[0].Spec
	assert.Equal(t, []string{"labels"}, spec.Components[1].Traits)
	assert.Equal(t, []apisv1.PlanePolicy{{Name: "keep", Type: "garbage-collect"}}, spec.Policies)
	assert.Equal(t, "StepByStep", spec.Workflow.Mode)
	assert.Equal(t, []string{"install", "approve", "people"}, []string{spec.Workflow.Steps[0].Name, spec.Workflow.Steps[1].Name, spec.Workflow.Steps[2].Name})
	assert.Contains(t, spec.Reads, apisv1.PlaneRead{From: apisv1.PlaneReadEnd{Source: "sizes"}, To: apisv1.PlaneReadEnd{Component: "users"},
		Items: []apisv1.DataFlowItem{{Read: "source.sizes.data.small", Property: "size"}}})
	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), neverShown)
}

func TestClusterPools(t *testing.T) {
	joining := []kvfleet.PoolRun{{SpokeClusterPoolOperation: v1beta1.SpokeClusterPoolOperation{Operation: "stores-0-join", When: v1beta1.PoolJoin, For: "join", Template: "smoke-test", Result: v1beta1.PoolOperationFailed, Message: "no answer"}, Waits: true}}
	objs := published()
	for _, o := range objs {
		if sc, ok := o.(*v1beta1.SpokeCluster); ok && sc.Name == "data-eu" {
			sc.Status.PoolOperations = []v1beta1.SpokeClusterPoolOperation{joining[0].SpokeClusterPoolOperation}
		}
	}
	h := aFleetHub(t, objs...)
	cluster, err := h.svc.DetailCluster(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	assert.Equal(t, joining, cluster.Status.PoolOperations)
	got, err := h.svc.ListClusterPools(visiting("niamh"))
	require.NoError(t, err)
	require.Len(t, got.Pools, 2)
	stores, web := got.Pools[0], got.Pools[1]
	assert.Equal(t, &apisv1.ClusterPoolAutoscaling{MinReplicas: 1, MaxReplicas: 3, ScaleDownAfter: &metav1.Duration{Duration: 10 * time.Minute}}, stores.Spec.Autoscaling)
	assert.Nil(t, stores.Spec.Replicas)
	assert.Equal(t, int32(2), stores.Status.DesiredReplicas)
	assert.Equal(t, "data-eu", stores.Status.Members[0].Name)
	assert.NotEmpty(t, stores.Status.Members[0].Revision)
	assert.Equal(t, []kvfleet.PoolOperation{{When: v1beta1.PoolJoin, Template: "smoke-test", ServiceAccount: "ops", Timeout: &metav1.Duration{Duration: time.Minute}, Sets: []string{"token"}}}, stores.Spec.Operations)
	assert.Equal(t, joining, stores.Status.Members[0].Operations)
	assert.Equal(t, int32(1), stores.Status.OutdatedReplicas)
	assert.True(t, stores.Status.Members[0].Outdated)
	assert.Equal(t, &v1beta1.ClusterPoolUpdateStrategy{Type: v1beta1.PoolRollingUpdate, MaxSurge: ptr.To(intstr.FromInt32(2)), MaxUnavailable: ptr.To(intstr.FromString("25%"))}, web.Spec.UpdateStrategy)
	assert.Equal(t, ptr.To(int32(2)), web.Spec.Replicas)
	assert.Equal(t, "llm", web.Spec.Template.Spec.BlueprintRef.Name)
}

func TestABlueprintOrPlaneThatIsNotThere(t *testing.T) {
	svc := aFleetHub(t, published()...).svc
	for _, at := range [][2]string{{fleetNamespace, "gone"}, {"elsewhere", "llm"}, {"elsewhere", "postgres"}} {
		_, err := svc.DetailClusterBlueprint(visiting("niamh"), at[0], at[1])
		assert.ErrorIs(t, err, bcode.ErrNoSuchClusterBlueprint)
		_, err = svc.DetailClusterPlane(visiting("niamh"), at[0], at[1])
		assert.ErrorIs(t, err, bcode.ErrNoSuchClusterPlane)
	}
}

func TestBlueprintsOfAnotherNamespaceAreApart(t *testing.T) {
	theirs := blueprintRevision("persistence", "9.0.0", nil)
	theirs.Namespace = "elsewhere"
	mine := &v1beta1.ClusterBlueprint{ObjectMeta: metav1.ObjectMeta{Namespace: "elsewhere", Name: "persistence"}}
	h := aFleetHub(t, append(published(), theirs, mine)...)
	got, err := h.svc.DetailClusterBlueprint(visiting("niamh"), "elsewhere", "persistence")
	require.NoError(t, err)
	assert.Equal(t, []string{"persistence-v9.0.0"}, revisionNames(got))
	assert.Empty(t, got.Clusters)
	assert.Empty(t, got.RequiredBy)
	assert.Empty(t, got.Revisions[0].Flows)
	got, err = h.svc.DetailClusterBlueprint(visiting("niamh"), fleetNamespace, "persistence")
	require.NoError(t, err)
	assert.Equal(t, []string{"persistence-v2.1.0", "persistence-v2.0.0", "persistence-v1.9.0"}, revisionNames(got))
}

// readsOfTheRest is every read of blueprints, planes and pools.
func readsOfTheRest(ctx context.Context, svc *clusterInfraServiceImpl) map[string]func() (interface{}, error) {
	return map[string]func() (interface{}, error){
		"the blueprints": func() (interface{}, error) { return svc.ListClusterBlueprints(ctx) },
		"a blueprint":    func() (interface{}, error) { return svc.DetailClusterBlueprint(ctx, fleetNamespace, "persistence") },
		"the planes":     func() (interface{}, error) { return svc.ListClusterPlanes(ctx) },
		"a plane":        func() (interface{}, error) { return svc.DetailClusterPlane(ctx, fleetNamespace, "postgres") },
		"the pools":      func() (interface{}, error) { return svc.ListClusterPools(ctx) },
	}
}

func TestNoValueOrCredentialLeavesWithABlueprintPlaneOrPool(t *testing.T) {
	h := aFleetHub(t, published()...)
	for name, read := range readsOfTheRest(visiting("cormac", model.RoleAdmin), h.svc) {
		t.Run(name, func(t *testing.T) {
			got, err := read()
			require.NoError(t, err)
			raw, err := json.Marshal(got)
			require.NoError(t, err)
			nevers := []string{neverShown, "aHVudGVyMg", "credential", `"parameter":`, "fieldPath"}
			// A pool names the properties its clusters set, without their values.
			if name != "the pools" {
				nevers = append(nevers, "properties")
			}
			for _, never := range nevers {
				assert.NotContains(t, string(raw), never)
			}
		})
	}
}

func TestBlueprintsPlanesAndPoolsAreReadAsThePerson(t *testing.T) {
	for name, tc := range map[string]struct {
		ctx       context.Context
		by, group string
	}{
		"a viewer": {visiting("niamh"), "niamh", utils.UXReaderGroup},
		"an admin": {visiting("cormac", model.RoleAdmin), "cormac", utils.UXAdminGroup},
	} {
		t.Run(name, func(t *testing.T) {
			h := aFleetHub(t, published()...)
			h.svc.RBACService = updaters{who: map[string]bool{"niamh": true, "cormac": true}}
			for _, read := range readsOfTheRest(tc.ctx, h.svc) {
				_, err := read()
				require.NoError(t, err)
			}
			seen := map[string]bool{}
			for _, c := range h.calls {
				seen[c.verb+" "+c.kind] = true
				assert.Equal(t, []string{tc.by, tc.group}, []string{c.by, c.group}, "%s %s", c.verb, c.kind)
			}
			for _, call := range []string{"list ClusterBlueprintList", "list ClusterPlaneList", "list ClusterPlaneRevisionList", "list ClusterPoolList"} {
				assert.True(t, seen[call], call)
			}
		})
	}
}
