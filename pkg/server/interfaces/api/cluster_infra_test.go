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
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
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
		{http.MethodDelete, "/clusters/eu", "cluster:delete"},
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
		{http.MethodPost, "/pools", "cluster:create"},
		{http.MethodGet, "/pools/platform/web/spec", "cluster:update"},
		{http.MethodPut, "/pools/platform/web/spec", "cluster:update"},
		{http.MethodDelete, "/pools/platform/web", "cluster:delete"},
		{http.MethodPost, "/shared", "cluster:create"},
		{http.MethodGet, "/shared/platform/vpc/spec", "cluster:update"},
		{http.MethodPut, "/shared/platform/vpc/spec", "cluster:update"},
		{http.MethodDelete, "/shared/platform/vpc", "cluster:delete"},
		{http.MethodGet, "/credential_providers", "cluster:list"},
		{http.MethodGet, "/clusters/eu/operations", "cluster:detail"},
		{http.MethodGet, "/clusters/eu/operations/drain-1", "cluster:detail"},
		{http.MethodPost, "/clusters/eu/operations", "cluster:operate"},
		{http.MethodPost, "/clusters/eu/operations/check", "cluster:operate"},
		{http.MethodPost, "/clusters/eu/operations/drain-1/approve", "cluster:operate"},
		{http.MethodPost, "/clusters/eu/operations/drain-1/check_restart", "cluster:operate"},
		{http.MethodGet, "/clusters/eu/operation_templates", "cluster:operate"},
		{http.MethodGet, "/clusters/eu/operation_templates/vela-system.drain", "cluster:operate"},
		{http.MethodGet, "/pools/platform/web/operations", "cluster:list"},
		{http.MethodGet, "/pools/platform/web/operations/drain-1", "cluster:list"},
		{http.MethodPost, "/pools/platform/web/operations", "cluster:operate"},
		{http.MethodGet, "/pools/platform/web/operation_templates", "cluster:operate"},
		{http.MethodGet, "/shared/platform/vpc/operations", "cluster:list"},
		{http.MethodPost, "/shared/platform/vpc/operations/check-1/terminate", "cluster:operate"},
		{http.MethodGet, "/clusters/eu/history", "cluster:detail"},
		{http.MethodGet, "/clusters/eu/yaml", "cluster:detail"},
		{http.MethodGet, "/clusters/eu/resource", "cluster:detail"},
		{http.MethodPost, "/rollouts/preview", "cluster:list"},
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
		{http.MethodPost, "/steps/check", "cluster:update"},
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

// setupsAsked is what was asked of pools and shared infrastructure.
type setupsAsked struct {
	service.ClusterInfraService
	asked []string
	err   error
}

func (p *setupsAsked) see(verb string, of service.ClusterSetupKind, at ...string) error {
	p.asked = append(p.asked, verb+" "+string(of)+" "+strings.Join(at, "/"))
	return p.err
}

func (p *setupsAsked) ClusterSetup(_ context.Context, of service.ClusterSetupKind, namespace, name string) (*apisv1.ClusterSetupToEdit, error) {
	return &apisv1.ClusterSetupToEdit{Version: "a"}, p.see("read", of, namespace, name)
}

func (p *setupsAsked) CreateClusterSetup(_ context.Context, of service.ClusterSetupKind, r apisv1.CreateClusterSetupRequest) (*apisv1.ClusterInfraRef, error) {
	return &apisv1.ClusterInfraRef{Name: r.Name}, p.see("create", of, r.Namespace, r.Name, r.Labels["region"], string(r.Spec))
}

func (p *setupsAsked) EditClusterSetup(_ context.Context, of service.ClusterSetupKind, namespace, name string, r apisv1.EditClusterSetupRequest) (*apisv1.ClusterSpecVersion, error) {
	return &apisv1.ClusterSpecVersion{Version: "b"}, p.see("edit", of, namespace, name, r.Version, string(r.Spec))
}

func (p *setupsAsked) DeleteClusterSetup(_ context.Context, of service.ClusterSetupKind, namespace, name string, deleteData bool) error {
	if deleteData {
		return p.see("delete with data", of, namespace, name)
	}
	return p.see("delete", of, namespace, name)
}

// onlyTo lets a request through that asks for one of the actions.
type onlyTo struct {
	service.RBACService
	actions []string
}

func (o onlyTo) CheckPerm(_ string, actions ...string) func(*restful.Request, *restful.Response, *restful.FilterChain) {
	return func(req *restful.Request, res *restful.Response, chain *restful.FilterChain) {
		if !slices.Contains(o.actions, actions[0]) {
			bcode.ReturnError(req, res, bcode.ErrForbidden)
			return
		}
		chain.ProcessFilter(req, res)
	}
}

func TestSetupRoutes(t *testing.T) {
	withSessions(t, parsingSessions{})
	for _, of := range []string{"pools", "shared"} {
		for name, tc := range map[string]struct {
			method, path, body, may, asked string
			err                            error
			status                         int
		}{
			"read":                    {method: http.MethodGet, path: "/platform/web/spec", may: "update", asked: "read " + of + " platform/web", status: 200},
			"create":                  {method: http.MethodPost, body: `{"namespace":"platform","name":"web","labels":{"region":"eu"},"spec":{"a":1}}`, may: "create", asked: "create " + of + ` platform/web/eu/{"a":1}`, status: 200},
			"edit":                    {method: http.MethodPut, path: "/platform/web/spec", body: `{"version":"a","spec":{}}`, may: "update", asked: "edit " + of + " platform/web/a/{}", status: 200},
			"edit what somebody else": {method: http.MethodPut, path: "/platform/web/spec", body: `{"version":"a","spec":{}}`, may: "update", asked: "edit " + of + " platform/web/a/{}", err: bcode.ErrClusterSpecChanged, status: 409},
			"edit with no JSON":       {method: http.MethodPut, path: "/platform/web/spec", body: `{`, may: "update", status: 400},
			"delete":                  {method: http.MethodDelete, path: "/platform/web", may: "delete", asked: "delete " + of + " platform/web", status: 200},
			"delete with data":        {method: http.MethodDelete, path: "/platform/web?deleteData=true", may: "delete", asked: "delete with data " + of + " platform/web", status: 200},
			"delete what has data":    {method: http.MethodDelete, path: "/platform/web", may: "delete", asked: "delete " + of + " platform/web", err: bcode.ErrClusterHasData, status: 409},
		} {
			for _, allowed := range []bool{true, false} {
				t.Run(fmt.Sprint(of, " ", name, " ", allowed), func(t *testing.T) {
					actions := slices.DeleteFunc([]string{"list", "detail", "create", "update", "delete"}, func(a string) bool { return a == tc.may && !allowed })
					svc := &setupsAsked{err: tc.err}
					container := restful.NewContainer()
					container.Add((&clusterInfra{RbacService: onlyTo{actions: actions}, ClusterInfraService: svc}).GetWebServiceRoute())
					req := httptest.NewRequest(tc.method, "/api/v1/cluster_infra/"+of+tc.path, strings.NewReader(tc.body))
					req.Header.Set("Content-Type", "application/json")
					req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
					rec := httptest.NewRecorder()
					container.ServeHTTP(rec, req)
					if !allowed {
						assert.Equal(t, 403, rec.Code)
						assert.Empty(t, svc.asked)
						return
					}
					require.Equal(t, tc.status, rec.Code, rec.Body.String())
					assert.Equal(t, tc.asked, strings.Join(svc.asked, "; "))
				})
			}
		}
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

func TestAnIfIsCheckedAsKubeVelaWould(t *testing.T) {
	withSessions(t, parsingSessions{})
	container := restful.NewContainer()
	container.Add((&clusterInfra{RbacService: passes{}}).GetWebServiceRoute())
	const steps = `"steps":[{"name":"canary","type":"roll-clusters"},{"name":"undo","type":"undo-rollout","if":%q},{"name":"after","type":"x","properties":{"component":"web"}}]`
	for _, c := range []struct{ of, cond, says string }{
		{"", "status.canary.failed", ""},
		{"", "status.web.failed", ""},
		{"", "failure()", `reference "failure" not found: write status.canary.failed for whether that step failed, or always`},
		{"", "status.after.failed", "no step called after runs before it"},
		{"", "$(steps.canary.failed)", ""},
		{"", "$(status.canary.failed)", "status"},
		{`"plane":true,`, `"$(context.cluster.name)" == "eu"`, ""},
		{`"plane":true,`, "status.after.failed", "no step called after runs before it"},
		{`"plane":true,"mode":"DAG",`, "status.after.failed", ""},
	} {
		req := httptest.NewRequest(http.MethodPost, versionPrefix+"/cluster_infra/steps/check", strings.NewReader("{"+c.of+fmt.Sprintf(steps, c.cond)+"}"))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+accessToken(t, "admin", time.Now().Add(time.Hour)))
		res := httptest.NewRecorder()
		container.ServeHTTP(res, req)
		require.Equal(t, http.StatusOK, res.Code, res.Body.String())
		var got apisv1.CheckStepsResponse
		require.NoError(t, json.Unmarshal(res.Body.Bytes(), &got))
		if c.says == "" {
			require.Empty(t, got.Problems, c.cond)
			continue
		}
		require.Len(t, got.Problems, 1, c.cond)
		require.Equal(t, "undo", got.Problems[0].Step)
		require.Contains(t, got.Problems[0].Message, c.says)
	}
}
