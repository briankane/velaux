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
	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// operation is the API for KubeVela's Operations across a project's applications. An application's own are under it, where
// a role over that one application reaches them.
type operation struct {
	RbacService      service.RBACService      `inject:""`
	OperationService service.OperationService `inject:""`
}

// NewOperation is the API for Operations.
func NewOperation() Interface {
	return &operation{}
}

func (o *operation) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix+"/operations").
		Consumes(restful.MIME_XML, restful.MIME_JSON).
		Produces(restful.MIME_JSON, restful.MIME_XML).
		Doc("api for Operations")
	tags := []string{"operation"}

	ws.Route(ws.GET("/").To(o.list).
		Doc("list the Operations of a project, or of every project the user is in").
		// The handler lists only the projects the user may list Operations in.
		Filter(KeyMayList(o.RbacService, "operation")).
		Param(ws.QueryParameter("project", "the project").DataType("string")).
		Param(ws.QueryParameter("env", "the environment").DataType("string")).
		Param(ws.QueryParameter("status", "the phase").DataType("string")).
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.ListOperationsResponse{}).
		Writes(apis.ListOperationsResponse{}))

	operationRoutes(ws, "", tags, o.RbacService, func(b *restful.RouteBuilder) {}, func() service.OperationService { return o.OperationService })

	ws.Filter(authCheckFilter)
	return ws
}

// initApplicationOperationRoutes are the routes of one application's Operations.
func initApplicationOperationRoutes(ws *restful.WebService, c *application) {
	tags := []string{"operation"}
	ofApp := func(b *restful.RouteBuilder) {
		b.Filter(c.appCheckFilter).Param(ws.PathParameter("appName", "identifier of the application").DataType("string"))
	}
	ws.Route(ws.GET("/{appName}/operations").To(c.listOperations).
		Doc("list the Operations that ran against the application").
		Filter(c.RbacService.CheckPerm("operation", "list")).
		Param(ws.QueryParameter("env", "the environment").DataType("string")).
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.ListOperationsResponse{}).
		Writes(apis.ListOperationsResponse{}).Do(ofApp))
	operationRoutes(ws, "/{appName}/operations", tags, c.RbacService, ofApp, func() service.OperationService { return c.OperationService })
}

// operationRoutes are the routes of one Operation, under prefix. The service is asked for as each call comes, since it is
// injected after the routes are made.
func operationRoutes(ws *restful.WebService, prefix string, tags []string, rbac service.RBACService, scope func(*restful.RouteBuilder), svc func() service.OperationService) {
	one := func(b *restful.RouteBuilder) {
		b.Param(ws.PathParameter("envName", "the environment").DataType("string")).
			Param(ws.PathParameter("operationName", "the Operation's name").DataType("string")).
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Returns(200, "OK", apis.OperationBase{}).
			Returns(404, "Not Found", bcode.Bcode{}).
			Writes(apis.OperationBase{})
	}
	ws.Route(ws.GET(prefix+"/{envName}/{operationName}").To(func(req *restful.Request, res *restful.Response) {
		base, err := svc().DetailOperation(req.Request.Context(), req.PathParameter("appName"), req.PathParameter("envName"), req.PathParameter("operationName"))
		answer(req, res, base, err)
	}).
		Doc("one Operation, and what the user may do to it").
		Filter(rbac.CheckPerm("operation", "detail")).Do(scope, one))

	acting := func(action v2alpha1.OperationAction, req *restful.Request, res *restful.Response, do func(v2alpha1.OperationRequest) (interface{}, error)) {
		var body apis.OperationActionRequest
		if err := req.ReadEntity(&body); err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		out, err := do(v2alpha1.OperationRequest{Action: action, Cluster: body.Cluster, Step: body.Step, Only: body.Only,
			FailedOnly: body.FailedOnly, RefreshInputs: body.RefreshInputs, Force: body.Force})
		answer(req, res, out, err)
	}
	for _, action := range service.OperationActions {
		ws.Route(ws.POST(prefix+"/{envName}/{operationName}/"+string(action)).To(func(req *restful.Request, res *restful.Response) {
			acting(action, req, res, func(asked v2alpha1.OperationRequest) (interface{}, error) {
				return svc().ActOnOperation(req.Request.Context(), req.PathParameter("appName"), req.PathParameter("envName"), req.PathParameter("operationName"), asked)
			})
		}).
			Doc("ask KubeVela to "+string(action)+" the Operation").
			Reads(apis.OperationActionRequest{}).
			Returns(400, "KubeVela refused it", bcode.Bcode{}).
			Filter(rbac.CheckPerm("operation", string(action))).Do(scope, one))
	}
	ws.Route(ws.POST(prefix+"/{envName}/{operationName}/check_restart").To(func(req *restful.Request, res *restful.Response) {
		acting(v2alpha1.OperationActionRestart, req, res, func(asked v2alpha1.OperationRequest) (interface{}, error) {
			return svc().CheckRestart(req.Request.Context(), req.PathParameter("appName"), req.PathParameter("envName"), req.PathParameter("operationName"), asked)
		})
	}).
		Doc("what KubeVela would say to a restart of the Operation, without asking for it").
		Reads(apis.OperationActionRequest{}).
		Filter(rbac.CheckPerm("operation", string(v2alpha1.OperationActionRestart))).Do(scope, one).
		Returns(200, "OK", apis.RestartCheck{}).
		Writes(apis.RestartCheck{}))
}

func (o *operation) list(req *restful.Request, res *restful.Response) {
	list, err := o.OperationService.ListOperations(req.Request.Context(), apis.ListOperationOptions{
		Project: req.QueryParameter("project"), Env: req.QueryParameter("env"), Status: req.QueryParameter("status"),
	})
	answer(req, res, list, err)
}

func (c *application) listOperations(req *restful.Request, res *restful.Response) {
	app := req.Request.Context().Value(&apis.CtxKeyApplication).(*model.Application)
	list, err := c.OperationService.ListApplicationOperations(req.Request.Context(), app, req.QueryParameter("env"))
	answer(req, res, list, err)
}

// answer writes what a service gave, or why it did not.
func answer(req *restful.Request, res *restful.Response, body interface{}, err error) {
	if err == nil {
		err = res.WriteEntity(body)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
	}
}
