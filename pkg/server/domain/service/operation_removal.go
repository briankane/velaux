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
	"errors"
	"fmt"
	"maps"
	"slices"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	apitypes "k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/apis/types"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/hubidentity"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// The Operation that removes a Tenant, a Project or an addon, or that upgrades an addon or a Tenant, is in vela-system, in no environment and
// no project, and that of a cluster managed from there is too, so VelaUX's own roles say nothing of it. It is read and acted
// on as the person themselves, and the hub decides. An addon's is VelaUX's Administrators' too, who enable, upgrade and
// disable addons: they may open, restart and skip it whatever the hub lets them do. They may also read the one that removed a
// cluster once the cluster has gone, and its page with it.

// signedIn is the person signed in. Without impersonation the hub can't tell who is asking, so nobody is.
func (o *operationServiceImpl) signedIn(ctx context.Context) (*model.User, error) {
	name, _ := ctx.Value(&apisv1.CtxKeyUser).(string)
	if name == "" || !features.APIServerFeatureGate.Enabled(features.APIServerEnableImpersonation) {
		return nil, bcode.ErrOperationNotExist
	}
	user := &model.User{Name: name}
	if err := o.Store.Get(ctx, user); err != nil {
		return nil, bcode.ErrUnauthorized
	}
	if user.Disabled {
		return nil, bcode.ErrUserDisabled
	}
	return user, nil
}

// themselves is ctx acting as the person signed in, with their own groups, which only a hub with Tenants knows them by.
func (o *operationServiceImpl) themselves(ctx context.Context) (context.Context, error) {
	if _, ok := o.Store.(*tenancy.Store); !ok {
		return nil, bcode.ErrOperationNotExist
	}
	user, err := o.signedIn(ctx)
	if err != nil {
		return nil, err
	}
	name, groups := hubidentity.Of(user, SignInConnectorFrom(ctx))
	return utils.AsThemselves(ctx, name, groups), nil
}

// removalAccess is how the person signed in gets at removals: as themselves, and as an Administrator, each nil where they can't.
type removalAccess struct {
	themselves, administrator context.Context
}

// lentKey has the removalAccess of whoever acts on an Operation that an Administrator may read for being one.
type lentKey struct{}

// removalAccess is how the person gets at removals, or why they can't at all. A key is for what its permission sets say, and the
// Global Portal may lend less than somebody's platform role, so neither makes an Administrator.
func (o *operationServiceImpl) removalAccess(ctx context.Context) (removalAccess, error) {
	user, err := o.signedIn(ctx)
	if err != nil {
		return removalAccess{}, err
	}
	var by removalAccess
	if own, err := o.themselves(ctx); err == nil {
		by.themselves = own
	}
	if user.IsAdmin() && KeyLimitFrom(ctx) == nil && PortalCeilingFrom(ctx) == "" {
		by.administrator = utils.WithUserInProject(ctx, user.Name, "", []string{model.RoleAdmin})
	}
	if by.themselves == nil && by.administrator == nil {
		return by, bcode.ErrOperationNotExist
	}
	return by, nil
}

// acting is ctx, which has read op, acting on it. What it may ask for on one that is lent depends on the action.
func (by removalAccess) acting(ctx context.Context, op *v2alpha1.Operation) context.Context {
	if by.administrator == nil || !actsOnAddon(op) && !removesCluster(op) {
		return ctx
	}
	return context.WithValue(ctx, lentKey{}, by)
}

// inNoEnvironment is whether op is the kind this file is about. One that removes an Application, or a component, is in the
// Application's environment, like any other that runs on it.
func inNoEnvironment(op *v2alpha1.Operation) bool {
	return op.Spec.Removal != nil && !op.Spec.Target.OfApplication() || op.Spec.Upgrade != nil
}

func actsOnAddon(op *v2alpha1.Operation) bool {
	return inNoEnvironment(op) && op.Spec.Target != nil && op.Spec.Target.Kind == v2alpha1.OperationTargetAddon
}

func removesCluster(op *v2alpha1.Operation) bool {
	return op.Spec.Removal != nil && op.Spec.Target != nil && op.Spec.Target.Kind == v2alpha1.OperationTargetCluster
}

// lent is whether an Administrator may read op for being one: that of an addon, and the removal of a cluster that has gone.
// Until then a cluster has it on its own page.
func (o *operationServiceImpl) lent(by removalAccess, op *v2alpha1.Operation) bool {
	if !removesCluster(op) {
		return actsOnAddon(op)
	}
	sc := &v1beta1.SpokeCluster{}
	err := o.KubeClient.Get(by.administrator, client.ObjectKey{Namespace: op.Namespace, Name: op.Spec.Target.Name}, sc)
	if err != nil && !apierrors.IsNotFound(err) && !meta.IsNoMatchError(err) {
		klog.Warningf("failed to find whether the cluster that the operation %s removes has gone: %s", op.Name, err.Error())
		return false
	}
	return err != nil || sc.UID != op.Spec.Removal.UID
}

// lentOnly is why an Administrator may ask no more of op than that, for being one.
func lentOnly(op *v2alpha1.Operation) string {
	if actsOnAddon(op) {
		return "an Administrator may only restart or skip it"
	}
	return "an Administrator may only read it"
}

// askLent asks as the person themselves, and where the hub refuses them, a restart or a skip on an addon as an Administrator.
func (o *operationServiceImpl) askLent(by removalAccess, op *v2alpha1.Operation, request v2alpha1.OperationRequest, opts ...client.SubResourcePatchOption) error {
	addon := actsOnAddon(op)
	err := error(apierrors.NewForbidden(v2alpha1.SchemeGroupVersion.WithResource("operations").GroupResource(), op.Name, errors.New(lentOnly(op))))
	if by.themselves != nil {
		err = o.ask(by.themselves, op, request, opts...)
	}
	if addon && apierrors.IsForbidden(err) && (request.Action == v2alpha1.OperationActionRestart || request.Action == v2alpha1.OperationActionSkip) {
		return o.ask(by.administrator, op, request, opts...)
	}
	return err
}

// reviewLent is review as askLent asks: as the person themselves, and for what the hub refuses them, a restart or a skip on
// an addon as an Administrator.
func (o *operationServiceImpl) reviewLent(by removalAccess, op *v2alpha1.Operation, request *v2alpha1.OperationRequest) (map[v2alpha1.OperationAction]reviewed, bool, error) {
	said := map[v2alpha1.OperationAction]reviewed{}
	for _, action := range OperationActions {
		said[action] = reviewed{views.OperationReviewAction{Action: string(action), Reason: lentOnly(op)}}
	}
	if by.themselves != nil {
		own, answered, err := o.review(by.themselves, op, request)
		// An Administrator may see one that the hub shows them only for being one.
		if err != nil && !apierrors.IsNotFound(err) || err == nil && !answered {
			return nil, false, err
		}
		maps.Copy(said, own)
	}
	if !actsOnAddon(op) || by.administrator == nil {
		return said, true, nil
	}
	lent, answered, err := o.review(by.administrator, op, request)
	if err != nil || !answered {
		return nil, false, err
	}
	for _, action := range []v2alpha1.OperationAction{v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip} {
		if answer, ok := lent[action]; ok && !said[action].Allowed {
			said[action] = answer
		}
	}
	return said, true, nil
}

// listRemovals adds the removals the person may read. Most people may read none, which goes without saying.
func (o *operationServiceImpl) listRemovals(ctx context.Context, opts apisv1.ListOperationOptions, found *operationsFound) error {
	if KeyLimitFrom(ctx) != nil {
		return nil
	}
	by, err := o.removalAccess(ctx)
	if err != nil {
		return nil //nolint:nilerr // whoever is not known to the hub has none to see
	}
	if by.themselves != nil {
		if err := o.listRemovalsAs(by.themselves, by, opts, found, func(*v2alpha1.Operation) bool { return true }); err != nil {
			return err
		}
	}
	if by.administrator != nil {
		return o.listRemovalsAs(by.administrator, by, opts, found, func(op *v2alpha1.Operation) bool { return o.lent(by, op) })
	}
	return nil
}

// listRemovalsAs adds the removals that whoever ctx acts as may read, of those shown wants.
func (o *operationServiceImpl) listRemovalsAs(ctx context.Context, by removalAccess, opts apisv1.ListOperationOptions, found *operationsFound, wants func(*v2alpha1.Operation) bool) error {
	ops := &v2alpha1.OperationList{}
	switch err := o.KubeClient.List(ctx, ops, client.InNamespace(types.DefaultKubeVelaNS)); {
	case apierrors.IsForbidden(err):
		return nil
	case meta.IsNoMatchError(err):
		return bcode.ErrOperationsNotServed
	case err != nil:
		klog.Warningf("failed to list the operations that remove Tenants, Projects and addons, or upgrade addons and Tenants: %s", err.Error())
		found.unreadable = append(found.unreadable, types.DefaultKubeVelaNS)
		return nil
	}
	before := len(found.operations)
	for i := range ops.Items {
		if op := &ops.Items[i]; inNoEnvironment(op) && wants(op) && (opts.Status == "" || string(op.Status.Phase) == opts.Status) {
			found.add(removalBase(op))
		}
	}
	added := found.operations[before:]
	var lent, others []*apisv1.OperationBase
	for _, base := range added {
		if actsOnAddon(&base.Operation) || removesCluster(&base.Operation) {
			lent = append(lent, base)
		} else {
			others = append(others, base)
		}
	}
	if err := o.fillListed(ctx, others); err != nil || len(lent) == 0 {
		return err
	}
	return o.fillListed(by.acting(ctx, &lent[0].Operation), lent)
}

func removalBase(op *v2alpha1.Operation) *apisv1.OperationBase {
	return &apisv1.OperationBase{Operation: *op, May: []v2alpha1.OperationAction{}}
}

// findRemoval is the removal called name, with ctx acting on it as the person may.
func (o *operationServiceImpl) findRemoval(ctx context.Context, name string) (context.Context, *apisv1.OperationBase, error) {
	by, err := o.removalAccess(ctx)
	if err != nil {
		return nil, nil, err
	}
	err = bcode.ErrOperationNotExist
	if by.themselves != nil {
		var base *apisv1.OperationBase
		if base, err = o.readRemoval(by.themselves, name); err == nil {
			return by.acting(by.themselves, &base.Operation), base, nil
		}
	}
	if by.administrator == nil || !errors.Is(err, bcode.ErrOperationNotExist) {
		return nil, nil, err
	}
	base, err := o.readRemoval(by.administrator, name)
	if err != nil {
		return nil, nil, err
	}
	if !o.lent(by, &base.Operation) {
		return nil, nil, bcode.ErrOperationNotExist
	}
	return by.acting(by.administrator, &base.Operation), base, nil
}

func (o *operationServiceImpl) readRemoval(ctx context.Context, name string) (*apisv1.OperationBase, error) {
	op := &v2alpha1.Operation{}
	switch err := o.KubeClient.Get(ctx, client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: name}, op); {
	case meta.IsNoMatchError(err):
		return nil, bcode.ErrOperationsNotServed
	case apierrors.IsNotFound(err), apierrors.IsForbidden(err):
		return nil, bcode.ErrOperationNotExist
	case err != nil:
		return nil, err
	case !inNoEnvironment(op):
		return nil, bcode.ErrOperationNotExist
	}
	return removalBase(op), nil
}

// MayOpenAddonOperation is whether the person may read the Operation called name, which removes or upgrades an addon.
func (o *operationServiceImpl) MayOpenAddonOperation(ctx context.Context, name string) bool {
	by, err := o.removalAccess(ctx)
	if err != nil {
		return false
	}
	for _, as := range []context.Context{by.themselves, by.administrator} {
		if as == nil {
			continue
		}
		r := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
			Verb: "get", Group: v2alpha1.Group, Version: v2alpha1.Version, Resource: "operations", Namespace: types.DefaultKubeVelaNS, Name: name}}}
		if o.KubeClient.Create(as, r) == nil && r.Status.Allowed {
			return true
		}
	}
	return false
}

// tenantAlias is what people call the Tenant that op removes or upgrades, or "" once it is gone or where the person may not read it.
func (o *operationServiceImpl) tenantAlias(ctx context.Context, op *v2alpha1.Operation) string {
	if op.Spec.Target == nil || op.Spec.Target.Kind != v2alpha1.OperationTargetTenant {
		return ""
	}
	var uid apitypes.UID
	switch {
	case op.Spec.Removal != nil:
		uid = op.Spec.Removal.UID
	case op.Spec.Upgrade != nil:
		uid = op.Spec.Upgrade.UID
	default:
		return ""
	}
	t := &v1alpha1.Tenant{}
	if err := o.KubeClient.Get(ctx, client.ObjectKey{Name: op.Spec.Target.Name}, t); err != nil || t.UID != uid {
		return ""
	}
	return t.Annotations[kvtenancy.AnnotationAlias]
}

// targetWent is whether op, a removal or an upgrade, has got as far as letting its target go, whatever came after. A step that
// waits for approval, or that nobody approved, never did, though it may say it is running.
func targetWent(op *v2alpha1.Operation) bool {
	var held []v2alpha1.OperationStepRef
	if op.Status.Approval != nil {
		held = op.Status.Approval.WaitingFor
	}
	for _, w := range op.Status.Workflows {
		for _, s := range w.Steps {
			if (s.Type == oamoperation.RemoveStepType || s.Type == oamoperation.UpgradeStepType) && reached(s.Phase) &&
				!slices.Contains(held, v2alpha1.OperationStepRef{Cluster: w.Cluster, Step: s.Name}) {
				return true
			}
		}
	}
	return false
}

// upgradeDropped is whether the addon, the Tenant or the cluster that op, which stopped short, upgrades no longer waits for it.
func (o *operationServiceImpl) upgradeDropped(ctx context.Context, op *v2alpha1.Operation) bool {
	switch op.Spec.Target.Kind { //nolint:exhaustive // only these are upgraded
	case v2alpha1.OperationTargetTenant:
		return o.tenantUpgradeDropped(ctx, op)
	case v2alpha1.OperationTargetCluster:
		dropped, err := tenancy.ClusterUpgradeDropped(ctx, o.KubeClient, op)
		if err != nil {
			klog.Warningf("failed to find how the upgrade of cluster %s stands: %s", op.Spec.Target.Name, err.Error())
		}
		return dropped
	}
	app := &v1beta1.Application{}
	if err := o.KubeClient.Get(ctx, oamoperation.TargetKey(op.Namespace, op.Spec.Target), app); err != nil {
		if !apierrors.IsNotFound(err) {
			klog.Warningf("failed to read the addon that the operation %s upgrades: %s", op.Name, err.Error())
		}
		return apierrors.IsNotFound(err)
	}
	up, err := tenancy.AddonUpgrade(ctx, o.KubeClient, app)
	if err != nil {
		klog.Warningf("failed to find how the upgrade of addon %s stands: %s", op.Spec.Target.Name, err.Error())
		return false
	}
	return up == nil || up.Operation != op.Name
}

func (o *operationServiceImpl) tenantUpgradeDropped(ctx context.Context, op *v2alpha1.Operation) bool {
	t := &v1alpha1.Tenant{}
	err := o.KubeClient.Get(utils.AsVelaUXAdmin(ctx), client.ObjectKey{Name: op.Spec.Target.Name}, t)
	if apierrors.IsNotFound(err) {
		return true
	}
	var waits *v2alpha1.Operation
	if err == nil {
		waits, err = tenancy.TenantUpgradeOperation(ctx, o.KubeClient, t)
	}
	if err != nil {
		klog.Warningf("failed to find how the upgrade of Tenant %s stands: %s", op.Spec.Target.Name, err.Error())
		return false
	}
	return waits == nil || waits.Name != op.Name
}

func reached(phase workflowv1alpha1.WorkflowStepPhase) bool {
	return phase != "" && phase != workflowv1alpha1.WorkflowStepPhasePending && phase != workflowv1alpha1.WorkflowStepPhaseSkipped
}

// RestartRemoval has KubeVela run the failed Operation that removes target again, for somebody who may delete target. They ask
// it of target itself, as themselves, since the Operation need not be theirs to read or to write to.
func (o *operationServiceImpl) RestartRemoval(ctx context.Context, target v2alpha1.OperationTarget) error {
	ctx, err := o.themselves(ctx)
	if err != nil {
		return err
	}
	key := oamoperation.TargetKey("", &target)
	var object client.Object = &v1alpha1.Tenant{}
	resource := "tenants"
	if target.Kind == v2alpha1.OperationTargetProject {
		object, resource = &v1alpha1.Project{}, "projects"
	}
	object.SetNamespace(key.Namespace)
	object.SetName(key.Name)
	if allowed, err := o.mayDo(ctx, "delete", resource, key); err != nil || !allowed {
		return cmp.Or(err, error(bcode.ErrRemovalNotYours))
	}
	return notRestarted(kvtenancy.RestartRemoval(ctx, o.KubeClient, object), fmt.Sprintf("removal of %s %s", target.Kind, key))
}

// RestartUpgrade has KubeVela run the failed Operation again that the upgrade of tenant waits for, for somebody who may change
// that Tenant. They ask it of the Tenant itself, as they do a removal.
func (o *operationServiceImpl) RestartUpgrade(ctx context.Context, tenant string) error {
	ctx, err := o.themselves(ctx)
	if err != nil {
		return err
	}
	if allowed, err := o.mayDo(ctx, "update", "tenants", client.ObjectKey{Name: tenant}); err != nil || !allowed {
		return cmp.Or(err, error(bcode.ErrUpgradeNotYours))
	}
	return notRestarted(kvtenancy.RestartUpgrade(ctx, o.KubeClient, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: tenant}}), "upgrade of Tenant "+tenant)
}

// mayDo asks the hub whether whoever ctx acts as may do verb to the Tenant or the Project at key.
func (o *operationServiceImpl) mayDo(ctx context.Context, verb, resource string, key client.ObjectKey) (bool, error) {
	review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
		Verb: verb, Group: v1alpha1.Group, Version: v1alpha1.Version, Resource: resource, Namespace: key.Namespace, Name: key.Name}}}
	err := o.KubeClient.Create(ctx, review)
	return review.Status.Allowed, err
}

// notRestarted is err, or where the hub refused the restart of what, that it can't be done from here.
func notRestarted(err error, what string) error {
	if apierrors.IsForbidden(err) || apierrors.IsInvalid(err) || apierrors.IsNotFound(err) {
		klog.Infof("the %s was not restarted: %s", what, err.Error())
		return bcode.ErrRemovalNotRestarted
	}
	return err
}
