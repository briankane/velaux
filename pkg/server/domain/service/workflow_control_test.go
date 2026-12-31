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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	k8sschema "k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/endpoints/request"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func waitingAt(step string) *common.WorkflowStatus {
	return &common.WorkflowStatus{Suspend: true, Steps: []workflowv1alpha1.WorkflowStepStatus{{
		StepStatus: workflowv1alpha1.StepStatus{Name: step, Phase: workflowv1alpha1.WorkflowStepPhaseSuspending},
	}}}
}

// controlHub is a hub whose people may not write an Application's status.
type controlHub struct {
	// offered are the templates the person may run, and none is a hub without Operations.
	offered []views.OperationTemplateSpec
	none    bool
	// refuse is what admission says to the Operation, and become how it goes.
	refuse  error
	become  func(*v2alpha1.Operation)
	created []*v2alpha1.Operation
	by      []string
}

func (h *controlHub) over(cli client.Client) client.Client {
	return utils.NewAuthClient(interceptor.NewClient(cli.(client.WithWatch), interceptor.Funcs{
		SubResourcePatch: func(_ context.Context, _ client.Client, _ string, obj client.Object, _ client.Patch, _ ...client.SubResourcePatchOption) error {
			return apierrors.NewForbidden(k8sschema.GroupResource{Group: "core.oam.dev", Resource: "applications/status"}, obj.GetName(), nil)
		},
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			l, ok := list.(*unstructured.UnstructuredList)
			if !ok {
				return c.List(ctx, list, opts...)
			}
			if h.none {
				return &meta.NoKindMatchError{GroupKind: k8sschema.GroupKind{Group: "vela.oam.dev", Kind: "OperationTemplate"}}
			}
			for i := range h.offered {
				raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&views.OperationTemplate{Spec: h.offered[i]})
				if err != nil {
					return err
				}
				l.Items = append(l.Items, unstructured.Unstructured{Object: raw})
			}
			return nil
		},
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			op, ok := obj.(*v2alpha1.Operation)
			if !ok {
				return c.Create(ctx, obj, opts...)
			}
			if h.refuse != nil {
				return h.refuse
			}
			u, _ := request.UserFrom(ctx)
			h.created, h.by = append(h.created, op.DeepCopy()), append(h.by, u.GetName())
			if h.become != nil {
				h.become(op)
			}
			return c.Create(ctx, op, opts...)
		},
	}))
}

func ends(phase v2alpha1.OperationPhase, message string) func(*v2alpha1.Operation) {
	return func(op *v2alpha1.Operation) { op.Status.Phase, op.Status.Message = phase, message }
}

var shippedControls = []views.OperationTemplateSpec{{Name: "workflow-resume", Home: "vela-system"}, {Name: "workflow-terminate", Home: "vela-system"}}

func TestAWorkflowIsControlledByAnOperationWhereThePersonMayNot(t *testing.T) {
	for name, tc := range map[string]struct {
		do         func(context.Context, *workflowServiceImpl, *model.Application, *model.Workflow) error
		template   string
		parameters string
	}{
		"approve one step": {func(ctx context.Context, w *workflowServiceImpl, app *model.Application, wf *model.Workflow) error {
			return w.ResumeWorkflow(ctx, app, wf, "gate")
		}, "workflow-resume", `{"step":"gate"}`},
		"resume the whole workflow": {func(ctx context.Context, w *workflowServiceImpl, app *model.Application, wf *model.Workflow) error {
			return w.ResumeWorkflow(ctx, app, wf, "")
		}, "workflow-resume", ""},
		"terminate": {func(ctx context.Context, w *workflowServiceImpl, app *model.Application, wf *model.Workflow) error {
			return w.TerminateWorkflow(ctx, app, wf)
		}, "workflow-terminate", ""},
	} {
		t.Run(name, func(t *testing.T) {
			w, app, wf, cli := terminateFixture(t, waitingAt("gate"))
			h := &controlHub{offered: shippedControls, become: ends(v2alpha1.OperationPhaseSucceeded, "")}
			w.KubeClient = h.over(cli)
			require.NoError(t, tc.do(signedInAs("niamh", "shop"), w, app, wf))
			require.Len(t, h.created, 1)
			op := h.created[0]
			assert.Equal(t, "shop", op.Namespace)
			assert.Equal(t, tc.template, op.Spec.Template)
			assert.Equal(t, &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetApplication, Name: "storefront"}, op.Spec.Target)
			if tc.parameters == "" {
				assert.Nil(t, op.Spec.Parameters)
			} else {
				assert.JSONEq(t, tc.parameters, string(op.Spec.Parameters.Raw))
			}
			assert.Equal(t, []string{"niamh"}, h.by, "it is the person's, so KubeVela decides whether they may")
		})
	}
}

func TestATriggerApprovesByAnOperationOfItsOwn(t *testing.T) {
	w, app, wf, cli := terminateFixture(t, waitingAt("gate"))
	h := &controlHub{offered: shippedControls, become: ends(v2alpha1.OperationPhaseSucceeded, "")}
	w.KubeClient = h.over(cli)
	ctx := asTrigger(context.Background(), &model.ApplicationTrigger{Name: "on-push"}, app)
	require.NoError(t, w.ResumeWorkflow(ctx, app, wf, ""))
	assert.Equal(t, []string{utils.UXTriggerUserPrefix + "on-push"}, h.by)
}

func TestAWorkflowIsControlledByThePersonWhereTheyMay(t *testing.T) {
	w, app, wf, cli := terminateFixture(t, waitingAt("gate"))
	h := &controlHub{offered: shippedControls}
	h.over(cli)
	require.NoError(t, w.ResumeWorkflow(signedInAs("niamh", "shop"), app, wf, "gate"))
	assert.False(t, deployed(t, cli).Status.Workflow.Suspend)
	assert.Empty(t, h.created)
}

func TestAControlThatIsNotDoneSaysWhy(t *testing.T) {
	was, every := workflowControlWait, workflowControlEvery
	workflowControlWait, workflowControlEvery = 50_000_000, 5_000_000
	defer func() { workflowControlWait, workflowControlEvery = was, every }()
	approval := func(op *v2alpha1.Operation) {
		op.Status.Phase = v2alpha1.OperationPhaseSuspended
		op.Status.Approval = &v2alpha1.OperationApprovalStatus{WaitingFor: []v2alpha1.OperationStepRef{{Cluster: "local", Step: "resume"}}}
	}
	for name, tc := range map[string]struct {
		hub  *controlHub
		code *bcode.Bcode
		why  string
	}{
		"it fails": {&controlHub{offered: shippedControls, become: ends(v2alpha1.OperationPhaseFailed, "resume: no such step")},
			bcode.ErrWorkflowControlFailed, "resume: no such step"},
		"it is slow":        {&controlHub{offered: shippedControls}, bcode.ErrWorkflowControlUnfinished, "has not finished"},
		"it needs approval": {&controlHub{offered: shippedControls, become: approval}, bcode.ErrWorkflowControlUnfinished, "waits for approval"},
		"KubeVela refuses it": {&controlHub{offered: shippedControls, refuse: denied("spec.template: Forbidden: you may not operate on eu-west-1")},
			bcode.ErrOperationRefused, "you may not operate on eu-west-1"},
		"it is not offered": {&controlHub{}, bcode.ErrWorkflowControlNotPermitted, "workflow-resume"},
		"the project has its own of that name": {&controlHub{offered: []views.OperationTemplateSpec{{Name: "workflow-resume", Home: "shop"}}},
			bcode.ErrWorkflowControlNotPermitted, "workflow-resume"},
	} {
		t.Run(name, func(t *testing.T) {
			w, app, wf, cli := terminateFixture(t, waitingAt("gate"))
			w.KubeClient = tc.hub.over(cli)
			err := w.ResumeWorkflow(signedInAs("niamh", "shop"), app, wf, "")
			var got *bcode.Bcode
			require.ErrorAs(t, err, &got)
			assert.Equal(t, tc.code.BusinessCode, got.BusinessCode)
			assert.Contains(t, got.Message, tc.why)
		})
	}

	t.Run("a hub without Operations gives its own refusal", func(t *testing.T) {
		w, app, wf, cli := terminateFixture(t, waitingAt("gate"))
		w.KubeClient = (&controlHub{none: true}).over(cli)
		err := w.ResumeWorkflow(signedInAs("niamh", "shop"), app, wf, "")
		assert.True(t, apierrors.IsForbidden(err), err)
	})
}
