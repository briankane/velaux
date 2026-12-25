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
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"
	"github.com/oam-dev/kubevela/pkg/resourcetracker"
	velautils "github.com/oam-dev/kubevela/pkg/utils"
	querytypes "github.com/oam-dev/kubevela/pkg/utils/types"
	"github.com/oam-dev/kubevela/pkg/workflow/providers/query"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// labelMadeByPlane is KubeVela's label on what a plane made, with the plane's name in the blueprint.
const labelMadeByPlane = "cluster.oam.dev/plane"

// planeResourcesAtOnce bounds the resources read together, and planeResourcesWait how long all of them are waited for.
const (
	planeResourcesAtOnce = 8
	planeResourcesWait   = 15 * time.Second
)

var secretKind = corev1.SchemeGroupVersion.WithKind("Secret").GroupKind()

func (s *clusterInfraServiceImpl) ListClusterResources(ctx context.Context, name string) (*apisv1.ListPlaneResourcesResponse, error) {
	sc, err := s.spoke(ctx, name)
	if err != nil {
		return nil, err
	}
	return s.resourcesOf(ctx, sc)
}

func (s *clusterInfraServiceImpl) ClusterResource(ctx context.Context, name string, ref apisv1.PlaneResourceRef) (*apisv1.PlaneResourceDetail, error) {
	sc, err := s.spoke(ctx, name)
	if err != nil {
		return nil, err
	}
	return s.resourceOf(ctx, sc, ref)
}

// resourceOf is the object ref names, where a plane of sc made it or it was made for one that a plane made. What says so is
// KubeVela's record and the tree that is shown of it: the object's own labels could be anybody's.
func (s *clusterInfraServiceImpl) resourceOf(ctx context.Context, sc *v1beta1.SpokeCluster, ref apisv1.PlaneResourceRef) (*apisv1.PlaneResourceDetail, error) {
	if schema.FromAPIVersionAndKind(ref.APIVersion, ref.Kind).GroupKind() == secretKind {
		return nil, bcode.ErrPlaneResourceSecret
	}
	recorded, err := s.recorded(ctx, sc)
	if err != nil {
		return nil, err
	}
	is := func(n *querytypes.ResourceTreeNode) bool {
		return n.APIVersion == ref.APIVersion && n.Kind == ref.Kind && n.Namespace == ref.Namespace && n.Name == ref.Name
	}
	found := findNode(recorded, is)
	if sc.Status.Connection != v1beta1.ConnectionStateConnected {
		return nil, bcode.ErrPlaneResourceOutOfReach
	}
	if found == nil {
		s.readLive(ctx, sc, recorded)
		if found = findNode(recorded, is); found == nil {
			return nil, bcode.ErrNoSuchPlaneResource
		}
	}
	ctx, cancel := context.WithTimeout(multicluster.ContextWithClusterName(ctx, found.Cluster), planeResourcesWait)
	defer cancel()
	o := &unstructured.Unstructured{}
	o.SetGroupVersionKind(found.GroupVersionKind())
	switch err := (withoutSecrets{s.KubeClient}).Get(ctx, client.ObjectKey{Namespace: found.Namespace, Name: found.Name}, o); {
	case apierrors.IsNotFound(err), meta.IsNoMatchError(err):
		return nil, bcode.ErrNoSuchPlaneResource
	case apierrors.IsForbidden(err) && found.Cluster != "" && found.Cluster != multicluster.ClusterLocalName:
		return nil, bcode.ErrClusterInfraForbidden.SetMessage(fmt.Sprintf("you don't have permission to do this in %s: %s", found.Cluster, refusalOf(err)))
	case err != nil:
		return nil, clusterInfraError(err)
	}
	withoutUpkeep(o.Object)
	return &apisv1.PlaneResourceDetail{Resource: o.Object}, nil
}

// findNode is the first of resources, or of what was made for them, that is what is looked for.
func findNode(resources []apisv1.PlaneResource, is func(*querytypes.ResourceTreeNode) bool) *querytypes.ResourceTreeNode {
	var in func(nodes []*querytypes.ResourceTreeNode) *querytypes.ResourceTreeNode
	in = func(nodes []*querytypes.ResourceTreeNode) *querytypes.ResourceTreeNode {
		for _, n := range nodes {
			if is(n) {
				return n
			}
			if found := in(n.LeafNodes); found != nil {
				return found
			}
		}
		return nil
	}
	for i := range resources {
		if found := in([]*querytypes.ResourceTreeNode{resources[i].ResourceTree}); found != nil {
			return found
		}
	}
	return nil
}

// resourcesOf is what the planes made in sc or, for shared infrastructure, on the hub.
func (s *clusterInfraServiceImpl) resourcesOf(ctx context.Context, sc *v1beta1.SpokeCluster) (*apisv1.ListPlaneResourcesResponse, error) {
	recorded, err := s.recorded(ctx, sc)
	if err != nil {
		return nil, err
	}
	s.readLive(ctx, sc, recorded)
	return &apisv1.ListPlaneResourcesResponse{Resources: recorded}, nil
}

// recorded is what KubeVela recorded of what the planes made in sc. A record holds the whole object, a Secret's data too, so
// only what names it is taken.
func (s *clusterInfraServiceImpl) recorded(ctx context.Context, sc *v1beta1.SpokeCluster) ([]apisv1.PlaneResource, error) {
	kind, in := v1beta1.SpokeClusterKind, sc.Name
	if clusterrequires.IsShared(sc) {
		kind, in = v1beta1.SharedInfrastructureKind, multicluster.ClusterLocalName
	}
	trackers, err := resourcetracker.NewBase(resourcetracker.Owner{Kind: kind, Namespace: sc.Namespace, Name: sc.Name, UID: sc.UID, Generation: 1}).
		LoadTrackers(ctx, s.KubeClient)
	if err != nil {
		return nil, clusterInfraError(err)
	}
	out := []apisv1.PlaneResource{}
	if trackers.Current == nil {
		return out, nil
	}
	for _, mr := range trackers.Current.Spec.ManagedResources {
		if mr.Deleted {
			continue
		}
		o, err := mr.ToUnstructuredWithData()
		if err != nil || o.GetLabels()[labelMadeByPlane] == "" {
			continue
		}
		r := apisv1.PlaneResource{Plane: o.GetLabels()[labelMadeByPlane], Component: mr.Component, Cluster: cmp.Or(mr.Cluster, in),
			APIVersion: mr.APIVersion, Kind: mr.Kind, Namespace: mr.Namespace, Name: mr.Name}
		r.ResourceTree = &querytypes.ResourceTreeNode{Cluster: r.Cluster, APIVersion: r.APIVersion, Kind: r.Kind, Namespace: r.Namespace, Name: r.Name}
		out = append(out, r)
	}
	slices.SortStableFunc(out, func(a, b apisv1.PlaneResource) int {
		return cmp.Or(strings.Compare(a.Plane, b.Plane), strings.Compare(a.Namespace, b.Namespace), strings.Compare(a.Kind, b.Kind), strings.Compare(a.Name, b.Name))
	})
	return out, nil
}

// readLive fills in how each resource is and what was made for it, as the person asking. A Secret stays as it was recorded.
func (s *clusterInfraServiceImpl) readLive(ctx context.Context, sc *v1beta1.SpokeCluster, resources []apisv1.PlaneResource) {
	ctx, cancel := context.WithTimeout(ctx, planeResourcesWait)
	defer cancel()
	cli := withoutSecrets{s.KubeClient}
	working := make(chan struct{}, planeResourcesAtOnce)
	var wg sync.WaitGroup
	for i := range resources {
		r := &resources[i]
		if schema.FromAPIVersionAndKind(r.APIVersion, r.Kind).GroupKind() == secretKind {
			continue
		}
		if sc.Status.Connection != v1beta1.ConnectionStateConnected {
			r.Unread = true
			continue
		}
		working <- struct{}{}
		wg.Add(1)
		go func() {
			defer func() { <-working; wg.Done() }()
			tree, err := query.ResourceTree(ctx, cli, *r.ResourceTree)
			switch {
			case err == nil:
				r.ResourceTree = tree
			case apierrors.IsNotFound(err):
				r.Missing = true
			default:
				r.Unread = true
				klog.V(4).InfoS("reading what a plane made in a cluster", "cluster", velautils.Sanitize(sc.Name), "kind", r.Kind, "name", r.Name, "err", err)
			}
		}()
	}
	wg.Wait()
}

// withoutSecrets reads anything but Secrets. What is made for an object may include one, and the list leaves out a kind
// that may not be read.
type withoutSecrets struct {
	client.Client
}

func (w withoutSecrets) refuse(o runtime.Object) error {
	gvk, err := apiutil.GVKForObject(o, w.Scheme())
	if err != nil {
		return err
	}
	if gvk.Group == secretKind.Group && strings.TrimSuffix(gvk.Kind, "List") == secretKind.Kind {
		return apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", errors.New("a Secret is never read here"))
	}
	return nil
}

func (w withoutSecrets) Get(ctx context.Context, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
	if err := w.refuse(o); err != nil {
		return err
	}
	return w.Client.Get(ctx, key, o, opts...)
}

func (w withoutSecrets) List(ctx context.Context, l client.ObjectList, opts ...client.ListOption) error {
	if err := w.refuse(l); err != nil {
		return err
	}
	return w.Client.List(ctx, l, opts...)
}
