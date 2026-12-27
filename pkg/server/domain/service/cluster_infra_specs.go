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
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// ClusterSpecKind is something of a cluster that is written, and then published a version at a time.
type ClusterSpecKind string

const (
	// ClusterSpecPlane is a ClusterPlane.
	ClusterSpecPlane ClusterSpecKind = "planes"
	// ClusterSpecBlueprint is a ClusterBlueprint.
	ClusterSpecBlueprint ClusterSpecKind = "blueprints"
)

// kind is of as the hub knows it, and empty for what is neither.
func (of ClusterSpecKind) kind() kvfleet.Kind {
	switch of {
	case ClusterSpecPlane:
		return kvfleet.KindPlane
	case ClusterSpecBlueprint:
		return kvfleet.KindBlueprint
	}
	return ""
}

// strictly reads raw, and refuses a field that is not there, which would be dropped without a word.
func strictly(raw json.RawMessage, into interface{}) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return bcode.ErrClusterSpecRequest.SetMessage(bcode.ErrClusterSpecRequest.Message + ": " + err.Error())
	}
	return nil
}

// specAsked is the spec that request asks for.
func specAsked(of ClusterSpecKind, request apisv1.EditClusterSpecRequest) (interface{}, error) {
	spec, err := kvfleet.DecodeSpec(of.kind(), request.Spec)
	if err != nil {
		return nil, err
	}
	plane, ok := spec.(v1beta1.ClusterPlaneSpec)
	if !ok {
		if request.Steps != nil || request.Parameters != nil {
			return nil, bcode.ErrClusterSpecRequest
		}
		return spec, nil
	}
	if request.Parameters != nil {
		if plane.Parameter, err = parameterCUE(*request.Parameters); err != nil {
			return nil, err
		}
	}
	if request.Steps != nil {
		is, err := stepsFrom(*request.Steps)
		if err != nil {
			return nil, err
		}
		switch {
		case len(is) == 0:
			plane.Workflow = nil
		case plane.Workflow == nil:
			plane.Workflow = &v1beta1.Workflow{Steps: is}
		default:
			plane.Workflow.Steps = is
		}
	}
	return plane, nil
}

func clusterSpecError(of ClusterSpecKind, err error) error {
	var told *bcode.Bcode
	var invalid *kvfleet.InvalidSpecError
	var gone *kvfleet.NotFoundError
	switch {
	case errors.As(err, &told):
		return told
	case errors.As(err, &invalid):
		return bcode.ErrClusterSpecRequest.SetMessage(bcode.ErrClusterSpecRequest.Message + ": " + invalid.Error())
	case errors.Is(err, kvfleet.ErrSpecChanged):
		return bcode.ErrClusterSpecChanged
	case errors.Is(err, kvfleet.ErrPublishVersion):
		return bcode.ErrClusterSpecVersion
	case errors.Is(err, kvfleet.ErrVersionPublished):
		return bcode.ErrClusterSpecVersionTaken
	case errors.Is(err, kvfleet.ErrNeverPublished):
		return bcode.ErrClusterSpecNeverPublished
	case apierrors.IsAlreadyExists(err):
		return bcode.ErrClusterSpecExists
	}
	infra := clusterInfraError(err)
	if errors.As(err, &gone) || apierrors.IsNotFound(err) && errors.Is(infra, bcode.ErrSpokeClusterNotExist) {
		if of == ClusterSpecPlane {
			return bcode.ErrNoSuchClusterPlane
		}
		return bcode.ErrNoSuchClusterBlueprint
	}
	return infra
}

func (s *clusterInfraServiceImpl) ClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string) (*apisv1.ClusterSpecToEdit, error) {
	is, err := kvfleet.GetSpec(ctx, s.KubeClient, of.kind(), namespace, name)
	if err != nil {
		return nil, clusterSpecError(of, err)
	}
	out := &apisv1.ClusterSpecToEdit{Version: is.State, Changes: specChangesOf(is.Changes)}
	if out.Spec, err = json.Marshal(is.Spec); err != nil {
		return nil, err
	}
	if is.Published != nil {
		if out.Published, err = json.Marshal(is.Published); err != nil {
			return nil, err
		}
	}
	if plane, ok := is.Spec.(v1beta1.ClusterPlaneSpec); ok {
		if plane.Workflow != nil {
			if out.Steps, err = stepsTo(plane.Workflow.Steps); err != nil {
				return nil, err
			}
		}
		if params, plain := planeParameters(plane.Parameter); plain {
			out.Parameters = params
		}
		for _, d := range is.Definitions {
			out.Definitions = append(out.Definitions, apisv1.ClusterPlaneDefinition(d))
		}
	}
	return out, nil
}

func (s *clusterInfraServiceImpl) CreateClusterSpec(ctx context.Context, of ClusterSpecKind, request apisv1.CreateClusterSpecRequest) (*apisv1.ClusterInfraRef, error) {
	at := metav1.ObjectMeta{Namespace: cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS), Name: request.Name}
	spec, err := kvfleet.DecodeSpec(of.kind(), request.Spec)
	if err == nil {
		err = kvfleet.CreateSpec(ctx, s.KubeClient, of.kind(), at, spec)
	}
	if err != nil {
		return nil, clusterSpecError(of, err)
	}
	return &apisv1.ClusterInfraRef{Name: at.Name, Namespace: at.Namespace}, nil
}

func (s *clusterInfraServiceImpl) EditClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string, request apisv1.EditClusterSpecRequest) (*apisv1.ClusterSpecVersion, error) {
	return changedSpec(of, request.Version, func() (string, error) {
		return kvfleet.EditSpec(ctx, s.KubeClient, of.kind(), namespace, name, request.Version, func(interface{}) (interface{}, error) { return specAsked(of, request) })
	})
}

func (s *clusterInfraServiceImpl) DiscardClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name, version string) (*apisv1.ClusterSpecVersion, error) {
	return changedSpec(of, version, func() (string, error) {
		return kvfleet.DiscardSpec(ctx, s.KubeClient, of.kind(), namespace, name, version)
	})
}

func (s *clusterInfraServiceImpl) PublishClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string, request apisv1.PublishClusterSpecRequest) (*apisv1.ClusterSpecVersion, error) {
	publish, err := kvfleet.PublishVersion(request.Publish)
	if err != nil {
		return nil, clusterSpecError(of, err)
	}
	return changedSpec(of, request.Version, func() (string, error) {
		return kvfleet.PublishSpec(ctx, s.KubeClient, of.kind(), namespace, name, publish, request.Version)
	})
}

// changedSpec is what change leaves, where version says what it is a change to.
func changedSpec(of ClusterSpecKind, version string, change func() (string, error)) (*apisv1.ClusterSpecVersion, error) {
	if version == "" {
		return nil, bcode.ErrClusterSpecRequest
	}
	state, err := change()
	if err != nil {
		return nil, clusterSpecError(of, err)
	}
	return &apisv1.ClusterSpecVersion{Version: state}, nil
}

// mayChange fills in what the person asking may do to of.
func (s *clusterInfraServiceImpl) mayChange(ctx context.Context, of client.Object, p *apisv1.ClusterSpecPublication) {
	edit, publish := s.may(ctx, "update"), s.may(ctx, "publish")
	if (edit || publish) && s.hubLetsChange(ctx, of) == nil {
		p.Editable, p.Publishable = edit, publish
	}
}

func publicationOf(p kvfleet.Publication) apisv1.ClusterSpecPublication {
	return apisv1.ClusterSpecPublication{Changed: p.Changed, Changes: specChangesOf(p.Changes), Publishing: p.Publishing, Problem: p.Problem}
}

func specChangesOf(all []kvfleet.SpecChange) []apisv1.ClusterSpecChange {
	var out []apisv1.ClusterSpecChange
	for _, c := range all {
		change := apisv1.ClusterSpecChange{Section: c.Section, Name: c.Name, Kind: c.Kind}
		for _, f := range c.Fields {
			change.Fields = append(change.Fields, apisv1.ClusterSpecFieldChange(f))
		}
		out = append(out, change)
	}
	return out
}

// planeParameters is what a plane's CUE parameter lists, and whether it is no more than a list of plain values.
func planeParameters(cue string) ([]apisv1.ClusterPlaneParameterToEdit, bool) {
	all, plain := kvfleet.PlaneParameters(cue)
	if all == nil {
		return nil, plain
	}
	out := make([]apisv1.ClusterPlaneParameterToEdit, len(all))
	for i, p := range all {
		out[i] = apisv1.ClusterPlaneParameterToEdit{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: p.Name, Type: p.Type, Required: p.Required, Description: p.Description}, Default: p.Default}
	}
	return out, plain
}

// parameterCUE is the CUE that planeParameters reads all back from.
func parameterCUE(all []apisv1.ClusterPlaneParameterToEdit) (string, error) {
	params := make([]kvfleet.PlaneParameter, len(all))
	for i, p := range all {
		params[i] = kvfleet.PlaneParameter{Name: p.Name, Type: p.Type, Required: p.Required, Description: p.Description, Default: p.Default}
	}
	cue, err := kvfleet.ParameterCUE(params)
	if err != nil {
		return "", bcode.ErrClusterSpecRequest.SetMessage(err.Error())
	}
	return cue, nil
}
