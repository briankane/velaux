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
	"github.com/emicklei/go-restful/v3"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"

	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

// removal is the API for the Operations that remove Tenants and Projects. They are in no project, so VelaUX's own roles say
// nothing of them: any signed-in person may call it, and the hub decides what they see and do.
type removal struct {
	OperationService service.OperationService `inject:""`
}

// NewRemoval is the API for the Operations that remove Tenants and Projects.
func NewRemoval() Interface {
	return &removal{}
}

func (r *removal) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix+"/removals").
		Consumes(restful.MIME_XML, restful.MIME_JSON).
		Produces(restful.MIME_JSON, restful.MIME_XML).
		Doc("api for the Operations that remove Tenants and Projects")
	operationRoutes(ws, "", []string{"operation"}, func(b *restful.RouteBuilder, _ string) {}, func() service.OperationService { return r.OperationService })
	ws.Filter(authCheckFilter)
	return ws
}

// restartRemoval runs the failed Operation that removes the Tenant, or with project, the Tenant's Project, again. It answers
// with nothing: whoever leads the Tenant above may ask for it, and need not be let open this one.
func (t *tenantSettings) restartRemoval(req *restful.Request, res *restful.Response) {
	_, _, err := t.who(req)
	if err == nil {
		name := req.PathParameter("tenantName")
		target := v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant, Name: name}
		if project := req.QueryParameter("project"); project != "" {
			target = v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetProject, Tenant: name, Name: project}
		}
		err = t.OperationService.RestartRemoval(req.Request.Context(), target)
	}
	write(req, res, apis.EmptyResponse{}, err)
}

func removalOf(r *tenancy.Removal) *apis.Removal {
	if r == nil {
		return nil
	}
	return &apis.Removal{State: string(r.State), Deleted: r.Deleted, Reason: r.Reason, Operation: r.Operation, CanOpen: r.CanOpen, CanRestart: r.CanRestart, RestartRefused: r.RestartRefused}
}
