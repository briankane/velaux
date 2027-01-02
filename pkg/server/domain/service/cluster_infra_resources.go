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
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"
	querytypes "github.com/oam-dev/kubevela/pkg/utils/types"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// withoutSecrets reads anything but Secrets.
type withoutSecrets struct{ client.Client }

func (w withoutSecrets) Get(ctx context.Context, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
	return kvfleet.WithoutSecrets{Client: w.Client}.Get(ctx, key, o, opts...)
}

func (w withoutSecrets) List(ctx context.Context, l client.ObjectList, opts ...client.ListOption) error {
	return kvfleet.WithoutSecrets{Client: w.Client}.List(ctx, l, opts...)
}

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
	if schema.FromAPIVersionAndKind(ref.APIVersion, ref.Kind).GroupKind() == kvfleet.SecretKind {
		return nil, bcode.ErrPlaneResourceSecret
	}
	recorded, err := kvfleet.Recorded(ctx, s.KubeClient, sc)
	if err != nil {
		return nil, clusterInfraError(err)
	}
	is := func(n *querytypes.ResourceTreeNode) bool {
		return n.APIVersion == ref.APIVersion && n.Kind == ref.Kind && n.Namespace == ref.Namespace && n.Name == ref.Name
	}
	found := kvfleet.FindNode(recorded, is)
	if sc.Status.Connection != v1beta1.ConnectionStateConnected {
		return nil, bcode.ErrPlaneResourceOutOfReach
	}
	if found == nil {
		kvfleet.ReadLive(ctx, s.KubeClient, sc, recorded)
		if found = kvfleet.FindNode(recorded, is); found == nil {
			return nil, bcode.ErrNoSuchPlaneResource
		}
	}
	ctx, cancel := context.WithTimeout(multicluster.ContextWithClusterName(ctx, found.Cluster), kvfleet.ResourcesWait)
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

// resourcesOf is what the planes made in sc or, for shared infrastructure, on the hub.
func (s *clusterInfraServiceImpl) resourcesOf(ctx context.Context, sc *v1beta1.SpokeCluster) (*apisv1.ListPlaneResourcesResponse, error) {
	all, err := kvfleet.Resources(ctx, s.KubeClient, sc)
	if err != nil {
		return nil, clusterInfraError(err)
	}
	out := &apisv1.ListPlaneResourcesResponse{Resources: make([]apisv1.PlaneResource, len(all))}
	for i, r := range all {
		out.Resources[i] = apisv1.PlaneResource(r)
	}
	return out, nil
}
