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
	"sort"
	"strings"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// annotationPlanPrefix pins a composition component to an approved plan:
// plan.composition.oam.dev/<component>: <cluster>=<hash>,...
const annotationPlanPrefix = "plan.composition.oam.dev/"

// ListCompositionParts is every composition part of the Application an
// environment deploys.
func (c *applicationServiceImpl) ListCompositionParts(ctx context.Context, appmodel *model.Application, envName string) ([]apisv1.CompositionPart, error) {
	key, err := c.deployedApplication(ctx, appmodel, envName)
	if err != nil {
		return nil, err
	}
	return compositionParts(ctx, c.KubeClient, key)
}

// ListCompositionPlans is every plan held for the Application an environment deploys.
func (c *applicationServiceImpl) ListCompositionPlans(ctx context.Context, appmodel *model.Application, envName string) ([]apisv1.HeldCompositionPlan, error) {
	key, err := c.deployedApplication(ctx, appmodel, envName)
	if err != nil {
		return nil, err
	}
	return compositionPlans(ctx, c.KubeClient, key)
}

// ApproveCompositionPlan approves the plan held for a component on a cluster.
func (c *applicationServiceImpl) ApproveCompositionPlan(ctx context.Context, appmodel *model.Application, envName, component string, req apisv1.ApproveCompositionPlanRequest) error {
	key, err := c.deployedApplication(ctx, appmodel, envName)
	if err != nil {
		return err
	}
	return approveCompositionPlan(ctx, c.KubeClient, key, component, req.Cluster, req.Planned)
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

// planSecretName is the Secret the controller keeps an Application's held plans in.
func planSecretName(app string) string { return app + "-composition-plan" }

// compositionPlans reads the held plans, ordered by component and cluster.
func compositionPlans(ctx context.Context, cli client.Client, key types.NamespacedName) ([]apisv1.HeldCompositionPlan, error) {
	sec := &corev1.Secret{}
	if err := cli.Get(ctx, types.NamespacedName{Namespace: key.Namespace, Name: planSecretName(key.Name)}, sec); err != nil {
		if apierrors.IsNotFound(err) {
			return []apisv1.HeldCompositionPlan{}, nil
		}
		return nil, err
	}
	plans := make([]apisv1.HeldCompositionPlan, 0, len(sec.Data))
	for name, b := range sec.Data {
		var p apisv1.HeldCompositionPlan
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, fmt.Errorf("plan %s: %w", name, err)
		}
		plans = append(plans, p)
	}
	sort.Slice(plans, func(i, j int) bool {
		if plans[i].Component != plans[j].Component {
			return plans[i].Component < plans[j].Component
		}
		return plans[i].Cluster < plans[j].Cluster
	})
	return plans, nil
}

// approveCompositionPlan pins the component on cluster to planned, which must
// be the plan held there now, keeping its pins on other clusters.
func approveCompositionPlan(ctx context.Context, cli client.Client, key types.NamespacedName, component, cluster, planned string) error {
	plans, err := compositionPlans(ctx, cli, key)
	if err != nil {
		return err
	}
	var held *apisv1.HeldCompositionPlan
	for i := range plans {
		if plans[i].Component == component && plans[i].Cluster == cluster {
			held = &plans[i]
		}
	}
	if held == nil {
		return bcode.ErrCompositionPlanNotHeld
	}
	if held.Planned != planned {
		return bcode.ErrCompositionPlanChanged
	}
	app := &v1beta1.Application{}
	if err := cli.Get(ctx, key, app); err != nil {
		if apierrors.IsNotFound(err) {
			return bcode.ErrApplicationNotDeployed
		}
		return err
	}
	name := annotationPlanPrefix + component
	pins := map[string]string{}
	for _, pin := range strings.Split(app.Annotations[name], ",") {
		if c, h, ok := strings.Cut(strings.TrimSpace(pin), "="); ok {
			pins[c] = h
		}
	}
	pins[cluster] = planned
	clusters := make([]string, 0, len(pins))
	for c := range pins {
		clusters = append(clusters, c)
	}
	sort.Strings(clusters)
	value := make([]string, 0, len(clusters))
	for _, c := range clusters {
		value = append(value, c+"="+pins[c])
	}
	joined := strings.Join(value, ",")
	return patchApplicationMetadata(ctx, cli, key, "annotations", name, &joined)
}
