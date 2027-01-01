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
	"slices"
	"time"

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"

	accessv1alpha1 "github.com/oam-dev/kubevela/apis/access.oam.dev/v1alpha1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// session opens KEP-2.37 sessions in a project for the signed-in person. Any signed-in person may ask: the hub
// decides who may assume what, as it does for the CLI.
type session struct {
	Store datastore.DataStore `inject:"datastore"`
}

// NewSession is the sessions API.
func NewSession() Interface {
	return &session{}
}

func (s *session) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix + "/sessions").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON).
		Doc("sessions holding a project role, under Tenants that give no standing roles")
	tags := []string{"session"}
	ws.Route(ws.GET("/{projectName}").To(s.list).
		Doc("the roles the person may assume in the project, and their open sessions").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("projectName", "the project, "+tenancy.HubRoles+" for the roles over the whole hub, or "+tenancy.EveryProject+" for all of them").DataType("string")).
		Returns(200, "OK", apis.SessionsResponse{}).
		Writes(apis.SessionsResponse{}))
	ws.Route(ws.POST("/{projectName}").To(s.assume).
		Doc("assume a role in the project: a session in each of its namespaces the role is in").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("projectName", "the project, or "+tenancy.HubRoles+" for the roles over the whole hub").DataType("string")).
		Reads(apis.AssumeRequest{}).
		Returns(200, "OK", apis.SessionsResponse{}).
		Writes(apis.SessionsResponse{}))
	ws.Route(ws.DELETE("/{projectName}").To(s.end).
		Doc("end the person's sessions in the project").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("projectName", "the project, "+tenancy.HubRoles+" for the roles over the whole hub, or "+tenancy.EveryProject+" for all of them").DataType("string")).
		Returns(200, "OK", apis.SessionsResponse{}).
		Writes(apis.SessionsResponse{}))
	ws.Filter(authCheckFilter)
	return ws
}

// approvals answers assumptions waiting for approval. Any signed-in person may ask: the list holds only what the hub
// lets them approve, and the hub counts an answer only from an approver.
type approvals struct {
	Store datastore.DataStore `inject:"datastore"`
}

func (a *approvals) who(req *restful.Request) (*tenancy.Sessions, *model.User, error) {
	return (&session{Store: a.Store}).who(req)
}

// NewApprovals is the approvals API.
func NewApprovals() Interface {
	return &approvals{}
}

func (a *approvals) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix + "/approvals").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON).
		Doc("assumptions waiting for the person's approval")
	tags := []string{"session"}
	ws.Route(ws.GET("").To(a.list).
		Doc("the assumptions waiting for the person's answer, and the open sessions of others they may end").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.ApprovalsResponse{}).
		Writes(apis.ApprovalsResponse{}))
	ws.Route(ws.POST("/{requestID}").To(a.decide).
		Doc("approve or deny an assumption").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("requestID", "the request").DataType("string")).
		Reads(apis.DecideRequest{}).
		Returns(200, "OK", apis.ApprovalsResponse{}).
		Writes(apis.ApprovalsResponse{}))
	ws.Route(ws.DELETE("/{requestID}").To(a.end).
		Doc("end an open session of somebody else's").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("requestID", "the open session").DataType("string")).
		Returns(200, "OK", apis.ApprovalsResponse{}).
		Writes(apis.ApprovalsResponse{}))
	ws.Filter(authCheckFilter)
	return ws
}

func (a *approvals) response(req *restful.Request, ss *tenancy.Sessions, u *model.User) (*apis.ApprovalsResponse, error) {
	requests, err := ss.Requests(req.Request.Context(), u.Name, u.Groups)
	if err != nil {
		return nil, err
	}
	open, err := ss.Ending(req.Request.Context(), u.Name, u.Groups)
	if err != nil {
		return nil, err
	}
	return &apis.ApprovalsResponse{Requests: approvalRequests(requests), Open: approvalRequests(open)}, nil
}

func approvalRequests(all []tenancy.Request) []apis.ApprovalRequest {
	out := make([]apis.ApprovalRequest, 0, len(all))
	for _, r := range all {
		next := apis.ApprovalRequest{ID: r.ID, Project: r.Project, User: r.User, Role: r.Role,
			Reason: r.Reason, Exemption: r.Exemption, Message: r.Message, Asked: r.Asked}
		if at := r.ExpiresAt; !at.IsZero() {
			next.ExpiresAt = &at
		}
		out = append(out, next)
	}
	return out
}

func (a *approvals) list(req *restful.Request, res *restful.Response) {
	ss, u, err := a.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	out, err := a.response(req, ss, u)
	write(req, res, out, err)
}

func (a *approvals) decide(req *restful.Request, res *restful.Response) {
	ss, u, err := a.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	var body apis.DecideRequest
	if err := req.ReadEntity(&body); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	d := accessv1alpha1.Decision(body.Decision)
	if d != accessv1alpha1.DecisionApprove && d != accessv1alpha1.DecisionDeny {
		bcode.ReturnError(req, res, refusal(400, "decision is Approve or Deny"))
		return
	}
	if err := ss.Decide(req.Request.Context(), u.Name, u.Groups, req.PathParameter("requestID"), d); err != nil {
		bcode.ReturnError(req, res, refusal(403, err.Error()))
		return
	}
	out, err := a.response(req, ss, u)
	write(req, res, out, err)
}

func (a *approvals) end(req *restful.Request, res *restful.Response) {
	ss, u, err := a.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	whose, err := ss.EndFor(req.Request.Context(), u.Name, u.Groups, req.PathParameter("requestID"))
	if err != nil {
		bcode.ReturnError(req, res, refusal(403, err.Error()))
		return
	}
	(&session{Store: a.Store}).forget(whose)
	out, err := a.response(req, ss, u)
	write(req, res, out, err)
}

func (s *session) who(req *restful.Request) (*tenancy.Sessions, *model.User, error) {
	ts, ok := s.Store.(*tenancy.Store)
	if !ok || ts.Sessions == nil {
		return nil, nil, bcode.ErrNotFound
	}
	name, _ := req.Request.Context().Value(&apis.CtxKeyUser).(string)
	u := &model.User{Name: name}
	if err := s.Store.Get(req.Request.Context(), u); err != nil {
		return nil, nil, bcode.ErrUnauthorized
	}
	return ts.Sessions, onHub(req, s.Store, u), nil
}

// onHub is u under the name and groups the hub knows them by, for asking it what they may do. It is never saved.
func onHub(req *restful.Request, store datastore.DataStore, u *model.User) *model.User {
	known := *u
	known.Name, known.Groups = service.OnHub(req.Request.Context(), store, u)
	return &known
}

// forget drops the person's cached roles, which their sessions change.
func (s *session) forget(user string) {
	if ts, ok := s.Store.(*tenancy.Store); ok && ts.Asker != nil {
		ts.Asker.Forget(user)
	}
}

func (s *session) response(req *restful.Request, ss *tenancy.Sessions, u *model.User) (*apis.SessionsResponse, error) {
	ctx, project := req.Request.Context(), req.PathParameter("projectName")
	standing, err := ss.StandingGrants(ctx, project)
	if err != nil {
		return nil, err
	}
	roles, err := ss.Assumable(ctx, u.Name, u.Groups, project)
	if err != nil {
		return nil, err
	}
	open, err := ss.Open(ctx, u.Name, project)
	if err != nil {
		return nil, err
	}
	out := &apis.SessionsResponse{StandingGrants: standing}
	for _, r := range roles {
		out.Roles = append(out.Roles, apis.AssumableRole{Name: r.Name, Project: r.Project, Role: r.Role, Namespaces: r.Namespaces,
			MaxDuration: r.MaxDuration.String(), RequireReason: r.RequireReason, RequireApproval: r.RequireApproval, Limited: r.Limited})
	}
	for _, o := range open {
		os := apis.OpenSession{Project: o.Project, Namespace: o.Namespace, Role: o.Role, Name: o.Name, Phase: string(o.Phase), Message: o.Message}
		if !o.ExpiresAt.IsZero() {
			exp := o.ExpiresAt
			os.ExpiresAt = &exp
		}
		out.Open = append(out.Open, os)
	}
	return out, nil
}

func (s *session) list(req *restful.Request, res *restful.Response) {
	ss, u, err := s.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	out, err := s.response(req, ss, u)
	write(req, res, out, err)
}

func (s *session) assume(req *restful.Request, res *restful.Response) {
	ss, u, err := s.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	var body apis.AssumeRequest
	if err := req.ReadEntity(&body); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	d := 30 * time.Minute
	if body.Duration != "" {
		if d, err = time.ParseDuration(body.Duration); err != nil {
			bcode.ReturnError(req, res, refusal(400, "duration is not a Go duration, such as 30m"))
			return
		}
	}
	if _, err := ss.Assume(req.Request.Context(), u.Name, u.Groups, req.PathParameter("projectName"), body.Role, d, body.Reason, body.Exemption); err != nil {
		bcode.ReturnError(req, res, refusal(403, err.Error()))
		return
	}
	s.forget(u.Name)
	out, err := s.response(req, ss, u)
	write(req, res, out, err)
}

func (s *session) end(req *restful.Request, res *restful.Response) {
	ss, u, err := s.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	if err := ss.End(req.Request.Context(), u.Name, u.Groups, req.PathParameter("projectName")); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	s.forget(u.Name)
	out, err := s.response(req, ss, u)
	write(req, res, out, err)
}

// tenants lists the tenants a person may switch to. The list only narrows what VelaUX shows; the hub's RBAC decides.
type tenants struct {
	Store datastore.DataStore `inject:"datastore"`
}

// NewTenants is the tenants API.
func NewTenants() Interface {
	return &tenants{}
}

func (t *tenants) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix + "/tenants").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON).
		Doc("the tenants a person may switch to")
	ws.Route(ws.GET("").To(t.list).
		Doc("the tenants a person may switch to").
		Metadata(restfulspec.KeyOpenAPITags, []string{"tenant"}).
		Returns(200, "OK", apis.TenantsResponse{}).
		Writes(apis.TenantsResponse{}))
	ws.Filter(authCheckFilter)
	return ws
}

func (t *tenants) list(req *restful.Request, res *restful.Response) {
	out := &apis.TenantsResponse{Tenants: []apis.TenantBase{}}
	ts, ok := t.Store.(*tenancy.Store)
	if !ok {
		write(req, res, out, nil)
		return
	}
	name, _ := req.Request.Context().Value(&apis.CtxKeyUser).(string)
	u := &model.User{Name: name}
	if err := t.Store.Get(req.Request.Context(), u); err != nil {
		bcode.ReturnError(req, res, bcode.ErrUnauthorized)
		return
	}
	u = onHub(req, t.Store, u)
	found, err := ts.Tenants(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole))
	for _, f := range found {
		out.Tenants = append(out.Tenants, apis.TenantBase{Name: f.Name, Alias: f.Alias, Path: f.Path, Projects: f.Projects, Platform: f.Platform,
			AllowedDestinations: f.AllowedDestinations, HubOnly: f.HubOnly})
	}
	write(req, res, out, err)
}

// refusal is an error for one request; bcode.NewBcode registers a business code once, for package-level codes.
func refusal(status int32, message string) *bcode.Bcode {
	return &bcode.Bcode{HTTPCode: status, BusinessCode: status, Message: message}
}
