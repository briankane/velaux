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
	"testing"

	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/config"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// mapped is a client of a hub that serves what its mapper knows.
type mapped struct {
	client.Client
	mapper meta.RESTMapper
}

func (m mapped) RESTMapper() meta.RESTMapper { return m.mapper }

// templatesOnTenants is VelaUX on Tenants, where the hub says the shop project may use the Platform's db template, which
// is sensitive, and its Tenant's queue. The Platform's hidden one is there and the hub does not list it. What is asked
// of the hub to write is kept in asked.
func templatesOnTenants(t *testing.T, refuse error) (*configServiceImpl, client.Client, *[]map[string]interface{}) {
	t.Helper()
	template := func(ns, name string, sensitive bool) *configv1alpha1.ConfigTemplate {
		return &configv1alpha1.ConfigTemplate{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns},
			Spec: configv1alpha1.ConfigTemplateSpec{Template: clusterInfoTemplate, Scope: "namespace", Sensitive: sensitive}}
	}
	svc, cli := configCRDService(t, template("vela-system", "db", true), template("vela-system", "hidden", false), template("vela-tenant-retail", "queue", false),
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "shop"},
			Status: v1alpha1.ProjectStatus{Phase: v1alpha1.NamespaceReady, Namespace: "team-shop"}})
	asked := &[]map[string]interface{}{}
	listed := func(home, name string, sensitive bool) unstructured.Unstructured {
		return unstructured.Unstructured{Object: map[string]interface{}{"spec": map[string]interface{}{"home": home, "name": name, "scope": "namespace", "sensitive": sensitive}}}
	}
	hub := interceptor.NewClient(cli.(client.WithWatch), interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			l, ok := list.(*unstructured.UnstructuredList)
			if !ok || l.GroupVersionKind().Group != "vela.oam.dev" {
				return c.List(ctx, list, opts...)
			}
			l.Items = []unstructured.Unstructured{listed("vela-tenant-retail", "queue", false), listed("vela-system", "db", true)}
			return refuse
		},
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			u, ok := o.(*unstructured.Unstructured)
			if !ok || u.GroupVersionKind().Group != "vela.oam.dev" {
				return c.Create(ctx, o, opts...)
			}
			if refuse != nil {
				return refuse
			}
			*asked = append(*asked, u.DeepCopy().Object)
			cfg := &configv1alpha1.Config{ObjectMeta: metav1.ObjectMeta{Namespace: u.GetNamespace(), Name: u.GetName()}}
			_ = c.Get(ctx, client.ObjectKeyFromObject(cfg), cfg)
			cfg.Spec = configv1alpha1.ConfigSpec{TemplateRef: &configv1alpha1.ConfigTemplateReference{Namespace: "vela-system", Name: "db"},
				PropertiesFrom: &configv1alpha1.PropertiesReference{SecretRef: configv1alpha1.SecretKeySelector{Name: u.GetName() + "-properties"}}}
			if cfg.ResourceVersion != "" {
				return c.Update(ctx, cfg)
			}
			return c.Create(ctx, cfg)
		},
	})
	served := meta.NewDefaultRESTMapper(nil)
	if !meta.IsNoMatchError(refuse) {
		served.Add(hubConfig, meta.RESTScopeNamespace)
	}
	svc.KubeClient, svc.ServerKubeClient, svc.ProjectService = mapped{hub, served}, hub, shopProject{}
	svc.Store = &tenancy.Store{Client: cli}
	return svc, cli, asked
}

func TestAProjectIsOfferedTheTemplatesTheHubSaysItMayUse(t *testing.T) {
	ctx := context.Background()
	svc, _, _ := templatesOnTenants(t, nil)
	list, err := svc.ListTemplates(ctx, "shop", configScopeProject)
	require.NoError(t, err)
	var names []string
	for _, tpl := range list {
		names = append(names, tpl.Namespace+"/"+tpl.Name)
	}
	require.Equal(t, []string{"vela-system/db", "vela-tenant-retail/queue"}, names)
	list, err = svc.ListTemplates(ctx, NoProject, "")
	require.NoError(t, err)
	require.Contains(t, keys(func() map[string]bool {
		m := map[string]bool{}
		for _, tpl := range list {
			m[tpl.Name] = true
		}
		return m
	}()), "hidden", "the hub's own list is whole")

	_, unknown := svc.GetTemplate(ctx, "shop", config.NamespacedName{Name: "no-such"})
	_, hidden := svc.GetTemplate(ctx, "shop", config.NamespacedName{Name: "hidden"})
	require.ErrorIs(t, hidden, bcode.ErrTemplateNotFound)
	require.Equal(t, unknown, hidden, "the same answer as a name no template has")
	_, err = svc.GetTemplate(ctx, "shop", config.NamespacedName{Name: "queue", Namespace: "vela-tenant-retail"})
	require.NoError(t, err, "its Tenant's")

	properties := `{"clusterName":"prod-eu-1","environment":"dev"}`
	_, err = svc.CreateConfig(ctx, "shop", apis.CreateConfigRequest{Name: "a", Template: apis.NamespacedName{Name: "hidden"}, Properties: properties})
	require.ErrorIs(t, err, bcode.ErrTemplateNotFound)
	_, err = svc.CreateConfig(ctx, "shop", apis.CreateConfigRequest{Name: "a", Template: apis.NamespacedName{Name: "queue", Namespace: "vela-tenant-retail"}, Properties: properties})
	require.NoError(t, err)

	svc, _, _ = templatesOnTenants(t, errors.New("the server is currently unable to handle the request"))
	_, err = svc.ListTemplates(ctx, "shop", configScopeProject)
	require.Error(t, err, "a hub that cannot say is not read as every template")
	svc, _, _ = templatesOnTenants(t, &meta.NoKindMatchError{GroupKind: configTemplateView.GroupKind()})
	list, err = svc.ListTemplates(ctx, "shop", configScopeProject)
	require.NoError(t, err, "a hub that serves no views")
	require.NotEmpty(t, list)
}

// refusesConfigs is a hub that finds a property missing.
type refusesConfigs struct{ client.Client }

func (r refusesConfigs) Create(ctx context.Context, o client.Object, opts ...client.CreateOption) error {
	if o.GetObjectKind().GroupVersionKind() == hubConfig {
		return apierrors.NewBadRequest(`property "host" is missing`)
	}
	return r.Client.Create(ctx, o, opts...)
}

func TestTheHubKeepsTheValuesOfASensitiveConfig(t *testing.T) {
	ctx := context.Background()
	svc, cli, asked := templatesOnTenants(t, nil)
	detail, err := svc.GetTemplate(ctx, "shop", config.NamespacedName{Name: "db"})
	require.NoError(t, err)
	require.True(t, detail.KeepsValues, "the form may be filled in")

	properties := `{"clusterName":"HUNTER2","environment":"dev"}`
	out, err := svc.CreateConfig(ctx, "shop", apis.CreateConfigRequest{Name: "orders", Alias: "Orders", Template: apis.NamespacedName{Name: "db"}, Properties: properties})
	require.NoError(t, err)
	require.Len(t, *asked, 1)
	require.Equal(t, "vela-system.db", (*asked)[0]["spec"].(map[string]interface{})["template"])
	require.Equal(t, "team-shop", (*asked)[0]["metadata"].(map[string]interface{})["namespace"])
	b, err := json.Marshal(out)
	require.NoError(t, err)
	require.NotContains(t, string(b), "HUNTER2")
	require.True(t, out.Sensitive)
	require.Equal(t, "orders-properties", out.PropertiesFrom.SecretRef.Name)

	// Other fields change with the saved values left where they are, which the person may not read.
	_, err = svc.UpdateConfig(ctx, "shop", "orders", apis.UpdateConfigRequest{Alias: "Mine", PropertiesFrom: out.PropertiesFrom})
	require.NoError(t, err)
	require.Len(t, *asked, 1)
	c := &configv1alpha1.Config{}
	require.NoError(t, cli.Get(ctx, client.ObjectKey{Namespace: "team-shop", Name: "orders"}, c))
	require.Equal(t, "Mine", c.Spec.Alias)
	require.Equal(t, "orders-properties", c.Spec.PropertiesFrom.SecretRef.Name)
	_, err = svc.UpdateConfig(ctx, "shop", "orders", apis.UpdateConfigRequest{PropertiesFrom: &apis.PropertiesFrom{SecretRef: apis.SecretKeyRef{Name: "another"}}})
	require.ErrorIs(t, err, bcode.ErrPropertiesSecretNotFound, "another Secret is still read as the person")

	_, err = svc.UpdateConfig(ctx, "shop", "orders", apis.UpdateConfigRequest{Properties: properties})
	require.NoError(t, err)
	require.Len(t, *asked, 2)

	// The hub's refusal is told as it is, not as a failure of VelaUX.
	refusing, _, _ := templatesOnTenants(t, nil)
	refusing.KubeClient = refusesConfigs{refusing.KubeClient}
	_, err = refusing.CreateConfig(ctx, "shop", apis.CreateConfigRequest{Name: "orders", Template: apis.NamespacedName{Name: "db"}, Properties: properties})
	var said *bcode.Bcode
	require.ErrorAs(t, err, &said)
	require.EqualValues(t, 400, said.HTTPCode)
	require.Contains(t, said.Message, `property "host" is missing`)

	svc, _, _ = templatesOnTenants(t, &meta.NoKindMatchError{GroupKind: configTemplateView.GroupKind()})
	detail, err = svc.GetTemplate(ctx, "shop", config.NamespacedName{Name: "db"})
	require.NoError(t, err)
	require.False(t, detail.KeepsValues)
	_, err = svc.CreateConfig(ctx, "shop", apis.CreateConfigRequest{Name: "orders", Template: apis.NamespacedName{Name: "db"}, Properties: properties})
	require.ErrorIs(t, err, bcode.ErrSensitiveConfigTemplate, "a hub that keeps no values")
}
