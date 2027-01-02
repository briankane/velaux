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

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/composition"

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

// compositionParts is the parts of the Application at key, as kubevela reads
// them from its root tracker. An Application not deployed yet has none.
func compositionParts(ctx context.Context, cli client.Client, key types.NamespacedName) ([]apisv1.CompositionPart, error) {
	app := &v1beta1.Application{}
	if err := cli.Get(ctx, key, app); err != nil {
		if apierrors.IsNotFound(err) {
			return []apisv1.CompositionPart{}, nil
		}
		return nil, err
	}
	recorded, err := composition.ReadParts(ctx, cli, app)
	if err != nil {
		return nil, err
	}
	parts := make([]apisv1.CompositionPart, 0, len(recorded))
	for _, r := range recorded {
		p := apisv1.CompositionPart{Path: r.Path, Component: r.Component, Cluster: r.Cluster, Namespace: r.Namespace,
			Type: r.Type, Settled: r.Settled, Healthy: r.Healthy, Failed: r.Failed, Message: r.Message,
			Children: r.Children, Orphan: r.Orphan, DriftHeld: r.DriftHeld}
		for _, rec := range r.Records {
			out := apisv1.CompositionRecord{Kind: rec.Kind, At: rec.At}
			if rec.ID != nil {
				if err := json.Unmarshal(rec.ID.Raw, &out.ID); err != nil {
					return nil, err
				}
			}
			p.Records = append(p.Records, out)
		}
		if r.Observed != nil {
			p.Observed = &apisv1.CompositionObservation{}
			if err := json.Unmarshal(r.Observed.Raw, p.Observed); err != nil {
				return nil, err
			}
		}
		parts = append(parts, p)
	}
	return parts, nil
}
