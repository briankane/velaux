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
	"bytes"
	"encoding/json"
	"reflect"
	"regexp"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// exampleOf is the least value a schema takes: its required fields filled,
// with the first choice, a value its pattern takes, or the least number.
func exampleOf(v any) any {
	s, ok := v.(*Map)
	if !ok {
		return nil
	}
	if c, ok := s.Get("const"); ok {
		return c
	}
	if d, ok := s.Get("default"); ok {
		return d
	}
	if e, ok := s.Get("enum"); ok && len(e.([]any)) > 0 {
		return e.([]any)[0]
	}
	if o, ok := s.Get("oneOf"); ok && str(s, "type") != "object" {
		return mustGet(o.([]any)[0].(*Map), "const")
	}
	switch str(s, "type") {
	case "string":
		return stringExample(s)
	case "integer", "number":
		if m, ok := s.Get("minimum"); ok {
			return m
		}
		if m, ok := s.Get("exclusiveMinimum"); ok {
			return m.(float64) + 1
		}
		return 1
	case "boolean":
		return false
	case "array":
		if n, ok := s.Get("minItems"); ok && n.(uint64) > 0 {
			return []any{exampleOf(mustGet(s, "items"))}
		}
		return []any{}
	}
	out := NewMap()
	fill := func(schema *Map) {
		props, _ := schema.Get("properties")
		req, _ := schema.Get("required")
		names, _ := req.([]string)
		for _, name := range names {
			if _, done := out.Get(name); done {
				continue
			}
			if pm, ok := props.(*Map); ok {
				out.Set(name, exampleOf(mustGet(pm, name)))
			}
		}
	}
	fill(s)
	if o, ok := s.Get("oneOf"); ok {
		fill(o.([]any)[0].(*Map))
	}
	if all, ok := s.Get("allOf"); ok {
		for _, c := range all.([]any) {
			if holds(mustGet(c.(*Map), "if").(*Map), out) {
				then := mustGet(c.(*Map), "then").(*Map)
				fill(then)
			}
		}
	}
	return out
}

func holds(cond *Map, value *Map) bool {
	req, _ := cond.Get("required")
	for _, k := range req.([]string) {
		if _, ok := value.Get(k); !ok {
			return false
		}
	}
	props, ok := cond.Get("properties")
	if !ok {
		return true
	}
	pm := props.(*Map)
	for _, k := range pm.Keys() {
		v, _ := value.Get(k)
		t := mustGet(pm, k).(*Map)
		if c, ok := t.Get("const"); ok && !reflect.DeepEqual(c, v) {
			return false
		}
		if e, ok := t.Get("enum"); ok {
			found := false
			for _, x := range e.([]any) {
				found = found || reflect.DeepEqual(x, v)
			}
			if !found {
				return false
			}
		}
	}
	return true
}

// stringExamples are tried in turn against a string's pattern.
var stringExamples = []string{"example", "500m", "512Mi", "1", "nginx:1.27", "https://example.com", "example.com", "/healthz", "Always", "a"}

func stringExample(s *Map) string {
	if ex, ok := s.Get("examples"); ok {
		return ex.([]any)[0].(string)
	}
	p := str(s, "pattern")
	if p == "" {
		return "example"
	}
	re, err := regexp.Compile(p)
	if err != nil {
		return "example"
	}
	for _, e := range stringExamples {
		if re.MatchString(e) {
			return e
		}
	}
	return "example"
}

// validate checks value against s compiled as draft-07, as Backstage's form
// does with ajv.
func validate(s any, value any) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	doc, err := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
	if err != nil {
		return err
	}
	c := jsonschema.NewCompiler()
	c.DefaultDraft(jsonschema.Draft7)
	if err := c.AddResource("page.json", doc); err != nil {
		return err
	}
	compiled, err := c.Compile("page.json")
	if err != nil {
		return err
	}
	vraw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	inst, err := jsonschema.UnmarshalJSON(bytes.NewReader(vraw))
	if err != nil {
		return err
	}
	return compiled.Validate(inst)
}
