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

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/apis/types"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// The Operation that removes a Tenant or a Project is in vela-system, in no environment and no project, so VelaUX's own
// roles say nothing of it. It is read and acted on as the person themselves, and the hub decides.

// themselves is ctx acting as the person signed in, with their own groups. Without Tenants or impersonation the hub can't
// tell who is asking, so nobody is let.
func (o *operationServiceImpl) themselves(ctx context.Context) (context.Context, error) {
	name, _ := ctx.Value(&apisv1.CtxKeyUser).(string)
	if _, ok := o.Store.(*tenancy.Store); !ok || name == "" || !features.APIServerFeatureGate.Enabled(features.APIServerEnableImpersonation) {
		return nil, bcode.ErrOperationNotExist
	}
	user := &model.User{Name: name}
	if err := o.Store.Get(ctx, user); err != nil {
		return nil, bcode.ErrUnauthorized
	}
	if user.Disabled {
		return nil, bcode.ErrUserDisabled
	}
	return utils.AsThemselves(ctx, user.Name, user.Groups), nil
}

// listRemovals adds the removals the person may read. Most people may read none, which goes without saying.
func (o *operationServiceImpl) listRemovals(ctx context.Context, opts apisv1.ListOperationOptions, found *operationsFound) error {
	if KeyLimitFrom(ctx) != nil {
		return nil
	}
	ctx, err := o.themselves(ctx)
	if err != nil {
		return nil //nolint:nilerr // whoever is not known to the hub has none to see
	}
	ops := &v2alpha1.OperationList{}
	switch err := o.KubeClient.List(ctx, ops, client.InNamespace(types.DefaultKubeVelaNS)); {
	case apierrors.IsForbidden(err):
		return nil
	case meta.IsNoMatchError(err):
		return bcode.ErrOperationsNotServed
	case err != nil:
		klog.Warningf("failed to list the operations that remove Tenants and Projects: %s", err.Error())
		found.unreadable = append(found.unreadable, types.DefaultKubeVelaNS)
		return nil
	}
	var added []*apisv1.OperationBase
	for i := range ops.Items {
		if op := &ops.Items[i]; op.Spec.Removal != nil && (opts.Status == "" || string(op.Status.Phase) == opts.Status) {
			added = append(added, removalBase(op))
		}
	}
	found.operations = append(found.operations, added...)
	return o.fillListed(ctx, added)
}

func removalBase(op *v2alpha1.Operation) *apisv1.OperationBase {
	return &apisv1.OperationBase{Operation: *op, May: []v2alpha1.OperationAction{}}
}

func (o *operationServiceImpl) findRemoval(ctx context.Context, name string) (context.Context, *apisv1.OperationBase, error) {
	ctx, err := o.themselves(ctx)
	if err != nil {
		return nil, nil, err
	}
	op := &v2alpha1.Operation{}
	switch err := o.KubeClient.Get(ctx, client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: name}, op); {
	case meta.IsNoMatchError(err):
		return nil, nil, bcode.ErrOperationsNotServed
	case apierrors.IsNotFound(err), apierrors.IsForbidden(err):
		return nil, nil, bcode.ErrOperationNotExist
	case err != nil:
		return nil, nil, err
	case op.Spec.Removal == nil:
		return nil, nil, bcode.ErrOperationNotExist
	}
	return ctx, removalBase(op), nil
}

// tenantAlias is what people call the Tenant that op removes, or "" once it is gone or where the person may not read it.
func (o *operationServiceImpl) tenantAlias(ctx context.Context, op *v2alpha1.Operation) string {
	if op.Spec.Removal == nil || op.Spec.Target == nil || op.Spec.Target.Kind != v2alpha1.OperationTargetTenant {
		return ""
	}
	t := &v1alpha1.Tenant{}
	if err := o.KubeClient.Get(ctx, client.ObjectKey{Name: op.Spec.Target.Name}, t); err != nil || t.UID != op.Spec.Removal.UID {
		return ""
	}
	return t.Annotations[kvtenancy.AnnotationAlias]
}

// targetWent is whether op, a removal, has got as far as letting its target go, whatever came after.
func targetWent(op *v2alpha1.Operation) bool {
	for _, w := range op.Status.Workflows {
		for _, s := range w.Steps {
			if s.Type == oamoperation.RemoveStepType && reached(s.Phase) {
				return true
			}
		}
	}
	return false
}

func reached(phase workflowv1alpha1.WorkflowStepPhase) bool {
	return phase != "" && phase != workflowv1alpha1.WorkflowStepPhasePending && phase != workflowv1alpha1.WorkflowStepPhaseSkipped
}

// RestartRemoval runs the failed Operation that removes target again, from the step that failed, for somebody who may delete
// target. They may not be able to read the Operation, or to write to one in vela-system, so once the hub has said that they
// may delete target VelaUX asks for them, in their name, and tells them nothing of what the Operation holds.
func (o *operationServiceImpl) RestartRemoval(ctx context.Context, target v2alpha1.OperationTarget) error {
	as, err := o.themselves(ctx)
	if err != nil {
		return err
	}
	key := oamoperation.TargetKey(&target)
	var object client.Object = &v1alpha1.Tenant{}
	resource := "tenants"
	if target.Kind == v2alpha1.OperationTargetProject {
		object, resource = &v1alpha1.Project{}, "projects"
	}
	review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
		Verb: "delete", Group: v1alpha1.Group, Version: v1alpha1.Version, Resource: resource, Namespace: key.Namespace, Name: key.Name}}}
	if err := o.KubeClient.Create(as, review); err != nil {
		return err
	}
	if !review.Status.Allowed {
		return bcode.ErrRemovalNotYours
	}
	name, _ := utils.UsernameFrom(as)
	admin := utils.WithUserInProject(ctx, name, "", []string{model.RoleAdmin})
	if err := o.KubeClient.Get(admin, key, object); err != nil {
		return err
	}
	op := oamoperation.NewRemoval("", target, v2alpha1.OperationRemoved{UID: object.GetUID()})
	if err := o.KubeClient.Get(admin, client.ObjectKeyFromObject(op), op); err != nil {
		return asRefusal(err)
	}
	if object.GetDeletionTimestamp() == nil || op.Spec.Removal == nil || op.Spec.Removal.UID != object.GetUID() {
		return bcode.ErrRemovalNotRestarted
	}
	err = o.ask(admin, op, v2alpha1.OperationRequest{Action: v2alpha1.OperationActionRestart, Step: failedStep(op)})
	if err != nil && isRefusal(err) {
		klog.Infof("the removal %s was not restarted for %s: %s", op.Name, name, err.Error())
		return bcode.ErrRemovalNotRestarted
	}
	return err
}

// failedStep is the step op failed at, or "" to start over.
func failedStep(op *v2alpha1.Operation) string {
	for _, w := range op.Status.Workflows {
		for _, s := range w.Steps {
			if s.Phase == workflowv1alpha1.WorkflowStepPhaseFailed {
				return s.Name
			}
		}
	}
	return ""
}
