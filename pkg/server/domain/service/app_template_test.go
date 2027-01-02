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
	"testing"

	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/chart/charttest"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

type fields = map[string]interface{}

// libraryHub is a hub whose project in team-shop may install redis and go to two places, and whose views and webhook
// answer as refuse says. The namespaces its views were asked about are in asked.
type libraryHub struct {
	t *testing.T
	client.Client
	asked  []string
	refuse error
	// views is what every read of a view fails with.
	views error
	// noRender has the hub unable to render.
	noRender bool
	form     interface{}
	// forms are of the versions that have one of their own, and withdrawn is a version there no longer is.
	forms     map[string]interface{}
	withdrawn string
}

func newLibraryHub(t *testing.T) *libraryHub {
	t.Helper()
	h := &libraryHub{t: t, form: []interface{}{fields{"jsonKey": "size", "uiType": "Select", "sort": int64(1), "label": "Size", "description": ""}}}
	redis := func(version string) fields {
		return fields{"metadata": fields{"name": "vela-system.redis"}, "spec": fields{"home": "vela-system", "name": "redis", "title": "Redis", "category": "database",
			"version": version, "versions": []interface{}{"1.2.0", "1.1.0"}}}
	}
	ofView := func(o interface {
		GroupVersionKind() schema.GroupVersionKind
	}) bool {
		return o.GroupVersionKind().Group == "vela.oam.dev"
	}
	h.Client = interceptor.NewClient(fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "shop"},
			Status: v1alpha1.ProjectStatus{Phase: v1alpha1.NamespaceReady, Namespace: "team-shop"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "new"}},
	).Build(), interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			l, ok := list.(*unstructured.UnstructuredList)
			if !ok || !ofView(l) {
				return c.List(ctx, list, opts...)
			}
			o := client.ListOptions{}
			o.ApplyOptions(opts)
			h.asked = append(h.asked, o.Namespace)
			switch {
			case h.views != nil:
				return h.views
			case l.GetKind() == "DestinationList":
				l.Items = []unstructured.Unstructured{{Object: fields{"spec": fields{"cluster": "prod-eu", "env": "team-shop", "alias": "Production"}}},
					{Object: fields{"spec": fields{"cluster": "prod-eu", "env": "shop-live"}}}}
			default:
				zed := fields{"spec": fields{"home": "vela-system", "name": "a-web", "title": "Web Service", "version": "1.0.0", "versions": []interface{}{"1.0.0"}}}
				l.Items = []unstructured.Unstructured{{Object: zed}, {Object: redis("1.2.0")}}
			}
			return nil
		},
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			u, ok := obj.(*unstructured.Unstructured)
			if !ok || !ofView(u) {
				return c.Get(ctx, key, obj, opts...)
			}
			h.asked = append(h.asked, key.Namespace)
			version := map[string]string{"vela-system.redis": "1.2.0", "vela-system.redis-v1.2.0": "1.2.0", "vela-system.redis-v1.1.0": "1.1.0"}[key.Name]
			if h.views != nil {
				return h.views
			}
			if version == "" || version == h.withdrawn {
				return apierrors.NewNotFound(schema.GroupResource{Resource: "templates"}, key.Name)
			}
			gvk := u.GroupVersionKind()
			u.Object = redis(version)
			u.SetGroupVersionKind(gvk)
			spec := u.Object["spec"].(fields)
			if h.form != nil {
				spec["uiSchema"] = h.form
			}
			if form, ok := h.forms[version]; ok {
				spec["uiSchema"] = form
			}
			spec["schema"] = fields{"type": "object", "properties": fields{"memory": fields{"type": "string", "title": "memory"}}}
			return nil
		},
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			u, ok := o.(*unstructured.Unstructured)
			if !ok || !ofView(u) {
				if h.refuse != nil {
					return h.refuse
				}
				return c.Create(ctx, o, opts...)
			}
			if h.noRender {
				return apierrors.NewForbidden(schema.GroupResource{Resource: "renders"}, "", errors.New("no"))
			}
			made := []interface{}{fields{"component": "cache", "from": "output",
				"object": fields{"apiVersion": "v1", "kind": "Secret", "metadata": fields{"name": "cache"}, "stringData": fields{"password": "hunter2"}}}}
			// The older version makes a Service as well, and the size is in a StatefulSet.
			if version, _, _ := unstructured.NestedString(u.Object, "spec", "template", "version"); version == "1.1.0" {
				made = append(made, fields{"component": "cache", "from": "outputs", "object": fields{"apiVersion": "v1", "kind": "Service", "metadata": fields{"name": "cache"}}})
			}
			if size, found, _ := unstructured.NestedString(u.Object, "spec", "parameters", "size"); found {
				made = append(made, fields{"component": "cache", "from": "outputs", "object": fields{"apiVersion": "apps/v1", "kind": "StatefulSet", "metadata": fields{"name": "cache"}, "spec": fields{"size": size}}})
			}
			u.Object["status"] = fields{"objects": made}
			return nil
		},
		Update: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			if h.refuse != nil {
				return h.refuse
			}
			return c.Update(ctx, o, opts...)
		},
	})
	return h
}

func (h *libraryHub) service(store datastore.DataStore) *appTemplateServiceImpl {
	return &appTemplateServiceImpl{Store: store, KubeClient: h, ServerKubeClient: charttest.AsInstalled(h.t, h.Client)}
}

func codeOf(t *testing.T, err error) int32 {
	t.Helper()
	var b *bcode.Bcode
	require.ErrorAs(t, err, &b)
	return b.BusinessCode
}

func TestTheLibraryIsWhatTheHubSaysTheProjectMayInstall(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	svc := h.service(&tenancy.Store{Client: h.Client})
	list, err := svc.ListAppTemplates(ctx, "shop")
	require.NoError(t, err)
	require.Equal(t, []string{"redis", "a-web"}, []string{list[0].Name, list[1].Name}, "by title")
	require.Equal(t, []string{"team-shop"}, h.asked)

	list, err = svc.ListAppTemplates(ctx, "new")
	require.NoError(t, err)
	require.Equal(t, []apisv1.AppTemplate{}, list, "a project with no namespace yet has none")

	h.views = errors.New("the server is currently unable to handle the request")
	_, err = svc.ListAppTemplates(ctx, "shop")
	require.ErrorContains(t, err, "unable to handle", "a hub that cannot say is not read as an empty Library")
	h.views = &meta.NoKindMatchError{GroupKind: templateView.GroupKind()}
	_, err = svc.ListAppTemplates(ctx, "shop")
	require.Equal(t, bcode.ErrAppTemplatesNotServed.BusinessCode, codeOf(t, err))
}

func TestATemplatesFormAndWhereItGoes(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	svc := h.service(&tenancy.Store{Client: h.Client})
	got, err := svc.DetailAppTemplate(ctx, "shop", "redis", "")
	require.NoError(t, err)
	require.Equal(t, "1.2.0", got.Version)
	require.Contains(t, string(got.UISchema), `"jsonKey":"size"`, "the hub's own form")
	require.Len(t, got.Places, 1)
	require.Equal(t, []apisv1.AppTemplateDestination{{Name: "prod-eu.team-shop", Cluster: "prod-eu", Alias: "Production", Namespace: "team-shop"},
		{Name: "prod-eu.shop-live", Cluster: "prod-eu", Namespace: "shop-live"}}, got.Places[0].Destinations)

	h.form = nil
	got, err = svc.DetailAppTemplate(ctx, "shop", "redis", "1.1.0")
	require.NoError(t, err)
	require.Equal(t, "1.1.0", got.Version)
	require.Contains(t, string(got.UISchema), `"jsonKey":"memory"`, "from the parameters alone")

	for _, version := range []string{"9.9.9", ""} {
		_, err = svc.DetailAppTemplate(ctx, "shop", map[string]string{"9.9.9": "redis", "": "hidden"}[version], version)
		require.Equal(t, bcode.ErrAppTemplateNotFound.BusinessCode, codeOf(t, err))
	}
}

func TestAnInstallIsWrittenToTheHub(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	svc := h.service(&tenancy.Store{Client: h.Client})
	req := apisv1.InstallAppTemplateRequest{Name: "cache", Destinations: []string{"prod-eu.team-shop", "prod-eu.shop-live"},
		Parameters: map[string]interface{}{"replicas": float64(3)}}

	preview, err := svc.PreviewAppTemplate(ctx, "shop", "redis", req)
	require.NoError(t, err)
	require.Equal(t, &apisv1.AppTemplatePreview{Objects: []apisv1.AppTemplateObject{{Kind: "Secret", Name: "cache", Component: "cache"}}}, preview)
	raw, err := json.Marshal(preview)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "hunter2")
	app := &v1beta1.Application{}
	at := client.ObjectKey{Namespace: "team-shop", Name: "cache"}
	require.True(t, apierrors.IsNotFound(h.Client.Get(ctx, at, app)), "a preview writes nothing")

	made, err := svc.InstallAppTemplate(ctx, "shop", "redis", req)
	require.NoError(t, err)
	require.Equal(t, &apisv1.InstallAppTemplateResponse{Name: "cache", Namespace: "team-shop", ConfigNamespace: "team-shop", RunsIn: []apisv1.ClusterTarget{
		{ClusterName: "prod-eu", Namespace: "team-shop"}, {ClusterName: "prod-eu", Namespace: "shop-live"}}}, made)
	require.NoError(t, h.Client.Get(ctx, at, app))
	require.Equal(t, &v1beta1.ApplicationTemplateRef{Name: "redis", Version: "1.2.0"}, app.Spec.Template, "the version is written down")
	require.JSONEq(t, `{"replicas":3}`, string(app.Spec.Parameters.Raw))
	require.Len(t, app.Spec.Policies, 2)
	require.JSONEq(t, `{"clusters":["prod-eu"]}`, string(app.Spec.Policies[0].Properties.Raw))
	require.JSONEq(t, `{"clusters":["prod-eu"],"namespace":"shop-live"}`, string(app.Spec.Policies[1].Properties.Raw))

	_, err = svc.InstallAppTemplate(ctx, "shop", "redis", req)
	require.Equal(t, bcode.ErrAppTemplateNameTaken.BusinessCode, codeOf(t, err))
	h.refuse = apierrors.NewAlreadyExists(schema.GroupResource{Resource: "applications"}, "cache") // the fake client's dry run does not say so
	preview, err = svc.PreviewAppTemplate(ctx, "shop", "redis", req)
	require.NoError(t, err)
	require.Equal(t, bcode.ErrAppTemplateNameTaken.Message, preview.Refused)
	h.refuse = nil

	for _, bad := range []apisv1.InstallAppTemplateRequest{{Name: "b", Env: "prod"}, {Name: "b", Destinations: []string{"other.team-shop"}}} {
		_, err = svc.InstallAppTemplate(ctx, "shop", "redis", bad)
		require.Equal(t, bcode.ErrAppTemplatePlace.BusinessCode, codeOf(t, err), fmt.Sprint(bad))
	}
}

func TestTheHubsRefusalIsShownAsItSaysIt(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	svc := h.service(&tenancy.Store{Client: h.Client})
	h.refuse = &apierrors.StatusError{ErrStatus: metav1.Status{Code: 400, Reason: metav1.StatusReasonBadRequest,
		Message: `admission webhook "validating.core.oam.dev.v1beta1.applications" denied the request:  1) "spec.parameters": size: must be small or large. (requestUID=1-2)`}}
	req := apisv1.InstallAppTemplateRequest{Name: "cache"}
	preview, err := svc.PreviewAppTemplate(ctx, "shop", "redis", req)
	require.NoError(t, err)
	require.Equal(t, "size: must be small or large", preview.Refused)
	_, err = svc.InstallAppTemplate(ctx, "shop", "redis", req)
	require.Equal(t, bcode.ErrAppTemplateRefused.BusinessCode, codeOf(t, err))
	require.ErrorContains(t, err, "size: must be small or large")

	h.refuse, h.noRender = nil, true
	preview, err = svc.PreviewAppTemplate(ctx, "shop", "redis", req)
	require.NoError(t, err)
	require.Equal(t, &apisv1.AppTemplatePreview{Unknown: true}, preview, "it is admitted, so it can be installed")
}

func TestWithTenantsOffAnInstallGoesToAnEnvsTargets(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, h.Client)
	require.NoError(t, err)
	for _, e := range []datastore.Entity{&model.Project{Name: "shop", Namespace: "shop-home"}, &model.Env{Name: "prod", Alias: "Production", Namespace: "shop-prod", Project: "shop", Targets: []string{"eu"}},
		&model.Env{Name: "dev", Namespace: "shop-dev", Project: "shop"},
		&model.Target{Name: "eu", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "prod-eu", Namespace: "live"}}} {
		require.NoError(t, store.Add(ctx, e))
	}
	svc := h.service(store)
	got, err := svc.DetailAppTemplate(ctx, "shop", "redis", "")
	require.NoError(t, err)
	require.ElementsMatch(t, []apisv1.AppTemplatePlace{{Env: "prod", Alias: "Production"}, {Env: "dev"}}, got.Places)

	for env, want := range map[string]struct {
		namespace string
		policies  int
		runsIn    apisv1.ClusterTarget
	}{"prod": {"shop-prod", 1, apisv1.ClusterTarget{ClusterName: "prod-eu", Namespace: "live"}},
		"dev": {"shop-dev", 0, apisv1.ClusterTarget{ClusterName: "local", Namespace: "shop-dev"}}} {
		made, err := svc.InstallAppTemplate(ctx, "shop", "redis", apisv1.InstallAppTemplateRequest{Name: "cache", Env: env})
		require.NoError(t, err)
		require.Equal(t, "shop-home", made.ConfigNamespace)
		require.Equal(t, []apisv1.ClusterTarget{want.runsIn}, made.RunsIn)
		app := &v1beta1.Application{}
		require.NoError(t, h.Client.Get(ctx, client.ObjectKey{Namespace: want.namespace, Name: "cache"}, app))
		require.Len(t, app.Spec.Policies, want.policies)
	}
	list, err := svc.ListAppTemplates(ctx, "empty")
	require.NoError(t, err)
	require.Empty(t, list, "a project with no env has nowhere to install")
}
