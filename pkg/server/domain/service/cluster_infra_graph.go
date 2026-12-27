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
	"slices"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

func (s *clusterInfraServiceImpl) Graph(ctx context.Context, name string) (*apisv1.FleetGraph, error) {
	if name == "" {
		return s.graphOf(ctx, nil)
	}
	return s.graphOf(ctx, around(func(f *fleet) (*v1beta1.SpokeCluster, error) { return f.find(name) }))
}

// choice is which clusters and shared infrastructure a graph has.
type choice func(sc *v1beta1.SpokeCluster) bool

// around chooses what find has, with what it uses and what uses it.
func around(find func(*fleet) (*v1beta1.SpokeCluster, error)) func(*fleet) (choice, error) {
	return func(f *fleet) (choice, error) {
		sc, err := find(f)
		if err != nil {
			return nil, err
		}
		return func(o *v1beta1.SpokeCluster) bool {
			return kvfleet.Near(sc, o)
		}, nil
	}
}

// graphOf is the graph of what choose has or, where that is nil, of them all.
func (s *clusterInfraServiceImpl) graphOf(ctx context.Context, choose func(*fleet) (choice, error)) (*apisv1.FleetGraph, error) {
	f, clusters, err := s.all(ctx)
	if err != nil {
		return nil, err
	}
	for i := range f.Spokes {
		if sc := &f.Spokes[i]; clusterrequires.IsShared(sc) {
			clusters = append(clusters, f.showShared(sc))
		}
	}
	spokes := f.Spokes
	if choose != nil {
		chosen, err := choose(f)
		if err != nil {
			return nil, err
		}
		shown := map[types.NamespacedName]bool{}
		spokes = nil
		for i := range f.Spokes {
			if o := &f.Spokes[i]; chosen(o) {
				shown[client.ObjectKeyFromObject(o)] = true
				spokes = append(spokes, *o)
			}
		}
		clusters = slices.DeleteFunc(clusters, func(c *apisv1.FleetCluster) bool {
			return !shown[types.NamespacedName{Namespace: c.Metadata.Namespace, Name: c.Metadata.Name}]
		})
	}
	out := &apisv1.FleetGraph{Clusters: clusters, Flows: []apisv1.PlaneFlow{}}
	for i := range spokes {
		out.Flows = append(out.Flows, flowsOf(f.Flows(&spokes[i]))...)
	}
	return out, nil
}

func flowsOf(all []kvfleet.PlaneFlow) []apisv1.PlaneFlow {
	var out []apisv1.PlaneFlow
	for _, flow := range all {
		shown := apisv1.PlaneFlow{From: apisv1.PlaneFlowEnd(flow.From), To: apisv1.PlaneFlowEnd(flow.To)}
		for _, item := range flow.Items {
			shown.Items = append(shown.Items, apisv1.PlaneFlowItem(item))
		}
		out = append(out, shown)
	}
	return out
}

func decoded(raw []byte) interface{} {
	var v interface{}
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	return v
}
