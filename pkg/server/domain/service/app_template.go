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
	"fmt"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// RefuseFromTemplate says why an application made from t is not edited here.
func RefuseFromTemplate(t *v1beta1.ApplicationTemplateRef) error {
	return bcode.ErrApplicationFromTemplate.SetMessage(fmt.Sprintf(
		"this application is made from the template %s %s, which decides what is in it", t.Name, t.Version))
}
