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
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	"github.com/oam-dev/kubevela/pkg/apptemplate"
	"github.com/oam-dev/kubevela/pkg/apptemplate/registry"
	"github.com/oam-dev/kubevela/pkg/crate"
	"github.com/oam-dev/kubevela/pkg/oam"
	oamutil "github.com/oam-dev/kubevela/pkg/oam/util"
	paramschema "github.com/oam-dev/kubevela/pkg/schema"
	"github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/utils/schema"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	velauxtenancy "github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const (
	// publishedCondition is how the hub answers for the version a template asks to publish.
	publishedCondition = "Published"
	readmeFile         = "README.md"
)

var (
	// publishWait is how long the hub is given to publish a version while somebody waits.
	publishWait = 20 * time.Second
	// publishSettle is how long an answer may still be about the version before: a new version of the same content leaves the
	// generation as it was.
	publishSettle = 2 * time.Second
	publishPoll   = 500 * time.Millisecond
)

// hubTemplates are the hub's templates, each with its versions, newest first.
type hubTemplates struct {
	templates []v1alpha1.ApplicationTemplate
	revisions map[string][]v1alpha1.ApplicationTemplateRevision
}

func (s *appTemplateServiceImpl) hubTemplates(ctx context.Context) (*hubTemplates, error) {
	unread := func(err error) error {
		if meta.IsNoMatchError(err) {
			return bcode.ErrAppTemplatesNotServed
		}
		return err
	}
	list, revs := &v1alpha1.ApplicationTemplateList{}, &v1alpha1.ApplicationTemplateRevisionList{}
	if err := s.ServerKubeClient.List(ctx, list, client.InNamespace(oam.SystemDefinitionNamespace)); err != nil {
		return nil, unread(err)
	}
	if err := s.ServerKubeClient.List(ctx, revs, client.InNamespace(oam.SystemDefinitionNamespace)); err != nil {
		return nil, unread(err)
	}
	out := &hubTemplates{templates: list.Items, revisions: map[string][]v1alpha1.ApplicationTemplateRevision{}}
	by := map[string]map[string]v1alpha1.ApplicationTemplateRevision{}
	for _, r := range revs.Items {
		name := r.Labels[oam.LabelTemplateName]
		if by[name] == nil {
			by[name] = map[string]v1alpha1.ApplicationTemplateRevision{}
		}
		by[name][r.Spec.Version] = r
	}
	for name, versions := range by {
		for _, v := range registry.NewestFirst(slices.Collect(maps.Keys(versions))) {
			out.revisions[name] = append(out.revisions[name], versions[v])
		}
	}
	return out, nil
}

func (h *hubTemplates) versions(name string) []string {
	out := make([]string, len(h.revisions[name]))
	for i, r := range h.revisions[name] {
		out[i] = r.Spec.Version
	}
	return out
}

// describe is t as its newest release has it, or as it was sent where it has none.
func (h *hubTemplates) describe(t *v1alpha1.ApplicationTemplate) (apisv1.PublishedAppTemplate, v1alpha1.ApplicationTemplateSpec) {
	spec, versions := t.Spec, h.versions(t.Name)
	newest, _ := registry.Newest(versions)
	if i := slices.Index(versions, newest); i >= 0 {
		spec = h.revisions[t.Name][i].Spec.Template
	}
	out := apisv1.PublishedAppTemplate{AppTemplate: describedTemplate(t.Name, newest, versions, spec)}
	if c := meta.FindStatusCondition(t.Status.Conditions, publishedCondition); c != nil && c.Status == "False" {
		out.Problem = c.Message
	}
	return out, spec
}

func describedTemplate(name, version string, versions []string, spec v1alpha1.ApplicationTemplateSpec) apisv1.AppTemplate {
	return apisv1.AppTemplate{Name: name, Title: spec.Title, Description: spec.Description, Category: spec.Category, Tags: spec.Tags, Icon: spec.Icon,
		Version: version, Versions: versions}
}

// madeFrom are the Applications made from templates, by template, or nil where the person may not see every project's. The hub
// lets any platform role list them, so that is asked of VelaUX's own roles.
func (s *appTemplateServiceImpl) madeFrom(ctx context.Context) (map[string][]v1beta1.Application, error) {
	if held, _ := utils.UserRoleFrom(ctx); !slices.Contains(held, model.RoleAdmin) {
		return nil, nil
	}
	apps := &v1beta1.ApplicationList{}
	if err := s.KubeClient.List(ctx, apps); err != nil {
		if apierrors.IsForbidden(err) {
			return nil, nil
		}
		return nil, err
	}
	out := map[string][]v1beta1.Application{}
	for _, app := range apps.Items {
		if ref := app.Spec.Template; ref != nil {
			out[ref.Name] = append(out[ref.Name], app)
		}
	}
	return out, nil
}

func behind(app *v1beta1.Application, newest string) bool {
	return newest != "" && newer(newest, plainVersion(app.Spec.Template.Version))
}

func installsOf(apps []v1beta1.Application, newest string) *apisv1.AppTemplateInstalls {
	out := &apisv1.AppTemplateInstalls{Total: len(apps)}
	for i := range apps {
		if behind(&apps[i], newest) {
			out.Behind++
		}
	}
	return out
}

// installers says who may install a template, or is nil with Tenants off.
func (s *appTemplateServiceImpl) installers(ctx context.Context) (func(name string) *apisv1.AppTemplateAccess, error) {
	ts, ok := s.Store.(*velauxtenancy.Store)
	if !ok {
		return func(string) *apisv1.AppTemplateAccess { return nil }, nil
	}
	who, err := ts.TemplateInstallers(ctx)
	if err != nil {
		return nil, err
	}
	named := func(in []velauxtenancy.Named) []apisv1.NameAlias {
		out := []apisv1.NameAlias{}
		for _, n := range in {
			out = append(out, apisv1.NameAlias{Name: n.Name, Alias: n.Alias})
		}
		return out
	}
	return func(name string) *apisv1.AppTemplateAccess {
		in := who(name)
		return &apisv1.AppTemplateAccess{Role: roles.TemplateRole(oam.SystemDefinitionNamespace, name), Everyone: in.Everyone,
			Tenants: named(in.Tenants), Projects: named(in.Projects)}
	}, nil
}

func (s *appTemplateServiceImpl) ListPublishedAppTemplates(ctx context.Context) ([]apisv1.PublishedAppTemplate, error) {
	h, err := s.hubTemplates(ctx)
	if err != nil {
		return nil, err
	}
	made, err := s.madeFrom(ctx)
	if err != nil {
		return nil, err
	}
	who, err := s.installers(ctx)
	if err != nil {
		return nil, err
	}
	out := []apisv1.PublishedAppTemplate{}
	for i := range h.templates {
		t, _ := h.describe(&h.templates[i])
		if made != nil {
			t.Installs = installsOf(made[t.Name], t.Version)
		}
		t.Access = who(t.Name)
		for _, r := range h.revisions[t.Name] {
			if r.Spec.Version == t.Version {
				t.Changed = anyChanged(s.definitionsNow(ctx, r.Spec.Definitions))
			}
		}
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b apisv1.PublishedAppTemplate) int {
		return cmp.Compare(strings.ToLower(cmp.Or(a.Title, a.Name)), strings.ToLower(cmp.Or(b.Title, b.Name)))
	})
	return out, nil
}

func definitionsOf(pinned []v1alpha1.PinnedDefinition) []apisv1.AppTemplateDefinition {
	out := []apisv1.AppTemplateDefinition{}
	for _, d := range pinned {
		out = append(out, apisv1.AppTemplateDefinition{Kind: string(d.Kind), Type: d.Name, Version: d.Version})
	}
	return out
}

// definitionsNow is definitionsOf with what has changed on the hub since. What cannot be read is left as it was published.
func (s *appTemplateServiceImpl) definitionsNow(ctx context.Context, pinned []v1alpha1.PinnedDefinition) []apisv1.AppTemplateDefinition {
	out := definitionsOf(pinned)
	changed, err := apptemplate.Changed(ctx, s.ServerKubeClient, pinned)
	if err != nil {
		klog.ErrorS(err, "cannot tell whether a template's definitions have changed")
	}
	for _, c := range changed {
		for i := range out {
			if out[i].Kind == string(c.Kind) && out[i].Type == c.Name {
				out[i].Changed, out[i].Now, out[i].Gone = true, c.To, c.Gone
			}
		}
	}
	return out
}

func anyChanged(definitions []apisv1.AppTemplateDefinition) bool {
	return slices.ContainsFunc(definitions, func(d apisv1.AppTemplateDefinition) bool { return d.Changed })
}

func (s *appTemplateServiceImpl) DetailPublishedAppTemplate(ctx context.Context, name string) (*apisv1.PublishedAppTemplateDetail, error) {
	h, err := s.hubTemplates(ctx)
	if err != nil {
		return nil, err
	}
	i := slices.IndexFunc(h.templates, func(t v1alpha1.ApplicationTemplate) bool { return t.Name == name })
	if i < 0 {
		return nil, bcode.ErrAppTemplateNotFound.SetMessage("there is no such template on this hub")
	}
	t, spec := h.describe(&h.templates[i])
	out := &apisv1.PublishedAppTemplateDetail{PublishedAppTemplate: t, Readme: spec.Files[readmeFile], Releases: []apisv1.AppTemplateRelease{}, Made: []apisv1.AppTemplateMade{}}
	made, err := s.madeFrom(ctx)
	if err != nil {
		return nil, err
	}
	who, err := s.installers(ctx)
	if err != nil {
		return nil, err
	}
	out.Access = who(name)
	on := map[string]int{}
	if made != nil {
		out.Installs = installsOf(made[name], t.Version)
		ts, tenants := s.Store.(*velauxtenancy.Store)
		projects := map[string]string{}
		for i := range made[name] {
			app := &made[name][i]
			if _, asked := projects[app.Namespace]; tenants && !asked {
				p, err := ts.ProjectIn(ctx, app.Namespace)
				if err != nil {
					return nil, err
				}
				projects[app.Namespace] = ""
				if p != nil {
					projects[app.Namespace] = cmp.Or(p.Alias, p.Name)
				}
			}
			version := plainVersion(app.Spec.Template.Version)
			on[version]++
			out.Made = append(out.Made, apisv1.AppTemplateMade{Name: app.Name, Namespace: app.Namespace, Project: projects[app.Namespace], Version: version, Behind: behind(app, t.Version)})
		}
	}
	for _, r := range h.revisions[name] {
		definitions := s.definitionsNow(ctx, r.Spec.Definitions)
		out.Changed = out.Changed || r.Spec.Version == t.Version && anyChanged(definitions)
		out.Releases = append(out.Releases, apisv1.AppTemplateRelease{Version: r.Spec.Version, Published: r.CreationTimestamp.Time, Installs: on[r.Spec.Version], Definitions: definitions})
	}
	slices.SortFunc(out.Made, func(a, b apisv1.AppTemplateMade) int {
		return cmp.Or(cmp.Compare(a.Namespace, b.Namespace), cmp.Compare(a.Name, b.Name))
	})
	return out, nil
}

func (s *appTemplateServiceImpl) ListAppTemplateRegistries(ctx context.Context) ([]string, error) {
	list, err := crate.NewStore(s.ServerKubeClient).ListRegistries(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, r := range list {
		if !slices.Contains(out, r.Name) {
			out = append(out, r.Name)
		}
	}
	slices.Sort(out)
	return out, nil
}

func (s *appTemplateServiceImpl) ListRegistryAppTemplates(ctx context.Context, name string) ([]apisv1.RegistryAppTemplate, error) {
	listed, err := registry.List(ctx, crate.NewStore(s.ServerKubeClient), name)
	if err != nil {
		return nil, bcode.ErrAppTemplateRegistry.SetMessage(err.Error())
	}
	h, err := s.hubTemplates(ctx)
	if err != nil {
		return nil, err
	}
	out := []apisv1.RegistryAppTemplate{}
	for _, l := range listed {
		newest, _ := registry.Newest(l.Versions)
		out = append(out, apisv1.RegistryAppTemplate{Name: l.Name, Versions: l.Versions, Newest: newest, Published: h.versions(l.Name)})
	}
	return out, nil
}

// passwordIn is the path of the first parameter that takes a password, if any does. An Application keeps its parameters in plain text.
func passwordIn(params schema.UISchema, under string) string {
	for _, p := range params {
		path := under + p.JSONKey
		if p.UIType == "Password" {
			return path
		}
		inner := p.SubParameters
		if p.AdditionalParameter != nil {
			inner = append(slices.Clone(inner), p.AdditionalParameter)
		}
		if found := passwordIn(inner, path+"."); found != "" {
			return found
		}
	}
	return ""
}

// unfit is what is wrong with t itself, whatever hub it is for.
func unfit(ctx context.Context, t *v1alpha1.ApplicationTemplate) []string {
	if _, err := apptemplate.Render(t.Spec, apptemplate.Install{Name: t.Name}); err != nil && !errors.Is(err, apptemplate.ErrParameters) {
		return []string{err.Error()}
	}
	src, err := apptemplate.Source(t.Spec.Files)
	if err != nil {
		return []string{err.Error()}
	}
	schemas, err := paramschema.GenerateParameterSchemas(ctx, src)
	if err != nil {
		return []string{err.Error()}
	}
	if path := passwordIn(schemas.UI, ""); path != "" {
		return []string{fmt.Sprintf("the parameter %s takes a password, which every application made from it would keep in plain text. It should take the name of a Config", path)}
	}
	return nil
}

func (s *appTemplateServiceImpl) fetch(ctx context.Context, req apisv1.PublishAppTemplateRequest) (*v1alpha1.ApplicationTemplate, error) {
	t, err := registry.Fetch(ctx, crate.NewStore(s.ServerKubeClient), req.Registry, req.Name, req.Version)
	if err != nil {
		return nil, bcode.ErrAppTemplateRegistry.SetMessage(err.Error())
	}
	t.Namespace = oam.SystemDefinitionNamespace
	return t, nil
}

// published is the hub's revision of t's version, or nil, and whether it holds other content than t.
func (s *appTemplateServiceImpl) published(ctx context.Context, t *v1alpha1.ApplicationTemplate, version string) (rev *v1alpha1.ApplicationTemplateRevision, other bool, err error) {
	rev = &v1alpha1.ApplicationTemplateRevision{}
	err = s.ServerKubeClient.Get(ctx, client.ObjectKey{Namespace: t.Namespace, Name: tenancy.RevisionName(t.Name, version)}, rev)
	switch {
	case meta.IsNoMatchError(err):
		return nil, false, bcode.ErrAppTemplatesNotServed
	case apierrors.IsNotFound(err):
		return nil, false, nil
	case err != nil:
		return nil, false, err
	}
	return rev, rev.Spec.Hash != tenancy.SpecHash(t.Spec), nil
}

func otherContent(version string) string {
	return fmt.Sprintf("version %s is published with other content, and a published version never changes. Give the change a new version", version)
}

func (s *appTemplateServiceImpl) CheckAppTemplatePublish(ctx context.Context, req apisv1.PublishAppTemplateRequest) (*apisv1.AppTemplatePublishCheck, error) {
	t, err := s.fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	out := &apisv1.AppTemplatePublishCheck{AppTemplate: describedTemplate(t.Name, req.Version, []string{req.Version}, t.Spec), Readme: t.Spec.Files[readmeFile],
		Problems: []string{}, Definitions: []apisv1.AppTemplateDefinition{}}
	rev, other, err := s.published(ctx, t, req.Version)
	switch {
	case err != nil:
		return nil, err
	case other:
		out.Problems = append(out.Problems, otherContent(req.Version))
		return out, nil
	case rev != nil:
		out.Published, out.Definitions = true, definitionsOf(rev.Spec.Definitions)
		return out, nil
	}
	out.Problems = append(out.Problems, unfit(ctx, t)...)
	pinned, err := apptemplate.Resolve(oamutil.SetNamespaceInCtx(ctx, t.Namespace), s.ServerKubeClient, t.Spec.Requires)
	var unmet apptemplate.Unmet
	switch {
	case errors.As(err, &unmet):
		for _, u := range unmet {
			out.Problems = append(out.Problems, "this hub needs "+u)
		}
	case err != nil:
		out.Problems = append(out.Problems, err.Error())
	}
	out.Definitions = definitionsOf(pinned)
	return out, nil
}

func (s *appTemplateServiceImpl) PublishAppTemplate(ctx context.Context, req apisv1.PublishAppTemplateRequest) (*apisv1.PublishAppTemplateResponse, error) {
	t, err := s.fetch(ctx, req)
	if err != nil {
		return nil, err
	}
	out := &apisv1.PublishAppTemplateResponse{Name: t.Name, Version: req.Version}
	refuse := func(why string) error { return bcode.ErrAppTemplateNotPublished.SetMessage(why) }
	rev, other, err := s.published(ctx, t, req.Version)
	switch {
	case err != nil:
		return nil, err
	case other:
		return nil, refuse(otherContent(req.Version))
	case rev != nil:
		return out, nil
	}
	if problems := unfit(ctx, t); len(problems) > 0 {
		return nil, refuse(problems[0])
	}
	if err := s.sendTemplate(ctx, t); err != nil {
		if why := refusal(err); why != "" {
			return nil, refuse(why)
		}
		return nil, err
	}
	why, err := s.answered(ctx, t, req.Version)
	switch {
	case why != "":
		return nil, refuse(why)
	case wait.Interrupted(err):
		out.Pending = true
	case err != nil:
		return nil, err
	}
	return out, nil
}

// sendTemplate writes t as the person, asking the hub to publish the version it carries.
func (s *appTemplateServiceImpl) sendTemplate(ctx context.Context, t *v1alpha1.ApplicationTemplate) error {
	live := &v1alpha1.ApplicationTemplate{}
	err := s.KubeClient.Get(ctx, client.ObjectKeyFromObject(t), live)
	if apierrors.IsNotFound(err) {
		return s.KubeClient.Create(ctx, t.DeepCopy())
	}
	if err != nil {
		return err
	}
	if live.Annotations == nil {
		live.Annotations = map[string]string{}
	}
	live.Annotations[v1alpha1.AnnotationTemplateVersion] = t.Annotations[v1alpha1.AnnotationTemplateVersion]
	live.Spec = t.Spec
	return s.KubeClient.Update(ctx, live)
}

// answered waits for the hub to publish version of t, and gives why where it will not.
func (s *appTemplateServiceImpl) answered(ctx context.Context, t *v1alpha1.ApplicationTemplate, version string) (why string, err error) {
	sent := time.Now()
	err = wait.PollUntilContextTimeout(ctx, publishPoll, publishWait, true, func(ctx context.Context) (bool, error) {
		rev, _, err := s.published(ctx, t, version)
		if err != nil || rev != nil {
			return rev != nil, err
		}
		live := &v1alpha1.ApplicationTemplate{}
		if err := s.ServerKubeClient.Get(ctx, client.ObjectKeyFromObject(t), live); err != nil {
			return false, err
		}
		c := meta.FindStatusCondition(live.Status.Conditions, publishedCondition)
		if c != nil && c.Status == "False" && c.ObservedGeneration == live.Generation && time.Since(sent) > publishSettle {
			why = c.Message
		}
		return why != "", nil
	})
	return why, err
}
