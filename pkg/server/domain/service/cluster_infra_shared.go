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
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func (s *clusterInfraServiceImpl) ListSharedInfrastructure(ctx context.Context) (*apisv1.ListSharedInfrastructureResponse, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ListSharedInfrastructureResponse{SharedInfrastructure: []*apisv1.FleetCluster{}}
	for i := range f.spokes {
		if sc := &f.spokes[i]; clusterrequires.IsShared(sc) {
			out.SharedInfrastructure = append(out.SharedInfrastructure, f.showShared(sc))
		}
	}
	slices.SortFunc(out.SharedInfrastructure, func(a, b *apisv1.FleetCluster) int { return byNameThenNamespace(a.Metadata, b.Metadata) })
	return out, nil
}

func (s *clusterInfraServiceImpl) DetailSharedInfrastructure(ctx context.Context, namespace, name string) (*apisv1.FleetCluster, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	sc, err := f.findShared(namespace, name)
	if err != nil {
		return nil, err
	}
	return s.withOperations(ctx, f.showShared(sc)), nil
}

func (s *clusterInfraServiceImpl) SharedInfrastructureGraph(ctx context.Context, namespace, name string) (*apisv1.FleetGraph, error) {
	return s.graphOf(ctx, around(func(f *fleet) (*v1beta1.SpokeCluster, error) { return f.findShared(namespace, name) }))
}

func (s *clusterInfraServiceImpl) ListSharedInfrastructureResources(ctx context.Context, namespace, name string) (*apisv1.ListPlaneResourcesResponse, error) {
	sc, err := s.oneShared(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	return s.resourcesOf(ctx, sc)
}

func (s *clusterInfraServiceImpl) SharedInfrastructureResource(ctx context.Context, namespace, name string, ref apisv1.PlaneResourceRef) (*apisv1.PlaneResourceDetail, error) {
	sc, err := s.oneShared(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	return s.resourceOf(ctx, sc, ref)
}

// oneShared is one shared infrastructure in the shape of a cluster.
func (s *clusterInfraServiceImpl) oneShared(ctx context.Context, namespace, name string) (*v1beta1.SpokeCluster, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	return f.findShared(namespace, name)
}

func (f *fleet) findShared(namespace, name string) (*v1beta1.SpokeCluster, error) {
	i := slices.IndexFunc(f.spokes, func(sc v1beta1.SpokeCluster) bool {
		return clusterrequires.IsShared(&sc) && sc.Namespace == namespace && sc.Name == name
	})
	if i < 0 {
		return nil, bcode.ErrNoSuchSharedInfrastructure
	}
	return &f.spokes[i], nil
}

// showShared is show, with what only shared infrastructure has.
func (f *fleet) showShared(sc *v1beta1.SpokeCluster) *apisv1.FleetCluster {
	out := f.show(sc, "")
	si := f.shared[client.ObjectKeyFromObject(sc)]
	out.Shared = &apisv1.SharedInfrastructure{DeletionPolicy: cmp.Or(si.Spec.DeletionPolicy, v1beta1.SharedDeletionPolicyDelete),
		Plane: f.showPlaneSpec(v1beta1.SharedInfrastructurePlane, si.Spec.Plane.Plane()), UsedBy: f.usersOf(si)}
	return out
}

// usersOf is what uses si.
func (f *fleet) usersOf(si *v1beta1.SharedInfrastructure) []apisv1.SharedInfrastructureUser {
	out := []apisv1.SharedInfrastructureUser{}
	for _, by := range f.requiring(si.Namespace).UsedBy(si.Name) {
		user := apisv1.SharedInfrastructureUser{Name: by}
		// The space tells a pool from a cluster of the same name.
		if name, isPool := strings.CutPrefix(by, "pool "); isPool {
			user = apisv1.SharedInfrastructureUser{Name: name, Kind: clusterPoolKind}
		} else if f.shared[types.NamespacedName{Namespace: si.Namespace, Name: by}] != nil {
			user.Kind = v1beta1.SharedInfrastructureKind
		}
		out = append(out, user)
	}
	return out
}
