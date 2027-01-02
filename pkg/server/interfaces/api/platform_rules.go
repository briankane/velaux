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

	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// platformRules says which Tenants may use what the Platform keeps: cluster-scoped kinds, and namespaces of its own. It
// is for the Platform's admins, and a change is written as them.
type platformRules struct {
	Store datastore.DataStore `inject:"datastore"`
}

// NewPlatformRules is the Platform's rules API.
func NewPlatformRules() Interface {
	return &platformRules{}
}

func (p *platformRules) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix + "/platform_rules").Consumes(restful.MIME_JSON).Produces(restful.MIME_JSON).
		Doc("the Platform's rules, and which Tenants each is for")
	tags := []string{"tenant"}
	ws.Route(ws.GET("").To(p.list).Doc("every rule, and whom it is for").Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.PlatformRules{}).Writes(apis.PlatformRules{}))
	ws.Route(ws.PUT("").To(p.setFor).Doc("say whom a rule is for").Metadata(restfulspec.KeyOpenAPITags, tags).
		Reads(apis.SetRuleFor{}).Returns(200, "OK", apis.PlatformRules{}).Writes(apis.PlatformRules{}))
	ws.Route(ws.GET("/in_use").To(p.inUse).Doc("Applications using what their projects may no longer").Metadata(restfulspec.KeyOpenAPITags, tags).
		Returns(200, "OK", apis.StillInUse{}).Writes(apis.StillInUse{}))
	ws.Filter(authCheckFilter)
	return ws
}

func (p *platformRules) inUse(req *restful.Request, res *restful.Response) {
	ts, u, err := (&tenantSettings{Store: p.Store}).who(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	apps, err := ts.StillInUse(req.Request.Context(), slices.Contains(u.UserRoles, service.AdminRole))
	if errors.Is(err, tenancy.ErrNotReached) {
		err = bcode.ErrForbidden
	}
	out := apis.StillInUse{Applications: []apis.InUse{}}
	for _, x := range apps {
		out.Applications = append(out.Applications, apis.InUse(x))
	}
	write(req, res, out, err)
}

func (p *platformRules) list(req *restful.Request, res *restful.Response) {
	p.answer(req, res, nil)
}

func (p *platformRules) setFor(req *restful.Request, res *restful.Response) {
	ts, u, err := (&tenantSettings{Store: p.Store}).who(req)
	var body apis.SetRuleFor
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
	p.answer(req, res, ts.SetRuleFor(req.Request.Context(), u.Name, u.Groups, slices.Contains(u.UserRoles, service.AdminRole), tenancy.RuleFor(body)))
}

// answer is the rules as they now stand, or why they did not change.
func (p *platformRules) answer(req *restful.Request, res *restful.Response, err error) {
	ts, u, werr := (&tenantSettings{Store: p.Store}).who(req)
	if werr != nil {
		bcode.ReturnError(req, res, werr)
		return
	}
	var rules []tenancy.PlatformRule
	var places []tenancy.RulePlace
	if err == nil {
		rules, err = ts.PlatformRules(req.Request.Context(), slices.Contains(u.UserRoles, service.AdminRole))
	}
	if err == nil {
		places, err = ts.RulePlaces(req.Request.Context())
	}
	switch {
	case err == nil:
	case errors.Is(err, tenancy.ErrNotReached):
		err = bcode.ErrForbidden
	case errors.Is(err, tenancy.ErrAccessChanged):
		err = refusal(409, err.Error())
	case apierrors.IsForbidden(err), apierrors.IsInvalid(err):
		err = refusal(403, tenancy.HubReason(err))
	}
	out := apis.PlatformRules{Rules: []apis.PlatformRule{}, Tenants: []apis.RulePlace{},
		Can: err == nil && ts.MaySetRules(req.Request.Context(), u.Name, u.Groups)}
	for _, x := range places {
		out.Tenants = append(out.Tenants, apis.RulePlace(x))
	}
	for _, r := range rules {
		out.Rules = append(out.Rules, platformRule(r))
	}
	write(req, res, out, err)
}

func platformRule(r tenancy.PlatformRule) apis.PlatformRule {
	out := apis.PlatformRule{Kind: r.Kind, Config: r.Config, Name: r.Name, Title: r.Title, Read: r.Read, Namespaces: r.Namespaces, Clusters: r.Clusters,
		OwnNames: r.OwnNames, Tenants: r.Tenants, Projects: r.Projects}
	for _, w := range r.Write {
		out.Write = append(out.Write, apis.RuleKind(w))
	}
	return out
}
