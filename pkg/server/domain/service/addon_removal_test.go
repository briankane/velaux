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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/kubevela/pkg/apis/oam/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/condition"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/oam"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	velacommon "github.com/oam-dev/kubevela/pkg/utils/common"

	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

// opens says who may open the Operations that remove things, by the Operation's name.
type opens struct {
	OperationService
	may   bool
	asked string
}

func (o *opens) MayOpenAddonOperation(_ context.Context, name string) bool {
	o.asked = name
	return o.may
}

// goingAddon is the addon called name being deleted, with KubeVela saying reason of it unless that is empty.
func goingAddon(name, reason, message string) *v1beta1.Application {
	app := addonApp(name, map[string]string{oam.LabelAddonName: name, oam.LabelAddonVersion: "2.1.0"})
	app.UID = "uid-1"
	app.Finalizers = []string{"test/held"}
	app.DeletionTimestamp = &metav1.Time{Time: metav1.Now().Rfc3339Copy().Time}
	app.Status.Phase = common.ApplicationRunning
	if reason != "" {
		held := condition.Condition{Type: kvtenancy.ConditionRemovalHeld, Status: corev1.ConditionTrue, Reason: condition.ConditionReason(reason), Message: message}
		if reason == kvtenancy.RemovalReleased {
			held.Status = corev1.ConditionFalse
		}
		app.Status.Phase = common.ApplicationDeleting
		app.Status.Conditions = []condition.Condition{held}
	}
	return app
}

func addonHub(objs ...client.Object) client.Client {
	return fake.NewClientBuilder().WithScheme(velacommon.Scheme).WithObjects(objs...).Build()
}

func TestAddonStatusSaysHowItsRemovalStands(t *testing.T) {
	op := oamoperation.NewRemoval("", v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetAddon, Name: "kafka"}, v2alpha1.OperationRemoved{UID: "uid-1"}).Name
	for name, tc := range map[string]struct {
		reason, message string
		may             bool
		want            apis.Removal
	}{
		"one KubeVela has yet to look at":       {want: apis.Removal{State: "Going"}},
		"one that is let go":                    {reason: kvtenancy.RemovalReleased, want: apis.Removal{State: "Going"}},
		"one whose Operation can't be made":     {reason: kvtenancy.RemovalOperationRefused, message: "two templates", may: true, want: apis.Removal{State: "Waiting", Reason: "two templates"}},
		"one whose Operation runs":              {reason: kvtenancy.RemovalWaitingForOperation, may: true, want: apis.Removal{State: "Running", Operation: op, CanOpen: true}},
		"one that failed":                       {reason: kvtenancy.RemovalOperationFailed, may: true, want: apis.Removal{State: "Failed", Operation: op, CanOpen: true}},
		"one that failed, to who can't open it": {reason: kvtenancy.RemovalOperationFailed, want: apis.Removal{State: "Failed", Operation: op}},
	} {
		t.Run(name, func(t *testing.T) {
			who := &opens{may: tc.may}
			svc := &addonServiceImpl{KubeClient: addonHub(goingAddon("kafka", tc.reason, tc.message)), OperationService: who}
			got, err := svc.StatusAddon(context.Background(), "kafka")
			require.NoError(t, err)
			require.NotNil(t, got.Removal)
			assert.Equal(t, apis.AddonPhaseDisabling, got.Phase)
			require.False(t, got.Removal.Deleted.IsZero())
			got.Removal.Deleted = tc.want.Deleted
			assert.Equal(t, tc.want, *got.Removal)
			assert.Equal(t, tc.want.Operation, who.asked, "it is only asked of an Operation there is")
			assert.Nil(t, got.RemovalHook, "what runs first has been told already")
		})
	}
}

func TestAddonStatusSaysWhatRunsBeforeItsRemoval(t *testing.T) {
	hook := func(name, addon string) *v2alpha1.OperationTemplate {
		tmpl := &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}}
		tmpl.Spec.Attach = v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeAddon, Hook: &v2alpha1.OperationHook{Remove: &v2alpha1.OperationRemoval{Addon: addon}}}
		tmpl.Spec.Workflow.Steps = []v1alpha1.WorkflowStep{{WorkflowStepBase: v1alpha1.WorkflowStepBase{Name: "remove", Type: "remove-target", Meta: &v1alpha1.WorkflowStepMeta{Alias: "Remove the addon"}}}}
		return tmpl
	}
	kafka := addonApp("kafka", map[string]string{oam.LabelAddonName: "kafka"})
	kafka.Status.Phase = common.ApplicationRunning
	status := func(objs ...client.Object) *apis.AddonStatusResponse {
		t.Helper()
		got, err := (&addonServiceImpl{KubeClient: addonHub(objs...), OperationService: &opens{}}).StatusAddon(context.Background(), "kafka")
		require.NoError(t, err)
		assert.Nil(t, got.Removal)
		return got
	}
	assert.Nil(t, status(kafka).RemovalHook)
	assert.Nil(t, status(kafka, hook("drain-valkey", "valkey")).RemovalHook, "another addon's is not its own")
	assert.Equal(t, &apis.RemovalHook{Template: "drain-kafka", Step: "Remove the addon"}, status(kafka, hook("drain-kafka", "kafka")).RemovalHook)
	assert.Nil(t, status(kafka, hook("a", "kafka"), hook("b", "kafka")).RemovalHook, "two for one addon stops nobody reading the page")
}

func TestAddonsBeingRemovedAreListedApart(t *testing.T) {
	enabled := addonApp("valkey", map[string]string{oam.LabelAddonName: "valkey"})
	enabled.Status.Phase = common.ApplicationRunning
	crate := goingAddon("kafka", "", "")
	crate.Name = "crate-kafka"
	svc := &addonServiceImpl{KubeClient: addonHub(enabled, crate,
		goingAddon("kafka", kvtenancy.RemovalOperationFailed, ""), goingAddon("nats", "", ""))}

	on, err := svc.ListEnabledAddon(context.Background())
	require.NoError(t, err)
	require.Len(t, on, 1, "nothing new is to rely on an addon that is going")
	assert.Equal(t, "valkey", on[0].Name)

	going, err := svc.ListAddonsBeingRemoved(context.Background())
	require.NoError(t, err)
	states := map[string]string{}
	for _, a := range going {
		assert.Equal(t, apis.AddonPhaseDisabling, a.Phase)
		assert.Equal(t, "2.1.0", a.Version)
		states[a.Name] = a.Removal.State
	}
	assert.Equal(t, map[string]string{"kafka": "Failed", "nats": "Going"}, states)
}
