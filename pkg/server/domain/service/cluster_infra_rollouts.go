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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/klog/v2"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func (s *clusterInfraServiceImpl) ListClusterRollouts(ctx context.Context) (*apisv1.ListClusterRolloutsResponse, error) {
	rollouts, err := kvfleet.ListRollouts(ctx, s.KubeClient, "")
	if err != nil {
		return nil, clusterInfraError(err)
	}
	return &apisv1.ListClusterRolloutsResponse{Rollouts: rolloutsOf(rollouts)}, nil
}

func (s *clusterInfraServiceImpl) DetailClusterRollout(ctx context.Context, namespace, name string) (*apisv1.ClusterRollout, error) {
	// What the person may do is what the hub lets them, less what VelaUX's roles leave out.
	r, err := kvfleet.GetRollout(ctx, s.KubeClient, namespace, name, s.mayUpdate(ctx))
	if err != nil {
		return nil, clusterRolloutError(err)
	}
	return rolloutOf(r), nil
}

func rolloutsOf(all []*kvfleet.Rollout) []*apisv1.ClusterRollout {
	out := make([]*apisv1.ClusterRollout, 0, len(all))
	for _, r := range all {
		out = append(out, rolloutOf(r))
	}
	return out
}

func rolloutOf(r *kvfleet.Rollout) *apisv1.ClusterRollout {
	spec, st := r.Spec, r.Status
	out := &apisv1.ClusterRollout{Metadata: apisv1.FleetMeta(r.Metadata),
		Spec: apisv1.ClusterRolloutSpec{TargetBlueprint: spec.TargetBlueprint, TargetBlueprints: spec.TargetBlueprints, StrategyRef: spec.StrategyRef,
			Paused: spec.Paused, BreakRequirements: spec.BreakRequirements, Invoker: (*apisv1.ClusterRolloutInvoker)(spec.Invoker)},
		Status: apisv1.ClusterRolloutStatus{Phase: st.Phase, Message: st.Message, TargetRevision: st.TargetRevision, TargetBlueprints: st.TargetBlueprints,
			Steps: rolloutSteps(st.Steps), Workflow: (*apisv1.ClusterRolloutProgress)(st.Workflow), Counts: st.Counts, Clusters: st.Clusters,
			Children: st.Children, Parent: st.Parent, Requests: st.Requests, StartTime: st.StartTime, CompletionTime: st.CompletionTime},
	}
	if spec.Workflow != nil {
		out.Spec.Workflow = &apisv1.ClusterRolloutWorkflow{Steps: rolloutSteps(spec.Workflow.Steps)}
	}
	if len(r.Children) > 0 {
		out.ChildRollouts = rolloutsOf(r.Children)
	}
	for _, act := range r.May {
		out.May = append(out.May, apisv1.ClusterRolloutAct(act))
	}
	return out
}

func rolloutSteps(steps []kvfleet.Step) []apisv1.ClusterRolloutStep {
	out := make([]apisv1.ClusterRolloutStep, 0, len(steps))
	for _, step := range steps {
		to := apisv1.ClusterRolloutStep{ClusterRolloutStepBase: apisv1.ClusterRolloutStepBase(step.StepBase), Mode: step.Mode, ForEach: (*apisv1.ClusterRolloutLoop)(step.ForEach)}
		for _, sub := range step.SubSteps {
			to.SubSteps = append(to.SubSteps, apisv1.ClusterRolloutStepBase(sub))
		}
		out = append(out, to)
	}
	return out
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
	if err := kvfleet.ActOnRollout(ctx, s.KubeClient, namespace, name, kvfleet.Act(act), step); err != nil {
		return clusterRolloutError(err)
	}
	return nil
}

func (s *clusterInfraServiceImpl) StartClusterRollout(ctx context.Context, request apisv1.StartClusterRolloutRequest) (*apisv1.ClusterInfraRef, error) {
	steps, err := stepsFrom(request.Steps)
	if err != nil {
		return nil, err
	}
	made, err := kvfleet.StartRollout(ctx, s.KubeClient, kvfleet.StartRequest{Namespace: cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS),
		TargetBlueprint: request.TargetBlueprint, TargetBlueprints: request.TargetBlueprints, Strategy: request.Strategy, Steps: steps, BreakRequirements: request.BreakRequirements})
	if err != nil {
		return nil, clusterRolloutError(err)
	}
	return &apisv1.ClusterInfraRef{Name: made.Name, Namespace: made.Namespace}, nil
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
	if errors.Is(err, kvfleet.ErrUnknownAct) {
		return bcode.ErrClusterRolloutRequest
	}
	var breaks *kvfleet.BreaksError
	if errors.As(err, &breaks) {
		return bcode.ErrClusterRolloutBreaks.SetMessage(breaks.Says)
	}
	return fleetError(err, func(err error) error {
		switch told := clusterInfraError(err); {
		case apierrors.IsNotFound(err) && errors.Is(told, bcode.ErrSpokeClusterNotExist):
			return bcode.ErrNoSuchClusterRollout
		case errors.Is(told, bcode.ErrSpokeClusterChanged):
			return bcode.ErrClusterRolloutChanged
		default:
			return told
		}
	})
}
