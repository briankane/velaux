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

	"github.com/Masterminds/semver/v3"
	"github.com/kubevela/kube-trigger/pkg/engine"
	workflowv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/apptrigger"
	"github.com/oam-dev/kubevela/pkg/oam"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// triggersSince is the first KubeVela that runs an Application's spec.triggers.
var triggersSince = semver.MustParse("v1.13.0-alpha.0")

// ListAppTriggers lists the application's spec.triggers, in the order they are declared.
func (c *applicationServiceImpl) ListAppTriggers(_ context.Context, app *model.Application) []v1beta1.ApplicationTrigger {
	out := make([]v1beta1.ApplicationTrigger, 0, len(app.Triggers))
	return append(out, app.Triggers...)
}

// DetailAppTrigger is one of the application's spec.triggers.
func (c *applicationServiceImpl) DetailAppTrigger(_ context.Context, app *model.Application, name string) (*v1beta1.ApplicationTrigger, error) {
	i := appTriggerIndex(app, name)
	if i < 0 {
		return nil, bcode.ErrAppTriggerNotExist
	}
	t := app.Triggers[i]
	return &t, nil
}

// CreateAppTrigger appends a trigger, refused as KubeVela's admission would refuse it.
func (c *applicationServiceImpl) CreateAppTrigger(ctx context.Context, app *model.Application, t v1beta1.ApplicationTrigger) (*v1beta1.ApplicationTrigger, error) {
	if err := needsController(ctx, c.KubeClient, triggersSince, func(caps apisv1.ControllerCapabilities) bool { return caps.ApplicationTriggers }); err != nil {
		return nil, err
	}
	if appTriggerIndex(app, t.Name) >= 0 {
		return nil, bcode.ErrAppTriggerExist
	}
	if err := c.checkAppTrigger(ctx, app, t); err != nil {
		return nil, err
	}
	app.Triggers = append(app.Triggers, t)
	if err := c.Store.Put(ctx, app); err != nil {
		return nil, err
	}
	return &t, nil
}

// UpdateAppTrigger replaces a trigger, keeping its name.
func (c *applicationServiceImpl) UpdateAppTrigger(ctx context.Context, app *model.Application, name string, t v1beta1.ApplicationTrigger) (*v1beta1.ApplicationTrigger, error) {
	i := appTriggerIndex(app, name)
	if i < 0 {
		return nil, bcode.ErrAppTriggerNotExist
	}
	if err := needsController(ctx, c.KubeClient, triggersSince, func(caps apisv1.ControllerCapabilities) bool { return caps.ApplicationTriggers }); err != nil {
		return nil, err
	}
	t.Name = name
	if err := c.checkAppTrigger(ctx, app, t); err != nil {
		return nil, err
	}
	app.Triggers[i] = t
	if err := c.Store.Put(ctx, app); err != nil {
		return nil, err
	}
	return &t, nil
}

// DeleteAppTrigger removes a trigger from the application.
func (c *applicationServiceImpl) DeleteAppTrigger(ctx context.Context, app *model.Application, name string) error {
	i := appTriggerIndex(app, name)
	if i < 0 {
		return bcode.ErrAppTriggerNotExist
	}
	app.Triggers = append(app.Triggers[:i], app.Triggers[i+1:]...)
	return c.Store.Put(ctx, app)
}

func appTriggerIndex(app *model.Application, name string) int {
	for i, t := range app.Triggers {
		if t.Name == name {
			return i
		}
	}
	return -1
}

// checkAppTrigger refuses t as KubeVela's admission would, but for what
// depends on where the application deploys: the kinds its namespace allows,
// which admission checks when it is deployed. Every VelaUX deploy sets a
// publishVersion, so the actions that need one may be chosen, and deploys
// one of the application's workflows, so a step must be in one of them, and a
// component to restart one of its components.
func (c *applicationServiceImpl) checkAppTrigger(ctx context.Context, app *model.Application, t v1beta1.ApplicationTrigger) error {
	if errs := validation.IsDNS1123Label(t.Name); len(errs) > 0 {
		return bcode.ErrInvalidAppTrigger.SetMessage("name: " + strings.Join(errs, "; "))
	}
	cr := &v1beta1.Application{
		ObjectMeta: metav1.ObjectMeta{Name: app.Name, Annotations: map[string]string{oam.AnnotationPublishVersion: "1"}},
		Spec:       v1beta1.ApplicationSpec{Triggers: []v1beta1.ApplicationTrigger{t}},
	}
	steps, err := c.workflowSteps(ctx, app)
	if err != nil {
		return err
	}
	if len(steps) > 0 {
		cr.Spec.Workflow = &v1beta1.Workflow{Steps: steps}
	}
	components, err := c.Store.List(ctx, &model.ApplicationComponent{AppPrimaryKey: app.PrimaryKey()}, &datastore.ListOptions{})
	if err != nil {
		return err
	}
	for _, e := range components {
		comp := e.(*model.ApplicationComponent)
		cr.Spec.Components = append(cr.Spec.Components, common.ApplicationComponent{Name: comp.Name, Type: comp.Type})
	}
	s := apptrigger.DefaultSettings()
	if t.Source.Properties != nil {
		var r struct {
			APIVersion string `json:"apiVersion"`
			Kind       string `json:"kind"`
			Namespace  string `json:"namespace"`
		}
		if json.Unmarshal(t.Source.Properties.Raw, &r) == nil {
			if r.Kind != "" {
				s.Kinds = append(s.Kinds, schema.FromAPIVersionAndKind(r.APIVersion, r.Kind))
			}
			cr.Namespace = r.Namespace
		}
	}
	s.Sources = apptrigger.DefinitionSources{Client: c.KubeClient}
	b := apptrigger.Build(ctx, cr, s, func(v1beta1.ApplicationTriggerAction) (engine.Action, error) {
		return engine.ActionFunc(nil), nil
	}, nil)
	if errs := b.Errors(); len(errs) > 0 {
		return bcode.ErrInvalidAppTrigger.SetMessage(errs.ToAggregate().Error())
	}
	return nil
}

// workflowSteps are the steps of every workflow the application has, by name.
func (c *applicationServiceImpl) workflowSteps(ctx context.Context, app *model.Application) ([]workflowv1alpha1.WorkflowStep, error) {
	workflows, err := c.Store.List(ctx, &model.Workflow{AppPrimaryKey: app.PrimaryKey()}, &datastore.ListOptions{})
	if err != nil {
		return nil, err
	}
	var steps []workflowv1alpha1.WorkflowStep
	for _, w := range workflows {
		for _, st := range w.(*model.Workflow).Steps {
			step := workflowv1alpha1.WorkflowStep{WorkflowStepBase: workflowv1alpha1.WorkflowStepBase{Name: st.Name}}
			for _, sub := range st.SubSteps {
				step.SubSteps = append(step.SubSteps, workflowv1alpha1.WorkflowStepBase{Name: sub.Name})
			}
			steps = append(steps, step)
		}
	}
	return steps, nil
}
