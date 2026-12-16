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
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"

	servercfg "github.com/kubevela/velaux/pkg/server/config"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagecatalog"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const (
	mimeYAML = "application/yaml"
	// defaultCatalogExclude is left out of the catalog unless asked otherwise,
	// as the backstage addon's connector leaves it out: the addons' own.
	defaultCatalogExclude = "vela-system"
)

// catalogName is a hub or namespace name: never a dot, so a hub qualifies a
// name unambiguously.
var catalogName = regexp.MustCompile(`^[a-z0-9]([-a-z0-9]*[a-z0-9])?$`)

type backstageCatalog struct {
	CatalogService service.BackstageCatalogService `inject:""`
	// TemplateService serves the hub's definitions as software templates.
	TemplateService service.BackstageTemplateService `inject:""`
	RbacService     service.RBACService              `inject:""`
	AllHubsService  service.AllHubsService           `inject:""`
	UserService     service.UserService              `inject:""`
	mode            string
}

// NewBackstageCatalog is the API serving Applications as a Backstage catalog,
// for Backstage to read as a url Location.
func NewBackstageCatalog(mode string) Interface {
	return &backstageCatalog{mode: mode}
}

func (b *backstageCatalog) GetWebServiceRoute() *restful.WebService {
	ws := new(restful.WebService)
	ws.Path(versionPrefix+"/catalog/backstage").
		Produces(mimeYAML, restful.MIME_JSON, "text/yaml", "text/plain", "*/*").
		Doc("api for reading applications as a Backstage catalog")
	tags := []string{"backstage"}

	query := func(b *restful.RouteBuilder) {
		b.Param(ws.QueryParameter("excludeNamespaces", "namespaces left out, comma-separated; default vela-system, empty lists every one").DataType("string")).
			Param(ws.QueryParameter("linkBase", "VelaUX's address for the links, where this VelaUX has no public URL set").DataType("string")).
			Returns(200, "OK", []backstagecatalog.Entity{}).
			Returns(304, "Not Modified", nil)
	}

	templateQuery := func(b *restful.RouteBuilder) {
		b.Param(ws.QueryParameter("excludeNamespaces", "namespaces never offered, comma-separated; default vela-system, as the catalog leaves it out").DataType("string")).
			Param(ws.QueryParameter("components", "component types that get a template, comma-separated, * for every one; default webservice, worker, task, cron-task, daemon, statefulset").DataType("string")).
			Param(ws.QueryParameter("traits", "traits each template offers, comma-separated, * for every one that applies; default scaler, gateway, resource, env, labels, annotations, storage, hpa, backstage").DataType("string")).
			Param(ws.QueryParameter("linkBase", "VelaUX's address for the run's link, where this VelaUX has no public URL set").DataType("string")).
			Returns(200, "OK", nil).
			Returns(304, "Not Modified", nil)
	}

	if b.mode == servercfg.ModePortal {
		// Each hub checks the caller's own permissions; the portal adds none.
		ws.Route(ws.GET("/catalog-info.yaml").To(b.portalIndex).
			Doc("a Location per hub whose catalog the caller may read, for Backstage to follow").
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Do(query).
			Returns(403, "no hub's catalog may be read", nil))
		ws.Route(ws.GET("/hubs/{hub}/catalog-info.yaml").To(b.portalHub).
			Doc("one hub's applications as Backstage entities, its names qualified with the hub, its Domain first").
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Param(ws.PathParameter("hub", "the hub").DataType("string")).
			Do(query).
			Returns(403, "the hub refuses the caller", nil).
			Returns(503, "the hub cannot be read now; Backstage keeps its entities", nil))
		ws.Route(ws.GET("/templates.yaml").To(b.portalTemplatesIndex).
			Doc("a Location per hub whose software templates the caller may read, for Backstage to follow").
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Do(templateQuery).
			Returns(403, "no hub's templates may be read", nil))
		ws.Route(ws.GET("/hubs/{hub}/templates.yaml").To(b.portalTemplates).
			Doc("one hub's software templates, their names qualified with the hub").
			Metadata(restfulspec.KeyOpenAPITags, tags).
			Param(ws.PathParameter("hub", "the hub").DataType("string")).
			Do(templateQuery).
			Returns(403, "the hub refuses the caller", nil).
			Returns(503, "the hub cannot be read now; Backstage keeps its templates", nil))
		ws.Filter(authCheckFilter)
		ws.Filter(b.enabledUser)
		return ws
	}

	ws.Route(ws.GET("/catalog-info.yaml").To(b.hubCatalog).
		Doc("this hub's applications as Backstage entities, those in the caller's projects; YAML, or JSON with Accept: application/json").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Do(query).
		Param(ws.QueryParameter("hub", "qualify every name with this hub, as a Global Portal asks").DataType("string")).
		Filter(KeyMayList(b.RbacService, "application")).
		Returns(403, "the caller may read no project", nil))
	ws.Route(ws.GET("/templates.yaml").To(b.hubTemplates).
		Doc("a Backstage software template per component type named, drawn from its parameters and form hints; YAML, or JSON with Accept: application/json").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Do(templateQuery).
		Param(ws.QueryParameter("hub", "qualify every name with this hub, as a Global Portal asks").DataType("string")).
		Filter(KeyMayList(b.RbacService, "definition")).
		Returns(403, "the caller may not read definition schemas", nil))

	ws.Filter(authCheckFilter)
	return ws
}

// catalogRead is the read the query asks for, refused when malformed.
func catalogRead(req *restful.Request) (service.CatalogRead, error) {
	read := service.CatalogRead{Hub: req.QueryParameter("hub"), LinkBase: req.QueryParameter("linkBase")}
	if read.Hub != "" && !catalogName.MatchString(read.Hub) {
		return read, bcode.ErrBackstageCatalogQuery
	}
	if read.LinkBase != "" {
		u, err := url.Parse(read.LinkBase)
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return read, bcode.ErrBackstageCatalogQuery
		}
	}
	exclude := defaultCatalogExclude
	if values, ok := req.Request.URL.Query()["excludeNamespaces"]; ok {
		exclude = strings.Join(values, ",")
	}
	for _, ns := range strings.Split(exclude, ",") {
		if ns = strings.TrimSpace(ns); ns == "" {
			continue
		} else if !catalogName.MatchString(ns) {
			return read, bcode.ErrBackstageCatalogQuery
		}
		read.ExcludeNamespaces = append(read.ExcludeNamespaces, strings.TrimSpace(ns))
	}
	return read, nil
}

func (b *backstageCatalog) hubCatalog(req *restful.Request, res *restful.Response) {
	read, err := catalogRead(req)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	entities, err := b.CatalogService.HubEntities(req.Request.Context(), read)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	writeEntities(req, res, entities)
}

// wantsJSON is whether the caller asked for JSON rather than YAML.
func wantsJSON(req *restful.Request) bool {
	return strings.Contains(req.HeaderParameter("Accept"), restful.MIME_JSON)
}

// writeEntities answers with entities as JSON or YAML, as asked.
func writeEntities(req *restful.Request, res *restful.Response, entities []backstagecatalog.Entity) {
	if wantsJSON(req) {
		if entities == nil {
			entities = []backstagecatalog.Entity{}
		}
		body, err := json.Marshal(entities)
		if err != nil {
			bcode.ReturnError(req, res, err)
			return
		}
		writeCatalog(req, res, restful.MIME_JSON, body)
		return
	}
	body, err := backstagecatalog.YAML(entities)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	writeCatalog(req, res, mimeYAML, body)
}

// writeCatalog answers with body, tagged with its hash: a caller holding the
// same tag gets 304 and no body, and one taking gzip gets it gzipped.
func writeCatalog(req *restful.Request, res *restful.Response, contentType string, body []byte) {
	sum := sha256.Sum256(append([]byte(contentType+"\n"), body...))
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w := res.ResponseWriter
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Vary", "Accept, Accept-Encoding")
	if match := req.HeaderParameter("If-None-Match"); match != "" && strings.Contains(match, etag) {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", contentType)
	if !strings.Contains(req.HeaderParameter("Accept-Encoding"), "gzip") {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(body)
		return
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.WriteHeader(http.StatusOK)
	zw := gzip.NewWriter(w)
	_, _ = zw.Write(body)
	_ = zw.Close()
}

// enabledUser lets only a user who still exists and is enabled read the
// catalog across hubs, as All Hubs does; a key's call goes on to the hubs,
// which hold it to the key's sets.
func (b *backstageCatalog) enabledUser(req *restful.Request, res *restful.Response, chain *restful.FilterChain) {
	(&allHubs{UserService: b.UserService}).enabledUser(req, res, chain)
}

// portalIndex is a Location per hub, its target relative so it resolves
// against wherever Backstage read the index from. Backstage keeps a Location's
// earlier read whole when any of its targets fails, so one Location per hub
// lets the others update while one is down.
func (b *backstageCatalog) portalIndex(req *restful.Request, res *restful.Response) {
	if _, err := catalogRead(req); err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	user, _ := req.Request.Context().Value(&apis.CtxKeyUser).(string)
	hubs, err := b.AllHubsService.CatalogHubs(req.Request.Context(), user)
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	if len(hubs) == 0 {
		// Backstage would take an empty index as every hub gone, and delete their entities.
		bcode.ReturnError(req, res, bcode.ErrForbidden.SetMessage("no hub's catalog may be read here"))
		return
	}
	query := ""
	if req.Request.URL.RawQuery != "" {
		query = "?" + req.Request.URL.RawQuery
	}
	locations := make([]backstagecatalog.Entity, 0, len(hubs))
	for _, h := range hubs {
		locations = append(locations, backstagecatalog.Location("kubevela-hub-"+h,
			"Hub "+h+" of this VelaUX Global Portal.", "./hubs/"+h+"/catalog-info.yaml"+query))
	}
	writeEntities(req, res, locations)
}

// portalHub is one hub's catalog. A hub that cannot be read now answers 503,
// with Retry-After where it asked to be left a while, so Backstage keeps
// that hub's entities and reads it again later.
func (b *backstageCatalog) portalHub(req *restful.Request, res *restful.Response) {
	read, err := catalogRead(req)
	hub := req.PathParameter("hub")
	if err == nil && !catalogName.MatchString(hub) {
		err = bcode.ErrBackstageCatalogQuery
	}
	if err != nil {
		bcode.ReturnError(req, res, err)
		return
	}
	read.LinkBase = b.CatalogService.LinkBase(read.LinkBase)
	user, _ := req.Request.Context().Value(&apis.CtxKeyUser).(string)
	entities, err := b.AllHubsService.HubCatalog(req.Request.Context(), user, hub, read)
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
	writeEntities(req, res, entities)
}
