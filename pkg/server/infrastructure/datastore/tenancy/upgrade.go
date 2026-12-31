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
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/oam"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"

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

// UpgradeHook is an OperationTemplate that runs before an addon moves from one version to another.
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
