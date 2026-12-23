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
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

// ListCompositionParts is every composition part of the Application an
// environment deploys.
func (c *applicationServiceImpl) ListCompositionParts(ctx context.Context, appmodel *model.Application, envName string) ([]apisv1.CompositionPart, error) {
	key, err := c.deployedApplication(ctx, appmodel, envName)
	if err != nil {
		return nil, err
	}
	return compositionParts(ctx, c.KubeClient, key)
}

// compositionParts reads the parts from the Application's root tracker,
// unstructured: compositions are fields of a KubeVela newer than the types
// this module is built with, and an older one has none.
func compositionParts(ctx context.Context, cli client.Client, key types.NamespacedName) ([]apisv1.CompositionPart, error) {
	rt := &unstructured.Unstructured{}
	rt.SetGroupVersionKind(v1beta1.SchemeGroupVersion.WithKind(v1beta1.ResourceTrackerKind))
	if err := cli.Get(ctx, types.NamespacedName{Name: key.Name + "-" + key.Namespace}, rt); err != nil {
		if apierrors.IsNotFound(err) {
			return []apisv1.CompositionPart{}, nil
		}
		return nil, err
	}
	raw, _, _ := unstructured.NestedSlice(rt.Object, "spec", "compositions")
	b, err := json.Marshal(raw)
	if err != nil {
		return nil, err
	}
	var entries []struct {
		Path, Cluster, Namespace, Type, Message string
		Settled, Healthy, Failed, Orphan        bool
		Records                                 []apisv1.CompositionRecord
		Observed                                *apisv1.CompositionObservation
		Children                                []struct{ Name string }
		DriftHold                               *struct{}
	}
	if err := json.Unmarshal(b, &entries); err != nil {
		return nil, err
	}
	parts := make([]apisv1.CompositionPart, 0, len(entries))
	for _, e := range entries {
		p := apisv1.CompositionPart{Path: e.Path, Component: strings.SplitN(e.Path, "/", 2)[0], Cluster: e.Cluster, Namespace: e.Namespace,
			Type: e.Type, Settled: e.Settled, Healthy: e.Healthy, Failed: e.Failed, Message: e.Message,
			Records: e.Records, Observed: e.Observed, Orphan: e.Orphan, DriftHeld: e.DriftHold != nil}
		for _, c := range e.Children {
			p.Children = append(p.Children, c.Name)
		}
		parts = append(parts, p)
	}
	return parts, nil
}
