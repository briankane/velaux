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
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/oam-dev/kubevela/pkg/schema"
)

func TestOnlyWhatIsMarkedIsShown(t *testing.T) {
	ps, err := schema.GenerateParameterSchemas(context.Background(), `parameter: {
	// +expose
	// +ui:label=CPU
	// +ui:section=Limits
	cpu: *"20" | string
	pool: *"internal-7" | string
	// +expose
	// +ui:showWhen=pool == "x"
	pods?: int
	// +expose
	unset?: string
	logs: {
		// +expose
		// +ui:optionLabel=short:A Week
		keep: *"short" | "long"
		index: *"idx-9" | string
	}
	// +expose
	// +ui:format=table
	sinks: [...{
		name: string
		// +ui:type=Password
		token?: string
	}]
	// +expose
	// +ui:type=Password
	key: *"hunter2" | string
}`)
	require.NoError(t, err)
	var values map[string]interface{}
	require.NoError(t, json.Unmarshal([]byte(`{"cpu":"50","pool":"internal-7","pods":5,"logs":{"keep":"short","index":"idx-9"},"sinks":[{"name":"a","token":"s3cret"}],"key":"hunter2"}`), &values))
	ui, got := exposedValues(ps.UI, values)
	require.Equal(t, map[string]interface{}{"cpu": "50", "pods": 5.0, "logs": map[string]interface{}{"keep": "short"}, "sinks": []interface{}{map[string]interface{}{"name": "a"}}}, got)
	raw, err := json.Marshal(ui)
	require.NoError(t, err)
	for _, secret := range []string{"pool", "internal-7", "idx-9", "index", "hunter2", "token", "s3cret", "unset"} {
		require.NotContains(t, string(raw), secret)
	}
	require.Equal(t, "Limits", ui[0].Style.Section, "the hints of how to draw it are kept")
	require.Equal(t, "A Week", ui[2].SubParameters[0].Style.OptionLabels["short"])
	require.Equal(t, "table", ui[3].Style.Format)
}
