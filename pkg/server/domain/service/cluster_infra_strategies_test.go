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
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func by(strategy string, at int64, change func(*v1beta1.ClusterRollout)) func(*v1beta1.ClusterRollout) {
	return func(r *v1beta1.ClusterRollout) {
		r.CreationTimestamp = metav1.NewTime(time.Unix(at, 0))
		r.Spec.StrategyRef = &v1beta1.ClusterRolloutStrategyReference{Name: strategy}
		if change != nil {
			change(r)
		}
	}
}

func notStarted(r *v1beta1.ClusterRollout) { r.Status.StartTime, r.Status.Phase = nil, "" }

func strategiesInUse() []client.Object {
	elsewhere := aRollout("elsewhere", by("slow", 900, notStarted))
	elsewhere.Namespace = "other"
	return []client.Object{
		aStrategy("slow"), aStrategy("fast"), aStrategy("unused"),
		aRollout("done", by("slow", 100, func(r *v1beta1.ClusterRollout) { r.Status.Phase = v1beta1.RolloutSucceeded })),
		aRollout("refused", by("slow", 150, func(r *v1beta1.ClusterRollout) { r.Status.StartTime, r.Status.Phase = nil, v1beta1.RolloutFailed })),
		aRollout("going", by("slow", 300, nil)),
		aRollout("later-b", by("fast", 200, notStarted)), aRollout("later-a", by("fast", 200, notStarted)),
		elsewhere,
	}
}

func TestStrategiesSayWhichRolloutsGoByThem(t *testing.T) {
	h := editing(t, strategiesInUse()...)
	got, err := h.svc.ListClusterRolloutStrategies(visiting("oisin"))
	require.NoError(t, err)
	require.Len(t, got.Strategies, 3)
	fast, slow, unused := got.Strategies[0], got.Strategies[1], got.Strategies[2]
	assert.Equal(t, 3, slow.Rollouts)
	assert.Equal(t, []string{"going"}, slow.Running)
	assert.Empty(t, slow.Waiting)
	assert.Equal(t, int64(300), slow.LastUsed.Unix())
	assert.Equal(t, []string{"later-a", "later-b"}, fast.Waiting)
	assert.Zero(t, unused.Rollouts)
	assert.Nil(t, unused.LastUsed)
	assert.Equal(t, "Step roll", slow.Steps[0].SubSteps[0].Alias)
	assert.NotContains(t, shownAs(t, got), neverShown)
	onlyBy(t, h, "oisin")
}

func TestWhatStepsAreGivenIsForWhoMayChangeTheStrategy(t *testing.T) {
	for name, tc := range map[string]struct {
		user     string
		fail     func(verb, kind string) error
		editable bool
		steps    *bcode.Bcode
	}{
		"may change it":              {user: "niamh", editable: true},
		"no role of VelaUX's":        {user: "oisin"},
		"the hub does not let them":  {user: "niamh", fail: func(verb, _ string) error { return refuse("patch", verb) }, steps: bcode.ErrClusterInfraForbidden},
		"neither the hub nor a role": {user: "oisin", fail: func(verb, _ string) error { return refuse("patch", verb) }, steps: bcode.ErrClusterInfraForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			h := editing(t, aStrategy("slow"))
			h.fail = tc.fail
			got, err := h.svc.DetailClusterRolloutStrategy(visiting(tc.user), fleetNamespace, "slow")
			require.NoError(t, err)
			assert.Equal(t, tc.editable, got.Editable)
			assert.NotContains(t, shownAs(t, got), neverShown, "it is not in the strategy itself for anybody")

			// The route asks for the role, and this for what the hub allows.
			whole, err := h.svc.ClusterRolloutStrategySteps(visiting(tc.user), fleetNamespace, "slow")
			if tc.steps != nil {
				isCode(t, tc.steps, err)
				assert.Nil(t, whole)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, neverShown, whole.Steps[0].Properties["password"])
			assert.NotEmpty(t, whole.Version)
			assert.Contains(t, h.calls, fleetCall{"patch", "ClusterRolloutStrategy", tc.user, "kubevela:ux:reader"})
		})
	}
}

func TestStepsAreSavedAsTheyWereRead(t *testing.T) {
	h := editing(t, aStrategy("slow"))
	read, err := h.svc.ClusterRolloutStrategySteps(visiting("niamh"), fleetNamespace, "slow")
	require.NoError(t, err)
	change := apisv1.UpdateClusterRolloutStrategyRequest{Description: "Slower", Steps: read.Steps, Version: read.Version}
	left, err := h.svc.UpdateClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "slow", change)
	require.NoError(t, err)
	after := &v1beta1.ClusterRolloutStrategy{}
	require.NoError(t, h.cli.Get(context.Background(), types.NamespacedName{Namespace: fleetNamespace, Name: "slow"}, after))
	assert.Equal(t, "Slower", after.Spec.Description)
	assert.Equal(t, after.ResourceVersion, left.Version)
	assert.JSONEq(t, shownAs(t, secretSteps()), shownAs(t, after.Spec.Workflow.Steps))
	assert.Contains(t, h.calls, fleetCall{"patch", "ClusterRolloutStrategy", "niamh", "kubevela:ux:reader"})

	_, err = h.svc.UpdateClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "slow", change)
	isCode(t, bcode.ErrClusterRolloutStrategyChanged, err, "it was changed since")
	change.Version = ""
	_, err = h.svc.UpdateClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "slow", change)
	isCode(t, bcode.ErrClusterRolloutRequest, err)
	_, err = h.svc.UpdateClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "none", apisv1.UpdateClusterRolloutStrategyRequest{Version: "1"})
	isCode(t, bcode.ErrNoSuchClusterRolloutStrategy, err)
	for _, c := range h.calls {
		if c.verb == "patch" {
			assert.Equal(t, "niamh", c.by)
		}
	}
}

func TestAnAliasThatIsTakenOutIsGone(t *testing.T) {
	read, err := stepsTo(secretSteps())
	require.NoError(t, err)
	read[1].Alias = ""
	back, err := stepsFrom(read)
	require.NoError(t, err)
	assert.Empty(t, back[1].Meta.Alias)
	assert.NotEmpty(t, back[1].Meta.Impact)
}

func TestCreateAStrategy(t *testing.T) {
	steps, err := stepsTo(secretSteps())
	require.NoError(t, err)
	ran := aRollout("ran", func(r *v1beta1.ClusterRollout) { r.Status.Steps = secretSteps() })
	fresh := aRollout("fresh", func(r *v1beta1.ClusterRollout) {
		notStarted(r)
		r.Spec.Workflow = &v1beta1.ClusterRolloutWorkflow{Steps: secretSteps()}
	})
	for name, tc := range map[string]struct {
		request apisv1.CreateClusterRolloutStrategyRequest
		err     *bcode.Bcode
	}{
		"steps":                       {request: apisv1.CreateClusterRolloutStrategyRequest{Name: "new", Steps: steps}},
		"what a rollout ran":          {request: apisv1.CreateClusterRolloutStrategyRequest{Name: "new", Rollout: "ran"}},
		"what a rollout is to run":    {request: apisv1.CreateClusterRolloutStrategyRequest{Name: "new", Rollout: "fresh"}},
		"a rollout with none yet":     {request: apisv1.CreateClusterRolloutStrategyRequest{Name: "new", Rollout: "empty"}, err: bcode.ErrClusterRolloutNoSteps},
		"no such rollout":             {request: apisv1.CreateClusterRolloutStrategyRequest{Name: "new", Rollout: "none"}, err: bcode.ErrNoSuchClusterRollout},
		"both steps and a rollout":    {request: apisv1.CreateClusterRolloutStrategyRequest{Name: "new", Steps: steps, Rollout: "ran"}, err: bcode.ErrClusterRolloutRequest},
		"a name that another one has": {request: apisv1.CreateClusterRolloutStrategyRequest{Name: "slow", Steps: steps}, err: bcode.ErrClusterRolloutStrategyExists},
	} {
		t.Run(name, func(t *testing.T) {
			h := editing(t, aStrategy("slow"), ran.DeepCopy(), fresh.DeepCopy(), aRollout("empty", notStarted))
			tc.request.Namespace, tc.request.Description = fleetNamespace, "Mine"
			made, err := h.svc.CreateClusterRolloutStrategy(visiting("niamh"), tc.request)
			if tc.err != nil {
				isCode(t, tc.err, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, &apisv1.ClusterInfraRef{Name: "new", Namespace: fleetNamespace}, made)
			after := &v1beta1.ClusterRolloutStrategy{}
			require.NoError(t, h.cli.Get(context.Background(), types.NamespacedName{Namespace: fleetNamespace, Name: "new"}, after))
			assert.Equal(t, "Mine", after.Spec.Description)
			assert.JSONEq(t, shownAs(t, secretSteps()), shownAs(t, after.Spec.Workflow.Steps))
			assert.Contains(t, h.calls, fleetCall{"create", "ClusterRolloutStrategy", "niamh", "kubevela:ux:reader"})
		})
	}
}

func TestTheStepsOfARolloutAreCopiedOnlyForWhoMayChangeIt(t *testing.T) {
	h := editing(t, aRollout("ran", func(r *v1beta1.ClusterRollout) { r.Status.Steps = secretSteps() }))
	h.fail = func(verb, kind string) error {
		if kind == "ClusterRollout" {
			return refuse("patch", verb)
		}
		return nil
	}
	_, err := h.svc.CreateClusterRolloutStrategy(visiting("niamh"), apisv1.CreateClusterRolloutStrategyRequest{Namespace: fleetNamespace, Name: "new", Rollout: "ran"})
	isCode(t, bcode.ErrClusterInfraForbidden, err)
	var made v1beta1.ClusterRolloutStrategyList
	require.NoError(t, h.cli.List(context.Background(), &made))
	assert.Empty(t, made.Items)
}

func TestDeleteAStrategy(t *testing.T) {
	h := editing(t, strategiesInUse()...)
	err := h.svc.DeleteClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "fast")
	isCode(t, bcode.ErrClusterRolloutStrategyInUse, err)
	assert.Contains(t, err.(*bcode.Bcode).Message, "later-a, later-b")

	require.NoError(t, h.svc.DeleteClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "slow"), "one that runs has its steps already")
	assert.Contains(t, h.calls, fleetCall{"delete", "ClusterRolloutStrategy", "niamh", "kubevela:ux:reader"})
	var left v1beta1.ClusterRolloutStrategyList
	require.NoError(t, h.cli.List(context.Background(), &left))
	assert.Len(t, left.Items, 2)

	isCode(t, bcode.ErrNoSuchClusterRolloutStrategy, h.svc.DeleteClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "slow"))
	h.fail = func(verb, kind string) error {
		if kind == "ClusterRolloutList" {
			return apierrors.NewInternalError(assert.AnError)
		}
		return nil
	}
	assert.Error(t, h.svc.DeleteClusterRolloutStrategy(visiting("niamh"), fleetNamespace, "unused"), "who uses it can't be told")
	require.NoError(t, h.cli.List(context.Background(), &left))
	assert.Len(t, left.Items, 2)
}

type stepDefinitions struct {
	DefinitionService
	asked DefinitionQueryOption
}

func (d *stepDefinitions) ListDefinitions(_ context.Context, ops DefinitionQueryOption) ([]*apisv1.DefinitionBase, error) {
	d.asked = ops
	of := func(name string, labels map[string]string) *apisv1.DefinitionBase {
		return &apisv1.DefinitionBase{Name: name, Labels: labels}
	}
	return []*apisv1.DefinitionBase{
		of("notification", nil),
		of("deploy", map[string]string{LabelDefinitionScope: "Application"}),
		of("roll-clusters", map[string]string{"scope.oam.dev/cluster-rollout": "true"}),
		of("start-cluster-rollout", map[string]string{"scope.oam.dev/operation": "true", "scope.oam.dev/cluster-rollout": "true"}),
		of("restart", map[string]string{"scope.oam.dev/operation": "true"}),
		of("run", map[string]string{LabelDefinitionScope: "WorkflowRun"}),
	}, nil
}

func TestTheStepTypesOfARollout(t *testing.T) {
	defs := &stepDefinitions{}
	got, err := (&clusterInfraServiceImpl{DefinitionService: defs}).ListClusterRolloutStepTypes(context.Background())
	require.NoError(t, err)
	var names []string
	for _, d := range got.Definitions {
		names = append(names, d.Name)
	}
	assert.Equal(t, []string{"notification", "roll-clusters", "start-cluster-rollout", "run"}, names)
	assert.Equal(t, "workflowstep", defs.asked.Type)
}
