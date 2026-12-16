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

package backstagetemplate

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/kubevela/pkg/cue/cuex"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	velaschema "github.com/oam-dev/kubevela/pkg/schema"
	"github.com/oam-dev/kubevela/pkg/utils/schema"
)

func TestMain(m *testing.M) {
	// The schemas are generated offline, from no cluster's packages.
	cuex.EnableExternalPackageForDefaultCompiler = false
	os.Exit(m.Run())
}

// fixture is a definition's schemas as the controller writes them, from
// testdata/schemas (hack/backstage-template-schemas).
type fixture struct {
	Name        string            `json:"name"`
	Annotations map[string]string `json:"annotations"`
	OpenAPI     *openapi3.Schema  `json:"openapi"`
	UI          []*schema.UIParameter
}

func load(t *testing.T, file string) Definition {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata/schemas", file))
	require.NoError(t, err)
	var f struct {
		fixture
		UI []*schema.UIParameter `json:"ui"`
	}
	require.NoError(t, json.Unmarshal(raw, &f))
	title := f.Annotations["definition.oam.dev/alias"]
	if title == "" {
		title = f.Name
	}
	return Definition{Name: f.Name, Title: title, Schema: f.OpenAPI, UI: f.UI}
}

// defOf is a definition with the parameter given, its schemas generated as
// the controller generates them.
func defOf(t *testing.T, name, parameter string) Definition {
	t.Helper()
	ps, err := velaschema.GenerateParameterSchemas(context.Background(), "parameter: {\n"+parameter+"\n}\n")
	require.NoError(t, err)
	return Definition{Name: name, Title: name, Schema: ps.OpenAPI, UI: ps.UI}
}

var hubContext = Context{
	Clusters: []string{"local", "us-west"},
	Envs:     []string{"prod", "staging"},
	AddonOn:  func(name string) bool { return name == "fluxcd" },
}

// field is the schema a page gives a top-level field, and the page it is on;
// a conditional one is found in its then.
func field(t *testing.T, form *Form, name string) (*Map, string) {
	t.Helper()
	for _, p := range form.Pages {
		props := mustGet(p.Schema, "properties").(*Map)
		if v, ok := props.Get(name); ok {
			return v.(*Map), p.Title
		}
		if all, ok := p.Schema.Get("allOf"); ok {
			for _, c := range all.([]any) {
				then := mustGet(c.(*Map), "then").(*Map)
				if v, ok := mustGet(then, "properties").(*Map).Get(name); ok {
					return v.(*Map), p.Title
				}
			}
		}
	}
	return nil, ""
}

func asJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	require.NoError(t, err)
	return string(b)
}

// Each row of the hint table, against bs-hints, a definition using every hint.
func TestEveryHintMapsAsTheTableSays(t *testing.T) {
	form, err := ComponentForm(load(t, "component-bs-hints.json"), hubContext)
	require.NoError(t, err)

	cases := []struct {
		field string
		page  string
		// want is the field's schema as JSON; "" means left out.
		want string
	}{
		{"image", "Hints", `{"title":"Container Image","description":"The container image, such as nginx:1.27","type":"string","ui:placeholder":"nginx:1.27"}`},
		{"replicas", "Hints", `{"title":"Replicas","description":"How many to run","type":"integer","minimum":1,"maximum":10,"ui:placeholder":"Default: 1"}`},
		{"mode", "Hints", `{"title":"Mode","description":"Where it runs","type":"string","oneOf":[{"const":"web","title":"Web Service"},{"const":"job","title":"Batch Job"}],"default":"web"}`},
		{"port", "Hints", `{"title":"Port","description":"The port it listens on, with mode web","type":"integer"}`},
		{"schedule", "Hints", `{"title":"Schedule","description":"How often it runs, with mode job","type":"string"}`},
		{"quiet", "Hints", `{"title":"Quiet","description":"Shown unless debug is on: a negation, so always shown here","type":"boolean"}`},
		{"debug", "Hints", `{"title":"Debug","description":"Turn on debug logging","type":"boolean","default":false}`},
		{"cpu", "Hints", `{"title":"Cpu","description":"CPU for the container","type":"string","pattern":"^[0-9]+(\\.[0-9]+)?m?$","ui:placeholder":"500m"}`},
		{"memory", "Hints", `{"title":"Memory","description":"Memory for the container","type":"string","pattern":"^[0-9]+(\\.[0-9]+)?([KMGTPE]i|[kMGTPE])?$","ui:placeholder":"512Mi"}`},
		{"notes", "Hints", `{"title":"Notes","description":"A note for the team","type":"string","ui:widget":"textarea"}`},
		{"args", "Hints", `{"title":"Args","description":"Arguments for the command","type":"array","items":{"type":"string"}}`},
		{"probePorts", "Hints", `{"title":"ProbePorts","description":"Ports to probe","type":"array","items":{"type":"integer"}}`},
		{"podLabels", "Hints", `{"title":"PodLabels","description":"Labels on the pods","type":"object","additionalProperties":{"type":"string"}}`},
		{"env", "Hints", `{"title":"Env","description":"Environment variables","type":"array","items":{"type":"object","properties":{"name":{"title":"Name","description":"The variable's name","type":"string"},"value":{"title":"Value","description":"Its value","type":"string"}},"required":["name"]}}`},
		{"keySecret", "Hints", `{"title":"KeySecret","description":"A Secret the app reads its key from","type":"string","ui:help":"A Secret in the Application's namespace."}`},
		{"baseImage", "Hints", `{"title":"BaseImage","description":"The base image","type":"string"}`},
		{"timeout", "Hints", `{"title":"Timeout","description":"How long to wait","type":"string","examples":["30s","1m","5m"]}`},
		{"sparkle", "Hints", `{"title":"Sparkle","description":"A widget this VelaUX doesn't know","type":"string"}`},
		{"cluster", "Hints", `{"title":"Cluster","description":"The cluster to run on","type":"string","enum":["local","us-west"]}`},
		{"env2", "Hints", `{"title":"Env2","description":"The env it belongs to","type":"string","enum":["prod","staging"]}`},
		{"database", "Hints", `{"title":"Database","description":"A database Config","type":"string","ui:help":"The name of a Config made from the postgres template."}`},
		{"chartVersion", "Hints", `{"title":"ChartVersion","description":"A chart version","type":"string"}`},
		{"metrics", "", ""},
		{"exposeType", "Hints", `{"title":"ExposeType","description":"How it is exposed","type":"string","enum":["ClusterIP","NodePort"],"default":"ClusterIP"}`},
		{"adminPassword", "", ""},
		{"token", "", ""},
		{"extra", "", ""},
		{"anything", "", ""},
		{"after", "", ""},
		{"legacy", "", ""},
		{"volumeName", "Hints", `{"title":"VolumeName","description":"The name of the volume, written once","type":"string","ui:help":"Can't be changed once deployed."}`},
		{"url", "Hints", `{"title":"Url","description":"The service's address\n\n[Learn more](https://kubevela.io/docs)","type":"string","pattern":"^https?://","ui:help":"Expected: an http or https URL."}`},
		{"storage", "Hints", `{"title":"Storage","description":"How the app stores data","type":"object","properties":{},"oneOf":[{"title":"Claim","properties":{"claimName":{"title":"Claim","description":"A volume claim","type":"string"}},"required":["claimName"]},{"title":"Host Path","properties":{"path":{"title":"Host Path","description":"A host path","type":"string"}},"required":["path"]}]}`},
		{"probe", "Hints", `{"title":"Probe","description":"The probe","type":"object","properties":{"path":{"title":"Path","description":"Path to probe","type":"string","ui:placeholder":"Default: /healthz"},"period":{"title":"Period","description":"Advanced. Seconds between probes","type":"integer"}}}`},
		{"tuning", "Tuning", `{"title":"Tuning","description":"Tuning knobs","type":"object","properties":{"threads":{"title":"Threads","description":"Worker threads","type":"integer"}}}`},
		{"concurrency", "Tuning", `{"title":"Concurrency","description":"Concurrency","type":"integer"}`},
		{"rare", Advanced, `{"title":"Rare","description":"A rarely needed flag","type":"boolean"}`},
		{"size", "Hints", `{"title":"Size","description":"Sizing, in cores or a quantity","type":"string"}`},
	}
	for _, c := range cases {
		t.Run(c.field, func(t *testing.T) {
			got, page := field(t, form, c.field)
			if c.want == "" {
				assert.Nil(t, got, "left out")
				assert.NotContains(t, form.Properties, c.field)
				return
			}
			require.NotNil(t, got)
			assert.Equal(t, c.page, page)
			assert.JSONEq(t, c.want, asJSON(t, got))
		})
	}

	t.Run("pages", func(t *testing.T) {
		var titles []string
		for _, p := range form.Pages {
			titles = append(titles, p.Title)
		}
		assert.Equal(t, []string{"Hints", "Tuning", Advanced}, titles)
	})
	t.Run("order", func(t *testing.T) {
		assert.Equal(t, "image", form.Properties[0], "+ui:order=0 puts it first")
	})
	t.Run("required", func(t *testing.T) {
		assert.Equal(t, []string{"image"}, mustGet(form.Pages[0].Schema, "required"), "a field with a default is not required")
	})
	t.Run("showWhen", func(t *testing.T) {
		all := asJSON(t, mustGet(form.Pages[0].Schema, "allOf"))
		assert.Contains(t, all, `{"if":{"properties":{"mode":{"const":"web"}},"required":["mode"]},"then":{"properties":{"port":`, "sibling ==")
		assert.Contains(t, all, `{"if":{"properties":{"mode":{"enum":["job"]}},"required":["mode"]},"then":{"properties":{"schedule":`, "sibling in")
		assert.Contains(t, all, `{"if":{"required":["port"]},"then":{"properties":{"portName":`, "sibling != null")
		assert.Contains(t, all, `{"if":{"properties":{"mode":{"const":"job"}},"required":["mode"]},"then":{"properties":{"backoffLimit":`, "x-vela-conditions")
		props := asJSON(t, mustGet(form.Pages[0].Schema, "properties"))
		assert.Contains(t, props, `"quiet":`, "a negation is always shown")
	})
}

// A field the form can't ask for refuses its definition when it is required;
// optional, it is left out (TestEveryHintMapsAsTheTableSays).
func TestARequiredFieldTheFormCantAskForRefusesTheDefinition(t *testing.T) {
	cases := []struct {
		name, parameter, field, reason string
	}{
		{"reserved application", `application: string`, "application", reasonReserved},
		{"reserved traits", `traits?: [...string]`, "traits", reasonReserved},
		{"reserved repository", `repository?: string`, "repository", reasonReserved},
		{"required secret", "// +ui:generate=password\npassword: string", "password", reasonSecret},
		{"required Password", "// +ui:type=Password\ntoken: string", "token", reasonSecret},
		{"required open struct", `values: {...}`, "values", reasonFreeForm},
		{"required YAML", "// +ui:type=YAML\nmanifest: string", "manifest", reasonFreeForm},
		{"required untyped", `anything: _`, "anything", reasonFreeForm},
		{"required hidden with no default", "// +ui:hidden\nsecretSauce: string", "secretSauce", reasonHidden},
		{"required ComponentSelect", "// +ui:type=ComponentSelect\nafter: string", "after", reasonOtherPart},
		{"required addon off", "// +ui:requiresAddon=prometheus-server\nmetrics: bool", "metrics", "needs the prometheus-server addon, which isn't enabled"},
		{"nested", "probe: {\n// +ui:type=Password\ntoken: string\n}", "probe.token", reasonSecret},
		{"in a list", "objects: [...{...}]", "objects", reasonFreeForm},
		{"root map", `[string]: string`, "", reasonRootMap},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, err := ComponentForm(defOf(t, "refused", c.parameter), hubContext)
			var r *Refusal
			require.True(t, errors.As(err, &r), "refused: %v", err)
			assert.Equal(t, c.field, r.Field)
			assert.Equal(t, c.reason, r.Reason)
		})
	}
}

// A hidden field with a default, an addon's field once the addon is on, and a
// choice whose addon is on, are all fine.
func TestWhatTheHubOffersIsAskedFor(t *testing.T) {
	form, err := ComponentForm(defOf(t, "ok", `
// +ui:hidden
legacy: *"x" | string
// +ui:requiresAddon=fluxcd
source: string
// +ui:requiresAddon=gitops:fluxcd
// +ui:requiresAddon=argo:argocd
mode: *"plain" | "gitops" | "argo"`), hubContext)
	require.NoError(t, err)
	assert.Equal(t, []string{"source", "mode"}, form.Properties)
	mode, _ := field(t, form, "mode")
	assert.Equal(t, []any{"plain", "gitops"}, mustGet(mode, "enum"))
}

// Traits sharing a field name lose the ui: keys they disagree on, since
// Backstage merges every branch's into one uiSchema.
func TestTraitBranchesDropTheUIKeysTheyDisagreeOn(t *testing.T) {
	a, err := TraitBranch(defOf(t, "a", "// +ui:placeholder=one\nreplicas?: int\n// +ui:type=TextArea\nnote?: string"), hubContext)
	require.NoError(t, err)
	b, err := TraitBranch(defOf(t, "b", "// +ui:placeholder=two\nreplicas?: int\n// +ui:type=TextArea\nnote?: string"), hubContext)
	require.NoError(t, err)
	dropConflictingUI([]any{a, b})
	assert.NotContains(t, asJSON(t, a), "ui:placeholder")
	assert.NotContains(t, asJSON(t, b), "ui:placeholder")
	assert.Contains(t, asJSON(t, a), `"ui:widget":"textarea"`, "agreed, kept")
	assert.Contains(t, asJSON(t, a), `"ui:widget":"hidden"`, "the type field's widget is the same in every branch")
}

func TestATraitIsATypedChoice(t *testing.T) {
	scaler, err := TraitBranch(load(t, "trait-scaler.json"), hubContext)
	require.NoError(t, err)
	assert.JSONEq(t, `{"title":"scaler","required":["type"],"properties":{
		"type":{"type":"string","const":"scaler","default":"scaler","ui:widget":"hidden"},
		"properties":{"type":"object","properties":{"replicas":{"title":"Replicas","description":"Specify the number of workload","type":"integer","ui:placeholder":"Default: 1"}},"ui:label":false}}}`,
		asJSON(t, scaler))

	labels, err := TraitBranch(load(t, "trait-labels.json"), hubContext)
	require.NoError(t, err)
	assert.Contains(t, asJSON(t, labels), `"properties":{"type":"object","additionalProperties":{"type":"string"},"ui:label":false}`, "a map at the root is the trait's properties")
}

func TestShippedDefinitionsMatchTheirGoldens(t *testing.T) {
	files, err := filepath.Glob("testdata/schemas/*.json")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, f := range files {
		base := filepath.Base(f)
		t.Run(strings.TrimSuffix(base, ".json"), func(t *testing.T) {
			def := load(t, base)
			out := NewMap("definition", def.Name)
			if strings.HasPrefix(base, "component-") {
				form, err := ComponentForm(def, hubContext)
				if err != nil {
					out.Set("refused", err.Error())
				} else {
					var pages []any
					for _, p := range form.Pages {
						example := exampleOf(p.Schema)
						require.NoError(t, validate(p.Schema, example), "page %s's example", p.Title)
						pages = append(pages, NewMap("title", p.Title, "schema", p.Schema, "example", example))
					}
					out.Set("properties", form.Properties).Set("pages", pages)
				}
			} else {
				branch, err := TraitBranch(def, hubContext)
				if err != nil {
					out.Set("refused", err.Error())
				} else {
					list := NewMap("type", "array", "items", NewMap("type", "object", "oneOf", []any{branch}))
					example := []any{exampleOf(branch)}
					require.NoError(t, validate(list, example), "the trait's example")
					out.Set("branch", branch).Set("example", example)
				}
			}
			golden(t, "testdata/golden/"+strings.TrimSuffix(base, ".json")+".yaml", out)
		})
	}
}

// golden compares v, as YAML, with the file, or writes it with UPDATE_GOLDEN=1.
func golden(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	got, err := YAML(raw)
	require.NoError(t, err)
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o750))
		require.NoError(t, os.WriteFile(path, got, 0o600))
		return
	}
	want, err := os.ReadFile(filepath.Clean(path))
	require.NoError(t, err, "no golden: UPDATE_GOLDEN=1 writes it")
	assert.Equal(t, string(want), string(got))
}

// Backstage's form fills an untouched array with [] and a defaulted field with
// its default, and keeps an object holding either; the browser holds the page
// on any empty required input. An optional object either would touch starts as
// "Not set", so it is written and asked for only once set.
func TestAnOptionalObjectTheFormFillsStartsNotSet(t *testing.T) {
	def := defOf(t, "probes", `
probe?: {
	exec?: {command: [...string]}
	headers?: [...string]
	port: int
}
bare?: {
	exec?: {command: [...string]}
	port: int
}
opts?: {mode: *"a" | "b"}
nested?: {inner: {mode: *"a" | "b"}}
limits?: {cpu?: string}
needed: {list?: [...string]}`)
	form, err := ComponentForm(def, hubContext)
	require.NoError(t, err)
	raw, err := json.Marshal(form.Pages[0].Schema)
	require.NoError(t, err)
	var page struct {
		Properties map[string]map[string]any `json:"properties"`
	}
	require.NoError(t, json.Unmarshal(raw, &page))

	probe := page.Properties["probe"]
	require.Contains(t, probe, "anyOf", "holds an array")
	options := probe["anyOf"].([]any)
	assert.Equal(t, map[string]any{"title": "Not set", "type": "object", "maxProperties": float64(0)}, options[0])
	set := options[1].(map[string]any)
	assert.Equal(t, "Set", set["title"])
	assert.Equal(t, []any{"port"}, set["required"], "asked for once set")
	assert.NotContains(t, probe, "required")
	assert.Contains(t, set["properties"].(map[string]any)["exec"], "anyOf", "optional inside, and holds an array: a choice of its own")

	assert.Contains(t, page.Properties["bare"], "anyOf", "requires port: the browser would ask for it")
	assert.Contains(t, page.Properties["opts"], "anyOf", "holds a default")
	assert.Contains(t, page.Properties["nested"], "anyOf", "holds one, in an object it always writes")
	assert.NotContains(t, page.Properties["limits"], "anyOf", "rjsf leaves an empty object out")
	assert.NotContains(t, page.Properties["needed"], "anyOf", "required: always written")
}
