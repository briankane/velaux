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
	"net/http"
	"strings"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
)

// anyone passes every permission check.
type anyone struct{ service.RBACService }

func (anyone) CheckPerm(string, ...string) func(*restful.Request, *restful.Response, *restful.FilterChain) {
	return func(req *restful.Request, res *restful.Response, chain *restful.FilterChain) {
		chain.ProcessFilter(req, res)
	}
}

// fromTemplate has every Application made from a template.
type fromTemplate struct{ service.ApplicationService }

func (fromTemplate) GetApplication(_ context.Context, name string) (*model.Application, error) {
	return &model.Application{Name: name, Template: &v1beta1.ApplicationTemplateRef{Name: "redis", Version: "1.2.0"}}, nil
}

// ownWrites are what somebody may still do to an Application its template makes: change its template and
// parameters, or what does not write its spec. Operations do not write it either.
var ownWrites = map[string]bool{
	"DELETE /{appName}":                                 true,
	"PUT /{appName}":                                    true,
	"DELETE /{appName}/triggers/{token}":                true,
	"POST /{appName}/template":                          true,
	"PUT /{appName}/app_template":                       true,
	"POST /{appName}/app_template/preview":              true,
	"DELETE /{appName}/envs/{envName}":                  true,
	"POST /{appName}/envs/{envName}/recycle":            true,
	"POST /{appName}/envs/{envName}/pause":              true,
	"POST /{appName}/envs/{envName}/resume":             true,
	"PUT /{appName}/envs/{envName}/reconcile-interval":  true,
	"POST /{appName}/envs/{envName}/restart-workflow":   true,
	"DELETE /{appName}/envs/{envName}/restart-workflow": true,
	"POST /{appName}/compare":                           true,
	"POST /{appName}/dry-run":                           true,
	"POST /{appName}/expressions/check":                 true,
}

func TestAnApplicationFromATemplateIsNotEditedHere(t *testing.T) {
	withSessions(t, parsingSessions{})
	ws := (&application{RbacService: anyone{}, ApplicationService: fromTemplate{}}).GetWebServiceRoute()
	refused := 0
	for _, r := range ws.Routes() {
		path := strings.TrimPrefix(r.Path, versionPrefix+"/applications")
		if r.Method == http.MethodGet || !strings.HasPrefix(path, "/{appName}") || strings.Contains(path, "/operation") || ownWrites[r.Method+" "+path] {
			continue
		}
		at := strings.NewReplacer("{", "", "}", "").Replace(r.Path)
		code, body := callRoute(t, ws, r.Method, at)
		require.Equal(t, http.StatusBadRequest, code, r.Method+" "+path)
		require.Contains(t, body, "redis", r.Method+" "+path)
		refused++
	}
	require.Greater(t, refused, 20)
}
