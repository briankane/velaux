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

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// appTemplateRoutes are the Library: the Application templates a project may install. An install writes the
// Application and deploys it, so it takes both permissions.
func (n *project) appTemplateRoutes(ws *restful.WebService, tags []string) {
	project := ws.PathParameter("projectName", "identifier of the project").DataType("string")
	name := ws.PathParameter("appTemplateName", "name of the template").DataType("string")
	const base = "/{projectName}/app_templates"

	ws.Route(ws.GET(base).To(n.listAppTemplates).
		Doc("list the Application templates a project may install").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(n.RbacService.CheckPerm("project/application", "list")).
		Param(project).
		Returns(200, "OK", apis.ListAppTemplatesResponse{}).
		Writes(apis.ListAppTemplatesResponse{}))

	ws.Route(ws.GET(base+"/{appTemplateName}").To(n.detailAppTemplate).
		Doc("what installing an Application template asks for").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(n.RbacService.CheckPerm("project/application", "list")).
		Param(project).Param(name).
		Param(ws.QueryParameter("version", "the version; empty is the newest release").DataType("string")).
		Returns(200, "OK", apis.AppTemplateDetail{}).
		Returns(404, "Not Found", bcode.Bcode{}).
		Writes(apis.AppTemplateDetail{}))

	ws.Route(ws.POST(base+"/{appTemplateName}/preview").To(n.previewAppTemplate).
		Doc("what an install would make, or why it is refused; nothing is written").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(n.RbacService.CheckPerm("project/application", "create")).
		Filter(n.RbacService.CheckPerm("project/application", "deploy")).
		Param(project).Param(name).
		Reads(apis.InstallAppTemplateRequest{}).
		Returns(200, "OK", apis.AppTemplatePreview{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.AppTemplatePreview{}))

	ws.Route(ws.POST(base+"/{appTemplateName}/install").To(n.installAppTemplate).
		Doc("make an Application from a template").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(n.RbacService.CheckPerm("project/application", "create")).
		Filter(n.RbacService.CheckPerm("project/application", "deploy")).
		Param(project).Param(name).
		Reads(apis.InstallAppTemplateRequest{}).
		Returns(200, "OK", apis.InstallAppTemplateResponse{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.InstallAppTemplateResponse{}))
}

func (n *project) listAppTemplates(req *restful.Request, res *restful.Response) {
	list, err := n.AppTemplateService.ListAppTemplates(req.Request.Context(), req.PathParameter("projectName"))
	answer(req, res, apis.ListAppTemplatesResponse{Templates: list}, err)
}

func (n *project) detailAppTemplate(req *restful.Request, res *restful.Response) {
	t, err := n.AppTemplateService.DetailAppTemplate(req.Request.Context(), req.PathParameter("projectName"), req.PathParameter("appTemplateName"),
		req.QueryParameter("version"))
	answer(req, res, t, err)
}

func (n *project) previewAppTemplate(req *restful.Request, res *restful.Response) {
	in, ok := installRequest(req, res)
	if !ok {
		return
	}
	out, err := n.AppTemplateService.PreviewAppTemplate(req.Request.Context(), req.PathParameter("projectName"), req.PathParameter("appTemplateName"), in)
	answer(req, res, out, err)
}

func (n *project) installAppTemplate(req *restful.Request, res *restful.Response) {
	in, ok := installRequest(req, res)
	if !ok {
		return
	}
	out, err := n.AppTemplateService.InstallAppTemplate(req.Request.Context(), req.PathParameter("projectName"), req.PathParameter("appTemplateName"), in)
	answer(req, res, out, err)
}

// installRequest reads the install asked for, answering one that is not valid itself.
func installRequest(req *restful.Request, res *restful.Response) (in apis.InstallAppTemplateRequest, ok bool) {
	err := req.ReadEntity(&in)
	if err == nil {
		err = validate.Struct(&in)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return in, false
	}
	return in, true
}

// madeFromTemplateRoutes are the template an application is made from. A change to it is written and deployed, so it takes both
// permissions.
func (c *application) madeFromTemplateRoutes(ws *restful.WebService, tags []string) {
	app := ws.PathParameter("appName", "identifier of the application").DataType("string")
	const base = "/{appName}/app_template"

	ws.Route(ws.GET(base).To(c.templateOfApplication).
		Doc("the template an application is made from, and the form that changes it").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(c.RbacService.CheckPerm("application", "detail")).
		Filter(c.appCheckFilter).
		Param(app).
		Param(ws.QueryParameter("version", "the version of the form; empty is the one the application runs").DataType("string")).
		Param(ws.QueryParameter("revision", "fill the form in with what this revision of the application had").DataType("string")).
		Returns(200, "OK", apis.ApplicationTemplateDetail{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.ApplicationTemplateDetail{}))

	ws.Route(ws.POST(base+"/preview").To(c.previewTemplateChange).
		Doc("what a new version or new parameters would change, or why they are refused; nothing is written").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(c.RbacService.CheckPerm("application", "update")).
		Filter(c.RbacService.CheckPerm("application", "deploy")).
		Filter(c.appCheckFilter).
		Param(app).
		Reads(apis.ChangeApplicationTemplateRequest{}).
		Returns(200, "OK", apis.ApplicationTemplateChange{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.ApplicationTemplateChange{}))

	ws.Route(ws.PUT(base).To(c.changeApplicationTemplate).
		Doc("move an application to a version of its template, or change its parameters").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(c.RbacService.CheckPerm("application", "update")).
		Filter(c.RbacService.CheckPerm("application", "deploy")).
		Filter(c.appCheckFilter).
		Param(app).
		Reads(apis.ChangeApplicationTemplateRequest{}).
		Returns(200, "OK", apis.InstallAppTemplateResponse{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.InstallAppTemplateResponse{}))
}

func (c *application) templateOfApplication(req *restful.Request, res *restful.Response) {
	app := req.Request.Context().Value(&apis.CtxKeyApplication).(*model.Application)
	out, err := c.AppTemplateService.TemplateOfApplication(req.Request.Context(), app, req.QueryParameter("version"), req.QueryParameter("revision"))
	answer(req, res, out, err)
}

func (c *application) previewTemplateChange(req *restful.Request, res *restful.Response) {
	in, ok := changeRequest(req, res)
	if !ok {
		return
	}
	app := req.Request.Context().Value(&apis.CtxKeyApplication).(*model.Application)
	out, err := c.AppTemplateService.PreviewTemplateChange(req.Request.Context(), app, in)
	answer(req, res, out, err)
}

func (c *application) changeApplicationTemplate(req *restful.Request, res *restful.Response) {
	in, ok := changeRequest(req, res)
	if !ok {
		return
	}
	app := req.Request.Context().Value(&apis.CtxKeyApplication).(*model.Application)
	out, err := c.AppTemplateService.ChangeApplicationTemplate(req.Request.Context(), app, in)
	answer(req, res, out, err)
}

// changeRequest reads the change asked for, answering one that is not valid itself.
func changeRequest(req *restful.Request, res *restful.Response) (in apis.ChangeApplicationTemplateRequest, ok bool) {
	err := req.ReadEntity(&in)
	if err == nil {
		err = validate.Struct(&in)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return in, false
	}
	return in, true
}
