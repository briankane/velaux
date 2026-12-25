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

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/oam"
	addonutil "github.com/oam-dev/kubevela/pkg/utils/addon"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

// RemovalOf is r as the API gives it.
func RemovalOf(r *tenancy.Removal) *apis.Removal {
	if r == nil {
		return nil
	}
	return &apis.Removal{State: string(r.State), Deleted: r.Deleted, Reason: r.Reason, Operation: r.Operation, CanOpen: r.CanOpen, CanRestart: r.CanRestart, RestartRefused: r.RestartRefused}
}

// addRemoval adds to res, the status of the addon that app is, how its removal stands, or what would run before one.
func (u *addonServiceImpl) addRemoval(ctx context.Context, app *v1beta1.Application, res *apis.AddonStatusResponse) {
	res.Removal = RemovalOf(tenancy.AddonRemoval(app, res.Name))
	if res.Removal == nil {
		res.RemovalHook = (*apis.RemovalHook)(tenancy.AddonRemovalHook(ctx, u.KubeClient, res.Name))
		return
	}
	// KubeVela may have yet to say so in the Application's own phase.
	res.Phase = apis.AddonPhaseDisabling
	if res.Removal.Operation != "" {
		res.Removal.CanOpen = u.OperationService.MayOpenAddonOperation(ctx, res.Removal.Operation)
	}
}

// ListAddonsBeingRemoved lists the addons somebody has disabled that are there still.
func (u *addonServiceImpl) ListAddonsBeingRemoved(ctx context.Context) ([]*apis.AddonBaseStatus, error) {
	apps := &v1beta1.ApplicationList{}
	if err := u.KubeClient.List(ctx, apps, client.InNamespace(types.DefaultKubeVelaNS), client.HasLabels{oam.LabelAddonName}); err != nil {
		return nil, err
	}
	var out []*apis.AddonBaseStatus
	for i := range apps.Items {
		app := &apps.Items[i]
		name := app.Labels[oam.LabelAddonName]
		removal := tenancy.AddonRemoval(app, name)
		if removal == nil || app.Name != addonutil.Addon2AppName(name) {
			continue
		}
		out = append(out, &apis.AddonBaseStatus{
			Name:      name,
			Phase:     apis.AddonPhaseDisabling,
			Version:   app.Labels[oam.LabelAddonVersion],
			ManagedBy: addonManager(app),
			Removal:   RemovalOf(removal),
		})
	}
	return out, nil
}
