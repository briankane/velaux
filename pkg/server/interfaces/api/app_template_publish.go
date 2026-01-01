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

	"github.com/kubevela/velaux/pkg/server/domain/service"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// publishedTemplates is the Platform's side of Application templates: what the hub has, and publishing more from a registry.
// Who may install one is changed where all of a Tenant's access is.
type publishedTemplates struct {
	RbacService        service.RBACService        `inject:""`
	AppTemplateService service.AppTemplateService `inject:""`
}

// NewPublishedTemplates is the API for the hub's Application templates.
func NewPublishedTemplates() Interface { return &publishedTemplates{} }

func (p *publishedTemplates) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix+"/app_templates").
		Consumes(restful.MIME_XML, restful.MIME_JSON).
		Produces(restful.MIME_JSON, restful.MIME_XML).
		Doc("api for the Application templates on the hub")
	tags := []string{"app_template"}

	ws.Route(ws.GET("/").To(p.list).
		Filter(p.RbacService.CheckPerm("appTemplate", "list")).
		Doc("list the hub's Application templates, who may install each and how many are installed").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.ListPublishedAppTemplatesResponse{}).
		Writes(apis.ListPublishedAppTemplatesResponse{}))

	ws.Route(ws.GET("/{appTemplateName}").To(p.detail).
		Filter(p.RbacService.CheckPerm("appTemplate", "detail")).
		Doc("a template's versions, and what is made from it").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("appTemplateName", "name of the template").DataType("string")).
		Returns(200, "OK", apis.PublishedAppTemplateDetail{}).
		Returns(404, "Not Found", bcode.Bcode{}).
		Writes(apis.PublishedAppTemplateDetail{}))

	ws.Route(ws.POST("/check").To(p.check).
		Filter(p.RbacService.CheckPerm("appTemplate", "create")).
		Doc("what publishing a version from a registry would do; nothing is written").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Reads(apis.PublishAppTemplateRequest{}).
		Returns(200, "OK", apis.AppTemplatePublishCheck{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.AppTemplatePublishCheck{}))

	ws.Route(ws.POST("/").To(p.publish).
		Filter(p.RbacService.CheckPerm("appTemplate", "create")).
		Doc("publish a version of a template from a registry").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Reads(apis.PublishAppTemplateRequest{}).
		Returns(200, "OK", apis.PublishAppTemplateResponse{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.PublishAppTemplateResponse{}))

	ws.Filter(authCheckFilter)
	return ws
}

// templateRegistries lists what registries hold, apart from the hub's templates so that no template's name can be taken for one.
type templateRegistries struct {
	RbacService        service.RBACService        `inject:""`
	AppTemplateService service.AppTemplateService `inject:""`
}

// NewTemplateRegistries is the API for the Application templates in registries.
func NewTemplateRegistries() Interface { return &templateRegistries{} }

func (p *templateRegistries) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix+"/app_template_registries").
		Consumes(restful.MIME_XML, restful.MIME_JSON).
		Produces(restful.MIME_JSON, restful.MIME_XML).
		Doc("api for the Application templates in registries")
	tags := []string{"app_template"}

	ws.Route(ws.GET("/").To(p.list).
		Filter(p.RbacService.CheckPerm("appTemplate", "create")).
		Doc("name the registries templates can be published from").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.ListAppTemplateRegistriesResponse{}).
		Writes(apis.ListAppTemplateRegistriesResponse{}))

	ws.Route(ws.GET("/{registryName}").To(p.templates).
		Filter(p.RbacService.CheckPerm("appTemplate", "create")).
		Doc("list the templates in a registry").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("registryName", "name of the registry").DataType("string")).
		Returns(200, "OK", apis.ListRegistryAppTemplatesResponse{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.ListRegistryAppTemplatesResponse{}))

	ws.Filter(authCheckFilter)
	return ws
}

func (p *publishedTemplates) list(req *restful.Request, res *restful.Response) {
	list, err := p.AppTemplateService.ListPublishedAppTemplates(req.Request.Context())
	answer(req, res, apis.ListPublishedAppTemplatesResponse{Templates: list}, err)
}

func (p *publishedTemplates) detail(req *restful.Request, res *restful.Response) {
	out, err := p.AppTemplateService.DetailPublishedAppTemplate(req.Request.Context(), req.PathParameter("appTemplateName"))
	answer(req, res, out, err)
}

func publishRequest(req *restful.Request) (apis.PublishAppTemplateRequest, error) {
	var body apis.PublishAppTemplateRequest
	err := req.ReadEntity(&body)
	if err == nil {
		err = validate.Struct(&body)
	}
	return body, err
}

func (p *publishedTemplates) check(req *restful.Request, res *restful.Response) {
	body, err := publishRequest(req)
	var out *apis.AppTemplatePublishCheck
	if err == nil {
		out, err = p.AppTemplateService.CheckAppTemplatePublish(req.Request.Context(), body)
	}
	answer(req, res, out, err)
}

func (p *publishedTemplates) publish(req *restful.Request, res *restful.Response) {
	body, err := publishRequest(req)
	var out *apis.PublishAppTemplateResponse
	if err == nil {
		out, err = p.AppTemplateService.PublishAppTemplate(req.Request.Context(), body)
	}
	answer(req, res, out, err)
}

func (p *templateRegistries) list(req *restful.Request, res *restful.Response) {
	names, err := p.AppTemplateService.ListAppTemplateRegistries(req.Request.Context())
	answer(req, res, apis.ListAppTemplateRegistriesResponse{Registries: names}, err)
}

func (p *templateRegistries) templates(req *restful.Request, res *restful.Response) {
	list, err := p.AppTemplateService.ListRegistryAppTemplates(req.Request.Context(), req.PathParameter("registryName"))
	answer(req, res, apis.ListRegistryAppTemplatesResponse{Templates: list}, err)
}
