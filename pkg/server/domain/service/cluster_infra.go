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
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	prismclusterv1alpha1 "github.com/kubevela/prism/pkg/apis/cluster/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/oam/clusterplane"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"
	"github.com/oam-dev/kubevela/pkg/oam/planeneeds"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// ClusterInfraService is the clusters joined to the hub and the blueprints that set them up. It reads and writes as the
// person asking, so Kubernetes decides what each may see and change.
type ClusterInfraService interface {
	ListClusters(ctx context.Context) (*apisv1.ListFleetClustersResponse, error)
	DetailCluster(ctx context.Context, name string) (*apisv1.FleetCluster, error)
	// Graph is every cluster and what passes between them, or with a name that one and those it requires or that require it.
	Graph(ctx context.Context, name string) (*apisv1.FleetGraph, error)
	ListClusterResources(ctx context.Context, name string) (*apisv1.ListPlaneResourcesResponse, error)
	// ClusterResource is an object that a plane made in a cluster, or that was made for one. It refuses anything else.
	ClusterResource(ctx context.Context, name string, ref apisv1.PlaneResourceRef) (*apisv1.PlaneResourceDetail, error)
	// ListClusterApplications is the applications with anything on a cluster.
	ListClusterApplications(ctx context.Context, name string) (*apisv1.ListClusterApplicationsResponse, error)
	// ClusterPlaneDetail is a plane on a cluster, with its workflow.
	ClusterPlaneDetail(ctx context.Context, name, plane string) (*apisv1.PlaneDetail, error)
	// ActOnClusterPlane does act to the workflow that sets a plane up on a cluster.
	ActOnClusterPlane(ctx context.Context, name, plane string, act apisv1.PlaneWorkflowAct) error
	// ClusterHistory is what the rollouts that are kept did to a cluster.
	ClusterHistory(ctx context.Context, name string) (*apisv1.ClusterHistory, error)
	// ClusterYAML is the SpokeCluster with its settings hidden.
	ClusterYAML(ctx context.Context, name string) (*apisv1.ClusterInfraYAML, error)

	// ListSharedInfrastructure is the infrastructure that clusters share, each with what a cluster has where it applies.
	ListSharedInfrastructure(ctx context.Context) (*apisv1.ListSharedInfrastructureResponse, error)
	DetailSharedInfrastructure(ctx context.Context, namespace, name string) (*apisv1.FleetCluster, error)
	SharedInfrastructureGraph(ctx context.Context, namespace, name string) (*apisv1.FleetGraph, error)
	ListSharedInfrastructureResources(ctx context.Context, namespace, name string) (*apisv1.ListPlaneResourcesResponse, error)
	SharedInfrastructureResource(ctx context.Context, namespace, name string, ref apisv1.PlaneResourceRef) (*apisv1.PlaneResourceDetail, error)
	SharedInfrastructurePlane(ctx context.Context, namespace, name, plane string) (*apisv1.PlaneDetail, error)
	ActOnSharedInfrastructurePlane(ctx context.Context, namespace, name, plane string, act apisv1.PlaneWorkflowAct) error
	SharedInfrastructureYAML(ctx context.Context, namespace, name string) (*apisv1.ClusterInfraYAML, error)

	// ListBlueprintChoices is the blueprints a cluster can follow.
	ListBlueprintChoices(ctx context.Context, name string) (*apisv1.ListBlueprintChoicesResponse, error)
	// SetBlueprint has a cluster follow ref, or no blueprint, which takes everything its blueprint set up out of it.
	SetBlueprint(ctx context.Context, name string, ref *v1beta1.BlueprintReference) error
	// DeleteProvisionedCluster deletes a cluster that its blueprint made and that is in no pool.
	DeleteProvisionedCluster(ctx context.Context, name string) error

	// ListClusterBlueprints is every blueprint, without what its planes read of others.
	ListClusterBlueprints(ctx context.Context) (*apisv1.ListClusterBlueprintsResponse, error)
	DetailClusterBlueprint(ctx context.Context, namespace, name string) (*apisv1.ClusterBlueprint, error)
	ListClusterPlanes(ctx context.Context) (*apisv1.ListClusterPlanesResponse, error)
	DetailClusterPlane(ctx context.Context, namespace, name string) (*apisv1.ClusterPlane, error)
	// ClusterSpec is a plane or a blueprint with every value, for whoever may change it.
	ClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string) (*apisv1.ClusterSpecToEdit, error)
	// CreateClusterSpec makes a plane or a blueprint with no version. No cluster has it.
	CreateClusterSpec(ctx context.Context, of ClusterSpecKind, request apisv1.CreateClusterSpecRequest) (*apisv1.ClusterInfraRef, error)
	// EditClusterSpec changes what the next version is to be. The versions that are published stay as they are.
	EditClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string, request apisv1.EditClusterSpecRequest) (*apisv1.ClusterSpecVersion, error)
	// PublishClusterSpec asks KubeVela for a version of what is written. KubeVela may not have made it yet.
	PublishClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string, request apisv1.PublishClusterSpecRequest) (*apisv1.ClusterSpecVersion, error)
	// DiscardClusterSpec puts back what the newest version was written as.
	DiscardClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name, version string) (*apisv1.ClusterSpecVersion, error)
	ListClusterPools(ctx context.Context) (*apisv1.ListClusterPoolsResponse, error)
	DetailClusterPool(ctx context.Context, namespace, name string) (*apisv1.ClusterPool, error)
	// ClusterPoolGraph is the clusters of a pool and those they require.
	ClusterPoolGraph(ctx context.Context, namespace, name string) (*apisv1.FleetGraph, error)
	ClusterPoolYAML(ctx context.Context, namespace, name string) (*apisv1.ClusterInfraYAML, error)

	// ClusterSetup is a pool or shared infrastructure with every value, for whoever may change it.
	ClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string) (*apisv1.ClusterSetupToEdit, error)
	CreateClusterSetup(ctx context.Context, of ClusterSetupKind, request apisv1.CreateClusterSetupRequest) (*apisv1.ClusterInfraRef, error)
	// EditClusterSetup is applied at once. A change that can delete a pool's clusters takes the right to delete them.
	EditClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string, request apisv1.EditClusterSetupRequest) (*apisv1.ClusterSpecVersion, error)
	// DeleteClusterSetup deletes a pool with its clusters, or shared infrastructure that nothing requires.
	DeleteClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string) error
	// ListClusterCredentialProviders is what a pool can have KubeVela sign in to its clusters by. It is empty for somebody who may
	// not see where they are registered.
	ListClusterCredentialProviders(ctx context.Context) (*apisv1.ListClusterCredentialProvidersResponse, error)

	ListClusterRollouts(ctx context.Context) (*apisv1.ListClusterRolloutsResponse, error)
	// DetailClusterRollout is one rollout, with those that its steps started.
	DetailClusterRollout(ctx context.Context, namespace, name string) (*apisv1.ClusterRollout, error)
	// PreviewClusterRollout is what a rollout to request would do now.
	PreviewClusterRollout(ctx context.Context, request apisv1.PreviewClusterRolloutRequest) (*apisv1.ClusterRolloutPreview, error)
	StartClusterRollout(ctx context.Context, request apisv1.StartClusterRolloutRequest) (*apisv1.ClusterInfraRef, error)
	// ActOnClusterRollout does act to a rollout. KubeVela may not have done it yet.
	ActOnClusterRollout(ctx context.Context, namespace, name string, act apisv1.ClusterRolloutAct, step string) error

	ListClusterRolloutStrategies(ctx context.Context) (*apisv1.ListClusterRolloutStrategiesResponse, error)
	DetailClusterRolloutStrategy(ctx context.Context, namespace, name string) (*apisv1.ClusterRolloutStrategy, error)
	// ClusterRolloutStrategySteps is the steps with what each is given, for whoever may change them.
	ClusterRolloutStrategySteps(ctx context.Context, namespace, name string) (*apisv1.ClusterRolloutStrategySteps, error)
	CreateClusterRolloutStrategy(ctx context.Context, request apisv1.CreateClusterRolloutStrategyRequest) (*apisv1.ClusterInfraRef, error)
	UpdateClusterRolloutStrategy(ctx context.Context, namespace, name string, request apisv1.UpdateClusterRolloutStrategyRequest) (*apisv1.ClusterRolloutStrategyVersion, error)
	// DeleteClusterRolloutStrategy refuses while a rollout that has not started is to take its steps from it.
	DeleteClusterRolloutStrategy(ctx context.Context, namespace, name string) error
	// ListClusterRolloutStepTypes is the step types that a rollout can run.
	ListClusterRolloutStepTypes(ctx context.Context) (*apisv1.ListDefinitionResponse, error)
}

type clusterInfraServiceImpl struct {
	KubeClient        client.Client       `inject:"kubeClient"`
	Store             datastore.DataStore `inject:"datastore"`
	RBACService       RBACService         `inject:""`
	ProjectService    ProjectService      `inject:""`
	DefinitionService DefinitionService   `inject:""`
}

// NewClusterInfraService is the service for clusters and their blueprints.
func NewClusterInfraService() ClusterInfraService {
	return &clusterInfraServiceImpl{}
}

// fleet is the SpokeClusters the person may see and what was published for them, as this service shows it.
type fleet struct{ *kvfleet.Fleet }

func (s *clusterInfraServiceImpl) fleet(ctx context.Context) (*fleet, error) {
	f, err := kvfleet.Load(ctx, s.KubeClient, "")
	if err != nil {
		return nil, clusterInfraError(err)
	}
	return &fleet{f}, nil
}

func (f *fleet) revisionOf(sc *v1beta1.SpokeCluster) *v1beta1.ClusterBlueprintRevision {
	return f.Revisions[types.NamespacedName{Namespace: sc.Namespace, Name: kvfleet.On(sc)}]
}

// withoutRuns is planes without how each is deployed, which its own page has, and without what each was given, which can be a
// password.
func withoutRuns(planes []v1beta1.SpokeClusterPlane) []v1beta1.SpokeClusterPlane {
	out := slices.Clone(planes)
	for i := range out {
		out[i].Run, out[i].Given = nil, nil
	}
	return out
}

// kindOf is what sc is where that is not a cluster.
func kindOf(sc *v1beta1.SpokeCluster) string {
	if clusterrequires.IsShared(sc) {
		return v1beta1.SharedInfrastructureKind
	}
	return ""
}

// showSpec is spec without how to sign in to the cluster, and with only the names of what it sets.
func showSpec(spec v1beta1.SpokeClusterSpec) apisv1.FleetClusterSpec {
	out := apisv1.FleetClusterSpec{Mode: spec.Mode, BlueprintRef: spec.BlueprintRef, Shared: spec.Shared, Properties: propertyNames(spec.Properties)}
	if spec.Provision != nil {
		out.DeletionPolicy = spec.Provision.DeletionPolicy
	}
	return out
}

// propertyNames is the names of what properties sets on each plane that it sets anything on.
func propertyNames(properties *runtime.RawExtension) map[string][]string {
	if properties == nil {
		return nil
	}
	out := map[string][]string{}
	planes, _ := decoded(properties.Raw).(map[string]interface{})
	for plane, set := range planes {
		if names, _ := set.(map[string]interface{}); len(names) > 0 {
			out[plane] = slices.Sorted(maps.Keys(names))
		}
	}
	return out
}

// showPublished is a published blueprint without the values it sets.
func (f *fleet) showPublished(rev *v1beta1.ClusterBlueprintRevision) *apisv1.FleetBlueprint {
	b := rev.Spec.Blueprint
	out := &apisv1.FleetBlueprint{Description: b.Description, Requires: b.Requires, Planes: []apisv1.FleetBlueprintPlane{}, Kubernetes: f.kubernetes(rev.Namespace, b)}
	for _, p := range b.Planes {
		out.Planes = append(out.Planes, f.showBlueprintPlane(rev.Namespace, p))
	}
	return out
}

func (f *fleet) showBlueprintPlane(namespace string, p v1beta1.ClusterBlueprintPlane) apisv1.FleetBlueprintPlane {
	out := apisv1.FleetBlueprintPlane{Name: p.Name, Ref: p.Ref, DependsOn: p.DependsOn}
	if r := f.planeAt(namespace, p.Ref); r != nil {
		out.Stage = r.Spec.Plane.StageOf()
	}
	return out
}

// planeAt is the version that ref names or, where it names none, the newest.
func (f *fleet) planeAt(namespace string, ref v1beta1.BlueprintReference) *v1beta1.ClusterPlaneRevision {
	if ref.Revision != "" {
		return f.Planes[types.NamespacedName{Namespace: namespace, Name: ref.Revision}]
	}
	var newest *v1beta1.ClusterPlaneRevision
	for _, r := range f.Planes {
		if r.Namespace == namespace && r.Name == kvtenancy.RevisionName(ref.Name, r.Spec.Version) && (newest == nil || kvfleet.CompareVersions(r.Spec.Version, newest.Spec.Version) > 0) {
			newest = r
		}
	}
	return newest
}

// kubernetes is the lowest version of it that will do for b and its Deploy planes, or "".
func (f *fleet) kubernetes(namespace string, b v1beta1.ClusterBlueprintSpec) string {
	needs, _ := clusterplane.NeedsKubernetes(b, func(p v1beta1.ClusterBlueprintPlane) (*v1beta1.ClusterPlaneRevision, error) {
		if r := f.planeAt(namespace, p.Ref); r != nil {
			return r, nil
		}
		return nil, bcode.ErrNoSuchClusterPlane
	})
	return needs.Needs
}

// show is a cluster as the screens have it. What it leaves out of the SpokeCluster is left out on purpose: spec.credential,
// where its API server is, and annotations.
func (f *fleet) show(sc *v1beta1.SpokeCluster, alias string) *apisv1.FleetCluster {
	st := sc.Status
	out := &apisv1.FleetCluster{
		Kind:     kindOf(sc),
		Metadata: apisv1.FleetMeta{Name: sc.Name, Namespace: sc.Namespace, CreationTimestamp: &sc.CreationTimestamp, Labels: sc.Labels, Deleting: sc.DeletionTimestamp != nil},
		Spec:     showSpec(sc.Spec),
		Status: apisv1.FleetClusterStatus{
			Connection: st.Connection, Conditions: st.Conditions, LastProbeTime: st.LastProbeTime, Cloud: st.Cloud,
			AssignedBlueprint: st.AssignedBlueprint, DispatchedRevision: st.DispatchedRevision, Health: st.Health,
			Planes: withoutRuns(st.Planes), Rollout: st.Rollout, Requirements: st.Requirements, Triggers: st.Triggers,
			Shared: st.Shared, NeedsReplacement: st.NeedsReplacement,
		},
		Alias: alias,
	}
	if i := st.ClusterInfo; i != nil {
		out.Status.ClusterInfo = &apisv1.FleetClusterInfo{KubernetesVersion: i.KubernetesVersion, Platform: i.Platform, Region: i.Region, Nodes: i.Nodes}
	}
	// The pool's label could be put on anything, so its owner reference is what counts.
	if by := metav1.GetControllerOf(sc); by != nil && by.Kind == clusterPoolKind {
		if gv, err := schema.ParseGroupVersion(by.APIVersion); err == nil && gv.Group == v1beta1.Group {
			out.Pool = &apisv1.FleetPool{Name: by.Name, Namespace: sc.Namespace}
		}
	}
	if rev := f.revisionOf(sc); rev != nil {
		out.Blueprint = f.showPublished(rev)
	}
	if ref := sc.Spec.BlueprintRef; ref != nil {
		if b := f.Blueprints[types.NamespacedName{Namespace: sc.Namespace, Name: ref.Name}]; b != nil {
			out.Newest = b.Status.LatestRevision
		}
	}
	if st.Rollout != nil {
		r := f.Rollouts[st.Rollout.UID]
		out.Rolling = r != nil && !r.Over()
	}
	return out
}

// joined is every cluster joined to the hub, whatever joined it. They are Secrets, which the person need not be able to
// read, so VelaUX lists them, as it does for the clusters of the rest of its screens.
func (s *clusterInfraServiceImpl) joined(ctx context.Context) ([]*apisv1.FleetCluster, error) {
	list, err := prismclusterv1alpha1.NewClusterClient(s.KubeClient).List(utils.AsVelaUXAdmin(ctx))
	if err != nil {
		return nil, fmt.Errorf("listing the clusters joined to the hub: %w", err)
	}
	stored, err := s.Store.List(ctx, &model.Cluster{}, nil)
	if err != nil {
		return nil, err
	}
	aliases := map[string]string{}
	for _, e := range stored {
		if c, ok := e.(*model.Cluster); ok {
			aliases[c.Name] = c.Alias
		}
	}
	out := make([]*apisv1.FleetCluster, 0, len(list.Items))
	for i := range list.Items {
		c := &list.Items[i]
		one := &apisv1.FleetCluster{Metadata: apisv1.FleetMeta{Name: c.Name}, Alias: cmp.Or(aliases[c.Name], c.Spec.Alias), Unmanaged: true}
		if !c.CreationTimestamp.IsZero() {
			one.Metadata.CreationTimestamp = &c.CreationTimestamp
		}
		out = append(out, one)
	}
	return out, nil
}

// all is every cluster joined to the hub: the hub first, then those KubeVela manages, then the rest.
func (s *clusterInfraServiceImpl) all(ctx context.Context) (*fleet, []*apisv1.FleetCluster, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, nil, err
	}
	joined, err := s.joined(ctx)
	if err != nil {
		return nil, nil, err
	}
	aliases := map[string]string{}
	for _, j := range joined {
		aliases[j.Metadata.Name] = j.Alias
	}
	managed := map[string]bool{}
	clusters := make([]*apisv1.FleetCluster, 0, len(joined))
	for i := range f.Spokes {
		sc := &f.Spokes[i]
		if clusterrequires.IsShared(sc) {
			continue
		}
		managed[sc.Name] = true
		clusters = append(clusters, f.show(sc, aliases[sc.Name]))
	}
	for _, j := range joined {
		switch {
		case managed[j.Metadata.Name]:
		case j.Metadata.Name == prismclusterv1alpha1.ClusterLocalName:
			clusters = slices.Insert(clusters, 0, j)
		default:
			clusters = append(clusters, j)
		}
	}
	return f, clusters, nil
}

func (s *clusterInfraServiceImpl) ListClusters(ctx context.Context) (*apisv1.ListFleetClustersResponse, error) {
	_, clusters, err := s.all(ctx)
	if err != nil {
		return nil, err
	}
	return &apisv1.ListFleetClustersResponse{Clusters: clusters}, nil
}

func (s *clusterInfraServiceImpl) DetailCluster(ctx context.Context, name string) (*apisv1.FleetCluster, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	sc, err := f.find(name)
	if err != nil {
		return nil, err
	}
	return s.withOperations(ctx, f.show(sc, s.aliasOf(ctx, name))), nil
}

// The labels that KubeVela puts on an Operation that a trigger started, and on the Application of a plane, with the name of
// what it is for.
const (
	labelTriggerCluster        = "cluster.oam.dev/cluster"
	labelTriggerInfrastructure = "cluster.oam.dev/infrastructure"
)

// withOperations adds how the Operations that c's triggers started stand. Who may see c and not those sees c without.
func (s *clusterInfraServiceImpl) withOperations(ctx context.Context, c *apisv1.FleetCluster) *apisv1.FleetCluster {
	of := labelTriggerCluster
	if c.Kind == v1beta1.SharedInfrastructureKind {
		of = labelTriggerInfrastructure
	}
	if !slices.ContainsFunc(c.Status.Triggers, func(t v1beta1.SpokeClusterTrigger) bool { return len(t.History) > 0 }) {
		return c
	}
	var started v2alpha1.OperationList
	err := s.KubeClient.List(ctx, &started, client.InNamespace(c.Metadata.Namespace), client.MatchingLabels{of: c.Metadata.Name})
	if apierrors.IsForbidden(err) {
		return c
	}
	if err != nil {
		klog.Warningf("reading the Operations that the triggers of %s started: %v", c.Metadata.Name, err)
		return c
	}
	c.Status.Operations = map[string]v2alpha1.OperationPhase{}
	for _, op := range started.Items {
		c.Status.Operations[op.Name] = cmp.Or(op.Status.Phase, v2alpha1.OperationPhasePending)
	}
	return c
}

// aliasOf is what VelaUX calls a cluster, or nothing where that can't be read.
func (s *clusterInfraServiceImpl) aliasOf(ctx context.Context, name string) string {
	joined, err := s.joined(ctx)
	if err != nil {
		klog.Warningf("reading what the clusters are called: %v", err)
	}
	for _, j := range joined {
		if j.Metadata.Name == name {
			return j.Alias
		}
	}
	return ""
}

// find is the SpokeCluster of a name, which KubeVela lets only one on the hub have.
func (f *fleet) find(name string) (*v1beta1.SpokeCluster, error) {
	return oneNamed(slices.DeleteFunc(slices.Clone(f.Spokes), func(sc v1beta1.SpokeCluster) bool { return clusterrequires.IsShared(&sc) }), name)
}

func oneNamed(spokes []v1beta1.SpokeCluster, name string) (*v1beta1.SpokeCluster, error) {
	var found *v1beta1.SpokeCluster
	for i := range spokes {
		if spokes[i].Name != name {
			continue
		}
		if found != nil {
			return nil, bcode.ErrSpokeClusterRefused.SetMessage(fmt.Sprintf("namespaces %s and %s both have a cluster named %s", found.Namespace, spokes[i].Namespace, name))
		}
		found = &spokes[i]
	}
	if found == nil {
		return nil, bcode.ErrSpokeClusterNotExist
	}
	return found, nil
}

// spoke is one SpokeCluster, where nothing published for it is needed.
func (s *clusterInfraServiceImpl) spoke(ctx context.Context, name string) (*v1beta1.SpokeCluster, error) {
	var spokes v1beta1.SpokeClusterList
	if err := s.KubeClient.List(ctx, &spokes); err != nil {
		return nil, clusterInfraError(err)
	}
	return oneNamed(spokes.Items, name)
}

func (s *clusterInfraServiceImpl) DeleteProvisionedCluster(ctx context.Context, name string) error {
	sc, err := s.spoke(ctx, name)
	if err != nil {
		return err
	}
	if sc.Spec.Mode != v1beta1.SpokeClusterModeProvision || metav1.GetControllerOf(sc) != nil {
		return bcode.ErrSpokeClusterNotDeletable
	}
	if sc.TakesDown() && !clusterrequires.MayBreak(sc) {
		// KubeVela waits for them too, so whoever may not read what Applications have is let through to that.
		on, err := planeneeds.On(ctx, s.KubeClient, sc)
		if err != nil && !apierrors.IsForbidden(err) {
			return clusterInfraError(err)
		}
		if len(on) > 0 {
			return bcode.ErrSpokeClusterOccupied
		}
	}
	return clusterInfraFailure(s.KubeClient.Delete(ctx, sc, client.Preconditions{UID: &sc.UID}))
}

func clusterInfraFailure(err error) error {
	if err == nil {
		return nil
	}
	return clusterInfraError(err)
}

func (s *clusterInfraServiceImpl) ListBlueprintChoices(ctx context.Context, name string) (*apisv1.ListBlueprintChoicesResponse, error) {
	sc, err := s.spoke(ctx, name)
	if err != nil {
		return nil, err
	}
	var blueprints v1beta1.ClusterBlueprintList
	var revisions v1beta1.ClusterBlueprintRevisionList
	for _, l := range []client.ObjectList{&blueprints, &revisions} {
		if err := s.KubeClient.List(ctx, l, client.InNamespace(sc.Namespace)); err != nil {
			return nil, clusterInfraError(err)
		}
	}
	out := &apisv1.ListBlueprintChoicesResponse{Blueprints: []apisv1.BlueprintChoice{}}
	for _, b := range blueprints.Items {
		choice := apisv1.BlueprintChoice{Name: b.Name, Latest: b.Status.LatestRevision, Revisions: []apisv1.BlueprintRevisionChoice{}}
		for i := range revisions.Items {
			if r := &revisions.Items[i]; kvfleet.IsRevisionOf(r, b.Name) {
				choice.Revisions = append(choice.Revisions, apisv1.BlueprintRevisionChoice{Name: r.Name, Version: r.Spec.Version})
			}
		}
		slices.SortFunc(choice.Revisions, func(a, b apisv1.BlueprintRevisionChoice) int { return kvfleet.CompareVersions(b.Version, a.Version) })
		out.Blueprints = append(out.Blueprints, choice)
	}
	slices.SortFunc(out.Blueprints, func(a, b apisv1.BlueprintChoice) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

func (s *clusterInfraServiceImpl) SetBlueprint(ctx context.Context, name string, ref *v1beta1.BlueprintReference) error {
	sc, err := s.spoke(ctx, name)
	if err != nil {
		return err
	}
	if ref != nil {
		if err := s.canFollow(ctx, sc.Namespace, *ref); err != nil {
			return err
		}
	}
	patch, err := blueprintPatch(ref)
	if err != nil {
		return err
	}
	if err := s.KubeClient.Patch(ctx, sc, patch); err != nil {
		return clusterInfraError(err)
	}
	return nil
}

// blueprintPatch changes spec.blueprintRef and nothing else.
func blueprintPatch(ref *v1beta1.BlueprintReference) (client.Patch, error) {
	// A merge patch keeps what it does not name, so a revision that is to go is null.
	type to struct {
		Name     string  `json:"name"`
		Revision *string `json:"revision"`
	}
	var patch struct {
		Spec struct {
			BlueprintRef *to `json:"blueprintRef"`
		} `json:"spec"`
	}
	if ref != nil {
		patch.Spec.BlueprintRef = &to{Name: ref.Name}
		if ref.Revision != "" {
			patch.Spec.BlueprintRef.Revision = &ref.Revision
		}
	}
	raw, err := json.Marshal(patch)
	return client.RawPatch(types.MergePatchType, raw), err
}

// canFollow is whether a cluster in namespace can follow ref.
func (s *clusterInfraServiceImpl) canFollow(ctx context.Context, namespace string, ref v1beta1.BlueprintReference) error {
	if err := kvfleet.CanFollow(ctx, s.KubeClient, namespace, ref); err != nil {
		return fleetError(err, clusterInfraError)
	}
	return nil
}

// fleetError is err as the person is told of it: of what is not there by its kind, and of the rest as told has it.
func fleetError(err error, told func(error) error) error {
	var gone *kvfleet.NotFoundError
	if !errors.As(err, &gone) {
		return told(err)
	}
	switch gone.Kind {
	case kvfleet.KindRollout:
		return bcode.ErrNoSuchClusterRollout
	case kvfleet.KindStrategy:
		return bcode.ErrNoSuchClusterRolloutStrategy
	case kvfleet.KindBlueprint, kvfleet.KindVersion:
		return bcode.ErrClusterBlueprintNotExist.SetMessage(gone.Error())
	}
	return told(err)
}

// clusterInfraError is err as the person is told of it. An admission webhook's refusal has the same status as one by access
// rules, and only its words tell them apart.
func clusterInfraError(err error) error {
	switch {
	case meta.IsNoMatchError(err):
		return bcode.ErrClusterInfraNotServed
	case strings.Contains(err.Error(), "denied the request"):
		return bcode.ErrSpokeClusterRefused.SetMessage(refusalOf(err))
	case apierrors.IsForbidden(err):
		return bcode.ErrClusterInfraForbidden.SetMessage(bcode.ErrClusterInfraForbidden.Message + ": " + refusalOf(err))
	case isRefusal(err):
		return bcode.ErrSpokeClusterRefused.SetMessage(refusalOf(err))
	case apierrors.IsNotFound(err):
		return bcode.ErrSpokeClusterNotExist
	case apierrors.IsConflict(err):
		return bcode.ErrSpokeClusterChanged
	}
	return err
}
