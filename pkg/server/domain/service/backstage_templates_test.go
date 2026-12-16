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
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/oam"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagetemplate"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// templateReader may read definition schemas when schemas is set, and the
// environments of its projects.
type templateReader struct {
	RBACService
	schemas  bool
	projects map[string]bool
}

func (r templateReader) Allows(_ context.Context, resource string, pathParameter func(string) string, actions ...string) (bool, error) {
	switch {
	case resource == "definition" && len(actions) == 1 && actions[0] == actionSchema:
		return r.schemas, nil
	case resource == "environment" && len(actions) == 1 && actions[0] == actionDetail:
		return r.projects[pathParameter("projectName")], nil
	}
	return false, nil
}

// fixtureSchema is a definition's schema ConfigMap as the controller writes
// it, from the template tests' fixtures.
func fixtureSchema(t *testing.T, kind, name, fixture string) *corev1.ConfigMap {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("backstagetemplate/testdata/schemas", fixture))
	require.NoError(t, err)
	var f struct {
		OpenAPI json.RawMessage `json:"openapi"`
		UI      json.RawMessage `json:"ui"`
	}
	require.NoError(t, json.Unmarshal(raw, &f))
	return &corev1.ConfigMap{
		ObjectMeta: metav1.ObjectMeta{Name: kind + "-schema-" + name, Namespace: types.DefaultKubeVelaNS},
		Data:       map[string]string{types.OpenapiV3JSONSchema: string(f.OpenAPI), types.DefaultUISchema: string(f.UI)},
	}
}

func globalDefinition(u unstructured.Unstructured) *unstructured.Unstructured {
	u.SetNamespace(types.DefaultKubeVelaNS)
	return &u
}

func templateTrait(name string, appliesTo ...string) *unstructured.Unstructured {
	applies := make([]any, 0, len(appliesTo))
	for _, a := range appliesTo {
		applies = append(applies, a)
	}
	return &unstructured.Unstructured{Object: map[string]any{
		"apiVersion": definitionAPIVersion,
		"kind":       kindTraitDefinition,
		"metadata":   map[string]any{"name": name, "namespace": types.DefaultKubeVelaNS},
		"spec":       map[string]any{"appliesToWorkloads": applies},
	}}
}

// templateHub is a hub with webservice and worker, and beside them an
// abstract, a retired, a hidden, a restricted and an addon-gated component
// type, each using webservice's schema; envs Shop Prod (project shop, alias
// Shop) and Billing (project finance), and traits scaler and labels.
func templateHub(t *testing.T, reader templateReader, objs ...client.Object) *backstageTemplateServiceImpl {
	t.Helper()
	ctx := context.Background()
	abstract := componentDefinition("base-svc", nil, nil)
	abstract.Object["spec"].(map[string]any)["abstract"] = true
	retired := componentDefinition("old-svc", nil, nil)
	retired.SetLabels(map[string]string{oam.LabelDefinitionRetired: "true"})
	hidden := componentDefinition("hidden-svc", nil, nil)
	hidden.SetLabels(map[string]string{types.LabelDefinitionHidden: "true"})
	restricted := componentDefinition("shop-only", map[string]any{"namespaces": []any{"shop"}}, nil)
	gated := componentDefinition("keda-svc", nil, map[string]string{AnnoDefinitionRequiresAddon: "keda"})
	objects := []client.Object{
		globalDefinition(componentDefinition("webservice", nil, map[string]string{"definition.oam.dev/description": "A web service."})),
		globalDefinition(componentDefinition("worker", nil, nil)),
		globalDefinition(abstract), globalDefinition(retired), globalDefinition(hidden), globalDefinition(restricted), globalDefinition(gated),
		templateTrait("scaler", "deployments.apps"),
		templateTrait("labels"),
		templateTrait("cronish", "cronjobs.batch"),
		fixtureSchema(t, "component", "webservice", "component-webservice.json"),
		fixtureSchema(t, "component", "worker", "component-worker.json"),
		fixtureSchema(t, "trait", "scaler", "trait-scaler.json"),
		fixtureSchema(t, "trait", "labels", "trait-labels.json"),
	}
	for _, n := range []string{"base-svc", "old-svc", "hidden-svc", "shop-only", "keda-svc"} {
		objects = append(objects, fixtureSchema(t, "component", n, "component-webservice.json"))
	}
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(append(objects, objs...)...).Build()
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, cli)
	require.NoError(t, err)
	require.NoError(t, store.Add(ctx, &model.Project{Name: "shop", Alias: "Shop"}))
	require.NoError(t, store.Add(ctx, &model.Project{Name: "finance"}))
	require.NoError(t, store.Add(ctx, &model.Env{Name: "shop-prod", Alias: "Shop Prod", Project: "shop", Namespace: "shop"}))
	require.NoError(t, store.Add(ctx, &model.Env{Name: "billing", Alias: "Billing", Project: "finance", Namespace: "billing"}))
	defs := &definitionServiceImpl{Store: store, KubeClient: cli, ServerKubeClient: cli}
	return &backstageTemplateServiceImpl{Store: store, ServerKubeClient: cli, RbacService: reader, DefinitionService: defs, now: time.Now}
}

func templateNames(templates []*backstagetemplate.Map) []string {
	var out []string
	for _, t := range templates {
		meta, _ := t.Get("metadata")
		name, _ := meta.(*backstagetemplate.Map).Get("name")
		out = append(out, name.(string))
	}
	return out
}

func allProjects() templateReader {
	return templateReader{schemas: true, projects: map[string]bool{"shop": true, "finance": true}}
}

func TestAHubServesATemplatePerComponentTypeItOffers(t *testing.T) {
	svc := templateHub(t, allProjects())
	got, err := svc.HubTemplates(context.Background(), TemplateRead{Components: []string{"*"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"kubevela-shop-only", "kubevela-webservice", "kubevela-worker"}, templateNames(got),
		"no abstract, retired, hidden or addon-gated type")
}

func TestTheReadNamesTheComponentsAndTraits(t *testing.T) {
	svc := templateHub(t, allProjects())
	got, err := svc.HubTemplates(context.Background(), TemplateRead{})
	require.NoError(t, err)
	assert.Equal(t, []string{"kubevela-webservice", "kubevela-worker"}, templateNames(got), "the default components")

	got, err = svc.HubTemplates(context.Background(), TemplateRead{Components: []string{"webservice"}, Traits: []string{"labels"}})
	require.NoError(t, err)
	require.Equal(t, []string{"kubevela-webservice"}, templateNames(got))
	body, err := json.Marshal(got[0])
	require.NoError(t, err)
	assert.Contains(t, string(body), `"const":"labels"`)
	assert.NotContains(t, string(body), `"const":"scaler"`, "scaler applies, but the read leaves it out")
	assert.NotContains(t, string(body), `"const":"cronish"`, "cronish doesn't apply to a Deployment")
}

func TestAReaderWhoMayNotReadSchemasIsRefused(t *testing.T) {
	svc := templateHub(t, templateReader{projects: map[string]bool{"shop": true}})
	_, err := svc.HubTemplates(context.Background(), TemplateRead{})
	var code *bcode.Bcode
	require.True(t, errors.As(err, &code))
	assert.Equal(t, int32(403), code.HTTPCode)
}

func TestAReaderIsOfferedTheNamespacesOfTheirEnvs(t *testing.T) {
	svc := templateHub(t, templateReader{schemas: true, projects: map[string]bool{"finance": true}})
	got, err := svc.HubTemplates(context.Background(), TemplateRead{Components: []string{"*"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"kubevela-webservice", "kubevela-worker"}, templateNames(got), "shop-only is for shop, which isn't theirs")
	body, err := json.Marshal(got[0])
	require.NoError(t, err)
	assert.Contains(t, string(body), `{"const":"billing","title":"billing (env Billing, project finance)"}`)
	assert.NotContains(t, string(body), `"const":"shop"`)

	got, err = svc.HubTemplates(context.Background(), TemplateRead{ExcludeNamespaces: []string{"billing"}})
	require.NoError(t, err)
	assert.Empty(t, got, "their one namespace is left out of the catalog, so it is never offered")

	svc = templateHub(t, templateReader{schemas: true})
	got, err = svc.HubTemplates(context.Background(), TemplateRead{})
	require.NoError(t, err)
	assert.Empty(t, got, "no env, no namespace to offer")
}

func TestAnAddonGatedTypeAppearsOnceItsAddonIsEnabled(t *testing.T) {
	keda := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "addon-keda", Namespace: types.DefaultKubeVelaNS}}
	svc := templateHub(t, allProjects(), keda)
	got, err := svc.HubTemplates(context.Background(), TemplateRead{Components: []string{"keda-svc"}})
	require.NoError(t, err)
	assert.Equal(t, []string{"kubevela-keda-svc"}, templateNames(got))
}

// The whole Template, as the hub serves it, steps and output text included.
func TestAHubsTemplateIsWhatBackstageRuns(t *testing.T) {
	svc := templateHub(t, allProjects())
	svc.PublicURL = "https://velaux.example.com"
	got, err := svc.HubTemplates(context.Background(), TemplateRead{Components: []string{"webservice"}})
	require.NoError(t, err)
	require.Len(t, got, 1)
	raw, err := got[0].MarshalJSON()
	require.NoError(t, err)
	body, err := backstagetemplate.YAML(raw)
	require.NoError(t, err)
	path := "testdata/backstage/template-webservice.yaml"
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, body, 0o600))
	}
	want, err := os.ReadFile(path)
	require.NoError(t, err, "UPDATE_GOLDEN=1 writes it")
	assert.Equal(t, string(want), string(body))
}

func TestTheHubsDefinitionsAreReadOnceAWhile(t *testing.T) {
	svc := templateHub(t, allProjects())
	at := time.Now()
	svc.now = func() time.Time { return at }
	_, err := svc.HubTemplates(context.Background(), TemplateRead{})
	require.NoError(t, err)
	first := svc.read
	_, err = svc.HubTemplates(context.Background(), TemplateRead{})
	require.NoError(t, err)
	assert.Same(t, first, svc.read, "shared within catalogReadFor")
	at = at.Add(catalogReadFor)
	_, err = svc.HubTemplates(context.Background(), TemplateRead{})
	require.NoError(t, err)
	assert.NotSame(t, first, svc.read, "read again after")
}
