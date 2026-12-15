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

package backstagecatalog

import (
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/yaml"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
)

func fixtures(t *testing.T) []*v1beta1.Application {
	t.Helper()
	raw, err := os.ReadFile("testdata/connector/applications.yaml")
	require.NoError(t, err)
	var apps []*v1beta1.Application
	require.NoError(t, yaml.Unmarshal(raw, &apps))
	return apps
}

func fixture(t *testing.T, name string) *v1beta1.Application {
	t.Helper()
	for _, app := range fixtures(t) {
		if app.Name == name {
			return app
		}
	}
	t.Fatalf("no fixture %s", name)
	return nil
}

// byRef is entities by kind:namespace/name.
func byRef(entities []Entity) map[string]Entity {
	out := map[string]Entity{}
	for _, e := range entities {
		out[e.Kind+":"+e.Metadata.Namespace+"/"+e.Metadata.Name] = e
	}
	return out
}

func healthy(cr *v1beta1.Application) Application {
	return Application{CR: cr, Name: cr.Name, Health: "healthy", WorkflowPhase: "succeeded"}
}

// A plain hub writes what the connector writes for the same Applications,
// bar the health annotations it adds.
func TestAPlainHubWritesTheConnectorsCatalog(t *testing.T) {
	var entities []Entity
	for _, cr := range fixtures(t) {
		entities = append(entities, Entities(healthy(cr), Options{LinkBase: "https://velaux.example.com"})...)
	}
	for _, e := range entities {
		if e.Kind == "System" {
			assert.Equal(t, "healthy", e.Metadata.Annotations[AnnHealth], e.Metadata.Name)
			assert.Equal(t, "succeeded", e.Metadata.Annotations[AnnWorkflowPhase], e.Metadata.Name)
		}
		delete(e.Metadata.Annotations, AnnHealth)
		delete(e.Metadata.Annotations, AnnWorkflowPhase)
		if len(e.Metadata.Annotations) == 0 {
			e.Metadata.Annotations = nil
		}
	}
	got, err := YAML(entities)
	require.NoError(t, err)
	want, err := os.ReadFile("testdata/connector/catalog-info.yaml")
	require.NoError(t, err)
	assert.Equal(t, string(want), string(got))
}

func TestEachComponentCarriesItsOwnHealth(t *testing.T) {
	cr := fixture(t, "shop")
	cr.Status.Services = []common.ApplicationComponentStatus{
		{Name: "frontend", Healthy: true},
		{Name: "api", Healthy: true, Cluster: "local"},
		{Name: "api", Healthy: false, Cluster: "eu-1"},
	}
	got := byRef(Entities(healthy(cr), Options{}))
	assert.Equal(t, "healthy", got["Component:shop/shop-frontend"].Metadata.Annotations[AnnHealth])
	assert.Equal(t, "unhealthy", got["Component:shop/shop-api"].Metadata.Annotations[AnnHealth], "unhealthy anywhere is unhealthy")
	_, ok := got["Component:shop/shop-org"].Metadata.Annotations[AnnHealth]
	assert.False(t, ok, "a component with no status yet says nothing")
	_, ok = got["Component:shop/shop-frontend"].Metadata.Annotations[AnnWorkflowPhase]
	assert.False(t, ok, "the workflow is the Application's")
}

func TestNoHealthNoAnnotation(t *testing.T) {
	got := byRef(Entities(Application{CR: fixture(t, "plain"), Name: "plain"}, Options{}))
	_, ok := got["System:team-a/plain"].Metadata.Annotations[AnnHealth]
	assert.False(t, ok)
}

// The link opens the Application by the name VelaUX knows it by, which the
// CR's name is not when VelaUX's sync renamed it or VelaUX made it.
func TestTheLinkUsesVelaUXsName(t *testing.T) {
	app := Application{CR: fixture(t, "plain"), Name: "plain-team-a"}
	got := byRef(Entities(app, Options{LinkBase: "https://velaux.example.com/"}))
	for _, ref := range []string{"System:team-a/plain", "Component:team-a/plain-web"} {
		links := got[ref].Metadata.Links
		require.NotEmpty(t, links, ref)
		assert.Equal(t, "https://velaux.example.com/applications/plain-team-a", links[len(links)-1].URL, ref)
	}
	got = byRef(Entities(app, Options{}))
	assert.Empty(t, got["System:team-a/plain"].Metadata.Links, "no base, no link")
}

func TestAHubQualifiesEveryName(t *testing.T) {
	shop := byRef(Entities(healthy(fixture(t, "shop")), Options{Hub: "eu", LinkBase: "https://portal.example.com"}))
	refs := make([]string, 0, len(shop))
	for ref := range shop {
		refs = append(refs, ref)
	}
	assert.ElementsMatch(t, []string{"System:shop/eu.shop", "Component:shop/eu.shop-frontend", "Component:shop/eu.shop-api",
		"Component:shop/eu.shop-org", "Location:shop/eu.shop-org"}, refs)

	sys := shop["System:shop/eu.shop"]
	assert.Equal(t, "domain:default/eu", sys.Spec["domain"], "the hub's Domain, without an annotation naming one")
	assert.Equal(t, "group:default/shop-team", sys.Spec["owner"])
	assert.Equal(t, []string{"shop", "demo", "vela-app", "hub:eu"}, sys.Metadata.Tags)
	assert.Equal(t, "eu", sys.Metadata.Annotations[AnnHub])
	assert.Equal(t, "eu", sys.Metadata.Annotations[AnnKubernetesCluster])
	assert.Equal(t, "https://portal.example.com/hubs/eu/applications/shop", sys.Metadata.Links[0].URL)

	fe := shop["Component:shop/eu.shop-frontend"]
	assert.Equal(t, "Storefront", fe.Metadata.Title)
	assert.Equal(t, "eu.shop", fe.Spec["system"])
	assert.Equal(t, []string{"component:shop/eu.shop-api"}, fe.Spec["dependsOn"])
	assert.Equal(t, []string{"shop", "demo", "vela-component", "hub:eu"}, fe.Metadata.Tags)
	assert.Equal(t, "eu", fe.Metadata.Annotations[AnnHub])
	assert.Equal(t, "eu", fe.Metadata.Annotations[AnnKubernetesCluster])
	assert.Equal(t, "app.oam.dev/name=shop,app.oam.dev/component=frontend", fe.Metadata.Annotations["backstage.io/kubernetes-label-selector"],
		"the workloads keep their own labels")
	assert.Equal(t, "https://portal.example.com/hubs/eu/applications/shop", fe.Metadata.Links[len(fe.Metadata.Links)-1].URL)

	api := shop["Component:shop/eu.shop-api"]
	assert.Equal(t, "api", api.Metadata.Title, "the title stays the component's own name")
}

// A system or domain an annotation names is written as it is: one shared
// across hubs is the Application owner's call.
func TestAHubKeepsANamedSystemAndDomain(t *testing.T) {
	cr := fixture(t, "shop")
	cr.Annotations[AnnDomain] = "commerce"
	got := byRef(Entities(healthy(cr), Options{Hub: "us"}))
	assert.Equal(t, "commerce", got["System:shop/us.shop"].Spec["domain"])

	got = byRef(Entities(healthy(fixture(t, "orders")), Options{Hub: "us"}))
	_, ok := got["System:shop/us.orders"]
	assert.False(t, ok, "an Application naming a system makes none of its own")
	for ref, e := range got {
		if e.Kind == "Component" {
			assert.Equal(t, "retail", e.Spec["system"], ref)
		}
	}
}

func TestAPlainHubAddsNoHubAnnotations(t *testing.T) {
	for ref, e := range byRef(Entities(healthy(fixture(t, "shop")), Options{})) {
		for _, k := range []string{AnnHub, AnnKubernetesCluster} {
			_, ok := e.Metadata.Annotations[k]
			assert.False(t, ok, "%s carries %s", ref, k)
		}
		for _, tag := range e.Metadata.Tags {
			assert.False(t, strings.HasPrefix(tag, "hub:"), "%s tagged %s", ref, tag)
		}
	}
}

func TestQualifiedNamesFitBackstage(t *testing.T) {
	cr := fixture(t, "orders")
	cr.Name = strings.Repeat("a", 60)
	cr.Annotations = nil
	for ref, e := range byRef(Entities(healthy(cr), Options{Hub: "europe-west"})) {
		assert.LessOrEqual(t, len(e.Metadata.Name), 63, ref)
		assert.True(t, strings.HasPrefix(e.Metadata.Name, "europe-west."), ref)
	}
	assert.Equal(t, EntityName("eu.shop", "frontend"), "eu.shop-frontend")
}

func TestListed(t *testing.T) {
	cr := fixture(t, "shop")
	assert.True(t, Listed(cr, []string{"vela-system"}))
	assert.False(t, Listed(cr, []string{"vela-system", "shop"}), "an excluded namespace")
	cr.Annotations[AnnCatalog] = "false"
	assert.False(t, Listed(cr, nil), "opted out")
}

func TestAHubsDomain(t *testing.T) {
	d := HubDomain("eu", "eu-west", "https://portal.example.com/")
	assert.Equal(t, "Domain", d.Kind)
	assert.Equal(t, "eu", d.Metadata.Name)
	assert.Equal(t, "eu-west", d.Metadata.Title)
	assert.Equal(t, "eu", d.Metadata.Annotations[AnnHub])
	assert.Equal(t, "group:default/kubevela", d.Spec["owner"])
	assert.Equal(t, "https://portal.example.com/hubs/eu/applications", d.Metadata.Links[0].URL)
	assert.Empty(t, HubDomain("eu", "", "").Metadata.Links, "no base, no link")
}
