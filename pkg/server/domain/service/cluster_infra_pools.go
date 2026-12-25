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
	"fmt"
	"slices"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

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

func (s *clusterInfraServiceImpl) ScaleClusterPool(ctx context.Context, namespace, name string, size apisv1.ScaleClusterPoolRequest) error {
	pool, err := s.pool(ctx, namespace, name)
	if err != nil {
		return err
	}
	mayShrink := s.may(ctx, "delete")
	patch, err := sizePatch(pool, size, !mayShrink)
	if err != nil {
		return err
	}
	if !mayShrink && shrinks(pool, size) {
		return bcode.ErrClusterPoolShrink
	}
	if err := s.KubeClient.Patch(ctx, pool, patch); err != nil {
		return clusterPoolError(err)
	}
	return nil
}

// shrinks is whether size, which sizePatch takes for pool, is smaller in any way. A lower bound of a pool that is sized by use
// lets clusters be deleted later, even where none is now.
func shrinks(pool *v1beta1.ClusterPool, size apisv1.ScaleClusterPoolRequest) bool {
	if auto := pool.Spec.Autoscaling; auto != nil {
		return *size.Min < auto.MinReplicas || *size.Max < auto.MaxReplicas
	}
	return *size.Replicas < ptr.Deref(pool.Spec.Replicas, 0)
}

// sizePatch changes spec.replicas or, for a pool that is sized by use, the bounds of spec.autoscaling, and nothing else. Where
// the pool went from one to the other since it was read, KubeVela refuses the patch: replicas and autoscaling are not both set,
// and autoscaling is not set without metrics. With asRead, a pool that changed in any way since it was read is a conflict.
func sizePatch(pool *v1beta1.ClusterPool, size apisv1.ScaleClusterPoolRequest, asRead bool) (client.Patch, error) {
	type bounds struct {
		Min *int32 `json:"minReplicas"`
		Max *int32 `json:"maxReplicas"`
	}
	var patch struct {
		Metadata struct {
			ResourceVersion string `json:"resourceVersion,omitempty"`
		} `json:"metadata"`
		Spec struct {
			Replicas    *int32  `json:"replicas,omitempty"`
			Autoscaling *bounds `json:"autoscaling,omitempty"`
		} `json:"spec"`
	}
	if pool.Spec.Autoscaling != nil {
		switch {
		case size.Replicas != nil || size.Min == nil || size.Max == nil:
			return nil, bcode.ErrClusterPoolSize.SetMessage(fmt.Sprintf("pool %s is autoscaled: set min and max", pool.Name))
		case *size.Min < 1:
			return nil, bcode.ErrClusterPoolSize.SetMessage("min must be at least 1")
		case *size.Min > *size.Max:
			return nil, bcode.ErrClusterPoolSize.SetMessage("min can't be more than max")
		}
		patch.Spec.Autoscaling = &bounds{Min: size.Min, Max: size.Max}
	} else {
		switch {
		case size.Replicas == nil || size.Min != nil || size.Max != nil:
			return nil, bcode.ErrClusterPoolSize.SetMessage(fmt.Sprintf("pool %s has a fixed size: set replicas", pool.Name))
		case *size.Replicas < 0:
			return nil, bcode.ErrClusterPoolSize.SetMessage("replicas can't be less than 0")
		}
		patch.Spec.Replicas = size.Replicas
	}
	if asRead {
		patch.Metadata.ResourceVersion = pool.ResourceVersion
	}
	raw, err := json.Marshal(patch)
	return client.RawPatch(types.MergePatchType, raw), err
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
