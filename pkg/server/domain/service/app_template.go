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
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	k8sschema "k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/multicluster"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	velauxtenancy "github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// The hub's views of what a project may install, where to, and what an Application would make.
var (
	templateView    = k8sschema.GroupVersionKind{Group: views.GroupName, Version: "v1alpha1", Kind: "Template"}
	destinationView = k8sschema.GroupVersionKind{Group: views.GroupName, Version: "v1alpha1", Kind: "Destination"}
	renderView      = k8sschema.GroupVersionKind{Group: views.GroupName, Version: "v1alpha1", Kind: "Render"}
)

// AppTemplateService installs Application templates in projects. What a project may install, and what an install would
// make, is the hub's own answer.
type AppTemplateService interface {
	ListAppTemplates(ctx context.Context, project string) ([]apisv1.AppTemplate, error)
	// DetailAppTemplate is a template at version, or at its newest release.
	DetailAppTemplate(ctx context.Context, project, name, version string) (*apisv1.AppTemplateDetail, error)
	// PreviewAppTemplate says what req would make, or why it is refused, and writes nothing.
	PreviewAppTemplate(ctx context.Context, project, name string, req apisv1.InstallAppTemplateRequest) (*apisv1.AppTemplatePreview, error)
	InstallAppTemplate(ctx context.Context, project, name string, req apisv1.InstallAppTemplateRequest) (*apisv1.InstallAppTemplateResponse, error)

	// TemplateOfApplication is the template app is made from, with its parameters in the form of version, or of the version it
	// runs. With revision they are what that revision of app had.
	TemplateOfApplication(ctx context.Context, app *model.Application, version, revision string) (*apisv1.ApplicationTemplateDetail, error)
	// PreviewTemplateChange says what req would change, or why it is refused, and writes nothing.
	PreviewTemplateChange(ctx context.Context, app *model.Application, req apisv1.ChangeApplicationTemplateRequest) (*apisv1.ApplicationTemplateChange, error)
	ChangeApplicationTemplate(ctx context.Context, app *model.Application, req apisv1.ChangeApplicationTemplateRequest) (*apisv1.InstallAppTemplateResponse, error)

	// ListPublishedAppTemplates are the hub's templates, who may install each and how many have been.
	ListPublishedAppTemplates(ctx context.Context) ([]apisv1.PublishedAppTemplate, error)
	DetailPublishedAppTemplate(ctx context.Context, name string) (*apisv1.PublishedAppTemplateDetail, error)
	// ListAppTemplateRegistries names the registries set up for addons and for crates.
	ListAppTemplateRegistries(ctx context.Context) ([]string, error)
	ListRegistryAppTemplates(ctx context.Context, registry string) ([]apisv1.RegistryAppTemplate, error)
	// CheckAppTemplatePublish says what publishing req would do, and writes nothing.
	CheckAppTemplatePublish(ctx context.Context, req apisv1.PublishAppTemplateRequest) (*apisv1.AppTemplatePublishCheck, error)
	PublishAppTemplate(ctx context.Context, req apisv1.PublishAppTemplateRequest) (*apisv1.PublishAppTemplateResponse, error)
}

type appTemplateServiceImpl struct {
	Store datastore.DataStore `inject:"datastore"`
	// KubeClient acts as the signed-in person, and ServerKubeClient as VelaUX.
	KubeClient       client.Client `inject:"kubeClient"`
	ServerKubeClient client.Client `inject:"serverKubeClient"`
}

// NewAppTemplateService installs Application templates.
func NewAppTemplateService() AppTemplateService { return &appTemplateServiceImpl{} }

// RefuseFromTemplate says why an application made from t is not edited here.
func RefuseFromTemplate(t *v1beta1.ApplicationTemplateRef) error {
	return bcode.ErrApplicationFromTemplate.SetMessage(fmt.Sprintf(
		"this application is made from the template %s %s, which decides what is in it", t.Name, t.Version))
}

// place is a namespace of a project that Applications are written in, and where they can go from there.
type place struct {
	apisv1.AppTemplatePlace
	namespace string
	to        []views.DestinationSpec
}

// places are where project's Applications can be written: its own namespace with Tenants on, else each of its envs.
func (s *appTemplateServiceImpl) places(ctx context.Context, project string) ([]place, error) {
	if ts, ok := s.Store.(*velauxtenancy.Store); ok {
		namespace, err := ts.ClaimedNamespace(ctx, project)
		if err != nil || namespace == "" {
			return nil, err
		}
		to, err := s.destinations(ctx, namespace)
		if err != nil {
			return nil, err
		}
		p := place{namespace: namespace, to: to}
		for _, d := range to {
			p.Destinations = append(p.Destinations, apisv1.AppTemplateDestination{Name: destinationName(d), Cluster: d.Cluster, Alias: d.Alias, Namespace: d.Env})
		}
		return []place{p}, nil
	}
	envs, err := s.Store.List(ctx, &model.Env{Project: project}, nil)
	if err != nil {
		return nil, err
	}
	out := make([]place, 0, len(envs))
	for _, e := range envs {
		env := e.(*model.Env)
		p := place{AppTemplatePlace: apisv1.AppTemplatePlace{Env: env.Name, Alias: env.Alias}, namespace: env.Namespace}
		for _, name := range env.Targets {
			target := &model.Target{Name: name}
			if err := s.Store.Get(ctx, target); err != nil {
				return nil, fmt.Errorf("cannot tell where environment %s goes: %w", env.Name, err)
			}
			if target.Cluster != nil {
				p.to = append(p.to, views.DestinationSpec{Cluster: target.Cluster.ClusterName, Env: cmp.Or(target.Cluster.Namespace, env.Namespace)})
			}
		}
		out = append(out, p)
	}
	return out, nil
}

func destinationName(d views.DestinationSpec) string { return d.Cluster + "." + d.Env }

// destinations are where the hub lets the project holding namespace deploy.
func (s *appTemplateServiceImpl) destinations(ctx context.Context, namespace string) ([]views.DestinationSpec, error) {
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(destinationView.GroupVersion().WithKind(destinationView.Kind + "List"))
	if err := s.ServerKubeClient.List(ctx, list, client.InNamespace(namespace)); err != nil {
		if apierrors.IsNotFound(err) || meta.IsNoMatchError(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("cannot tell where the project may deploy: %w", err)
	}
	out := make([]views.DestinationSpec, 0, len(list.Items))
	for i := range list.Items {
		var d views.Destination
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &d); err != nil {
			return nil, err
		}
		out = append(out, d.Spec)
	}
	return out, nil
}

// hubNamespace is the namespace the hub is asked about project's templates in, or "" where it has none.
func (s *appTemplateServiceImpl) hubNamespace(ctx context.Context, project string) (string, error) {
	if ts, ok := s.Store.(*velauxtenancy.Store); ok {
		return ts.ClaimedNamespace(ctx, project)
	}
	envs, err := s.Store.List(ctx, &model.Env{Project: project}, nil)
	if err != nil || len(envs) == 0 {
		return "", err
	}
	return envs[0].(*model.Env).Namespace, nil
}

// templatesUnread is an error of the templates view, as the page tells it.
func templatesUnread(err error) error {
	switch {
	case meta.IsNoMatchError(err):
		return bcode.ErrAppTemplatesNotServed
	case apierrors.IsNotFound(err):
		return bcode.ErrAppTemplateNotFound
	}
	return fmt.Errorf("cannot tell which templates the project may install: %w", err)
}

func (s *appTemplateServiceImpl) ListAppTemplates(ctx context.Context, project string) ([]apisv1.AppTemplate, error) {
	out := []apisv1.AppTemplate{}
	namespace, err := s.hubNamespace(ctx, project)
	if err != nil || namespace == "" {
		return out, err
	}
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(templateView.GroupVersion().WithKind(templateView.Kind + "List"))
	if err := s.ServerKubeClient.List(ctx, list, client.InNamespace(namespace)); err != nil {
		if apierrors.IsNotFound(err) {
			return out, nil
		}
		return nil, templatesUnread(err)
	}
	for i := range list.Items {
		var t views.Template
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &t); err != nil {
			return nil, err
		}
		out = append(out, appTemplate(t.Spec))
	}
	slices.SortFunc(out, func(a, b apisv1.AppTemplate) int {
		return cmp.Compare(strings.ToLower(cmp.Or(a.Title, a.Name)), strings.ToLower(cmp.Or(b.Title, b.Name)))
	})
	return out, nil
}

func appTemplate(t views.TemplateSpec) apisv1.AppTemplate {
	return apisv1.AppTemplate{Name: t.Name, Title: t.Title, Description: t.Description, Category: t.Category, Tags: t.Tags, Icon: t.Icon,
		Version: t.Version, Versions: t.Versions}
}

// hubTemplate is the hub's view of name for the project in namespace, at version or its newest release.
func (s *appTemplateServiceImpl) hubTemplate(ctx context.Context, namespace, name, version string) (*views.Template, *unstructured.Unstructured, error) {
	if namespace == "" {
		return nil, nil, bcode.ErrAppTemplateNotFound
	}
	key := client.ObjectKey{Namespace: namespace, Name: "vela-system." + name}
	if version != "" {
		key.Name += "-v" + version
	}
	u := &unstructured.Unstructured{}
	u.SetGroupVersionKind(templateView)
	if err := s.ServerKubeClient.Get(ctx, key, u); err != nil {
		return nil, nil, templatesUnread(err)
	}
	t := &views.Template{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, t); err != nil {
		return nil, nil, err
	}
	return t, u, nil
}

func (s *appTemplateServiceImpl) DetailAppTemplate(ctx context.Context, project, name, version string) (*apisv1.AppTemplateDetail, error) {
	namespace, err := s.hubNamespace(ctx, project)
	if err != nil {
		return nil, err
	}
	t, u, err := s.hubTemplate(ctx, namespace, name, version)
	if err != nil {
		return nil, err
	}
	places, err := s.places(ctx, project)
	if err != nil {
		return nil, err
	}
	out := &apisv1.AppTemplateDetail{AppTemplate: appTemplate(t.Spec), Readme: t.Spec.Readme, Places: make([]apisv1.AppTemplatePlace, len(places))}
	for i := range places {
		out.Places[i] = places[i].AppTemplatePlace
	}
	out.UISchema, err = templateForm(t, u)
	return out, err
}

// templateForm is what asks for t's parameters, or nil where it takes none. The hub's own form keeps the template's +ui
// hints; a hub without one still says what the parameters are.
func templateForm(t *views.Template, u *unstructured.Unstructured) (json.RawMessage, error) {
	if form, found, _ := unstructured.NestedFieldNoCopy(u.Object, "spec", "uiSchema"); found && form != nil {
		return json.Marshal(form)
	}
	if t.Spec.Schema == nil || len(t.Spec.Schema.Raw) == 0 {
		return nil, nil
	}
	params := &openapi3.Schema{}
	if err := json.Unmarshal(t.Spec.Schema.Raw, params); err != nil {
		return nil, fmt.Errorf("the parameters of template %s could not be read: %w", t.Spec.Name, err)
	}
	return json.Marshal(renderDefaultUISchema(params))
}

// configNamespace is where project's Configs are, for an Application written at p.
func (s *appTemplateServiceImpl) configNamespace(ctx context.Context, project string, p place) (string, error) {
	if p.Env == "" {
		return p.namespace, nil
	}
	return s.projectNamespace(ctx, project)
}

// projectNamespace is where VelaUX keeps project's own objects, with Tenants off.
func (s *appTemplateServiceImpl) projectNamespace(ctx context.Context, project string) (string, error) {
	m := &model.Project{Name: project}
	if err := s.Store.Get(ctx, m); err != nil {
		return "", err
	}
	return m.GetNamespace(), nil
}

// application is the Application req asks for, and what is said once it is made. Its template is one the hub lists for the project.
func (s *appTemplateServiceImpl) application(ctx context.Context, project, name string, req apisv1.InstallAppTemplateRequest) (*v1beta1.Application, *apisv1.InstallAppTemplateResponse, error) {
	places, err := s.places(ctx, project)
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(places, func(p place) bool { return p.Env == req.Env })
	if i < 0 {
		return nil, nil, bcode.ErrAppTemplatePlace
	}
	at := places[i]
	t, _, err := s.hubTemplate(ctx, at.namespace, name, req.Version)
	if err != nil {
		return nil, nil, err
	}
	to := at.to
	if at.Env == "" {
		if to = nil; len(req.Destinations) > 0 {
			for _, asked := range req.Destinations {
				j := slices.IndexFunc(at.to, func(d views.DestinationSpec) bool { return destinationName(d) == asked })
				if j < 0 {
					return nil, nil, bcode.ErrAppTemplatePlace
				}
				to = append(to, at.to[j])
			}
		}
	}
	policies, err := placementPolicies(at.namespace, to)
	if err != nil {
		return nil, nil, err
	}
	app := &v1beta1.Application{
		TypeMeta:   metav1.TypeMeta{APIVersion: v1beta1.SchemeGroupVersion.String(), Kind: v1beta1.ApplicationKind},
		ObjectMeta: metav1.ObjectMeta{Namespace: at.namespace, Name: req.Name},
		Spec:       v1beta1.ApplicationSpec{Template: &v1beta1.ApplicationTemplateRef{Name: t.Spec.Name, Version: t.Spec.Version}, Policies: policies},
	}
	if len(req.Parameters) > 0 {
		raw, err := json.Marshal(req.Parameters)
		if err != nil {
			return nil, nil, err
		}
		app.Spec.Parameters = &runtime.RawExtension{Raw: raw}
	}
	configs, err := s.configNamespace(ctx, project, at)
	if err != nil {
		return nil, nil, err
	}
	made := &apisv1.InstallAppTemplateResponse{Name: app.Name, Namespace: app.Namespace, ConfigNamespace: configs}
	for _, d := range to {
		made.RunsIn = append(made.RunsIn, apisv1.ClusterTarget{ClusterName: d.Cluster, Namespace: d.Env})
	}
	if len(to) == 0 {
		made.RunsIn = []apisv1.ClusterTarget{{ClusterName: multicluster.ClusterLocalName, Namespace: app.Namespace}}
	}
	return app, made, nil
}

// placementPolicies are the topology policies that send an Application of namespace to each destination, one for each
// namespace it goes to.
func placementPolicies(namespace string, to []views.DestinationSpec) ([]v1beta1.AppPolicy, error) {
	clusters, order := map[string][]string{}, []string(nil)
	for _, d := range to {
		if clusters[d.Env] == nil {
			order = append(order, d.Env)
		}
		if !slices.Contains(clusters[d.Env], d.Cluster) {
			clusters[d.Env] = append(clusters[d.Env], d.Cluster)
		}
	}
	var out []v1beta1.AppPolicy
	for _, ns := range order {
		name, spec := "placement", v1alpha1.TopologyPolicySpec{Placement: v1alpha1.Placement{Clusters: clusters[ns]}}
		if ns != namespace {
			name, spec.Namespace = "placement-"+ns, ns
		}
		raw, err := json.Marshal(spec)
		if err != nil {
			return nil, err
		}
		out = append(out, v1beta1.AppPolicy{Name: name, Type: v1alpha1.TopologyPolicyType, Properties: &runtime.RawExtension{Raw: raw}})
	}
	return out, nil
}

var (
	// webhookSays is what comes before the words of one of KubeVela's webhooks, and requestUID how they end.
	webhookSays = regexp.MustCompile(`(?s)^admission webhook ".*?" denied the request: `)
	requestUID  = regexp.MustCompile(`\.? \(requestUID=[^)]*\)\s*$`)
	// onlyProblem is how one lists a single problem, with the field it is in.
	onlyProblem = regexp.MustCompile(`^\s*1\) "[^"]*": `)
)

// refusal is why the hub refuses an Application, or "" for an error that is not a refusal.
func refusal(err error) string {
	var status apierrors.APIStatus
	if !errors.As(err, &status) || status.Status().Code < 400 || status.Status().Code >= 500 {
		return ""
	}
	says := status.Status().Message
	if !webhookSays.MatchString(says) {
		return says
	}
	says = requestUID.ReplaceAllString(webhookSays.ReplaceAllString(says, ""), "")
	if !strings.Contains(says, "\n  2) ") {
		says = onlyProblem.ReplaceAllString(says, "")
	}
	return says
}

func (s *appTemplateServiceImpl) PreviewAppTemplate(ctx context.Context, project, name string, req apisv1.InstallAppTemplateRequest) (*apisv1.AppTemplatePreview, error) {
	app, _, err := s.application(ctx, project, name, req)
	if err != nil {
		return nil, err
	}
	if err := s.KubeClient.Create(ctx, app.DeepCopy(), client.DryRunAll); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return &apisv1.AppTemplatePreview{Refused: bcode.ErrAppTemplateNameTaken.Message}, nil
		}
		if why := refusal(err); why != "" {
			return &apisv1.AppTemplatePreview{Refused: why}, nil
		}
		return nil, err
	}
	made, err := s.render(ctx, app)
	if err != nil {
		// The Application is admitted, so it can be installed all the same.
		klog.Warningf("cannot say what an install of template %s makes: %s", name, err.Error())
		return &apisv1.AppTemplatePreview{Unknown: true}, nil
	}
	out := &apisv1.AppTemplatePreview{Objects: []apisv1.AppTemplateObject{}}
	for _, o := range made {
		out.Objects = append(out.Objects, o.AppTemplateObject)
	}
	return out, nil
}

// renderedObject is an object the hub renders, with what is in it kept to compare.
type renderedObject struct {
	apisv1.AppTemplateObject
	key  string
	body interface{}
}

// render is what the hub says app makes.
func (s *appTemplateServiceImpl) render(ctx context.Context, app *v1beta1.Application) ([]renderedObject, error) {
	spec, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&app.Spec)
	if err != nil {
		return nil, err
	}
	render := &unstructured.Unstructured{Object: map[string]interface{}{"spec": spec}}
	render.SetGroupVersionKind(renderView)
	render.SetNamespace(app.Namespace)
	render.SetName(app.Name)
	if err := s.KubeClient.Create(ctx, render); err != nil {
		return nil, err
	}
	made := &views.Render{}
	if err := runtime.DefaultUnstructuredConverter.FromUnstructured(render.Object, made); err != nil {
		return nil, err
	}
	var out []renderedObject
	for _, o := range made.Status.Objects {
		u := &unstructured.Unstructured{}
		if json.Unmarshal(o.Object.Raw, &u.Object) != nil || u.GetKind() == "" {
			continue
		}
		out = append(out, renderedObject{
			AppTemplateObject: apisv1.AppTemplateObject{Kind: u.GetKind(), Name: u.GetName(), Component: o.Component},
			key:               strings.Join([]string{o.Component, u.GetAPIVersion(), u.GetKind(), u.GetNamespace(), u.GetName()}, "/"),
			body:              u.Object,
		})
	}
	return out, nil
}

func (s *appTemplateServiceImpl) InstallAppTemplate(ctx context.Context, project, name string, req apisv1.InstallAppTemplateRequest) (*apisv1.InstallAppTemplateResponse, error) {
	app, made, err := s.application(ctx, project, name, req)
	if err != nil {
		return nil, err
	}
	if err := s.KubeClient.Create(ctx, app); err != nil {
		if apierrors.IsAlreadyExists(err) {
			return nil, bcode.ErrAppTemplateNameTaken
		}
		if why := refusal(err); why != "" {
			return nil, bcode.ErrAppTemplateRefused.SetMessage(why)
		}
		return nil, err
	}
	return made, nil
}
