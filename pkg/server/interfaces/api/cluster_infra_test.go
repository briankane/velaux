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
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	"github.com/kubevela/velaux/pkg/server/domain/service"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func TestClusterInfraRoutesAskForTheirAction(t *testing.T) {
	withSessions(t, parsingSessions{})
	ws := (&clusterInfra{RbacService: permAsker{}}).GetWebServiceRoute()
	for _, c := range []struct{ method, path, want string }{
		{http.MethodGet, "/clusters", "cluster:list"},
		{http.MethodGet, "/graph", "cluster:list"},
		{http.MethodGet, "/clusters/eu", "cluster:detail"},
		{http.MethodGet, "/clusters/eu/resources", "cluster:detail"},
		// It shows the clusters around this one.
		{http.MethodGet, "/clusters/eu/graph", "cluster:list"},
		// What it could follow matters only to who may change what it does.
		{http.MethodGet, "/clusters/eu/blueprint", "cluster:update"},
		{http.MethodPut, "/clusters/eu/blueprint", "cluster:update"},
		{http.MethodGet, "/blueprints", "cluster:list"},
		{http.MethodGet, "/planes", "cluster:list"},
		{http.MethodGet, "/pools", "cluster:list"},
		// Each names clusters all over the hub.
		{http.MethodGet, "/blueprints/platform/llm", "cluster:list"},
		{http.MethodGet, "/planes/platform/postgres", "cluster:list"},
		{http.MethodPut, "/pools/platform/web/scale", "cluster:update"},
	} {
		assert.Equal(t, c.want, permOf(t, ws, c.method, "/api/v1/cluster_infra"+c.path), "%s %s", c.method, c.path)
	}
}

// passes lets every request past its permission check.
type passes struct{ service.RBACService }

func (passes) CheckPerm(string, ...string) func(*restful.Request, *restful.Response, *restful.FilterChain) {
	return func(req *restful.Request, res *restful.Response, chain *restful.FilterChain) {
		chain.ProcessFilter(req, res)
	}
}

// blueprintsSet is the blueprints clusters were asked to follow.
type blueprintsSet struct {
	service.ClusterInfraService
	set map[string]*v1beta1.BlueprintReference
	err error
}

func (b *blueprintsSet) SetBlueprint(_ context.Context, name string, ref *v1beta1.BlueprintReference) error {
	b.set[name] = ref
	return b.err
}

func TestTheBlueprintAClusterIsToFollowIsAlwaysSaid(t *testing.T) {
	withSessions(t, parsingSessions{})
	for name, tc := range map[string]struct {
		body   string
		err    error
		status int
		set    bool
		want   *v1beta1.BlueprintReference
	}{
		"a blueprint":               {body: `{"ref":{"name":"llm"}}`, status: 200, set: true, want: &v1beta1.BlueprintReference{Name: "llm"}},
		"a version of it":           {body: `{"ref":{"name":"llm","revision":"llm-v1.4.0"}}`, status: 200, set: true, want: &v1beta1.BlueprintReference{Name: "llm", Revision: "llm-v1.4.0"}},
		"none, said so":             {body: `{"ref":null}`, status: 200, set: true},
		"nothing said":              {body: `{}`, status: 400},
		"said by another name":      {body: `{"blueprintRef":{"name":"llm"}}`, status: 400},
		"no name":                   {body: `{"ref":{}}`, status: 400},
		"not a reference":           {body: `{"ref":"llm"}`, status: 400},
		"one that KubeVela refuses": {body: `{"ref":null}`, set: true, status: 400, err: bcode.ErrSpokeClusterRefused.SetMessage("llm-eu requires persistence >=2.0.0")},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &blueprintsSet{set: map[string]*v1beta1.BlueprintReference{}, err: tc.err}
			container := restful.NewContainer()
			container.Add((&clusterInfra{RbacService: passes{}, ClusterInfraService: svc}).GetWebServiceRoute())
			req := httptest.NewRequest(http.MethodPut, "/api/v1/cluster_infra/clusters/eu/blueprint", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
			rec := httptest.NewRecorder()
			container.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			got, set := svc.set["eu"]
			assert.Equal(t, tc.set, set)
			assert.Equal(t, tc.want, got)
			if tc.err != nil {
				assert.Contains(t, rec.Body.String(), "llm-eu requires persistence")
			}
		})
	}
}

// poolsScaled is the sizes pools were asked to have, by namespace and name.
type poolsScaled struct {
	service.ClusterInfraService
	to  map[string]apisv1.ScaleClusterPoolRequest
	err error
}

func (p *poolsScaled) ScaleClusterPool(_ context.Context, namespace, name string, size apisv1.ScaleClusterPoolRequest) error {
	p.to[namespace+"/"+name] = size
	return p.err
}

func TestScaleAPoolRoute(t *testing.T) {
	withSessions(t, parsingSessions{})
	n := func(i int32) *int32 { return &i }
	for name, tc := range map[string]struct {
		body   string
		err    error
		status int
		want   map[string]apisv1.ScaleClusterPoolRequest
	}{
		"a size":                       {body: `{"replicas":0}`, status: 200, want: map[string]apisv1.ScaleClusterPoolRequest{"platform/web": {Replicas: n(0)}}},
		"bounds":                       {body: `{"min":1,"max":4}`, status: 200, want: map[string]apisv1.ScaleClusterPoolRequest{"platform/web": {Min: n(1), Max: n(4)}}},
		"not a number":                 {body: `{"replicas":"many"}`, status: 400, want: map[string]apisv1.ScaleClusterPoolRequest{}},
		"a size that KubeVela refuses": {body: `{"replicas":9}`, status: 400, err: bcode.ErrSpokeClusterRefused.SetMessage("at most 5 clusters"), want: map[string]apisv1.ScaleClusterPoolRequest{"platform/web": {Replicas: n(9)}}},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &poolsScaled{to: map[string]apisv1.ScaleClusterPoolRequest{}, err: tc.err}
			container := restful.NewContainer()
			container.Add((&clusterInfra{RbacService: passes{}, ClusterInfraService: svc}).GetWebServiceRoute())
			req := httptest.NewRequest(http.MethodPut, "/api/v1/cluster_infra/pools/platform/web/scale", strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
			rec := httptest.NewRecorder()
			container.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			assert.Equal(t, tc.want, svc.to)
			if tc.err != nil {
				assert.Contains(t, rec.Body.String(), "at most 5 clusters")
			}
		})
	}
}
