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
	"strconv"

	"github.com/Masterminds/semver/v3"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/apis/types"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/kubevela/velaux/pkg/server/infrastructure/kubevelagates"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// reconciliationSince is the first KubeVela whose controller honours the
// resync interval and workflow restart annotations.
var reconciliationSince = semver.MustParse("v1.11.0")

// workflowsSince is the first KubeVela whose controller runs a step's forEach
// and finds a workflowRef in the system namespace.
var workflowsSince = semver.MustParse("v1.12.0-alpha.1")

// operationsGate is the KubeVela feature gate that has its controller run
// Operations.
const operationsGate = "EnableOperations"

// clusterInfrastructureGate is the controller's gate for SpokeClusters and the blueprints they follow.
const clusterInfrastructureGate = "EnableClusterInfrastructure"

// applicationTemplatesGate is the controller's gate for Applications made from a template.
const applicationTemplatesGate = "EnableApplicationTemplates"

// controllerCapabilities is what the cluster's vela-core can do, read from its
// version the way an addon's system requirements are. A version that cannot
// be read, such as a branch build, an image by digest or a development chart's
// 0.1.0, is assumed to have every capability but Operations, cluster
// infrastructure and Application templates, which it has to report.
func controllerCapabilities(ctx context.Context, cli client.Client) apisv1.ControllerCapabilities {
	caps := apisv1.ControllerCapabilities{ReconcileInterval: true, WorkflowRestart: true, WorkflowLoops: true, GlobalSharedWorkflows: true, ApplicationTriggers: true}
	if cli == nil {
		return caps
	}
	gates := publishedGates(ctx, cli)
	caps.Operations = runs(cli, gates, operationsGate, v2alpha1.SchemeGroupVersion.WithKind("Operation"))
	caps.ClusterInfrastructure = runs(cli, gates, clusterInfrastructureGate, v1beta1.SchemeGroupVersion.WithKind(v1beta1.SpokeClusterKind))
	caps.ApplicationTemplates = runs(cli, gates, applicationTemplatesGate, templateView)
	caps.VelaCoreVersion = cachedKubeVelaVersion(ctx, cli, types.DefaultKubeVelaNS)
	v := readableVersion(caps.VelaCoreVersion)
	if v == nil {
		return caps
	}
	caps.ReconcileInterval = !v.LessThan(reconciliationSince)
	caps.WorkflowRestart = caps.ReconcileInterval
	caps.WorkflowLoops = !v.LessThan(workflowsSince)
	caps.GlobalSharedWorkflows = caps.WorkflowLoops
	caps.ApplicationTriggers = !v.LessThan(triggersSince)
	return caps
}

// publishedGates are the feature gates the controller says it runs with. The
// CRDs are installed whether or not a gate is on, so a controller that
// publishes none has every one off.
func publishedGates(ctx context.Context, cli client.Client) map[string]string {
	gates := &corev1.ConfigMap{}
	if err := cli.Get(ctx, client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: kubevelagates.ConfigMapName}, gates); err != nil {
		return nil
	}
	return gates.Data
}

// runs is whether gate is on and the API server has the kind it is for.
func runs(cli client.Client, gates map[string]string, gate string, kind schema.GroupVersionKind) bool {
	if on, err := strconv.ParseBool(gates[gate]); err != nil || !on {
		return false
	}
	_, err := cli.RESTMapper().RESTMapping(kind.GroupKind(), kind.Version)
	return err == nil
}

// needsReconciliation refuses a reconciliation setting the controller would
// not honour.
func needsReconciliation(ctx context.Context, cli client.Client, has func(apisv1.ControllerCapabilities) bool) error {
	return needsController(ctx, cli, reconciliationSince, has)
}

// needsWorkflows refuses a workflow feature the controller would not run.
func needsWorkflows(ctx context.Context, cli client.Client, has func(apisv1.ControllerCapabilities) bool) error {
	return needsController(ctx, cli, workflowsSince, has)
}

// needsController refuses what the controller lacks, naming the KubeVela that
// has it.
func needsController(ctx context.Context, cli client.Client, since *semver.Version, has func(apisv1.ControllerCapabilities) bool) error {
	caps := controllerCapabilities(ctx, cli)
	if has(caps) {
		return nil
	}
	return bcode.ErrNeedsNewerKubeVela.SetMessage(fmt.Sprintf(
		"this needs KubeVela %s or later; the cluster runs %s", since.Original(), caps.VelaCoreVersion))
}

// needsLoops refuses steps that loop where the controller cannot run them.
func needsLoops(ctx context.Context, cli client.Client, steps []apisv1.WorkflowStep) error {
	for _, step := range steps {
		if step.ForEach != nil {
			return needsWorkflows(ctx, cli, func(c apisv1.ControllerCapabilities) bool { return c.WorkflowLoops })
		}
	}
	return nil
}
