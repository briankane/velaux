/*
Copyright 2021 The KubeVela Authors.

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
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/access/roles"

	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

type systemInfo struct {
	SystemInfoService service.SystemInfoService `inject:""`
	RbacService       service.RBACService       `inject:""`
	Store             datastore.DataStore       `inject:"datastore"`
	ServerClient      client.Client             `inject:"serverKubeClient"`
	// Mode is what this VelaUX serves, hub or portal, for the UI to read.
	Mode string
}

// NewSystemInfo return systemInfo
func NewSystemInfo(mode string) Interface {
	return &systemInfo{Mode: mode}
}

// Get return systemInfo
func (u systemInfo) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix+"/system_info").Consumes(restful.MIME_XML, restful.MIME_JSON).
		Produces(restful.MIME_JSON, restful.MIME_XML).
		Doc("api for systemInfo management")

	tags := []string{"systemInfo"}

	// Get
	ws.Route(ws.GET("/").To(u.getSystemInfo).
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.SystemInfoResponse{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.SystemInfoResponse{}))

	// Post
	ws.Route(ws.GET("/tenancy").To(u.getTenancy).
		Doc("how projects are kept, and what moving them onto Tenants reported").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Filter(u.RbacService.CheckPerm("systemSetting", "update")).
		Returns(200, "OK", apis.TenancyResponse{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.TenancyResponse{}))

	ws.Route(ws.PUT("/").To(u.updateSystemInfo).
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Reads(apis.SystemInfoRequest{}).
		Filter(u.RbacService.CheckPerm("systemSetting", "update")).
		Returns(200, "OK", apis.SystemInfoResponse{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.SystemInfoResponse{}))

	ws.Route(ws.PUT("/experimental_features/{feature}").To(u.setExperimentalFeature).
		Doc("switch an experimental feature on or off").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(ws.PathParameter("feature", "the experimental feature, such as releases").DataType("string")).
		Reads(apis.ExperimentalFeatureRequest{}).
		Filter(u.RbacService.CheckPerm("systemSetting", "update")).
		Returns(200, "OK", apis.SystemInfo{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.SystemInfo{}))

	ws.Route(ws.PUT("/password_sign_in").To(u.setPasswordSignIn).
		Doc("allow or stop password sign-in under SSO by dex").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Reads(apis.PasswordSignInRequest{}).
		Filter(u.RbacService.CheckPerm("systemSetting", "update")).
		Returns(200, "OK", apis.SystemInfo{}).
		Returns(400, "Bad Request", bcode.Bcode{}).
		Writes(apis.SystemInfo{}))

	ws.Filter(authCheckFilter)
	return ws
}

func (u systemInfo) setExperimentalFeature(req *restful.Request, res *restful.Response) {
	var body apis.ExperimentalFeatureRequest
	if err := req.ReadEntity(&body); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	out, err := u.SystemInfoService.SetExperimentalFeature(req.Request.Context(), req.PathParameter("feature"), body.Enabled)
	write(req, res, out, err)
}

func (u systemInfo) setPasswordSignIn(req *restful.Request, res *restful.Response) {
	var body apis.PasswordSignInRequest
	if err := req.ReadEntity(&body); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	info, err := u.SystemInfoService.SetPasswordSignIn(req.Request.Context(), body.Allowed, body.EndSessions)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	if err := res.WriteEntity(info); err != nil {
		bcode.ReturnError(req, res, err)
	}
}

func (u systemInfo) getSystemInfo(req *restful.Request, res *restful.Response) {
	info, err := u.SystemInfoService.GetSystemInfo(req.Request.Context())
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	info.Mode = u.Mode
	_, info.Tenancy = u.Store.(*tenancy.Store)
	if err := res.WriteEntity(info); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
}

func (u systemInfo) updateSystemInfo(req *restful.Request, res *restful.Response) {
	var systemInfoReq apis.SystemInfoRequest
	var args []byte
	_, err := req.Request.Body.Read(args)
	if err == nil {
		err := req.ReadEntity(&systemInfoReq)
		if err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		if err = validate.Struct(&systemInfoReq); err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
	}

	info, err := u.SystemInfoService.UpdateSystemInfo(req.Request.Context(), systemInfoReq)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	if err := res.WriteEntity(info); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
}

func (u systemInfo) getTenancy(req *restful.Request, res *restful.Response) {
	out := apis.TenancyResponse{}
	if ts, on := u.Store.(*tenancy.Store); on {
		out.Enabled = true
		m, err := tenancy.ReadMigration(req.Request.Context(), u.ServerClient, types.DefaultKubeVelaNS)
		if err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		if m != nil {
			out.MigratedAt, out.Tenants, out.Projects, out.Report = &m.Time, m.Tenants, m.Projects, m.Report
		}
		if out.InNoProject, err = ts.InNoProject(req.Request.Context()); err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		ws, err := roles.WildcardHolders(req.Request.Context(), u.ServerClient)
		if err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		for _, w := range ws {
			out.Wildcards = append(out.Wildcards, apis.TenancyWildcard{Role: w.Role, Holders: w.Holders})
		}
	}
	if err := res.WriteEntity(out); err != nil {
		bcode.ReturnError(req, res, err)
	}
}
