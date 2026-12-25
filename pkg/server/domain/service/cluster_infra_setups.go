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
	"maps"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	"github.com/oam-dev/kubevela/pkg/spokecluster/credential"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	uischema "github.com/oam-dev/kubevela/pkg/utils/schema"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// ClusterSetupKind is something that KubeVela sets up as it is written, with no versions to publish.
type ClusterSetupKind string

const (
	// ClusterSetupPool is a ClusterPool.
	ClusterSetupPool ClusterSetupKind = "pools"
	// ClusterSetupShared is a SharedInfrastructure.
	ClusterSetupShared ClusterSetupKind = "shared"
)

// setup is a ClusterPool or a SharedInfrastructure.
type setup interface {
	object() client.Object
	spec() interface{}
	// set changes the spec, and says whether that can delete clusters.
	set(raw json.RawMessage) (deletes bool, err error)
	failed(err error) error
}

type setupPool struct{ *v1beta1.ClusterPool }

func (p setupPool) object() client.Object { return p.ClusterPool }
func (p setupPool) spec() interface{}     { return p.Spec }
func (p setupPool) set(raw json.RawMessage) (bool, error) {
	var spec v1beta1.ClusterPoolSpec
	if err := strictly(raw, &spec); err != nil {
		return false, err
	}
	deletes := deletesClusters(p.ClusterPool, &spec)
	p.Spec = spec
	return deletes, nil
}
func (p setupPool) failed(err error) error {
	return setupError(clusterPoolError(err), err, bcode.ErrNoSuchClusterPool)
}

type setupShared struct{ *v1beta1.SharedInfrastructure }

func (i setupShared) object() client.Object { return i.SharedInfrastructure }
func (i setupShared) spec() interface{}     { return i.Spec }
func (i setupShared) set(raw json.RawMessage) (bool, error) {
	var spec v1beta1.SharedInfrastructureSpec
	if err := strictly(raw, &spec); err != nil {
		return false, err
	}
	i.Spec = spec
	return false, nil
}
func (i setupShared) failed(err error) error {
	return setupError(clusterInfraError(err), err, bcode.ErrNoSuchSharedInfrastructure)
}

// setupError is told, what err is as an error of the object, except where its name is taken or it is not there.
func setupError(told, err error, missing error) error {
	switch {
	case apierrors.IsAlreadyExists(err):
		return bcode.ErrClusterSpecExists
	case errors.Is(told, bcode.ErrSpokeClusterNotExist):
		return missing
	case errors.Is(told, bcode.ErrSpokeClusterChanged), errors.Is(told, bcode.ErrClusterPoolChanged):
		return bcode.ErrClusterSpecChanged
	}
	return told
}

func blankSetup(of ClusterSetupKind, namespace, name string) (setup, error) {
	at := metav1.ObjectMeta{Namespace: namespace, Name: name}
	switch of {
	case ClusterSetupPool:
		return setupPool{&v1beta1.ClusterPool{ObjectMeta: at}}, nil
	case ClusterSetupShared:
		return setupShared{&v1beta1.SharedInfrastructure{ObjectMeta: at}}, nil
	}
	return nil, bcode.ErrClusterSpecRequest
}

func (s *clusterInfraServiceImpl) setup(ctx context.Context, of ClusterSetupKind, namespace, name string) (setup, error) {
	x, err := blankSetup(of, namespace, name)
	if err != nil {
		return nil, err
	}
	if err := s.KubeClient.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, x.object()); err != nil {
		return nil, x.failed(err)
	}
	return x, nil
}

// versionOfSetup tells one state of what people write from another, whatever KubeVela writes to the status since.
func versionOfSetup(x setup) string {
	return kvtenancy.SpecHash([]interface{}{x.object().GetUID(), x.object().GetLabels(), x.spec()})
}

func (s *clusterInfraServiceImpl) ClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string) (*apisv1.ClusterSetupToEdit, error) {
	x, err := s.setup(ctx, of, namespace, name)
	if err != nil {
		return nil, err
	}
	if err := s.hubLetsChange(ctx, x.object()); err != nil {
		return nil, x.failed(err)
	}
	out := &apisv1.ClusterSetupToEdit{Labels: x.object().GetLabels(), Version: versionOfSetup(x)}
	if out.Spec, err = json.Marshal(x.spec()); err != nil {
		return nil, err
	}
	if of == ClusterSetupShared {
		var pools v1beta1.ClusterPoolList
		if err := s.KubeClient.List(ctx, &pools, client.InNamespace(namespace)); err != nil {
			return nil, clusterInfraError(err)
		}
		for i := range pools.Items {
			pool := &pools.Items[i]
			if reads := readsOfShared(pool, name); len(reads) > 0 {
				waits := pool.Spec.UpdateStrategy != nil && pool.Spec.UpdateStrategy.Type == v1beta1.PoolOnDelete
				out.ReadBy = append(out.ReadBy, apisv1.SharedInfrastructureReader{Pool: pool.Name, Reads: reads, Waits: waits})
			}
		}
	}
	return out, nil
}

// readsOfShared is the outputs of the shared infrastructure called name that pool's template reads, as plane.output.
func readsOfShared(pool *v1beta1.ClusterPool, name string) []string {
	raw, err := json.Marshal(pool.Spec.Template)
	if err != nil {
		return nil
	}
	// Requirements are recorded in a pool's status as in a cluster's.
	as := &v1beta1.SpokeCluster{Status: v1beta1.SpokeClusterStatus{Requirements: pool.Status.Requirements}}
	found := map[string]bool{}
	for _, r := range readsIn("", decoded(raw)) {
		path, ok := strings.CutPrefix(r.path, requiresPath)
		if !ok {
			continue
		}
		for _, need := range pool.Status.Requirements {
			requiredReads(as, need.Revision, path, "", func(from apisv1.PlaneFlowEnd, item apisv1.PlaneFlowItem) {
				if parts := strings.Split(item.Read, "."); from.Of == name && len(parts) > 3 {
					found[from.Plane+"."+parts[3]] = true
				}
			})
		}
	}
	return slices.Sorted(maps.Keys(found))
}

func (s *clusterInfraServiceImpl) CreateClusterSetup(ctx context.Context, of ClusterSetupKind, request apisv1.CreateClusterSetupRequest) (*apisv1.ClusterInfraRef, error) {
	x, err := blankSetup(of, cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS), request.Name)
	if err != nil {
		return nil, err
	}
	if _, err := x.set(request.Spec); err != nil {
		return nil, err
	}
	x.object().SetLabels(request.Labels)
	if err := s.KubeClient.Create(ctx, x.object()); err != nil {
		return nil, x.failed(err)
	}
	return &apisv1.ClusterInfraRef{Name: x.object().GetName(), Namespace: x.object().GetNamespace()}, nil
}

func (s *clusterInfraServiceImpl) EditClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string, request apisv1.EditClusterSetupRequest) (*apisv1.ClusterSpecVersion, error) {
	if request.Version == "" {
		return nil, bcode.ErrClusterSpecRequest
	}
	mayDelete := s.may(ctx, "delete")
	var x setup
	var refused error
	// The API server refuses the write where anything has moved since the read, the status included.
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		if x, refused = s.setup(ctx, of, namespace, name); refused != nil {
			return nil
		}
		if versionOfSetup(x) != request.Version {
			refused = bcode.ErrClusterSpecChanged
			return nil
		}
		var deletes bool
		if deletes, refused = x.set(request.Spec); refused != nil {
			return nil
		}
		if deletes && !mayDelete {
			refused = bcode.ErrClusterPoolDeletes
			return nil
		}
		if request.Labels != nil {
			x.object().SetLabels(*request.Labels)
		}
		return s.KubeClient.Update(ctx, x.object())
	})
	switch {
	case refused != nil:
		return nil, refused
	case err != nil:
		return nil, x.failed(err)
	}
	return &apisv1.ClusterSpecVersion{Version: versionOfSetup(x)}, nil
}

func (s *clusterInfraServiceImpl) DeleteClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string) error {
	x, err := s.setup(ctx, of, namespace, name)
	if err != nil {
		return err
	}
	if of == ClusterSetupShared {
		shown, err := s.DetailSharedInfrastructure(ctx, namespace, name)
		if err != nil {
			return err
		}
		if by := shown.Shared.RequiredBy; len(by) > 0 {
			names := []string{}
			for _, b := range by {
				names = append(names, b.Cluster)
			}
			return bcode.ErrSharedInfrastructureInUse.SetMessage(bcode.ErrSharedInfrastructureInUse.Message + ": " + strings.Join(names, ", "))
		}
	}
	uid := x.object().GetUID()
	if err := s.KubeClient.Delete(ctx, x.object(), client.Preconditions{UID: &uid}); err != nil {
		return x.failed(err)
	}
	return nil
}

func (s *clusterInfraServiceImpl) ListClusterCredentialProviders(ctx context.Context) (*apisv1.ListClusterCredentialProvidersResponse, error) {
	out := &apisv1.ListClusterCredentialProvidersResponse{Providers: []apisv1.ClusterCredentialProvider{}}
	var registered corev1.SecretList
	if err := s.KubeClient.List(ctx, &registered, client.InNamespace(multicluster.ClusterGatewaySecretNamespace), client.HasLabels{credential.LabelKeyProviderRegistration}); err != nil {
		if apierrors.IsForbidden(err) {
			return out, nil
		}
		return nil, clusterInfraError(err)
	}
	for _, r := range registered.Items {
		out.Providers = append(out.Providers, apisv1.ClusterCredentialProvider{Name: r.Labels[credential.LabelKeyProviderRegistration], Settings: providerSettings(r.Data[credential.RegistrationKeySchema])})
	}
	slices.SortFunc(out.Providers, func(a, b apisv1.ClusterCredentialProvider) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// providerSettings is the form for what a provider takes, from the OpenAPI schema that it registered with. It is nil where a
// form cannot hold all of it, and empty where there is nothing to set.
func providerSettings(registered []byte) []*uischema.UIParameter {
	var is openapi3.Schema
	if is.UnmarshalJSON(registered) != nil || !fitsForm(&is, 0) {
		return nil
	}
	if more := is.AdditionalProperties.Has; len(is.Properties) == 0 && (more == nil || *more) {
		return nil
	}
	return append([]*uischema.UIParameter{}, renderDefaultUISchema(&is)...)
}

// fitsForm is whether a form has a field for everything a schema takes. Every value needs a type, and what is in a list or a
// map is a plain value or an object with fields.
func fitsForm(s *openapi3.Schema, depth int) bool {
	const deepest = 10
	of := schemaType(s)
	if of == "" || depth > deepest {
		return false
	}
	for _, p := range s.Properties {
		if p == nil || p.Value == nil || !fitsForm(p.Value, depth+1) {
			return false
		}
	}
	each := s.AdditionalProperties.Schema
	if of == "array" {
		each = s.Items
		if each == nil {
			return false
		}
	}
	if each == nil {
		return true
	}
	if each.Value == nil || !fitsForm(each.Value, depth+1) {
		return false
	}
	return schemaType(each.Value) != "array" && (schemaType(each.Value) != "object" || len(each.Value.Properties) > 0)
}
