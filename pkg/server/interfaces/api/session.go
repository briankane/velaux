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
	"time"

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"

	"github.com/kubevela/velaux/pkg/server/domain/model"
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
		Param(ws.PathParameter("projectName", "the project").DataType("string")).
		Returns(200, "OK", apis.SessionsResponse{}).
		Writes(apis.SessionsResponse{}))
	ws.Route(ws.POST("/{projectName}").To(s.assume).
		Doc("assume a role in the project: a session in each of its namespaces the role is in").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("projectName", "the project").DataType("string")).
		Reads(apis.AssumeRequest{}).
		Returns(200, "OK", apis.SessionsResponse{}).
		Writes(apis.SessionsResponse{}))
	ws.Route(ws.DELETE("/{projectName}").To(s.end).
		Doc("end the person's sessions in the project").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("projectName", "the project").DataType("string")).
		Returns(200, "OK", apis.SessionsResponse{}).
		Writes(apis.SessionsResponse{}))
	ws.Filter(authCheckFilter)
	return ws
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
	return ts.Sessions, u, nil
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
		out.Roles = append(out.Roles, apis.AssumableRole{Name: r.Name, Role: r.Role, Namespaces: r.Namespaces,
			MaxDuration: r.MaxDuration.String(), RequireReason: r.RequireReason})
	}
	for _, o := range open {
		out.Open = append(out.Open, apis.OpenSession{Namespace: o.Namespace, Role: o.Role, Name: o.Name, ExpiresAt: o.ExpiresAt})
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
			bcode.ReturnError(req, res, bcode.NewBcode(400, 400, "duration is not a Go duration, such as 30m"))
			return
		}
	}
	if _, err := ss.Assume(req.Request.Context(), u.Name, u.Groups, req.PathParameter("projectName"), body.Role, d, body.Reason); err != nil {
		bcode.ReturnError(req, res, bcode.NewBcode(403, 403, err.Error()))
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
