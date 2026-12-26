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
	"maps"
	"slices"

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

// showShared is show, with what only shared infrastructure has. The values it sets on its planes stay here: only their names go.
func (f *fleet) showShared(sc *v1beta1.SpokeCluster) *apisv1.FleetCluster {
	out := f.show(sc, "")
	si := f.shared[client.ObjectKeyFromObject(sc)]
	out.Shared = &apisv1.SharedInfrastructure{DeletionPolicy: cmp.Or(si.Spec.DeletionPolicy, v1beta1.SharedDeletionPolicyDelete), RequiredBy: []apisv1.BlueprintBreak{}}
	if v := si.Spec.Properties; v != nil {
		planes, _ := decoded(v.Raw).(map[string]interface{})
		for plane, set := range planes {
			if names, _ := set.(map[string]interface{}); len(names) > 0 {
				if out.Shared.Settings == nil {
					out.Shared.Settings = map[string][]string{}
				}
				out.Shared.Settings[plane] = slices.Sorted(maps.Keys(names))
			}
		}
	}
	all := f.requiring(sc.Namespace)
	for _, b := range all.Broken(sc, "", "") {
		if by := breakOf(all, b); !slices.Contains(out.Shared.RequiredBy, by) {
			out.Shared.RequiredBy = append(out.Shared.RequiredBy, by)
		}
	}
	return out
}
