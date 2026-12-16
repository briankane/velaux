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
	"errors"
	"sort"
	"strings"
	"sync"
	"time"

	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/types"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service/backstagetemplate"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// DefaultTemplateComponents are the component types that get a template when
// a read names none: the workload types people start from.
var DefaultTemplateComponents = []string{"webservice", "worker", "task", "cron-task", "daemon", "statefulset"}

// DefaultTemplateTraits are the traits each template offers when a read names none.
var DefaultTemplateTraits = []string{"scaler", "gateway", "resource", "env", "labels", "annotations", "storage", "hpa", "backstage"}

// TemplateRead shapes a read of the Backstage software templates.
type TemplateRead struct {
	// Components are the component types that get a template; "*" is every one.
	Components []string
	// Traits are those offered on each template's Traits page; "*" is every one that applies.
	Traits []string
	// LinkBase is VelaUX's address for the run's link, where the server has
	// no public URL of its own.
	LinkBase string
	// Hub qualifies every name with it, for a Global Portal.
	Hub string
	// ExcludeNamespaces are never offered, as the catalog leaves them out:
	// an Application made there would not show up in it.
	ExcludeNamespaces []string
}

// BackstageTemplateService serves a hub's component definitions as Backstage
// software templates.
type BackstageTemplateService interface {
	// HubTemplates is a Template per component type the read names that the
	// caller may use in at least one of their environments' namespaces. A
	// caller who may not read definition schemas is refused.
	HubTemplates(ctx context.Context, read TemplateRead) ([]*backstagetemplate.Map, error)
}

type backstageTemplateServiceImpl struct {
	Store             datastore.DataStore `inject:"datastore"`
	ServerKubeClient  client.Client       `inject:"serverKubeClient"`
	RbacService       RBACService         `inject:""`
	DefinitionService DefinitionService   `inject:""`
	// PublicURL is where users reach this VelaUX, for the run's link.
	PublicURL string

	now  func() time.Time
	mu   sync.Mutex
	read *templateSnapshot
}

// templateSnapshot is what every reader's templates are made from, read as
// VelaUX at at.
type templateSnapshot struct {
	at         time.Time
	components []templateDefinition
	// traits are each component type's applicable traits.
	traits   map[string][]templateDefinition
	envs     []*model.Env
	projects map[string]*model.Project
	clusters []string
	addons   map[string]bool
}

type templateDefinition struct {
	base    *apisv1.DefinitionBase
	detail  *apisv1.DetailDefinitionResponse
	version string
}

// NewBackstageTemplateService serves the Backstage templates, linking to publicURL when set.
func NewBackstageTemplateService(publicURL string) BackstageTemplateService {
	return &backstageTemplateServiceImpl{PublicURL: publicURL, now: time.Now}
}

// templateSkipped remembers the definitions logged as left out, so each
// reason is logged once.
var templateSkipped sync.Map

func skipTemplate(definition, reason string) {
	if _, logged := templateSkipped.LoadOrStore(definition+"\x00"+reason, true); !logged {
		klog.Infof("no Backstage template for %s: %s", definition, reason)
	}
}

func (s *backstageTemplateServiceImpl) HubTemplates(ctx context.Context, read TemplateRead) ([]*backstagetemplate.Map, error) {
	if ok, err := s.RbacService.Allows(ctx, "definition", noPathParameters, actionSchema); err != nil {
		return nil, err
	} else if !ok {
		return nil, bcode.ErrForbidden.SetMessage("reading templates needs definition schemas: grant schema-reader")
	}
	snap, err := s.snapshot()
	if err != nil {
		return nil, err
	}
	namespaces, envNames, err := s.readableNamespaces(ctx, snap, read.ExcludeNamespaces)
	if err != nil {
		return nil, err
	}
	clusters := []string(nil)
	if ok, err := s.RbacService.Allows(ctx, "cluster", noPathParameters, actionList); err == nil && ok {
		clusters = snap.clusters
	}
	hubCtx := backstagetemplate.Context{Clusters: clusters, Envs: envNames, AddonOn: func(name string) bool { return snap.addons[name] }}
	linkBase := s.PublicURL
	if linkBase == "" || read.Hub != "" {
		linkBase = read.LinkBase
	}
	components := orDefault(read.Components, DefaultTemplateComponents)
	traits := orDefault(read.Traits, DefaultTemplateTraits)

	var out []*backstagetemplate.Map
	for _, c := range snap.components {
		name := c.base.Name
		if !named(components, name) {
			continue
		}
		if c.base.RequiresAddon != "" && !snap.addons[c.base.RequiresAddon] {
			skipTemplate(name, "it needs the "+c.base.RequiresAddon+" addon, which isn't enabled")
			continue
		}
		var usable []backstagetemplate.Namespace
		for _, ns := range namespaces {
			if !containsName(c.base.UnusableIn, ns.Name) {
				usable = append(usable, ns)
			}
		}
		if len(usable) == 0 {
			// Per reader: one may have a namespace another hasn't.
			continue
		}
		def := backstagetemplate.Definition{
			Name:   name,
			Title:  backstagetemplate.Title(c.base.Alias, name),
			Schema: c.detail.APISchema,
			UI:     c.detail.UISchema,
		}
		form, err := backstagetemplate.ComponentForm(def, hubCtx)
		var refused *backstagetemplate.Refusal
		if errors.As(err, &refused) {
			skipTemplate(name, refused.Error())
			continue
		}
		if err != nil {
			return nil, err
		}
		in := backstagetemplate.Input{Definition: def, Description: c.base.Description, Version: c.version, Form: form,
			Namespaces: usable, Hub: read.Hub, LinkBase: linkBase}
		for _, t := range snap.traits[name] {
			if !named(traits, t.base.Name) {
				continue
			}
			if t.base.RequiresAddon != "" && !snap.addons[t.base.RequiresAddon] {
				continue
			}
			branch, err := backstagetemplate.TraitBranch(backstagetemplate.Definition{
				Name: t.base.Name, Title: backstagetemplate.Title(t.base.Alias, t.base.Name),
				Schema: t.detail.APISchema, UI: t.detail.UISchema,
			}, hubCtx)
			if errors.As(err, &refused) {
				skipTemplate("trait "+t.base.Name, refused.Error())
				continue
			}
			if err != nil {
				return nil, err
			}
			in.Traits = append(in.Traits, branch)
		}
		out = append(out, backstagetemplate.Template(in))
	}
	return out, nil
}

func noPathParameters(string) string { return "" }

func orDefault(list, dflt []string) []string {
	if len(list) == 0 {
		return dflt
	}
	return list
}

// named is whether list names name, or holds "*".
func named(list []string, name string) bool {
	for _, n := range list {
		if n == "*" || n == name {
			return true
		}
	}
	return false
}

func containsName(list []string, name string) bool {
	for _, n := range list {
		if n == name {
			return true
		}
	}
	return false
}

// readableNamespaces are the namespaces of the environments the caller may
// read, labelled with the env and project: VelaUX's sync puts an Application
// made outside it in the project of the env holding its namespace, so the
// label says where it lands. A namespace no env holds would land in the
// default project, so it is never offered, nor one the read excludes.
func (s *backstageTemplateServiceImpl) readableNamespaces(ctx context.Context, snap *templateSnapshot, exclude []string) ([]backstagetemplate.Namespace, []string, error) {
	var out []backstagetemplate.Namespace
	var envNames []string
	seen := map[string]bool{}
	for _, env := range snap.envs {
		ok, err := s.RbacService.Allows(ctx, "environment", func(param string) string {
			if param == "projectName" {
				return env.Project
			}
			return ""
		}, actionDetail)
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			continue
		}
		envNames = append(envNames, env.Name)
		if env.Namespace == "" || seen[env.Namespace] || containsName(exclude, env.Namespace) {
			continue
		}
		seen[env.Namespace] = true
		project := env.Project
		if p := snap.projects[env.Project]; p != nil && p.Alias != "" {
			project = p.Alias
		}
		out = append(out, backstagetemplate.Namespace{
			Name:  env.Namespace,
			Label: env.Namespace + " (env " + firstNonEmpty(env.Alias, env.Name) + ", project " + project + ")",
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, envNames, nil
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

// snapshot is the hub's definitions, envs, clusters and addons, read again
// once catalogReadFor old. Every read is VelaUX's own: each caller is held to
// what they may read in HubTemplates.
func (s *backstageTemplateServiceImpl) snapshot() (*templateSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.read != nil && now.Sub(s.read.at) < catalogReadFor {
		return s.read, nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), hubReadTimeout)
	defer cancel()
	snap := &templateSnapshot{at: now, traits: map[string][]templateDefinition{}, projects: map[string]*model.Project{}, addons: map[string]bool{}}

	envs, err := s.Store.List(ctx, &model.Env{}, nil)
	if err != nil {
		return nil, err
	}
	var namespaces []string
	for _, e := range envs {
		env := e.(*model.Env)
		snap.envs = append(snap.envs, env)
		if env.Namespace != "" {
			namespaces = append(namespaces, env.Namespace)
		}
	}
	projects, err := s.Store.List(ctx, &model.Project{}, nil)
	if err != nil {
		return nil, err
	}
	for _, p := range projects {
		snap.projects[p.(*model.Project).Name] = p.(*model.Project)
	}
	clusters, err := s.Store.List(ctx, &model.Cluster{}, nil)
	if err != nil {
		return nil, err
	}
	for _, c := range clusters {
		snap.clusters = append(snap.clusters, c.(*model.Cluster).Name)
	}
	sort.Strings(snap.clusters)
	var apps v1beta1.ApplicationList
	if err := s.ServerKubeClient.List(ctx, &apps, client.InNamespace(types.DefaultKubeVelaNS)); err != nil {
		return nil, err
	}
	for _, a := range apps.Items {
		if name, ok := strings.CutPrefix(a.Name, "addon-"); ok && a.DeletionTimestamp == nil {
			snap.addons[name] = true
		}
	}

	bases, err := s.DefinitionService.ListDefinitions(ctx, DefinitionQueryOption{Type: componentKind, Namespaces: namespaces})
	if err != nil {
		return nil, err
	}
	traitDetails := map[string]templateDefinition{}
	for _, b := range bases {
		detail, err := s.DefinitionService.DetailDefinition(ctx, b.Name, componentKind)
		if err != nil {
			if errors.Is(err, bcode.ErrDefinitionNotFound) {
				continue
			}
			return nil, err
		}
		version := ""
		if b.Component != nil {
			version = b.Component.Version
		}
		if version == "" {
			if revs, err := s.DefinitionService.ListDefinitionRevisions(ctx, b.Name, componentKind); err == nil && len(revs) > 0 {
				version = revs[0].Version
			}
		}
		snap.components = append(snap.components, templateDefinition{base: b, detail: detail, version: version})

		traits, err := s.DefinitionService.ListDefinitions(ctx, DefinitionQueryOption{Type: traitKind, ComponentType: b.Name})
		if err != nil {
			return nil, err
		}
		for _, t := range traits {
			td, ok := traitDetails[t.Name]
			if !ok {
				detail, err := s.DefinitionService.DetailDefinition(ctx, t.Name, traitKind)
				if err != nil {
					if errors.Is(err, bcode.ErrDefinitionNotFound) {
						continue
					}
					return nil, err
				}
				td = templateDefinition{base: t, detail: detail}
				traitDetails[t.Name] = td
			}
			snap.traits[b.Name] = append(snap.traits[b.Name], td)
		}
	}
	sort.SliceStable(snap.components, func(i, j int) bool { return snap.components[i].base.Name < snap.components[j].base.Name })
	s.read = snap
	return snap, nil
}
