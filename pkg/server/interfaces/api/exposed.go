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

package api

import (
	"github.com/oam-dev/kubevela/pkg/utils/schema"
)

// neverShown are the widgets of values no marker shows.
var neverShown = map[string]bool{"Password": true, "SecretSelect": true, "SecretKeySelect": true, "CertBase64": true}

// exposedValues are the parameters marked +expose that have a value, with the values, and nothing of any other. What is marked
// is shown with everything in it, other than what is a password by its hint. A form's conditions are left out, since what
// they read may not be for showing.
func exposedValues(params schema.UISchema, values map[string]interface{}) (schema.UISchema, map[string]interface{}) {
	return exposedIn(params, values, false)
}

func exposedIn(params schema.UISchema, values map[string]interface{}, all bool) (schema.UISchema, map[string]interface{}) {
	var out schema.UISchema
	shown := map[string]interface{}{}
	for _, p := range params {
		v, set := values[p.JSONKey]
		if !set || v == nil || neverShown[p.UIType] {
			continue
		}
		marked := all || p.Exposed
		if !marked && p.UIType != "Group" {
			continue
		}
		x := *p
		x.Conditions, x.Disable = nil, nil
		if p.Validate != nil {
			x.Validate = &schema.Validate{Options: p.Validate.Options}
		}
		if x.SubParameters, v = exposedUnder(p, v, marked); v == nil {
			continue
		}
		out = append(out, &x)
		shown[p.JSONKey] = v
	}
	return out, shown
}

// exposedUnder is what of a parameter's value is shown, and the parameters in it, or nil for none.
func exposedUnder(p *schema.UIParameter, v interface{}, marked bool) (schema.UISchema, interface{}) {
	if len(p.SubParameters) == 0 {
		if !marked {
			return nil, nil
		}
		return nil, v
	}
	sub := p.SubParameters
	switch x := v.(type) {
	case map[string]interface{}:
		if p.UIType != "StructMap" {
			params, values := exposedIn(sub, x, marked)
			if len(values) == 0 {
				return nil, nil
			}
			return params, values
		}
		rows := map[string]interface{}{}
		for k, row := range x {
			rows[k] = exposedRow(sub, row)
		}
		return columns(sub), rows
	case []interface{}:
		rows := make([]interface{}, 0, len(x))
		for _, row := range x {
			rows = append(rows, exposedRow(sub, row))
		}
		return columns(sub), rows
	}
	return nil, v
}

func exposedRow(sub schema.UISchema, row interface{}) interface{} {
	m, ok := row.(map[string]interface{})
	if !ok {
		return nil
	}
	_, values := exposedIn(sub, m, true)
	return values
}

// columns are the parameters of a list's rows that may be shown, whether or not a row has them.
func columns(sub schema.UISchema) schema.UISchema {
	var out schema.UISchema
	for _, p := range sub {
		if neverShown[p.UIType] {
			continue
		}
		x := *p
		x.Conditions, x.Disable, x.SubParameters = nil, nil, columns(p.SubParameters)
		if p.Validate != nil {
			x.Validate = &schema.Validate{Options: p.Validate.Options}
		}
		out = append(out, &x)
	}
	return out
}
