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
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func (s *clusterInfraServiceImpl) ListClusterRollouts(ctx context.Context) (*apisv1.ListClusterRolloutsResponse, error) {
	var rollouts v1beta1.ClusterRolloutList
	if err := s.KubeClient.List(ctx, &rollouts); err != nil {
		return nil, clusterInfraError(err)
	}
	out := &apisv1.ListClusterRolloutsResponse{Rollouts: []*apisv1.ClusterRollout{}}
	for i := range rollouts.Items {
		r := showRollout(&rollouts.Items[i])
		r.Status.Steps, r.Status.Workflow, r.Status.Clusters = nil, nil, nil
		if r.Spec.Workflow != nil {
			r.Spec.Workflow.Steps = []apisv1.ClusterRolloutStep{}
		}
		out.Rollouts = append(out.Rollouts, r)
	}
	slices.SortFunc(out.Rollouts, func(a, b *apisv1.ClusterRollout) int {
		return cmp.Or(b.Metadata.CreationTimestamp.Compare(a.Metadata.CreationTimestamp.Time), byNameThenNamespace(a.Metadata, b.Metadata))
	})
	return out, nil
}

func (s *clusterInfraServiceImpl) DetailClusterRollout(ctx context.Context, namespace, name string) (*apisv1.ClusterRollout, error) {
	ro, err := s.rollout(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	out := showRollout(ro)
	out.May = s.mayDo(ctx, ro)
	if len(ro.Status.Children) == 0 {
		return out, nil
	}
	var near v1beta1.ClusterRolloutList
	if err := s.KubeClient.List(ctx, &near, client.InNamespace(namespace)); err != nil {
		return nil, clusterRolloutError(err)
	}
	by := byKey(near.Items)
	for _, c := range ro.Status.Children {
		// Another may have taken the name of one that was deleted.
		if child := by[types.NamespacedName{Namespace: namespace, Name: c.Name}]; child != nil && c.UID != "" && child.UID == c.UID {
			out.ChildRollouts = append(out.ChildRollouts, showRollout(child))
		}
	}
	return out, nil
}

func (s *clusterInfraServiceImpl) rollout(ctx context.Context, namespace, name string) (*v1beta1.ClusterRollout, error) {
	ro := &v1beta1.ClusterRollout{}
	if err := s.KubeClient.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, ro); err != nil {
		return nil, clusterRolloutError(err)
	}
	return ro, nil
}

// showRollout leaves out what the steps are given, which can be a password, and the groups of whoever started it.
func showRollout(ro *v1beta1.ClusterRollout) *apisv1.ClusterRollout {
	spec, st := ro.Spec, ro.Status
	out := &apisv1.ClusterRollout{Metadata: metaOf(ro),
		Spec: apisv1.ClusterRolloutSpec{TargetBlueprint: spec.TargetBlueprint, TargetBlueprints: spec.TargetBlueprints, StrategyRef: spec.StrategyRef,
			Paused: spec.Paused, BreakRequirements: spec.BreakRequirements},
		Status: apisv1.ClusterRolloutStatus{Phase: st.Phase, Message: st.Message, TargetRevision: st.TargetRevision, TargetBlueprints: st.TargetBlueprints,
			Steps: showSteps(st.Steps), Counts: st.Counts, Clusters: st.Clusters, Children: st.Children, Parent: st.Parent, Requests: st.Requests,
			StartTime: st.StartTime, CompletionTime: st.CompletionTime},
	}
	if spec.Workflow != nil {
		out.Spec.Workflow = &apisv1.ClusterRolloutWorkflow{Steps: showSteps(spec.Workflow.Steps)}
	}
	if spec.Invoker != nil {
		out.Spec.Invoker = &apisv1.ClusterRolloutInvoker{User: spec.Invoker.User}
	}
	if st.Workflow != nil {
		out.Status.Workflow = &apisv1.ClusterRolloutProgress{Suspend: st.Workflow.Suspend, Steps: st.Workflow.Steps}
	}
	return out
}

// showSteps is steps without what each is given.
func showSteps(steps []wfTypesv1alpha1.WorkflowStep) []apisv1.ClusterRolloutStep {
	base := func(b wfTypesv1alpha1.WorkflowStepBase) apisv1.ClusterRolloutStepBase {
		out := apisv1.ClusterRolloutStepBase{Name: b.Name, Type: b.Type, Meta: b.Meta, DependsOn: b.DependsOn}
		if b.Meta != nil {
			out.Alias = b.Meta.Alias
		}
		return out
	}
	out := make([]apisv1.ClusterRolloutStep, 0, len(steps))
	for _, step := range steps {
		shown := apisv1.ClusterRolloutStep{ClusterRolloutStepBase: base(step.WorkflowStepBase), Mode: string(step.Mode)}
		for _, sub := range step.SubSteps {
			shown.SubSteps = append(shown.SubSteps, base(sub))
		}
		if step.ForEach != nil {
			shown.ForEach = &apisv1.ClusterRolloutLoop{Mode: string(step.ForEach.Mode)}
		}
		out = append(out, shown)
	}
	return out
}

// mayDo is what the person asking may do to ro: what fits how it stands, less what VelaUX's roles leave out, less what the hub
// refuses them when it is tried and not kept.
func (s *clusterInfraServiceImpl) mayDo(ctx context.Context, ro *v1beta1.ClusterRollout) []apisv1.ClusterRolloutAct {
	if ro.Over() || !s.mayUpdate(ctx) {
		return nil
	}
	hub := func(act apisv1.ClusterRolloutAct) bool { return s.act(ctx, ro, act, "", client.DryRunAll) == nil }
	var may []apisv1.ClusterRolloutAct
	pause := apisv1.RolloutActPause
	if ro.Spec.Paused {
		pause = apisv1.RolloutActUnpause
	}
	// One that is being undone does not heed a pause.
	if ro.Status.Phase != v1beta1.RolloutRollingBack && hub(pause) {
		may = append(may, pause)
	}
	if waits(ro.Status.Workflow) && hub(apisv1.RolloutActResume) {
		may = append(may, apisv1.RolloutActResume)
	}
	if hub(apisv1.RolloutActTerminate) {
		may = append(may, apisv1.RolloutActTerminate)
	}
	return may
}

// waits reports whether a step waits for somebody.
func waits(progress *workflowv1alpha1.WorkflowRunStatus) bool {
	is := func(s workflowv1alpha1.StepStatus) bool {
		return s.Phase == workflowv1alpha1.WorkflowStepPhaseSuspending
	}
	return progress != nil && slices.ContainsFunc(progress.Steps, func(s workflowv1alpha1.WorkflowStepStatus) bool {
		return is(s.StepStatus) || slices.ContainsFunc(s.SubStepsStatus, is)
	})
}

// mayUpdate is whether VelaUX's roles let the person asking change clusters and what sets them up.
func (s *clusterInfraServiceImpl) mayUpdate(ctx context.Context) bool {
	return s.may(ctx, "update")
}

// may is whether VelaUX's roles let the person asking do action to clusters.
func (s *clusterInfraServiceImpl) may(ctx context.Context, action string) bool {
	ok, err := s.RBACService.Allows(ctx, "cluster", func(string) string { return "" }, action)
	if err != nil {
		klog.Warningf("failed to check whether somebody may %s clusters: %s", action, err.Error())
	}
	return ok && err == nil
}

func (s *clusterInfraServiceImpl) ActOnClusterRollout(ctx context.Context, namespace, name string, act apisv1.ClusterRolloutAct, step string) error {
	ro, err := s.rollout(ctx, namespace, name)
	if err != nil {
		return err
	}
	if err := s.act(ctx, ro, act, step); err != nil {
		return clusterRolloutError(err)
	}
	return nil
}

// act has the hub do act to ro. A pause is in the spec, and the rest are asked for in the status, where KubeVela writes who
// asked and when.
func (s *clusterInfraServiceImpl) act(ctx context.Context, ro *v1beta1.ClusterRollout, act apisv1.ClusterRolloutAct, step string, opts ...client.PatchOption) error {
	// The answer is written into what is patched.
	ro = ro.DeepCopy()
	if act == apisv1.RolloutActPause || act == apisv1.RolloutActUnpause {
		var patch struct {
			Spec struct {
				Paused bool `json:"paused"`
			} `json:"spec"`
		}
		patch.Spec.Paused = act == apisv1.RolloutActPause
		raw, err := json.Marshal(patch)
		if err != nil {
			return err
		}
		return s.KubeClient.Patch(ctx, ro, client.RawPatch(types.MergePatchType, raw), opts...)
	}
	// Null takes out what is left of a request that KubeVela has not done yet.
	type request struct {
		Action v1beta1.ClusterRolloutAction `json:"action"`
		Step   *string                      `json:"step"`
		By     *string                      `json:"by"`
		Time   *string                      `json:"time"`
	}
	var patch struct {
		Status struct {
			Request request `json:"request"`
		} `json:"status"`
	}
	switch act { //nolint:exhaustive // a pause is above
	case apisv1.RolloutActResume:
		patch.Status.Request.Action = v1beta1.RolloutResume
		if step != "" {
			patch.Status.Request.Step = &step
		}
	case apisv1.RolloutActTerminate:
		patch.Status.Request.Action = v1beta1.RolloutTerminate
	default:
		return bcode.ErrClusterRolloutRequest
	}
	raw, err := json.Marshal(patch)
	if err != nil {
		return err
	}
	var sub []client.SubResourcePatchOption
	for _, o := range opts {
		sub = append(sub, &client.SubResourcePatchOptions{PatchOptions: *(&client.PatchOptions{}).ApplyOptions([]client.PatchOption{o})})
	}
	return s.KubeClient.Status().Patch(ctx, ro, client.RawPatch(types.MergePatchType, raw), sub...)
}

func (s *clusterInfraServiceImpl) StartClusterRollout(ctx context.Context, request apisv1.StartClusterRolloutRequest) (*apisv1.ClusterInfraRef, error) {
	namespace := cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS)
	targets := request.TargetBlueprints
	if request.TargetBlueprint != nil {
		targets = append([]v1beta1.ClusterRolloutTarget{*request.TargetBlueprint}, targets...)
	}
	// KubeVela would take a rollout of what is not there, and wait for it.
	for _, t := range targets {
		if err := s.canFollow(ctx, namespace, v1beta1.BlueprintReference(t)); err != nil {
			return nil, err
		}
	}
	ro := &v1beta1.ClusterRollout{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, GenerateName: rolloutName(request)},
		Spec: v1beta1.ClusterRolloutSpec{TargetBlueprint: request.TargetBlueprint, TargetBlueprints: request.TargetBlueprints, BreakRequirements: request.BreakRequirements}}
	if request.Strategy != "" {
		if _, err := s.strategy(ctx, namespace, request.Strategy); err != nil {
			return nil, err
		}
		ro.Spec.StrategyRef = &v1beta1.ClusterRolloutStrategyReference{Name: request.Strategy}
	}
	if len(request.Steps) > 0 {
		steps, err := stepsFrom(request.Steps)
		if err != nil {
			return nil, err
		}
		ro.Spec.Workflow = &v1beta1.ClusterRolloutWorkflow{Steps: steps}
	}
	if err := s.KubeClient.Create(ctx, ro); err != nil {
		return nil, clusterRolloutError(err)
	}
	return &apisv1.ClusterInfraRef{Name: ro.Name, Namespace: ro.Namespace}, nil
}

// rolloutName is what the name of a rollout begins with: the version it moves clusters to or, for one of several blueprints,
// its strategy.
func rolloutName(request apisv1.StartClusterRolloutRequest) string {
	name := cmp.Or(request.Strategy, "rollout")
	if t := request.TargetBlueprint; t != nil {
		name = cmp.Or(t.Revision, t.Name)
	}
	name = strings.ReplaceAll(name, ".", "-")
	return strings.TrimRight(name[:min(len(name), 50)], "-") + "-"
}

// stepsFrom is steps as KubeVela has them.
func stepsFrom(steps []apisv1.WorkflowStep) ([]wfTypesv1alpha1.WorkflowStep, error) {
	out := make([]wfTypesv1alpha1.WorkflowStep, 0, len(steps))
	for _, step := range steps {
		base, err := stepBaseFrom(step.WorkflowStepBase)
		if err != nil {
			return nil, err
		}
		to := wfTypesv1alpha1.WorkflowStep{WorkflowStepBase: base, Mode: wfTypesv1alpha1.WorkflowMode(step.Mode), ForEach: step.ForEach}
		for _, sub := range step.SubSteps {
			if base, err = stepBaseFrom(sub); err != nil {
				return nil, err
			}
			to.SubSteps = append(to.SubSteps, base)
		}
		out = append(out, to)
	}
	return out, nil
}

func stepBaseFrom(b apisv1.WorkflowStepBase) (wfTypesv1alpha1.WorkflowStepBase, error) {
	out := wfTypesv1alpha1.WorkflowStepBase{Name: b.Name, Type: b.Type, If: b.If, Timeout: b.Timeout, DependsOn: b.DependsOn, Inputs: b.Inputs, Outputs: b.Outputs}
	if b.Properties != nil {
		raw, err := json.Marshal(b.Properties)
		if err != nil {
			return out, bcode.ErrClusterRolloutRequest
		}
		out.Properties = &runtime.RawExtension{Raw: raw}
	}
	var is wfTypesv1alpha1.WorkflowStepMeta
	if b.Meta != nil {
		is = *b.Meta
	}
	is.Alias = cmp.Or(b.Alias, is.Alias)
	is.Description = cmp.Or(b.Description, is.Description)
	if is != (wfTypesv1alpha1.WorkflowStepMeta{}) {
		out.Meta = &is
	}
	return out, nil
}

// clusterRolloutError is clusterInfraError in the words of a rollout.
func clusterRolloutError(err error) error {
	switch told := clusterInfraError(err); {
	case apierrors.IsNotFound(err) && errors.Is(told, bcode.ErrSpokeClusterNotExist):
		return bcode.ErrNoSuchClusterRollout
	case errors.Is(told, bcode.ErrSpokeClusterChanged):
		return bcode.ErrClusterRolloutChanged
	default:
		return told
	}
}
