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

package tenancy

import (
	"context"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/oam"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/utils"
)

// Upgrade is an upgrade of an addon that waits for an Operation. Until that lets it go the addon stays at From.
type Upgrade struct {
	// State is any but RemovalGoing.
	State    RemovalState
	From, To string
	Started  time.Time
	// Reason is what it waits for, where that is no Operation.
	Reason string
	// Operation is the one it waits for, by name, once there is one. It is in vela-system.
	Operation string
}

// UpgradeHook is an OperationTemplate that runs before an addon, or the blueprint of a Tenant or a cluster, moves from one version to another.
type UpgradeHook struct {
	Template string
	// Step is the title of the step in which the new version is rolled out.
	Step     string
	From, To string
}

// AddonUpgrade is the upgrade that the addon app waits in, or nil. It is read as VelaUX: whoever may see an addon is told which
// version is installed, and need not be able to read what says so. What the person may do about it is not said.
func AddonUpgrade(ctx context.Context, cli client.Client, app *v1beta1.Application) (*Upgrade, error) {
	held := app.Status.GetCondition(oamoperation.ConditionUpgradeHeld)
	resting := app.Status.Phase == common.ApplicationRunning
	if app.DeletionTimestamp != nil || (held.Status != corev1.ConditionTrue && !resting) {
		return nil, nil
	}
	ctx = utils.AsVelaUXAdmin(ctx)
	move, err := oamoperation.FindMove(ctx, cli, app, app.Labels[oam.LabelAddonVersion])
	if err != nil || move == nil {
		return nil, err
	}
	up := &Upgrade{State: RemovalRunning, From: move.From, To: move.To, Started: held.LastTransitionTime.Time}
	if held.Status != corev1.ConditionTrue {
		// Somebody has just asked for it, and KubeVela has yet to take it up.
		if AddonUpgradeHook(ctx, cli, app, move.To) == nil {
			return nil, nil
		}
		up.Started = time.Now()
		return up, nil
	}
	if up.State = stateOf(string(held.Reason)); up.State == RemovalWaiting {
		up.Reason = held.Message
		return up, nil
	}
	op, err := oamoperation.CurrentUpgrade(ctx, cli, app, move)
	if err != nil {
		return nil, err
	}
	if op != nil {
		up.Operation, up.Started = op.Name, op.CreationTimestamp.Time
	}
	return up, nil
}

// AddonUpgradeHook is what runs before the addon app moves to version, or nil. It is read as VelaUX, like AddonRemovalHook.
func AddonUpgradeHook(ctx context.Context, cli client.Client, app *v1beta1.Application, version string) *UpgradeHook {
	ctx = utils.AsVelaUXAdmin(ctx)
	target := oamoperation.AddonTarget(app)
	if target == nil || version == "" {
		return nil
	}
	move, err := oamoperation.FindMove(ctx, cli, app, version)
	var tmpl *v2alpha1.OperationTemplate
	if err == nil && move != nil {
		tmpl, err = oamoperation.FindUpgrade(ctx, cli, oamoperation.AddonUpgrade(target.Name), move.From, move.To)
	}
	if err != nil && !meta.IsNoMatchError(err) {
		klog.Warningf("failed to find what runs before addon %s is upgraded to %s: %s", target.Name, version, err.Error())
	}
	if tmpl == nil {
		return nil
	}
	return &UpgradeHook{Template: tmpl.Name, Step: stepTitle(tmpl, oamoperation.UpgradeStepType), From: move.From, To: move.To}
}

// TenantUpgrade is a Tenant's move to a later version of its blueprint that waits for an Operation. Until that lets it go the
// Tenant stays at From.
type TenantUpgrade struct {
	Upgrade
	// CanOpen is whether the person may read the Operation, and CanRestart whether they may have a failed one run again.
	CanOpen, CanRestart bool
	// RestartRefused is that KubeVela could not run the failed one again when somebody last asked.
	RestartRefused bool
}

// upgradeHeld is what KubeVela says holds the upgrade of t, or nil.
func upgradeHeld(t *v1alpha1.Tenant) *metav1.Condition {
	held := meta.FindStatusCondition(t.Status.Conditions, kvtenancy.ConditionUpgradeHeld)
	if held == nil || held.Status != metav1.ConditionTrue || t.DeletionTimestamp != nil || t.Status.Blueprint == nil {
		return nil
	}
	return held
}

// TenantUpgradeOperation is the Operation that the upgrade of t waits for, or nil. It is read as VelaUX: whoever may see a
// Tenant is told how its upgrade stands.
func TenantUpgradeOperation(ctx context.Context, cli client.Client, t *v1alpha1.Tenant) (*v2alpha1.Operation, error) {
	held := upgradeHeld(t)
	if held == nil || stateOf(held.Reason) == RemovalWaiting {
		return nil, nil
	}
	ops, err := oamoperation.UpgradesOf(utils.AsVelaUXAdmin(ctx), cli, t)
	if err != nil {
		return nil, err
	}
	is := t.Status.Blueprint
	var last *v2alpha1.Operation
	for _, op := range ops {
		up := op.Spec.Upgrade
		if up.Tenant == nil || up.Revision != is.Revision || up.Tenant.Blueprint != is.Name || up.Tenant.BlueprintNamespace != is.Namespace || !up.Tenant.Since.Equal(is.Since) {
			continue
		}
		// Of two made in one second the one before is over.
		if last == nil || last.CreationTimestamp.Before(&op.CreationTimestamp) || last.CreationTimestamp.Equal(&op.CreationTimestamp) && last.IsTerminal() {
			last = op
		}
	}
	return last, nil
}

// upgrade is how the upgrade of the Tenant t stands for the person c acts as, or nil if none is held.
func (s *Store) upgrade(ctx context.Context, c client.Client, h *hub, t *v1alpha1.Tenant) *TenantUpgrade {
	up := s.heldUpgrade(ctx, t, func() string { return s.upgradesTo(ctx, h, t) })
	if up == nil || up.Operation == "" {
		return up
	}
	up.CanOpen = s.may(ctx, c, "get", "operations", types.DefaultKubeVelaNS, up.Operation)
	if up.State == RemovalFailed && !up.RestartRefused {
		up.CanRestart = s.may(ctx, c, "update", "tenants", "", t.Name) && s.may(ctx, c, "patch", "tenants", "", t.Name)
	}
	return up
}

// heldUpgrade is how the upgrade of t stands, or nil if none is held. to is the version it moves to while no Operation says so.
func (s *Store) heldUpgrade(ctx context.Context, t *v1alpha1.Tenant, to func() string) *TenantUpgrade {
	held := upgradeHeld(t)
	if held == nil {
		return nil
	}
	up := &TenantUpgrade{Upgrade: Upgrade{State: stateOf(held.Reason), From: versionIn(t.Status.Blueprint),
		Started: held.LastTransitionTime.Time}, RestartRefused: held.Reason == kvtenancy.RemovalRestartRefused}
	if up.State == RemovalWaiting {
		up.Reason, up.To = held.Message, to()
		return up
	}
	op, err := TenantUpgradeOperation(ctx, s.Client, t)
	if err != nil {
		klog.Warningf("failed to find the operation that upgrades Tenant %s: %s", t.Name, err.Error())
	}
	if op == nil {
		up.To = to()
		return up
	}
	if t.Annotations[kvtenancy.AnnotationRestartUpgrade] != "" {
		// Somebody has asked for it to run again, and KubeVela has yet to take that up.
		up.State, up.RestartRefused = RemovalRunning, false
	}
	up.Operation, up.To, up.Started = op.Name, op.Spec.Upgrade.To, op.CreationTimestamp.Time
	return up
}

// tenantUpgradeHook is what runs before t moves from where it is to what f follows, or nil. It is read as VelaUX, like AddonRemovalHook.
func (s *Store) tenantUpgradeHook(ctx context.Context, p *published, t *v1alpha1.Tenant, f *kvtenancy.Following) *UpgradeHook {
	is := t.Status.Blueprint
	if f == nil || is == nil || is.Revision == "" || is.Name != f.Ref.Name || is.Namespace != f.Ref.Namespace {
		return nil
	}
	rev, err := p.Blueprint(f.Ref)
	if err != nil {
		return nil
	}
	from := versionIn(is)
	tmpl, err := oamoperation.FindUpgrade(utils.AsVelaUXAdmin(ctx), s.Client, oamoperation.TenantUpgrade(is.Namespace, is.Name), from, rev.Spec.Version)
	if err != nil && !meta.IsNoMatchError(err) {
		klog.Warningf("failed to find what runs before Tenant %s is upgraded to %s: %s", t.Name, rev.Spec.Version, err.Error())
	}
	if tmpl == nil {
		return nil
	}
	return &UpgradeHook{Template: tmpl.Name, Step: stepTitle(tmpl, oamoperation.UpgradeStepType), From: from, To: rev.Spec.Version}
}

// versionIn is the version of the blueprint that a Tenant with is in its status is on.
func versionIn(is *v1alpha1.BlueprintStatus) string {
	return strings.TrimPrefix(is.Revision, kvtenancy.RevisionName(is.Name, ""))
}

// upgradesTo is the version of its blueprint that t is to move to, or "" where that can't be told.
func (s *Store) upgradesTo(ctx context.Context, h *hub, t *v1alpha1.Tenant) string {
	p, err := s.published(ctx)
	if err != nil {
		klog.Warningf("failed to read the blueprint that Tenant %s follows: %s", t.Name, err.Error())
		return ""
	}
	f := kvtenancy.Follow(h.rootFirst(t.Name), p.def)
	if f == nil {
		return ""
	}
	rev, err := p.Blueprint(f.Ref)
	if err != nil {
		return ""
	}
	return rev.Spec.Version
}
