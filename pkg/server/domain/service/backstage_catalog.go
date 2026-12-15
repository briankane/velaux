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

package service

import (
	"context"
	"sort"
	"sync"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagecatalog"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// catalogReadFor is how long a hub's Applications, and VelaUX's records of
// them, are shared between catalog reads. Backstage reads about every two
// minutes, so this bounds the list calls, not how fresh the catalog is.
const catalogReadFor = 15 * time.Second

// CatalogRead shapes a read of the Backstage catalog.
type CatalogRead struct {
	// ExcludeNamespaces are left out; empty lists every namespace.
	ExcludeNamespaces []string
	// LinkBase is the address "Open in VelaUX" links start with, where the
	// server has no public URL of its own.
	LinkBase string
	// Hub qualifies every name with it, for a Global Portal.
	Hub string
}

// BackstageCatalogService serves Applications as Backstage catalog entities.
type BackstageCatalogService interface {
	// HubEntities is this hub's Applications as entities: those in the
	// projects whose applications the caller may read. A caller who may read
	// no project at all is refused.
	HubEntities(ctx context.Context, read CatalogRead) ([]backstagecatalog.Entity, error)
	// LinkBase is where links open: this VelaUX's own address where it knows
	// it, else asked.
	LinkBase(asked string) string
}

type backstageCatalogServiceImpl struct {
	Store       datastore.DataStore `inject:"datastore"`
	KubeClient  client.Client       `inject:"kubeClient"`
	RbacService RBACService         `inject:""`
	// PublicURL is where users reach this VelaUX, for the links.
	PublicURL string

	now  func() time.Time
	mu   sync.Mutex
	read *catalogSnapshot
}

// catalogSnapshot is a hub's Applications, each with the VelaUX record it is
// known by, as read at at.
type catalogSnapshot struct {
	at   time.Time
	apps []catalogApp
}

type catalogApp struct {
	cr     *v1beta1.Application
	record *model.Application
}

// NewBackstageCatalogService serves the Backstage catalog, linking to publicURL when set.
func NewBackstageCatalogService(publicURL string) BackstageCatalogService {
	return &backstageCatalogServiceImpl{PublicURL: publicURL, now: time.Now}
}

func (s *backstageCatalogServiceImpl) HubEntities(ctx context.Context, read CatalogRead) ([]backstagecatalog.Entity, error) {
	allowed, err := s.readableProjects(ctx)
	if err != nil {
		return nil, err
	}
	snap, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	// A portal's links open the portal; a direct read's open this VelaUX,
	// at its own address where it knows it.
	opts := backstagecatalog.Options{LinkBase: s.PublicURL, Hub: read.Hub}
	if opts.LinkBase == "" || read.Hub != "" {
		opts.LinkBase = read.LinkBase
	}
	var out []backstagecatalog.Entity
	for _, a := range snap.apps {
		if !allowed[a.record.Project] || !backstagecatalog.Listed(a.cr, read.ExcludeNamespaces) {
			continue
		}
		status := summariseEnv("", &a.cr.Status)
		out = append(out, backstagecatalog.Entities(backstagecatalog.Application{
			CR: a.cr, Name: a.record.Name, Health: status.Health, WorkflowPhase: status.Workflow,
		}, opts)...)
	}
	return out, nil
}

func (s *backstageCatalogServiceImpl) LinkBase(asked string) string {
	if s.PublicURL != "" {
		return s.PublicURL
	}
	return asked
}

// readableProjects is the projects whose applications the caller may read
// in detail; none at all is refused.
func (s *backstageCatalogServiceImpl) readableProjects(ctx context.Context) (map[string]bool, error) {
	entities, err := s.Store.List(ctx, &model.Project{}, nil)
	if err != nil {
		return nil, err
	}
	allowed := map[string]bool{}
	for _, e := range entities {
		name := e.(*model.Project).Name
		ok, err := s.RbacService.Allows(ctx, "application", func(param string) string {
			if param == "projectName" {
				return name
			}
			return ""
		}, actionDetail)
		if err != nil {
			return nil, err
		}
		if ok {
			allowed[name] = true
		}
	}
	if len(allowed) == 0 {
		return nil, bcode.ErrForbidden
	}
	return allowed, nil
}

// snapshot is the hub's Applications with their VelaUX records, read again
// once catalogReadFor old. An Application VelaUX has no record of yet is left
// out until its sync makes one.
func (s *backstageCatalogServiceImpl) snapshot(ctx context.Context) (*catalogSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.read != nil && now.Sub(s.read.at) < catalogReadFor {
		return s.read, nil
	}
	// Read as VelaUX, not as the caller: the snapshot is shared, and each
	// caller is held to their projects above.
	listCtx, cancel := context.WithTimeout(context.Background(), hubReadTimeout)
	defer cancel()
	var list v1beta1.ApplicationList
	if err := s.KubeClient.List(listCtx, &list); err != nil {
		return nil, err
	}
	entities, err := s.Store.List(ctx, &model.Application{}, nil)
	if err != nil {
		return nil, err
	}
	records := make(map[string]*model.Application, len(entities))
	for _, e := range entities {
		a := e.(*model.Application)
		records[a.Name] = a
	}
	snap := &catalogSnapshot{at: now}
	for i := range list.Items {
		cr := &list.Items[i]
		if record := recordOf(cr, records); record != nil {
			snap.apps = append(snap.apps, catalogApp{cr: cr, record: record})
		}
	}
	sort.Slice(snap.apps, func(i, j int) bool {
		a, b := snap.apps[i].cr, snap.apps[j].cr
		if a.Namespace != b.Namespace {
			return a.Namespace < b.Namespace
		}
		return a.Name < b.Name
	})
	s.read = snap
	return snap, nil
}

// recordOf is the VelaUX record cr is known by, named as the sync names it:
// by the app it was deployed from when VelaUX made it; otherwise by its own
// name, or <name>-<namespace> where another namespace's took the name first.
func recordOf(cr *v1beta1.Application, records map[string]*model.Application) *model.Application {
	if name := cr.Annotations[oam.AnnotationAppName]; name != "" {
		return records[name]
	}
	if r, ok := records[cr.Name+"-"+cr.Namespace]; ok {
		return r
	}
	if r, ok := records[cr.Name]; ok && r.Labels[model.LabelSyncNamespace] == cr.Namespace {
		return r
	}
	return nil
}
