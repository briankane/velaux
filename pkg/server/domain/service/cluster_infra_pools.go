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
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	pkgmulticluster "github.com/kubevela/pkg/multicluster"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// clusterPoolKind is the kind of a ClusterPool.
const clusterPoolKind = "ClusterPool"

func (s *clusterInfraServiceImpl) ListClusterPools(ctx context.Context) (*apisv1.ListClusterPoolsResponse, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ListClusterPoolsResponse{Pools: []*apisv1.ClusterPool{}}
	for _, p := range f.ShowPools() {
		out.Pools = append(out.Pools, s.withHeld(ctx, f, f.poolOf(p)))
	}
	return out, nil
}

func (s *clusterInfraServiceImpl) DetailClusterPool(ctx context.Context, namespace, name string) (*apisv1.ClusterPool, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	pool, err := f.findPool(namespace, name)
	if err != nil {
		return nil, err
	}
	return s.withHeld(ctx, f, f.poolOf(f.ShowPool(pool))), nil
}

// withHeld adds to the clusters of p what the removal or the upgrade of each waits for.
func (s *clusterInfraServiceImpl) withHeld(ctx context.Context, f *fleet, p *apisv1.ClusterPool) *apisv1.ClusterPool {
	for i := range p.Status.Members {
		m := &p.Status.Members[i]
		at := slices.IndexFunc(f.Spokes, func(sc v1beta1.SpokeCluster) bool { return sc.Namespace == p.Metadata.Namespace && sc.Name == m.Name })
		if at >= 0 {
			m.Removal, m.Upgrade = s.heldOf(ctx, &f.Spokes[at])
		}
	}
	return p
}

func (f *fleet) findPool(namespace, name string) (*v1beta1.ClusterPool, error) {
	pool, err := f.FindPool(namespace, name)
	if err != nil {
		return nil, bcode.ErrNoSuchClusterPool
	}
	return pool, nil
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
		pool, err := f.findPool(namespace, name)
		if err != nil {
			return nil, err
		}
		member := func(sc *v1beta1.SpokeCluster) bool {
			return sc.Namespace == namespace && metav1.IsControlledBy(sc, pool)
		}
		members := f.Members(pool)
		return func(o *v1beta1.SpokeCluster) bool {
			return member(o) || o.Namespace == namespace && slices.ContainsFunc(members, func(m *v1beta1.SpokeCluster) bool { return kvfleet.Uses(m, o) })
		}, nil
	})
}

// ClusterPoolData is what would be deleted with a pool.
func (s *clusterInfraServiceImpl) ClusterPoolData(ctx context.Context, namespace, name string) (*apisv1.ClusterDataResponse, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	pool, err := f.findPool(namespace, name)
	if err != nil {
		return nil, err
	}
	return &apisv1.ClusterDataResponse{Data: append([]apisv1.ClusterData{}, clusterData(kvfleet.ShowData(f.DataOf(ctx, dataClient{Client: s.KubeClient}, pool)))...)}, nil
}

// dataClient reads the volume claims of a cluster for whoever VelaUX's roles let change or delete it. A cluster that a blueprint
// made knows none of VelaUX's users, so where it refuses the person asking it is read with the hub's credential, as the
// controller reads it. Anything else is left to the person.
type dataClient struct {
	client.Client
	// may is whether their roles do, asked of the hub, or nil where the route has asked.
	may func() bool
}

// List implements client.Reader.
func (c dataClient) List(ctx context.Context, l client.ObjectList, opts ...client.ListOption) error {
	err := c.Client.List(ctx, l, opts...)
	if !apierrors.IsForbidden(err) {
		return err
	}
	switch l.(type) {
	case *corev1.PersistentVolumeClaimList, *corev1.NamespaceList:
	default:
		return err
	}
	if cluster, ok := pkgmulticluster.ClusterFrom(ctx); !ok || pkgmulticluster.IsLocal(cluster) || c.may != nil && !c.may() {
		return err
	}
	return c.Client.List(utils.AsUXDefaultGroup(ctx), l, opts...)
}

func clusterData(all []kvfleet.ClusterData) []apisv1.ClusterData {
	var out []apisv1.ClusterData
	for _, d := range all {
		out = append(out, apisv1.ClusterData(d))
	}
	return out
}

// dataError is ErrClusterHasData with where the data is.
func dataError(all []apisv1.ClusterData) error {
	on := make([]string, len(all))
	for i, d := range all {
		on[i] = d.Cluster
	}
	return bcode.ErrClusterHasData.SetMessage(bcode.ErrClusterHasData.Message + ": " + strings.Join(on, ", "))
}

// deletesData has the clusters of a pool go with it though there is data on them.
func (s *clusterInfraServiceImpl) deletesData(ctx context.Context, namespace, name string) error {
	pool, err := s.pool(ctx, namespace, name)
	if err != nil || pool.Spec.DeleteData {
		return err
	}
	was := pool.DeepCopy()
	pool.Spec.DeleteData = true
	if err := s.KubeClient.Patch(ctx, pool, client.MergeFrom(was)); err != nil {
		return clusterPoolError(err)
	}
	return nil
}

// poolOf is p as the screens have it.
func (f *fleet) poolOf(p *kvfleet.Pool) *apisv1.ClusterPool {
	st := p.Status
	out := &apisv1.ClusterPool{Metadata: apisv1.FleetMeta(p.Metadata),
		Spec: apisv1.ClusterPoolSpec{Replicas: p.Spec.Replicas, UpdateStrategy: p.Spec.UpdateStrategy, DeleteData: p.Spec.DeleteData, MaxHeldReplicas: p.Spec.MaxHeldReplicas, Operations: p.Spec.Operations, Template: apisv1.ClusterPoolTemplate{Spec: apisv1.FleetClusterSpec(p.Spec.Template.Spec)}},
		Status: apisv1.ClusterPoolStatus{Replicas: st.Replicas, ReadyReplicas: st.ReadyReplicas, DesiredReplicas: st.DesiredReplicas, OutdatedReplicas: st.OutdatedReplicas,
			Metrics: st.Metrics, LastScaleTime: st.LastScaleTime, Message: st.Message, Requirements: st.Requirements},
		Shared: p.Shared,
	}
	for _, m := range st.Members {
		out.Status.Members = append(out.Status.Members, apisv1.ClusterPoolMember{PoolMember: m})
	}
	if p.Revision != nil {
		out.Blueprint, out.Revision = f.showPublished(p.Revision), p.Revision.Name
	}
	if a := p.Spec.Autoscaling; a != nil {
		out.Spec.Autoscaling = &apisv1.ClusterPoolAutoscaling{MinReplicas: a.MinReplicas, MaxReplicas: a.MaxReplicas, ScaleDownAfter: a.ScaleDownAfter}
	}
	return out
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
