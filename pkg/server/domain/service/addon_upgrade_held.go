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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/types"
	pkgaddon "github.com/oam-dev/kubevela/pkg/addon"
	addonutil "github.com/oam-dev/kubevela/pkg/utils/addon"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// addonUpgrade is how the upgrade of the addon app stands while it waits, or nil.
func (u *addonServiceImpl) addonUpgrade(ctx context.Context, app *v1beta1.Application) *apis.AddonUpgrade {
	up, err := tenancy.AddonUpgrade(ctx, u.KubeClient, app)
	if err != nil {
		klog.Warningf("failed to find how the upgrade of %s stands: %s", app.Name, err.Error())
	}
	if up == nil {
		return nil
	}
	return &apis.AddonUpgrade{State: string(up.State), From: up.From, To: up.To, Started: up.Started, Reason: up.Reason, Operation: up.Operation}
}

// addUpgrade adds to res, the status of the addon that app is, how its upgrade stands. It is enabled meanwhile, at the version
// it is to leave.
func (u *addonServiceImpl) addUpgrade(ctx context.Context, app *v1beta1.Application, res *apis.AddonStatusResponse) {
	if res.Upgrade = u.addonUpgrade(ctx, app); res.Upgrade == nil {
		return
	}
	res.Phase, res.InstalledVersion = apis.AddonPhaseEnabled, res.Upgrade.From
	if res.Upgrade.Operation != "" {
		res.Upgrade.CanOpen = u.OperationService.MayOpenAddonOperation(ctx, res.Upgrade.Operation)
	}
}

// upgradeHook is what runs before the addon called name, if it is enabled, moves to version, or nil.
func (u *addonServiceImpl) upgradeHook(ctx context.Context, name, version string) *apis.AddonUpgradeHook {
	app := &v1beta1.Application{}
	if err := u.KubeClient.Get(ctx, client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: addonutil.Addon2AppName(name)}, app); err != nil {
		return nil
	}
	return (*apis.AddonUpgradeHook)(tenancy.AddonUpgradeHook(ctx, u.KubeClient, app, version))
}

// CancelAddonUpgrade puts the addon called name back to the version that is installed, while its upgrade waits for an Operation.
func (u *addonServiceImpl) CancelAddonUpgrade(ctx context.Context, name string) error {
	if err := u.checkAddonUnmanaged(ctx, name); err != nil {
		return err
	}
	err := pkgaddon.CancelUpgrade(ctx, u.KubeClient, name)
	switch {
	case errors.Is(err, pkgaddon.ErrNoUpgradeHeld), apierrors.IsConflict(err):
		return bcode.ErrAddonUpgradeNotHeld
	case apierrors.IsNotFound(err):
		return bcode.ErrAddonNotExist
	}
	return err
}
