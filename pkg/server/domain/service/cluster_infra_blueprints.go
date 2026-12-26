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
	"encoding/json"
	"slices"
	"strings"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// healthDisconnected is the health of a cluster that does not answer, whatever its planes were last.
const healthDisconnected = string(v1beta1.ConnectionStateDisconnected)

func metaOf(o metav1.Object) apisv1.FleetMeta {
	at := o.GetCreationTimestamp()
	return apisv1.FleetMeta{Name: o.GetName(), Namespace: o.GetNamespace(), CreationTimestamp: &at, Labels: o.GetLabels(), Deleting: o.GetDeletionTimestamp() != nil}
}

// byNameThenNamespace orders by name, then by namespace.
func byNameThenNamespace(a, b apisv1.FleetMeta) int {
	return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Namespace, b.Namespace))
}

func (s *clusterInfraServiceImpl) ListClusterBlueprints(ctx context.Context) (*apisv1.ListClusterBlueprintsResponse, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ListClusterBlueprintsResponse{Blueprints: []*apisv1.ClusterBlueprint{}}
	for _, b := range f.blueprints {
		out.Blueprints = append(out.Blueprints, f.showBlueprint(b))
	}
	slices.SortFunc(out.Blueprints, func(a, b *apisv1.ClusterBlueprint) int { return byNameThenNamespace(a.Metadata, b.Metadata) })
	return out, nil
}

func (s *clusterInfraServiceImpl) DetailClusterBlueprint(ctx context.Context, namespace, name string) (*apisv1.ClusterBlueprint, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	b := f.blueprints[types.NamespacedName{Namespace: namespace, Name: name}]
	if b == nil {
		return nil, bcode.ErrNoSuchClusterBlueprint
	}
	var planes v1beta1.ClusterPlaneRevisionList
	if err := s.KubeClient.List(ctx, &planes); err != nil {
		return nil, clusterInfraError(err)
	}
	published := byKey(planes.Items)
	out := f.showBlueprint(b)
	out.Unpublished.ClusterSpecPublication = blueprintPublication(b, f.versionsOf(namespace, name))
	s.mayChange(ctx, b, &out.Unpublished.ClusterSpecPublication)
	for i := range out.Revisions {
		r := &out.Revisions[i]
		r.Flows = f.blueprintFlows(b, f.revisions[types.NamespacedName{Namespace: namespace, Name: r.Name}], published)
	}
	return out, nil
}

// versionsOf is the published revisions of a blueprint, the newest first.
func (f *fleet) versionsOf(namespace, blueprint string) []*v1beta1.ClusterBlueprintRevision {
	var out []*v1beta1.ClusterBlueprintRevision
	for _, r := range f.revisions {
		if r.Namespace == namespace && isRevisionOf(r, blueprint) {
			out = append(out, r)
		}
	}
	slices.SortFunc(out, func(a, b *v1beta1.ClusterBlueprintRevision) int { return byVersion(b.Spec.Version, a.Spec.Version) })
	return out
}

func (f *fleet) spokesIn(namespace string) []v1beta1.SpokeCluster {
	var out []v1beta1.SpokeCluster
	for i := range f.spokes {
		if f.spokes[i].Namespace == namespace {
			out = append(out, f.spokes[i])
		}
	}
	return out
}

// requiring is what in namespace may require another.
func (f *fleet) requiring(namespace string) clusterrequires.Fleet {
	out := clusterrequires.Fleet{Clusters: f.spokesIn(namespace)}
	for i := range f.pools {
		if f.pools[i].Namespace == namespace {
			out.Pools = append(out.Pools, f.pools[i])
		}
	}
	return out
}

// breakOf is b with the blueprint that whoever has the requirement follows, where that is known.
func breakOf(all clusterrequires.Fleet, b clusterrequires.Break) apisv1.BlueprintBreak {
	out := apisv1.BlueprintBreak{Cluster: b.By, Version: b.Version}
	var ref *v1beta1.BlueprintReference
	// The space tells a pool from a cluster of the same name.
	if name, isPool := strings.CutPrefix(b.By, "pool "); isPool {
		out.Cluster, out.Kind = name, clusterPoolKind
		if i := slices.IndexFunc(all.Pools, func(p v1beta1.ClusterPool) bool { return p.Name == name }); i >= 0 {
			ref = all.Pools[i].Spec.Template.Spec.BlueprintRef
		}
	} else if by, err := oneNamed(all.Clusters, b.By); err == nil {
		out.Kind, ref = clusterrequires.KindOf(by), by.Spec.BlueprintRef
	}
	if ref != nil {
		out.Blueprint = ref.Name
	}
	return out
}

func follows(sc *v1beta1.SpokeCluster, blueprint string) bool {
	return sc.Spec.BlueprintRef != nil && sc.Spec.BlueprintRef.Name == blueprint
}

func (f *fleet) showBlueprint(b *v1beta1.ClusterBlueprint) *apisv1.ClusterBlueprint {
	near := f.spokesIn(b.Namespace)
	all := f.requiring(b.Namespace)
	versions := f.versionsOf(b.Namespace, b.Name)
	out := &apisv1.ClusterBlueprint{Metadata: metaOf(b), Latest: b.Status.LatestRevision, Rollout: f.rollingOut(b),
		Revisions: make([]apisv1.ClusterBlueprintRevision, len(versions)), Clusters: []apisv1.BlueprintCluster{}}
	settings := settingNumbers{}
	// The oldest is numbered first, so its settings are 1 and the numbers go up from there.
	for i, r := range slices.Backward(versions) {
		out.Revisions[i] = apisv1.ClusterBlueprintRevision{
			Name: r.Name, Version: r.Spec.Version, Created: r.CreationTimestamp, Spec: settings.show(r.Spec.Blueprint),
			Breaks: breaks(all, b.Name, r.Name),
		}
	}
	out.Unpublished.Spec = settings.show(b.Spec)
	for i := range near {
		sc := &near[i]
		if !follows(sc, b.Name) {
			continue
		}
		c := apisv1.BlueprintCluster{Name: sc.Name, Kind: clusterrequires.KindOf(sc), Pinned: sc.Spec.BlueprintRef.Revision != "", Health: clusterHealth(sc)}
		if at := on(sc); clusterrequires.VersionOf(b.Name, at) != "" {
			c.Revision = at
		}
		out.Clusters = append(out.Clusters, c)
	}
	for _, by := range f.requiredBy(b) {
		for _, q := range by.Spec.Blueprint.Requires {
			row := apisv1.BlueprintRequiredBy{Blueprint: blueprintOf(by), Version: q.Version}
			if q.Blueprint != b.Name || slices.ContainsFunc(out.RequiredBy, func(o apisv1.BlueprintRequiredBy) bool {
				return o.Blueprint == row.Blueprint && o.Version == row.Version
			}) {
				continue
			}
			for i := range near {
				if follows(&near[i], row.Blueprint) && reliesOn(&near[i], b.Name) {
					row.Clusters++
				}
			}
			out.RequiredBy = append(out.RequiredBy, row)
		}
	}
	return out
}

func clusterHealth(sc *v1beta1.SpokeCluster) string {
	switch h := sc.Status.Health; {
	case sc.Status.Connection == v1beta1.ConnectionStateDisconnected:
		return healthDisconnected
	case h != nil:
		return h.Status
	}
	return ""
}

// reliesOn is whether sc was matched, for the revision it is on, with a cluster of blueprint.
func reliesOn(sc *v1beta1.SpokeCluster, blueprint string) bool {
	return slices.ContainsFunc(sc.Status.Requirements, func(r v1beta1.SpokeClusterRequirement) bool {
		return r.Revision == on(sc) && r.Blueprint == blueprint && len(r.Clusters) > 0
	})
}

// blueprintOf is the blueprint that r is a version of, by its name.
func blueprintOf(r *v1beta1.ClusterBlueprintRevision) string {
	return strings.TrimSuffix(r.Name, kvtenancy.RevisionName("", r.Spec.Version))
}

// rollingOut is the rollout that is moving the clusters of b now: the last made, where there are several.
func (f *fleet) rollingOut(b *v1beta1.ClusterBlueprint) string {
	var last *v1beta1.ClusterRollout
	for _, r := range f.rollouts {
		if t := r.Spec.TargetBlueprint; t == nil || t.Name != b.Name || r.Namespace != b.Namespace || r.Over() || r.DeletionTimestamp != nil {
			continue
		}
		if last == nil || cmp.Or(r.CreationTimestamp.Compare(last.CreationTimestamp.Time), strings.Compare(r.Name, last.Name)) > 0 {
			last = r
		}
	}
	if last == nil {
		return ""
	}
	return last.Name
}

// newestOf is the newest revision of each blueprint in namespace, by the blueprint's name.
func (f *fleet) newestOf(namespace string) []*v1beta1.ClusterBlueprintRevision {
	var out []*v1beta1.ClusterBlueprintRevision
	for _, b := range f.blueprints {
		if b.Namespace != namespace {
			continue
		}
		if all := f.versionsOf(namespace, b.Name); len(all) > 0 {
			out = append(out, all[0])
		}
	}
	slices.SortFunc(out, func(a, b *v1beta1.ClusterBlueprintRevision) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// requiredBy is the newest version of each blueprint, where that requires b.
func (f *fleet) requiredBy(b *v1beta1.ClusterBlueprint) []*v1beta1.ClusterBlueprintRevision {
	return slices.DeleteFunc(f.newestOf(b.Namespace), func(r *v1beta1.ClusterBlueprintRevision) bool {
		return !slices.ContainsFunc(r.Spec.Blueprint.Requires, func(q v1beta1.ClusterBlueprintRequirement) bool { return q.Blueprint == b.Name })
	})
}

// breaks are the clusters that a rollout of revision to every cluster of blueprint would leave without what they require. The
// clusters it would move are those that KubeVela's webhook counts: one that is pinned, or to be on revision already, is not.
func breaks(all clusterrequires.Fleet, blueprint, revision string) []apisv1.BlueprintBreak {
	var out []apisv1.BlueprintBreak
	for i := range all.Clusters {
		sc := &all.Clusters[i]
		if !follows(sc, blueprint) || sc.Spec.BlueprintRef.Revision != "" || sc.DeletionTimestamp != nil || sc.Assigned() == revision {
			continue
		}
		for _, broken := range all.Broken(sc, blueprint, revision) {
			if b := breakOf(all, broken); !slices.Contains(out, b) {
				out = append(out, b)
			}
		}
	}
	return out
}

// settingNumbers is what each value of each plane has been set to in the versions of a blueprint, in the order they were seen.
// What is shown of a value is its place in that, which tells one from another and nothing more.
type settingNumbers map[[2]string][]string

func (n settingNumbers) show(b v1beta1.ClusterBlueprintSpec) apisv1.ClusterBlueprintSpec {
	out := apisv1.ClusterBlueprintSpec{Description: b.Description, Requires: b.Requires, Planes: []apisv1.ClusterBlueprintPlane{}}
	for _, p := range b.Planes {
		out.Planes = append(out.Planes, apisv1.ClusterBlueprintPlane{
			FleetBlueprintPlane: apisv1.FleetBlueprintPlane{Name: p.Name, Ref: p.Ref, DependsOn: p.DependsOn}, Settings: n.of(p.Name, p.Properties)})
	}
	return out
}

func (n settingNumbers) of(plane string, values *runtime.RawExtension) map[string]int {
	if values == nil {
		return nil
	}
	set, _ := decoded(values.Raw).(map[string]interface{})
	out := make(map[string]int, len(set))
	for name, v := range set {
		// Marshalled again, it has the keys in one order, however it was written.
		raw, err := json.Marshal(v)
		if err != nil {
			continue
		}
		at := [2]string{plane, name}
		i := slices.Index(n[at], string(raw))
		if i < 0 {
			i = len(n[at])
			n[at] = append(n[at], string(raw))
		}
		out[name] = i + 1
	}
	return out
}

// blueprintFlows is what the planes of r, a version of b, read of the blueprints it requires, and then what the newest version
// of each blueprint that requires b reads of r.
func (f *fleet) blueprintFlows(b *v1beta1.ClusterBlueprint, r *v1beta1.ClusterBlueprintRevision, published planeRevisions) []apisv1.PlaneFlow {
	out := published.readsAcross(b.Name, r, func(q v1beta1.ClusterBlueprintRequirement) *v1beta1.ClusterBlueprintRevision {
		for _, v := range f.versionsOf(b.Namespace, q.Blueprint) {
			if clusterrequires.InRange(q.Blueprint, v.Name, q.Version) {
				return v
			}
		}
		return nil
	})
	for _, by := range f.requiredBy(b) {
		name := blueprintOf(by)
		if name == b.Name {
			continue
		}
		for _, flow := range published.readsAcross(name, by, func(v1beta1.ClusterBlueprintRequirement) *v1beta1.ClusterBlueprintRevision { return r }) {
			if flow.From.Of == b.Name {
				out = append(out, flow)
			}
		}
	}
	return out
}

// planeRevisions is every published version of a plane, by namespace and name.
type planeRevisions map[types.NamespacedName]*v1beta1.ClusterPlaneRevision

// readsAcross is what the planes of r, a version of blueprint of, read of the blueprints it requires. given is the version of a
// required one whose outputs stand for all of them, where a plane reads the requirement whole.
func (published planeRevisions) readsAcross(of string, r *v1beta1.ClusterBlueprintRevision, given func(v1beta1.ClusterBlueprintRequirement) *v1beta1.ClusterBlueprintRevision) []apisv1.PlaneFlow {
	var out flowList
	for _, p := range r.Spec.Blueprint.Planes {
		plane := published[types.NamespacedName{Namespace: r.Namespace, Name: p.Ref.Revision}]
		if plane == nil {
			continue
		}
		to := apisv1.PlaneFlowEnd{Of: of, Plane: p.Name}
		for _, read := range readsOf(plane.Spec.Plane.Components) {
			path, ok := strings.CutPrefix(read.path, requiresPath)
			if !ok {
				continue
			}
			parts := strings.Split(path, ".")
			i := slices.IndexFunc(r.Spec.Blueprint.Requires, func(q v1beta1.ClusterBlueprintRequirement) bool { return q.Name == parts[0] })
			if i < 0 || len(parts) > 1 && parts[1] != "planes" {
				continue
			}
			q := r.Spec.Blueprint.Requires[i]
			if len(parts) > 3 {
				out.add(apisv1.PlaneFlowEnd{Of: q.Blueprint, Plane: parts[2]}, to, apisv1.PlaneFlowItem{Read: path, Property: read.property})
				continue
			}
			from := given(q)
			if from == nil {
				continue
			}
			for _, o := range from.Spec.Blueprint.Planes {
				gives := published[types.NamespacedName{Namespace: from.Namespace, Name: o.Ref.Revision}]
				if gives == nil || len(parts) == 3 && parts[2] != o.Name {
					continue
				}
				for _, output := range gives.Spec.Plane.Outputs {
					out.add(apisv1.PlaneFlowEnd{Of: q.Blueprint, Plane: o.Name}, to, apisv1.PlaneFlowItem{Read: wholeRead(q.Name, q.Use, o.Name, output.Name), Property: read.property})
				}
			}
		}
	}
	return out
}

func (s *clusterInfraServiceImpl) ListClusterPlanes(ctx context.Context) (*apisv1.ListClusterPlanesResponse, error) {
	return s.planes(ctx, func(v1beta1.ClusterPlane) bool { return true })
}

func (s *clusterInfraServiceImpl) DetailClusterPlane(ctx context.Context, namespace, name string) (*apisv1.ClusterPlane, error) {
	got, err := s.planes(ctx, func(p v1beta1.ClusterPlane) bool { return p.Namespace == namespace && p.Name == name })
	if err != nil {
		return nil, err
	}
	if len(got.Planes) == 0 {
		return nil, bcode.ErrNoSuchClusterPlane
	}
	plane := &v1beta1.ClusterPlane{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name}}
	s.mayChange(ctx, plane, &got.Planes[0].Unpublished.ClusterSpecPublication)
	return got.Planes[0], nil
}

func (s *clusterInfraServiceImpl) planes(ctx context.Context, want func(v1beta1.ClusterPlane) bool) (*apisv1.ListClusterPlanesResponse, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	var planes v1beta1.ClusterPlaneList
	if err := s.KubeClient.List(ctx, &planes); err != nil {
		return nil, clusterInfraError(err)
	}
	var revisions v1beta1.ClusterPlaneRevisionList
	if err := s.KubeClient.List(ctx, &revisions); err != nil {
		return nil, clusterInfraError(err)
	}
	out := &apisv1.ListClusterPlanesResponse{Planes: []*apisv1.ClusterPlane{}}
	for i := range planes.Items {
		if want(planes.Items[i]) {
			out.Planes = append(out.Planes, f.showPlane(&planes.Items[i], revisions.Items))
		}
	}
	slices.SortFunc(out.Planes, func(a, b *apisv1.ClusterPlane) int { return byNameThenNamespace(a.Metadata, b.Metadata) })
	return out, nil
}

func (f *fleet) showPlane(p *v1beta1.ClusterPlane, revisions []v1beta1.ClusterPlaneRevision) *apisv1.ClusterPlane {
	out := &apisv1.ClusterPlane{Metadata: metaOf(p), Latest: p.Status.LatestRevision, Revisions: []apisv1.ClusterPlaneRevision{},
		UsedBy: []apisv1.PlaneUse{}, Clusters: []apisv1.PlaneCluster{}}
	own := map[string]bool{}
	var newest *v1beta1.ClusterPlaneRevision
	for i, r := range revisions {
		if r.Namespace != p.Namespace || r.Name != kvtenancy.RevisionName(p.Name, r.Spec.Version) {
			continue
		}
		own[r.Name] = true
		out.Revisions = append(out.Revisions, apisv1.ClusterPlaneRevision{Name: r.Name, Version: r.Spec.Version, Created: r.CreationTimestamp, Spec: f.showPlaneSpec(p.Name, r.Spec.Plane)})
		if newest == nil || byVersion(r.Spec.Version, newest.Spec.Version) > 0 {
			newest = &revisions[i]
		}
	}
	out.Unpublished = apisv1.UnpublishedClusterPlane{ClusterSpecPublication: planePublication(p, newest, own), Spec: f.showPlaneSpec(p.Name, p.Spec)}
	slices.SortFunc(out.Revisions, func(a, b apisv1.ClusterPlaneRevision) int { return byVersion(b.Version, a.Version) })

	for _, newest := range f.newestOf(p.Namespace) {
		blueprint := blueprintOf(newest)
		for _, r := range f.versionsOf(p.Namespace, blueprint) {
			for _, x := range r.Spec.Blueprint.Planes {
				if use := (apisv1.PlaneUse{Blueprint: blueprint, Revision: r.Name, Newest: r == newest, Plane: x.Ref.Revision}); x.Ref.Name == p.Name && !slices.Contains(out.UsedBy, use) {
					out.UsedBy = append(out.UsedBy, use)
				}
			}
		}
	}
	for _, sc := range f.spokesIn(p.Namespace) {
		for _, x := range sc.Status.Planes {
			if at := (apisv1.PlaneCluster{Name: sc.Name, Kind: clusterrequires.KindOf(&sc), Revision: x.Revision}); own[x.Revision] && !slices.Contains(out.Clusters, at) {
				out.Clusters = append(out.Clusters, at)
			}
		}
	}
	return out
}

// showPlaneSpec is a plane without what its parts are given, which can be a password.
func (f *fleet) showPlaneSpec(name string, plane v1beta1.ClusterPlaneSpec) apisv1.ClusterPlaneSpec {
	spec := apisv1.ClusterPlaneSpec{Description: plane.Description, Namespace: plane.Namespace, Components: []apisv1.ClusterPlaneComponent{},
		Workflow: writtenWorkflow(plane), Reads: f.planeReads(&v1beta1.SpokeCluster{}, name, plane, nil)}
	for _, c := range plane.Components {
		shown := apisv1.ClusterPlaneComponent{PlaneComponent: apisv1.PlaneComponent{Name: c.Name, Type: unpinned(c.Type), DependsOn: c.DependsOn}}
		for _, t := range c.Traits {
			shown.Traits = append(shown.Traits, unpinned(t.Type))
		}
		spec.Components = append(spec.Components, shown)
	}
	for _, x := range plane.Policies {
		spec.Policies = append(spec.Policies, apisv1.PlanePolicy{Name: x.Name, Type: x.Type})
	}
	for _, o := range plane.Outputs {
		spec.Outputs = append(spec.Outputs, apisv1.ClusterPlaneOutput{Name: o.Name, Component: o.ValueFrom.Component})
	}
	for _, x := range plane.Sources {
		spec.Sources = append(spec.Sources, apisv1.PlaneSource{Name: x.Name, Type: unpinned(x.Type), AutoUpdate: x.AutoUpdate})
	}
	for _, x := range plane.Triggers {
		spec.Triggers = append(spec.Triggers, apisv1.PlaneTrigger{Name: x.Name, Type: string(x.Source.Type), Template: x.Operation.Template, ServiceAccount: x.Operation.ServiceAccountName})
	}
	params, _ := planeParameters(plane.Parameter)
	for _, x := range params {
		spec.Parameters = append(spec.Parameters, x.ClusterPlaneParameter)
	}
	return spec
}
