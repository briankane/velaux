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
	"net/http"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	servercfg "github.com/kubevela/velaux/pkg/server/config"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagetemplate"
)

// fakeTemplates answers with one Template, recording what it was asked for.
type fakeTemplates struct {
	asked *service.TemplateRead
	err   error
}

func (f fakeTemplates) HubTemplates(_ context.Context, read service.TemplateRead) ([]*backstagetemplate.Map, error) {
	*f.asked = read
	if f.err != nil {
		return nil, f.err
	}
	return []*backstagetemplate.Map{backstagetemplate.NewMap(
		"apiVersion", "scaffolder.backstage.io/v1beta3", "kind", "Template",
		"metadata", backstagetemplate.NewMap("name", "kubevela-webservice"),
		"spec", backstagetemplate.NewMap("type", "service", "owner", "group:default/kubevela"),
	)}, nil
}

func hubTemplatesRoute(t *testing.T, err error) (*restful.WebService, *service.TemplateRead) {
	t.Helper()
	withSessions(t, parsingSessions{})
	asked := &service.TemplateRead{}
	return (&backstageCatalog{mode: servercfg.ModeHub, TemplateService: fakeTemplates{asked: asked, err: err}, RbacService: permAsker{}}).GetWebServiceRoute(), asked
}

const templatesPath = "/api/v1/catalog/backstage/templates.yaml"

func TestAHubServesItsTemplatesAsYAMLInOrder(t *testing.T) {
	ws, asked := hubTemplatesRoute(t, nil)
	rec := catalogCall(t, ws, templatesPath, nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, "application/yaml", rec.Header().Get("Content-Type"))
	assert.Equal(t, "---\napiVersion: scaffolder.backstage.io/v1beta3\nkind: Template\nmetadata:\n  name: kubevela-webservice\nspec:\n  type: service\n  owner: group:default/kubevela\n", rec.Body.String(),
		"keys as the Template has them, not sorted")
	assert.Equal(t, service.TemplateRead{ExcludeNamespaces: []string{"vela-system"}}, *asked, "no names: the defaults; vela-system left out, as the catalog does")

	rec = catalogCall(t, ws, templatesPath, map[string]string{"Accept": "application/json"})
	require.Equal(t, http.StatusOK, rec.Code)
	var got []json.RawMessage
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &got))
	assert.Len(t, got, 1)
}

func TestTheTemplatesReadIsShapedByItsQuery(t *testing.T) {
	ws, asked := hubTemplatesRoute(t, nil)
	rec := catalogCall(t, ws, templatesPath+"?components=webservice,%20cron-task&traits=*&hub=eu&linkBase=https://portal.example.com&excludeNamespaces=kube-system", nil)
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	assert.Equal(t, service.TemplateRead{Components: []string{"webservice", "cron-task"}, Traits: []string{"*"}, Hub: "eu", LinkBase: "https://portal.example.com",
		ExcludeNamespaces: []string{"kube-system"}}, *asked)
}

func TestABadTemplatesQueryIsRefused(t *testing.T) {
	ws, _ := hubTemplatesRoute(t, nil)
	for _, q := range []string{"components=Web_Service", "traits=scaler,../x", "components=a/b", "hub=E.U", "linkBase=ftp://x"} {
		rec := catalogCall(t, ws, templatesPath+"?"+q, nil)
		assert.Equal(t, http.StatusBadRequest, rec.Code, q)
	}
}

func TestUnchangedTemplatesAreNotSentAgain(t *testing.T) {
	ws, _ := hubTemplatesRoute(t, nil)
	rec := catalogCall(t, ws, templatesPath, nil)
	etag := rec.Header().Get("ETag")
	require.NotEmpty(t, etag)
	again := catalogCall(t, ws, templatesPath, map[string]string{"If-None-Match": etag})
	assert.Equal(t, http.StatusNotModified, again.Code)
}
