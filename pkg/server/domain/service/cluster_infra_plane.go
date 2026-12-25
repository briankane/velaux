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
	"regexp"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam"
	"github.com/oam-dev/kubevela/pkg/oam/clusterplane"
	"github.com/oam-dev/kubevela/pkg/oam/clusterrequires"
	"github.com/oam-dev/kubevela/pkg/workflow/operation"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// sourcePath is what a plane's properties read its sources by.
const sourcePath = "source."

// stepApplyComponent is the step type that applies one component, and waits for those it depends on.
const stepApplyComponent = "apply-component"

func (s *clusterInfraServiceImpl) ClusterPlaneDetail(ctx context.Context, name, plane string) (*apisv1.PlaneDetail, error) {
	return s.planeOf(ctx, func(f *fleet) (*v1beta1.SpokeCluster, error) { return f.find(name) }, plane)
}

func (s *clusterInfraServiceImpl) SharedInfrastructurePlane(ctx context.Context, namespace, name, plane string) (*apisv1.PlaneDetail, error) {
	return s.planeOf(ctx, func(f *fleet) (*v1beta1.SpokeCluster, error) { return f.findShared(namespace, name) }, plane)
}

func (s *clusterInfraServiceImpl) ActOnClusterPlane(ctx context.Context, name, plane string, act apisv1.PlaneWorkflowAct) error {
	sc, err := s.spoke(ctx, name)
	if err != nil {
		return err
	}
	return s.actOnPlane(ctx, sc, plane, act)
}

func (s *clusterInfraServiceImpl) ActOnSharedInfrastructurePlane(ctx context.Context, namespace, name, plane string, act apisv1.PlaneWorkflowAct) error {
	sc, err := s.oneShared(ctx, namespace, name)
	if err != nil {
		return err
	}
	return s.actOnPlane(ctx, sc, plane, act)
}

// planeApplications is the Applications that set up the planes of sc, by name.
func (s *clusterInfraServiceImpl) planeApplications(ctx context.Context, sc *v1beta1.SpokeCluster) (map[string]*v1beta1.Application, error) {
	var list v1beta1.ApplicationList
	if err := s.KubeClient.List(ctx, &list, client.InNamespace(sc.Namespace), client.HasLabels{labelMadeByPlane}); err != nil {
		return nil, clusterInfraError(err)
	}
	of := labelTriggerCluster
	if clusterrequires.IsShared(sc) {
		of = labelTriggerInfrastructure
	}
	out := map[string]*v1beta1.Application{}
	for i := range list.Items {
		app := &list.Items[i]
		// A name too long for a label is shortened in it, and then only the status has which are sc's.
		if app.Labels[of] == sc.Name || slices.ContainsFunc(sc.Status.Planes, func(p v1beta1.SpokeClusterPlane) bool {
			return p.Application == app.Name && p.Name == app.Labels[labelMadeByPlane]
		}) {
			out[app.Name] = app
		}
	}
	return out, nil
}

// planeApplication is the Application that sets p up, or nil where there is none.
func (s *clusterInfraServiceImpl) planeApplication(ctx context.Context, sc *v1beta1.SpokeCluster, p *v1beta1.SpokeClusterPlane) (*v1beta1.Application, error) {
	if p.Application == "" {
		return nil, nil
	}
	app := &v1beta1.Application{}
	err := s.KubeClient.Get(ctx, client.ObjectKey{Namespace: sc.Namespace, Name: p.Application}, app)
	switch {
	case apierrors.IsNotFound(err), err == nil && app.Labels[labelMadeByPlane] != p.Name:
		return nil, nil
	case err != nil:
		return nil, clusterInfraError(err)
	}
	return app, nil
}

func planeOn(sc *v1beta1.SpokeCluster, name string) (*v1beta1.SpokeClusterPlane, error) {
	for i := range sc.Status.Planes {
		if sc.Status.Planes[i].Name == name {
			return &sc.Status.Planes[i], nil
		}
	}
	return nil, bcode.ErrPlaneNotOnCluster
}

func (s *clusterInfraServiceImpl) planeOf(ctx context.Context, find func(*fleet) (*v1beta1.SpokeCluster, error), name string) (*apisv1.PlaneDetail, error) {
	f, err := s.fleet(ctx)
	if err != nil {
		return nil, err
	}
	sc, err := find(f)
	if err != nil {
		return nil, err
	}
	p, err := planeOn(sc, name)
	if err != nil {
		return nil, err
	}
	app, err := s.planeApplication(ctx, sc, p)
	if err != nil {
		return nil, err
	}
	var revisions v1beta1.ClusterPlaneRevisionList
	if err := s.KubeClient.List(ctx, &revisions, client.InNamespace(sc.Namespace)); err != nil {
		return nil, clusterInfraError(err)
	}
	published := byKey(revisions.Items)
	var written v1beta1.ClusterPlaneSpec
	if r := published[types.NamespacedName{Namespace: sc.Namespace, Name: f.planeRevision(sc, p)}]; r != nil {
		written = r.Spec.Plane
	}

	out := &apisv1.PlaneDetail{Name: p.Name, Revision: p.Revision, Phase: p.Phase, Message: p.Message, Namespace: sc.Namespace,
		Components: []apisv1.PlaneDetailComponent{}, Reads: f.planeReads(sc, p.Name, written, published)}
	components := written.Components
	var services []common.ApplicationComponentStatus
	if app != nil {
		out.Application = app.Name
		components = app.Spec.Components
		out.Workflow = planeWorkflow(app, written.Workflow)
		if ranPlane(app) {
			services = app.Status.Services
		}
	}
	for _, c := range components {
		shown := apisv1.PlaneDetailComponent{PlaneComponent: apisv1.PlaneComponent{Name: c.Name, Type: unpinned(c.Type), DependsOn: c.DependsOn}}
		if i := slices.IndexFunc(p.Components, func(x v1beta1.SpokeClusterPlaneComponent) bool { return x.Name == c.Name }); i >= 0 {
			shown.Phase, shown.Message = p.Components[i].Phase, p.Components[i].Message
		}
		if i := slices.IndexFunc(services, func(x common.ApplicationComponentStatus) bool { return x.Name == c.Name }); i >= 0 {
			for _, t := range services[i].Traits {
				shown.Traits = append(shown.Traits, apisv1.PlaneTrait{Type: ranDefinition(t.Type), Healthy: t.Healthy, Message: t.Message})
			}
		}
		out.Components = append(out.Components, shown)
	}
	for _, x := range written.Policies {
		out.Policies = append(out.Policies, apisv1.PlanePolicy{Name: x.Name, Type: x.Type})
	}
	return out, nil
}

// unpinned is typ without the version that publishing pinned it to.
func unpinned(typ string) string {
	name, _, _ := strings.Cut(typ, "@")
	return name
}

var atRevision = regexp.MustCompile(`-v\d+(\.\d+)*(-[0-9A-Za-z.-]+)?$`)

// ranDefinition is the name in an Application's status of a definition pinned to a version or a revision, without it.
func ranDefinition(name string) string { return atRevision.ReplaceAllString(name, "") }

// planeRevision is the revision of p that sc was sent or, before that, the one its blueprint has.
func (f *fleet) planeRevision(sc *v1beta1.SpokeCluster, p *v1beta1.SpokeClusterPlane) string {
	if rev := f.revisionOf(sc); p.Revision == "" && rev != nil {
		for _, x := range rev.Spec.Blueprint.Planes {
			if x.Name == p.Name {
				return x.Ref.Revision
			}
		}
	}
	return p.Revision
}

// ranPlane is whether the workflow in app's status is of the version app is at.
func ranPlane(app *v1beta1.Application) bool {
	w := app.Status.Workflow
	return w != nil && w.AppRevision == app.Annotations[oam.AnnotationPublishVersion]
}

// planeWorkflow is app's workflow. written is the plane's own, which has the conditions of its steps as they were published.
func planeWorkflow(app *v1beta1.Application, written *v1beta1.Workflow) *apisv1.PlaneWorkflow {
	spec := app.Spec.Workflow
	if spec == nil {
		return nil
	}
	out := &apisv1.PlaneWorkflow{Mode: string(workflowv1alpha1.WorkflowModeStep), Phase: workflowv1alpha1.WorkflowStateInitializing,
		Steps: []workflowv1alpha1.WorkflowStepStatus{}, Spec: []apisv1.PlaneWorkflowStep{}}
	if spec.Mode != nil {
		out.Mode = cmp.Or(string(spec.Mode.Steps), out.Mode)
	}
	var ran []workflowv1alpha1.WorkflowStepStatus
	var waits []common.WorkflowStepDependency
	if w := app.Status.Workflow; ranPlane(app) {
		out.Phase, out.Message, out.Suspend = cmp.Or(w.Phase, out.Phase), w.Message, w.Suspend
		if !w.StartTime.IsZero() {
			out.StartTime = w.StartTime.DeepCopy()
		}
		if !w.EndTime.IsZero() {
			out.EndTime = w.EndTime.DeepCopy()
		}
		ran, waits = w.Steps, w.Dependencies
	}
	out.Steps = append(out.Steps, withPending(spec.Steps, ran)...)

	conditions, names := map[string]string{}, map[string]bool{}
	if written != nil {
		eachStep(written.Steps, func(b wfTypesv1alpha1.WorkflowStepBase) { conditions[b.Name] = b.If })
	}
	eachStep(spec.Steps, func(b wfTypesv1alpha1.WorkflowStepBase) { names[b.Name] = true })
	base := func(b wfTypesv1alpha1.WorkflowStepBase) apisv1.PlaneWorkflowStepBase {
		shown := apisv1.PlaneWorkflowStepBase{Name: b.Name, Type: b.Type, If: conditions[b.Name], DependsOn: slices.Clone(b.DependsOn)}
		after := func(name string) {
			if names[name] && !slices.Contains(shown.DependsOn, name) {
				shown.DependsOn = append(shown.DependsOn, name)
			}
		}
		for _, name := range componentWaits(app.Spec.Components, b) {
			after(name)
		}
		for _, d := range waits {
			if d.Step == b.Name {
				after(d.DependsOn)
			}
		}
		return shown
	}
	for _, step := range spec.Steps {
		shown := apisv1.PlaneWorkflowStep{PlaneWorkflowStepBase: base(step.WorkflowStepBase)}
		for _, sub := range step.SubSteps {
			shown.SubSteps = append(shown.SubSteps, base(sub))
		}
		out.Spec = append(out.Spec, shown)
	}
	return out
}

// writtenWorkflow is the steps that a published plane is set up by.
func writtenWorkflow(plane v1beta1.ClusterPlaneSpec) *apisv1.ClusterPlaneWorkflow {
	workflow := &v1beta1.Workflow{Mode: &wfTypesv1alpha1.WorkflowExecuteMode{Steps: workflowv1alpha1.WorkflowModeDAG}}
	if plane.Workflow != nil {
		workflow = plane.Workflow.DeepCopy()
	}
	workflow.Steps = clusterplane.Steps(plane)
	shown := planeWorkflow(&v1beta1.Application{Spec: v1beta1.ApplicationSpec{Components: plane.Components, Workflow: workflow}}, workflow)
	return &apisv1.ClusterPlaneWorkflow{Mode: shown.Mode, Steps: shown.Spec}
}

func eachStep(steps []wfTypesv1alpha1.WorkflowStep, do func(wfTypesv1alpha1.WorkflowStepBase)) {
	for _, step := range steps {
		do(step.WorkflowStepBase)
		for _, sub := range step.SubSteps {
			do(sub)
		}
	}
}

// componentWaits is what the component that b applies depends on, which its step waits for when it runs.
func componentWaits(components []common.ApplicationComponent, b wfTypesv1alpha1.WorkflowStepBase) []string {
	if b.Type != stepApplyComponent || b.Properties == nil {
		return nil
	}
	var applies struct {
		Component string `json:"component"`
	}
	if json.Unmarshal(b.Properties.Raw, &applies) != nil {
		return nil
	}
	for _, c := range components {
		if c.Name == applies.Component {
			return c.DependsOn
		}
	}
	return nil
}

// withPending is ran in the order of steps and with the types they are written with, which a run can have others for, and with
// those that have not started. A pending step has its name for an id.
func withPending(steps []wfTypesv1alpha1.WorkflowStep, ran []workflowv1alpha1.WorkflowStepStatus) []workflowv1alpha1.WorkflowStepStatus {
	pending := func(b wfTypesv1alpha1.WorkflowStepBase) workflowv1alpha1.StepStatus {
		return workflowv1alpha1.StepStatus{ID: b.Name, Name: b.Name, Type: b.Type, Phase: workflowv1alpha1.WorkflowStepPhasePending}
	}
	var out []workflowv1alpha1.WorkflowStepStatus
	for _, step := range steps {
		at := workflowv1alpha1.WorkflowStepStatus{StepStatus: pending(step.WorkflowStepBase)}
		if i := slices.IndexFunc(ran, func(s workflowv1alpha1.WorkflowStepStatus) bool { return s.Name == step.Name }); i >= 0 {
			at = *ran[i].DeepCopy()
			at.Type = step.Type
		}
		// The sub-steps of a loop are its passes, which only its status has.
		if step.ForEach == nil {
			subs := at.SubStepsStatus
			at.SubStepsStatus = nil
			for _, sub := range step.SubSteps {
				one := pending(sub)
				if i := slices.IndexFunc(subs, func(s workflowv1alpha1.StepStatus) bool { return s.Name == sub.Name }); i >= 0 {
					one = subs[i]
					one.Type = sub.Type
				}
				at.SubStepsStatus = append(at.SubStepsStatus, one)
			}
		}
		out = append(out, at)
	}
	return out
}

// planeReadList is reads with one for each pair of ends.
type planeReadList []apisv1.PlaneRead

func (l *planeReadList) add(from, to apisv1.PlaneReadEnd, item apisv1.DataFlowItem) {
	i := slices.IndexFunc(*l, func(r apisv1.PlaneRead) bool { return r.From == from && r.To == to })
	if i < 0 {
		i, *l = len(*l), append(*l, apisv1.PlaneRead{From: from, To: to})
	}
	if at := &(*l)[i]; !slices.Contains(at.Items, item) {
		at.Items = append(at.Items, item)
	}
}

// planeReads is what the components of the plane name, as written, read on sc, and what its other planes read of them. What is
// read of a cluster that the blueprint requires is on the graph of clusters.
func (f *fleet) planeReads(sc *v1beta1.SpokeCluster, name string, written v1beta1.ClusterPlaneSpec, published planeRevisions) []apisv1.PlaneRead {
	outputs := map[string]map[string]string{}
	for _, p := range sc.Status.Planes {
		outputs[p.Name] = p.Outputs
	}
	var out planeReadList
	for _, r := range readsOf(written.Components) {
		to, item := apisv1.PlaneReadEnd{Component: r.component}, apisv1.DataFlowItem{Property: r.within(), Trait: r.trait}
		if path, ok := strings.CutPrefix(r.path, planesPath); ok {
			if parts := strings.Split(path, "."); len(parts) >= 2 {
				item.Read = strings.TrimPrefix(r.path, "context.")
				if v := outputs[parts[0]][parts[1]]; v != "" {
					item.Value = v
				}
				out.add(apisv1.PlaneReadEnd{Plane: parts[0]}, to, item)
			}
			continue
		}
		if path, ok := strings.CutPrefix(r.path, sourcePath); ok {
			source, _, _ := strings.Cut(path, ".")
			item.Read = r.path
			out.add(apisv1.PlaneReadEnd{Source: source}, to, item)
		}
	}

	own := make([]common.ApplicationComponent, 0, len(written.Components))
	for _, c := range written.Components {
		if c.Properties != nil {
			if raw, err := json.Marshal(forCluster(c, c.Properties.Raw)); err == nil {
				c.Properties = &runtime.RawExtension{Raw: raw}
			}
		}
		own = append(own, c)
	}
	for _, flow := range dataFlows(&v1beta1.Application{Spec: v1beta1.ApplicationSpec{Components: own}}) {
		for _, item := range flow.Items {
			out.add(apisv1.PlaneReadEnd{Component: flow.From.Name}, apisv1.PlaneReadEnd{Component: flow.To.Name}, item)
		}
	}

	from := map[string]string{}
	for _, o := range written.Outputs {
		from[o.Name] = o.ValueFrom.Component
	}
	for _, flow := range f.flows(sc, published) {
		if flow.From != (apisv1.PlaneFlowEnd{Of: sc.Name, Plane: name}) || flow.To.Of != sc.Name || flow.To.Plane == name {
			continue
		}
		for _, item := range flow.Items {
			shown := apisv1.DataFlowItem{Read: strings.TrimPrefix(item.Read, "context."), Property: item.Property}
			if item.Value != "" {
				shown.Value = item.Value
			}
			output, _, _ := strings.Cut(strings.TrimPrefix(item.Read, planesPath+name+"."), ".")
			if component := from[output]; component != "" {
				out.add(apisv1.PlaneReadEnd{Component: component}, apisv1.PlaneReadEnd{Plane: flow.To.Plane}, shown)
			}
		}
	}
	return out
}

func (s *clusterInfraServiceImpl) actOnPlane(ctx context.Context, sc *v1beta1.SpokeCluster, plane string, act apisv1.PlaneWorkflowAct) error {
	p, err := planeOn(sc, plane)
	if err != nil {
		return err
	}
	app, err := s.planeApplication(ctx, sc, p)
	if err != nil {
		return err
	}
	if app == nil || !ranPlane(app) {
		return bcode.ErrPlaneWorkflowNotStarted
	}
	w, do := app.Status.Workflow, operation.NewApplicationWorkflowOperator(s.KubeClient, nil, app)
	switch act {
	case apisv1.PlaneWorkflowResume:
		if !w.Suspend || w.Terminated {
			return bcode.ErrPlaneWorkflowNotWaiting
		}
		err = do.Resume(ctx)
	case apisv1.PlaneWorkflowRestart:
		err = do.Restart(ctx)
	case apisv1.PlaneWorkflowTerminate:
		if w.Terminated || w.Finished {
			return bcode.ErrWorkflowNotTerminable
		}
		err = do.Terminate(ctx)
	default:
		return bcode.ErrClusterRolloutRequest
	}
	if err != nil {
		return clusterInfraError(err)
	}
	return nil
}
