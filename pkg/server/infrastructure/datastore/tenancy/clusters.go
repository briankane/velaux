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

	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/utils"
)

// The Operation that a cluster's removal or upgrade waits for is in the cluster's own namespace, and is opened from the
// cluster, for whoever may see that.

// ClusterRemoval is how the removal of sc stands, or nil if nobody has deleted it.
func ClusterRemoval(sc *v1beta1.SpokeCluster) *Removal {
	if sc.DeletionTimestamp == nil {
		return nil
	}
	var reason, message string
	if held := meta.FindStatusCondition(sc.Status.Conditions, kvtenancy.ConditionRemovalHeld); held != nil && held.Status == metav1.ConditionTrue {
		reason, message = held.Reason, held.Message
	}
	return standing(sc, v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetCluster, Name: sc.Name}, reason, message)
}

// ClusterRemovalHook is what runs before sc is removed, or nil. It is read as VelaUX, as removalHook is.
func ClusterRemovalHook(ctx context.Context, cli client.Client, sc *v1beta1.SpokeCluster) *RemovalHook {
	if !controllerutil.ContainsFinalizer(sc, v1beta1.SpokeClusterRemovalFinalizer) {
		return nil
	}
	tmpl, err := oamoperation.FindClusterRemoval(utils.AsVelaUXAdmin(ctx), cli, sc)
	return hookOf(tmpl, err, v2alpha1.OperationTargetCluster, sc.Namespace+"/"+sc.Name)
}

// ClusterUpgrade is the upgrade that sc waits in, or nil. It is read as VelaUX: whoever may see a cluster is told how its
// upgrade stands.
func ClusterUpgrade(ctx context.Context, cli client.Client, sc *v1beta1.SpokeCluster) *Upgrade {
	held := meta.FindStatusCondition(sc.Status.Conditions, kvtenancy.ConditionUpgradeHeld)
	if held == nil || held.Status != metav1.ConditionTrue || sc.DeletionTimestamp != nil {
		return nil
	}
	is, op, err := kvfleet.Upgrading(utils.AsVelaUXAdmin(ctx), cli, sc)
	if err != nil {
		klog.Warningf("failed to find the operation that upgrades cluster %s: %s", sc.Name, err.Error())
	}
	if is == nil {
		// It is to stay where it is, which KubeVela has yet to take up.
		return nil
	}
	up := &Upgrade{State: stateOf(held.Reason), From: is.From, To: is.To, Started: held.LastTransitionTime.Time}
	if op == nil || up.State == RemovalWaiting {
		up.Reason = held.Message
		return up
	}
	up.Operation, up.Started = op.Name, op.CreationTimestamp.Time
	return up
}

// ClusterUpgradeHook is what runs before sc moves to revision, or nil. It is read as VelaUX, as removalHook is.
func ClusterUpgradeHook(ctx context.Context, cli client.Client, sc *v1beta1.SpokeCluster, revision string) *UpgradeHook {
	tmpl, up, err := kvfleet.BeforeUpgrade(utils.AsVelaUXAdmin(ctx), cli, sc, revision)
	if err != nil && !meta.IsNoMatchError(err) {
		klog.Warningf("failed to find what runs before cluster %s is upgraded to %s: %s", sc.Name, revision, err.Error())
	}
	if tmpl == nil {
		return nil
	}
	return &UpgradeHook{Template: tmpl.Name, Step: stepTitle(tmpl, oamoperation.UpgradeStepType), From: up.From, To: up.To}
}

// ClusterUpgradeDropped is whether the cluster that op upgrades no longer waits for it.
func ClusterUpgradeDropped(ctx context.Context, cli client.Client, op *v2alpha1.Operation) (bool, error) {
	ctx = utils.AsVelaUXAdmin(ctx)
	sc := &v1beta1.SpokeCluster{}
	if err := cli.Get(ctx, client.ObjectKey{Namespace: op.Namespace, Name: op.Spec.Target.Name}, sc); err != nil {
		return client.IgnoreNotFound(err) == nil, client.IgnoreNotFound(err)
	}
	if sc.DeletionTimestamp != nil {
		return true, nil
	}
	waits, err := kvfleet.Awaits(ctx, cli, sc, op)
	return !waits, err
}
