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
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"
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

// kind is of as the hub knows it, and empty for what is neither.
func (of ClusterSetupKind) kind() kvfleet.Kind {
	switch of {
	case ClusterSetupPool:
		return kvfleet.KindPool
	case ClusterSetupShared:
		return kvfleet.KindShared
	}
	return ""
}

func clusterSetupError(of ClusterSetupKind, err error) error {
	missing := bcode.ErrNoSuchSharedInfrastructure
	if of == ClusterSetupPool {
		missing = bcode.ErrNoSuchClusterPool
	}
	var used *kvfleet.InUseError
	switch told := clusterSpecError("", err); {
	case errors.As(err, &used):
		names := make([]string, len(used.By))
		for i, by := range used.By {
			names[i] = by[strings.LastIndex(by, " ")+1:]
		}
		return bcode.ErrSharedInfrastructureInUse.SetMessage(bcode.ErrSharedInfrastructureInUse.Message + ": " + strings.Join(names, ", "))
	case errors.Is(told, bcode.ErrNoSuchClusterBlueprint):
		return missing
	case errors.Is(told, bcode.ErrSpokeClusterChanged):
		return bcode.ErrClusterSpecChanged
	default:
		return told
	}
}

func (s *clusterInfraServiceImpl) ClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string) (*apisv1.ClusterSetupToEdit, error) {
	is, err := kvfleet.GetSpec(ctx, s.KubeClient, of.kind(), namespace, name)
	if err != nil {
		return nil, clusterSetupError(of, err)
	}
	out := &apisv1.ClusterSetupToEdit{Labels: is.Labels, Version: is.State}
	if out.Spec, err = json.Marshal(is.Spec); err != nil {
		return nil, err
	}
	if of == ClusterSetupShared {
		f, err := s.fleet(ctx)
		if err != nil {
			return nil, err
		}
		for _, r := range f.SharedReaders(namespace, name) {
			out.ReadBy = append(out.ReadBy, apisv1.SharedInfrastructureReader(r))
		}
	}
	return out, nil
}

func (s *clusterInfraServiceImpl) CreateClusterSetup(ctx context.Context, of ClusterSetupKind, request apisv1.CreateClusterSetupRequest) (*apisv1.ClusterInfraRef, error) {
	at := metav1.ObjectMeta{Namespace: cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS), Name: request.Name, Labels: request.Labels}
	spec, err := kvfleet.DecodeSpec(of.kind(), request.Spec)
	if err == nil {
		err = kvfleet.CreateSpec(ctx, s.KubeClient, of.kind(), at, spec)
	}
	if err != nil {
		return nil, clusterSetupError(of, err)
	}
	return &apisv1.ClusterInfraRef{Name: at.Name, Namespace: at.Namespace}, nil
}

func (s *clusterInfraServiceImpl) EditClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string, request apisv1.EditClusterSetupRequest) (*apisv1.ClusterSpecVersion, error) {
	if request.Version == "" {
		return nil, bcode.ErrClusterSpecRequest
	}
	spec, err := kvfleet.DecodeSpec(of.kind(), request.Spec)
	if err != nil {
		return nil, clusterSetupError(of, err)
	}
	if next, ok := spec.(v1beta1.ClusterPoolSpec); ok && !s.may(ctx, "delete") {
		if err := s.keepsClusters(ctx, namespace, name, request.Version, &next); err != nil {
			return nil, err
		}
	}
	_, version, err := kvfleet.SetSpecAndLabels(ctx, s.KubeClient, of.kind(), namespace, name, request.Version, spec, request.Labels)
	if err != nil {
		return nil, clusterSetupError(of, err)
	}
	return &apisv1.ClusterSpecVersion{Version: version}, nil
}

// keepsClusters is an error where the pool, as it was at version, would delete clusters to be as next says.
func (s *clusterInfraServiceImpl) keepsClusters(ctx context.Context, namespace, name, version string, next *v1beta1.ClusterPoolSpec) error {
	f, err := s.fleet(ctx)
	if err != nil {
		return err
	}
	// What is judged has to be what is changed, which SetSpecAndLabels holds to the same version.
	is, err := kvfleet.GetSpec(ctx, s.KubeClient, kvfleet.KindPool, namespace, name)
	if err != nil {
		return clusterSetupError(ClusterSetupPool, err)
	}
	if is.State != version {
		return bcode.ErrClusterSpecChanged
	}
	pool, err := s.pool(ctx, namespace, name)
	if err != nil {
		return err
	}
	pool.Spec = is.Spec.(v1beta1.ClusterPoolSpec)
	if f.EffectOf(pool, next).Deletes {
		return bcode.ErrClusterPoolDeletes
	}
	return nil
}

func (s *clusterInfraServiceImpl) DeleteClusterSetup(ctx context.Context, of ClusterSetupKind, namespace, name string, deleteData bool) error {
	if of == ClusterSetupPool {
		if deleteData {
			if err := s.deletesData(ctx, namespace, name); err != nil {
				return err
			}
		} else if on, err := s.ClusterPoolData(ctx, namespace, name); err != nil {
			return err
		} else if len(on.Data) > 0 {
			return dataError(on.Data)
		}
	}
	gone, err := kvfleet.Removing(ctx, s.KubeClient, of.kind(), namespace, name)
	if err == nil {
		err = gone.Remove(ctx, s.KubeClient)
	}
	if err != nil {
		return clusterSetupError(of, err)
	}
	return nil
}

func (s *clusterInfraServiceImpl) ListClusterCredentialProviders(ctx context.Context) (*apisv1.ListClusterCredentialProvidersResponse, error) {
	out := &apisv1.ListClusterCredentialProvidersResponse{Providers: []apisv1.ClusterCredentialProvider{}}
	registered, err := kvfleet.CredentialProviders(ctx, s.KubeClient)
	if err != nil {
		return nil, clusterInfraError(err)
	}
	for _, r := range registered {
		out.Providers = append(out.Providers, apisv1.ClusterCredentialProvider{Name: r.Name, Settings: providerSettings(r.Schema)})
	}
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
