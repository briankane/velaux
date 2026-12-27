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

	operationRoutes(ws, "/{envName}", tags, inEnvironment(ws, o.RbacService), func() service.OperationService { return o.OperationService })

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
	runRoutes(ws, c, tags, ofApp)
	inEnv := inEnvironment(ws, c.RbacService)
	operationRoutes(ws, "/{appName}/operations/{envName}", tags, func(b *restful.RouteBuilder, action string) {
		inEnv(b, action)
		ofApp(b)
	}, func() service.OperationService { return c.OperationService })
}

// runRoutes are the routes for running an Operation on the application.
func runRoutes(ws *restful.WebService, c *application, tags []string, ofApp func(*restful.RouteBuilder)) {
	appOf := func(req *restful.Request) *model.Application {
		return req.Request.Context().Value(&apis.CtxKeyApplication).(*model.Application)
	}
	mayCreate := func(b *restful.RouteBuilder) {
		b.Filter(c.RbacService.CheckPerm("operation", "create")).Metadata(restfulspec.KeyOpenAPITags, tags)
	}
	ws.Route(ws.GET("/{appName}/operation_templates").To(func(req *restful.Request, res *restful.Response) {
		list, err := c.OperationService.ListOperationTemplates(req.Request.Context(), appOf(req))
		answer(req, res, list, err)
	}).
		Doc("list the Operations the user may run on the application, by environment").
		Returns(200, "OK", apis.ListOperationTemplatesResponse{}).
		Writes(apis.ListOperationTemplatesResponse{}).Do(mayCreate, ofApp))
	ws.Route(ws.GET("/{appName}/operation_templates/{envName}/{templateName}").To(func(req *restful.Request, res *restful.Response) {
		detail, err := c.OperationService.DetailOperationTemplate(req.Request.Context(), appOf(req), req.PathParameter("envName"), req.PathParameter("templateName"), req.QueryParameter("component"))
		answer(req, res, detail, err)
	}).
		Doc("what running an Operation takes: its parameters, its steps and its clusters").
		Param(ws.PathParameter("envName", "the environment").DataType("string")).
		Param(ws.PathParameter("templateName", "the template's id").DataType("string")).
		Param(ws.QueryParameter("component", "the component to run it on, or none for the whole application").DataType("string")).
		Returns(200, "OK", apis.OperationTemplateDetail{}).
		Returns(404, "Not Found", bcode.Bcode{}).
		Writes(apis.OperationTemplateDetail{}).Do(mayCreate, ofApp))

	access := func(b *restful.RouteBuilder) {
		b.Param(ws.PathParameter("envName", "the environment").DataType("string")).
			Param(ws.PathParameter("templateName", "the template's id").DataType("string")).
			Param(ws.QueryParameter("component", "the component to run it on, or none for the whole application").DataType("string")).
			Returns(200, "OK", apis.OperationAccess{}).
			Returns(404, "Not Found", bcode.Bcode{}).
			Writes(apis.OperationAccess{})
	}
	ws.Route(ws.GET("/{appName}/operation_templates/{envName}/{templateName}/access").To(func(req *restful.Request, res *restful.Response) {
		found, err := c.OperationService.DetailOperationAccess(req.Request.Context(), appOf(req), req.PathParameter("envName"), req.PathParameter("templateName"), req.QueryParameter("component"))
		answer(req, res, found, err)
	}).
		Doc("what gives the template's own account the access it needs in the environment, and whether the user may grant it").
		Do(mayCreate, ofApp, access))
	ws.Route(ws.POST("/{appName}/operation_templates/{envName}/{templateName}/access").To(func(req *restful.Request, res *restful.Response) {
		var body apis.GrantOperationAccessRequest
		if err := req.ReadEntity(&body); err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		if err := validate.Struct(&body); err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		granted, err := c.OperationService.GrantOperationAccess(req.Request.Context(), appOf(req), req.PathParameter("envName"), req.PathParameter("templateName"), req.QueryParameter("component"), body.Revision)
		answer(req, res, granted, err)
	}).
		Doc("grant the template's own account that access, as the user").
		Reads(apis.GrantOperationAccessRequest{}).
		Returns(403, "The user may not grant it", bcode.Bcode{}).
		Returns(409, "It is no longer what the user was shown", bcode.Bcode{}).
		Do(mayCreate, ofApp, access))

	running := func(do func(*restful.Request, apis.RunOperationRequest) (interface{}, error)) restful.RouteFunction {
		return func(req *restful.Request, res *restful.Response) {
			var body apis.RunOperationRequest
			if err := req.ReadEntity(&body); err != nil {
				bcode.ReturnError(req, res, err)
				return
			}
			if err := validate.Struct(&body); err != nil {
				bcode.ReturnError(req, res, err)
				return
			}
			out, err := do(req, body)
			answer(req, res, out, err)
		}
	}
	ws.Route(ws.POST("/{appName}/operations").To(running(func(req *restful.Request, body apis.RunOperationRequest) (interface{}, error) {
		return c.OperationService.RunOperation(req.Request.Context(), appOf(req), body)
	})).
		Doc("run an Operation on the application").
		Reads(apis.RunOperationRequest{}).
		Returns(200, "OK", apis.OperationBase{}).
		Returns(400, "KubeVela refused it", bcode.Bcode{}).
		Writes(apis.OperationBase{}).Do(mayCreate, ofApp))
	ws.Route(ws.POST("/{appName}/operations/check").To(running(func(req *restful.Request, body apis.RunOperationRequest) (interface{}, error) {
		return c.OperationService.CheckOperation(req.Request.Context(), appOf(req), body)
	})).
		Doc("what KubeVela would say to an Operation, without running it").
		Reads(apis.RunOperationRequest{}).
		Returns(200, "OK", apis.OperationCheck{}).
		Writes(apis.OperationCheck{}).Do(mayCreate, ofApp))
}

// inEnvironment has a route to an Operation take the environment it is in, and ask VelaUX's roles for action on it.
func inEnvironment(ws *restful.WebService, rbac service.RBACService) func(*restful.RouteBuilder, string) {
	return func(b *restful.RouteBuilder, action string) {
		b.Param(ws.PathParameter("envName", "the environment").DataType("string")).Filter(rbac.CheckPerm("operation", action))
	}
}

// operationRoutes are the routes of one Operation, under prefix. guard is given each route with the action it is for. The
// service is asked for as each call comes, since it is injected after the routes are made.
func operationRoutes(ws *restful.WebService, prefix string, tags []string, guard func(*restful.RouteBuilder, string), svc func() service.OperationService) {
	one := func(b *restful.RouteBuilder) {
		b.Param(ws.PathParameter("operationName", "the Operation's name").DataType("string")).
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Returns(200, "OK", apis.OperationBase{}).
			Returns(404, "Not Found", bcode.Bcode{}).
			Writes(apis.OperationBase{})
	}
	guarded := func(action string) func(*restful.RouteBuilder) {
		return func(b *restful.RouteBuilder) { guard(b, action) }
	}
	ws.Route(ws.GET(prefix+"/{operationName}").To(func(req *restful.Request, res *restful.Response) {
		base, err := svc().DetailOperation(req.Request.Context(), req.PathParameter("appName"), req.PathParameter("envName"), req.PathParameter("operationName"))
		answer(req, res, base, err)
	}).
		Doc("one Operation, and what the user may do to it").
		Do(guarded("detail"), one))

	ws.Route(ws.GET(prefix+"/{operationName}/logs").To(func(req *restful.Request, res *restful.Response) {
		logs, err := svc().GetOperationStepLogs(req.Request.Context(), req.PathParameter("appName"), req.PathParameter("envName"), req.PathParameter("operationName"),
			req.QueryParameter("cluster"), req.QueryParameter("step"))
		answer(req, res, logs, err)
	}).
		Doc("what a step of the Operation logged, as far as the user may read it").
		Param(ws.QueryParameter("cluster", "the cluster whose workflow has the step").DataType("string").Required(true)).
		Param(ws.QueryParameter("step", "the step, or a pass of a loop").DataType("string").Required(true)).
		Do(guarded("detail"), one).
		Returns(200, "OK", apis.OperationStepLogs{}).
		Writes(apis.OperationStepLogs{}))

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
		ws.Route(ws.POST(prefix+"/{operationName}/"+string(action)).To(func(req *restful.Request, res *restful.Response) {
			acting(action, req, res, func(asked v2alpha1.OperationRequest) (interface{}, error) {
				return svc().ActOnOperation(req.Request.Context(), req.PathParameter("appName"), req.PathParameter("envName"), req.PathParameter("operationName"), asked)
			})
		}).
			Doc("ask KubeVela to "+string(action)+" the Operation").
			Reads(apis.OperationActionRequest{}).
			Returns(400, "KubeVela refused it", bcode.Bcode{}).
			Do(guarded(string(action)), one))
	}
	ws.Route(ws.POST(prefix+"/{operationName}/check_restart").To(func(req *restful.Request, res *restful.Response) {
		acting(v2alpha1.OperationActionRestart, req, res, func(asked v2alpha1.OperationRequest) (interface{}, error) {
			return svc().CheckRestart(req.Request.Context(), req.PathParameter("appName"), req.PathParameter("envName"), req.PathParameter("operationName"), asked)
		})
	}).
		Doc("what KubeVela would say to a restart of the Operation, without asking for it").
		Reads(apis.OperationActionRequest{}).
		Do(guarded(string(v2alpha1.OperationActionRestart)), one).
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
