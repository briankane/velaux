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
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/apptemplate/registry"
	"github.com/oam-dev/kubevela/pkg/oam"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const (
	webMetadata = "name: web\ntitle: Web Service\nrequires: {definitions: [{kind: component, name: webservice}]}\n"
	webCUE      = "parameter: {\n\t// +usage=The image\n\timage: *\"nginx\" | string\n}\noutput: components: [{name: context.install.name, type: \"webservice\", properties: image: parameter.image}]\n"
)

// chartsOf serves a chart repository holding templates, each a metadata.yaml and its CUE.
func chartsOf(t *testing.T, templates ...[2]string) string {
	t.Helper()
	files, entries := map[string][]byte{}, map[string][]interface{}{}
	for _, tpl := range templates {
		dir := t.TempDir()
		for name, body := range map[string]string{"metadata.yaml": tpl[0], "template.cue": tpl[1], "README.md": "# Read me"} {
			require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0600))
		}
		p, err := registry.Pack(dir)
		require.NoError(t, err)
		file := p.Name + "-" + p.Version + ".tgz"
		files["/charts/"+file] = p.Archive
		entries[p.Name] = append(entries[p.Name], fields{"name": p.Name, "version": p.Version, "urls": []string{"charts/" + file}})
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/index.yaml" {
			_ = json.NewEncoder(w).Encode(fields{"apiVersion": "v1", "entries": entries})
			return
		}
		_, _ = w.Write(files[r.URL.Path])
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func templateRevision(name, version string, spec v1alpha1.ApplicationTemplateSpec) *v1alpha1.ApplicationTemplateRevision {
	return &v1alpha1.ApplicationTemplateRevision{
		ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: kvtenancy.RevisionName(name, version), Labels: map[string]string{oam.LabelTemplateName: name}},
		Spec: v1alpha1.ApplicationTemplateRevisionSpec{Version: version, Hash: kvtenancy.SpecHash(spec), Template: spec,
			Definitions: []v1alpha1.PinnedDefinition{{Kind: v1alpha1.DefinitionKindComponent, Name: "webservice", Type: "webservice@v1", Version: "1.0.0"}}}}
}

func madeBy(ns, name, template, version string) *v1beta1.Application {
	return &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name}, Spec: v1beta1.ApplicationSpec{Template: &v1beta1.ApplicationTemplateRef{Name: template, Version: version}}}
}

// platformHub is a hub whose controller answers a template that is written with says, or publishes it for no says.
type platformHub struct {
	client.Client
	says     string
	noApps   bool
	silent   bool
	refusing error
}

func newPlatformHub(t *testing.T, repo string, objects ...client.Object) *platformHub {
	t.Helper()
	h := &platformHub{}
	regs, err := json.Marshal(fields{"charts": fields{"name": "charts", "helm": fields{"url": repo}}})
	require.NoError(t, err)
	webservice := &v1beta1.ComponentDefinition{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "webservice"}, Spec: v1beta1.ComponentDefinitionSpec{Version: "1.0.0"},
		Status: v1beta1.ComponentDefinitionStatus{LatestRevision: &common.Revision{Name: "webservice-v1.0.0", Revision: 1}}}
	revision := &v1beta1.DefinitionRevision{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "webservice-v1.0.0"},
		Spec: v1beta1.DefinitionRevisionSpec{Revision: 1, DefinitionType: common.ComponentType, ComponentDefinition: *webservice}}
	decide := func(ctx context.Context, c client.WithWatch, o client.Object) error {
		tpl, ok := o.(*v1alpha1.ApplicationTemplate)
		if !ok || h.silent {
			return nil
		}
		if h.says == "" {
			return c.Create(ctx, templateRevision(tpl.Name, tpl.Annotations[v1alpha1.AnnotationTemplateVersion], tpl.Spec))
		}
		tpl.Status.Conditions = []metav1.Condition{{Type: "Published", Status: "False", Reason: "No", Message: h.says, ObservedGeneration: tpl.Generation}}
		return c.Status().Update(ctx, tpl)
	}
	h.Client = interceptor.NewClient(fake.NewClientBuilder().WithScheme(common2.Scheme).WithStatusSubresource(&v1alpha1.ApplicationTemplate{}).
		WithObjects(append(objects, webservice, revision, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "vela-addon-registry"}, Data: map[string]string{"registries": string(regs)}})...).Build(), interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*v1beta1.ApplicationList); ok && h.noApps {
				return apierrors.NewForbidden(schema.GroupResource{Resource: "applications"}, "", errors.New("no"))
			}
			return c.List(ctx, list, opts...)
		},
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			if h.refusing != nil {
				return h.refusing
			}
			if err := c.Create(ctx, o, opts...); err != nil {
				return err
			}
			return decide(ctx, c, o)
		},
		Update: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			if err := c.Update(ctx, o, opts...); err != nil {
				return err
			}
			return decide(ctx, c, o)
		},
	})
	return h
}

func (h *platformHub) service() *appTemplateServiceImpl {
	return &appTemplateServiceImpl{KubeClient: h, ServerKubeClient: h}
}

func quickly(t *testing.T) {
	was := []time.Duration{publishWait, publishSettle, publishPoll}
	publishWait, publishSettle, publishPoll = 300*time.Millisecond, 0, 10*time.Millisecond
	t.Cleanup(func() { publishWait, publishSettle, publishPoll = was[0], was[1], was[2] })
}

func webRequest(version string) apisv1.PublishAppTemplateRequest {
	return apisv1.PublishAppTemplateRequest{Registry: "charts", Name: "web", Version: version}
}

func TestTheHubsTemplatesAndWhatIsMadeFromThem(t *testing.T) {
	ctx := utils.WithUserInProject(context.Background(), "ada", "", []string{model.RoleAdmin})
	old, now := v1alpha1.ApplicationTemplateSpec{Title: "Old", Files: map[string]string{"README.md": "old"}}, v1alpha1.ApplicationTemplateSpec{Title: "Web Service", Files: map[string]string{"README.md": "now"}}
	draft := &v1alpha1.ApplicationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "draft"}}
	draft.Status.Conditions = []metav1.Condition{{Type: "Published", Status: "False", Message: "needs addon x"}}
	h := newPlatformHub(t, "http://unused", draft,
		&v1alpha1.ApplicationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "web"}, Spec: old},
		templateRevision("web", "1.9.0", old), templateRevision("web", "1.10.0", now), templateRevision("web", "2.0.0-beta.1", old),
		madeBy("shop", "a", "web", "1.10.0"), madeBy("shop", "b", "web", "v1.9.0"), madeBy("shop", "beta", "web", "2.0.0-beta.1"), madeBy("shop", "c", "other", "1.0.0"),
		&v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "plain"}})
	svc := h.service()

	list, err := svc.ListPublishedAppTemplates(ctx)
	require.NoError(t, err)
	require.Len(t, list, 2)
	require.Equal(t, "needs addon x", list[0].Problem)
	require.Empty(t, list[0].Version)
	web := list[1]
	require.Equal(t, "Web Service", web.Title, "as its newest release says, and not the last thing written")
	require.Equal(t, "1.10.0", web.Version)
	require.Equal(t, []string{"2.0.0-beta.1", "1.10.0", "1.9.0"}, web.Versions)
	require.Equal(t, &apisv1.AppTemplateInstalls{Total: 3, Behind: 1}, web.Installs, "one ahead of the newest release is not behind")
	require.Nil(t, web.Access, "without Tenants nobody is granted a template")

	got, err := svc.DetailPublishedAppTemplate(ctx, "web")
	require.NoError(t, err)
	require.Equal(t, "now", got.Readme)
	require.Equal(t, 1, got.Releases[2].Installs)
	require.Equal(t, []apisv1.AppTemplateDefinition{{Kind: "component", Type: "webservice", Version: "1.0.0"}}, got.Releases[0].Definitions)
	require.Equal(t, apisv1.AppTemplateMade{Name: "b", Namespace: "shop", Version: "1.9.0", Behind: true}, got.Made[1])
	_, err = svc.DetailPublishedAppTemplate(ctx, "nothing")
	require.Equal(t, bcode.ErrAppTemplateNotFound.BusinessCode, codeOf(t, err))

	viewer := utils.WithUserInProject(context.Background(), "vic", "", []string{"template-viewer"})
	list, err = svc.ListPublishedAppTemplates(viewer)
	require.NoError(t, err)
	require.Nil(t, list[1].Installs, "a platform role reaches no project's Applications")
	got, err = svc.DetailPublishedAppTemplate(viewer, "web")
	require.NoError(t, err)
	require.Nil(t, got.Installs)
	require.Empty(t, got.Made)
	require.Zero(t, got.Releases[2].Installs)

	h.noApps = true
	list, err = svc.ListPublishedAppTemplates(ctx)
	require.NoError(t, err)
	require.Nil(t, list[1].Installs, "nothing is said of what the person may not read")
}

func TestWithTenantsOnATemplateSaysWhoMayInstallIt(t *testing.T) {
	h := newPlatformHub(t, "http://unused", &v1alpha1.ApplicationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "web"}},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}, Spec: v1alpha1.TenantSpec{Grants: []string{"vela:templates:vela-system.web"}}})
	svc := h.service()
	svc.Store = &tenancy.Store{Client: h.Client}
	list, err := svc.ListPublishedAppTemplates(context.Background())
	require.NoError(t, err)
	require.Equal(t, &apisv1.AppTemplateAccess{Role: "vela:templates:vela-system.web", Tenants: []apisv1.NameAlias{{Name: "retail", Alias: "retail"}}, Projects: []apisv1.NameAlias{}}, list[0].Access)
}

func TestPublishingFromARegistry(t *testing.T) {
	quickly(t)
	ctx := context.Background()
	repo := chartsOf(t, [2]string{webMetadata + "version: 1.0.0\n", webCUE}, [2]string{webMetadata + "version: 1.1.0\n", webCUE},
		[2]string{strings.Replace(webMetadata, "webservice}]", "webservice}, {kind: trait, name: gateway}], addons: [{name: ingress}]", 1) + "version: 2.0.0\n", webCUE},
		[2]string{webMetadata + "version: 3.0.0\n", strings.Replace(webCUE, "\timage:", "\t// +ui:type=Password\n\tsecret?: string\n\timage:", 1)},
		[2]string{webMetadata + "version: 4.0.0\n", strings.Replace(webCUE, `type: "webservice"`, `type: "worker"`, 1)})
	h := newPlatformHub(t, repo)
	svc := h.service()

	names, err := svc.ListAppTemplateRegistries(ctx)
	require.NoError(t, err)
	require.Contains(t, names, "charts")

	check, err := svc.CheckAppTemplatePublish(ctx, webRequest("1.0.0"))
	require.NoError(t, err)
	require.Empty(t, check.Problems)
	require.False(t, check.Published)
	require.Equal(t, "# Read me", check.Readme)
	require.Equal(t, []apisv1.AppTemplateDefinition{{Kind: "component", Type: "webservice", Version: "1.0.0"}}, check.Definitions)
	list := &v1alpha1.ApplicationTemplateList{}
	require.NoError(t, h.List(ctx, list))
	require.Empty(t, list.Items, "a check writes nothing")

	for _, version := range []string{"1.0.0", "1.1.0", "1.0.0"} {
		made, err := svc.PublishAppTemplate(ctx, webRequest(version))
		require.NoError(t, err)
		require.Equal(t, &apisv1.PublishAppTemplateResponse{Name: "web", Version: version}, made)
	}
	found, err := svc.ListRegistryAppTemplates(ctx, "charts")
	require.NoError(t, err)
	require.Equal(t, []apisv1.RegistryAppTemplate{{Name: "web", Versions: []string{"4.0.0", "3.0.0", "2.0.0", "1.1.0", "1.0.0"}, Newest: "4.0.0", Published: []string{"1.1.0", "1.0.0"}}}, found)
	check, err = svc.CheckAppTemplatePublish(ctx, webRequest("1.0.0"))
	require.NoError(t, err)
	require.True(t, check.Published)

	check, err = svc.CheckAppTemplatePublish(ctx, webRequest("2.0.0"))
	require.NoError(t, err)
	require.Len(t, check.Problems, 2, "all of it at once: %v", check.Problems)
	require.Contains(t, strings.Join(check.Problems, "\n"), "addon ingress")

	for version, why := range map[string]string{"3.0.0": "secret takes a password", "4.0.0": "worker"} {
		check, err = svc.CheckAppTemplatePublish(ctx, webRequest(version))
		require.NoError(t, err)
		require.Contains(t, strings.Join(check.Problems, "\n"), why)
		_, err = svc.PublishAppTemplate(ctx, webRequest(version))
		require.Equal(t, bcode.ErrAppTemplateNotPublished.BusinessCode, codeOf(t, err), "a check that is skipped changes nothing")
		require.ErrorContains(t, err, why)
	}

	for _, bad := range []apisv1.PublishAppTemplateRequest{{Registry: "gone", Name: "web", Version: "1.0.0"}, {Registry: "charts", Name: "nothing", Version: "1.0.0"}, webRequest("9.9.9")} {
		_, err = svc.PublishAppTemplate(ctx, bad)
		require.Equal(t, bcode.ErrAppTemplateRegistry.BusinessCode, codeOf(t, err))
	}
	_, err = svc.ListRegistryAppTemplates(ctx, "gone")
	require.Equal(t, bcode.ErrAppTemplateRegistry.BusinessCode, codeOf(t, err))
}

func TestAPublishedVersionIsNeverReplaced(t *testing.T) {
	ctx := context.Background()
	h := newPlatformHub(t, chartsOf(t, [2]string{webMetadata + "version: 1.0.0\n", webCUE}), templateRevision("web", "1.0.0", v1alpha1.ApplicationTemplateSpec{Title: "Another"}))
	check, err := h.service().CheckAppTemplatePublish(ctx, webRequest("1.0.0"))
	require.NoError(t, err)
	require.Contains(t, check.Problems[0], "published with other content")
	_, err = h.service().PublishAppTemplate(ctx, webRequest("1.0.0"))
	require.ErrorContains(t, err, "published with other content")
}

func TestWhatTheHubSaysOfAVersionIsShown(t *testing.T) {
	quickly(t)
	ctx := context.Background()
	h := newPlatformHub(t, chartsOf(t, [2]string{webMetadata + "version: 1.0.0\n", webCUE}))
	h.says = "needs component webservice >=2"
	_, err := h.service().PublishAppTemplate(ctx, webRequest("1.0.0"))
	require.Equal(t, bcode.ErrAppTemplateNotPublished.BusinessCode, codeOf(t, err))
	require.ErrorContains(t, err, "webservice >=2")

	h = newPlatformHub(t, chartsOf(t, [2]string{webMetadata + "version: 1.0.0\n", webCUE}))
	h.silent = true
	made, err := h.service().PublishAppTemplate(ctx, webRequest("1.0.0"))
	require.NoError(t, err)
	require.True(t, made.Pending)

	h = newPlatformHub(t, chartsOf(t, [2]string{webMetadata + "version: 1.0.0\n", webCUE}))
	h.refusing = apierrors.NewForbidden(schema.GroupResource{Resource: "applicationtemplates"}, "web", errors.New("you may not"))
	_, err = h.service().PublishAppTemplate(ctx, webRequest("1.0.0"))
	require.ErrorContains(t, err, "you may not")
}

func TestATemplateSaysWhenItsDefinitionsHaveChanged(t *testing.T) {
	def := &v1beta1.ComponentDefinition{
		ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "demo-v1alpha1-server",
			Labels:      map[string]string{"definition.oam.dev/crate": "demo", "definition.oam.dev/crate-api-version": "v1alpha1", "definition.oam.dev/name": "server"},
			Annotations: map[string]string{"definition.oam.dev/crate-full-name": "demo-v1alpha1-server"}},
		Spec:   v1beta1.ComponentDefinitionSpec{Crate: "demo", APIVersion: "v1alpha1", Version: "1.1.0"},
		Status: v1beta1.ComponentDefinitionStatus{LatestRevision: &common.Revision{Name: "demo-v1alpha1-server-v1.1.0", RevisionHash: "bbb"}}}
	at := &v1beta1.DefinitionRevision{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "demo-v1alpha1-server-v1.1.0"}, Spec: v1beta1.DefinitionRevisionSpec{ComponentDefinition: *def}}
	uses := func(version, definition, hash string) *v1alpha1.ApplicationTemplateRevision {
		rev := templateRevision("web", version, v1alpha1.ApplicationTemplateSpec{Title: "Web"})
		rev.Spec.Definitions = append(rev.Spec.Definitions, v1alpha1.PinnedDefinition{Kind: v1alpha1.DefinitionKindComponent, Name: "demo/v1alpha1/server", Type: "demo/v1alpha1/server", Version: definition, RevisionHash: hash})
		return rev
	}
	tpl := &v1alpha1.ApplicationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "web"}}
	webservice := apisv1.AppTemplateDefinition{Kind: "component", Type: "webservice", Version: "1.0.0"}

	s := newPlatformHub(t, "", tpl, def, at, uses("1.0.0", "1.0.0", "aaa"), uses("1.1.0", "1.1.0", "bbb")).service()
	list, err := s.ListPublishedAppTemplates(context.Background())
	require.NoError(t, err)
	require.False(t, list[0].Changed, "only its newest release counts")
	detail, err := s.DetailPublishedAppTemplate(context.Background(), "web")
	require.NoError(t, err)
	require.False(t, detail.Changed)
	require.Equal(t, []apisv1.AppTemplateDefinition{webservice, {Kind: "component", Type: "demo/v1alpha1/server", Version: "1.1.0"}}, detail.Releases[0].Definitions)
	require.Equal(t, []apisv1.AppTemplateDefinition{webservice, {Kind: "component", Type: "demo/v1alpha1/server", Version: "1.0.0", Changed: true, Now: "1.1.0"}}, detail.Releases[1].Definitions)

	s = newPlatformHub(t, "", tpl, uses("1.0.0", "1.0.0", "aaa")).service()
	list, err = s.ListPublishedAppTemplates(context.Background())
	require.NoError(t, err)
	require.True(t, list[0].Changed)
	detail, err = s.DetailPublishedAppTemplate(context.Background(), "web")
	require.NoError(t, err)
	require.True(t, detail.Changed)
	require.True(t, detail.Releases[0].Definitions[1].Gone)
}
