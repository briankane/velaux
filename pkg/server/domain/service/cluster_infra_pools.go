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
	"encoding/json"
	"errors"
	"reflect"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// clusterPoolKind is the kind of a ClusterPool.
const clusterPoolKind = "ClusterPool"

func (s *clusterInfraServiceImpl) ListClusterPools(ctx context.Context) (*apisv1.ListClusterPoolsResponse, error) {
	var pools v1beta1.ClusterPoolList
	if err := s.KubeClient.List(ctx, &pools); err != nil {
		return nil, clusterInfraError(err)
	}
	out := &apisv1.ListClusterPoolsResponse{Pools: []*apisv1.ClusterPool{}}
	for i := range pools.Items {
		out.Pools = append(out.Pools, showPool(&pools.Items[i]))
	}
	slices.SortFunc(out.Pools, func(a, b *apisv1.ClusterPool) int { return byNameThenNamespace(a.Metadata, b.Metadata) })
	return out, nil
}

func (s *clusterInfraServiceImpl) DetailClusterPool(ctx context.Context, namespace, name string) (*apisv1.ClusterPool, error) {
	pool, err := s.pool(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	return showPool(pool), nil
}

func (s *clusterInfraServiceImpl) pool(ctx context.Context, namespace, name string) (*v1beta1.ClusterPool, error) {
	pool := &v1beta1.ClusterPool{}
	if err := s.KubeClient.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, pool); err != nil {
		return nil, clusterPoolError(err)
	}
	return pool, nil
}

func (s *clusterInfraServiceImpl) ClusterPoolGraph(ctx context.Context, namespace, name string) (*apisv1.FleetGraph, error) {
	return s.graphOf(ctx, func(f *fleet) (choice, error) {
		i := slices.IndexFunc(f.pools, func(p v1beta1.ClusterPool) bool { return p.Namespace == namespace && p.Name == name })
		if i < 0 {
			return nil, bcode.ErrNoSuchClusterPool
		}
		pool := &f.pools[i]
		member := func(sc *v1beta1.SpokeCluster) bool {
			return sc.Namespace == namespace && metav1.IsControlledBy(sc, pool)
		}
		var members []*v1beta1.SpokeCluster
		for i := range f.spokes {
			if member(&f.spokes[i]) {
				members = append(members, &f.spokes[i])
			}
		}
		return func(o *v1beta1.SpokeCluster) bool {
			return member(o) || o.Namespace == namespace && slices.ContainsFunc(members, func(m *v1beta1.SpokeCluster) bool { return requires(m, o.Name) })
		}, nil
	})
}

// showPool leaves out how the pool's clusters are made and signed in to: its template's components and credential.
func showPool(p *v1beta1.ClusterPool) *apisv1.ClusterPool {
	st := p.Status
	out := &apisv1.ClusterPool{Metadata: metaOf(p),
		Spec: apisv1.ClusterPoolSpec{Replicas: p.Spec.Replicas, UpdateStrategy: p.Spec.UpdateStrategy, Template: apisv1.ClusterPoolTemplate{Spec: apisv1.FleetClusterSpec{BlueprintRef: p.Spec.Template.Spec.BlueprintRef}}},
		Status: apisv1.ClusterPoolStatus{Replicas: st.Replicas, ReadyReplicas: st.ReadyReplicas, DesiredReplicas: st.DesiredReplicas, OutdatedReplicas: st.OutdatedReplicas,
			Metrics: st.Metrics, LastScaleTime: st.LastScaleTime, Message: st.Message, Members: st.Members, Requirements: st.Requirements},
	}
	if a := p.Spec.Autoscaling; a != nil {
		out.Spec.Autoscaling = &apisv1.ClusterPoolAutoscaling{MinReplicas: a.MinReplicas, MaxReplicas: a.MaxReplicas, ScaleDownAfter: a.ScaleDownAfter}
	}
	return out
}

// deletesClusters is whether changing pool to next can delete clusters it has, now or later: a lower bound of a pool that is sized
// by use lets them go later. A new namePrefix alone is for new clusters only, as KubeVela has it.
func deletesClusters(pool *v1beta1.ClusterPool, next *v1beta1.ClusterPoolSpec) bool {
	return replacesClusters(pool, next) || shrinks(pool, next)
}

func replacesClusters(pool *v1beta1.ClusterPool, next *v1beta1.ClusterPoolSpec) bool {
	template := func(of v1beta1.ClusterPoolTemplate) interface{} {
		of.NamePrefix = ""
		raw, err := json.Marshal(of)
		if err != nil {
			return err
		}
		// What is kept as raw JSON can have the same fields in another order.
		return decoded(raw)
	}
	waits := func(of *v1beta1.ClusterPoolSpec) bool {
		return of.UpdateStrategy != nil && of.UpdateStrategy.Type == v1beta1.PoolOnDelete
	}
	if !reflect.DeepEqual(template(pool.Spec.Template), template(next.Template)) {
		return true
	}
	// Clusters that were left on an older template go once the pool stops waiting. Its status says so only once KubeVela has seen it.
	outdated := pool.Status.OutdatedReplicas > 0 || pool.Status.ObservedGeneration != pool.Generation
	return waits(&pool.Spec) && !waits(next) && outdated
}

func shrinks(pool *v1beta1.ClusterPool, next *v1beta1.ClusterPoolSpec) bool {
	was, auto := pool.Spec.Autoscaling, next.Autoscaling
	fixed := ptr.Deref(pool.Spec.Replicas, 0)
	switch {
	case was != nil && auto != nil:
		return auto.MinReplicas < was.MinReplicas || auto.MaxReplicas < was.MaxReplicas
	case auto != nil:
		return auto.MinReplicas < fixed || auto.MaxReplicas < fixed
	case was != nil:
		return ptr.Deref(next.Replicas, 0) < max(pool.Status.DesiredReplicas, was.MinReplicas)
	}
	return ptr.Deref(next.Replicas, 0) < fixed
}

// clusterPoolError is clusterInfraError in the words of a pool.
func clusterPoolError(err error) error {
	switch told := clusterInfraError(err); {
	case apierrors.IsNotFound(err) && errors.Is(told, bcode.ErrSpokeClusterNotExist):
		return bcode.ErrNoSuchClusterPool
	case errors.Is(told, bcode.ErrSpokeClusterChanged):
		return bcode.ErrClusterPoolChanged
	default:
		return told
	}
}
