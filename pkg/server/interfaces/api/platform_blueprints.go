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
	"errors"
	"slices"

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/klog/v2"

	"github.com/oam-dev/kubevela/pkg/schema"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// platformBlueprints says what the Platform sets up for which Tenants. It is for the Platform's admins, and a change is
// written as them.
type platformBlueprints struct {
	Store datastore.DataStore `inject:"datastore"`
}

// NewPlatformBlueprints is the Tenant blueprints API.
func NewPlatformBlueprints() Interface {
	return &platformBlueprints{}
}

func (p *platformBlueprints) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix + "/platform_blueprints").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON).
		Doc("what the Platform sets up for Tenants, and which follows what")
	tags := []string{"tenant"}
	ws.Route(ws.GET("").To(p.list).Doc("the blueprints and planes, and what each Tenant follows").Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.PlatformBlueprints{}).Writes(apis.PlatformBlueprints{}))
	ws.Route(ws.PUT("/default").To(p.setDefault).Doc("say what Tenants that name no blueprint follow").Metadata(restfulspec.KeyOpenAPITags, tags).
		Reads(apis.SetDefaultBlueprint{}).Returns(200, "OK", apis.PlatformBlueprints{}).Writes(apis.PlatformBlueprints{}))
	tenant := ws.PathParameter("tenantName", "the Tenant").DataType("string")
	ws.Route(ws.GET("/tenants/{tenantName}/form").To(p.form).Doc("what may be set for a Tenant following a blueprint").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Param(ws.QueryParameter("name", "the blueprint, or none for the one it follows with none of its own").DataType("string")).
		Param(ws.QueryParameter("namespace", "the blueprint's").DataType("string")).Param(ws.QueryParameter("version", "or the newest").DataType("string")).
		Returns(200, "OK", apis.BlueprintForm{}).Writes(apis.BlueprintForm{}))
	ws.Route(ws.PUT("/tenants/{tenantName}").To(p.setTenant).Doc("say what a Tenant follows, and where it differs").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.SetTenantBlueprint{}).Returns(200, "OK", apis.PlatformBlueprints{}).Writes(apis.PlatformBlueprints{}))
	ws.Filter(authCheckFilter)
	return ws
}

func (p *platformBlueprints) who(req *restful.Request) (*tenancy.Store, *model.User, bool, error) {
	ts, u, err := (&tenantSettings{Store: p.Store}).who(req)
	return ts, u, err == nil && slices.Contains(u.UserRoles, service.AdminRole), err
}

func blueprintError(err error) error {
	switch {
	case errors.Is(err, tenancy.ErrNotReached):
		return bcode.ErrForbidden
	case errors.Is(err, tenancy.ErrAccessChanged):
		return refusal(409, err.Error())
	case apierrors.IsForbidden(err), apierrors.IsInvalid(err):
		return refusal(403, tenancy.HubReason(err))
	}
	return err
}

func blueprintRef(r *apis.BlueprintRef) *tenancy.Ref {
	if r == nil || r.Name == "" {
		return nil
	}
	ref := tenancy.Ref(*r)
	return &ref
}

func (p *platformBlueprints) list(req *restful.Request, res *restful.Response) {
	ts, u, admin, err := p.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	p.answer(req, res, ts, u, admin, nil)
}

func (p *platformBlueprints) setDefault(req *restful.Request, res *restful.Response) {
	ts, u, admin, err := p.who(req)
	var body apis.SetDefaultBlueprint
	if err == nil {
		err = req.ReadEntity(&body)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	p.answer(req, res, ts, u, admin, ts.SetDefaultBlueprint(req.Request.Context(), u.Name, u.Groups, admin, tenancy.DefaultChange{Was: blueprintRef(body.Was), To: blueprintRef(body.To)}))
}

func (p *platformBlueprints) setTenant(req *restful.Request, res *restful.Response) {
	ts, u, admin, err := p.who(req)
	var body apis.SetTenantBlueprint
	if err == nil {
		err = req.ReadEntity(&body)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	p.answer(req, res, ts, u, admin, ts.SetTenantBlueprint(req.Request.Context(), u.Name, u.Groups, admin, tenancy.TenantBlueprintChange{
		Tenant: req.PathParameter("tenantName"), Was: blueprintRef(body.Was), To: blueprintRef(body.To), WasValues: body.WasValues, Values: body.Values}))
}

func (p *platformBlueprints) form(req *restful.Request, res *restful.Response) {
	ts, _, admin, err := p.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	planes, hook, err := ts.BlueprintForm(req.Request.Context(), admin, req.PathParameter("tenantName"),
		blueprintRef(&apis.BlueprintRef{Name: req.QueryParameter("name"), Namespace: req.QueryParameter("namespace"), Version: req.QueryParameter("version")}))
	out := apis.BlueprintForm{Planes: []apis.PlaneForm{}, UpgradeHook: (*apis.UpgradeHook)(hook)}
	for _, x := range planes {
		f := apis.PlaneForm{Name: x.Name, Title: x.Title, Inherited: x.Inherited, Values: x.Values}
		ps, serr := schema.GenerateParameterSchemas(req.Request.Context(), "parameter: {\n"+x.Parameter+"\n}")
		if serr != nil {
			klog.Warningf("the form of plane %s: %s", x.Name, serr.Error())
			f.Problem = "This plane's settings could not be read"
		} else {
			f.UISchema = ps.UI
		}
		out.Planes = append(out.Planes, f)
	}
	write(req, res, out, blueprintError(err))
}

func planeSets(in []tenancy.PlaneSets) []apis.PlaneSets {
	out := []apis.PlaneSets{}
	for _, x := range in {
		out = append(out, apis.PlaneSets(x))
	}
	return out
}

// answer is what now stands, or why it did not change.
func (p *platformBlueprints) answer(req *restful.Request, res *restful.Response, ts *tenancy.Store, u *model.User, admin bool, err error) {
	var b *tenancy.Blueprints
	if err == nil {
		b, err = ts.Blueprints(req.Request.Context(), admin)
	}
	out := apis.PlatformBlueprints{Tenants: []apis.TenantFollows{}, Blueprints: []apis.PlatformBlueprint{}, Planes: []apis.PlatformPlane{}}
	if err != nil {
		write(req, res, out, blueprintError(err))
		return
	}
	ref := func(r *tenancy.Ref) *apis.BlueprintRef {
		if r == nil {
			return nil
		}
		at := apis.BlueprintRef(*r)
		return &at
	}
	out.Default = ref(b.Default)
	out.Can = ts.MaySetBlueprints(req.Request.Context(), u.Name, u.Groups)
	for _, t := range b.Tenants {
		out.Tenants = append(out.Tenants, apis.TenantFollows{Name: t.Name, Alias: t.Alias, Depth: t.Depth, Own: ref(t.Own), Title: t.Title, Version: t.Version,
			From: t.From, FromDefault: t.FromDefault, Values: t.Values, NotReady: t.NotReady, Problem: t.Problem, Upgrade: upgradeOf(t.Upgrade)})
	}
	for _, x := range b.Blueprints {
		at := apis.PlatformBlueprint{Name: x.Name, Namespace: x.Namespace, Title: x.Title, Description: x.Description}
		for _, r := range x.Revisions {
			rev := apis.BlueprintRevision{Version: r.Version, Planes: []apis.BlueprintPlane{}}
			for _, pl := range r.Planes {
				rev.Planes = append(rev.Planes, apis.BlueprintPlane{Name: pl.Name, Title: pl.Title, Version: pl.Version, After: pl.After, Sets: planeSets(pl.Sets)})
			}
			at.Revisions = append(at.Revisions, rev)
		}
		out.Blueprints = append(out.Blueprints, at)
	}
	for _, x := range b.Planes {
		out.Planes = append(out.Planes, apis.PlatformPlane{Name: x.Name, Namespace: x.Namespace, Title: x.Title, Description: x.Description, Version: x.Version, Sets: planeSets(x.Sets), UsedBy: x.UsedBy})
	}
	write(req, res, out, nil)
}
