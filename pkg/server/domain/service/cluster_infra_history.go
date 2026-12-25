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

	"k8s.io/apimachinery/pkg/types"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

func (s *clusterInfraServiceImpl) ClusterHistory(ctx context.Context, name string) (*apisv1.ClusterHistory, error) {
	return s.historyOf(ctx, func(f *fleet) (*v1beta1.SpokeCluster, error) { return f.find(name) })
}

func (s *clusterInfraServiceImpl) SharedInfrastructureHistory(ctx context.Context, namespace, name string) (*apisv1.ClusterHistory, error) {
	return s.historyOf(ctx, func(f *fleet) (*v1beta1.SpokeCluster, error) { return f.findShared(namespace, name) })
}

// historyOf is what each rollout that is kept did to the cluster or shared infrastructure that find has. A rollout knows it by
// its UID, which no other of its name has.
func (s *clusterInfraServiceImpl) historyOf(ctx context.Context, find func(*fleet) (*v1beta1.SpokeCluster, error)) (*apisv1.ClusterHistory, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	sc, err := find(f)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ClusterHistory{Entries: []apisv1.ClusterHistoryEntry{}, Revisions: map[string]apisv1.ClusterBlueprintSpec{}}
	for _, ro := range f.rollouts {
		if ro.Namespace != sc.Namespace {
			continue
		}
		i := slices.IndexFunc(ro.Status.Clusters, func(c v1beta1.ClusterRolloutCluster) bool { return c.UID == sc.UID })
		if i < 0 {
			continue
		}
		e := apisv1.ClusterHistoryEntry{ClusterRolloutCluster: ro.Status.Clusters[i],
			Rollout: apisv1.ClusterHistoryRollout{Name: ro.Name, Phase: ro.Status.Phase, StartTime: ro.Status.StartTime}}
		if e.Rollout.StartTime == nil {
			e.Rollout.StartTime = &ro.CreationTimestamp
		}
		if ro.Spec.Invoker != nil {
			e.Rollout.By = ro.Spec.Invoker.User
		}
		out.Entries = append(out.Entries, e)
	}
	slices.SortFunc(out.Entries, func(a, b apisv1.ClusterHistoryEntry) int {
		return cmp.Or(cmp.Or(b.MovedAt, b.Rollout.StartTime).Compare(cmp.Or(a.MovedAt, a.Rollout.StartTime).Time), strings.Compare(a.Rollout.Name, b.Rollout.Name))
	})
	var named []*v1beta1.ClusterBlueprintRevision
	for _, e := range out.Entries {
		for _, name := range []string{e.From, e.To} {
			if r := f.revisions[types.NamespacedName{Namespace: sc.Namespace, Name: name}]; r != nil && !slices.Contains(named, r) {
				named = append(named, r)
			}
		}
	}
	// The oldest is numbered first, as where a blueprint's versions are shown.
	slices.SortFunc(named, func(a, b *v1beta1.ClusterBlueprintRevision) int {
		return cmp.Or(byVersion(a.Spec.Version, b.Spec.Version), strings.Compare(a.Name, b.Name))
	})
	settings := settingNumbers{}
	for _, r := range named {
		out.Revisions[r.Name] = settings.show(r.Spec.Blueprint)
	}
	return out, nil
}
