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
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func (s *clusterInfraServiceImpl) ListClusterRolloutStrategies(ctx context.Context) (*apisv1.ListClusterRolloutStrategiesResponse, error) {
	var strategies v1beta1.ClusterRolloutStrategyList
	var rollouts v1beta1.ClusterRolloutList
	for _, l := range []client.ObjectList{&strategies, &rollouts} {
		if err := s.KubeClient.List(ctx, l); err != nil {
			return nil, clusterInfraError(err)
		}
	}
	out := &apisv1.ListClusterRolloutStrategiesResponse{Strategies: []*apisv1.ClusterRolloutStrategy{}}
	for i := range strategies.Items {
		out.Strategies = append(out.Strategies, showStrategy(&strategies.Items[i], rollouts.Items))
	}
	slices.SortFunc(out.Strategies, func(a, b *apisv1.ClusterRolloutStrategy) int { return byNameThenNamespace(a.Metadata, b.Metadata) })
	return out, nil
}

func (s *clusterInfraServiceImpl) DetailClusterRolloutStrategy(ctx context.Context, namespace, name string) (*apisv1.ClusterRolloutStrategy, error) {
	of, err := s.strategy(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	out, err := s.used(ctx, of)
	if err != nil {
		return nil, err
	}
	out.Editable = s.mayUpdate(ctx) && s.hubLetsChange(ctx, of) == nil
	return out, nil
}

func (s *clusterInfraServiceImpl) ClusterRolloutStrategySteps(ctx context.Context, namespace, name string) (*apisv1.ClusterRolloutStrategySteps, error) {
	of, err := s.strategy(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	if err := s.hubLetsChange(ctx, of); err != nil {
		return nil, clusterStrategyError(err)
	}
	steps, err := stepsTo(of.Spec.Workflow.Steps)
	if err != nil {
		return nil, err
	}
	return &apisv1.ClusterRolloutStrategySteps{Steps: steps, Version: of.ResourceVersion}, nil
}

func (s *clusterInfraServiceImpl) CreateClusterRolloutStrategy(ctx context.Context, request apisv1.CreateClusterRolloutStrategyRequest) (*apisv1.ClusterInfraRef, error) {
	namespace := cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS)
	var steps []wfTypesv1alpha1.WorkflowStep
	var err error
	if request.Rollout != "" {
		if len(request.Steps) > 0 {
			return nil, bcode.ErrClusterRolloutRequest
		}
		if steps, err = s.stepsOfRollout(ctx, namespace, request.Rollout); err != nil {
			return nil, err
		}
	} else if steps, err = stepsFrom(request.Steps); err != nil {
		return nil, err
	}
	strategy := &v1beta1.ClusterRolloutStrategy{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: request.Name},
		Spec: v1beta1.ClusterRolloutStrategySpec{Description: request.Description, Workflow: v1beta1.ClusterRolloutWorkflow{Steps: steps}}}
	if err := s.KubeClient.Create(ctx, strategy); err != nil {
		return nil, clusterStrategyError(err)
	}
	return &apisv1.ClusterInfraRef{Name: strategy.Name, Namespace: strategy.Namespace}, nil
}

// stepsOfRollout is what a rollout runs or, before it starts, is to run. A copy shows what they are given, so it is for whoever
// may change the rollout.
func (s *clusterInfraServiceImpl) stepsOfRollout(ctx context.Context, namespace, name string) ([]wfTypesv1alpha1.WorkflowStep, error) {
	ro, err := s.rollout(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	if err := s.hubLetsChange(ctx, ro); err != nil {
		return nil, clusterRolloutError(err)
	}
	if len(ro.Status.Steps) == 0 && ro.Spec.Workflow != nil {
		return ro.Spec.Workflow.Steps, nil
	}
	if len(ro.Status.Steps) == 0 {
		return nil, bcode.ErrClusterRolloutNoSteps
	}
	return ro.Status.Steps, nil
}

func (s *clusterInfraServiceImpl) UpdateClusterRolloutStrategy(ctx context.Context, namespace, name string, request apisv1.UpdateClusterRolloutStrategyRequest) (*apisv1.ClusterRolloutStrategyVersion, error) {
	if request.Version == "" {
		return nil, bcode.ErrClusterRolloutRequest
	}
	of, err := s.strategy(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	steps, err := stepsFrom(request.Steps)
	if err != nil {
		return nil, err
	}
	type spec struct {
		Description string                         `json:"description"`
		Workflow    v1beta1.ClusterRolloutWorkflow `json:"workflow"`
	}
	var patch struct {
		Metadata struct {
			// The API server refuses the patch where this is not the version it has.
			ResourceVersion string `json:"resourceVersion"`
		} `json:"metadata"`
		Spec spec `json:"spec"`
	}
	patch.Metadata.ResourceVersion = request.Version
	patch.Spec = spec{Description: request.Description, Workflow: v1beta1.ClusterRolloutWorkflow{Steps: steps}}
	raw, err := json.Marshal(patch)
	if err != nil {
		return nil, err
	}
	if err := s.KubeClient.Patch(ctx, of, client.RawPatch(types.MergePatchType, raw)); err != nil {
		return nil, clusterStrategyError(err)
	}
	return &apisv1.ClusterRolloutStrategyVersion{Version: of.ResourceVersion}, nil
}

// DeleteClusterRolloutStrategy goes by what KubeVela does: a rollout copies the steps as it starts, so one that has is not
// affected, and one that has not would wait for the strategy for good.
func (s *clusterInfraServiceImpl) DeleteClusterRolloutStrategy(ctx context.Context, namespace, name string) error {
	of, err := s.strategy(ctx, namespace, name)
	if err != nil {
		return err
	}
	used, err := s.used(ctx, of)
	if err != nil {
		return err
	}
	if len(used.Waiting) > 0 {
		return bcode.ErrClusterRolloutStrategyInUse.SetMessage(bcode.ErrClusterRolloutStrategyInUse.Message + ": " + strings.Join(used.Waiting, ", "))
	}
	if err := s.KubeClient.Delete(ctx, of, client.Preconditions{UID: &of.UID}); err != nil {
		return clusterStrategyError(err)
	}
	return nil
}

func (s *clusterInfraServiceImpl) strategy(ctx context.Context, namespace, name string) (*v1beta1.ClusterRolloutStrategy, error) {
	of := &v1beta1.ClusterRolloutStrategy{}
	if err := s.KubeClient.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, of); err != nil {
		return nil, clusterStrategyError(err)
	}
	return of, nil
}

// used is a strategy with the rollouts that went by it.
func (s *clusterInfraServiceImpl) used(ctx context.Context, of *v1beta1.ClusterRolloutStrategy) (*apisv1.ClusterRolloutStrategy, error) {
	var rollouts v1beta1.ClusterRolloutList
	if err := s.KubeClient.List(ctx, &rollouts, client.InNamespace(of.Namespace)); err != nil {
		return nil, clusterInfraError(err)
	}
	return showStrategy(of, rollouts.Items), nil
}

// hubLetsChange is nil where Kubernetes lets the person asking change of. It is tried, and nothing is changed.
func (s *clusterInfraServiceImpl) hubLetsChange(ctx context.Context, of client.Object) error {
	return s.KubeClient.Patch(ctx, of.DeepCopyObject().(client.Object), client.RawPatch(types.MergePatchType, []byte("{}")), client.DryRunAll)
}

// showStrategy leaves out what the steps are given, which can be a password.
func showStrategy(of *v1beta1.ClusterRolloutStrategy, rollouts []v1beta1.ClusterRollout) *apisv1.ClusterRolloutStrategy {
	out := &apisv1.ClusterRolloutStrategy{Metadata: metaOf(of), Description: of.Spec.Description, Steps: showSteps(of.Spec.Workflow.Steps)}
	for i := range rollouts {
		ro := &rollouts[i]
		if ro.Namespace != of.Namespace || ro.Spec.StrategyRef == nil || ro.Spec.StrategyRef.Name != of.Name {
			continue
		}
		out.Rollouts++
		if out.LastUsed == nil || out.LastUsed.Before(&ro.CreationTimestamp) {
			out.LastUsed = &ro.CreationTimestamp
		}
		switch {
		case ro.Over() || ro.DeletionTimestamp != nil:
		case ro.Status.StartTime == nil:
			out.Waiting = append(out.Waiting, ro.Name)
		default:
			out.Running = append(out.Running, ro.Name)
		}
	}
	slices.Sort(out.Waiting)
	slices.Sort(out.Running)
	return out
}

// stepsTo is steps as the workflow editor has them, with what each is given.
func stepsTo(steps []wfTypesv1alpha1.WorkflowStep) ([]apisv1.WorkflowStep, error) {
	out := make([]apisv1.WorkflowStep, 0, len(steps))
	for _, step := range steps {
		base, err := stepBaseTo(step.WorkflowStepBase)
		if err != nil {
			return nil, err
		}
		to := apisv1.WorkflowStep{WorkflowStepBase: base, Mode: string(step.Mode), ForEach: step.ForEach}
		for _, sub := range step.SubSteps {
			if base, err = stepBaseTo(sub); err != nil {
				return nil, err
			}
			to.SubSteps = append(to.SubSteps, base)
		}
		out = append(out, to)
	}
	return out, nil
}

func stepBaseTo(b wfTypesv1alpha1.WorkflowStepBase) (apisv1.WorkflowStepBase, error) {
	out := apisv1.WorkflowStepBase{Name: b.Name, Type: b.Type, If: b.If, Timeout: b.Timeout, DependsOn: b.DependsOn, Inputs: b.Inputs, Outputs: b.Outputs}
	if b.Meta != nil {
		// The editor has these beside the meta, so that one it takes out is gone.
		is := *b.Meta
		out.Alias, out.Description = is.Alias, is.Description
		is.Alias, is.Description = "", ""
		if is != (wfTypesv1alpha1.WorkflowStepMeta{}) {
			out.Meta = &is
		}
	}
	if b.Properties != nil && len(b.Properties.Raw) > 0 {
		if err := json.Unmarshal(b.Properties.Raw, &out.Properties); err != nil {
			return out, bcode.ErrClusterRolloutRequest.SetMessage("what step " + b.Name + " is given can't be read")
		}
	}
	return out, nil
}

// The labels that a WorkflowStepDefinition says where it runs with. One with none runs anywhere.
const (
	labelStepScopePrefix  = "scope.oam.dev/"
	labelStepScopeRollout = labelStepScopePrefix + "cluster-rollout"
	flagTrue              = "true"
)

func (s *clusterInfraServiceImpl) ListClusterRolloutStepTypes(ctx context.Context) (*apisv1.ListDefinitionResponse, error) {
	defs, err := s.DefinitionService.ListDefinitions(ctx, DefinitionQueryOption{Type: surfaceWorkflowStep})
	if err != nil {
		return nil, err
	}
	out := &apisv1.ListDefinitionResponse{Definitions: []*apisv1.DefinitionBase{}}
	for _, d := range defs {
		if runsInRollouts(d.Labels) {
			out.Definitions = append(out.Definitions, d)
		}
	}
	return out, nil
}

func runsInRollouts(labels map[string]string) bool {
	if labels[labelStepScopeRollout] == flagTrue {
		return true
	}
	for k, v := range labels {
		if strings.HasPrefix(k, labelStepScopePrefix) && v == flagTrue {
			return false
		}
	}
	return labels[LabelDefinitionScope] != policyScopeApplication
}

// clusterStrategyError is clusterInfraError in the words of a strategy.
func clusterStrategyError(err error) error {
	switch told := clusterInfraError(err); {
	case apierrors.IsAlreadyExists(err):
		return bcode.ErrClusterRolloutStrategyExists
	case apierrors.IsNotFound(err) && errors.Is(told, bcode.ErrSpokeClusterNotExist):
		return bcode.ErrNoSuchClusterRolloutStrategy
	case errors.Is(told, bcode.ErrSpokeClusterChanged):
		return bcode.ErrClusterRolloutStrategyChanged
	default:
		return told
	}
}
