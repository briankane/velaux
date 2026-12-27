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
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/utils/ptr"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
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
	for i := range f.Pools {
		out.Pools = append(out.Pools, f.showPool(&f.Pools[i]))
	}
	slices.SortFunc(out.Pools, func(a, b *apisv1.ClusterPool) int { return byNameThenNamespace(a.Metadata, b.Metadata) })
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
	return f.showPool(pool), nil
}

func (f *fleet) findPool(namespace, name string) (*v1beta1.ClusterPool, error) {
	i := slices.IndexFunc(f.Pools, func(p v1beta1.ClusterPool) bool { return p.Namespace == namespace && p.Name == name })
	if i < 0 {
		return nil, bcode.ErrNoSuchClusterPool
	}
	return &f.Pools[i], nil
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
		var members []*v1beta1.SpokeCluster
		for i := range f.Spokes {
			if member(&f.Spokes[i]) {
				members = append(members, &f.Spokes[i])
			}
		}
		return func(o *v1beta1.SpokeCluster) bool {
			return member(o) || o.Namespace == namespace && slices.ContainsFunc(members, func(m *v1beta1.SpokeCluster) bool { return kvfleet.Uses(m, o) })
		}, nil
	})
}

// showPool leaves out how the pool's clusters are signed in to, and what values its template sets.
func (f *fleet) showPool(p *v1beta1.ClusterPool) *apisv1.ClusterPool {
	st := p.Status
	out := &apisv1.ClusterPool{Metadata: metaOf(p),
		Spec: apisv1.ClusterPoolSpec{Replicas: p.Spec.Replicas, UpdateStrategy: p.Spec.UpdateStrategy, Template: apisv1.ClusterPoolTemplate{Spec: apisv1.FleetClusterSpec(kvfleet.ShowClusterSpec(p.Spec.Template.Spec))}},
		Status: apisv1.ClusterPoolStatus{Replicas: st.Replicas, ReadyReplicas: st.ReadyReplicas, DesiredReplicas: st.DesiredReplicas, OutdatedReplicas: st.OutdatedReplicas,
			Metrics: st.Metrics, LastScaleTime: st.LastScaleTime, Message: st.Message, Requirements: st.Requirements},
		Shared: f.Requiring(p.Namespace).Uses(p.Spec.Template.Spec.Shared, nil),
	}
	for _, m := range st.Members {
		member := apisv1.ClusterPoolMember{ClusterPoolMember: m}
		if i := slices.IndexFunc(f.Spokes, func(sc v1beta1.SpokeCluster) bool { return sc.Namespace == p.Namespace && sc.Name == m.Name }); i >= 0 {
			member.Revision = kvfleet.On(&f.Spokes[i])
		}
		out.Status.Members = append(out.Status.Members, member)
	}
	if rev := f.revisionFor(p); rev != nil {
		out.Blueprint, out.Revision = f.showPublished(rev), rev.Name
	}
	if a := p.Spec.Autoscaling; a != nil {
		out.Spec.Autoscaling = &apisv1.ClusterPoolAutoscaling{MinReplicas: a.MinReplicas, MaxReplicas: a.MaxReplicas, ScaleDownAfter: a.ScaleDownAfter}
	}
	return out
}

// deletesClusters is whether changing pool to next can delete clusters it has, now or later: a lower bound of a pool that is sized
// by use lets them go later. A new namePrefix alone is for new clusters only, as KubeVela has it.
func (f *fleet) deletesClusters(pool *v1beta1.ClusterPool, next *v1beta1.ClusterPoolSpec) bool {
	return f.replacesClusters(pool, next) || shrinks(pool, next)
}

// replacesClusters is whether it takes new clusters to have next. Properties, and what is shared, can be changed on those there
// are where no Provision plane has another value for it.
func (f *fleet) replacesClusters(pool *v1beta1.ClusterPool, next *v1beta1.ClusterPoolSpec) bool {
	template := func(of v1beta1.ClusterPoolTemplate) interface{} {
		of.NamePrefix, of.Spec.Properties, of.Spec.Shared = "", nil, nil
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
	if !reflect.DeepEqual(template(pool.Spec.Template), template(next.Template)) || !reflect.DeepEqual(f.making(pool, pool.Spec.Template.Spec), f.making(pool, next.Template.Spec)) {
		return true
	}
	// Clusters that were left on an older template go once the pool stops waiting. Its status says so only once KubeVela has seen it.
	outdated := pool.Status.OutdatedReplicas > 0 || pool.Status.ObservedGeneration != pool.Generation
	return waits(&pool.Spec) && !waits(next) && outdated
}

// making is what spec gives the Provision planes of pool's clusters, by the version of the blueprint: each value that can't be
// changed in place, and which shared infrastructure stands for each name that is read.
func (f *fleet) making(pool *v1beta1.ClusterPool, spec v1beta1.SpokeClusterSpec) map[string]interface{} {
	revisions := []*v1beta1.ClusterBlueprintRevision{f.revisionFor(pool)}
	for i := range f.Spokes {
		if sc := &f.Spokes[i]; metav1.IsControlledBy(sc, pool) {
			revisions = append(revisions, f.RevisionOf(sc))
		}
	}
	out := map[string]interface{}{}
	names := func(path string) {
		alias, _, _ := strings.Cut(path, ".")
		out[kvfleet.SharedPath+alias] = spec.Shared[alias].Name
	}
	if raw, err := json.Marshal(spec.Credential); err == nil {
		for _, r := range kvfleet.ReadsIn("", decoded(raw)) {
			if path, ok := strings.CutPrefix(r.Path, kvfleet.SharedPath); ok {
				names(path)
			}
		}
	}
	for _, rev := range revisions {
		if rev == nil {
			continue
		}
		for _, p := range f.ReadingsOf(rev, spec.Properties, func(is v1beta1.ClusterPlaneSpec) bool { return is.StageOf() == v1beta1.ClusterPlaneProvision }) {
			for _, r := range p.Reads {
				if path, ok := strings.CutPrefix(r.Path, kvfleet.SharedPath); ok {
					names(path)
				}
			}
			for name, value := range p.Given {
				if !slices.Contains(p.InPlace, name) {
					out[rev.Name+"/"+p.Name+"/"+name] = value
				}
			}
		}
	}
	return out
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
