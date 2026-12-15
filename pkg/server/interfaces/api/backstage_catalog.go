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
	"net/http"
	"net/url"
	"regexp"
	"strings"

	restfulspec "github.com/emicklei/go-restful-openapi/v2"
	"github.com/emicklei/go-restful/v3"

	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagecatalog"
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
	RbacService    service.RBACService             `inject:""`
	mode           string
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

	ws.Route(ws.GET("/catalog-info.yaml").To(b.hubCatalog).
		Doc("this hub's applications as Backstage entities, those in the caller's projects; YAML, or JSON with Accept: application/json").
		Metadata(restfulspec.KeyOpenAPITags, tags).
		Do(query).
		Param(ws.QueryParameter("hub", "qualify every name with this hub, as a Global Portal asks").DataType("string")).
		Filter(KeyMayList(b.RbacService, "application")).
		Returns(403, "the caller may read no project", nil))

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
