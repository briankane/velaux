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
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func planeStep(name, typ, properties string) wfTypesv1alpha1.WorkflowStep {
	return wfTypesv1alpha1.WorkflowStep{WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: name, Type: typ, Properties: &runtime.RawExtension{Raw: []byte(properties)}}}
}

func stepAt(name string, phase workflowv1alpha1.WorkflowStepPhase) workflowv1alpha1.WorkflowStepStatus {
	return workflowv1alpha1.WorkflowStepStatus{StepStatus: workflowv1alpha1.StepStatus{ID: "id-" + name, Name: name, Type: "builtin-apply-component", Phase: phase}}
}

// aDatabasePlane is a fleet where data-eu's postgres plane has a workflow of its own, part way through, and backup reads it.
func aDatabasePlane() []client.Object {
	objs := aFleet()
	for i, o := range objs {
		switch o := o.(type) {
		case *v1beta1.SpokeCluster:
			if o.Name == "data-eu" {
				o.Status.Planes[1].Revision, o.Status.Planes[1].Application = "postgres-v16.0.0", "data-eu-postgres"
				o.Status.Planes[1].Phase, o.Status.Planes[1].Message = v1beta1.SpokePlaneProgressing, "step ask waits"
				o.Status.Planes[1].Components = []v1beta1.SpokeClusterPlaneComponent{{Name: "db", Phase: v1beta1.SpokePlaneHealthy}, {Name: "users", Phase: v1beta1.SpokePlaneProgressing, Message: "0/1"}}
			}
		case *v1beta1.ClusterBlueprintRevision:
			if o.Name == "persistence-v2.1.0" {
				o.Spec.Blueprint.Planes = append(o.Spec.Blueprint.Planes, planeAt("backup", "1.0.0", "postgres"))
			}
		case *v1beta1.ClusterPlaneRevision:
			if o.Name != "postgres-v16.0.0" {
				continue
			}
			db := fleetComponent("db", "helmchart", `{"password":"`+neverShown+`","allowed":["$(context.planes.networking.podCIDR)"],"size":"$(source.sizes.db)"}`)
			db.Traits = []common.ApplicationTrait{{Type: "scaler", Properties: &runtime.RawExtension{Raw: []byte(`{"replicas":"$(source.sizes.replicas)"}`)}}}
			db.Outputs = wfTypesv1alpha1.StepOutputs{{Name: "dsn", ValueFrom: "output.status.dsn"}}
			users := fleetComponent("users", "k8s-objects", `{"objects":[{"host":"$(component.db.output.status.host)"},{"apiVersion":"core.oam.dev/v1alpha1","kind":"TenantPlane","spec":{"x":"$(component.db.output.status.tenant)"}}]}`)
			users.DependsOn = []string{"db"}
			users.Inputs = wfTypesv1alpha1.StepInputs{{From: "dsn", ParameterKey: "dsn"}}
			o.Spec.Plane.Components = []common.ApplicationComponent{db, users}
			outputsOf(o, "host")
			o.Spec.Plane.Outputs[0].ValueFrom.Component = "db"
			ask := planeStep("ask", "suspend", `{"message":"`+neverShown+`"}`)
			ask.If = "$(parameter.careful)"
			o.Spec.Plane.Workflow = &v1beta1.Workflow{Steps: []wfTypesv1alpha1.WorkflowStep{ask}}
			o.Spec.Plane.Policies = []v1beta1.AppPolicy{{Name: "sized", Type: "override"}}
			objs[i] = o
		}
	}
	app := planeApp("data-eu", "postgres")
	app.Annotations = map[string]string{oam.AnnotationPublishVersion: "p1"}
	app.Spec.Components = []common.ApplicationComponent{fleetComponent("db", "helmchart@v1", `{"password":"`+neverShown+`"}`), fleetComponent("users", "k8s-objects", `{}`)}
	app.Spec.Components[1].DependsOn = []string{"db"}
	app.Spec.Policies = []v1beta1.AppPolicy{{Name: "cluster", Type: "topology", Properties: &runtime.RawExtension{Raw: []byte(`{"x":"` + neverShown + `"}`)}}}
	ask := planeStep("ask", "suspend", `{"message":"`+neverShown+`"}`)
	ask.If = `"` + neverShown + `" != ""`
	group := planeStep("after", "step-group", `{}`)
	group.SubSteps = []wfTypesv1alpha1.WorkflowStepBase{planeStep("tell", "notification", `{"token":"`+neverShown+`"}`).WorkflowStepBase, planeStep("tidy", "request", `{}`).WorkflowStepBase}
	app.Spec.Workflow = &v1beta1.Workflow{Mode: &wfTypesv1alpha1.WorkflowExecuteMode{Steps: "DAG"},
		Steps: []wfTypesv1alpha1.WorkflowStep{planeStep("db", "apply-component", `{"component":"db"}`), ask, planeStep("users", "apply-component", `{"component":"users"}`), group}}
	told := stepAt("after", workflowv1alpha1.WorkflowStepPhaseRunning)
	told.SubStepsStatus = []workflowv1alpha1.StepStatus{{ID: "id-tell", Name: "tell", Type: "notification", Phase: workflowv1alpha1.WorkflowStepPhaseSucceeded}}
	app.Status.Workflow = &common.WorkflowStatus{AppRevision: "p1", Mode: "DAG-DAG", Phase: workflowv1alpha1.WorkflowStateSuspending, Suspend: true, StartTime: metav1.Now(),
		Steps:        []workflowv1alpha1.WorkflowStepStatus{stepAt("db", workflowv1alpha1.WorkflowStepPhaseSucceeded), stepAt("ask", workflowv1alpha1.WorkflowStepPhaseSuspending), told},
		Dependencies: []common.WorkflowStepDependency{{Step: "ask", DependsOn: "db", Source: "expression"}, {Step: "users", DependsOn: "db", Source: "dependsOn"}}}
	app.Status.Services = []common.ApplicationComponentStatus{{Name: "db", Cluster: "data-eu", Healthy: true, Traits: []common.ApplicationTraitStatus{{Type: "scaler-v1", Message: "2/3"}}}}
	return append(objs, app, planeRevision("backup", "1.0.0", fleetComponent("job", "cron-task", `{"host":"$(context.planes.postgres.host)"}`)))
}

func readOf(got *apisv1.PlaneDetail, from, to apisv1.PlaneReadEnd) []apisv1.DataFlowItem {
	for _, r := range got.Reads {
		if r.From == from && r.To == to {
			return r.Items
		}
	}
	return nil
}

func TestAPlaneOnACluster(t *testing.T) {
	h := aFleetHub(t, aDatabasePlane()...)
	got, err := h.svc.ClusterPlaneDetail(visiting("niamh"), "data-eu", "postgres")
	require.NoError(t, err)
	assert.Equal(t, []string{"postgres", "postgres-v16.0.0", "Progressing", "step ask waits", "data-eu-postgres", fleetNamespace},
		[]string{got.Name, got.Revision, string(got.Phase), got.Message, got.Application, got.Namespace})
	assert.Equal(t, []apisv1.PlaneDetailComponent{
		{PlaneComponent: apisv1.PlaneComponent{Name: "db", Type: "helmchart"}, Phase: v1beta1.SpokePlaneHealthy, Traits: []apisv1.PlaneTrait{{Type: "scaler", Message: "2/3"}}},
		{PlaneComponent: apisv1.PlaneComponent{Name: "users", Type: "k8s-objects", DependsOn: []string{"db"}}, Phase: v1beta1.SpokePlaneProgressing, Message: "0/1"},
	}, got.Components)
	assert.Equal(t, []apisv1.PlanePolicy{{Name: "sized", Type: "override"}}, got.Policies, "the ones KubeVela adds are not the plane's")

	w := got.Workflow
	require.NotNil(t, w)
	assert.Equal(t, "DAG", w.Mode)
	assert.Equal(t, workflowv1alpha1.WorkflowStateSuspending, w.Phase)
	assert.True(t, w.Suspend)
	assert.NotNil(t, w.StartTime)
	assert.Nil(t, w.EndTime)
	var steps []string
	for _, s := range w.Steps {
		steps = append(steps, s.ID+" "+string(s.Phase))
		for _, sub := range s.SubStepsStatus {
			steps = append(steps, "- "+sub.ID+" "+string(sub.Phase))
		}
	}
	assert.Equal(t, []string{"id-db succeeded", "id-ask suspending", "users pending", "id-after running", "- id-tell succeeded", "- tidy pending"}, steps, "in the order they are written")
	assert.Equal(t, []string{"apply-component", "suspend", "apply-component", "step-group"}, []string{w.Steps[0].Type, w.Steps[1].Type, w.Steps[2].Type, w.Steps[3].Type})
	base := func(name, typ, cond string, on ...string) apisv1.PlaneWorkflowStepBase {
		return apisv1.PlaneWorkflowStepBase{Name: name, Type: typ, If: cond, DependsOn: on}
	}
	assert.Equal(t, []apisv1.PlaneWorkflowStep{
		{PlaneWorkflowStepBase: base("db", "apply-component", "")}, {PlaneWorkflowStepBase: base("ask", "suspend", "$(parameter.careful)", "db")},
		{PlaneWorkflowStepBase: base("users", "apply-component", "", "db")},
		{PlaneWorkflowStepBase: base("after", "step-group", ""), SubSteps: []apisv1.PlaneWorkflowStepBase{base("tell", "notification", ""), base("tidy", "request", "")}},
	}, w.Spec)

	assert.Equal(t, []apisv1.DataFlowItem{{Read: "planes.networking.podCIDR", Property: "allowed.0", Value: "10.42.0.0/16"}},
		readOf(got, apisv1.PlaneReadEnd{Plane: "networking"}, apisv1.PlaneReadEnd{Component: "db"}))
	assert.Equal(t, []apisv1.DataFlowItem{{Read: "source.sizes.db", Property: "size"}, {Read: "source.sizes.replicas", Property: "replicas", Trait: "scaler"}},
		readOf(got, apisv1.PlaneReadEnd{Source: "sizes"}, apisv1.PlaneReadEnd{Component: "db"}))
	assert.ElementsMatch(t, []apisv1.DataFlowItem{{Read: "component.db.output.status.host", Property: "objects[0].host"}, {Read: "output.status.dsn", Property: "dsn"}},
		readOf(got, apisv1.PlaneReadEnd{Component: "db"}, apisv1.PlaneReadEnd{Component: "users"}), "what a TenantPlane reads is its Tenant's")
	assert.Equal(t, []apisv1.DataFlowItem{{Read: "planes.postgres.host", Property: "job.host", Value: "pg.eu"}},
		readOf(got, apisv1.PlaneReadEnd{Component: "db"}, apisv1.PlaneReadEnd{Plane: "backup"}))
	assert.Len(t, got.Reads, 4)
	assert.NotContains(t, shownAs(t, got), neverShown)
	onlyBy(t, h, "niamh")
}

func TestAPlaneWhoseWorkflowHasNotStarted(t *testing.T) {
	for name, change := range map[string]func(app *v1beta1.Application){
		"it never ran":                 func(app *v1beta1.Application) { app.Status.Workflow = nil },
		"what ran was another version": func(app *v1beta1.Application) { app.Annotations[oam.AnnotationPublishVersion] = "p2" },
	} {
		t.Run(name, func(t *testing.T) {
			objs := aDatabasePlane()
			for _, o := range objs {
				if app, ok := o.(*v1beta1.Application); ok {
					change(app)
				}
			}
			h := aFleetHub(t, objs...)
			got, err := h.svc.ClusterPlaneDetail(visiting("niamh"), "data-eu", "postgres")
			require.NoError(t, err)
			assert.Equal(t, workflowv1alpha1.WorkflowStateInitializing, got.Workflow.Phase)
			assert.False(t, got.Workflow.Suspend)
			require.Len(t, got.Workflow.Steps, 4)
			for _, s := range got.Workflow.Steps {
				assert.Equal(t, workflowv1alpha1.WorkflowStepPhasePending, s.Phase)
			}
			assert.Equal(t, []string{"db"}, got.Workflow.Spec[2].DependsOn, "the order of the components is known before it runs")
			assert.Empty(t, got.Components[0].Traits)
			for _, act := range []apisv1.PlaneWorkflowAct{apisv1.PlaneWorkflowResume, apisv1.PlaneWorkflowRestart, apisv1.PlaneWorkflowTerminate} {
				assert.ErrorIs(t, h.svc.ActOnClusterPlane(visiting("niamh"), "data-eu", "postgres", act), bcode.ErrPlaneWorkflowNotStarted)
			}
		})
	}
}

func TestAPlaneThatWasNotSentYet(t *testing.T) {
	h := aFleetHub(t, aDatabasePlane()...)
	ctx := visiting("niamh")
	got, err := h.svc.ClusterPlaneDetail(ctx, "data-eu", "networking")
	require.NoError(t, err)
	assert.Empty(t, got.Application)
	assert.Nil(t, got.Workflow)
	assert.Equal(t, []apisv1.PlaneDetailComponent{}, got.Components)
	assert.ErrorIs(t, h.svc.ActOnClusterPlane(ctx, "data-eu", "networking", apisv1.PlaneWorkflowRestart), bcode.ErrPlaneWorkflowNotStarted)

	_, err = h.svc.ClusterPlaneDetail(ctx, "data-eu", "vpc")
	assert.ErrorIs(t, err, bcode.ErrPlaneNotOnCluster)
	_, err = h.svc.ClusterPlaneDetail(ctx, "gone", "postgres")
	assert.ErrorIs(t, err, bcode.ErrSpokeClusterNotExist)
	assert.ErrorIs(t, h.svc.ActOnClusterPlane(ctx, "data-eu", "vpc", apisv1.PlaneWorkflowRestart), bcode.ErrPlaneNotOnCluster)
}

// What the status names is only taken for the plane's Application where its label says so too.
func TestAnApplicationOfTheNameThatIsNotThePlanes(t *testing.T) {
	objs := aDatabasePlane()
	for _, o := range objs {
		if app, ok := o.(*v1beta1.Application); ok {
			app.Labels = nil
		}
	}
	h := aFleetHub(t, objs...)
	got, err := h.svc.ClusterPlaneDetail(visiting("niamh"), "data-eu", "postgres")
	require.NoError(t, err)
	assert.Nil(t, got.Workflow)
	assert.Len(t, got.Components, 2, "as the plane was published")
	assert.ErrorIs(t, h.svc.ActOnClusterPlane(visiting("niamh"), "data-eu", "postgres", apisv1.PlaneWorkflowTerminate), bcode.ErrPlaneWorkflowNotStarted)
}

func TestAPlaneOfSharedInfrastructure(t *testing.T) {
	objs := sharing(t)
	for _, o := range objs {
		if si, ok := o.(*v1beta1.SharedInfrastructure); ok && si.Namespace == fleetNamespace {
			si.Status.Planes[0].Application = "vpc-eu-vpc"
		}
		if app, ok := o.(*v1beta1.Application); ok {
			app.Spec.Workflow = &v1beta1.Workflow{Steps: []wfTypesv1alpha1.WorkflowStep{planeStep("vpc", "apply-component", `{"component":"vpc"}`)}}
			app.Status.Workflow = &common.WorkflowStatus{Finished: true, Phase: workflowv1alpha1.WorkflowStateSucceeded}
		}
	}
	h := aFleetHub(t, objs...)
	ctx := visiting("cormac", model.RoleAdmin)
	got, err := h.svc.SharedInfrastructurePlane(ctx, fleetNamespace, "vpc-eu", "vpc")
	require.NoError(t, err)
	assert.Equal(t, "vpc-eu-vpc", got.Application)
	assert.Equal(t, workflowv1alpha1.WorkflowStateSucceeded, got.Workflow.Phase)
	assert.Equal(t, "StepByStep", got.Workflow.Mode)
	require.NoError(t, h.svc.ActOnSharedInfrastructurePlane(ctx, fleetNamespace, "vpc-eu", "vpc", apisv1.PlaneWorkflowRestart))
	_, err = h.svc.SharedInfrastructurePlane(ctx, "nowhere", "vpc-eu", "vpc")
	assert.ErrorIs(t, err, bcode.ErrNoSuchSharedInfrastructure)
	assert.ErrorIs(t, h.svc.ActOnSharedInfrastructurePlane(ctx, "nowhere", "vpc-eu", "vpc", apisv1.PlaneWorkflowRestart), bcode.ErrNoSuchSharedInfrastructure)
}

func TestActOnThePlanesWorkflow(t *testing.T) {
	key := client.ObjectKey{Namespace: fleetNamespace, Name: "data-eu-postgres"}
	for name, tc := range map[string]struct {
		act    apisv1.PlaneWorkflowAct
		change func(w *common.WorkflowStatus)
		want   error
		left   func(t *testing.T, w *common.WorkflowStatus)
	}{
		"resume": {act: apisv1.PlaneWorkflowResume, left: func(t *testing.T, w *common.WorkflowStatus) {
			assert.False(t, w.Suspend)
			assert.Equal(t, workflowv1alpha1.WorkflowStepPhaseRunning, w.Steps[1].Phase)
		}},
		"resume one that runs": {act: apisv1.PlaneWorkflowResume, change: func(w *common.WorkflowStatus) { w.Suspend = false }, want: bcode.ErrPlaneWorkflowNotWaiting},
		"terminate": {act: apisv1.PlaneWorkflowTerminate, left: func(t *testing.T, w *common.WorkflowStatus) {
			assert.True(t, w.Terminated)
			assert.Equal(t, workflowv1alpha1.WorkflowStepPhaseFailed, w.Steps[1].Phase)
		}},
		"terminate one that ended": {act: apisv1.PlaneWorkflowTerminate, change: func(w *common.WorkflowStatus) { w.Finished = true }, want: bcode.ErrWorkflowNotTerminable},
		"restart":                  {act: apisv1.PlaneWorkflowRestart, left: func(t *testing.T, w *common.WorkflowStatus) { assert.Nil(t, w) }},
		"something else":           {act: "rollback", want: bcode.ErrClusterRolloutRequest},
	} {
		t.Run(name, func(t *testing.T) {
			objs := aDatabasePlane()
			for _, o := range objs {
				if app, ok := o.(*v1beta1.Application); ok && tc.change != nil {
					tc.change(app.Status.Workflow)
				}
			}
			h := aFleetHub(t, objs...)
			err := h.svc.ActOnClusterPlane(visiting("cormac", model.RoleAdmin), "data-eu", "postgres", tc.act)
			onlyBy(t, h, "cormac")
			app := &v1beta1.Application{}
			require.NoError(t, h.cli.Get(context.Background(), key, app))
			if tc.want != nil {
				assert.ErrorIs(t, err, tc.want)
				return
			}
			require.NoError(t, err)
			tc.left(t, app.Status.Workflow)
			assert.NotEmpty(t, app.Spec.Components)
		})
	}
	h := aFleetHub(t, aDatabasePlane()...)
	h.fail = func(verb, kind string) error {
		if verb == "patch status" && kind == "Application" {
			return apierrors.NewForbidden(schema.GroupResource{Resource: "applications"}, "", errors.New("no"))
		}
		return nil
	}
	isCode(t, bcode.ErrClusterInfraForbidden, h.svc.ActOnClusterPlane(visiting("niamh"), "data-eu", "postgres", apisv1.PlaneWorkflowTerminate))
}

func TestTheComponentsOfAPlaneAreInTheClustersStatus(t *testing.T) {
	got, err := aFleetHub(t, aDatabasePlane()...).svc.DetailCluster(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	assert.Contains(t, shownAs(t, got), `"components":[{"name":"db","phase":"Healthy"},{"name":"users","phase":"Progressing","message":"0/1"}]`)
}

func TestRanDefinition(t *testing.T) {
	for name, want := range map[string]string{"scaler": "scaler", "scaler-v2": "scaler", "scaler-v1.2.0": "scaler", "scaler-v1.2.0-alpha.1": "scaler", "my-vault": "my-vault"} {
		if got := ranDefinition(name); got != want {
			t.Errorf("%s: got %s, want %s", name, got, want)
		}
	}
}
