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
	"context"
	"errors"
	"slices"

	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/tenancy/grants"
)

// The Access page is a tree of what can be granted: every definition, package function, application
// template and operation, and the levels they are in.
// Each is one generated role, and ticking it grants that role, so a level's later members follow. What a level above
// does not allow is never sent, nor that anything was left out.

// Level, Node and Source are KubeVela's, which the CLI grants by too.
type (
	Level  = grants.Level
	Node   = grants.Node
	Source = grants.Source
)

// Scopes the page is used at. A project is named by itself.
const (
	// ScopeLimit is what the Tenant may use, chosen by the level above it.
	ScopeLimit = "limit"
	// ScopeTenant is what all the Tenant's projects get.
	ScopeTenant = "tenant"
	// ScopeProject is what one project gets on top.
	ScopeProject = "project"
)

// Access is the tree at one scope: what there is to tick, what is ticked, and what a level above ticked already.
type Access struct {
	Scope, Project string
	Projects       []string
	Nodes          []Node
	Ticked         []string
	Above          []Source
	// Limited is set, at ScopeLimit, where the Tenant is limited at all.
	Limited bool
	// Can is whether the person may tick at this scope, and CanLimit whether ScopeLimit is theirs.
	Can, CanLimit bool
}

// ErrAccessChanged is a change made from what someone else has since changed.
var ErrAccessChanged = errors.New("someone else changed this meanwhile: look again before saving")

// limitsOn are the ceilings what is ticked at scope sits under.
func limitsOn(level []*v1alpha1.Tenant, scope string) [][]string {
	if scope == ScopeLimit {
		level = level[1:]
	}
	return grants.Limits(level)
}

// Access is the tree at scope for a Tenant the person reaches.
func (s *Store) Access(ctx context.Context, user string, groups []string, platformAdmin bool, tenant, scope, project string) (*Access, error) {
	set, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant)
	if err != nil {
		return nil, err
	}
	out := &Access{Scope: scope, Project: project, Projects: set.Projects, CanLimit: set.Can.Policies && !set.Platform, Can: set.Can.People && !set.Platform}
	if scope == ScopeLimit {
		// Whether a Tenant is limited is told only to whoever limits it.
		if !out.CanLimit {
			return nil, ErrNotReached
		}
		out.Can = true
	}
	h, c, p, err := s.accessAt(ctx, tenant, scope, project)
	if err != nil {
		return nil, err
	}
	level := h.level(tenant)
	out.Nodes = c.Visible(limitsOn(level, scope))
	out.Limited = len(level[0].Spec.Ceiling) > 0
	out.Ticked = grants.Granted(out.Nodes, namedAt(level[0], p, scope))
	if scope == ScopeLimit {
		if !out.Limited {
			out.Ticked = grants.Widest(out.Nodes)
		}
		return out, nil
	}
	out.Limited = false
	out.Above = c.Above(out.Nodes, level, p != nil)
	return out, nil
}

func (s *Store) accessAt(ctx context.Context, tenant, scope, project string) (*hub, *grants.Catalogue, *v1alpha1.Project, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	c, err := grants.Load(ctx, s.Client)
	if err != nil {
		return nil, nil, nil, err
	}
	var p *v1alpha1.Project
	if scope == ScopeProject {
		p = h.inTenant(tenant, project)
	}
	if h.by[tenant] == nil || (scope == ScopeProject) != (p != nil) {
		return nil, nil, nil, ErrNotReached
	}
	return h, c, p, nil
}

// namedAt are the roles written at scope.
func namedAt(t *v1alpha1.Tenant, p *v1alpha1.Project, scope string) []string {
	switch scope {
	case ScopeLimit:
		return t.Spec.Ceiling
	case ScopeProject:
		return slices.Concat(p.Spec.Grants, p.Spec.Operations)
	}
	return slices.Concat(t.Spec.Grants, t.Spec.Operations)
}

// inTenant is the Tenant's own Project by its name there.
func (h *hub) inTenant(tenant, name string) *v1alpha1.Project {
	for i := range h.projects {
		if p := &h.projects[i]; p.Name == name && kvtenancy.ProjectTenant(p) == tenant {
			return p
		}
	}
	return nil
}

// AccessChange is what is ticked at a scope from now on, and what was when the person looked.
type AccessChange struct {
	Scope, Project string
	Was, Ticked    []string
	// Limited turns a limit off when false, at ScopeLimit.
	Limited bool
}

// SetAccess writes what is ticked, as the person. Roles this page does not show stay.
func (s *Store) SetAccess(ctx context.Context, user string, groups []string, tenant string, ch AccessChange) error {
	h, c, p, err := s.accessAt(ctx, tenant, ch.Scope, ch.Project)
	if err != nil {
		return err
	}
	level := h.level(tenant)
	nodes := c.Visible(limitsOn(level, ch.Scope))
	by := map[string]Node{}
	for _, n := range nodes {
		by[n.Role] = n
	}
	for _, r := range ch.Ticked {
		if _, ok := by[r]; !ok {
			// The same answer for what is not allowed as for what does not exist.
			return notAllowed("%s is not one there is to tick", r)
		}
	}
	next := func(now []string) ([]string, error) {
		shown := grants.Granted(nodes, now)
		if ch.Scope == ScopeLimit && len(now) == 0 {
			shown = grants.Widest(nodes)
		}
		if !sameSet(shown, ch.Was) {
			return nil, ErrAccessChanged
		}
		return grants.Settle(nodes, now, ch.Ticked), nil
	}
	if p != nil {
		w, err := s.person(user, groups)
		if err != nil {
			return err
		}
		at := &v1alpha1.Project{}
		if err := s.Client.Get(ctx, client.ObjectKeyFromObject(p), at); err != nil {
			return err
		}
		all, err := next(namedAt(nil, at, ScopeProject))
		if err != nil {
			return err
		}
		at.Spec.Grants, at.Spec.Operations = grants.Split(all, false), grants.Split(all, true)
		return w.Update(ctx, at)
	}
	return s.changeIf(ctx, user, groups, tenant, func(t *v1alpha1.Tenant) error {
		if ch.Scope == ScopeTenant {
			all, err := next(namedAt(t, nil, ScopeTenant))
			if err != nil {
				return err
			}
			t.Spec.Grants, t.Spec.Operations = grants.Split(all, false), grants.Split(all, true)
			return nil
		}
		first := len(t.Spec.Ceiling) == 0
		ceiling, err := next(t.Spec.Ceiling)
		if err != nil {
			return err
		}
		if first {
			ceiling = append(c.Untouched(by), ceiling...)
		}
		switch {
		case !ch.Limited:
			t.Spec.Ceiling = nil
		case len(ceiling) == 0:
			// An empty ceiling is no limit at all.
			return notAllowed("Tick at least one, as a limit with nothing in it would be no limit")
		default:
			t.Spec.Ceiling = ceiling
		}
		return nil
	})
}
