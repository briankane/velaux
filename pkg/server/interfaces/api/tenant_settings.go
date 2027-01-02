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
	"strings"

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/accessrules"
	"github.com/oam-dev/kubevela/pkg/schema"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// tenantSettings administers Tenants. Any signed-in person may call it: it shows only Tenants they are in, and every
// change is written as them, a platform admin in VelaUX's admin group, so the hub's RBAC and admission decide it.
type tenantSettings struct {
	Store            datastore.DataStore      `inject:"datastore"`
	OperationService service.OperationService `inject:""`
}

// NewTenantSettings is the Tenant settings API.
func NewTenantSettings() Interface {
	return &tenantSettings{}
}

func (t *tenantSettings) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix + "/tenant_settings").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON).
		Doc("administer Tenants, as the person")
	tags := []string{"tenant"}
	tenant := ws.PathParameter("tenantName", "the Tenant").DataType("string")
	ws.Route(ws.POST("").To(t.createTop).Doc("create a top-level Tenant").Metadata(restfulspec.KeyOpenAPITags, tags).
		Reads(apis.NewTenantChild{}).Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.GET("/{tenantName}").To(t.get).Doc("a Tenant and what the person may change of it").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.PUT("/{tenantName}/people").To(t.people).Doc("set a Tenant's admins and members").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.TenantPeople{}).Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.PUT("/{tenantName}/policies").To(t.policies).Doc("set what a Tenant may reach").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.TenantPolicies{}).Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.PUT("/{tenantName}/sharing").To(t.sharing).Doc("set what a Tenant or one of its Projects shares with other Tenants").
		Metadata(restfulspec.KeyOpenAPITags, tags).Param(tenant).Reads(apis.SetTenantSharing{}).Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.POST("/{tenantName}/children").To(t.addChild).Doc("create a Tenant below").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.NewTenantChild{}).Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.DELETE("/{tenantName}/children/{childName}").To(t.removeChild).Doc("delete a Tenant below; its namespaces stay").
		Metadata(restfulspec.KeyOpenAPITags, tags).Param(tenant).Param(ws.PathParameter("childName", "the child Tenant").DataType("string")).
		Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.POST("/{tenantName}/projects").To(t.addProject).Doc("create a Project of the Tenant").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.NewTenantChild{}).Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.DELETE("/{tenantName}/projects/{projectName}").To(t.removeProject).Doc("delete a Project of the Tenant; its namespace stays").
		Metadata(restfulspec.KeyOpenAPITags, tags).Param(tenant).Param(ws.PathParameter("projectName", "the Project").DataType("string")).
		Returns(200, "OK", apis.TenantSettings{}).Writes(apis.TenantSettings{}))
	ws.Route(ws.POST("/{tenantName}/removal/restart").To(t.restartRemoval).Doc("run the failed Operation that removes a Tenant, or one of its Projects, again").
		Metadata(restfulspec.KeyOpenAPITags, tags).Param(tenant).Param(ws.QueryParameter("project", "one of the Tenant's Projects, instead of the Tenant").DataType("string")).
		Returns(200, "OK", apis.EmptyResponse{}).Returns(403, "They may not delete it", bcode.Bcode{}).Writes(apis.EmptyResponse{}))
	ws.Route(ws.POST("/{tenantName}/upgrade/restart").To(t.restartUpgrade).Doc("run the failed Operation that a Tenant's move to a later version of its blueprint waits for again").
		Metadata(restfulspec.KeyOpenAPITags, tags).Param(tenant).
		Returns(200, "OK", apis.EmptyResponse{}).Returns(403, "They may not change it", bcode.Bcode{}).Writes(apis.EmptyResponse{}))
	ws.Route(ws.GET("/{tenantName}/access").To(t.access).Doc("what there is to tick for a Tenant, all its projects or one of them").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Param(ws.QueryParameter("scope", "limit, tenant or project").DataType("string")).Param(ws.QueryParameter("project", "one of the Tenant's projects").DataType("string")).Returns(200, "OK", apis.TenantAccess{}).Writes(apis.TenantAccess{}))
	ws.Route(ws.PUT("/{tenantName}/access").To(t.setAccess).Doc("tick what a Tenant may use, or what its projects get").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.SetTenantAccess{}).Returns(200, "OK", apis.TenantAccess{}).Writes(apis.TenantAccess{}))
	ws.Route(ws.GET("/{tenantName}/operators").To(t.operators).Doc("who runs and approves the operations of a Tenant's projects, and where in one of them").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Param(ws.QueryParameter("project", "one of the Tenant's projects").DataType("string")).Returns(200, "OK", apis.TenantOperators{}).Writes(apis.TenantOperators{}))
	ws.Route(ws.PUT("/{tenantName}/operators").To(t.setOperators).Doc("set who runs and approves operations, or on which clusters of one project").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.SetTenantOperators{}).Returns(200, "OK", apis.TenantOperators{}).Writes(apis.TenantOperators{}))
	ws.Route(ws.GET("/{tenantName}/rules").To(t.rules).Doc("the Platform's rules given to a Tenant, and those taken for all its projects or one").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Returns(200, "OK", apis.TenantRules{}).Writes(apis.TenantRules{}))
	ws.Route(ws.PUT("/{tenantName}/rules").To(t.setRules).Doc("take the Platform's rules for all a Tenant's projects, or one").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.SetTenantRules{}).Returns(200, "OK", apis.TenantRules{}).Writes(apis.TenantRules{}))
	ws.Route(ws.GET("/{tenantName}/readables").To(t.readables).Doc("what a Tenant's projects, or one of them, may read from outside their own namespaces").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Param(ws.QueryParameter("project", "one of the Tenant's projects").DataType("string")).Returns(200, "OK", apis.TenantReadables{}).Writes(apis.TenantReadables{}))
	ws.Route(ws.PUT("/{tenantName}/readables").To(t.setPrivate).Doc("keep a Config or template the Tenant holds from its projects, or share it with them").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Reads(apis.SetTenantPrivate{}).Returns(200, "OK", apis.TenantReadables{}).Writes(apis.TenantReadables{}))
	ws.Route(ws.GET("/{tenantName}/set_up").To(t.setUp).Doc("what the Platform set up for a Tenant").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Returns(200, "OK", apis.TenantSetUp{}).Writes(apis.TenantSetUp{}))
	ws.Route(ws.GET("/{tenantName}/graph").To(t.graph).Doc("what the Platform set up for a Tenant, place by place").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Returns(200, "OK", apis.TenantGraph{}).Writes(apis.TenantGraph{}))
	ws.Route(ws.GET("/{tenantName}/resources").To(t.resources).Doc("the objects the Platform set up for a Tenant, and what was made for them").Metadata(restfulspec.KeyOpenAPITags, tags).
		Param(tenant).Returns(200, "OK", apis.TenantResources{}).Writes(apis.TenantResources{}))
	ws.Filter(authCheckFilter)
	return ws
}

func (t *tenantSettings) graph(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	name := req.PathParameter("tenantName")
	g, err := ts.TenantGraph(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name)
	if errors.Is(err, tenancy.ErrNotReached) {
		err = refusal(404, "Tenant "+name+" not found")
	}
	out := apis.TenantGraph{Children: []apis.TenantName{}, Places: []apis.GraphPlace{}}
	if g != nil {
		out.TenantName = apis.TenantName(g.TenantName)
		for _, c := range g.Children {
			out.Children = append(out.Children, apis.TenantName(c))
		}
		for _, p := range g.Places {
			at := apis.GraphPlace{Place: p.Place, Project: p.Project, SharedWith: p.SharedWith}
			for _, x := range p.Planes {
				at.Planes = append(at.Planes, apis.GraphPlane(x))
			}
			out.Places = append(out.Places, at)
		}
	}
	write(req, res, out, err)
}

func (t *tenantSettings) resources(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	name, admin := req.PathParameter("tenantName"), slices.Contains(u.UserRoles, service.AdminRole)
	list, err := ts.TenantResources(req.Request.Context(), u.Name, u.Groups, admin, name)
	if errors.Is(err, tenancy.ErrNotReached) {
		err = refusal(404, "Tenant "+name+" not found")
	}
	out := apis.TenantResources{Resources: []apis.TenantResource{}, All: admin}
	for _, r := range list {
		service.WithKStatus(r.Tree)
		out.Resources = append(out.Resources, apis.TenantResource(r))
	}
	write(req, res, out, err)
}

func (t *tenantSettings) setUp(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	name := req.PathParameter("tenantName")
	planes, err := ts.SetUpFor(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name)
	if errors.Is(err, tenancy.ErrNotReached) {
		err = refusal(404, "Tenant "+name+" not found")
	}
	out := apis.TenantSetUp{Planes: []apis.SetUpPlane{}}
	for _, x := range planes {
		at := apis.SetUpPlane{Title: x.Title, Version: x.Version, SharedWith: x.SharedWith, Sets: planeSets(x.Sets), NotReady: x.NotReady, Hidden: x.Hidden}
		if strings.Contains(x.Parameter, schema.ExposeMarker) {
			if ps, err := schema.GenerateParameterSchemas(req.Request.Context(), "parameter: {\n"+x.Parameter+"\n}"); err != nil {
				klog.Warningf("the settings of plane %s: %s", x.Title, err.Error())
			} else {
				at.Settings, at.Values = exposedValues(ps.UI, x.Params)
			}
		}
		out.Planes = append(out.Planes, at)
	}
	write(req, res, out, err)
}

// who is the person asking, under the name and groups Tenants are read and written in: a platform admin's are VelaUX's
// admin group as well, unless a portal's ceiling holds the call below their platform roles.
func (t *tenantSettings) who(req *restful.Request) (*tenancy.Store, *model.User, error) {
	ts, ok := t.Store.(*tenancy.Store)
	if !ok {
		return nil, nil, bcode.ErrNotFound
	}
	name, _ := req.Request.Context().Value(&apis.CtxKeyUser).(string)
	u := &model.User{Name: name}
	if err := t.Store.Get(req.Request.Context(), u); err != nil {
		return nil, nil, bcode.ErrUnauthorized
	}
	known := onHub(req, t.Store, u)
	if slices.Contains(u.UserRoles, service.AdminRole) && service.PortalCeilingFrom(req.Request.Context()) == "" {
		known.Groups = append(slices.Clone(known.Groups), utils.UXAdminGroup)
	}
	return ts, known, nil
}

// settings answers with the Tenant as it now stands, or the hub's refusal in its own words.
func (t *tenantSettings) settings(req *restful.Request, res *restful.Response, ts *tenancy.Store, u *model.User, name string, err error) {
	if err != nil {
		switch {
		case errors.Is(err, tenancy.ErrNotReached), apierrors.IsNotFound(err):
			bcode.ReturnError(req, res, refusal(404, "Tenant "+name+" not found"))
		case apierrors.IsForbidden(err), apierrors.IsInvalid(err), apierrors.IsAlreadyExists(err):
			bcode.ReturnError(req, res, refusal(403, tenancy.HubReason(err)))
		default:
			bcode.ReturnError(req, res, err)
		}
		return
	}
	s, err := ts.TenantSettings(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name)
	if err != nil {
		t.settings(req, res, ts, u, name, err)
		return
	}
	out := apis.TenantSettings{Platform: s.Platform, Name: s.Name, Alias: s.Alias, Parent: s.Parent, Path: s.Path, Admins: s.Admins, Members: s.Members,
		Projects: s.Projects, Home: s.Home, HomeProject: s.HomeProject, Sessions: s.Sessions, AllowedDestinations: s.AllowedDestinations, HubOnly: s.HubOnly, Attributes: s.Attributes, Children: []apis.TenantChild{},
		Can: apis.TenantCan{People: s.Can.People, Children: s.Can.Children, Projects: s.Can.Projects, Policies: s.Can.Policies}}
	out.Removal, out.ChildHook, out.ProjectHook = removalOf(s.Removal), (*apis.RemovalHook)(s.ChildHook), (*apis.RemovalHook)(s.ProjectHook)
	out.Upgrade = upgradeOf(s.Upgrade)
	for project, r := range s.ProjectRemovals {
		if out.ProjectRemovals == nil {
			out.ProjectRemovals = map[string]*apis.Removal{}
		}
		out.ProjectRemovals[project] = removalOf(r)
	}
	out.Sharing, out.Connections = []apis.TenantSharing{}, append([]accessrules.Connection{}, s.Connections...)
	for _, x := range s.Sharing {
		out.Sharing = append(out.Sharing, apis.TenantSharing{Project: x.Project, Rule: x.Rule, Closed: x.Closed})
	}
	out.Clusters = []apis.TenantCluster{}
	for _, c := range s.Clusters {
		out.Clusters = append(out.Clusters, apis.TenantCluster{Name: c.Name, Alias: c.Alias, Labels: c.Labels})
	}
	for _, c := range s.Children {
		out.Children = append(out.Children, apis.TenantChild{Name: c.Name, Alias: c.Alias, Projects: c.Projects, AllowedDestinations: c.AllowedDestinations, HubOnly: c.HubOnly, Removal: removalOf(c.Removal), Upgrade: upgradeOf(c.Upgrade)})
	}
	write(req, res, out, nil)
}

func (t *tenantSettings) handle(req *restful.Request, res *restful.Response, act func(ts *tenancy.Store, u *model.User) (string, error)) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	name, err := act(ts, u)
	t.settings(req, res, ts, u, name, err)
}

func (t *tenantSettings) get(req *restful.Request, res *restful.Response) {
	t.handle(req, res, func(*tenancy.Store, *model.User) (string, error) { return req.PathParameter("tenantName"), nil })
}

func (t *tenantSettings) access(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	scope := req.QueryParameter("scope")
	if scope == "" {
		scope = tenancy.ScopeTenant
	}
	t.writeAccess(req, res, ts, u, scope, req.QueryParameter("project"), nil)
}

func (t *tenantSettings) setAccess(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	var body apis.SetTenantAccess
	if err == nil {
		err = req.ReadEntity(&body)
	}
	if err == nil {
		err = validate.Struct(&body)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	// A refusal says why, so it is told only to someone who reaches the Tenant.
	if _, err := ts.TenantSettings(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), req.PathParameter("tenantName")); err != nil {
		t.settings(req, res, ts, u, req.PathParameter("tenantName"), err)
		return
	}
	t.writeAccess(req, res, ts, u, body.Scope, body.Project, ts.SetAccess(req.Request.Context(), u.Name, u.Groups, req.PathParameter("tenantName"),
		tenancy.AccessChange{Scope: body.Scope, Project: body.Project, Was: body.Was, Ticked: body.Ticked, Limited: body.Limited}))
}

func (t *tenantSettings) operators(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	t.writeOperators(req, res, ts, u, req.QueryParameter("project"), nil)
}

func (t *tenantSettings) setOperators(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	var body apis.SetTenantOperators
	if err == nil {
		err = req.ReadEntity(&body)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	ctx, name := req.Request.Context(), req.PathParameter("tenantName")
	// A refusal says why, so it is told only to someone who reaches the Tenant.
	if _, err := ts.TenantSettings(ctx, u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name); err != nil {
		t.settings(req, res, ts, u, name, err)
		return
	}
	if body.Project != "" {
		clusters := func(of []apis.OperatedCluster) (out []tenancy.OperatedCluster) {
			for _, c := range of {
				out = append(out, tenancy.OperatedCluster(c))
			}
			return out
		}
		err = ts.SetOperatedClusters(ctx, u.Name, u.Groups, name, body.Project, clusters(body.WasClusters), clusters(body.Clusters))
	} else {
		roles := func(of []apis.OperatingRole) (out []tenancy.OperatingRole) {
			for _, r := range of {
				out = append(out, tenancy.OperatingRole(r))
			}
			return out
		}
		err = ts.SetOperatingRoles(ctx, u.Name, u.Groups, name, roles(body.WasRoles), roles(body.Roles))
	}
	t.writeOperators(req, res, ts, u, body.Project, err)
}

func (t *tenantSettings) writeOperators(req *restful.Request, res *restful.Response, ts *tenancy.Store, u *model.User, project string, err error) {
	name := req.PathParameter("tenantName")
	var o *tenancy.Operators
	if err == nil {
		o, err = ts.Operators(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name, project)
	}
	if errors.Is(err, tenancy.ErrAccessChanged) {
		bcode.ReturnError(req, res, refusal(409, err.Error()))
		return
	}
	if err != nil {
		t.settings(req, res, ts, u, name, err)
		return
	}
	out := apis.TenantOperators{CanRoles: o.CanRoles, CanClusters: o.CanClusters}
	for _, r := range o.Roles {
		out.Roles = append(out.Roles, apis.OperatingRole(r))
	}
	for _, c := range o.Clusters {
		out.Clusters = append(out.Clusters, apis.OperatedCluster(c))
	}
	write(req, res, out, nil)
}

func (t *tenantSettings) rules(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	scope := req.QueryParameter("scope")
	if scope == "" {
		scope = tenancy.ScopeTenant
	}
	t.writeRules(req, res, ts, u, scope, req.QueryParameter("project"), nil)
}

func (t *tenantSettings) setRules(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	var body apis.SetTenantRules
	if err == nil {
		err = req.ReadEntity(&body)
	}
	if err == nil {
		err = validate.Struct(&body)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	ctx, name := req.Request.Context(), req.PathParameter("tenantName")
	// A refusal says why, so it is told only to someone who reaches the Tenant.
	if _, err := ts.TenantSettings(ctx, u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name); err != nil {
		t.settings(req, res, ts, u, name, err)
		return
	}
	t.writeRules(req, res, ts, u, body.Scope, body.Project, ts.SetTenantRules(ctx, u.Name, u.Groups, name,
		tenancy.RulesChange{Scope: body.Scope, Project: body.Project, Was: body.Was, Taken: body.Taken}))
}

func (t *tenantSettings) writeRules(req *restful.Request, res *restful.Response, ts *tenancy.Store, u *model.User, scope, project string, err error) {
	name := req.PathParameter("tenantName")
	var c *tenancy.RuleChoices
	if err == nil {
		c, err = ts.TenantRules(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name, scope, project)
	}
	if errors.Is(err, tenancy.ErrAccessChanged) {
		bcode.ReturnError(req, res, refusal(409, err.Error()))
		return
	}
	if err != nil {
		t.settings(req, res, ts, u, name, err)
		return
	}
	out := apis.TenantRules{Rules: []apis.TenantRule{}, Can: c.Can}
	for _, r := range c.Rules {
		out.Rules = append(out.Rules, apis.TenantRule{PlatformRule: platformRule(r.PlatformRule), Taken: r.Taken, From: r.From})
	}
	write(req, res, out, nil)
}

func (t *tenantSettings) readables(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	t.writeReadables(req, res, ts, u, req.QueryParameter("project"), nil)
}

func (t *tenantSettings) setPrivate(req *restful.Request, res *restful.Response) {
	ts, u, err := t.who(req)
	var body apis.SetTenantPrivate
	if err == nil {
		err = req.ReadEntity(&body)
	}
	if err == nil {
		err = validate.Struct(&body)
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	t.writeReadables(req, res, ts, u, "", ts.SetPrivate(req.Request.Context(), u.Name, u.Groups, req.PathParameter("tenantName"), body.Kind, body.Name, body.Private))
}

func (t *tenantSettings) writeReadables(req *restful.Request, res *restful.Response, ts *tenancy.Store, u *model.User, project string, err error) {
	name := req.PathParameter("tenantName")
	out := apis.TenantReadables{Items: []apis.Readable{}}
	if err == nil {
		var items []tenancy.Readable
		if items, out.CanShare, err = ts.Readables(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name, project); err == nil {
			for _, x := range items {
				out.Items = append(out.Items, apis.Readable(x))
			}
			write(req, res, out, nil)
			return
		}
	}
	t.settings(req, res, ts, u, name, err)
}

func (t *tenantSettings) writeAccess(req *restful.Request, res *restful.Response, ts *tenancy.Store, u *model.User, scope, project string, err error) {
	name := req.PathParameter("tenantName")
	var a *tenancy.Access
	if err == nil {
		a, err = ts.Access(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), name, scope, project)
	}
	if errors.Is(err, tenancy.ErrAccessChanged) {
		bcode.ReturnError(req, res, refusal(409, err.Error()))
		return
	}
	if err != nil {
		t.settings(req, res, ts, u, name, err)
		return
	}
	level := func(l tenancy.Level) apis.AccessLevel { return apis.AccessLevel(l) }
	out := apis.TenantAccess{Scope: a.Scope, Project: a.Project, Projects: append([]string{}, a.Projects...), Nodes: []apis.AccessNode{}, Ticked: a.Ticked,
		Above: []apis.AccessSource{}, Limited: a.Limited, Can: a.Can, CanLimit: a.CanLimit}
	for _, n := range a.Nodes {
		out.Nodes = append(out.Nodes, apis.AccessNode{AccessLevel: level(n.Level), Role: n.Role, Deprecated: n.Deprecated})
	}
	for _, x := range a.Above {
		out.Above = append(out.Above, apis.AccessSource{AccessLevel: level(x.Level), From: x.From})
	}
	write(req, res, out, nil)
}

func (t *tenantSettings) people(req *restful.Request, res *restful.Response) {
	t.handle(req, res, func(ts *tenancy.Store, u *model.User) (string, error) {
		name := req.PathParameter("tenantName")
		var body apis.TenantPeople
		if err := req.ReadEntity(&body); err != nil {
			return name, err
		}
		return name, ts.SetPeople(req.Request.Context(), u.Name, u.Groups, name, body.Admins, body.Members)
	})
}

func (t *tenantSettings) policies(req *restful.Request, res *restful.Response) {
	t.handle(req, res, func(ts *tenancy.Store, u *model.User) (string, error) {
		name := req.PathParameter("tenantName")
		var body apis.TenantPolicies
		if err := req.ReadEntity(&body); err != nil {
			return name, err
		}
		return name, ts.SetPolicies(req.Request.Context(), u.Name, u.Groups, name,
			tenancy.Policies{Sessions: body.Sessions, AllowedDestinations: body.AllowedDestinations, Attributes: body.Attributes})
	})
}

func (t *tenantSettings) sharing(req *restful.Request, res *restful.Response) {
	t.handle(req, res, func(ts *tenancy.Store, u *model.User) (string, error) {
		name := req.PathParameter("tenantName")
		var body apis.SetTenantSharing
		if err := req.ReadEntity(&body); err != nil {
			return name, err
		}
		return name, ts.SetSharing(req.Request.Context(), u.Name, u.Groups, name, body.Project, body.Rules)
	})
}

func (t *tenantSettings) addChild(req *restful.Request, res *restful.Response) {
	t.handle(req, res, func(ts *tenancy.Store, u *model.User) (string, error) {
		name := req.PathParameter("tenantName")
		var body apis.NewTenantChild
		if err := req.ReadEntity(&body); err != nil {
			return name, err
		}
		return name, ts.AddChild(req.Request.Context(), u.Name, u.Groups, name, body.Name, body.Alias)
	})
}

func (t *tenantSettings) createTop(req *restful.Request, res *restful.Response) {
	t.handle(req, res, func(ts *tenancy.Store, u *model.User) (string, error) {
		var body apis.NewTenantChild
		if err := req.ReadEntity(&body); err != nil {
			return "", err
		}
		return body.Name, ts.AddChild(req.Request.Context(), u.Name, u.Groups, "", body.Name, body.Alias)
	})
}

func (t *tenantSettings) addProject(req *restful.Request, res *restful.Response) {
	t.handle(req, res, func(ts *tenancy.Store, u *model.User) (string, error) {
		name := req.PathParameter("tenantName")
		var body apis.NewTenantChild
		if err := req.ReadEntity(&body); err != nil {
			return name, err
		}
		return name, ts.AddProject(req.Request.Context(), u.Name, u.Groups, name, body.Name)
	})
}

func (t *tenantSettings) removeChild(req *restful.Request, res *restful.Response) {
	t.remove(req, res, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: req.PathParameter("childName")}})
}

func (t *tenantSettings) removeProject(req *restful.Request, res *restful.Response) {
	t.remove(req, res, &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: req.PathParameter("projectName")}})
}

func (t *tenantSettings) remove(req *restful.Request, res *restful.Response, obj client.Object) {
	t.handle(req, res, func(ts *tenancy.Store, u *model.User) (string, error) {
		name := req.PathParameter("tenantName")
		return name, ts.Remove(req.Request.Context(), u.Name, u.Groups, name, obj)
	})
}
