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
		{http.MethodGet, "/clusters/eu/applications", "cluster:detail"},
		{http.MethodGet, "/clusters/eu/planes/db", "cluster:detail"},
		{http.MethodPost, "/clusters/eu/planes/db/workflow/resume", "cluster:update"},
		{http.MethodPost, "/clusters/eu/planes/db/workflow/restart", "cluster:update"},
		{http.MethodPost, "/clusters/eu/planes/db/workflow/terminate", "cluster:update"},
		{http.MethodGet, "/shared/platform/vpc/planes/net", "cluster:list"},
		{http.MethodPost, "/shared/platform/vpc/planes/net/workflow/resume", "cluster:update"},
		{http.MethodPost, "/shared/platform/vpc/planes/net/workflow/restart", "cluster:update"},
		{http.MethodPost, "/shared/platform/vpc/planes/net/workflow/terminate", "cluster:update"},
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
		{http.MethodPost, "/planes", "cluster:update"},
		{http.MethodGet, "/planes/platform/x/spec", "cluster:update"},
		{http.MethodPut, "/planes/platform/x/spec", "cluster:update"},
		{http.MethodPost, "/planes/platform/x/discard", "cluster:update"},
		{http.MethodPost, "/planes/platform/x/publish", "cluster:publish"},
		{http.MethodPost, "/blueprints", "cluster:update"},
		{http.MethodGet, "/blueprints/platform/x/spec", "cluster:update"},
		{http.MethodPut, "/blueprints/platform/x/spec", "cluster:update"},
		{http.MethodPost, "/blueprints/platform/x/discard", "cluster:update"},
		{http.MethodPost, "/blueprints/platform/x/publish", "cluster:publish"},
		{http.MethodPut, "/pools/platform/web/scale", "cluster:update"},
		{http.MethodGet, "/clusters/eu/history", "cluster:detail"},
		{http.MethodGet, "/clusters/eu/yaml", "cluster:detail"},
		{http.MethodGet, "/clusters/eu/resource", "cluster:detail"},
		{http.MethodGet, "/shared/platform/vpc/history", "cluster:list"},
		{http.MethodGet, "/shared/platform/vpc/yaml", "cluster:list"},
		{http.MethodGet, "/shared/platform/vpc/resource", "cluster:list"},
		{http.MethodGet, "/pools/platform/web", "cluster:list"},
		{http.MethodGet, "/pools/platform/web/graph", "cluster:list"},
		{http.MethodGet, "/pools/platform/web/yaml", "cluster:list"},
		{http.MethodGet, "/rollouts", "cluster:list"},
		{http.MethodGet, "/rollouts/platform/r", "cluster:list"},
		{http.MethodPost, "/rollouts", "cluster:update"},
		{http.MethodPost, "/rollouts/platform/r/pause", "cluster:update"},
		{http.MethodPost, "/rollouts/platform/r/unpause", "cluster:update"},
		{http.MethodPost, "/rollouts/platform/r/resume", "cluster:update"},
		{http.MethodPost, "/rollouts/platform/r/terminate", "cluster:update"},
		{http.MethodGet, "/strategies", "cluster:list"},
		{http.MethodGet, "/strategies/platform/s", "cluster:list"},
		// What a step is given can be a password.
		{http.MethodGet, "/strategies/platform/s/steps", "cluster:update"},
		{http.MethodPost, "/strategies", "cluster:update"},
		{http.MethodPut, "/strategies/platform/s", "cluster:update"},
		{http.MethodDelete, "/strategies/platform/s", "cluster:update"},
		{http.MethodGet, "/step_types", "cluster:list"},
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

// rolloutCalls is what was asked of rollouts and strategies.
type rolloutCalls struct {
	service.ClusterInfraService
	acts    []string
	started []apisv1.StartClusterRolloutRequest
	err     error
}

func (r *rolloutCalls) ActOnClusterRollout(_ context.Context, namespace, name string, act apisv1.ClusterRolloutAct, step string) error {
	r.acts = append(r.acts, namespace+"/"+name+" "+string(act)+" "+step)
	return r.err
}

func (r *rolloutCalls) StartClusterRollout(_ context.Context, request apisv1.StartClusterRolloutRequest) (*apisv1.ClusterInfraRef, error) {
	r.started = append(r.started, request)
	if r.err != nil {
		return nil, r.err
	}
	return &apisv1.ClusterInfraRef{Name: "r-x", Namespace: "platform"}, nil
}

func (r *rolloutCalls) DeleteClusterRolloutStrategy(context.Context, string, string) error {
	return r.err
}

func TestRolloutRoutes(t *testing.T) {
	withSessions(t, parsingSessions{})
	refused := bcode.ErrSpokeClusterRefused.SetMessage("no step waits to be resumed")
	for name, tc := range map[string]struct {
		method, path, body string
		err                error
		status             int
		acts               []string
		started            int
		says               string
	}{
		"pause":                        {path: "/rollouts/platform/r/pause", body: `{}`, status: 200, acts: []string{"platform/r pause "}},
		"unpause":                      {path: "/rollouts/platform/r/unpause", body: `{}`, status: 200, acts: []string{"platform/r unpause "}},
		"terminate":                    {path: "/rollouts/platform/r/terminate", body: `{}`, status: 200, acts: []string{"platform/r terminate "}},
		"resume a step":                {path: "/rollouts/platform/r/resume", body: `{"step":"ask"}`, status: 200, acts: []string{"platform/r resume ask"}},
		"resume that KubeVela refuses": {path: "/rollouts/platform/r/resume", body: `{}`, status: 400, acts: []string{"platform/r resume "}, err: refused, says: "no step waits"},
		"an act with a bad body":       {path: "/rollouts/platform/r/resume", body: `{"step":1}`, status: 400},
		"start":                        {path: "/rollouts", body: `{"targetBlueprint":{"name":"llm"}}`, status: 200, started: 1, says: `"name": "r-x"`},
		"start with a bad body":        {path: "/rollouts", body: `{"steps":"all"}`, status: 400},
		"a strategy with a bad body":   {path: "/strategies", body: `{"steps":"all"}`, status: 400},
		"a change with a bad body":     {method: http.MethodPut, path: "/strategies/platform/s", body: `{"steps":"all"}`, status: 400},
		"delete a strategy in use":     {method: http.MethodDelete, path: "/strategies/platform/s", status: 409, err: bcode.ErrClusterRolloutStrategyInUse.SetMessage("r-1 needs it"), says: "r-1 needs it"},
	} {
		t.Run(name, func(t *testing.T) {
			svc := &rolloutCalls{err: tc.err}
			container := restful.NewContainer()
			container.Add((&clusterInfra{RbacService: passes{}, ClusterInfraService: svc}).GetWebServiceRoute())
			method := tc.method
			if method == "" {
				method = http.MethodPost
			}
			req := httptest.NewRequest(method, "/api/v1/cluster_infra"+tc.path, strings.NewReader(tc.body))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
			rec := httptest.NewRecorder()
			container.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			assert.Equal(t, tc.acts, svc.acts)
			assert.Len(t, svc.started, tc.started)
			assert.Contains(t, rec.Body.String(), tc.says)
		})
	}
}

// planesAsked is what was asked of planes.
type planesAsked struct {
	service.ClusterInfraService
	asked []string
	err   error
}

func (p *planesAsked) ClusterPlaneDetail(_ context.Context, name, plane string) (*apisv1.PlaneDetail, error) {
	p.asked = append(p.asked, "read "+name+" "+plane)
	return &apisv1.PlaneDetail{Name: plane}, p.err
}

func (p *planesAsked) SharedInfrastructurePlane(ctx context.Context, namespace, name, plane string) (*apisv1.PlaneDetail, error) {
	return p.ClusterPlaneDetail(ctx, namespace+"/"+name, plane)
}

func (p *planesAsked) ActOnClusterPlane(_ context.Context, name, plane string, act apisv1.PlaneWorkflowAct) error {
	p.asked = append(p.asked, string(act)+" "+name+" "+plane)
	return p.err
}

func (p *planesAsked) ActOnSharedInfrastructurePlane(ctx context.Context, namespace, name, plane string, act apisv1.PlaneWorkflowAct) error {
	return p.ActOnClusterPlane(ctx, namespace+"/"+name, plane, act)
}

func TestPlaneRoutes(t *testing.T) {
	withSessions(t, parsingSessions{})
	for path, where := range map[string]string{"/clusters/eu": "eu", "/shared/platform/vpc": "platform/vpc"} {
		for _, tc := range []struct {
			method, path, asked string
			err                 error
			status              int
		}{
			{http.MethodGet, "", "read", nil, 200},
			{http.MethodGet, "", "read", bcode.ErrPlaneNotOnCluster, 404},
			{http.MethodPost, "/workflow/resume", "resume", nil, 200},
			{http.MethodPost, "/workflow/restart", "restart", nil, 200},
			{http.MethodPost, "/workflow/terminate", "terminate", nil, 200},
			{http.MethodPost, "/workflow/resume", "resume", bcode.ErrPlaneWorkflowNotWaiting, 400},
		} {
			svc := &planesAsked{err: tc.err}
			container := restful.NewContainer()
			container.Add((&clusterInfra{RbacService: passes{}, ClusterInfraService: svc}).GetWebServiceRoute())
			req := httptest.NewRequest(tc.method, "/api/v1/cluster_infra"+path+"/planes/db"+tc.path, strings.NewReader("{}"))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
			rec := httptest.NewRecorder()
			container.ServeHTTP(rec, req)
			require.Equal(t, tc.status, rec.Code, rec.Body.String())
			assert.Equal(t, []string{tc.asked + " " + where + " db"}, svc.asked)
		}
	}
}

// resourcesRead is the resources that were asked for, by where.
type resourcesRead struct {
	service.ClusterInfraService
	asked map[string]apisv1.PlaneResourceRef
}

func (r *resourcesRead) ClusterResource(_ context.Context, name string, ref apisv1.PlaneResourceRef) (*apisv1.PlaneResourceDetail, error) {
	r.asked[name] = ref
	return &apisv1.PlaneResourceDetail{Resource: map[string]interface{}{"kind": ref.Kind}}, nil
}

func (r *resourcesRead) SharedInfrastructureResource(ctx context.Context, namespace, name string, ref apisv1.PlaneResourceRef) (*apisv1.PlaneResourceDetail, error) {
	return r.ClusterResource(ctx, namespace+"/"+name, ref)
}

func TestTheResourceAskedForIsInTheQuery(t *testing.T) {
	withSessions(t, parsingSessions{})
	for path, where := range map[string]string{"/clusters/eu": "eu", "/shared/platform/vpc": "platform/vpc"} {
		svc := &resourcesRead{asked: map[string]apisv1.PlaneResourceRef{}}
		container := restful.NewContainer()
		container.Add((&clusterInfra{RbacService: passes{}, ClusterInfraService: svc}).GetWebServiceRoute())
		req := httptest.NewRequest(http.MethodGet, "/api/v1/cluster_infra"+path+"/resource?apiVersion=apps%2Fv1&kind=Deployment&namespace=llm&name=api", nil)
		req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
		rec := httptest.NewRecorder()
		container.ServeHTTP(rec, req)
		require.Equal(t, 200, rec.Code, rec.Body.String())
		assert.Equal(t, map[string]apisv1.PlaneResourceRef{where: {APIVersion: "apps/v1", Kind: "Deployment", Namespace: "llm", Name: "api"}}, svc.asked)
		assert.JSONEq(t, `{"resource":{"kind":"Deployment"}}`, rec.Body.String())
	}
}
