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

package tenancy

import (
	"cmp"
	"context"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	"github.com/oam-dev/kubevela/pkg/oam"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	querytypes "github.com/oam-dev/kubevela/pkg/utils/types"
	"github.com/oam-dev/kubevela/pkg/workflow/providers/query"
)

// How a plane is in one place.
const (
	PlaneHealthy  = "healthy"
	PlaneNotReady = "notReady"
	// PlaneUnknown is where KubeVela lists only the first places that are not ready, and this may be another.
	PlaneUnknown = "unknown"
)

// resourcesAtOnce bounds the resources read together, and resourceWait how long one is waited for.
const (
	resourcesAtOnce = 8
	resourceWait    = 10 * time.Second
)

// GraphPlane is a plane in one place. After names those there that go first.
type GraphPlane struct {
	Name, Title, Version string
	After                []string
	Health, Message      string
}

// GraphPlace is a cluster and namespace the Platform set planes up in, for one of the Tenant's projects or for itself.
type GraphPlace struct {
	Place string
	// Project is the project's name in the Tenant, and SharedWith the Tenant above it is set up once for.
	Project, SharedWith string
	Planes              []GraphPlane
}

// TenantName is a Tenant and what it is called.
type TenantName struct{ Name, Alias string }

// TenantGraph is a Tenant, the Tenants directly below, and what the Platform set up in each place.
type TenantGraph struct {
	TenantName
	Children []TenantName
	Places   []GraphPlace
}

// healthAt is how a plane's scope is at place, by what its Tenant reports.
func healthAt(status *v1alpha1.BlueprintStatus, plane string, scope v1alpha1.PlaneScopeName, place string) (string, string) {
	if status == nil {
		return PlaneUnknown, ""
	}
	for _, p := range status.Planes {
		if p.Name != plane || p.Scope != scope {
			continue
		}
		for _, u := range p.Unhealthy {
			if u.Place == place {
				return PlaneNotReady, u.Message
			}
		}
		if p.Healthy+len(p.Unhealthy) < p.Places {
			return PlaneUnknown, ""
		}
		return PlaneHealthy, ""
	}
	return PlaneUnknown, ""
}

// TenantGraph is what the Platform set up for a Tenant the person reaches, place by place. Only the Platform's admins are told
// why something is not ready, since that may name a definition others are not told of.
func (s *Store) TenantGraph(ctx context.Context, user string, groups []string, platformAdmin bool, tenant string) (*TenantGraph, error) {
	if _, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant); err != nil {
		return nil, err
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	t := h.by[tenant]
	out := &TenantGraph{TenantName: TenantName{t.Name, alias(t)}, Children: []TenantName{}, Places: []GraphPlace{}}
	for _, c := range h.by {
		if c.Spec.Parent == tenant {
			out.Children = append(out.Children, TenantName{c.Name, alias(c)})
		}
	}
	sort.Slice(out.Children, func(i, j int) bool { return out.Children[i].Alias < out.Children[j].Alias })
	p, err := s.published(ctx)
	if err != nil {
		return nil, err
	}
	chain := h.rootFirst(tenant)
	f := kvtenancy.Follow(chain, p.def)
	if f == nil {
		return out, nil
	}
	rev, err := p.Blueprint(f.Ref)
	if err != nil {
		// The blueprint has nothing published: the Tenant's status says so.
		return out, nil
	}
	planes := p.revision(rev).Planes
	if !platformAdmin {
		for i := range planes {
			planes[i].Sets = shown(planes[i].Sets)
		}
		// Nor is one that is shown said to wait for one that is not.
		for i := range planes {
			planes[i].After = slices.DeleteFunc(slices.Clone(planes[i].After), func(name string) bool {
				return slices.ContainsFunc(planes, func(x BlueprintPlane) bool { return x.Name == name && len(x.Sets) == 0 })
			})
		}
	}
	add := func(place kvtenancy.PlanePlace, status *v1alpha1.BlueprintStatus, sharedWith, project string) {
		at := slices.IndexFunc(out.Places, func(g GraphPlace) bool { return g.Place == place.String() && g.Project == project })
		for _, pl := range planes {
			if !slices.ContainsFunc(pl.Sets, func(x PlaneSets) bool { return x.Scope == string(place.Scope) }) {
				continue
			}
			if at < 0 {
				at = len(out.Places)
				out.Places = append(out.Places, GraphPlace{Place: place.String(), Project: project, SharedWith: sharedWith})
			}
			g := GraphPlane{Name: pl.Name, Title: pl.Title, Version: pl.Version, After: pl.After}
			g.Health, g.Message = healthAt(status, pl.Name, place.Scope, place.String())
			if !platformAdmin {
				g.Message = ""
			}
			// One plane may set up both a project's things and a destination's in its own namespace.
			if i := slices.IndexFunc(out.Places[at].Planes, func(x GraphPlane) bool { return x.Name == pl.Name }); i >= 0 {
				if out.Places[at].Planes[i].Health == PlaneHealthy {
					out.Places[at].Planes[i] = g
				}
				continue
			}
			out.Places[at].Planes = append(out.Places[at].Planes, g)
		}
	}
	if top := h.by[f.Top]; f.Top != tenant && top != nil {
		for _, place := range kvtenancy.PlanePlaces(h.rootFirst(f.Top), f, nil, sharedNamespace(top)) {
			add(place, top.Status.Blueprint, alias(top), "")
		}
	}
	projects := make([]*v1alpha1.Project, 0, len(h.projects))
	names := map[string]string{}
	for i := range h.projects {
		projects = append(projects, &h.projects[i])
		if kvtenancy.ProjectTenant(&h.projects[i]) == tenant {
			names[kvtenancy.ProjectNamespace(&h.projects[i])] = h.projects[i].Name
		}
	}
	for _, place := range kvtenancy.PlanePlaces(chain, f, projects, sharedNamespace(t)) {
		add(place, t.Status.Blueprint, "", names[place.Project])
	}
	return out, nil
}

func sharedNamespace(t *v1alpha1.Tenant) string {
	return cmp.Or(t.Status.Namespace, kvtenancy.TenantNamespace(t.Name))
}

// TenantResource is an object a plane made for a Tenant, with what was made for it below.
type TenantResource struct {
	// Plane is what the plane is called, and Component which of its components made this.
	Plane, Component string
	// Project is what VelaUX calls the project it was made for, or empty for the Tenant's own.
	Project string
	// Exposed is Hidden, Name or Detail, as the plane says of it, and ReadAs the project someone of the Tenant reads it in.
	Exposed, ReadAs string
	// Missing is set for one that is recorded and not there, and Unread for one that could not be read.
	Missing, Unread bool
	Tree            *querytypes.ResourceTreeNode
}

// TenantResources are the objects the Platform set up for a Tenant the person reaches, from what KubeVela recorded of them.
func (s *Store) TenantResources(ctx context.Context, user string, groups []string, platformAdmin bool, tenant string) ([]TenantResource, error) {
	if _, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant); err != nil {
		return nil, err
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.published(ctx)
	if err != nil {
		return nil, err
	}
	var trackers v1beta1.ResourceTrackerList
	if err := s.Client.List(ctx, &trackers, client.MatchingLabels{oam.LabelOwnerKind: "Tenant", oam.LabelOwnerName: tenant}); err != nil {
		return nil, err
	}
	names, first := map[string]string{}, ""
	for i := range h.projects {
		name := h.projectName(&h.projects[i])
		names[kvtenancy.ProjectNamespace(&h.projects[i])] = name
		if kvtenancy.ProjectTenant(&h.projects[i]) == tenant && (first == "" || name < first) {
			first = name
		}
	}
	out := []TenantResource{}
	for _, rt := range trackers.Items {
		for _, mr := range rt.Spec.ManagedResources {
			if mr.Deleted {
				continue
			}
			r := TenantResource{Component: mr.Component, Tree: &querytypes.ResourceTreeNode{Cluster: cmp.Or(mr.Cluster, multicluster.ClusterLocalName),
				APIVersion: mr.APIVersion, Kind: mr.Kind, Namespace: mr.Namespace, Name: mr.Name}}
			if o, err := mr.ToUnstructuredWithData(); err == nil {
				home, name, _ := strings.Cut(o.GetLabels()[kvtenancy.LabelPlane], ".")
				r.Plane, r.Project = p.planeTitle(home, name, name), names[o.GetLabels()[kvtenancy.LabelProject]]
				r.Exposed = o.GetAnnotations()[kvtenancy.AnnotationExpose]
			}
			// One that does not say is not known to be for showing in detail.
			r.Exposed = cmp.Or(r.Exposed, string(v1alpha1.PlaneName))
			if r.Exposed == string(v1alpha1.PlaneHidden) && !platformAdmin {
				continue
			}
			r.ReadAs = cmp.Or(r.Project, first)
			out = append(out, r)
		}
	}
	working := make(chan struct{}, resourcesAtOnce)
	var wg sync.WaitGroup
	for i := range out {
		working <- struct{}{}
		wg.Add(1)
		go func(r *TenantResource) {
			defer func() { <-working; wg.Done() }()
			rctx, cancel := context.WithTimeout(ctx, resourceWait)
			defer cancel()
			tree, err := query.ResourceTree(rctx, s.admin(), *r.Tree)
			switch {
			case err == nil:
				r.Tree = tree
			case apierrors.IsNotFound(err):
				r.Missing = true
			default:
				r.Unread = true
				klog.V(4).InfoS("reading what the Platform set up for a Tenant", "tenant", tenant, "kind", r.Tree.Kind, "name", r.Tree.Name, "cluster", r.Tree.Cluster, "err", err)
			}
		}(&out[i])
	}
	wg.Wait()
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Tree, out[j].Tree
		return a.Cluster+"/"+a.Namespace+"/"+a.Kind+"/"+a.Name < b.Cluster+"/"+b.Namespace+"/"+b.Kind+"/"+b.Name
	})
	return out, nil
}
