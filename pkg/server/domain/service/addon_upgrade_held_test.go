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
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kubevela/pkg/apis/oam/v1alpha1"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/condition"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/oam"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

var kafkaMove = v2alpha1.OperationUpgraded{UID: "uid-1", Namespace: "vela-system", From: "1.4.0", To: "2.1.0", Revision: "addon-kafka-v1"}

// kafkaAsked is kafka at 1.4.0, asked to go to 2.1.0, with the revision that installed what is there. KubeVela says reason of
// it, unless that is empty.
func kafkaAsked(reason, message string) (*v1beta1.Application, *v1beta1.ApplicationRevision) {
	app := addonApp("kafka", map[string]string{oam.LabelAddonName: "kafka", oam.LabelAddonVersion: "2.1.0"})
	app.UID = "uid-1"
	app.Status.Phase = common.ApplicationRunning
	if reason != "" {
		app.Status.Phase = common.ApplicationStarting
		app.Status.Conditions = []condition.Condition{{Type: oamoperation.ConditionUpgradeHeld, Status: corev1.ConditionTrue, Reason: condition.ConditionReason(reason), Message: message}}
	}
	rev := &v1beta1.ApplicationRevision{ObjectMeta: metav1.ObjectMeta{Namespace: app.Namespace, Name: kafkaMove.Revision,
		Labels: map[string]string{oam.LabelAppName: app.Name, oam.LabelAddonName: "kafka", oam.LabelAddonVersion: "1.4.0"}}}
	rev.Spec.Application = *app.DeepCopy()
	rev.Spec.Application.Labels[oam.LabelAddonVersion] = "1.4.0"
	rev.Spec.Application.Status = common.AppStatus{}
	rev.Status.Succeeded, rev.Status.Workflow = true, &common.WorkflowStatus{EndTime: metav1.NewTime(time.Unix(100, 0))}
	return app, rev
}

// kafkaUpgrading is the Operation that takes kafka from 1.4.0 to 2.1.0.
func kafkaUpgrading(phase v2alpha1.OperationPhase, upgrade workflowv1alpha1.WorkflowStepPhase) *v2alpha1.Operation {
	app, _ := kafkaAsked("", "")
	op := oamoperation.NewUpgrade("back-up-kafka", app, v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetAddon, Name: "kafka"}, kafkaMove, nil)
	op.Status = v2alpha1.OperationStatus{Phase: phase, Template: &v2alpha1.OperationTemplateSnapshot{Name: "back-up-kafka", Namespace: "vela-system"}}
	op.Status.Workflows = []v2alpha1.OperationWorkflowStatus{{Cluster: "local", Steps: []v2alpha1.OperationWorkflowStepStatus{
		{WorkflowStepStatus: stepIs("upgrade", oamoperation.UpgradeStepType, upgrade)}}}}
	return op
}

func upgradeHook(name, addon, to string) *v2alpha1.OperationTemplate {
	tmpl := &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}}
	tmpl.Spec.Attach = v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeAddon, Hook: &v2alpha1.OperationHook{Upgrade: &v2alpha1.OperationUpgrade{Addon: addon, To: to}}}
	tmpl.Spec.Workflow.Steps = []v1alpha1.WorkflowStep{{WorkflowStepBase: v1alpha1.WorkflowStepBase{Name: "upgrade", Type: oamoperation.UpgradeStepType, Meta: &v1alpha1.WorkflowStepMeta{Alias: "Upgrade the addon"}}}}
	return tmpl
}

func TestAddonStatusSaysHowItsUpgradeStands(t *testing.T) {
	op := kafkaUpgrading(v2alpha1.OperationPhaseRunning, "")
	for name, tc := range map[string]struct {
		reason, message string
		may             bool
		want            apis.AddonUpgrade
	}{
		"one KubeVela has yet to look at":       {want: apis.AddonUpgrade{State: "Running"}},
		"one whose Operation can't be made":     {reason: kvtenancy.RemovalOperationRefused, message: "two templates", may: true, want: apis.AddonUpgrade{State: "Waiting", Reason: "two templates"}},
		"one whose Operation runs":              {reason: kvtenancy.RemovalWaitingForOperation, may: true, want: apis.AddonUpgrade{State: "Running", Operation: op.Name, CanOpen: true}},
		"one that failed":                       {reason: kvtenancy.RemovalOperationFailed, may: true, want: apis.AddonUpgrade{State: "Failed", Operation: op.Name, CanOpen: true}},
		"one that failed, to who can't open it": {reason: kvtenancy.RemovalOperationFailed, want: apis.AddonUpgrade{State: "Failed", Operation: op.Name}},
	} {
		t.Run(name, func(t *testing.T) {
			who := &opens{may: tc.may}
			app, rev := kafkaAsked(tc.reason, tc.message)
			svc := &addonServiceImpl{KubeClient: addonHub(app, rev, op, upgradeHook("back-up-kafka", "kafka", "")), OperationService: who}
			got, err := svc.StatusAddon(context.Background(), "kafka")
			require.NoError(t, err)
			require.NotNil(t, got.Upgrade)
			assert.Equal(t, apis.AddonPhaseEnabled, got.Phase, "the version it leaves is there")
			assert.Equal(t, "1.4.0", got.InstalledVersion)
			got.Upgrade.Started = tc.want.Started
			tc.want.From, tc.want.To = "1.4.0", "2.1.0"
			assert.Equal(t, tc.want, *got.Upgrade)
			assert.Equal(t, tc.want.Operation, who.asked, "it is only asked of an Operation there is")

			on, err := svc.ListEnabledAddon(context.Background())
			require.NoError(t, err)
			require.Len(t, on, 1, "it is enabled meanwhile")
			assert.Equal(t, "1.4.0", on[0].Version)
			assert.Equal(t, tc.want.State, on[0].Upgrade.State)
		})
	}
}

func TestAnUpgradeNothingHoldsIsNotOneThatWaits(t *testing.T) {
	status := func(app *v1beta1.Application, objs ...client.Object) *apis.AddonStatusResponse {
		t.Helper()
		got, err := (&addonServiceImpl{KubeClient: addonHub(append(objs, app)...), OperationService: &opens{}}).StatusAddon(context.Background(), "kafka")
		require.NoError(t, err)
		return got
	}
	app, rev := kafkaAsked("", "")
	assert.Nil(t, status(app, rev).Upgrade, "no template is for it")
	assert.Nil(t, status(app, rev, upgradeHook("drain-valkey", "valkey", "")).Upgrade)
	installed, rev := kafkaAsked("", "")
	installed.Labels[oam.LabelAddonVersion] = "1.4.0"
	assert.Nil(t, status(installed, rev, upgradeHook("back-up-kafka", "kafka", "")).Upgrade, "it goes nowhere")
	going, rev := kafkaAsked(kvtenancy.RemovalOperationFailed, "")
	going.Finalizers, going.DeletionTimestamp = []string{"test/held"}, &metav1.Time{Time: time.Now()}
	got := status(going, rev, kafkaUpgrading(v2alpha1.OperationPhaseFailed, ""))
	assert.Nil(t, got.Upgrade, "one being removed is not upgraded")
	assert.NotNil(t, got.Removal)
}

func TestAnAddonSaysWhatRunsBeforeItsUpgrade(t *testing.T) {
	app, rev := kafkaAsked("", "")
	app.Labels[oam.LabelAddonVersion] = "1.4.0"
	hook := func(version string, objs ...client.Object) *apis.AddonUpgradeHook {
		return (&addonServiceImpl{KubeClient: addonHub(objs...)}).upgradeHook(context.Background(), "kafka", version)
	}
	two := upgradeHook("back-up-kafka", "kafka", ">=2.0.0")
	assert.Equal(t, &apis.AddonUpgradeHook{Template: "back-up-kafka", Step: "Upgrade the addon", From: "1.4.0", To: "2.1.0"}, hook("2.1.0", app, rev, two))
	assert.Nil(t, hook("1.5.0", app, rev, two), "it is for versions from 2.0.0")
	assert.Nil(t, hook("1.4.0", app, rev, upgradeHook("any", "kafka", "")), "it is there already")
	assert.Nil(t, hook("1.3.0", app, rev, upgradeHook("any", "kafka", "")), "one to an earlier version is no upgrade")
	assert.Nil(t, hook("2.1.0", two), "it is not enabled")
	assert.Nil(t, hook("2.1.0", app, rev, two, upgradeHook("another", "kafka", "")), "two for one upgrade stops nobody reading the page")
}

func TestCancelAnAddonsUpgrade(t *testing.T) {
	ctx := context.Background()
	held, rev := kafkaAsked(kvtenancy.RemovalOperationFailed, "")
	cli := addonHub(held, rev, kafkaUpgrading(v2alpha1.OperationPhaseFailed, ""))
	svc := &addonServiceImpl{KubeClient: cli, OperationService: &opens{}}
	require.NoError(t, svc.CancelAddonUpgrade(ctx, "kafka"))
	app := &v1beta1.Application{}
	require.NoError(t, cli.Get(ctx, client.ObjectKeyFromObject(held), app))
	assert.Equal(t, "1.4.0", app.Labels[oam.LabelAddonVersion])
	got, err := svc.StatusAddon(ctx, "kafka")
	require.NoError(t, err)
	assert.Nil(t, got.Upgrade, "it says so before KubeVela has taken the cancel up")

	idle, rev := kafkaAsked("", "")
	require.ErrorIs(t, (&addonServiceImpl{KubeClient: addonHub(idle, rev)}).CancelAddonUpgrade(ctx, "kafka"), bcode.ErrAddonUpgradeNotHeld)
	require.ErrorIs(t, (&addonServiceImpl{KubeClient: addonHub()}).CancelAddonUpgrade(ctx, "kafka"), bcode.ErrAddonNotExist)

	managed, rev := kafkaAsked(kvtenancy.RemovalOperationFailed, "")
	managed.Labels[oam.LabelAppName], managed.Labels[oam.LabelAppNamespace] = "platform", "vela-system"
	err = (&addonServiceImpl{KubeClient: addonHub(managed, rev)}).CancelAddonUpgrade(ctx, "kafka")
	var bc *bcode.Bcode
	require.True(t, errors.As(err, &bc))
	require.NotErrorIs(t, err, bcode.ErrAddonUpgradeNotHeld, "the Application that manages it would ask for it again")
}

func TestAnAdministratorSeesToTheUpgradeOfAnAddon(t *testing.T) {
	const restart, skip = v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip
	failed := v2alpha1.OperationPhaseFailed
	skipped, done := workflowv1alpha1.WorkflowStepPhaseSkipped, workflowv1alpha1.WorkflowStepPhaseSucceeded
	op := kafkaUpgrading(failed, skipped)
	app, rev := kafkaAsked(kvtenancy.RemovalOperationFailed, "")
	h := removalsHub(t, app, rev, op)
	for _, who := range []string{"niamh", "maeve"} {
		list, err := h.svc.ListOperations(signedInAs(who, ""), apis.ListOperationOptions{})
		require.NoError(t, err)
		assert.Equal(t, []string{op.Name}, operationNames(list.Operations))
		got, err := h.svc.DetailOperation(signedInAs(who, ""), "", "", op.Name)
		require.NoError(t, err)
		assert.False(t, got.Dropped)
		assert.ElementsMatch(t, []v2alpha1.OperationAction{restart, skip}, got.May, who)
		assert.True(t, h.svc.MayOpenAddonOperation(signedInAs(who, ""), op.Name))
	}
	_, err := h.svc.DetailOperation(signedInAs("oisin", ""), "", "", op.Name)
	require.ErrorIs(t, err, bcode.ErrOperationNotExist)
	assert.False(t, h.svc.MayOpenAddonOperation(signedInAs("oisin", ""), op.Name))

	cancelled, rev := kafkaAsked("", "")
	cancelled.Labels[oam.LabelAddonVersion] = "1.4.0"
	again, _ := kafkaAsked("", "")
	again.UID = "uid-2"
	next := oamoperation.NewUpgrade("back-up-kafka", app, *op.Spec.Target, kafkaMove, op)
	next.CreationTimestamp = metav1.Now()
	for name, objs := range map[string][]client.Object{
		"its upgrade was cancelled":             {cancelled, rev},
		"the addon has been enabled anew":       {again, rev},
		"the addon is gone":                     nil,
		"it is asked for again, with a new one": {app, rev, next},
	} {
		t.Run(name, func(t *testing.T) {
			h := removalsHub(t, append(objs, op)...)
			got, err := h.svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
			require.NoError(t, err)
			assert.True(t, got.Dropped)
			assert.Empty(t, got.May, "nothing waits for it any more")
		})
	}
	t.Run("a step after the upgrade failed", func(t *testing.T) {
		after := kafkaUpgrading(failed, done)
		installed, rev := kafkaAsked("", "")
		rev.Labels[oam.LabelAddonVersion] = "2.1.0"
		got, err := removalsHub(t, installed, rev, after).svc.DetailOperation(signedInAs("niamh", ""), "", "", after.Name)
		require.NoError(t, err)
		assert.False(t, got.Dropped)
		assert.Equal(t, []v2alpha1.OperationAction{restart}, got.May, "the addon has moved, and what came after can be done again")
	})
}

func TestTheUpgradeOfAnAddonIsInNoEnvironment(t *testing.T) {
	op := kafkaUpgrading(v2alpha1.OperationPhaseFailed, "")
	assert.True(t, inNoEnvironment(op))
	assert.Nil(t, (&operationPlaces{}).place(op, "platform", "system"))
}
