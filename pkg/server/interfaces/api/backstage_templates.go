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
	"encoding/json"
	"errors"
	"strconv"
	"strings"

	"github.com/emicklei/go-restful/v3"

	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagecatalog"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagetemplate"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// templateRead is the templates read the query asks for, refused when malformed.
func templateRead(req *restful.Request) (service.TemplateRead, error) {
	cr, err := catalogRead(req)
	if err != nil {
		return service.TemplateRead{}, err
	}
	read := service.TemplateRead{Hub: cr.Hub, LinkBase: cr.LinkBase, ExcludeNamespaces: cr.ExcludeNamespaces}
	if read.Components, err = templateNames(req, "components"); err != nil {
		return read, err
	}
	if read.Traits, err = templateNames(req, "traits"); err != nil {
		return read, err
	}
	return read, nil
}

// templateNames is a comma-separated list of names or *, as the query has it;
// none is nil, so the read takes the defaults.
func templateNames(req *restful.Request, param string) ([]string, error) {
	var out []string
	for _, n := range strings.Split(req.QueryParameter(param), ",") {
		if n = strings.TrimSpace(n); n == "" {
			continue
		}
		if n != "*" && !catalogName.MatchString(n) {
			return nil, bcode.ErrBackstageTemplateQuery
		}
		out = append(out, n)
	}
	return out, nil
}

func (b *backstageCatalog) hubTemplates(req *restful.Request, res *restful.Response) {
	read, err := templateRead(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	templates, err := b.TemplateService.HubTemplates(req.Request.Context(), read)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	docs := make([]json.RawMessage, 0, len(templates))
	for _, t := range templates {
		raw, err := t.MarshalJSON()
		if err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		docs = append(docs, raw)
	}
	writeTemplates(req, res, docs)
}

// writeTemplates answers with the Templates as a JSON array or a YAML stream,
// as asked, each keeping its keys in order: Backstage draws a form's fields
// in the order its schema lists them.
func writeTemplates(req *restful.Request, res *restful.Response, docs []json.RawMessage) {
	if wantsJSON(req) {
		body, err := json.Marshal(docs)
		if err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		writeCatalog(req, res, restful.MIME_JSON, body)
		return
	}
	body, err := backstagetemplate.YAML(docs...)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	writeCatalog(req, res, mimeYAML, body)
}

// portalTemplatesIndex is a Location per hub, as portalIndex is for the
// catalog, so one hub down leaves the others' templates updating.
func (b *backstageCatalog) portalTemplatesIndex(req *restful.Request, res *restful.Response) {
	if _, err := templateRead(req); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	user, _ := req.Request.Context().Value(&apis.CtxKeyUser).(string)
	hubs, err := b.AllHubsService.TemplateHubs(req.Request.Context(), user)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	if len(hubs) == 0 {
		// Backstage would take an empty index as every hub gone, and delete their templates.
		bcode.ReturnError(req, res, bcode.ErrForbidden.SetMessage("no hub's templates may be read here"))
		return
	}
	query := ""
	if req.Request.URL.RawQuery != "" {
		query = "?" + req.Request.URL.RawQuery
	}
	locations := make([]backstagecatalog.Entity, 0, len(hubs))
	for _, h := range hubs {
		locations = append(locations, backstagecatalog.Location("kubevela-templates-"+h,
			"Software templates of hub "+h+" of this VelaUX Global Portal.", "./hubs/"+h+"/templates.yaml"+query))
	}
	writeEntities(req, res, locations)
}

// portalTemplates is one hub's software templates; a hub that cannot be read
// now answers 503, as portalHub does.
func (b *backstageCatalog) portalTemplates(req *restful.Request, res *restful.Response) {
	read, err := templateRead(req)
	hub := req.PathParameter("hub")
	if err == nil && !catalogName.MatchString(hub) {
		err = bcode.ErrBackstageCatalogQuery
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	read.Hub = ""
	read.LinkBase = b.CatalogService.LinkBase(read.LinkBase)
	user, _ := req.Request.Context().Value(&apis.CtxKeyUser).(string)
	docs, err := b.AllHubsService.HubTemplates(req.Request.Context(), user, hub, read)
	if err != nil {
		var busy *service.HubBusyError
		if errors.As(err, &busy) {
			res.Header().Set("Retry-After", strconv.Itoa(int(busy.Wait.Seconds())))
		}
		var code *bcode.Bcode
		if errors.As(err, &code) {
			err = code
		}
		bcode.ReturnError(req, res, err)
		return
	}
	writeTemplates(req, res, docs)
}
