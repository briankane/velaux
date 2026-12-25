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
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

const (
	// planesPath and requiresPath are what a plane's properties read the planes before it, and the clusters its blueprint
	// requires, by.
	planesPath   = "context.planes."
	requiresPath = "context.requires."
)

func (s *clusterInfraServiceImpl) Graph(ctx context.Context, name string) (*apisv1.FleetGraph, error) {
	if name == "" {
		return s.graphOf(ctx, nil)
	}
	return s.graphOf(ctx, around(func(f *fleet) (*v1beta1.SpokeCluster, error) { return f.find(name) }))
}

// choice is which clusters and shared infrastructure a graph has.
type choice func(sc *v1beta1.SpokeCluster) bool

// around chooses what find has, with what it requires and what requires it.
func around(find func(*fleet) (*v1beta1.SpokeCluster, error)) func(*fleet) (choice, error) {
	return func(f *fleet) (choice, error) {
		sc, err := find(f)
		if err != nil {
			return nil, err
		}
		return func(o *v1beta1.SpokeCluster) bool {
			return o.UID == sc.UID || o.Namespace == sc.Namespace && (requires(o, sc.Name) || requires(sc, o.Name))
		}, nil
	}
}

// graphOf is the graph of what choose has or, where that is nil, of them all.
func (s *clusterInfraServiceImpl) graphOf(ctx context.Context, choose func(*fleet) (choice, error)) (*apisv1.FleetGraph, error) {
	f, clusters, err := s.all(ctx)
	if err != nil {
		return nil, err
	}
	var planes v1beta1.ClusterPlaneRevisionList
	if err := s.KubeClient.List(ctx, &planes); err != nil {
		return nil, clusterInfraError(err)
	}
	for i := range f.spokes {
		if sc := &f.spokes[i]; clusterrequires.IsShared(sc) {
			clusters = append(clusters, f.showShared(sc))
		}
	}
	spokes := f.spokes
	if choose != nil {
		chosen, err := choose(f)
		if err != nil {
			return nil, err
		}
		shown := map[types.NamespacedName]bool{}
		spokes = nil
		for i := range f.spokes {
			if o := &f.spokes[i]; chosen(o) {
				shown[client.ObjectKeyFromObject(o)] = true
				spokes = append(spokes, *o)
			}
		}
		clusters = slices.DeleteFunc(clusters, func(c *apisv1.FleetCluster) bool {
			return !shown[types.NamespacedName{Namespace: c.Metadata.Namespace, Name: c.Metadata.Name}]
		})
	}
	out := &apisv1.FleetGraph{Clusters: clusters, Flows: []apisv1.PlaneFlow{}}
	published := byKey(planes.Items)
	for i := range spokes {
		out.Flows = append(out.Flows, f.flows(&spokes[i], published)...)
	}
	return out, nil
}

// requires is whether sc was matched with the cluster name, by the revision it is on or the one it is to go to.
func requires(sc *v1beta1.SpokeCluster, name string) bool {
	return slices.ContainsFunc(sc.Status.Requirements, func(r v1beta1.SpokeClusterRequirement) bool {
		return slices.ContainsFunc(r.Clusters, func(c v1beta1.SpokeRequiredCluster) bool { return c.Name == name })
	})
}

// flows is what the planes of the revision sc is on read, of each other and of the clusters it requires. The expressions are
// those of the published planes, and the values what the hub last read of the outputs.
func (f *fleet) flows(sc *v1beta1.SpokeCluster, published planeRevisions) []apisv1.PlaneFlow {
	rev := f.revisionOf(sc)
	if rev == nil {
		return nil
	}
	made := map[string]map[string]string{}
	for _, p := range sc.Status.Planes {
		made[p.Name] = p.Outputs
	}
	var out flowList
	for _, p := range rev.Spec.Blueprint.Planes {
		plane := published[types.NamespacedName{Namespace: sc.Namespace, Name: p.Ref.Revision}]
		if plane == nil {
			continue
		}
		to := apisv1.PlaneFlowEnd{Of: sc.Name, Plane: p.Name}
		add := func(from apisv1.PlaneFlowEnd, item apisv1.PlaneFlowItem) { out.add(from, to, item) }
		for _, r := range readsOf(plane.Spec.Plane.Components) {
			if path, ok := strings.CutPrefix(r.path, planesPath); ok {
				// An output's name has no dot in it, so what comes after a second one is not read.
				if parts := strings.Split(path, "."); len(parts) >= 2 {
					add(apisv1.PlaneFlowEnd{Of: sc.Name, Plane: parts[0]}, apisv1.PlaneFlowItem{Read: r.path, Property: r.property, Value: made[parts[0]][parts[1]]})
				}
				continue
			}
			if path, ok := strings.CutPrefix(r.path, requiresPath); ok {
				requiredReads(sc, on(sc), path, r.property, add)
			}
		}
	}
	return out
}

// flowList is flows with one for each pair of planes, which has every item between them once.
type flowList []apisv1.PlaneFlow

func (l *flowList) add(from, to apisv1.PlaneFlowEnd, item apisv1.PlaneFlowItem) {
	i := slices.IndexFunc(*l, func(f apisv1.PlaneFlow) bool { return f.From == from && f.To == to })
	if i < 0 {
		i, *l = len(*l), append(*l, apisv1.PlaneFlow{From: from, To: to})
	}
	if at := &(*l)[i]; !slices.Contains(at.Items, item) {
		at.Items = append(at.Items, item)
	}
}

// wholeRead is how an output is named where a plane reads all that a requirement gave.
func wholeRead(requirement string, use v1beta1.ClusterRequirementUse, plane, output string) string {
	if use == v1beta1.RequireAll {
		requirement += "[*]"
	}
	return strings.Join([]string{requirement, "planes", plane, output}, ".")
}

// requiredReads adds what path, after context.requires, reads of each cluster that revision of sc's blueprint is matched with:
// one output, or every output recorded of them where a requirement or its planes are read whole.
func requiredReads(sc *v1beta1.SpokeCluster, revision, path, property string, add func(apisv1.PlaneFlowEnd, apisv1.PlaneFlowItem)) {
	parts := strings.Split(path, ".")
	i := slices.IndexFunc(sc.Status.Requirements, func(r v1beta1.SpokeClusterRequirement) bool {
		return r.Revision == revision && r.Name == parts[0]
	})
	if i < 0 || len(parts) > 1 && parts[1] != "planes" {
		return
	}
	need := sc.Status.Requirements[i]
	for _, c := range need.Clusters {
		outputs := map[string]map[string]string{}
		for _, p := range c.Planes {
			outputs[p.Name] = p.Outputs
		}
		if len(parts) > 3 {
			add(apisv1.PlaneFlowEnd{Of: c.Name, Plane: parts[2]}, apisv1.PlaneFlowItem{Read: path, Property: property, Value: outputs[parts[2]][parts[3]]})
			continue
		}
		for _, p := range c.Planes {
			if len(parts) == 3 && parts[2] != p.Name {
				continue
			}
			for _, output := range slices.Sorted(maps.Keys(p.Outputs)) {
				add(apisv1.PlaneFlowEnd{Of: c.Name, Plane: p.Name}, apisv1.PlaneFlowItem{Read: wholeRead(need.Name, need.Use, p.Name, output), Property: property, Value: p.Outputs[output]})
			}
		}
	}
}

// read is an expression in a component's properties: the path it reads, and the property it is in, after the component's name
// and, for a trait's, its type.
type read struct{ path, property, component, trait string }

// within is the property as its component, or its trait, has it.
func (r read) within() string {
	at := strings.TrimPrefix(r.property, r.component+".")
	if r.trait != "" {
		at = strings.TrimPrefix(at, r.trait+".")
	}
	return at
}

// readsOf is every expression that a plane's components are set up with on a cluster.
func readsOf(components []common.ApplicationComponent) []read {
	var out []read
	add := func(component, trait string, reads []read) {
		for _, r := range reads {
			r.component, r.trait = component, trait
			out = append(out, r)
		}
	}
	for _, c := range components {
		if c.Properties != nil {
			add(c.Name, "", readsIn(c.Name, forCluster(c, c.Properties.Raw)))
		}
		for _, t := range c.Traits {
			if t.Properties != nil {
				add(c.Name, t.Type, readsIn(c.Name+"."+t.Type, decoded(t.Properties.Raw)))
			}
		}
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

// forCluster is a component's properties without the TenantPlanes in a k8s-objects component. Those go to the hub as they are
// written, and the expressions in them are for the Tenants that get them.
func forCluster(c common.ApplicationComponent, raw []byte) interface{} {
	v := decoded(raw)
	props, _ := v.(map[string]interface{})
	objects, _ := props["objects"].([]interface{})
	if name, _, _ := strings.Cut(c.Type, "@"); name != "k8s-objects" || objects == nil {
		return v
	}
	for i, o := range objects {
		if m, _ := o.(map[string]interface{}); m["kind"] == "TenantPlane" && strings.HasPrefix(fmt.Sprint(m["apiVersion"]), v1alpha1.Group+"/") {
			objects[i] = nil
		}
	}
	return v
}

// readsIn walks a value for its expressions. Of a value only the paths it reads leave here, never the value itself.
func readsIn(at string, v interface{}) []read {
	var out []read
	switch x := v.(type) {
	case map[string]interface{}:
		for _, k := range slices.Sorted(maps.Keys(x)) {
			out = append(out, readsIn(at+"."+k, x[k])...)
		}
	case []interface{}:
		for i, e := range x {
			out = append(out, readsIn(at+"."+strconv.Itoa(i), e)...)
		}
	case string:
		paths, err := kvtenancy.Expressions(x)
		if err != nil {
			return nil
		}
		for _, p := range paths {
			out = append(out, read{path: p, property: at})
		}
	}
	return out
}
