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

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"
	"k8s.io/apimachinery/pkg/util/validation/field"

	wfv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam/stepif"

	"github.com/kubevela/velaux/pkg/server/domain/service"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// clusterInfra is the API for the clusters KubeVela sets up from blueprints. It asks for the permissions the rest of
// VelaUX asks for on a cluster: whoever may see or change one may see or change what sets it up.
type clusterInfra struct {
	RbacService         service.RBACService         `inject:""`
	ClusterInfraService service.ClusterInfraService `inject:""`
	OperationService    service.OperationService    `inject:""`
}

// NewClusterInfra is the API for clusters and their blueprints.
func NewClusterInfra() Interface {
	return &clusterInfra{}
}

func (c *clusterInfra) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix+"/cluster_infra").
		Consumes(restful.MIME_XML, restful.MIME_JSON).
		Produces(restful.MIME_JSON, restful.MIME_XML).
		Doc("api for clusters set up from blueprints")
	tags := []string{"cluster_infra"}

	ws.Route(ws.GET("/clusters").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusters(ctx)
	})).
		Doc("list every cluster joined to the hub, with the blueprint each is on").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.ListFleetClustersResponse{}).
		Writes(apis.ListFleetClustersResponse{}))
	ws.Route(ws.GET("/graph").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.Graph(ctx, "")
	})).
		Doc("every cluster, and what their planes read of each other").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.FleetGraph{}).
		Writes(apis.FleetGraph{}))

	one := func(b *restful.RouteBuilder) {
		b.Param(ws.PathParameter("clusterName", "the cluster").DataType("string")).
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Returns(404, "Not Found", bcode.Bcode{})
	}
	ws.Route(ws.GET("/clusters/{clusterName}").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.DetailCluster(ctx, name)
	})).
		Doc("one cluster, with what its blueprint set up there").
		Filter(c.RbacService.CheckPerm("cluster", "detail")).
		Returns(200, "OK", apis.FleetCluster{}).
		Writes(apis.FleetCluster{}).Do(one))
	ws.Route(ws.GET("/clusters/{clusterName}/graph").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.Graph(ctx, name)
	})).
		Doc("one cluster with those it requires and those that require it, and what their planes read of each other").
		// It shows other clusters, so it takes the right to list them.
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.FleetGraph{}).
		Writes(apis.FleetGraph{}).Do(one))
	ws.Route(ws.GET("/clusters/{clusterName}/resources").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterResources(ctx, name)
	})).
		Doc("what each plane made in the cluster").
		Filter(c.RbacService.CheckPerm("cluster", "detail")).
		Returns(200, "OK", apis.ListPlaneResourcesResponse{}).
		Writes(apis.ListPlaneResourcesResponse{}).Do(one))
	ws.Route(ws.GET("/clusters/{clusterName}/applications").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterApplications(ctx, name)
	})).
		Doc("the applications on the cluster in projects the person may see, and how many more there are").
		Filter(c.RbacService.CheckPerm("cluster", "detail")).
		Returns(200, "OK", apis.ListClusterApplicationsResponse{}).
		Writes(apis.ListClusterApplicationsResponse{}).Do(one))
	c.planeRoutes(ws, "/clusters/{clusterName}", "detail", one,
		func(req *restful.Request) (*apis.PlaneDetail, error) {
			return c.ClusterInfraService.ClusterPlaneDetail(req.Request.Context(), req.PathParameter("clusterName"), req.PathParameter("plane"))
		},
		func(req *restful.Request, act apis.PlaneWorkflowAct) error {
			return c.ClusterInfraService.ActOnClusterPlane(req.Request.Context(), req.PathParameter("clusterName"), req.PathParameter("plane"), act)
		})
	ws.Route(ws.GET("/clusters/{clusterName}/history").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.ClusterHistory(ctx, name)
	})).
		Doc("what each rollout that is kept did to it, the newest first").
		Filter(c.RbacService.CheckPerm("cluster", "detail")).
		Returns(200, "OK", apis.ClusterHistory{}).
		Writes(apis.ClusterHistory{}).Do(one))
	ws.Route(ws.GET("/clusters/{clusterName}/yaml").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.ClusterYAML(ctx, name)
	})).
		Doc("the object as YAML, with its settings hidden").
		Filter(c.RbacService.CheckPerm("cluster", "detail")).
		Returns(200, "OK", apis.ClusterInfraYAML{}).
		Writes(apis.ClusterInfraYAML{}).Do(one))
	ws.Route(ws.GET("/clusters/{clusterName}/resource").To(c.clusterResource).
		Doc("an object that a plane made, or that was made for one. A Secret is refused").
		Filter(c.RbacService.CheckPerm("cluster", "detail")).
		Returns(200, "OK", apis.PlaneResourceDetail{}).
		Writes(apis.PlaneResourceDetail{}).Do(one, resourceParams(ws)))
	ws.Route(ws.GET("/clusters/{clusterName}/blueprint").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.ListBlueprintChoices(ctx, name)
	})).
		Doc("the blueprints the cluster can follow, for whoever may change which it does").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Returns(200, "OK", apis.ListBlueprintChoicesResponse{}).
		Writes(apis.ListBlueprintChoicesResponse{}).Do(one))
	ws.Route(ws.PUT("/clusters/{clusterName}/blueprint").To(c.setBlueprint).
		Doc("have the cluster follow a blueprint, or none, which takes everything its blueprint set up out of it").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Reads(apis.SetClusterBlueprintRequest{}).
		Returns(200, "OK", apis.EmptyResponse{}).
		Returns(400, "KubeVela refused it", bcode.Bcode{}).
		Writes(apis.EmptyResponse{}).Do(one))

	ws.Route(ws.GET("/clusters/{clusterName}/data").To(answering(func(ctx context.Context, name string) (interface{}, error) {
		return c.ClusterInfraService.ClusterData(ctx, name)
	})).
		Doc("the data that would be deleted with the cluster").
		Filter(c.RbacService.CheckPerm("cluster", "delete")).
		Returns(200, "OK", apis.ClusterDataResponse{}).
		Writes(apis.ClusterDataResponse{}).Do(one))
	ws.Route(ws.DELETE("/clusters/{clusterName}").To(func(req *restful.Request, res *restful.Response) {
		err := c.ClusterInfraService.DeleteProvisionedCluster(req.Request.Context(), req.PathParameter("clusterName"), deletesData(req))
		answer(req, res, apis.EmptyResponse{}, err)
	}).
		Doc("delete a cluster that its blueprint made and that is in no pool").
		Filter(c.RbacService.CheckPerm("cluster", "delete")).
		Returns(200, "OK", apis.EmptyResponse{}).
		Returns(400, "its pool made it, or KubeVela did not", bcode.Bcode{}).
		Returns(409, "applications are still on it, or data", bcode.Bcode{}).
		Param(ws.QueryParameter("deleteData", "delete it though there is data on it").DataType("boolean")).
		Writes(apis.EmptyResponse{}).Do(one))

	list := func(b *restful.RouteBuilder) { b.Metadata(restfulspec.KeyOpenAPITags, tags) }
	ws.Route(ws.GET("/blueprints").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterBlueprints(ctx)
	})).
		Doc("list the cluster blueprints, with their published versions and the clusters on each").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListClusterBlueprintsResponse{}).
		Writes(apis.ListClusterBlueprintsResponse{}).Do(list))
	ws.Route(ws.GET("/planes").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterPlanes(ctx)
	})).
		Doc("list the cluster planes, with their published versions and the blueprints and clusters that have each").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListClusterPlanesResponse{}).
		Writes(apis.ListClusterPlanesResponse{}).Do(list))
	ws.Route(ws.GET("/pools").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterPools(ctx)
	})).
		Doc("list the cluster pools, with their clusters").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListClusterPoolsResponse{}).
		Writes(apis.ListClusterPoolsResponse{}).Do(list))

	named := func(b *restful.RouteBuilder) {
		b.Param(ws.PathParameter("namespace", "the namespace it is in").DataType("string")).
			Param(ws.PathParameter("name", "its name").DataType("string")).
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Returns(404, "Not Found", bcode.Bcode{})
	}
	// A blueprint, a plane and a pool each name clusters all over the hub, so they take the right to list them: a role for one
	// cluster alone does not have it.
	ws.Route(ws.GET("/blueprints/{namespace}/{name}").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.DetailClusterBlueprint(ctx, namespace, name)
	})).
		Doc("one blueprint, with what the planes of each version read of the blueprints around it").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ClusterBlueprint{}).
		Writes(apis.ClusterBlueprint{}).Do(named))
	ws.Route(ws.GET("/planes/{namespace}/{name}").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.DetailClusterPlane(ctx, namespace, name)
	})).
		Doc("one plane").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ClusterPlane{}).
		Writes(apis.ClusterPlane{}).Do(named))
	ws.Route(ws.GET("/pools/{namespace}/{name}").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.DetailClusterPool(ctx, namespace, name)
	})).
		Doc("one pool, with its clusters").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ClusterPool{}).
		Writes(apis.ClusterPool{}).Do(named))
	ws.Route(ws.GET("/pools/{namespace}/{name}/graph").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.ClusterPoolGraph(ctx, namespace, name)
	})).
		Doc("the clusters of a pool with those they require, and what their planes read of each other").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.FleetGraph{}).
		Writes(apis.FleetGraph{}).Do(named))
	ws.Route(ws.GET("/pools/{namespace}/{name}/yaml").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.ClusterPoolYAML(ctx, namespace, name)
	})).
		Doc("the object as YAML, with its settings hidden").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ClusterInfraYAML{}).
		Writes(apis.ClusterInfraYAML{}).Do(named))

	c.sharedRoutes(ws, list, named)
	c.operationRoutes(ws, "/clusters/{clusterName}", "detail", true, one, func(req *restful.Request) service.ClusterPlace {
		return service.ClusterPlace{Kind: service.ClusterPlaceCluster, Name: req.PathParameter("clusterName")}
	})
	for path, kind := range map[string]string{"/pools": service.ClusterPlacePool, "/shared": service.ClusterPlaceShared} {
		c.operationRoutes(ws, path+"/{namespace}/{name}", "list", kind == service.ClusterPlacePool, named, func(req *restful.Request) service.ClusterPlace {
			return service.ClusterPlace{Kind: kind, Namespace: req.PathParameter("namespace"), Name: req.PathParameter("name")}
		})
	}
	c.specRoutes(ws, list, named)
	c.setupRoutes(ws, list, named)
	c.rolloutRoutes(ws, list, named)
	c.strategyRoutes(ws, list, named)

	ws.Filter(authCheckFilter)
	return ws
}

// sharedRoutes take the right to list clusters, since shared infrastructure names those that use it.
func (c *clusterInfra) sharedRoutes(ws *restful.WebService, list, named func(*restful.RouteBuilder)) {
	ws.Route(ws.GET("/shared").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListSharedInfrastructure(ctx)
	})).
		Doc("list the shared infrastructure").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListSharedInfrastructureResponse{}).
		Writes(apis.ListSharedInfrastructureResponse{}).Do(list))
	ws.Route(ws.GET("/shared/{namespace}/{name}").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.DetailSharedInfrastructure(ctx, namespace, name)
	})).
		Doc("one shared infrastructure, with what it is made of and what uses it").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.FleetCluster{}).
		Writes(apis.FleetCluster{}).Do(named))
	ws.Route(ws.GET("/shared/{namespace}/{name}/graph").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.SharedInfrastructureGraph(ctx, namespace, name)
	})).
		Doc("one shared infrastructure with the clusters that use it, and what their planes read of it").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.FleetGraph{}).
		Writes(apis.FleetGraph{}).Do(named))
	ws.Route(ws.GET("/shared/{namespace}/{name}/resources").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.ListSharedInfrastructureResources(ctx, namespace, name)
	})).
		Doc("what each plane made on the hub").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListPlaneResourcesResponse{}).
		Writes(apis.ListPlaneResourcesResponse{}).Do(named))
	c.planeRoutes(ws, "/shared/{namespace}/{name}", "list", named,
		func(req *restful.Request) (*apis.PlaneDetail, error) {
			return c.ClusterInfraService.SharedInfrastructurePlane(req.Request.Context(), req.PathParameter("namespace"), req.PathParameter("name"), req.PathParameter("plane"))
		},
		func(req *restful.Request, act apis.PlaneWorkflowAct) error {
			return c.ClusterInfraService.ActOnSharedInfrastructurePlane(req.Request.Context(), req.PathParameter("namespace"), req.PathParameter("name"), req.PathParameter("plane"), act)
		})
	ws.Route(ws.GET("/shared/{namespace}/{name}/yaml").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.SharedInfrastructureYAML(ctx, namespace, name)
	})).
		Doc("the object as YAML, with its settings hidden").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ClusterInfraYAML{}).
		Writes(apis.ClusterInfraYAML{}).Do(named))
	ws.Route(ws.GET("/shared/{namespace}/{name}/resource").To(c.sharedResource).
		Doc("an object that a plane made, or that was made for one. A Secret is refused").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.PlaneResourceDetail{}).
		Writes(apis.PlaneResourceDetail{}).Do(named, resourceParams(ws)))
}

// planeRoutes are those of the planes of what is at path, which takes the right to read to see.
func (c *clusterInfra) planeRoutes(ws *restful.WebService, path, read string, of func(*restful.RouteBuilder),
	detail func(*restful.Request) (*apis.PlaneDetail, error), do func(*restful.Request, apis.PlaneWorkflowAct) error) {
	path += "/planes/{plane}"
	plane := ws.PathParameter("plane", "the plane's name in the blueprint").DataType("string")
	ws.Route(ws.GET(path).To(func(req *restful.Request, res *restful.Response) {
		body, err := detail(req)
		answer(req, res, body, err)
	}).
		Doc("one of its planes, with its components, its workflow and what it reads").
		Param(plane).
		Filter(c.RbacService.CheckPerm("cluster", read)).
		Returns(200, "OK", apis.PlaneDetail{}).
		Writes(apis.PlaneDetail{}).Do(of))
	for _, act := range []struct {
		name apis.PlaneWorkflowAct
		doc  string
	}{
		{apis.PlaneWorkflowResume, "let a plane's workflow that is suspended go on"},
		{apis.PlaneWorkflowRestart, "run a plane's workflow again from its first step"},
		{apis.PlaneWorkflowTerminate, "end a plane's workflow, and leave what it has applied"},
	} {
		ws.Route(ws.POST(path+"/workflow/"+string(act.name)).To(func(req *restful.Request, res *restful.Response) {
			answer(req, res, apis.EmptyResponse{}, do(req, act.name))
		}).
			Doc(act.doc).
			Param(plane).
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Returns(200, "OK", apis.EmptyResponse{}).
			Returns(400, "the workflow is not in a state for it", bcode.Bcode{}).
			Writes(apis.EmptyResponse{}).Do(of))
	}
}

// specRoutes change the planes and blueprints themselves. What one is given can be a password, so all of it is for whoever may
// change it, and a version takes a right of its own.
func (c *clusterInfra) specRoutes(ws *restful.WebService, list, named func(*restful.RouteBuilder)) {
	for _, of := range []service.ClusterSpecKind{service.ClusterSpecPlane, service.ClusterSpecBlueprint} {
		path := "/" + string(of)
		ws.Route(ws.POST(path).To(func(req *restful.Request, res *restful.Response) {
			var request apis.CreateClusterSpecRequest
			if !readSpecRequest(req, res, &request) {
				return
			}
			made, err := c.ClusterInfraService.CreateClusterSpec(req.Request.Context(), of, request)
			answer(req, res, made, err)
		}).
			Doc("make one with no version yet").
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Reads(apis.CreateClusterSpecRequest{}).
			Returns(200, "OK", apis.ClusterInfraRef{}).
			Returns(400, "KubeVela refused it", bcode.Bcode{}).
			Writes(apis.ClusterInfraRef{}).Do(list))
		path += "/{namespace}/{name}"
		ws.Route(ws.GET(path+"/spec").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
			return c.ClusterInfraService.ClusterSpec(ctx, of, namespace, name)
		})).
			Doc("all that is written, for whoever may change it").
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Returns(200, "OK", apis.ClusterSpecToEdit{}).
			Writes(apis.ClusterSpecToEdit{}).Do(named))
		ws.Route(ws.PUT(path+"/spec").To(func(req *restful.Request, res *restful.Response) {
			var request apis.EditClusterSpecRequest
			if !readSpecRequest(req, res, &request) {
				return
			}
			left, err := c.ClusterInfraService.EditClusterSpec(req.Request.Context(), of, req.PathParameter("namespace"), req.PathParameter("name"), request)
			answer(req, res, left, err)
		}).
			Doc("change what the next version is to be. No cluster changes").
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Reads(apis.EditClusterSpecRequest{}).
			Returns(200, "OK", apis.ClusterSpecVersion{}).
			Returns(409, "somebody else changed it", bcode.Bcode{}).
			Writes(apis.ClusterSpecVersion{}).Do(named))
		ws.Route(ws.POST(path+"/discard").To(func(req *restful.Request, res *restful.Response) {
			var request apis.ClusterSpecVersion
			if !readSpecRequest(req, res, &request) {
				return
			}
			left, err := c.ClusterInfraService.DiscardClusterSpec(req.Request.Context(), of, req.PathParameter("namespace"), req.PathParameter("name"), request.Version)
			answer(req, res, left, err)
		}).
			Doc("go back to what the newest version was written as").
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Reads(apis.ClusterSpecVersion{}).
			Returns(200, "OK", apis.ClusterSpecVersion{}).
			Returns(409, "somebody else changed it", bcode.Bcode{}).
			Writes(apis.ClusterSpecVersion{}).Do(named))
		ws.Route(ws.POST(path+"/publish").To(func(req *restful.Request, res *restful.Response) {
			var request apis.PublishClusterSpecRequest
			if !readSpecRequest(req, res, &request) {
				return
			}
			left, err := c.ClusterInfraService.PublishClusterSpec(req.Request.Context(), of, req.PathParameter("namespace"), req.PathParameter("name"), request)
			answer(req, res, left, err)
		}).
			Doc("publish what is written as a version. No cluster changes").
			Filter(c.RbacService.CheckPerm("cluster", "publish")).
			Reads(apis.PublishClusterSpecRequest{}).
			Returns(200, "OK", apis.ClusterSpecVersion{}).
			Returns(409, "the version is there already, or somebody else changed it", bcode.Bcode{}).
			Writes(apis.ClusterSpecVersion{}).Do(named))
	}
}

// deletesData is whether a call agrees to delete data as well.
func deletesData(req *restful.Request) bool {
	return req.QueryParameter("deleteData") == "true"
}

// setupRoutes make, change and delete pools and shared infrastructure.
func (c *clusterInfra) setupRoutes(ws *restful.WebService, list, named func(*restful.RouteBuilder)) {
	ws.Route(ws.GET("/pools/{namespace}/{name}/data").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.ClusterPoolData(ctx, namespace, name)
	})).
		Doc("the data that would be deleted with the pool's clusters").
		Filter(c.RbacService.CheckPerm("cluster", "delete")).
		Returns(200, "OK", apis.ClusterDataResponse{}).
		Writes(apis.ClusterDataResponse{}).Do(named))
	ws.Route(ws.GET("/credential_providers").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterCredentialProviders(ctx)
	})).
		Doc("list the credential providers that are registered on the hub, with what each takes").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListClusterCredentialProvidersResponse{}).
		Writes(apis.ListClusterCredentialProvidersResponse{}).Do(list))
	for _, of := range []service.ClusterSetupKind{service.ClusterSetupPool, service.ClusterSetupShared} {
		all := "/" + string(of)
		one := all + "/{namespace}/{name}"
		ws.Route(ws.POST(all).To(func(req *restful.Request, res *restful.Response) {
			var request apis.CreateClusterSetupRequest
			if !readSpecRequest(req, res, &request) {
				return
			}
			made, err := c.ClusterInfraService.CreateClusterSetup(req.Request.Context(), of, request)
			answer(req, res, made, err)
		}).
			Doc("make one. KubeVela sets it up at once").
			Filter(c.RbacService.CheckPerm("cluster", "create")).
			Reads(apis.CreateClusterSetupRequest{}).
			Returns(200, "OK", apis.ClusterInfraRef{}).
			Returns(400, "KubeVela refused it", bcode.Bcode{}).
			Returns(409, "the name is in use", bcode.Bcode{}).
			Writes(apis.ClusterInfraRef{}).Do(list))
		ws.Route(ws.GET(one+"/spec").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
			return c.ClusterInfraService.ClusterSetup(ctx, of, namespace, name)
		})).
			Doc("all that is written, for whoever may change it").
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Returns(200, "OK", apis.ClusterSetupToEdit{}).
			Writes(apis.ClusterSetupToEdit{}).Do(named))
		ws.Route(ws.PUT(one+"/spec").To(func(req *restful.Request, res *restful.Response) {
			var request apis.EditClusterSetupRequest
			if !readSpecRequest(req, res, &request) {
				return
			}
			left, err := c.ClusterInfraService.EditClusterSetup(req.Request.Context(), of, req.PathParameter("namespace"), req.PathParameter("name"), request)
			answer(req, res, left, err)
		}).
			Doc("change it, which is applied at once. A change that can delete a pool's clusters needs cluster:delete").
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Reads(apis.EditClusterSetupRequest{}).
			Returns(200, "OK", apis.ClusterSpecVersion{}).
			Returns(400, "KubeVela refused it", bcode.Bcode{}).
			Returns(403, "it can delete clusters, which the person may not do", bcode.Bcode{}).
			Returns(409, "somebody else changed it", bcode.Bcode{}).
			Writes(apis.ClusterSpecVersion{}).Do(named))
		ws.Route(ws.DELETE(one).To(func(req *restful.Request, res *restful.Response) {
			err := c.ClusterInfraService.DeleteClusterSetup(req.Request.Context(), of, req.PathParameter("namespace"), req.PathParameter("name"), deletesData(req))
			answer(req, res, apis.EmptyResponse{}, err)
		}).
			Doc("delete a pool with its clusters, or shared infrastructure that nothing requires").
			Filter(c.RbacService.CheckPerm("cluster", "delete")).
			Returns(200, "OK", apis.EmptyResponse{}).
			Returns(409, "it is in use, or there is data on its clusters", bcode.Bcode{}).
			Param(ws.QueryParameter("deleteData", "delete a pool though there is data on its clusters").DataType("boolean")).
			Writes(apis.EmptyResponse{}).Do(named))
	}
}

func readSpecRequest(req *restful.Request, res *restful.Response, into interface{}) bool {
	if err := req.ReadEntity(into); err != nil {
		bcode.ReturnError(req, res, bcode.ErrClusterSpecRequest)
		return false
	}
	return true
}

// resourceParams name the object that is asked for.
func resourceParams(ws *restful.WebService) func(*restful.RouteBuilder) {
	return func(b *restful.RouteBuilder) {
		b.Param(ws.QueryParameter("apiVersion", "the apiVersion of the object").DataType("string").Required(true)).
			Param(ws.QueryParameter("kind", "its kind").DataType("string").Required(true)).
			Param(ws.QueryParameter("namespace", "its namespace, where it is in one").DataType("string")).
			Param(ws.QueryParameter("name", "its name").DataType("string").Required(true)).
			Returns(403, "it is a Secret, or the person may not read it", bcode.Bcode{})
	}
}

func resourceAskedFor(req *restful.Request) apis.PlaneResourceRef {
	return apis.PlaneResourceRef{APIVersion: req.QueryParameter("apiVersion"), Kind: req.QueryParameter("kind"),
		Namespace: req.QueryParameter("namespace"), Name: req.QueryParameter("name")}
}

func (c *clusterInfra) clusterResource(req *restful.Request, res *restful.Response) {
	body, err := c.ClusterInfraService.ClusterResource(req.Request.Context(), req.PathParameter("clusterName"), resourceAskedFor(req))
	answer(req, res, body, err)
}

func (c *clusterInfra) sharedResource(req *restful.Request, res *restful.Response) {
	body, err := c.ClusterInfraService.SharedInfrastructureResource(req.Request.Context(), req.PathParameter("namespace"), req.PathParameter("name"), resourceAskedFor(req))
	answer(req, res, body, err)
}

// rolloutRoutes take the right to update clusters for whatever a rollout does, since clusters are what it changes. Kubernetes
// then decides whether the person may start one or act on it, and KubeVela whether they may move each cluster.
func (c *clusterInfra) rolloutRoutes(ws *restful.WebService, list, named func(*restful.RouteBuilder)) {
	ws.Route(ws.GET("/rollouts").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterRollouts(ctx)
	})).
		Doc("list the rollouts, without their steps and clusters").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListClusterRolloutsResponse{}).
		Writes(apis.ListClusterRolloutsResponse{}).Do(list))
	ws.Route(ws.POST("/rollouts").To(c.startRollout).
		Doc("roll out one blueprint, or several, by a strategy, by steps of its own, or all at once").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Reads(apis.StartClusterRolloutRequest{}).
		Returns(200, "OK", apis.ClusterInfraRef{}).
		Returns(400, "KubeVela refused it", bcode.Bcode{}).
		Writes(apis.ClusterInfraRef{}).Do(list))
	ws.Route(ws.POST("/rollouts/preview").To(c.previewRollout).
		Doc("what a rollout would do with each cluster, if it started now").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Reads(apis.PreviewClusterRolloutRequest{}).
		Returns(200, "OK", apis.ClusterRolloutPreview{}).
		Returns(404, "Not Found", bcode.Bcode{}).
		Writes(apis.ClusterRolloutPreview{}).Do(list))
	ws.Route(ws.GET("/rollouts/{namespace}/{name}").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.DetailClusterRollout(ctx, namespace, name)
	})).
		Doc("one rollout, with those that its steps started. What its steps are given is left out").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ClusterRollout{}).
		Writes(apis.ClusterRollout{}).Do(named))
	for _, act := range []struct {
		name apis.ClusterRolloutAct
		doc  string
	}{
		{apis.RolloutActPause, "keep a rollout from doing more"},
		{apis.RolloutActUnpause, "let a paused rollout go on"},
		{apis.RolloutActResume, "let a step that waits for somebody go on"},
		{apis.RolloutActTerminate, "end a rollout, and leave each cluster on the version it is on"},
	} {
		ws.Route(ws.POST("/rollouts/{namespace}/{name}/"+string(act.name)).To(c.actOnRollout(act.name)).
			Doc(act.doc).
			Filter(c.RbacService.CheckPerm("cluster", "update")).
			Reads(apis.ActOnClusterRolloutRequest{}).
			Returns(200, "OK", apis.EmptyResponse{}).
			Returns(400, "KubeVela refused it", bcode.Bcode{}).
			Writes(apis.EmptyResponse{}).Do(named))
	}
}

// strategyRoutes show what the steps of a strategy are given to whoever may change it, and to nobody else.
func (c *clusterInfra) strategyRoutes(ws *restful.WebService, list, named func(*restful.RouteBuilder)) {
	ws.Route(ws.GET("/strategies").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterRolloutStrategies(ctx)
	})).
		Doc("list the rollout strategies, with the rollouts that go by each").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListClusterRolloutStrategiesResponse{}).
		Writes(apis.ListClusterRolloutStrategiesResponse{}).Do(list))
	ws.Route(ws.POST("/strategies").To(c.createStrategy).
		Doc("create a strategy, with steps or a copy of those that a rollout runs").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Reads(apis.CreateClusterRolloutStrategyRequest{}).
		Returns(200, "OK", apis.ClusterInfraRef{}).
		Returns(400, "KubeVela refused it", bcode.Bcode{}).
		Writes(apis.ClusterInfraRef{}).Do(list))
	ws.Route(ws.GET("/strategies/{namespace}/{name}").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.DetailClusterRolloutStrategy(ctx, namespace, name)
	})).
		Doc("one strategy. What its steps are given is left out").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ClusterRolloutStrategy{}).
		Writes(apis.ClusterRolloutStrategy{}).Do(named))
	ws.Route(ws.GET("/strategies/{namespace}/{name}/steps").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return c.ClusterInfraService.ClusterRolloutStrategySteps(ctx, namespace, name)
	})).
		Doc("the steps of a strategy with what each is given, for whoever may change them").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Returns(200, "OK", apis.ClusterRolloutStrategySteps{}).
		Writes(apis.ClusterRolloutStrategySteps{}).Do(named))
	ws.Route(ws.PUT("/strategies/{namespace}/{name}").To(c.updateStrategy).
		Doc("change a strategy, for the rollouts that start after it").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Reads(apis.UpdateClusterRolloutStrategyRequest{}).
		Returns(200, "OK", apis.ClusterRolloutStrategyVersion{}).
		Returns(400, "KubeVela refused it", bcode.Bcode{}).
		Writes(apis.ClusterRolloutStrategyVersion{}).Do(named))
	ws.Route(ws.DELETE("/strategies/{namespace}/{name}").To(answeringNamed(func(ctx context.Context, namespace, name string) (interface{}, error) {
		return apis.EmptyResponse{}, c.ClusterInfraService.DeleteClusterRolloutStrategy(ctx, namespace, name)
	})).
		Doc("delete a strategy that no rollout has still to start by").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Returns(200, "OK", apis.EmptyResponse{}).
		Returns(409, "a rollout has still to start by it", bcode.Bcode{}).
		Writes(apis.EmptyResponse{}).Do(named))
	ws.Route(ws.POST("/steps/check").To(c.checkSteps).
		Doc("say which ifs of the steps of a rollout, a strategy or a plane KubeVela would refuse").
		Filter(c.RbacService.CheckPerm("cluster", "update")).
		Reads(apis.CheckStepsRequest{}).
		Returns(200, "OK", apis.CheckStepsResponse{}).
		Writes(apis.CheckStepsResponse{}).Do(list))
	ws.Route(ws.GET("/step_types").To(answering(func(ctx context.Context, _ string) (interface{}, error) {
		return c.ClusterInfraService.ListClusterRolloutStepTypes(ctx)
	})).
		Doc("list the step types that a rollout can run").
		Filter(c.RbacService.CheckPerm("cluster", "list")).
		Returns(200, "OK", apis.ListDefinitionResponse{}).
		Writes(apis.ListDefinitionResponse{}).Do(list))
}

func (c *clusterInfra) startRollout(req *restful.Request, res *restful.Response) {
	var request apis.StartClusterRolloutRequest
	if err := req.ReadEntity(&request); err != nil {
		bcode.ReturnError(req, res, bcode.ErrClusterRolloutRequest)
		return
	}
	made, err := c.ClusterInfraService.StartClusterRollout(req.Request.Context(), request)
	answer(req, res, made, err)
}

func (c *clusterInfra) previewRollout(req *restful.Request, res *restful.Response) {
	var request apis.PreviewClusterRolloutRequest
	if err := req.ReadEntity(&request); err != nil {
		bcode.ReturnError(req, res, bcode.ErrClusterRolloutRequest)
		return
	}
	body, err := c.ClusterInfraService.PreviewClusterRollout(req.Request.Context(), request)
	answer(req, res, body, err)
}

func (c *clusterInfra) actOnRollout(act apis.ClusterRolloutAct) restful.RouteFunction {
	return func(req *restful.Request, res *restful.Response) {
		var request apis.ActOnClusterRolloutRequest
		if err := req.ReadEntity(&request); err != nil {
			bcode.ReturnError(req, res, bcode.ErrClusterRolloutRequest)
			return
		}
		answer(req, res, apis.EmptyResponse{}, c.ClusterInfraService.ActOnClusterRollout(req.Request.Context(), req.PathParameter("namespace"), req.PathParameter("name"), act, request.Step))
	}
}

func (c *clusterInfra) createStrategy(req *restful.Request, res *restful.Response) {
	var request apis.CreateClusterRolloutStrategyRequest
	if err := req.ReadEntity(&request); err != nil {
		bcode.ReturnError(req, res, bcode.ErrClusterRolloutRequest)
		return
	}
	made, err := c.ClusterInfraService.CreateClusterRolloutStrategy(req.Request.Context(), request)
	answer(req, res, made, err)
}

func (c *clusterInfra) updateStrategy(req *restful.Request, res *restful.Response) {
	var request apis.UpdateClusterRolloutStrategyRequest
	if err := req.ReadEntity(&request); err != nil {
		bcode.ReturnError(req, res, bcode.ErrClusterRolloutRequest)
		return
	}
	left, err := c.ClusterInfraService.UpdateClusterRolloutStrategy(req.Request.Context(), req.PathParameter("namespace"), req.PathParameter("name"), request)
	answer(req, res, left, err)
}

// checkSteps says which ifs KubeVela would refuse. It reads nothing but the request.
func (c *clusterInfra) checkSteps(req *restful.Request, res *restful.Response) {
	var request apis.CheckStepsRequest
	if err := req.ReadEntity(&request); err != nil {
		bcode.ReturnError(req, res, bcode.ErrClusterRolloutRequest)
		return
	}
	answer(req, res, stepProblems(request), nil)
}

func stepProblems(request apis.CheckStepsRequest) apis.CheckStepsResponse {
	at := field.NewPath("steps")
	var errs field.ErrorList
	if request.Plane {
		errs = stepif.CheckFilled(nil, &v1beta1.Workflow{Mode: &wfv1alpha1.WorkflowExecuteMode{Steps: request.Mode}, Steps: request.Steps})
	} else {
		errs = stepif.Check(at, request.Steps)
	}
	says := map[string]string{}
	for _, err := range errs {
		if says[err.Field] == "" {
			says[err.Field] = err.Detail
		}
	}
	out := apis.CheckStepsResponse{Problems: []apis.StepProblem{}}
	add := func(at *field.Path, name string) {
		if why := says[at.Child("if").String()]; why != "" {
			out.Problems = append(out.Problems, apis.StepProblem{Step: name, Message: why})
		}
	}
	for i, step := range request.Steps {
		add(at.Index(i), step.Name)
		for j, sub := range step.SubSteps {
			add(at.Index(i).Child("subSteps").Index(j), sub.Name)
		}
	}
	return out
}

// answering answers a call with what get reads for the cluster in its path.
func answering(get func(ctx context.Context, name string) (interface{}, error)) restful.RouteFunction {
	return func(req *restful.Request, res *restful.Response) {
		body, err := get(req.Request.Context(), req.PathParameter("clusterName"))
		answer(req, res, body, err)
	}
}

// answeringNamed answers a call with what get reads for the namespace and name in its path.
func answeringNamed(get func(ctx context.Context, namespace, name string) (interface{}, error)) restful.RouteFunction {
	return func(req *restful.Request, res *restful.Response) {
		body, err := get(req.Request.Context(), req.PathParameter("namespace"), req.PathParameter("name"))
		answer(req, res, body, err)
	}
}

func (c *clusterInfra) setBlueprint(req *restful.Request, res *restful.Response) {
	var body apis.SetClusterBlueprintRequest
	if err := req.ReadEntity(&body); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	var ref *v1beta1.BlueprintReference
	if err := json.Unmarshal(body.Ref, &ref); err != nil || ref != nil && ref.Name == "" {
		bcode.ReturnError(req, res, bcode.ErrBlueprintRefNeeded)
		return
	}
	answer(req, res, apis.EmptyResponse{}, c.ClusterInfraService.SetBlueprint(req.Request.Context(), req.PathParameter("clusterName"), ref))
}
