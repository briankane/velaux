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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var shopNamespaces = []Namespace{
	{Name: "shop", Label: "shop (env Shop Prod, project Shop)"},
	{Name: "billing", Label: "billing (env Billing, project Finance)"},
}

func inputFor(t *testing.T, file string, traits ...string) Input {
	t.Helper()
	def := load(t, file)
	def.Title = Title("", def.Name)
	form, err := ComponentForm(def, hubContext)
	require.NoError(t, err)
	in := Input{Definition: def, Description: "A web service.", Version: "v1.12.0", Form: form, Namespaces: shopNamespaces}
	for _, tr := range traits {
		td := load(t, "trait-"+tr+".json")
		td.Title = Title("", td.Name)
		b, err := TraitBranch(td, hubContext)
		require.NoError(t, err)
		in.Traits = append(in.Traits, b)
	}
	return in
}

// The whole Template, steps and output text included.
func TestATemplateIsWhatBackstageRuns(t *testing.T) {
	t.Run("webservice with traits", func(t *testing.T) {
		in := inputFor(t, "component-webservice.json", "scaler", "gateway", "labels")
		in.LinkBase = "https://velaux.example.com"
		golden(t, "testdata/golden/template-webservice.yaml", Template(in))
	})
	t.Run("webservice, no traits", func(t *testing.T) {
		golden(t, "testdata/golden/template-webservice-no-traits.yaml", Template(inputFor(t, "component-webservice.json")))
	})
	t.Run("every property optional", func(t *testing.T) {
		def := defOf(t, "tiny", "// +usage=A greeting\ngreeting?: string\n// +usage=How loud\nvolume?: int")
		def.Title = Title("", def.Name)
		form, err := ComponentForm(def, hubContext)
		require.NoError(t, err)
		golden(t, "testdata/golden/template-all-optional.yaml", Template(Input{Definition: def, Form: form, Namespaces: shopNamespaces}))
	})
	t.Run("no parameters", func(t *testing.T) {
		def := Definition{Name: "bare", Title: "Bare"}
		form, err := ComponentForm(def, hubContext)
		require.NoError(t, err)
		golden(t, "testdata/golden/template-no-parameters.yaml", Template(Input{Definition: def, Form: form, Namespaces: shopNamespaces}))
	})
	t.Run("on a Global Portal", func(t *testing.T) {
		in := inputFor(t, "component-worker.json", "scaler")
		in.Hub, in.LinkBase = "eu", "https://portal.example.com"
		golden(t, "testdata/golden/template-worker-hub-eu.yaml", Template(in))
	})
}

func TestNamesAndTitles(t *testing.T) {
	assert.Equal(t, "kubevela-webservice", Name("", "webservice"))
	assert.Equal(t, "eu.kubevela-cron-task", Name("eu", "cron-task"))
	assert.Equal(t, "kubevela-kafka-v1alpha1-topic", Name("", "kafka/v1alpha1/topic"), "a crate's type")
	assert.Equal(t, "Cron Task", Title("", "cron-task"))
	assert.Equal(t, "Web Service", Title("Web Service", "webservice"))
	assert.Equal(t, `parameters["image-pull"]`, param("image-pull"))
}

// A Template's YAML reads back as the same JSON, keys in the same order.
func TestTheYAMLKeepsTheOrder(t *testing.T) {
	m := NewMap("b", 1, "a", NewMap("z", "x\ny", "y", true), "c", []any{"true", 1.5})
	raw, err := m.MarshalJSON()
	require.NoError(t, err)
	got, err := YAML(raw)
	require.NoError(t, err)
	assert.Equal(t, "---\nb: 1\na:\n  z: |-\n    x\n    y\n  y: true\nc:\n  - \"true\"\n  - 1.5\n", string(got))
}
