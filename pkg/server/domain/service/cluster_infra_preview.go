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
	"slices"
	"strings"
	"sync"

	"k8s.io/apimachinery/pkg/types"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func (s *clusterInfraServiceImpl) PreviewClusterRollout(ctx context.Context, request apisv1.PreviewClusterRolloutRequest) (*apisv1.ClusterRolloutPreview, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	does, err := f.Preview(ctx, dataClient{Client: s.KubeClient, may: sync.OnceValue(func() bool { return s.mayUpdate(ctx) })}, cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS), request.Targets)
	var gone *kvfleet.NotFoundError
	if errors.As(err, &gone) {
		return nil, bcode.ErrClusterBlueprintNotExist
	}
	if err != nil {
		return nil, clusterInfraError(err)
	}
	out := &apisv1.ClusterRolloutPreview{Changes: make([]apisv1.ClusterRolloutPreviewChange, 0, len(does.Changes)), LossesUnknown: does.LossesUnknown, Data: clusterData(does.Data)}
	for _, b := range does.Breaks {
		out.Breaks = append(out.Breaks, apisv1.ClusterRolloutPreviewBreak(b))
	}
	for _, c := range does.Changes {
		out.Changes = append(out.Changes, apisv1.ClusterRolloutPreviewChange{Name: c.Name, Kind: c.Kind, Blueprint: c.Blueprint, Clusters: c.Clusters,
			From: c.From, What: apisv1.ClusterRolloutPreviewAction(c.What), Why: c.Why, DeletesData: c.DeletesData})
	}
	s.addRunsFirst(ctx, f, cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS), request.Targets, out.Changes)
	for _, a := range does.WaitsFor {
		out.WaitsFor = append(out.WaitsFor, apisv1.ClusterRolloutPreviewAhead(a))
	}
	if len(does.Losses) == 0 {
		return out, nil
	}
	seen, err := s.applicationsSeen(ctx)
	if err != nil {
		return nil, err
	}
	for _, l := range does.Losses {
		app, ok := seen[types.NamespacedName{Namespace: l.Namespace, Name: l.Name}]
		if !ok {
			out.HiddenLosses++
			continue
		}
		out.Losses = append(out.Losses, apisv1.ClusterRolloutPreviewLoss{Name: app.Name, Alias: app.Alias, Env: app.Env, Planes: l.Planes, Clusters: l.Clusters})
	}
	slices.SortFunc(out.Losses, func(a, b apisv1.ClusterRolloutPreviewLoss) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Env, b.Env))
	})
	return out, nil
}

// addRunsFirst adds what runs on each cluster of changes, in namespace, before a rollout to targets updates it. A pool replaces
// its own.
func (s *clusterInfraServiceImpl) addRunsFirst(ctx context.Context, f *fleet, namespace string, targets []v1beta1.ClusterRolloutTarget, changes []apisv1.ClusterRolloutPreviewChange) {
	to := map[string]string{}
	for _, t := range targets {
		if to[t.Name] = t.Revision; t.Revision == "" {
			if all := f.VersionsOf(namespace, t.Name); len(all) > 0 {
				to[t.Name] = all[0].Name
			}
		}
	}
	for i := range changes {
		c := &changes[i]
		if c.Kind != "" || c.What != apisv1.RolloutUpdates && c.What != apisv1.RolloutWaits {
			continue
		}
		sc, err := f.find(c.Name)
		if err != nil {
			continue
		}
		if hook := tenancy.ClusterUpgradeHook(ctx, s.KubeClient, sc, to[c.Blueprint]); hook != nil {
			c.RunsFirst = hook.Template
		}
	}
}
