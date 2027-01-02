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
	"math/rand"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/getkin/kin-openapi/openapi3"
	"golang.org/x/sync/errgroup"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/clients"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// ListOperationTemplates lists what the person may run on app, in each environment it is deployed to. They come from
// KubeVela's operationtemplates view, which answers for whoever asks. A hub that serves no views offers none.
func (o *operationServiceImpl) ListOperationTemplates(ctx context.Context, app *model.Application) (*apisv1.ListOperationTemplatesResponse, error) {
	where, err := o.places(ctx)
	if err != nil {
		return nil, err
	}
	var envs []*model.Env
	for _, env := range where.envs {
		if env.Project == app.Project && where.deployed(env.Name, app) != "" {
			envs = append(envs, env)
		}
	}
	offered := make([][]*apisv1.OperationTemplateBase, len(envs))
	failed := make([]bool, len(envs))
	calls := &errgroup.Group{}
	calls.SetLimit(operationCalls)
	for i, env := range envs {
		calls.Go(func() error {
			found, err := o.offered(ctx, env, where.deployed(env.Name, app))
			if err != nil {
				klog.Warningf("failed to list the operation templates of the environment %s: %s", env.Name, err.Error())
			}
			offered[i], failed[i] = found, err != nil
			return nil
		})
	}
	_ = calls.Wait()
	out := &apisv1.ListOperationTemplatesResponse{Templates: []*apisv1.OperationTemplateBase{}}
	for i, env := range envs {
		if failed[i] {
			out.Unreadable = append(out.Unreadable, env.Name)
		}
		out.Templates = append(out.Templates, offered[i]...)
	}
	return out, nil
}

// deployed is what app is called in the cluster in the environment, or empty where it is not bound to it.
func (p *operationPlaces) deployed(envName string, app *model.Application) string {
	for name, key := range p.apps[envName] {
		if key == app.PrimaryKey() {
			return name
		}
	}
	return ""
}

// offered are the templates that fit the Application called name in env, by name.
func (o *operationServiceImpl) offered(ctx context.Context, env *model.Env, name string) ([]*apisv1.OperationTemplateBase, error) {
	app := &v1beta1.Application{}
	if err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: env.Namespace, Name: name}, app); err != nil {
		return nil, client.IgnoreNotFound(err)
	}
	var out []*apisv1.OperationTemplateBase
	err := o.eachTemplate(ctx, env.Namespace, func(view *views.OperationTemplate, attach *v2alpha1.OperationAttach) {
		if base := templateBase(view, attach, env.Name, app); len(base.Targets) > 0 {
			out = append(out, base)
		}
	})
	if err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b *apisv1.OperationTemplateBase) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// eachTemplate gives do each template the person may run in namespace. A hub that serves no views has none.
func (o *operationServiceImpl) eachTemplate(ctx context.Context, namespace string, do func(*views.OperationTemplate, *v2alpha1.OperationAttach)) error {
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(views.SchemeGroupVersion.WithKind("OperationTemplateList"))
	if err := o.KubeClient.List(ctx, list, client.InNamespace(namespace)); err != nil {
		if meta.IsNoMatchError(err) || apierrors.IsNotFound(err) {
			return nil
		}
		return err
	}
	for _, item := range list.Items {
		view, attach, err := operationTemplateOf(item)
		if err != nil {
			return err
		}
		do(view, attach)
	}
	return nil
}

func operationTemplateOf(item unstructured.Unstructured) (*views.OperationTemplate, *v2alpha1.OperationAttach, error) {
	raw, err := item.MarshalJSON()
	if err != nil {
		return nil, nil, err
	}
	view, attach := &views.OperationTemplate{}, &v2alpha1.OperationAttach{}
	if err := json.Unmarshal(raw, view); err != nil {
		return nil, nil, err
	}
	if view.Spec.Attach != nil {
		if err := json.Unmarshal(view.Spec.Attach.Raw, attach); err != nil {
			return nil, nil, err
		}
	}
	return view, attach, nil
}

// templateBase is a template with what of app it fits. One that a change waits for is nobody's to run, and one with no
// target is not about an application.
func templateBase(view *views.OperationTemplate, attach *v2alpha1.OperationAttach, envName string, app *v1beta1.Application) *apisv1.OperationTemplateBase {
	base := &apisv1.OperationTemplateBase{ID: view.Name, Env: envName, Name: view.Spec.Name, Description: view.Spec.Description,
		Impact: view.Spec.Impact, StartSuspended: view.Spec.StartSuspended, StartDelay: view.Spec.StartDelay,
		SuspendTargetReconciliation: view.Spec.SuspendTargetReconciliation, RunOnce: attach.RunOnce}
	if attach.Hook != nil {
		return base
	}
	switch oamoperation.Scope(attach) {
	case v2alpha1.OperationAttachScopeApplication:
		if oamoperation.MatchesApplication(app, attach) == nil {
			base.Targets = append(base.Targets, apisv1.OperationTemplateTarget{})
		}
	case v2alpha1.OperationAttachScopeComponent:
		for _, c := range app.Spec.Components {
			if _, err := oamoperation.MatchComponent(app.Name, app.Spec.Components, c.Name, attach); err == nil {
				base.Targets = append(base.Targets, apisv1.OperationTemplateTarget{Component: c.Name, Type: c.Type})
			}
		}
	case v2alpha1.OperationAttachScopeNone:
	}
	if view.Spec.Approval != nil {
		approval := &v2alpha1.OperationApproval{}
		if err := json.Unmarshal(view.Spec.Approval.Raw, approval); err != nil {
			klog.Warningf("ignoring the approval of the operation template %s: %s", view.Name, err.Error())
		} else {
			base.Approval = approval
		}
	}
	return base
}

// runnable is a template that may be run on an application, or on one of its components, in an environment.
type runnable struct {
	env      *model.Env
	deployed *v1beta1.Application
	view     *views.OperationTemplate
	attach   *v2alpha1.OperationAttach
	base     *apisv1.OperationTemplateBase
}

// runnable reads a template as the person. One they may not run does not exist to them.
func (o *operationServiceImpl) runnable(ctx context.Context, app *model.Application, envName, id, component string) (*runnable, error) {
	env, name, err := o.placeOf(ctx, app, envName)
	if err != nil {
		return nil, err
	}
	deployed := &v1beta1.Application{}
	if err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: env.Namespace, Name: name}, deployed); err != nil {
		return nil, templateNotFound(err)
	}
	item := unstructured.Unstructured{}
	item.SetGroupVersionKind(views.SchemeGroupVersion.WithKind("OperationTemplate"))
	if err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: env.Namespace, Name: id}, &item); err != nil {
		return nil, templateNotFound(err)
	}
	view, attach, err := operationTemplateOf(item)
	if err != nil {
		return nil, err
	}
	base := templateBase(view, attach, env.Name, deployed)
	if !slices.ContainsFunc(base.Targets, func(t apisv1.OperationTemplateTarget) bool { return t.Component == component }) {
		return nil, bcode.ErrOperationTemplateNotExist
	}
	return &runnable{env: env, deployed: deployed, view: view, attach: attach, base: base}, nil
}

// DetailOperationTemplate is what running a template on app, or on one of its components, takes.
func (o *operationServiceImpl) DetailOperationTemplate(ctx context.Context, app *model.Application, envName, id, component string) (*apisv1.OperationTemplateDetail, error) {
	found, err := o.runnable(ctx, app, envName, id, component)
	if err != nil {
		return nil, err
	}
	out, err := templateDetail(found.view, found.base)
	if err != nil {
		return nil, err
	}
	if !found.attach.RunOnce {
		out.Clusters = o.clustersOf(ctx, found.deployed, component)
	}
	return out, nil
}

// templateDetail is what a template asks for and does. Where it runs is left to the caller.
func templateDetail(view *views.OperationTemplate, base *apisv1.OperationTemplateBase) (*apisv1.OperationTemplateDetail, error) {
	account, _, err := accountOf(view)
	if err != nil {
		return nil, err
	}
	out := &apisv1.OperationTemplateDetail{OperationTemplateBase: *base, Parallel: view.Spec.Parallel, Steps: view.Spec.Steps, Clusters: []apisv1.OperationCluster{}}
	if account.Name != "" {
		out.Account = account.String()
	}
	if out.Steps == nil {
		out.Steps = []views.OperationTemplateStep{}
	}
	if view.Spec.Schema != nil {
		form := &openapi3.Schema{}
		if err := form.UnmarshalJSON(view.Spec.Schema.Raw); err != nil {
			return nil, err
		}
		// The schema requires a parameter that has a default too.
		form.Required = nil
		for _, p := range view.Spec.Parameters {
			if p.Required {
				form.Required = append(form.Required, p.Name)
			}
		}
		out.UISchema = renderDefaultUISchema(form)
	}
	return out, nil
}

func templateNotFound(err error) error {
	if meta.IsNoMatchError(err) || apierrors.IsNotFound(err) || apierrors.IsForbidden(err) {
		return bcode.ErrOperationTemplateNotExist
	}
	return err
}

// placeOf is one of app's environments, and what app is called there.
func (o *operationServiceImpl) placeOf(ctx context.Context, app *model.Application, envName string) (*model.Env, string, error) {
	where, err := o.places(ctx)
	if err != nil {
		return nil, "", err
	}
	env, name := where.env(envName), where.deployed(envName, app)
	if env == nil || env.Project != app.Project || name == "" {
		return nil, "", bcode.ErrOperationTemplateNotExist
	}
	return env, name, nil
}

// clustersOf are the clusters app is in, or component of it, with the labels the platform shows to projects.
func (o *operationServiceImpl) clustersOf(ctx context.Context, app *v1beta1.Application, component string) []apisv1.OperationCluster {
	shown := map[string]views.DestinationSpec{}
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(views.SchemeGroupVersion.WithKind("DestinationList"))
	if err := o.KubeClient.List(ctx, list, client.InNamespace(app.Namespace)); err != nil {
		klog.V(4).Infof("cannot list the destinations of %s, so its clusters go without labels: %s", app.Namespace, err.Error())
	}
	for _, item := range list.Items {
		d := views.Destination{}
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(item.Object, &d); err == nil {
			shown[d.Spec.Cluster] = d.Spec
		}
	}
	out := []apisv1.OperationCluster{}
	for _, s := range app.Status.Services {
		name := s.Cluster
		if name == "" {
			name = multicluster.ClusterLocalName
		}
		if (component != "" && s.Name != component) || slices.ContainsFunc(out, func(c apisv1.OperationCluster) bool { return c.Name == name }) {
			continue
		}
		out = append(out, apisv1.OperationCluster{Name: name, Alias: shown[name].Alias, Labels: shown[name].Labels})
	}
	slices.SortFunc(out, func(a, b apisv1.OperationCluster) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// RunOperation creates an Operation on app as the person, so KubeVela's webhook decides whether they may.
func (o *operationServiceImpl) RunOperation(ctx context.Context, app *model.Application, request apisv1.RunOperationRequest) (*apisv1.OperationBase, error) {
	op, err := o.operationFor(ctx, app, request)
	if err != nil {
		return nil, err
	}
	if err := o.create(ctx, op); err != nil {
		return nil, err
	}
	return &apisv1.OperationBase{Operation: *op, Env: request.Env, AppName: app.PrimaryKey(), Project: app.Project, May: []v2alpha1.OperationAction{}}, nil
}

func (o *operationServiceImpl) create(ctx context.Context, op *v2alpha1.Operation) error {
	if err := o.KubeClient.Create(ctx, op); err != nil {
		if meta.IsNoMatchError(err) {
			return bcode.ErrOperationsNotServed
		}
		if isRefusal(err) {
			return bcode.ErrOperationRefused.SetMessage(runRefusal(err))
		}
		return err
	}
	op.ManagedFields = nil
	return nil
}

// CheckOperation is what KubeVela would say to an Operation, which is not created.
func (o *operationServiceImpl) CheckOperation(ctx context.Context, app *model.Application, request apisv1.RunOperationRequest) (*apisv1.OperationCheck, error) {
	op, err := o.operationFor(ctx, app, request)
	if err != nil {
		return nil, err
	}
	return o.check(ctx, op)
}

func (o *operationServiceImpl) check(ctx context.Context, op *v2alpha1.Operation) (*apisv1.OperationCheck, error) {
	ctx, warnings := clients.WithWarnings(ctx)
	err := o.KubeClient.Create(ctx, op, client.DryRunAll)
	switch {
	case err == nil:
		return &apisv1.OperationCheck{Clusters: op.Spec.Clusters, Warnings: warnings.List()}, nil
	case meta.IsNoMatchError(err):
		return nil, bcode.ErrOperationsNotServed
	case !isRefusal(err):
		return nil, err
	}
	why := refusalOf(err)
	return &apisv1.OperationCheck{Refused: runRefusal(err), OnlyParameters: strings.HasPrefix(why, "spec.parameters: "), Lacks: lacksOf(err)}, nil
}

// operationFor is the Operation request asks for, named as the vela CLI names one.
func (o *operationServiceImpl) operationFor(ctx context.Context, app *model.Application, request apisv1.RunOperationRequest) (*v2alpha1.Operation, error) {
	env, name, err := o.placeOf(ctx, app, request.Env)
	if err != nil {
		return nil, err
	}
	target := &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetApplication, Name: name}
	if request.Component != "" {
		target = &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetComponent, Name: request.Component, Application: name}
	}
	return operationOf(request, env.Namespace, target.Name, target)
}

// operationOf is request as an Operation in namespace, named after what it is on.
func operationOf(request apisv1.RunOperationRequest, namespace, on string, target *v2alpha1.OperationTarget) (*v2alpha1.Operation, error) {
	op := &v2alpha1.Operation{
		ObjectMeta: metav1.ObjectMeta{Namespace: namespace,
			Name: oamoperation.RunName(request.Template, &v2alpha1.OperationTarget{Name: on}, time.Now(), fmt.Sprintf("%04x", rand.Intn(1<<16)))}, //nolint:gosec // it only tells two runs of a day apart
		Spec: v2alpha1.OperationSpec{Template: request.Template, Target: target, Clusters: request.Clusters},
	}
	if len(request.Parameters) > 0 {
		raw, err := json.Marshal(request.Parameters)
		if err != nil {
			return nil, err
		}
		op.Spec.Parameters = &runtime.RawExtension{Raw: raw}
	}
	if request.TTLSeconds != nil || request.DeleteFailed {
		op.Spec.Retention = &v2alpha1.OperationRetention{TTLSecondsAfterFinished: request.TTLSeconds, OnFailure: v2alpha1.OperationFailureRetain}
		if request.DeleteFailed {
			op.Spec.Retention.OnFailure = v2alpha1.OperationFailureDelete
		}
	}
	return op, nil
}

// specField is where in an Operation the API server says something is wrong, which the form shows its own way.
var specField = regexp.MustCompile(`\bspec\.(template|target|clusters(\[\d+\])?|parameters): (Forbidden|Invalid value|Not found): `)

// runRefusal is why KubeVela refused to create an Operation, in its own words.
func runRefusal(err error) string {
	why := specField.ReplaceAllString(refusalOf(err), "")
	// What is not found is quoted, a sentence too.
	if plain, err := strconv.Unquote(why); err == nil {
		return plain
	}
	return why
}

// runsAs is how KubeVela's sentence names the account a template runs as, and where it lacks access. Its causes don't.
var runsAs = regexp.MustCompile(`^spec\.template: Forbidden: OperationTemplate \S+ runs as (\S+), which may not in (\S+): `)

// lacksOf is what KubeVela says the account a template runs as may not do, if that is why it refused.
func lacksOf(err error) *apisv1.OperationLacks {
	lacks := &apisv1.OperationLacks{}
	for _, c := range causesOf(err) {
		if c.Type == string(oamoperation.CauseLacksAccess) {
			lacks.Access = append(lacks.Access, c.Message)
		}
	}
	if len(lacks.Access) == 0 {
		return nil
	}
	if m := runsAs.FindStringSubmatch(refusalOf(err)); m != nil {
		lacks.RunsAs, lacks.Namespace = m[1], m[2]
	}
	return lacks
}
