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
	"errors"
	"testing"
	"time"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func setTo(p v1beta1.ClusterBlueprintPlane, values string) v1beta1.ClusterBlueprintPlane {
	p.Values = &runtime.RawExtension{Raw: []byte(values)}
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
	template := v1beta1.ClusterPoolTemplate{Components: []common.ApplicationComponent{fleetComponent("cluster", "vcluster", `{"token":"`+neverShown+`"}`)},
		Spec: spokeOn("any", "llm", "").Spec}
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
			Spec: apisv1.ClusterPlaneSpec{Components: []apisv1.ClusterPlaneComponent{}, Workflow: &apisv1.ClusterPlaneWorkflow{Mode: "DAG", Steps: []apisv1.PlaneWorkflowStep{}}}}}, all.Planes[1])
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
	got, err := aFleetHub(t, published()...).svc.ListClusterPools(visiting("niamh"))
	require.NoError(t, err)
	require.Len(t, got.Pools, 2)
	stores, web := got.Pools[0], got.Pools[1]
	assert.Equal(t, &apisv1.ClusterPoolAutoscaling{MinReplicas: 1, MaxReplicas: 3, ScaleDownAfter: &metav1.Duration{Duration: 10 * time.Minute}}, stores.Spec.Autoscaling)
	assert.Nil(t, stores.Spec.Replicas)
	assert.Equal(t, int32(2), stores.Status.DesiredReplicas)
	assert.Equal(t, "data-eu", stores.Status.Members[0].Name)
	assert.Equal(t, int32(1), stores.Status.OutdatedReplicas)
	assert.True(t, stores.Status.Members[0].Outdated)
	assert.Equal(t, &v1beta1.ClusterPoolUpdateStrategy{Type: v1beta1.PoolRollingUpdate, MaxSurge: ptr.To(intstr.FromInt32(2)), MaxUnavailable: ptr.To(intstr.FromString("25%"))}, web.Spec.UpdateStrategy)
	assert.Equal(t, ptr.To(int32(2)), web.Spec.Replicas)
	assert.Equal(t, "llm", web.Spec.Template.Spec.BlueprintRef.Name)
}

func TestScaleAClusterPool(t *testing.T) {
	n := func(i int32) *int32 { return &i }
	refusal := &apierrors.StatusError{ErrStatus: metav1.Status{Status: metav1.StatusFailure, Code: 403, Reason: metav1.StatusReasonForbidden,
		Message: `admission webhook "pools.example.com" denied the request: at most 5 clusters in platform`}}
	pools := schema.GroupResource{Group: "core.oam.dev", Resource: "clusterpools"}
	for name, tc := range map[string]struct {
		pool   string
		size   apisv1.ScaleClusterPoolRequest
		fail   error
		want   func(*v1beta1.ClusterPoolSpec)
		status int32
		says   string
	}{
		"a fixed size":                       {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(5)}, want: func(s *v1beta1.ClusterPoolSpec) { s.Replicas = n(5) }},
		"to none":                            {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(0)}, want: func(s *v1beta1.ClusterPoolSpec) { s.Replicas = n(0) }},
		"the bounds of one sized by use":     {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Min: n(2), Max: n(4)}, want: func(s *v1beta1.ClusterPoolSpec) { s.Autoscaling.MinReplicas, s.Autoscaling.MaxReplicas = 2, 4 }},
		"a fixed size for one sized by use":  {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Replicas: n(5)}, status: 400, says: "autoscaled"},
		"both for one sized by use":          {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Replicas: n(5), Min: n(1), Max: n(2)}, status: 400, says: "autoscaled"},
		"both for a fixed size":              {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(5), Min: n(1), Max: n(2)}, status: 400, says: "fixed size"},
		"bounds for a fixed size":            {pool: "web", size: apisv1.ScaleClusterPoolRequest{Min: n(1), Max: n(2)}, status: 400, says: "fixed size"},
		"nothing said":                       {pool: "web", status: 400, says: "fixed size"},
		"half said":                          {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Min: n(1)}, status: 400, says: "autoscaled"},
		"fewer than none":                    {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(-1)}, status: 400, says: "less than 0"},
		"by use from none":                   {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Min: n(0), Max: n(2)}, status: 400, says: "at least 1"},
		"the fewest over the most":           {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Min: n(3), Max: n(2)}, status: 400, says: "can't be more than max"},
		"a pool that is not there":           {pool: "gone", size: apisv1.ScaleClusterPoolRequest{Replicas: n(1)}, status: 404, says: "no such pool"},
		"what a webhook refuses":             {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(9)}, fail: refusal, status: 400, says: "at most 5 clusters in platform"},
		"somebody Kubernetes does not let":   {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(9)}, fail: apierrors.NewForbidden(pools, "web", errors.New("no")), status: 403, says: "you don't have permission"},
		"one changed at the same time":       {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(9)}, fail: apierrors.NewConflict(pools, "web", errors.New("no")), status: 409, says: "the pool was changed"},
		"one that the API server won't take": {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(9)}, fail: apierrors.NewInvalid(schema.GroupKind{Kind: "ClusterPool"}, "web", nil), status: 400, says: "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			h := aFleetHub(t, published()...)
			h.svc.RBACService = updaters{who: map[string]bool{"niamh": true}, deletes: map[string]bool{"niamh": true}}
			all := func() []v1beta1.ClusterPool {
				l := &v1beta1.ClusterPoolList{}
				require.NoError(t, h.cli.List(context.Background(), l))
				return l.Items
			}
			want := all()
			h.fail = func(verb, _ string) error {
				if verb == "patch" {
					return tc.fail
				}
				return nil
			}
			err := h.svc.ScaleClusterPool(visiting("niamh"), fleetNamespace, tc.pool, tc.size)
			h.fail = nil
			now := all()
			for i := range want {
				if want[i].Name == tc.pool && tc.want != nil {
					tc.want(&want[i].Spec)
				}
				want[i].ResourceVersion, now[i].ResourceVersion = "", ""
			}
			assert.Equal(t, want, now, "the size and nothing else")
			if tc.status == 0 {
				require.NoError(t, err)
				return
			}
			var why *bcode.Bcode
			require.ErrorAs(t, err, &why)
			assert.Equal(t, tc.status, why.HTTPCode)
			assert.Contains(t, why.Message, tc.says)
			assert.NotContains(t, why.Message, "admission webhook")
		})
	}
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
			for _, never := range []string{neverShown, "aHVudGVyMg", "credential", "properties", `"parameter":`, "fieldPath"} {
				assert.NotContains(t, string(raw), never)
			}
		})
	}
}

func TestBlueprintsPlanesAndPoolsAreReadAndScaledAsThePerson(t *testing.T) {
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
			require.NoError(t, h.svc.ScaleClusterPool(tc.ctx, fleetNamespace, "web", apisv1.ScaleClusterPoolRequest{Replicas: ptr.To(int32(3))}))
			seen := map[string]bool{}
			for _, c := range h.calls {
				seen[c.verb+" "+c.kind] = true
				assert.Equal(t, []string{tc.by, tc.group}, []string{c.by, c.group}, "%s %s", c.verb, c.kind)
			}
			for _, call := range []string{"list ClusterBlueprintList", "list ClusterPlaneList", "list ClusterPlaneRevisionList", "list ClusterPoolList", "get ClusterPool", "patch ClusterPool"} {
				assert.True(t, seen[call], call)
			}
		})
	}
}

func TestShrinkingAClusterPoolTakesDelete(t *testing.T) {
	n := func(i int32) *int32 { return &i }
	for name, tc := range map[string]struct {
		pool    string
		size    apisv1.ScaleClusterPoolRequest
		refused bool
	}{
		"more":                   {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(3)}},
		"as many":                {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(2)}},
		"fewer":                  {pool: "web", size: apisv1.ScaleClusterPoolRequest{Replicas: n(1)}, refused: true},
		"higher bounds":          {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Min: n(2), Max: n(5)}},
		"a lower most":           {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Min: n(1), Max: n(2)}, refused: true},
		"a lower fewest":         {pool: "stores-of-2", size: apisv1.ScaleClusterPoolRequest{Min: n(1), Max: n(5)}, refused: true},
		"a lower most, more few": {pool: "stores", size: apisv1.ScaleClusterPoolRequest{Min: n(2), Max: n(2)}, refused: true},
	} {
		t.Run(name, func(t *testing.T) {
			for who, deletes := range map[string]bool{"oisin": false, "niamh": true} {
				h := aFleetHub(t, published()...)
				h.svc.RBACService = updaters{who: map[string]bool{"niamh": true, "oisin": true}, deletes: map[string]bool{"niamh": true}}
				if tc.pool == "stores-of-2" {
					p := &v1beta1.ClusterPool{}
					require.NoError(t, h.cli.Get(context.Background(), types.NamespacedName{Namespace: fleetNamespace, Name: "stores"}, p))
					p.Name, p.ResourceVersion, p.Spec.Autoscaling.MinReplicas = tc.pool, "", 2
					require.NoError(t, h.cli.Create(context.Background(), p))
				}
				at := types.NamespacedName{Namespace: fleetNamespace, Name: tc.pool}
				before, after := &v1beta1.ClusterPool{}, &v1beta1.ClusterPool{}
				require.NoError(t, h.cli.Get(context.Background(), at, before))
				err := h.svc.ScaleClusterPool(visiting(who), at.Namespace, at.Name, tc.size)
				if deletes || !tc.refused {
					require.NoError(t, err, who)
					continue
				}
				assert.ErrorIs(t, err, bcode.ErrClusterPoolShrink, who)
				require.NoError(t, h.cli.Get(context.Background(), at, after))
				assert.Equal(t, before.Spec, after.Spec)
			}
		})
	}
	t.Run("one that grew since it was read", func(t *testing.T) {
		h := aFleetHub(t, published()...)
		h.svc.RBACService = updaters{who: map[string]bool{"oisin": true}}
		at := types.NamespacedName{Namespace: fleetNamespace, Name: "web"}
		h.fail = func(verb, _ string) error {
			if verb != "patch" {
				return nil
			}
			p := &v1beta1.ClusterPool{}
			if err := h.cli.Get(context.Background(), at, p); err != nil {
				return err
			}
			p.Spec.Replicas = n(6)
			return h.cli.Update(context.Background(), p)
		}
		assert.ErrorIs(t, h.svc.ScaleClusterPool(visiting("oisin"), at.Namespace, at.Name, apisv1.ScaleClusterPoolRequest{Replicas: n(3)}), bcode.ErrClusterPoolChanged)
		now := &v1beta1.ClusterPool{}
		require.NoError(t, h.cli.Get(context.Background(), at, now))
		assert.Equal(t, int32(6), *now.Spec.Replicas)
	})
}
