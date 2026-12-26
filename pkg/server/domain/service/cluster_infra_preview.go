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
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/oam/clusterplane"
	"github.com/oam-dev/kubevela/pkg/oam/clusterpool"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"
	"github.com/oam-dev/kubevela/pkg/oam/planeneeds"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func (s *clusterInfraServiceImpl) PreviewClusterRollout(ctx context.Context, request apisv1.PreviewClusterRolloutRequest) (*apisv1.ClusterRolloutPreview, error) {
	namespace := cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS)
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ClusterRolloutPreview{Changes: []apisv1.ClusterRolloutPreviewChange{}}
	lost := map[types.NamespacedName]*apisv1.ClusterRolloutPreviewLoss{}
	for _, target := range request.Targets {
		all := f.versionsOf(namespace, target.Name)
		i := slices.IndexFunc(all, func(r *v1beta1.ClusterBlueprintRevision) bool {
			return target.Revision == "" || r.Name == target.Revision
		})
		if i < 0 {
			return nil, bcode.ErrClusterBlueprintNotExist
		}
		for j := range f.spokes {
			sc := &f.spokes[j]
			if sc.Namespace != namespace || clusterrequires.IsShared(sc) || !follows(sc, target.Name) || clusterpool.Leaving(sc) {
				continue
			}
			change, err := s.previewOf(ctx, f, sc, all[i])
			if err != nil {
				return nil, clusterInfraError(err)
			}
			if err := s.losses(ctx, sc, all[i].Name, lost); err != nil {
				return nil, err
			}
			change.Blueprint, change.From = target.Name, clusterrequires.VersionOf(target.Name, on(sc))
			change.Name = sc.Name
			if pool := f.poolOf(sc); pool != nil {
				change.Name, change.Kind = pool.Name, clusterPoolKind
			}
			same := slices.IndexFunc(out.Changes, func(c apisv1.ClusterRolloutPreviewChange) bool {
				c.Clusters = 0
				return c == change
			})
			if same < 0 {
				same, out.Changes = len(out.Changes), append(out.Changes, change)
			}
			out.Changes[same].Clusters++
		}
	}
	slices.SortStableFunc(out.Changes, func(a, b apisv1.ClusterRolloutPreviewChange) int {
		return cmp.Or(strings.Compare(a.Blueprint, b.Blueprint), strings.Compare(a.Name, b.Name))
	})
	if len(lost) == 0 {
		return out, nil
	}
	seen, err := s.applicationsSeen(ctx)
	if err != nil {
		return nil, err
	}
	for key, l := range lost {
		app, ok := seen[key]
		if !ok {
			out.HiddenLosses++
			continue
		}
		l.Name, l.Alias, l.Env = app.Name, app.Alias, app.Env
		slices.Sort(l.Planes)
		slices.Sort(l.Clusters)
		out.Losses = append(out.Losses, *l)
	}
	slices.SortFunc(out.Losses, func(a, b apisv1.ClusterRolloutPreviewLoss) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Env, b.Env))
	})
	return out, nil
}

// losses adds to all the Applications on sc that need a plane it would not have on revision. Whoever may not read what
// Applications have is told by KubeVela, as the rollout starts.
func (s *clusterInfraServiceImpl) losses(ctx context.Context, sc *v1beta1.SpokeCluster, revision string, all map[types.NamespacedName]*apisv1.ClusterRolloutPreviewLoss) error {
	if sc.Spec.BlueprintRef.Revision != "" || sc.Assigned() == revision {
		return nil
	}
	found, err := planeneeds.Losses(ctx, s.KubeClient, sc, revision)
	if err != nil {
		if apierrors.IsForbidden(err) {
			return nil
		}
		return clusterInfraError(err)
	}
	for _, f := range found {
		l := all[f.Application]
		if l == nil {
			l = &apisv1.ClusterRolloutPreviewLoss{}
			all[f.Application] = l
		}
		l.Clusters = append(l.Clusters, sc.Name)
		for _, n := range f.Needs {
			if !slices.Contains(l.Planes, n.Plane) {
				l.Planes = append(l.Planes, n.Plane)
			}
		}
	}
	return nil
}

// poolOf is the pool that made sc and keeps it, or nil.
func (f *fleet) poolOf(sc *v1beta1.SpokeCluster) *v1beta1.ClusterPool {
	for i := range f.pools {
		if p := &f.pools[i]; p.Namespace == sc.Namespace && metav1.IsControlledBy(sc, p) {
			return p
		}
	}
	return nil
}

// previewOf is what a rollout to rev would do with sc. It looks at what KubeVela does, in the same order.
func (s *clusterInfraServiceImpl) previewOf(ctx context.Context, f *fleet, sc *v1beta1.SpokeCluster, rev *v1beta1.ClusterBlueprintRevision) (apisv1.ClusterRolloutPreviewChange, error) {
	is := func(what apisv1.ClusterRolloutPreviewAction, why string) (apisv1.ClusterRolloutPreviewChange, error) {
		return apisv1.ClusterRolloutPreviewChange{What: what, Why: why}, nil
	}
	failed := func(err error) (apisv1.ClusterRolloutPreviewChange, error) {
		return apisv1.ClusterRolloutPreviewChange{}, err
	}
	switch {
	case sc.Spec.BlueprintRef.Revision != "":
		return is(apisv1.RolloutSkips, "pinned to its version")
	case sc.Assigned() == rev.Name:
		return is(apisv1.RolloutSkips, "already on this version")
	}
	why, err := clusterplane.MisfitAt(ctx, s.KubeClient, sc, rev.Name)
	if err != nil {
		return failed(err)
	}
	if why != "" {
		return is(apisv1.RolloutSkips, why)
	}
	if why, err = clusterplane.TooOldFor(ctx, s.KubeClient, sc, rev.Name); err != nil {
		return failed(err)
	}
	if why != "" {
		return is(apisv1.RolloutFails, why)
	}
	near := f.requiring(sc.Namespace)
	read, err := clusterrequires.SharedReads([]any{sc.Spec.Properties, rev.Spec.Blueprint.Planes})
	if err != nil {
		return failed(err)
	}
	shared := near.Uses(sc.Spec.Shared, sc.Status.Shared)
	if why = cmp.Or(clusterrequires.Missing(read, sc.Spec.Shared), clusterrequires.Unready(shared, false)); why != "" {
		return is(apisv1.RolloutWaits, why)
	}
	needs, err := near.Resolve(sc, rev.Name, rev.Spec.Blueprint.Requires, nil)
	if err != nil {
		return failed(err)
	}
	if why = clusterrequires.Unmet(needs); why != "" {
		return is(apisv1.RolloutWaits, why)
	}
	if why, err = clusterplane.NeedsNew(ctx, s.KubeClient, sc, rev.Name, shared, clusterrequires.Values(needs)); err != nil {
		return failed(err)
	}
	pool := f.poolOf(sc)
	switch {
	case why == "":
		return is(apisv1.RolloutUpdates, "")
	case pool == nil:
		return is(apisv1.RolloutSkips, "not in a pool, and needs a new cluster: "+why)
	case pool.DeletionTimestamp != nil:
		return is(apisv1.RolloutSkips, "its pool is being deleted")
	case pool.Spec.UpdateStrategy != nil && pool.Spec.UpdateStrategy.Type == v1beta1.PoolOnDelete:
		return is(apisv1.RolloutSkips, "its pool replaces clusters only when they are deleted")
	}
	return is(apisv1.RolloutReplaces, why)
}

// revisionFor is the version of its blueprint that a cluster made by pool now starts on, or nil.
func (f *fleet) revisionFor(pool *v1beta1.ClusterPool) *v1beta1.ClusterBlueprintRevision {
	ref := pool.Spec.Template.Spec.BlueprintRef
	if ref == nil {
		return nil
	}
	if ref.Revision != "" {
		return f.revisions[types.NamespacedName{Namespace: pool.Namespace, Name: ref.Revision}]
	}
	if all := f.versionsOf(pool.Namespace, ref.Name); len(all) > 0 {
		return all[0]
	}
	return nil
}
