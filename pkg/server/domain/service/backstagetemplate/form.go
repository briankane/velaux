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

// Package backstagetemplate draws a KubeVela definition's parameters as a
// Backstage software template's form, from the same schema and UI schema
// VelaUX draws its own form from.
package backstagetemplate

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"

	"github.com/oam-dev/kubevela/pkg/utils/schema"
)

// Reserved are the top-level keys the template's own pages use, so no
// definition parameter may have one of these names.
var Reserved = []string{"application", "traits", "repository"}

// Advanced titles the page holding a definition's advanced parameters.
const Advanced = "Advanced"

const (
	extensionUI         = "x-vela-ui"
	extensionImmutable  = "x-immutable"
	extensionConditions = "x-vela-conditions"
	// extensionFlattened marks a schema whose conditions KubeVela flattened,
	// showing every field.
	extensionFlattened = "x-vela-conditions-flattened"
)

// Definition is a definition's parameters as VelaUX draws its form.
type Definition struct {
	// Name is the type as an Application writes it.
	Name string
	// Title is the definition's alias, or its name.
	Title string
	// Schema is the parameter's OpenAPI schema.
	Schema *openapi3.Schema
	// UI is the merged UI schema VelaUX draws: generated, then any override.
	UI []*schema.UIParameter
}

// Context is what a hub offers the form.
type Context struct {
	// Clusters are the hub's cluster names, for optionsFrom=clusters.
	Clusters []string
	// Envs are the env names the reader may see, for optionsFrom=envs.
	Envs []string
	// AddonOn reports whether an addon is enabled on the hub; nil is none.
	AddonOn func(name string) bool
}

func (c Context) addonOn(name string) bool {
	return c.AddonOn != nil && c.AddonOn(name)
}

// Refusal is why a definition gets no template: a field it requires that the
// form cannot ask for.
type Refusal struct {
	Definition string
	// Field is the parameter's path, dotted.
	Field  string
	Reason string
}

func (r *Refusal) Error() string {
	if r.Field == "" {
		return fmt.Sprintf("%s %s", r.Definition, r.Reason)
	}
	return fmt.Sprintf("%s: %s %s", r.Definition, r.Field, r.Reason)
}

// The reasons a field is left out of the form, and a required one refuses
// its definition.
const (
	reasonHidden    = "is hidden, and required with no default"
	reasonSecret    = "would put a secret in the Application's YAML"
	reasonFreeForm  = "takes free-form YAML, which the form can't ask for"
	reasonOtherPart = "names another part of the Application, which the form doesn't have"
	reasonReserved  = "is a name the template's own pages use"
	reasonRootMap   = "takes its parameters as free-form keys, not named fields"
)

// Page is one page of a template's form: its schema is an object of the
// top-level parameters it asks for.
type Page struct {
	Title  string
	Schema *Map
}

// Form is a component definition's parameters as the pages of a form.
type Form struct {
	// Pages are the definition's page, then one per section, then Advanced;
	// those with no fields are left out.
	Pages []Page
	// Properties are the top-level parameters the form asks for, in order:
	// one line each in the Application it writes.
	Properties []string
	// Flattened is a schema KubeVela flattened, so every field is shown.
	Flattened bool
}

// ComponentForm is a component definition's form, or the Refusal saying why
// it has none.
func ComponentForm(def Definition, c Context) (*Form, error) {
	m := mapper{def: def.Name, ctx: c}
	root := def.Schema
	if root == nil {
		return &Form{}, nil
	}
	for _, r := range Reserved {
		if _, ok := root.Properties[r]; ok {
			return nil, &Refusal{Definition: def.Name, Field: r, Reason: reasonReserved}
		}
	}
	if len(root.Properties) == 0 && hasValues(root) {
		return nil, &Refusal{Definition: def.Name, Reason: reasonRootMap}
	}
	props, err := m.object("", root, def.UI, true)
	if err != nil {
		return nil, err
	}
	form := &Form{}
	_, form.Flattened = root.Extensions[extensionFlattened]
	pages := map[string][]prop{}
	var order []string
	for _, p := range props {
		page := def.Title
		switch {
		case p.advanced:
			page = Advanced
		case p.section != "":
			page = p.section
		}
		if _, ok := pages[page]; !ok {
			order = append(order, page)
		}
		pages[page] = append(pages[page], p)
		form.Properties = append(form.Properties, p.name)
	}
	// The definition's own page first, Advanced last, sections between.
	sort.SliceStable(order, func(i, j int) bool { return rank(order[i], def.Title) < rank(order[j], def.Title) })
	for _, title := range order {
		form.Pages = append(form.Pages, Page{Title: title, Schema: objectSchema(pages[title])})
	}
	return form, nil
}

func rank(page, title string) int {
	switch page {
	case title:
		return 0
	case Advanced:
		return 2
	}
	return 1
}

// TraitBranch is a trait definition as one choice of the Traits page's list:
// its type, fixed and hidden, and its parameters, already in the shape an
// Application's trait takes.
func TraitBranch(def Definition, c Context) (*Map, error) {
	m := mapper{def: def.Name, ctx: c}
	typ := NewMap("type", "string", "const", def.Name, "default", def.Name, "ui:widget", "hidden")
	branch := NewMap("title", def.Title, "required", []string{"type"})
	properties := NewMap("type", typ)
	branch.Set("properties", properties)
	root := def.Schema
	if root == nil {
		return branch, nil
	}
	var params *Map
	switch {
	case len(root.Properties) > 0:
		props, err := m.object("", root, def.UI, false)
		if err != nil {
			return nil, err
		}
		if len(props) == 0 {
			return branch, nil
		}
		params = objectSchema(props)
	case hasValues(root):
		values, err := m.value("", "", root.AdditionalProperties.Schema.Value, nil)
		if err != nil {
			return nil, err
		}
		params = NewMap("type", "object", "additionalProperties", values)
	default:
		return branch, nil
	}
	params.Set("ui:label", false)
	properties.Set("properties", params)
	if req, ok := params.Get("required"); ok && len(req.([]string)) > 0 {
		branch.Set("required", []string{"type", "properties"})
	}
	return branch, nil
}

// prop is one parameter as the form asks for it.
type prop struct {
	name     string
	schema   *Map
	required bool
	// conds are the sibling conditions it is shown under, as JSON Schema
	// can test them; nil where it is always shown.
	conds    []schema.Condition
	advanced bool
	section  string
}

type mapper struct {
	def string
	ctx Context
}

func (m mapper) refuse(path, reason string) error {
	return &Refusal{Definition: m.def, Field: path, Reason: reason}
}

// object maps an object's properties, in the order VelaUX draws them. top is
// the definition's own parameters, which may go on pages of their own.
func (m mapper) object(path string, s *openapi3.Schema, uis []*schema.UIParameter, top bool) ([]prop, error) {
	var out []prop
	for _, name := range propertyOrder(s, uis) {
		ref := s.Properties[name]
		if ref == nil || ref.Value == nil {
			continue
		}
		ps := ref.Value
		u := uiFor(name, ps, uis)
		at := join(path, name)
		conds := u.Conditions
		required := ps.Default == nil && (contains(s.Required, name) || (len(conds) > 0 && u.Validate != nil && u.Validate.Required))
		if reason := m.leftOut(ps, u); reason != "" {
			if required {
				return nil, m.refuse(at, reason)
			}
			continue
		}
		v, err := m.value(at, name, ps, u)
		var refused *Refusal
		if errors.As(err, &refused) && !required {
			// What an optional field needs, the form can't ask: leave it out.
			continue
		}
		if err != nil {
			return nil, err
		}
		if !required && (fills(v) || asks(v)) {
			v = notSetOrSet(v)
		}
		p := prop{name: name, schema: v, required: required, conds: testable(conds)}
		if style := u.Style; style != nil {
			if top {
				p.advanced, p.section = style.Advanced, style.Section
			} else if style.Advanced {
				v.Set("description", strings.TrimSpace("Advanced. "+str(v, "description")))
			}
		}
		out = append(out, p)
	}
	// A condition on a sibling the form leaves out can't be tested: show the
	// field, optional.
	shown := map[string]bool{}
	for _, p := range out {
		shown[p.name] = true
	}
	for i := range out {
		for _, c := range out[i].conds {
			if !shown[c.JSONKey] {
				out[i].conds, out[i].required = nil, false
				break
			}
		}
	}
	return out, nil
}

// fills is whether Backstage's form (rjsf) fills an object in by itself: it
// gives an untouched array [] and a defaulted field its default, and keeps
// any object holding either, so an optional object the user never touched
// would be written, its required fields asked for.
func fills(v *Map) bool {
	if str(v, "type") != "object" || v.has("anyOf") || v.has("oneOf") {
		return false
	}
	props, _ := v.Get("properties")
	pm, _ := props.(*Map)
	if pm == nil {
		return false
	}
	for _, k := range pm.Keys() {
		c, _ := mustGet(pm, k).(*Map)
		if c == nil {
			continue
		}
		if c.has("default") || str(c, "type") == "array" {
			return true
		}
	}
	return false
}

// asks is whether an object has fields of its own the form requires: the
// browser holds the page until they are filled, even when the object is
// optional and left empty.
func asks(v *Map) bool {
	return str(v, "type") == "object" && !v.has("anyOf") && !v.has("oneOf") && v.has("required")
}

// notSetOrSet is an optional object the form would fill in, or ask about, by
// itself, as a choice that starts at "Not set": it is written, and its fields
// asked for, only once the user sets it.
func notSetOrSet(v *Map) *Map {
	out := NewMap()
	set := NewMap("title", "Set", "type", "object")
	for _, k := range v.Keys() {
		switch k {
		case "properties", "required", "allOf":
			set.Set(k, mustGet(v, k))
		default:
			out.Set(k, mustGet(v, k))
		}
	}
	out.Set("anyOf", []any{NewMap("title", "Not set", "type", "object", "maxProperties", 0), set})
	return out
}

// leftOut is why the form leaves a field out, or "".
func (m mapper) leftOut(s *openapi3.Schema, u *schema.UIParameter) string {
	style := u.Style
	if style == nil {
		style = &schema.Style{}
	}
	switch {
	case u.Disable != nil && *u.Disable:
		return reasonHidden
	case u.UIType == "Password" || style.Generate != "":
		return reasonSecret
	case style.RequiresAddon != "" && !m.ctx.addonOn(style.RequiresAddon):
		return "needs the " + style.RequiresAddon + " addon, which isn't enabled"
	case u.UIType == "YAML" || u.UIType == "HelmValues" || u.UIType == "K8sObjectsCode" || freeForm(s):
		return reasonFreeForm
	case u.UIType == "ComponentSelect" || u.UIType == "ComponentPatches" || u.UIType == "PolicySelect" || u.UIType == "StepSelect":
		return reasonOtherPart
	}
	return ""
}

// freeForm is a value with no shape the form can ask for: untyped, or an
// object open to anything.
func freeForm(s *openapi3.Schema) bool {
	if s.Type == nil && len(s.OneOf) == 0 && len(s.AnyOf) == 0 && len(s.Properties) == 0 {
		return len(s.Enum) == 0
	}
	if s.Type != nil && s.Type.Is(openapi3.TypeObject) && len(s.Properties) == 0 {
		ap := s.AdditionalProperties
		if ap.Has != nil && *ap.Has {
			return true
		}
		return ap.Schema == nil || ap.Schema.Value == nil || freeForm(ap.Schema.Value)
	}
	return false
}

// hasValues is an object whose values are typed but whose keys are free.
func hasValues(s *openapi3.Schema) bool {
	ap := s.AdditionalProperties
	return ap.Schema != nil && ap.Schema.Value != nil && !freeForm(ap.Schema.Value)
}

// value maps one value's schema.
func (m mapper) value(path, name string, s *openapi3.Schema, u *schema.UIParameter) (*Map, error) {
	if u == nil {
		u = uiFor(name, s, nil)
	}
	out := NewMap()
	if name != "" {
		out.Set("title", titleOf(name, u))
	}
	desc := s.Description
	if u.Description != "" {
		desc = u.Description
	}
	// A copy: the placeholder is worked out here, not written back.
	style := &schema.Style{}
	if u.Style != nil {
		*style = *u.Style
	}
	if style.Docs != "" {
		desc = strings.TrimSpace(desc + "\n\n[Learn more](" + style.Docs + ")")
	}
	if desc != "" {
		out.Set("description", desc)
	}
	s = scalarOf(s)
	var help []string
	switch {
	case s.Type == nil:
		// A scalar with choices and no type: the choices say it all.
	case s.Type.Is(openapi3.TypeString):
		out.Set("type", "string")
		m.stringOf(out, s, u, style, &help)
	case s.Type.Is(openapi3.TypeInteger), s.Type.Is(openapi3.TypeNumber):
		out.Set("type", s.Type.Slice()[0])
		numberOf(out, s)
	case s.Type.Is(openapi3.TypeBoolean):
		out.Set("type", "boolean")
	case s.Type.Is(openapi3.TypeArray):
		out.Set("type", "array")
		if err := m.arrayOf(out, path, s, u); err != nil {
			return nil, err
		}
	case s.Type.Is(openapi3.TypeObject):
		out.Set("type", "object")
		if err := m.objectOf(out, path, s, u); err != nil {
			return nil, err
		}
	}
	if len(s.Enum) > 0 && !out.has("enum") && !out.has("oneOf") {
		m.choices(out, s, style)
	}
	m.defaultOf(out, s, style)
	if style.Placeholder != "" {
		out.Set("ui:placeholder", style.Placeholder)
	}
	if immutable(s, u) {
		help = append(help, "Can't be changed once deployed.")
	}
	if u.Validate != nil && u.Validate.Message != "" {
		help = append(help, "Expected: "+u.Validate.Message+".")
	}
	if len(help) > 0 {
		out.Set("ui:help", strings.Join(help, " "))
	}
	return out, nil
}

func (m mapper) stringOf(out *Map, s *openapi3.Schema, u *schema.UIParameter, style *schema.Style, help *[]string) {
	switch from := style.OptionsFrom; {
	case from == "clusters" && len(m.ctx.Clusters) > 0:
		out.Set("enum", append([]string(nil), m.ctx.Clusters...))
	case from == "envs" && len(m.ctx.Envs) > 0:
		out.Set("enum", append([]string(nil), m.ctx.Envs...))
	case strings.HasPrefix(from, "configs:"):
		*help = append(*help, "The name of a Config made from the "+strings.TrimPrefix(from, "configs:")+" template.")
	}
	if len(s.Enum) > 0 {
		m.choices(out, s, style)
	}
	if s.Pattern != "" {
		out.Set("pattern", s.Pattern)
	}
	if s.MinLength > 0 {
		out.Set("minLength", s.MinLength)
	}
	if s.MaxLength != nil {
		out.Set("maxLength", *s.MaxLength)
	}
	switch u.UIType {
	case "CPU":
		placeholderUnlessSet(out, s, style, "500m")
	case "Memory":
		placeholderUnlessSet(out, s, style, "512Mi")
	case "TextArea":
		out.Set("ui:widget", "textarea")
	case "SecretSelect", "SecretKeySelect", "ImageSecretSelect":
		*help = append(*help, "A Secret in the Application's namespace.")
	}
	// Suggestions offer values without limiting them.
	if len(s.Enum) == 0 && u.Validate != nil && len(u.Validate.Options) > 0 && u.UIType != "Select" {
		var examples []any
		for _, o := range u.Validate.Options {
			examples = append(examples, o.Value)
		}
		out.Set("examples", examples)
	}
}

func placeholderUnlessSet(out *Map, s *openapi3.Schema, style *schema.Style, example string) {
	if style.Placeholder == "" && s.Default == nil {
		style.Placeholder = example
	}
}

func numberOf(out *Map, s *openapi3.Schema) {
	if s.Min != nil {
		if s.ExclusiveMin.Bool != nil && *s.ExclusiveMin.Bool {
			out.Set("exclusiveMinimum", *s.Min)
		} else {
			out.Set("minimum", *s.Min)
		}
	}
	if s.Max != nil {
		if s.ExclusiveMax.Bool != nil && *s.ExclusiveMax.Bool {
			out.Set("exclusiveMaximum", *s.Max)
		} else {
			out.Set("maximum", *s.Max)
		}
	}
	if s.MultipleOf != nil {
		out.Set("multipleOf", *s.MultipleOf)
	}
}

// choices are an enum's values, labelled where the definition labels them,
// less those whose addon isn't enabled.
func (m mapper) choices(out *Map, s *openapi3.Schema, style *schema.Style) {
	var values []any
	for _, v := range s.Enum {
		if addon := style.OptionsRequireAddon[fmt.Sprint(v)]; addon != "" && !m.ctx.addonOn(addon) {
			continue
		}
		values = append(values, v)
	}
	if len(style.OptionLabels) == 0 {
		out.Set("enum", values)
		return
	}
	var branches []any
	for _, v := range values {
		title := style.OptionLabels[fmt.Sprint(v)]
		if title == "" {
			title = fmt.Sprint(v)
		}
		branches = append(branches, NewMap("const", v, "title", title))
	}
	out.Set("oneOf", branches)
}

// defaultOf shows a default: a checkbox or a choice keeps it, since neither
// can show "unset"; anything else shows it as a placeholder, so an untouched
// field is left out of the YAML and the definition's own default applies.
func (m mapper) defaultOf(out *Map, s *openapi3.Schema, style *schema.Style) {
	if s.Default == nil {
		return
	}
	choice := out.has("enum") || out.has("oneOf")
	if choice && !offered(out, s.Default) {
		return
	}
	if choice || str(out, "type") == "boolean" {
		out.Set("default", s.Default)
		return
	}
	switch s.Default.(type) {
	case string, float64, int, int64, bool:
		if style.Placeholder == "" && fmt.Sprint(s.Default) != "" {
			style.Placeholder = "Default: " + fmt.Sprint(s.Default)
		}
	}
}

// offered is whether a choice offers v.
func offered(out *Map, v any) bool {
	if e, ok := out.Get("enum"); ok {
		for _, x := range e.([]any) {
			if reflect.DeepEqual(x, v) {
				return true
			}
		}
	}
	if o, ok := out.Get("oneOf"); ok {
		for _, b := range o.([]any) {
			if c, _ := b.(*Map).Get("const"); reflect.DeepEqual(c, v) {
				return true
			}
		}
	}
	return false
}

func (m mapper) arrayOf(out *Map, path string, s *openapi3.Schema, u *schema.UIParameter) error {
	if s.Items != nil && s.Items.Value != nil {
		items := s.Items.Value
		if m.leftOut(items, &schema.UIParameter{}) != "" {
			return m.refuse(path, reasonFreeForm)
		}
		var iu *schema.UIParameter
		if len(u.SubParameters) > 0 {
			iu = &schema.UIParameter{SubParameters: u.SubParameters, SubParameterGroupOption: u.SubParameterGroupOption}
		}
		v, err := m.value(path+"[]", "", items, iu)
		if err != nil {
			return err
		}
		out.Set("items", v)
	}
	if s.MinItems > 0 {
		out.Set("minItems", s.MinItems)
	}
	if s.MaxItems != nil {
		out.Set("maxItems", *s.MaxItems)
	}
	if s.UniqueItems {
		out.Set("uniqueItems", true)
	}
	return nil
}

func (m mapper) objectOf(out *Map, path string, s *openapi3.Schema, u *schema.UIParameter) error {
	if len(s.Properties) == 0 {
		if hasValues(s) {
			v, err := m.value(path+"[*]", "", s.AdditionalProperties.Schema.Value, u.AdditionalParameter)
			if err != nil {
				return err
			}
			out.Set("additionalProperties", v)
		}
		return nil
	}
	props, err := m.object(path, s, u.SubParameters, false)
	if err != nil {
		return err
	}
	if len(u.SubParameterGroupOption) > 0 && len(s.OneOf) == len(u.SubParameterGroupOption) {
		// A choice of sub-forms: one branch per option, the common fields
		// beside them, advanced options last.
		in := map[string]bool{}
		for _, o := range u.SubParameterGroupOption {
			for _, k := range o.Keys {
				in[k] = true
			}
		}
		var common []prop
		for _, p := range props {
			if !inEvery(p.name, u.SubParameterGroupOption) {
				continue
			}
			common = append(common, p)
		}
		obj := objectSchema(common)
		for _, k := range obj.Keys() {
			out.Set(k, mustGet(obj, k))
		}
		var branches, advanced []any
		for i, o := range u.SubParameterGroupOption {
			var mine []prop
			for _, p := range props {
				if containsString(o.Keys, p.name) && !inEvery(p.name, u.SubParameterGroupOption) {
					q := p
					q.required = contains(s.OneOf[i].Value.Required, p.name)
					mine = append(mine, q)
				}
			}
			b := objectSchema(mine)
			b.Delete("type")
			titled := NewMap("title", o.Label)
			for _, k := range b.Keys() {
				titled.Set(k, mustGet(b, k))
			}
			if o.Advanced {
				advanced = append(advanced, titled)
			} else {
				branches = append(branches, titled)
			}
		}
		out.Set("oneOf", dropConflictingUI(append(branches, advanced...)))
		return nil
	}
	obj := objectSchema(props)
	for _, k := range obj.Keys() {
		if k != "type" {
			out.Set(k, mustGet(obj, k))
		}
	}
	return nil
}

func inEvery(name string, options []schema.GroupOption) bool {
	for _, o := range options {
		if !containsString(o.Keys, name) {
			return false
		}
	}
	return true
}

// objectSchema is an object of props: those always shown as properties, and
// those shown under conditions in an if/then per set of conditions.
func objectSchema(props []prop) *Map {
	out := NewMap("type", "object")
	properties := NewMap()
	var required []string
	type group struct {
		conds      []schema.Condition
		properties *Map
		required   []string
	}
	var groups []*group
	byKey := map[string]*group{}
	for _, p := range props {
		if len(p.conds) == 0 {
			properties.Set(p.name, p.schema)
			if p.required {
				required = append(required, p.name)
			}
			continue
		}
		key, _ := json.Marshal(p.conds)
		g := byKey[string(key)]
		if g == nil {
			g = &group{conds: p.conds, properties: NewMap()}
			byKey[string(key)] = g
			groups = append(groups, g)
		}
		g.properties.Set(p.name, p.schema)
		if p.required {
			g.required = append(g.required, p.name)
		}
	}
	out.Set("properties", properties)
	if len(required) > 0 {
		out.Set("required", required)
	}
	var allOf []any
	for _, g := range groups {
		then := NewMap("properties", g.properties)
		if len(g.required) > 0 {
			then.Set("required", g.required)
		}
		allOf = append(allOf, NewMap("if", ifOf(g.conds), "then", then))
	}
	if len(allOf) > 0 {
		out.Set("allOf", allOf)
	}
	return out
}

// ifOf is the JSON Schema test of conditions on siblings: each sibling set,
// to the value or one of the values given.
func ifOf(conds []schema.Condition) *Map {
	properties := NewMap()
	var required []string
	for _, c := range conds {
		switch c.Op {
		case "!=":
			// Only `!= null` is testable: the sibling is set.
		case "in":
			properties.Set(c.JSONKey, NewMap("enum", c.Value))
		default:
			properties.Set(c.JSONKey, NewMap("const", c.Value))
		}
		if !containsString(required, c.JSONKey) {
			required = append(required, c.JSONKey)
		}
	}
	out := NewMap()
	if properties.Len() > 0 {
		out.Set("properties", properties)
	}
	out.Set("required", required)
	return out
}

// testable keeps conditions JSON Schema can test on a sibling: equal to a
// value, one of values, or set. Any other (a negation, a field of a parent
// or a child) shows the field always.
func testable(conds []schema.Condition) []schema.Condition {
	for _, c := range conds {
		if strings.Contains(c.JSONKey, "/") || strings.Contains(c.JSONKey, ".") || c.Action == "disable" {
			return nil
		}
		switch c.Op {
		case "", "==":
			if c.Value == nil {
				return nil
			}
		case "in":
		case "!=":
			if c.Value != nil {
				return nil
			}
		default:
			return nil
		}
	}
	return conds
}

// dropConflictingUI drops, from branches of one oneOf, every ui: key the
// branches disagree on for a field: Backstage lifts every branch's ui: keys
// into one uiSchema, so a key one branch sets would land on the others' field
// of that name too.
func dropConflictingUI(branches []any) []any {
	seen := map[string]map[string][]any{}
	count := map[string]int{}
	for _, b := range branches {
		walkUI(b, "", func(path, key string, v any) {
			if seen[path] == nil {
				seen[path] = map[string][]any{}
			}
			seen[path][key] = append(seen[path][key], v)
		}, func(path string) { count[path]++ })
	}
	for _, b := range branches {
		walkUIMaps(b, "", func(path string, m *Map) {
			for _, k := range m.Keys() {
				if !strings.HasPrefix(k, "ui:") || isObjectSchemaKey(k) {
					continue
				}
				vals := seen[path][k]
				agree := len(vals) == count[path]
				for _, v := range vals {
					agree = agree && reflect.DeepEqual(v, vals[0])
				}
				if !agree {
					m.Delete(k)
				}
			}
		})
	}
	return branches
}

// isObjectSchemaKey is a ui: key every branch sets the same way by design.
func isObjectSchemaKey(k string) bool {
	return k == "ui:label"
}

// walkUI calls each for every ui: key of every schema under v, by the path of
// the uiSchema node Backstage lifts it to, and node for every such node.
func walkUI(v any, path string, each func(path, key string, v any), node func(path string)) {
	walkUIMaps(v, path, func(p string, m *Map) {
		node(p)
		for _, k := range m.Keys() {
			if strings.HasPrefix(k, "ui:") {
				each(p, k, mustGet(m, k))
			}
		}
	})
}

// walkUIMaps visits every schema under v with its uiSchema path: properties
// by name, items under items, and oneOf, anyOf, allOf, then and else at their
// parent's path, as Backstage's extractSchemaFromStep merges them.
func walkUIMaps(v any, path string, visit func(path string, m *Map)) {
	m, ok := v.(*Map)
	if !ok {
		return
	}
	visit(path, m)
	if props, ok := m.Get("properties"); ok {
		pm := props.(*Map)
		for _, k := range pm.Keys() {
			walkUIMaps(mustGet(pm, k), path+"/"+k, visit)
		}
	}
	if items, ok := m.Get("items"); ok {
		walkUIMaps(items, path+"/items", visit)
	}
	if ap, ok := m.Get("additionalProperties"); ok {
		walkUIMaps(ap, path+"/additionalProperties", visit)
	}
	for _, k := range []string{"oneOf", "anyOf", "allOf"} {
		if list, ok := m.Get(k); ok {
			for _, b := range list.([]any) {
				walkUIMaps(b, path, visit)
			}
		}
	}
	for _, k := range []string{"then", "else"} {
		if b, ok := m.Get(k); ok {
			walkUIMaps(b, path, visit)
		}
	}
}

// scalarOf is the shape a union of scalars is asked as: its string branch,
// else its first.
func scalarOf(s *openapi3.Schema) *openapi3.Schema {
	if s.Type != nil || len(s.OneOf) == 0 || len(s.Properties) > 0 {
		return s
	}
	pick := s.OneOf[0].Value
	for _, b := range s.OneOf {
		if b.Value != nil && b.Value.Type != nil && b.Value.Type.Is(openapi3.TypeString) {
			pick = b.Value
			break
		}
	}
	if pick == nil || pick.Type == nil || pick.Type.Is(openapi3.TypeObject) || pick.Type.Is(openapi3.TypeArray) {
		return s
	}
	merged := *pick
	merged.Description, merged.Default, merged.Extensions = s.Description, s.Default, s.Extensions
	if len(merged.Enum) == 0 {
		merged.Enum = s.Enum
	}
	return &merged
}

func immutable(s *openapi3.Schema, u *schema.UIParameter) bool {
	if v, ok := s.Extensions[extensionImmutable].(bool); ok && v {
		return true
	}
	return u.Validate != nil && u.Validate.Immutable
}

// propertyOrder is the order VelaUX draws an object's properties in: its UI
// schema's, else by name.
func propertyOrder(s *openapi3.Schema, uis []*schema.UIParameter) []string {
	if len(uis) > 0 {
		sorted := append([]*schema.UIParameter(nil), uis...)
		sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Sort < sorted[j].Sort })
		var names []string
		seen := map[string]bool{}
		for _, u := range sorted {
			if _, ok := s.Properties[u.JSONKey]; ok && !seen[u.JSONKey] {
				names = append(names, u.JSONKey)
				seen[u.JSONKey] = true
			}
		}
		// Properties the UI schema leaves out VelaUX doesn't draw; the
		// definition's default applies.
		return names
	}
	names := make([]string, 0, len(s.Properties))
	for k := range s.Properties {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}

// uiFor is a property's UI parameter: VelaUX's, else one read from the
// schema's own x-vela-ui and x-vela-conditions.
func uiFor(name string, s *openapi3.Schema, uis []*schema.UIParameter) *schema.UIParameter {
	for _, u := range uis {
		if u.JSONKey == name {
			return u
		}
	}
	u := &schema.UIParameter{JSONKey: name, Style: &schema.Style{}, Validate: &schema.Validate{}}
	if raw, ok := s.Extensions[extensionUI]; ok {
		var h struct {
			Type                string            `json:"type"`
			Label               string            `json:"label"`
			Placeholder         string            `json:"placeholder"`
			Error               string            `json:"error"`
			Section             string            `json:"section"`
			OptionsFrom         string            `json:"optionsFrom"`
			RequiresAddon       string            `json:"requiresAddon"`
			OptionsRequireAddon map[string]string `json:"optionsRequireAddon"`
			OptionLabels        map[string]string `json:"optionLabels"`
			Docs                string            `json:"docs"`
			Generate            string            `json:"generate"`
			Suggest             []string          `json:"suggest"`
			Advanced            bool              `json:"advanced"`
			Hidden              bool              `json:"hidden"`
		}
		if b, err := json.Marshal(raw); err == nil && json.Unmarshal(b, &h) == nil {
			u.UIType, u.Label = h.Type, h.Label
			u.Validate.Message = h.Error
			if h.Hidden {
				hidden := true
				u.Disable = &hidden
			}
			u.Style = &schema.Style{Placeholder: h.Placeholder, Section: h.Section, OptionsFrom: h.OptionsFrom,
				RequiresAddon: h.RequiresAddon, OptionsRequireAddon: h.OptionsRequireAddon, OptionLabels: h.OptionLabels,
				Docs: h.Docs, Generate: h.Generate, Advanced: h.Advanced}
			for _, v := range h.Suggest {
				u.Validate.Options = append(u.Validate.Options, schema.Option{Label: v, Value: v})
			}
		}
	}
	if raw, ok := s.Extensions[extensionConditions]; ok {
		var conds []struct {
			Field string `json:"field"`
			Op    string `json:"op"`
			Value any    `json:"value"`
		}
		if b, err := json.Marshal(raw); err == nil && json.Unmarshal(b, &conds) == nil {
			for _, c := range conds {
				u.Conditions = append(u.Conditions, schema.Condition{JSONKey: c.Field, Op: c.Op, Value: c.Value})
			}
		}
	}
	return u
}

// titleOf is a field's label: VelaUX's, else its name title-cased.
func titleOf(name string, u *schema.UIParameter) string {
	if u != nil && u.Label != "" {
		return u.Label
	}
	if name == "" {
		return ""
	}
	return strings.ToUpper(name[:1]) + name[1:]
}

func join(path, name string) string {
	if path == "" {
		return name
	}
	return path + "." + name
}

func contains(list []string, s string) bool {
	return containsString(list, s)
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (m *Map) has(key string) bool {
	_, ok := m.Get(key)
	return ok
}

func mustGet(m *Map, key string) any {
	v, _ := m.Get(key)
	return v
}

func str(m *Map, key string) string {
	v, _ := m.Get(key)
	s, _ := v.(string)
	return s
}
