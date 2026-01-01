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

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"

	"github.com/kubevela/velaux/pkg/server/domain/service"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// operationRoutes are the routes of the Operations run on what is at path: a cluster, a pool or shared infrastructure. read
// is the permission on clusters that seeing it takes, runs is whether people may run them there, and of adds what its own
// path has.
func (c *clusterInfra) operationRoutes(ws *restful.WebService, path, read string, runs bool, of func(*restful.RouteBuilder), at func(*restful.Request) service.ClusterPlace) {
	tags := []string{"cluster_infra"}
	placed := func(req *restful.Request, res *restful.Response, chain *restful.FilterChain) {
		req.Request = req.Request.WithContext(service.AtClusterPlace(req.Request.Context(), at(req)))
		chain.ProcessFilter(req, res)
	}
	route := func(action string) func(*restful.RouteBuilder) {
		return func(b *restful.RouteBuilder) {
			b.Filter(c.RbacService.CheckPerm("cluster", action)).Filter(placed).Metadata(restfulspec.KeyOpenAPITags, tags)
		}
	}
	reading := func(get func(context.Context, *restful.Request) (interface{}, error)) restful.RouteFunction {
		return func(req *restful.Request, res *restful.Response) {
			body, err := get(req.Request.Context(), req)
			answer(req, res, body, err)
		}
	}
	running := func(do func(context.Context, apis.RunOperationRequest) (interface{}, error)) restful.RouteFunction {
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
			out, err := do(req.Request.Context(), body)
			answer(req, res, out, err)
		}
	}

	ws.Route(ws.GET(path+"/operations").To(reading(func(ctx context.Context, _ *restful.Request) (interface{}, error) {
		return c.OperationService.ListClusterOperations(ctx)
	})).
		Doc("the Operations run on it, by people or by triggers. Those run on an application there are the application's").
		Returns(200, "OK", apis.ListOperationsResponse{}).
		Writes(apis.ListOperationsResponse{}).Do(route(read), of))
	operationRoutes(ws, path+"/operations", tags, func(b *restful.RouteBuilder, action string) {
		if action == "detail" {
			route(read)(b)
		} else {
			route("operate")(b)
		}
		of(b)
	}, func() service.OperationService { return c.OperationService })

	if !runs {
		return
	}
	ws.Route(ws.GET(path+"/operation_templates").To(reading(func(ctx context.Context, _ *restful.Request) (interface{}, error) {
		return c.OperationService.ListClusterOperationTemplates(ctx)
	})).
		Doc("the Operations the user may run on it: those whose clusterSelector matches a cluster of it").
		Returns(200, "OK", apis.ListOperationTemplatesResponse{}).
		Writes(apis.ListOperationTemplatesResponse{}).Do(route("operate"), of))
	ws.Route(ws.GET(path+"/operation_templates/{templateName}").To(reading(func(ctx context.Context, req *restful.Request) (interface{}, error) {
		return c.OperationService.DetailClusterOperationTemplate(ctx, req.PathParameter("templateName"))
	})).
		Doc("what running an Operation takes: its parameters, its steps and the clusters it fits").
		Param(ws.PathParameter("templateName", "the template's id").DataType("string")).
		Returns(200, "OK", apis.OperationTemplateDetail{}).
		Writes(apis.OperationTemplateDetail{}).Do(route("operate"), of))
	ws.Route(ws.POST(path+"/operations").To(running(func(ctx context.Context, body apis.RunOperationRequest) (interface{}, error) {
		return c.OperationService.RunClusterOperation(ctx, body)
	})).
		Doc("run an Operation on clusters of it").
		Reads(apis.RunOperationRequest{}).
		Returns(200, "OK", apis.OperationBase{}).
		Returns(400, "KubeVela refused it", bcode.Bcode{}).
		Writes(apis.OperationBase{}).Do(route("operate"), of))
	ws.Route(ws.POST(path+"/operations/check").To(running(func(ctx context.Context, body apis.RunOperationRequest) (interface{}, error) {
		return c.OperationService.CheckClusterOperation(ctx, body)
	})).
		Doc("what KubeVela would say to an Operation, without running it").
		Reads(apis.RunOperationRequest{}).
		Returns(200, "OK", apis.OperationCheck{}).
		Writes(apis.OperationCheck{}).Do(route("operate"), of))
}
