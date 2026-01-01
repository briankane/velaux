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
	"testing"

	"github.com/stretchr/testify/require"
)

// A definition whose project may no longer use a function it names says so, from its AccessGranted condition.
func TestADefinitionsMissingAccess(t *testing.T) {
	for _, tc := range []struct{ status, reason, want string }{
		{"False", "NotGranted", "project shop/web may not use vela/http.#Do"}, {"False", "WouldBeRefused", ""}, {"True", "Granted", ""},
	} {
		def := componentDefinition("web", nil, nil)
		def.Object["status"] = map[string]interface{}{"conditions": []interface{}{
			map[string]interface{}{"type": "Synced", "status": "False", "message": "another's"},
			map[string]interface{}{"type": "AccessGranted", "status": tc.status, "reason": tc.reason, "message": "project shop/web may not use vela/http.#Do"},
		}}
		base, err := convertDefinitionBase(def, kindComponentDefinition)
		require.NoError(t, err)
		require.Equal(t, tc.want, base.MissingAccess)
	}
}
