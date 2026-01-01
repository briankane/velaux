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
	"math/rand"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/oam"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	"github.com/oam-dev/kubevela/pkg/workflow/operation"

	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// workflowControlWait is how long a request waits for the Operation it started, and workflowControlEvery how often it looks.
var (
	workflowControlWait  = 20 * time.Second
	workflowControlEvery = 500 * time.Millisecond
)

// control changes app's workflow as the person, with direct. Where they may not write the Application's status, the
// Operation KubeVela ships for action does it, on step or on the whole workflow.
func (w *workflowServiceImpl) control(ctx context.Context, app *v1beta1.Application, action operation.WorkflowAction, step string, direct func() error) error {
	refused := direct()
	if !apierrors.IsForbidden(refused) {
		return refused
	}
	template := "workflow-" + string(action)
	offered, err := w.offersControl(ctx, app.Namespace, template)
	if meta.IsNoMatchError(err) || apierrors.IsNotFound(err) {
		return refused
	}
	if err != nil && !apierrors.IsForbidden(err) {
		return err
	}
	if !offered {
		return bcode.ErrWorkflowControlNotPermitted.SetMessage(fmt.Sprintf(
			"you may not %s this workflow: it takes write access to the Application's status, or the Operation %s, which you may not run here", action, template))
	}
	target := &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetApplication, Name: app.Name}
	op := &v2alpha1.Operation{
		ObjectMeta: metav1.ObjectMeta{Namespace: app.Namespace,
			Name: oamoperation.RunName(template, target, time.Now(), fmt.Sprintf("%04x", rand.Intn(1<<16)))}, //nolint:gosec // it only tells two runs of a day apart
		Spec: v2alpha1.OperationSpec{Template: template, Target: target},
	}
	if step != "" {
		raw, err := json.Marshal(map[string]string{"step": step})
		if err != nil {
			return err
		}
		op.Spec.Parameters = &runtime.RawExtension{Raw: raw}
	}
	if err := w.KubeClient.Create(ctx, op); err != nil {
		if isRefusal(err) {
			return bcode.ErrOperationRefused.SetMessage(runRefusal(err))
		}
		return err
	}
	return w.controlled(ctx, op)
}

// offersControl is whether the person may run KubeVela's own template in namespace. A project's own of that name is run in
// its place, so is not offered as it.
func (w *workflowServiceImpl) offersControl(ctx context.Context, namespace, template string) (bool, error) {
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(views.SchemeGroupVersion.WithKind("OperationTemplateList"))
	if err := w.KubeClient.List(ctx, list, client.InNamespace(namespace)); err != nil {
		return false, err
	}
	for _, item := range list.Items {
		view, _, err := operationTemplateOf(item)
		if err != nil {
			return false, err
		}
		if view.Spec.Name == template && view.Spec.Home == oam.SystemDefinitionNamespace {
			return true, nil
		}
	}
	return false, nil
}

// controlled waits a while for op, and is nil only once it has succeeded.
func (w *workflowServiceImpl) controlled(ctx context.Context, op *v2alpha1.Operation) error {
	err := wait.PollUntilContextTimeout(ctx, workflowControlEvery, workflowControlWait, true, func(ctx context.Context) (bool, error) {
		if err := w.KubeClient.Get(ctx, client.ObjectKeyFromObject(op), op); err != nil {
			return false, err
		}
		return op.IsTerminal() || op.AwaitsApproval(), nil
	})
	switch {
	case op.Status.Phase == v2alpha1.OperationPhaseSucceeded:
		return nil
	case op.IsTerminal():
		return bcode.ErrWorkflowControlFailed.SetMessage(fmt.Sprintf("the Operation %s did not succeed: %s", op.Name, op.Status.Message))
	case op.AwaitsApproval():
		return bcode.ErrWorkflowControlUnfinished.SetMessage(fmt.Sprintf("the Operation %s does this, and waits for approval by somebody else", op.Name))
	case err != nil && !wait.Interrupted(err):
		return err
	}
	return bcode.ErrWorkflowControlUnfinished.SetMessage(fmt.Sprintf("the Operation %s does this, and has not finished yet", op.Name))
}
