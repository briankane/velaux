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
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apiserver/pkg/endpoints/request"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	pkgmulticluster "github.com/kubevela/pkg/multicluster"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// updaters lets some people update clusters, and some of them delete clusters, by VelaUX's own roles.
type updaters struct {
	RBACService
	who     map[string]bool
	deletes map[string]bool
}

func (u updaters) Allows(ctx context.Context, resource string, _ func(string) string, actions ...string) (bool, error) {
	if cluster, ok := pkgmulticluster.ClusterFrom(ctx); ok {
		return false, fmt.Errorf("roles are kept on the hub, not on %s", cluster)
	}
	user, ok := request.UserFrom(ctx)
	if !ok || resource != "cluster" || len(actions) != 1 {
		return false, nil
	}
	return actions[0] == "update" && u.who[user.GetName()] || actions[0] == "delete" && u.deletes[user.GetName()], nil
}

// editing is a hub where niamh may update clusters by VelaUX's roles, and oisin may not.
func editing(t *testing.T, objs ...client.Object) *fleetHub {
	h := aFleetHub(t, objs...)
	h.svc.RBACService = updaters{who: map[string]bool{"niamh": true}}
	return h
}

// secretStep has neverShown wherever a step can hold what somebody typed in.
func secretStep(name, typ string) wfTypesv1alpha1.WorkflowStepBase {
	return wfTypesv1alpha1.WorkflowStepBase{Name: name, Type: typ, If: `inputs.token == "` + neverShown + `"`, DependsOn: []string{"before"},
		Meta:       &wfTypesv1alpha1.WorkflowStepMeta{Alias: "Step " + name, Impact: wfTypesv1alpha1.StepImpactDisruptive},
		Inputs:     wfTypesv1alpha1.StepInputs{{From: `$("` + neverShown + `")`, ParameterKey: "token"}},
		Outputs:    wfTypesv1alpha1.StepOutputs{{Name: "out", ValueFrom: `"` + neverShown + `"`}},
		Properties: &runtime.RawExtension{Raw: []byte(`{"password":"` + neverShown + `","batchSize":2}`)}}
}

func secretSteps() []wfTypesv1alpha1.WorkflowStep {
	return []wfTypesv1alpha1.WorkflowStep{
		{WorkflowStepBase: secretStep("all", "step-group"), Mode: "DAG", SubSteps: []wfTypesv1alpha1.WorkflowStepBase{secretStep("roll", "roll-clusters")}},
		{WorkflowStepBase: secretStep("each", "tell"), ForEach: &wfTypesv1alpha1.ForEach{Mode: "DAG", From: neverShown, Key: []string{neverShown}, Items: &apiextensionsv1.JSON{Raw: []byte(`["` + neverShown + `"]`)}}},
	}
}

func aRollout(name string, change func(*v1beta1.ClusterRollout)) *v1beta1.ClusterRollout {
	ro := &v1beta1.ClusterRollout{ObjectMeta: fleetMeta(name)}
	ro.Annotations = map[string]string{"kubectl.kubernetes.io/last-applied-configuration": neverShown}
	ro.Spec.TargetBlueprint = &v1beta1.ClusterRolloutTarget{Name: "llm"}
	ro.Spec.Invoker = &v1beta1.ClusterRolloutInvoker{User: "cormac", Groups: []string{neverShown}}
	ro.Status.Phase = v1beta1.RolloutProgressing
	ro.Status.StartTime = ptr.To(metav1.NewTime(time.Unix(1000, 0)))
	if change != nil {
		change(ro)
	}
	return ro
}

func aStrategy(name string) *v1beta1.ClusterRolloutStrategy {
	st := &v1beta1.ClusterRolloutStrategy{ObjectMeta: fleetMeta(name), Spec: v1beta1.ClusterRolloutStrategySpec{Description: "One by one", Workflow: v1beta1.ClusterRolloutWorkflow{Steps: secretSteps()}}}
	st.Annotations = map[string]string{"kubectl.kubernetes.io/last-applied-configuration": neverShown}
	return st
}

// isCode checks that got is want, whatever its message says.
func isCode(t *testing.T, want *bcode.Bcode, got error, why ...interface{}) {
	t.Helper()
	var is *bcode.Bcode
	require.ErrorAs(t, got, &is, why...)
	assert.Equal(t, want.BusinessCode, is.BusinessCode, why...)
}

func onlyBy(t *testing.T, h *fleetHub, user string) {
	t.Helper()
	for _, c := range h.calls {
		assert.Equal(t, user, c.by, "%s %s", c.verb, c.kind)
	}
}

func shownAs(t *testing.T, v interface{}) string {
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return string(raw)
}

// webhookRefuses is how the API server passes on what KubeVela's webhook says.
func webhookRefuses(why string) error {
	return &apierrors.StatusError{ErrStatus: metav1.Status{Status: metav1.StatusFailure, Code: 403, Reason: metav1.StatusReasonForbidden,
		Message: `admission webhook "validating.core.oam.dev.v1beta1.clusterrollouts" denied the request: ` + why}}
}

func aParentAndItsChildren() []client.Object {
	return []client.Object{
		aRollout("parent", func(r *v1beta1.ClusterRollout) {
			r.Spec.TargetBlueprint = nil
			r.Spec.TargetBlueprints = []v1beta1.ClusterRolloutTarget{{Name: "llm"}, {Name: "workload"}}
			r.Spec.Workflow = &v1beta1.ClusterRolloutWorkflow{Steps: secretSteps()}
			r.Status.Steps = secretSteps()
			r.Status.Workflow = &workflowv1alpha1.WorkflowRunStatus{Steps: []workflowv1alpha1.WorkflowStepStatus{{StepStatus: workflowv1alpha1.StepStatus{Name: "all", Phase: workflowv1alpha1.WorkflowStepPhaseRunning}}}}
			r.Status.TargetBlueprints = []v1beta1.ClusterRolloutTarget{{Name: "llm", Revision: "llm-v1.4.0"}, {Name: "workload", Revision: "workload-v3.1.0"}}
			r.Status.Children = []v1beta1.ClusterRolloutChild{{Name: "kid", UID: "kid", Step: "roll", Blueprint: "llm"}, {Name: "retaken", UID: "gone", Step: "roll"}, {Name: "coming", Step: "roll"}, {Name: "deleted", UID: "deleted", Step: "roll"}}
		}),
		aRollout("kid", func(r *v1beta1.ClusterRollout) {
			r.Status.Parent = &v1beta1.ClusterRolloutParent{Name: "parent", UID: "parent", Step: "roll"}
			r.Status.Steps = secretSteps()
			r.Status.Clusters = []v1beta1.ClusterRolloutCluster{{Name: "llm-eu", To: "llm-v1.4.0", Status: v1beta1.RolloutClusterMoving}}
		}),
		aRollout("retaken", nil),
	}
}

func TestARolloutIsShownWithThoseItStarted(t *testing.T) {
	h := editing(t, aParentAndItsChildren()...)
	got, err := h.svc.DetailClusterRollout(visiting("oisin"), fleetNamespace, "parent")
	require.NoError(t, err)
	require.Len(t, got.ChildRollouts, 1, "only one whose UID is the one on record")
	kid := got.ChildRollouts[0]
	assert.Equal(t, "kid", kid.Metadata.Name)
	assert.Equal(t, "parent", kid.Status.Parent.Name)
	assert.Equal(t, "llm-eu", kid.Status.Clusters[0].Name)
	assert.Len(t, got.Status.Children, 4)
	assert.Equal(t, "workload-v3.1.0", got.Status.TargetBlueprints[1].Revision)
	assert.Equal(t, "cormac", got.Spec.Invoker.User)

	steps := got.Status.Steps
	require.Len(t, steps, 2)
	assert.Equal(t, "Step all", steps[0].Alias)
	assert.Equal(t, "DAG", steps[0].Mode)
	assert.Equal(t, "roll-clusters", steps[0].SubSteps[0].Type)
	assert.Equal(t, []string{"before"}, steps[1].DependsOn)
	assert.Equal(t, "DAG", steps[1].ForEach.Mode)
	assert.NotContains(t, shownAs(t, got), neverShown)
	assert.Contains(t, h.calls, fleetCall{"get", "ClusterRollout", "oisin", "kubevela:ux:reader"})

	_, err = h.svc.DetailClusterRollout(visiting("oisin"), fleetNamespace, "none")
	isCode(t, bcode.ErrNoSuchClusterRollout, err)
	onlyBy(t, h, "oisin")
}

func TestTheRolloutsAreTheNewestFirstWithoutTheirSteps(t *testing.T) {
	objs := aParentAndItsChildren()
	for i, o := range objs {
		o.SetCreationTimestamp(metav1.NewTime(time.Unix(int64(100*i), 0)))
	}
	h := editing(t, objs...)
	got, err := h.svc.ListClusterRollouts(visiting("oisin"))
	require.NoError(t, err)
	var names []string
	for _, r := range got.Rollouts {
		names = append(names, r.Metadata.Name)
		assert.Empty(t, r.Status.Steps)
		assert.Empty(t, r.Status.Clusters)
		assert.Empty(t, r.May)
	}
	assert.Equal(t, []string{"retaken", "kid", "parent"}, names)
	assert.NotNil(t, got.Rollouts[2].Spec.Workflow, "it still says that its steps are its own")
	assert.Len(t, got.Rollouts[2].Status.Children, 4)
	assert.NotContains(t, shownAs(t, got), neverShown)
	assert.Equal(t, []fleetCall{{"list", "ClusterRolloutList", "oisin", "kubevela:ux:reader"}}, h.calls)
}

func waitingFor(name string) *workflowv1alpha1.WorkflowRunStatus {
	return &workflowv1alpha1.WorkflowRunStatus{Steps: []workflowv1alpha1.WorkflowStepStatus{{
		StepStatus:     workflowv1alpha1.StepStatus{Name: "group", Phase: workflowv1alpha1.WorkflowStepPhaseRunning},
		SubStepsStatus: []workflowv1alpha1.StepStatus{{Name: name, Phase: workflowv1alpha1.WorkflowStepPhaseSuspending}}}}}
}

func TestWhatAPersonMayDoToARollout(t *testing.T) {
	const pause, unpause, resume, terminate = apisv1.RolloutActPause, apisv1.RolloutActUnpause, apisv1.RolloutActResume, apisv1.RolloutActTerminate
	for name, tc := range map[string]struct {
		user   string
		change func(*v1beta1.ClusterRollout)
		fail   func(verb, kind string) error
		want   []apisv1.ClusterRolloutAct
	}{
		"one that runs":        {want: []apisv1.ClusterRolloutAct{pause, terminate}},
		"one that is paused":   {change: func(r *v1beta1.ClusterRollout) { r.Spec.Paused = true }, want: []apisv1.ClusterRolloutAct{unpause, terminate}},
		"a sub-step waits":     {change: func(r *v1beta1.ClusterRollout) { r.Status.Workflow = waitingFor("ask") }, want: []apisv1.ClusterRolloutAct{pause, resume, terminate}},
		"one that is undone":   {change: func(r *v1beta1.ClusterRollout) { r.Status.Phase = v1beta1.RolloutRollingBack }, want: []apisv1.ClusterRolloutAct{terminate}},
		"one that is over":     {change: func(r *v1beta1.ClusterRollout) { r.Status.Phase = v1beta1.RolloutFailed }},
		"no role of VelaUX's":  {user: "oisin"},
		"the hub lets nothing": {fail: func(verb, _ string) error { return refuse("patch", verb) }},
		"the hub takes no request": {fail: func(verb, _ string) error { return refuse("patch status", verb) },
			change: func(r *v1beta1.ClusterRollout) { r.Status.Workflow = waitingFor("ask") }, want: []apisv1.ClusterRolloutAct{pause}},
	} {
		t.Run(name, func(t *testing.T) {
			h := editing(t, aRollout("r", tc.change))
			h.fail = tc.fail
			user := tc.user
			if user == "" {
				user = "niamh"
			}
			got, err := h.svc.DetailClusterRollout(visiting(user), fleetNamespace, "r")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.May)
			after := &v1beta1.ClusterRollout{}
			require.NoError(t, h.cli.Get(context.Background(), types.NamespacedName{Namespace: fleetNamespace, Name: "r"}, after))
			assert.Nil(t, after.Status.Request, "asking changes nothing")
			assert.Equal(t, tc.change != nil && name == "one that is paused", after.Spec.Paused)
		})
	}
}

// refuse is Kubernetes refusing a verb, and those that begin with it.
func refuse(refused, verb string) error {
	if strings.HasPrefix(verb, refused) {
		return apierrors.NewForbidden(schema.GroupResource{Group: "core.oam.dev", Resource: "clusterrollouts"}, "r", nil)
	}
	return nil
}

func TestActOnARollout(t *testing.T) {
	old := &v1beta1.ClusterRolloutRequest{Action: v1beta1.RolloutResume, Step: "ask", By: "cormac", Time: ptr.To(metav1.Now())}
	for name, tc := range map[string]struct {
		act    apisv1.ClusterRolloutAct
		step   string
		paused bool
		verb   string
		want   *v1beta1.ClusterRolloutRequest
	}{
		"pause":         {act: apisv1.RolloutActPause, paused: true, verb: "patch", want: old},
		"unpause":       {act: apisv1.RolloutActUnpause, verb: "patch", want: old},
		"resume all":    {act: apisv1.RolloutActResume, verb: "patch status", want: &v1beta1.ClusterRolloutRequest{Action: v1beta1.RolloutResume}},
		"resume a step": {act: apisv1.RolloutActResume, step: "ask", verb: "patch status", want: &v1beta1.ClusterRolloutRequest{Action: v1beta1.RolloutResume, Step: "ask"}},
		"terminate":     {act: apisv1.RolloutActTerminate, step: "ask", verb: "patch status", want: &v1beta1.ClusterRolloutRequest{Action: v1beta1.RolloutTerminate}},
	} {
		t.Run(name, func(t *testing.T) {
			h := editing(t, aRollout("r", func(r *v1beta1.ClusterRollout) {
				r.Spec.Paused = tc.act == apisv1.RolloutActUnpause
				r.Status.Request = old
			}))
			require.NoError(t, h.svc.ActOnClusterRollout(visiting("niamh", "admin"), fleetNamespace, "r", tc.act, tc.step))
			after := &v1beta1.ClusterRollout{}
			require.NoError(t, h.cli.Get(context.Background(), types.NamespacedName{Namespace: fleetNamespace, Name: "r"}, after))
			assert.Equal(t, tc.paused, after.Spec.Paused)
			if tc.want == old {
				assert.Equal(t, "cormac", after.Status.Request.By)
			} else {
				assert.Equal(t, tc.want, after.Status.Request, "KubeVela writes who asked and when")
			}
			assert.Contains(t, h.calls, fleetCall{tc.verb, "ClusterRollout", "niamh", "kubevela:ux:admin"})
		})
	}
	h := editing(t, aRollout("r", nil))
	isCode(t, bcode.ErrClusterRolloutRequest, h.svc.ActOnClusterRollout(visiting("niamh"), fleetNamespace, "r", "explode", ""))
	isCode(t, bcode.ErrNoSuchClusterRollout, h.svc.ActOnClusterRollout(visiting("niamh"), fleetNamespace, "none", apisv1.RolloutActPause, ""))
	h.fail = func(verb, _ string) error {
		if verb == "patch status" {
			return webhookRefuses("status.request: Forbidden: no step waits to be resumed")
		}
		return nil
	}
	err := h.svc.ActOnClusterRollout(visiting("niamh"), fleetNamespace, "r", apisv1.RolloutActResume, "")
	isCode(t, bcode.ErrSpokeClusterRefused, err)
	assert.Equal(t, "no step waits to be resumed", err.(*bcode.Bcode).Message)
}

func TestStartARollout(t *testing.T) {
	llm := v1beta1.ClusterRolloutTarget{Name: "llm", Revision: "llm-v1.4.0"}
	many := []v1beta1.ClusterRolloutTarget{{Name: "persistence"}, llm}
	steps, err := stepsTo(secretSteps())
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		request apisv1.StartClusterRolloutRequest
		named   string
		want    v1beta1.ClusterRolloutSpec
		err     *bcode.Bcode
	}{
		"a version, all at once": {request: apisv1.StartClusterRolloutRequest{TargetBlueprint: &llm, BreakRequirements: true}, named: "llm-v1-4-0-",
			want: v1beta1.ClusterRolloutSpec{TargetBlueprint: &llm, BreakRequirements: true}},
		"the newest, by a strategy": {request: apisv1.StartClusterRolloutRequest{TargetBlueprint: &many[0], Strategy: "slow"}, named: "persistence-",
			want: v1beta1.ClusterRolloutSpec{TargetBlueprint: &many[0], StrategyRef: &v1beta1.ClusterRolloutStrategyReference{Name: "slow"}}},
		"several, by a strategy": {request: apisv1.StartClusterRolloutRequest{TargetBlueprints: many, Strategy: "slow"}, named: "slow-",
			want: v1beta1.ClusterRolloutSpec{TargetBlueprints: many, StrategyRef: &v1beta1.ClusterRolloutStrategyReference{Name: "slow"}}},
		"several, by its own steps": {request: apisv1.StartClusterRolloutRequest{TargetBlueprints: many, Steps: steps}, named: "rollout-",
			want: v1beta1.ClusterRolloutSpec{TargetBlueprints: many, Workflow: &v1beta1.ClusterRolloutWorkflow{Steps: secretSteps()}}},
		"no such blueprint": {request: apisv1.StartClusterRolloutRequest{TargetBlueprints: []v1beta1.ClusterRolloutTarget{llm, {Name: "none"}}}, err: bcode.ErrClusterBlueprintNotExist},
		"another's version": {request: apisv1.StartClusterRolloutRequest{TargetBlueprint: &v1beta1.ClusterRolloutTarget{Name: "persistence", Revision: "llm-v1.4.0"}}, err: bcode.ErrClusterBlueprintNotExist},
		"no such strategy":  {request: apisv1.StartClusterRolloutRequest{TargetBlueprint: &llm, Strategy: "none"}, err: bcode.ErrNoSuchClusterRolloutStrategy},
	} {
		t.Run(name, func(t *testing.T) {
			h := editing(t, append(aFleet(), aStrategy("slow"))...)
			tc.request.Namespace = fleetNamespace
			made, err := h.svc.StartClusterRollout(visiting("niamh"), tc.request)
			if tc.err != nil {
				isCode(t, tc.err, err)
				assert.NotContains(t, h.calls, fleetCall{"create", "ClusterRollout", "niamh", "kubevela:ux:reader"})
				return
			}
			require.NoError(t, err)
			assert.True(t, strings.HasPrefix(made.Name, tc.named) && len(made.Name) > len(tc.named), made.Name)
			ro := &v1beta1.ClusterRollout{}
			require.NoError(t, h.cli.Get(context.Background(), types.NamespacedName{Namespace: made.Namespace, Name: made.Name}, ro))
			assert.JSONEq(t, shownAs(t, tc.want), shownAs(t, ro.Spec))
			assert.Nil(t, ro.Spec.Invoker, "KubeVela writes it")
			assert.Empty(t, ro.Annotations)
			assert.Contains(t, h.calls, fleetCall{"create", "ClusterRollout", "niamh", "kubevela:ux:reader"})
		})
	}
	h := editing(t, aFleet()...)
	h.fail = func(verb, _ string) error {
		if verb == "create" {
			return webhookRefuses("spec.targetBlueprint: Forbidden: others require clusters that would go to llm-v1.4.0")
		}
		return nil
	}
	_, err = h.svc.StartClusterRollout(visiting("niamh"), apisv1.StartClusterRolloutRequest{Namespace: fleetNamespace, TargetBlueprint: &llm})
	isCode(t, bcode.ErrSpokeClusterRefused, err)
	assert.Contains(t, err.(*bcode.Bcode).Message, "others require clusters")

	h.fail = func(verb, _ string) error {
		if verb == "create" {
			return webhookRefuses("spec.targetBlueprint: Forbidden: " + clusterrequires.RolloutBreaks("llm-v1.4.0", []string{"eu, as Application shop/chat: chat needs the plane serving"}))
		}
		return nil
	}
	_, err = h.svc.StartClusterRollout(visiting("niamh"), apisv1.StartClusterRolloutRequest{Namespace: fleetNamespace, TargetBlueprint: &llm})
	isCode(t, bcode.ErrClusterRolloutBreaks, err)
	assert.Equal(t, "updating to llm-v1.4.0 breaks what requires the current version: eu, as Application shop/chat: chat needs the plane serving", err.(*bcode.Bcode).Message)
}
