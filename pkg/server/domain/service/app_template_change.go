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
	"maps"
	"reflect"
	"slices"
	"strings"

	"github.com/Masterminds/semver/v3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/util/retry"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	"github.com/oam-dev/kubevela/pkg/oam"
	"github.com/oam-dev/kubevela/pkg/policy"
	"github.com/oam-dev/kubevela/pkg/utils/schema"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	velauxtenancy "github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// heldSecret stands in for a secret a page is not shown, followed by the path of the parameter it is the value of.
const heldSecret = "velaux:unchanged:"

// hubApplication is the Application on the hub that m shows, which a template makes, read as the signed-in person.
func (s *appTemplateServiceImpl) hubApplication(ctx context.Context, m *model.Application) (*v1beta1.Application, error) {
	namespace := m.GetAppNamespaceForSynced()
	bindings, err := s.Store.List(ctx, &model.EnvBinding{AppPrimaryKey: m.PrimaryKey()}, nil)
	if err != nil {
		return nil, err
	}
	if m.Template == nil || namespace == "" || len(bindings) == 0 {
		return nil, bcode.ErrAppNotFromTemplate
	}
	app := &v1beta1.Application{}
	if err := s.KubeClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: bindings[0].(*model.EnvBinding).AppDeployName}, app); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, bcode.ErrApplicationNotExist
		}
		return nil, err
	}
	if app.Spec.Template == nil {
		return nil, bcode.ErrAppNotFromTemplate
	}
	return app, nil
}

// revisionSpec is the template and parameters m had at revision.
func (s *appTemplateServiceImpl) revisionSpec(ctx context.Context, m *model.Application, revision string) (*v1beta1.ApplicationSpec, error) {
	r := &model.ApplicationRevision{AppPrimaryKey: m.PrimaryKey(), Version: revision}
	if err := s.Store.Get(ctx, r); err != nil {
		return nil, bcode.ErrApplicationRevisionNotExist
	}
	app := &v1beta1.Application{}
	if err := yaml.Unmarshal([]byte(r.ApplyAppConfig), app); err != nil {
		return nil, err
	}
	if app.Spec.Template == nil {
		return nil, bcode.ErrAppNotFromTemplate
	}
	return &app.Spec, nil
}

func decodeParameters(p *runtime.RawExtension) (map[string]interface{}, error) {
	values := map[string]interface{}{}
	if p == nil || len(p.Raw) == 0 {
		return values, nil
	}
	if err := json.Unmarshal(p.Raw, &values); err != nil {
		return nil, err
	}
	return values, nil
}

func plainVersion(v string) string { return strings.TrimPrefix(v, "v") }

func newer(a, b string) bool {
	x, err := semver.NewVersion(a)
	if err != nil {
		return false
	}
	y, err := semver.NewVersion(b)
	return err == nil && x.GreaterThan(y)
}

// formOf is the form of a template at version, or nil where the hub has no such version any more.
func (s *appTemplateServiceImpl) formOf(ctx context.Context, namespace, name, version string) (schema.UISchema, error) {
	t, u, err := s.hubTemplate(ctx, namespace, name, plainVersion(version))
	if err != nil {
		if errors.Is(err, bcode.ErrAppTemplateNotFound) {
			return nil, nil
		}
		return nil, err
	}
	raw, err := templateForm(t, u)
	if err != nil || raw == nil {
		return nil, err
	}
	var form schema.UISchema
	err = json.Unmarshal(raw, &form)
	return form, err
}

func (s *appTemplateServiceImpl) TemplateOfApplication(ctx context.Context, m *model.Application, version, revision string) (*apisv1.ApplicationTemplateDetail, error) {
	app, err := s.hubApplication(ctx, m)
	if err != nil {
		return nil, err
	}
	ref, parameters := app.Spec.Template, app.Spec.Parameters
	installed := plainVersion(ref.Version)
	if revision != "" {
		spec, err := s.revisionSpec(ctx, m, revision)
		if err != nil {
			return nil, err
		}
		if spec.Template.Name != ref.Name {
			return nil, bcode.ErrAppNotFromTemplate
		}
		parameters, version = spec.Parameters, cmp.Or(version, spec.Template.Version)
	}
	version = plainVersion(cmp.Or(version, installed))
	values, err := decodeParameters(parameters)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ApplicationTemplateDetail{
		AppTemplate: apisv1.AppTemplate{Name: ref.Name, Version: version, Versions: []string{}},
		Installed:   installed, Generation: app.Generation, Parameters: map[string]interface{}{}, Objects: []apisv1.ApplicationTemplateObject{},
	}
	if out.ConfigNamespace, err = s.configsOf(ctx, m, app); err != nil {
		return nil, err
	}
	for _, o := range app.Status.AppliedResources {
		out.Objects = append(out.Objects, apisv1.ApplicationTemplateObject{Kind: o.Kind, Name: o.Name, Namespace: o.Namespace, Cluster: cmp.Or(o.Cluster, multicluster.ClusterLocalName)})
	}
	newest, _, err := s.hubTemplate(ctx, app.Namespace, ref.Name, "")
	switch {
	case err == nil:
		out.AppTemplate = appTemplate(newest.Spec)
		out.Version = version
		if newer(newest.Spec.Version, installed) {
			out.Update = newest.Spec.Version
		}
	case !errors.Is(err, bcode.ErrAppTemplateNotFound):
		return nil, err
	}
	t, u, err := s.hubTemplate(ctx, app.Namespace, ref.Name, version)
	if err != nil {
		if !errors.Is(err, bcode.ErrAppTemplateNotFound) {
			return nil, err
		}
		out.Withdrawn = true
		return out, nil
	}
	versions := out.Versions
	out.AppTemplate = appTemplate(t.Spec)
	if len(versions) > 0 {
		out.Versions = versions
	}
	if out.UISchema, err = templateForm(t, u); err != nil {
		return nil, err
	}
	var form schema.UISchema
	if out.UISchema != nil {
		if err := json.Unmarshal(out.UISchema, &form); err != nil {
			return nil, err
		}
	}
	had, err := s.formOf(ctx, app.Namespace, ref.Name, installed)
	if err != nil {
		return nil, err
	}
	for name, v := range values {
		if parameterNamed(form, name) == nil {
			out.Dropped = append(out.Dropped, name)
			continue
		}
		out.Parameters[name] = v
	}
	secret := map[string]bool{}
	out.Parameters = eachSecret(form, out.Parameters, func(path string, _ interface{}) interface{} { secret[path] = true; return heldSecret + path })
	// What was a secret is not shown in a field that no longer is one.
	out.Parameters = eachSecret(had, out.Parameters, func(path string, v interface{}) interface{} {
		if secret[path] {
			return v
		}
		out.Dropped = append(out.Dropped, path)
		return nil
	})
	maps.DeleteFunc(out.Parameters, func(_ string, v interface{}) bool { return v == nil })
	slices.Sort(out.Dropped)
	return out, nil
}

// configsOf is the namespace of the Configs of m's project.
func (s *appTemplateServiceImpl) configsOf(ctx context.Context, m *model.Application, app *v1beta1.Application) (string, error) {
	if _, ok := s.Store.(*velauxtenancy.Store); ok {
		return app.Namespace, nil
	}
	return s.projectNamespace(ctx, m.Project)
}

const passwordInput = "Password"

func parameterNamed(of schema.UISchema, name string) *schema.UIParameter {
	i := slices.IndexFunc(of, func(p *schema.UIParameter) bool { return p.JSONKey == name })
	if i < 0 {
		return nil
	}
	return of[i]
}

// eachSecret is a copy of values with every secret in it replaced by what as makes of its path and value.
func eachSecret(form schema.UISchema, values map[string]interface{}, as func(path string, v interface{}) interface{}) map[string]interface{} {
	var walk func(p *schema.UIParameter, path string, v interface{}) interface{}
	item := func(p *schema.UIParameter) *schema.UIParameter {
		if p.AdditionalParameter != nil && p.UIType != "Structs" {
			return p.AdditionalParameter
		}
		return &schema.UIParameter{SubParameters: p.SubParameters}
	}
	walk = func(p *schema.UIParameter, path string, v interface{}) interface{} {
		if p == nil {
			return v
		}
		if p.UIType == passwordInput {
			return as(path, v)
		}
		switch t := v.(type) {
		case map[string]interface{}:
			out := make(map[string]interface{}, len(t))
			for k, of := range t {
				sub := parameterNamed(p.SubParameters, k)
				if p.UIType == "StructMap" || p.AdditionalParameter != nil {
					sub = item(p)
				}
				out[k] = walk(sub, path+"."+k, of)
			}
			return out
		case []interface{}:
			out := make([]interface{}, len(t))
			for i := range t {
				out[i] = walk(item(p), fmt.Sprintf("%s[%d]", path, i), t[i])
			}
			return out
		}
		return v
	}
	out := make(map[string]interface{}, len(values))
	for k, v := range values {
		out[k] = walk(parameterNamed(form, k), k, v)
	}
	return out
}

// templateChange is an Application before and after a change, with its parameters and the forms its secrets are known by.
type templateChange struct {
	before, after *v1beta1.Application
	had, has      map[string]interface{}
	was, is       schema.UISchema
	same          bool
}

// change makes req's change to the Application as it is now.
func (s *appTemplateServiceImpl) change(ctx context.Context, m *model.Application, req apisv1.ChangeApplicationTemplateRequest) (*templateChange, error) {
	app, err := s.hubApplication(ctx, m)
	if err != nil {
		return nil, err
	}
	if app.Generation != req.Generation {
		return nil, bcode.ErrAppTemplateChanged
	}
	c := &templateChange{before: app.DeepCopy(), after: app}
	if c.had, err = decodeParameters(app.Spec.Parameters); err != nil {
		return nil, err
	}
	name, to := app.Spec.Template.Name, plainVersion(req.Version)
	if c.was, err = s.formOf(ctx, app.Namespace, name, app.Spec.Template.Version); err != nil {
		return nil, err
	}
	if c.is, err = s.formOf(ctx, app.Namespace, name, to); err != nil {
		return nil, err
	}
	kept := c.had
	if req.Revision != "" {
		spec, err := s.revisionSpec(ctx, m, req.Revision)
		if err != nil {
			return nil, err
		}
		if kept, err = decodeParameters(spec.Parameters); err != nil {
			return nil, err
		}
	}
	secrets, lost := map[string]interface{}{}, false
	eachSecret(c.is, kept, func(path string, v interface{}) interface{} { secrets[path] = v; return v })
	c.has = eachSecret(c.is, req.Parameters, func(_ string, v interface{}) interface{} {
		text, _ := v.(string)
		path, held := strings.CutPrefix(text, heldSecret)
		if !held {
			return v
		}
		secret, found := secrets[path]
		lost = lost || !found
		return secret
	})
	if lost {
		return nil, bcode.ErrAppTemplateSecretLost
	}
	sameParameters := len(c.had) == 0 && len(c.has) == 0 || reflect.DeepEqual(c.had, c.has)
	if c.same = sameParameters && to == plainVersion(app.Spec.Template.Version); c.same {
		return c, nil
	}
	if to != plainVersion(app.Spec.Template.Version) {
		app.Spec.Template.Version = to
	}
	if !sameParameters {
		app.Spec.Parameters = nil
		if len(c.has) > 0 {
			raw, err := json.Marshal(c.has)
			if err != nil {
				return nil, err
			}
			app.Spec.Parameters = &runtime.RawExtension{Raw: raw}
		}
	}
	// An Application with a publish version is deployed only when that changes.
	if oam.GetPublishVersion(app) != "" {
		oam.SetPublishVersion(app, utils.GenerateVersion("template"))
	}
	return c, nil
}

func (s *appTemplateServiceImpl) PreviewTemplateChange(ctx context.Context, m *model.Application, req apisv1.ChangeApplicationTemplateRequest) (*apisv1.ApplicationTemplateChange, error) {
	c, err := s.change(ctx, m, req)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ApplicationTemplateChange{From: plainVersion(c.before.Spec.Template.Version), To: plainVersion(c.after.Spec.Template.Version),
		Unchanged: c.same, Parameters: []apisv1.ParameterChange{}, Objects: []apisv1.ObjectChange{}}
	if c.same {
		return out, nil
	}
	out.Parameters = c.parameters()
	if err := s.KubeClient.Update(ctx, c.after.DeepCopy(), client.DryRunAll); err != nil {
		if out.Refused = refusal(err); out.Refused != "" {
			return out, nil
		}
		return nil, err
	}
	was, err := s.render(ctx, c.before)
	if err == nil {
		var is []renderedObject
		if is, err = s.render(ctx, c.after); err == nil {
			out.Objects = objectChanges(was, is)
		}
	}
	if err != nil {
		// The change is admitted, so it can be saved all the same.
		klog.Warningf("cannot say what a change to application %s makes: %s", m.Name, err.Error())
		out.Unknown = true
	}
	return out, nil
}

// objectChanges are all of is, and what only was has, with how each differs.
func objectChanges(was, is []renderedObject) []apisv1.ObjectChange {
	out := make([]apisv1.ObjectChange, 0, len(is))
	had := make(map[string]renderedObject, len(was))
	for _, o := range was {
		had[o.key] = o
	}
	for _, o := range is {
		c := apisv1.ObjectChange{AppTemplateObject: o.AppTemplateObject}
		before, found := had[o.key]
		switch {
		case !found:
			c.Change = apisv1.ChangeAdded
		case !reflect.DeepEqual(before.body, o.body):
			c.Change = apisv1.ChangeChanged
		}
		delete(had, o.key)
		out = append(out, c)
	}
	for _, o := range was {
		if _, gone := had[o.key]; gone {
			out = append(out, apisv1.ObjectChange{AppTemplateObject: o.AppTemplateObject, Change: apisv1.ChangeRemoved})
		}
	}
	return out
}

// parameters are the parameters that change, by path. A list is one value. Only what a form knows is no secret is shown.
func (c *templateChange) parameters() []apisv1.ParameterChange {
	type value struct {
		v      interface{}
		label  string
		hidden bool
	}
	flat := func(form schema.UISchema, values map[string]interface{}) map[string]value {
		out := map[string]value{}
		var walk func(p *schema.UIParameter, path string, v interface{})
		walk = func(p *schema.UIParameter, path string, v interface{}) {
			nested, ok := v.(map[string]interface{})
			if ok && p != nil && p.UIType != "StructMap" && p.AdditionalParameter == nil && len(p.SubParameters) > 0 {
				for k, sub := range nested {
					walk(parameterNamed(p.SubParameters, k), path+"."+k, sub)
				}
				return
			}
			at := value{v: v, hidden: p == nil}
			if p != nil {
				at.label = p.Label
				eachSecret(schema.UISchema{p}, map[string]interface{}{p.JSONKey: v}, func(_ string, v interface{}) interface{} { at.hidden = true; return v })
			}
			out[path] = at
		}
		for k, v := range values {
			walk(parameterNamed(form, k), k, v)
		}
		return out
	}
	was, is := flat(c.was, c.had), flat(c.is, c.has)
	names := maps.Clone(was)
	maps.Copy(names, is)
	out := []apisv1.ParameterChange{}
	for _, name := range slices.Sorted(maps.Keys(names)) {
		before, had := was[name]
		after, has := is[name]
		if had && has && reflect.DeepEqual(before.v, after.v) {
			continue
		}
		p := apisv1.ParameterChange{Name: name, Label: cmp.Or(after.label, before.label), Change: apisv1.ChangeChanged, Hidden: before.hidden || after.hidden}
		switch {
		case !had:
			p.Change = apisv1.ChangeAdded
		case !has:
			p.Change = apisv1.ChangeRemoved
		}
		if !p.Hidden {
			p.Was, p.Is = before.v, after.v
		}
		out = append(out, p)
	}
	return out
}

func (s *appTemplateServiceImpl) ChangeApplicationTemplate(ctx context.Context, m *model.Application, req apisv1.ChangeApplicationTemplateRequest) (*apisv1.InstallAppTemplateResponse, error) {
	var app *v1beta1.Application
	// The controller writes to the Application too, most of all just after it is installed.
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		c, err := s.change(ctx, m, req)
		if err != nil {
			return err
		}
		if app = c.after; c.same {
			return nil
		}
		return s.KubeClient.Update(ctx, app)
	})
	if apierrors.IsConflict(err) {
		return nil, bcode.ErrAppTemplateChanged
	}
	if err != nil {
		if why := refusal(err); why != "" {
			return nil, bcode.ErrAppTemplateRefused.SetMessage(why)
		}
		return nil, err
	}
	out := &apisv1.InstallAppTemplateResponse{Name: app.Name, Namespace: app.Namespace, RunsIn: []apisv1.ClusterTarget{}}
	if out.ConfigNamespace, err = s.configsOf(ctx, m, app); err != nil {
		return nil, err
	}
	to, err := policy.GetPlacementsFromTopologyPolicies(ctx, s.ServerKubeClient, app.Namespace, app.Spec.Policies, true)
	if err != nil {
		// The change is saved. The application itself says what is wrong with where it goes.
		klog.Warningf("cannot say where application %s goes: %s", m.Name, err.Error())
	}
	for _, d := range to {
		out.RunsIn = append(out.RunsIn, apisv1.ClusterTarget{ClusterName: d.Cluster, Namespace: cmp.Or(d.Namespace, app.Namespace)})
	}
	return out, nil
}
