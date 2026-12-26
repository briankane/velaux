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
	"errors"
	"fmt"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	k8sschema "k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/config"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// configTemplateView is KEP-2.38's view of the Config templates a project may use, and hubConfig what the hub makes a
// Config of a sensitive one from, keeping its values in a Secret.
var (
	configTemplateView = k8sschema.GroupVersionKind{Group: "vela.oam.dev", Version: "v1alpha1", Kind: "ConfigTemplateList"}
	hubConfig          = k8sschema.GroupVersionKind{Group: "vela.oam.dev", Version: "v1alpha1", Kind: "Config"}
)

// projectTemplates are the templates the hub says project may use, nearest first. held is false where nothing holds
// projects to them: VelaUX off Tenants, or a hub that serves no views. As with projectMayUse, the answer is about the
// project, so it is read as VelaUX, and a hub that cannot answer is an error.
func (u *configServiceImpl) projectTemplates(ctx context.Context, project string) (templates []*apis.ConfigTemplate, held bool, err error) {
	ts, ok := u.Store.(*tenancy.Store)
	if !ok || isGlobal(project) {
		return nil, false, nil
	}
	namespace, err := ts.ClaimedNamespace(ctx, project)
	if err != nil || namespace == "" {
		return nil, true, err
	}
	list := &unstructured.UnstructuredList{}
	list.SetGroupVersionKind(configTemplateView)
	err = u.ServerKubeClient.List(ctx, list, client.InNamespace(namespace))
	switch {
	case meta.IsNoMatchError(err):
		return nil, false, nil
	case apierrors.IsNotFound(err):
		return nil, true, nil
	case err != nil:
		return nil, true, fmt.Errorf("cannot tell which config templates the project may use: %w", err)
	}
	for i := range list.Items {
		var t views.ConfigTemplate
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(list.Items[i].Object, &t); err != nil {
			return nil, true, err
		}
		alias := t.Spec.Alias
		if alias == "" {
			alias = t.Spec.Name
		}
		templates = append(templates, &apis.ConfigTemplate{Alias: alias, Name: t.Spec.Name, Namespace: t.Spec.Home, Description: t.Spec.Description,
			Scope: t.Spec.Scope, Sensitive: t.Spec.Sensitive, Legacy: t.Spec.Legacy, CreateTime: t.CreationTimestamp.Time})
	}
	return templates, true, nil
}

// mayUseTemplate refuses a template the hub does not list for project, as one that is not there. held is
// projectTemplates'.
func (u *configServiceImpl) mayUseTemplate(ctx context.Context, project string, name config.NamespacedName) (held bool, err error) {
	templates, held, err := u.projectTemplates(ctx, project)
	if err != nil || !held {
		return held, err
	}
	for _, t := range templates {
		if t.Name == name.Name && t.Namespace == name.Namespace {
			return true, nil
		}
	}
	return true, bcode.ErrTemplateNotFound
}

// hubKeepsValues is whether the hub takes a sensitive Config's values and keeps them in a Secret.
func (u *configServiceImpl) hubKeepsValues() bool {
	if _, ok := u.Store.(*tenancy.Store); !ok {
		return false
	}
	_, err := u.KubeClient.RESTMapper().RESTMapping(hubConfig.GroupKind(), hubConfig.Version)
	return err == nil
}

// writeOnHub has the hub write a Config of the sensitive template tpl and the Secret holding its values, as the
// signed-in person, who need not be allowed to write Secrets.
func (u *configServiceImpl) writeOnHub(ctx context.Context, tpl config.NamespacedName, name, namespace, alias, description string,
	properties map[string]interface{}) (*configv1alpha1.Config, error) {
	raw, err := json.Marshal(properties)
	if err != nil {
		return nil, err
	}
	in, err := runtime.DefaultUnstructuredConverter.ToUnstructured(&views.Config{
		TypeMeta:   metav1.TypeMeta{APIVersion: hubConfig.GroupVersion().String(), Kind: hubConfig.Kind},
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace},
		Spec:       views.ConfigSpec{Template: tpl.Namespace + "." + tpl.Name, Properties: &runtime.RawExtension{Raw: raw}, Alias: alias, Description: description}})
	if err != nil {
		return nil, err
	}
	if err := u.KubeClient.Create(ctx, &unstructured.Unstructured{Object: in}); err != nil {
		var refused apierrors.APIStatus
		switch {
		case meta.IsNoMatchError(err):
			return nil, bcode.ErrSensitiveConfigTemplate
		case errors.As(err, &refused) && refused.Status().Code >= 400 && refused.Status().Code < 500:
			// The hub says what is wrong with what was asked, and never repeats a value.
			return nil, &bcode.Bcode{HTTPCode: refused.Status().Code, BusinessCode: bcode.ErrConfigRefusedByHub.BusinessCode, Message: refused.Status().Message}
		}
		return nil, err
	}
	c, err := u.configCR(ctx, namespace, name)
	if err == nil && c == nil {
		err = bcode.ErrConfigNotFound
	}
	return c, err
}
