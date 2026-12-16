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
	"regexp"
	"strings"
)

// Format is the shape of the generated parameters and steps. A change to it
// (a new reserved key, a new step) bumps it, so a Backstage holding a
// Template of an older shape can be told apart.
const Format = "1"

// The annotations a generated Template carries.
const (
	AnnDefinition        = "kubevela.io/definition"
	AnnDefinitionVersion = "kubevela.io/definition-version"
	AnnFormat            = "kubevela.io/template-format"
	AnnHub               = "kubevela.io/hub"
	AnnFlattened         = "kubevela.io/flattened"
)

// owner owns every generated Template: the group the backstage addon ships.
const owner = "group:default/kubevela"

// Namespace is one the form offers, with the env and project it is in.
type Namespace struct {
	Name  string
	Label string
}

// Input is everything one Template is made from.
type Input struct {
	// Definition is the component definition; its Title is the Template's.
	Definition  Definition
	Description string
	Version     string
	Form        *Form
	// Traits are the Traits page's choices, from TraitBranch.
	Traits []*Map
	// Namespaces are those the definition may be used in, as the reader
	// sees them; there is at least one.
	Namespaces []Namespace
	// Hub qualifies the Template's name, title and entity refs, on a
	// Global Portal.
	Hub string
	// LinkBase is VelaUX's address for the run's "Open in VelaUX" link.
	LinkBase string
}

// entityName is a name Backstage takes: letters, digits and single -, _ or .
// between them.
var entityNameCut = regexp.MustCompile(`[^A-Za-z0-9]+`)

// Name is a definition's Template name: kubevela-<definition>, and on a
// Global Portal <hub>.kubevela-<definition>.
func Name(hub, definition string) string {
	name := "kubevela-" + strings.Trim(entityNameCut.ReplaceAllString(definition, "-"), "-")
	if len(name) > 63 {
		name = strings.TrimRight(name[:63], "-")
	}
	if hub != "" {
		name = hub + "." + name
	}
	return name
}

// Title is a definition's alias, else its name in words: cron-task is Cron Task.
func Title(alias, name string) string {
	if alias != "" {
		return alias
	}
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '-' || r == '/' || r == '_' })
	for i, w := range words {
		words[i] = strings.ToUpper(w[:1]) + w[1:]
	}
	return strings.Join(words, " ")
}

// Template is the Backstage Template entity for in: an Application page, the
// definition's pages, Traits, a Repository page, then three steps (the name
// check, writing app.yaml, publishing to GitHub when asked) and the run's
// output, the Application's YAML among it.
func Template(in Input) *Map {
	def := in.Definition
	name := Name(in.Hub, def.Name)
	title := def.Title
	tags := []string{"kubevela", tag(def.Name)}
	annotations := NewMap(AnnDefinition, def.Name)
	if in.Version != "" {
		annotations.Set(AnnDefinitionVersion, in.Version)
	}
	annotations.Set(AnnFormat, Format)
	if in.Hub != "" {
		title += " (" + in.Hub + ")"
		tags = append(tags, "hub:"+in.Hub)
		annotations.Set(AnnHub, in.Hub)
	}
	if in.Form.Flattened {
		annotations.Set(AnnFlattened, "true")
	}
	meta := NewMap("name", name, "title", title)
	if in.Description != "" {
		meta.Set("description", in.Description)
	}
	meta.Set("tags", tags).Set("annotations", annotations)

	pages := []any{applicationPage(in.Namespaces)}
	for _, p := range in.Form.Pages {
		page := NewMap("title", p.Title)
		for _, k := range p.Schema.Keys() {
			page.Set(k, mustGet(p.Schema, k))
		}
		pages = append(pages, page)
	}
	if len(in.Traits) > 0 {
		branches := make([]any, 0, len(in.Traits))
		for _, t := range in.Traits {
			branches = append(branches, t)
		}
		pages = append(pages, NewMap("title", "Traits", "properties", NewMap("traits", NewMap(
			"title", "Traits",
			"description", "Traits to attach, one row each.",
			"type", "array",
			"items", NewMap("type", "object", "oneOf", dropConflictingUI(branches)),
		))))
	}
	pages = append(pages, repositoryPage())

	return NewMap(
		"apiVersion", "scaffolder.backstage.io/v1beta3",
		"kind", "Template",
		"metadata", meta,
		"spec", NewMap(
			"owner", owner,
			"type", "service",
			"parameters", pages,
			"steps", steps(in),
			"output", output(in, name),
		),
	)
}

// tag is a name as a Backstage tag takes it: lower case, single dashes.
func tag(name string) string {
	return strings.Trim(entityNameCut.ReplaceAllString(strings.ToLower(name), "-"), "-")
}

const dnsLabel = `^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`

func applicationPage(namespaces []Namespace) *Map {
	choices := make([]any, 0, len(namespaces))
	for _, ns := range namespaces {
		choices = append(choices, NewMap("const", ns.Name, "title", ns.Label))
	}
	return NewMap("title", "Application", "required", []string{"application"}, "properties", NewMap(
		"application", NewMap(
			"title", "Application",
			"type", "object",
			"required", []string{"name", "namespace", "owner"},
			"properties", NewMap(
				"name", NewMap("title", "Name", "description", "The Application's name, and its component's",
					"type", "string", "pattern", dnsLabel, "maxLength", 63, "ui:autofocus", true),
				"namespace", NewMap("title", "Namespace",
					"description", "Where it runs: a namespace of one of VelaUX's environments, which puts the Application in that environment's project",
					"type", "string", "oneOf", choices),
				"owner", NewMap("title", "Owner", "description", "The team or person who owns it", "type", "string",
					"ui:field", "OwnerPicker", "ui:options", NewMap("catalogFilter", NewMap("kind", []string{"Group", "User"}))),
				"description", NewMap("title", "Description", "description", "What it is for, shown in the catalog", "type", "string"),
			),
		),
	))
}

func repositoryPage() *Map {
	return NewMap("title", "Repository", "properties", NewMap("repository", NewMap(
		"type", "object",
		"ui:label", false,
		"properties", NewMap("publish", NewMap(
			"title", "Publish to GitHub",
			"description", "Push the Application, as app.yaml, to a new GitHub repository. Needs GITHUB_TOKEN in the backstage addon's credentials Secret",
			"type", "boolean",
			"default", false,
		)),
		"dependencies", NewMap("publish", NewMap("oneOf", []any{
			NewMap("properties", NewMap("publish", NewMap("const", false))),
			NewMap(
				"properties", NewMap(
					"publish", NewMap("const", true),
					"repoUrl", NewMap("title", "Repository", "type", "string", "ui:field", "RepoUrlPicker",
						"ui:options", NewMap("allowedHosts", []string{"github.com"})),
				),
				"required", []string{"repoUrl"},
			),
		})),
	)))
}

const (
	notTaken = "${{ not steps.exists.output.entity }}"
	taken    = "${{ steps.exists.output.entity }}"
)

func steps(in Input) []any {
	system := "${{ parameters.application.name }}"
	if in.Hub != "" {
		system = in.Hub + "." + system
	}
	props := NewMap()
	for _, p := range in.Form.Properties {
		props.Set(p, "${{ "+param(p)+" }}")
	}
	app := NewMap(
		"apiVersion", "core.oam.dev/v1beta1",
		"kind", "Application",
		"metadata", NewMap(
			"name", "${{ parameters.application.name }}",
			"namespace", "${{ parameters.application.namespace }}",
			"annotations", NewMap(
				"backstage.oam.dev/owner", "${{ parameters.application.owner }}",
				"backstage.oam.dev/description", "${{ parameters.application.description }}",
			),
		),
		"spec", NewMap("components", []any{NewMap(
			"name", "${{ parameters.application.name }}",
			"type", in.Definition.Name,
			"properties", props,
			"traits", "${{ parameters.traits or [] }}",
		)}),
	)
	return []any{
		NewMap("id", "exists", "name", "Check the name is free", "action", "catalog:fetch", "input", NewMap(
			"entityRef", "system:${{ parameters.application.namespace }}/"+system,
			"optional", true,
		)),
		NewMap("id", "write", "name", "Write the Application", "action", "catalog:write", "if", notTaken, "input", NewMap(
			"filePath", "app.yaml",
			"entity", app,
		)),
		NewMap("id", "publish", "name", "Publish to GitHub", "action", "publish:github",
			"if", "${{ (not steps.exists.output.entity) and parameters.repository.publish }}", "input", NewMap(
				"repoUrl", "${{ parameters.repository.repoUrl }}",
				"description", "KubeVela Application ${{ parameters.application.name }}, from Backstage's "+in.Definition.Title+" template",
				"defaultBranch", "main",
			)),
	}
}

func output(in Input, name string) *Map {
	links := []any{NewMap("title", "Repository", "if", "${{ steps.publish.output.remoteUrl }}", "url", "${{ steps.publish.output.remoteUrl }}")}
	if in.LinkBase != "" {
		base := strings.TrimSuffix(in.LinkBase, "/")
		if in.Hub != "" {
			base += "/hubs/" + in.Hub
		}
		links = append(links, NewMap("title", "Open in VelaUX", "if", notTaken, "icon", "dashboard",
			"url", base+"/applications/${{ parameters.application.name }}"))
	}
	where := ""
	if in.Hub != "" {
		where = " on hub " + in.Hub
	}
	return NewMap("links", links, "text", []any{
		NewMap("title", "Deploy it", "if", notTaken, "content",
			"Apply it"+where+" with `vela up -f app.yaml`, or commit it where Flux or Argo CD deploys from. Once it runs, it shows up in this catalog by itself.\n\n"+
				"```yaml\n"+applicationYAML(in, name)+"```\n"),
		NewMap("title", "Not written", "if", taken, "content",
			"An Application named ${{ parameters.application.name }} is already in ${{ parameters.application.namespace }}"+where+". Pick another name."),
	})
}

// applicationYAML is the Application as the run's output shows it, rendered
// by Backstage from the form's values: the same object catalog:write writes,
// each value written as JSON (which is YAML), a field left unset with no line.
// catalog:write adds backstage.io/source-template from the run, so it is
// written here as the Template's own reference.
func applicationYAML(in Input, name string) string {
	var b strings.Builder
	b.WriteString("apiVersion: core.oam.dev/v1beta1\nkind: Application\nmetadata:\n")
	b.WriteString("  name: ${{ parameters.application.name | dump }}\n")
	b.WriteString("  namespace: ${{ parameters.application.namespace | dump }}\n")
	b.WriteString("  annotations:\n")
	b.WriteString("    backstage.oam.dev/owner: ${{ parameters.application.owner | dump }}\n")
	b.WriteString("{%- if parameters.application.description %}\n")
	b.WriteString("    backstage.oam.dev/description: ${{ parameters.application.description | dump }}\n")
	b.WriteString("{%- endif %}\n")
	b.WriteString("    backstage.io/source-template: template:default/" + name + "\n")
	b.WriteString("spec:\n  components:\n")
	b.WriteString("    - name: ${{ parameters.application.name | dump }}\n")
	b.WriteString("      type: " + in.Definition.Name + "\n")
	if len(in.Form.Properties) == 0 {
		b.WriteString("      properties: {}\n")
	} else {
		var set []string
		for _, p := range in.Form.Properties {
			set = append(set, param(p)+" is defined")
		}
		b.WriteString("      properties:{% if not (" + strings.Join(set, " or ") + ") %} {}{% endif %}\n")
		for _, p := range in.Form.Properties {
			b.WriteString("{%- if " + param(p) + " is defined %}\n")
			b.WriteString("        " + yamlKey(p) + ": ${{ " + param(p) + " | dump }}\n")
			b.WriteString("{%- endif %}\n")
		}
	}
	b.WriteString("      traits: ${{ (parameters.traits or []) | dump }}\n")
	return b.String()
}

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// param is the expression reading a top-level parameter.
func param(name string) string {
	if identifier.MatchString(name) {
		return "parameters." + name
	}
	return `parameters["` + name + `"]`
}

var plainKey = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_-]*$`)

// yamlKey is a parameter's name as a YAML key, quoted where it must be.
func yamlKey(name string) string {
	if plainKey.MatchString(name) {
		return name
	}
	return `"` + strings.ReplaceAll(name, `"`, `\"`) + `"`
}
