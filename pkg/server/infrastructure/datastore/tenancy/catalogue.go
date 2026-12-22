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
	"slices"
	"sort"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// The Access page shows each definition and package once and what a Tenant's projects may do with it. The hub keeps that
// as role names, a Tenant's ceiling and the grants on it and its Projects, so this reads those down to the single things
// and writes a change back as the widest roles that say it.

// The states a thing may be in for a Tenant's projects, or for one of them.
const (
	AccessNotAllowed = "notAllowed"
	AccessCanBeGiven = "canBeGiven"
	AccessGiven      = "given"
)

// Thing is one definition or package function, by the role that grants it.
type Thing struct {
	Role  string
	Kind  string
	Name  string
	Group string
	// Privileged is a definition outside the standard set.
	Privileged bool
	// Effect is what a function does: read, list or write.
	Effect string
	State  string
	// Why says where the state comes from.
	Why string
	// AllowedAbove is false where a Tenant above does not allow it; GivenAbove is set where the hub or a level above gives
	// it already. Neither is changed here.
	AllowedAbove, GivenAbove bool
}

// Access is what a Tenant's projects, or one of them, may use.
type Access struct {
	Tenant, Project string
	Projects        []string
	// HubDefault is the role every project no Tenant limits holds, or empty.
	HubDefault string
	Things     []Thing
	// CanLimit and CanGive are what the person may change.
	CanLimit, CanGive bool
}

const (
	kindPackages = "package"
	// catalogue sections, by role name.
	definitionsPrefix, packagesPrefix = "vela:definitions:", "vela:packages:"
)

type catalogue struct {
	roles map[string]rbacv1.ClusterRole
	// functions are single functions' rules, whether or not their roles are written yet.
	functions map[string][]rbacv1.PolicyRule
	// things are the single ones; levels cover several of them.
	things []Thing
	levels []string
	def    string
}

func (s *Store) catalogue(ctx context.Context) (*catalogue, error) {
	var list rbacv1.ClusterRoleList
	if err := s.Client.List(ctx, &list, client.MatchingLabels{roles.LabelManaged: "true"}); err != nil {
		return nil, err
	}
	c := &catalogue{roles: map[string]rbacv1.ClusterRole{}, functions: map[string][]rbacv1.PolicyRule{}}
	for _, r := range list.Items {
		c.roles[r.Name] = r
		name := r.Annotations[roles.AnnotationName]
		switch rest, isPackage := strings.CutPrefix(r.Name, packagesPrefix); {
		case r.Labels[roles.LabelKind] != "":
			t := Thing{Role: r.Name, Kind: r.Labels[roles.LabelKind], Name: strings.TrimPrefix(name, "vela-system/"), Group: r.Labels[roles.LabelCategory], Privileged: r.Labels[roles.LabelPrivileged] == "true"}
			if t.Group == "" {
				t.Group = r.Labels[roles.LabelModule]
			}
			c.things = append(c.things, t)
		case isPackage && name != "":
			_, set, _ := strings.Cut(rest, ":")
			switch {
			case set == "none", strings.HasPrefix(set, "functions:"):
				// Functions that reach nothing are never checked; one function's own role is written once it is named.
				continue
			case set != "all" && !strings.HasPrefix(set, "group:"):
				for _, rule := range r.Rules {
					for _, fn := range rule.ResourceNames {
						t := Thing{Kind: kindPackages, Name: strings.TrimPrefix(fn, name+"."), Group: name, Effect: set}
						t.Role = roles.FunctionRole(name, t.Name)
						c.things = append(c.things, t)
						c.functions[t.Role] = []rbacv1.PolicyRule{{Verbs: rule.Verbs, APIGroups: rule.APIGroups, Resources: rule.Resources, ResourceNames: []string{fn}}}
					}
				}
			}
			c.levels = append(c.levels, r.Name)
		case r.Name == roles.RoleDefinitionsAll, r.Name == roles.RoleDefinitionsStandard, r.Name == roles.RolePackagesAll,
			strings.HasPrefix(r.Name, definitionsPrefix+"category:"), strings.HasPrefix(r.Name, definitionsPrefix+"module:"):
			c.levels = append(c.levels, r.Name)
		}
	}
	sort.Slice(c.things, func(i, j int) bool { return c.things[i].Role < c.things[j].Role })
	b := &rbacv1.ClusterRoleBinding{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: roles.DefaultGrantBinding}, b); client.IgnoreNotFound(err) != nil {
		return nil, err
	}
	c.def = b.RoleRef.Name
	return c, nil
}

// rules are what the role named allows.
func (c *catalogue) rules(name string) []rbacv1.PolicyRule {
	if r, ok := c.functions[name]; ok {
		return r
	}
	return c.roles[name].Rules
}

// holds reports whether the roles named cover thing.
func (c *catalogue) holds(names []string, thing string) bool {
	var rules []rbacv1.PolicyRule
	for _, n := range names {
		if n == thing {
			return true
		}
		rules = append(rules, c.rules(n)...)
	}
	want := c.rules(thing)
	return len(want) > 0 && !slices.ContainsFunc(want, func(r rbacv1.PolicyRule) bool { return !kvtenancy.Covers(rules, r) })
}

// names are the fewest roles covering wanted and nothing else in the catalogue, the widest first.
func (c *catalogue) names(wanted map[string]bool) []string {
	covered := map[string][]string{}
	for _, l := range c.levels {
		for _, t := range c.things {
			if c.holds([]string{l}, t.Role) {
				covered[l] = append(covered[l], t.Role)
			}
		}
	}
	levels := slices.DeleteFunc(slices.Clone(c.levels), func(l string) bool {
		return len(covered[l]) == 0 || slices.ContainsFunc(covered[l], func(t string) bool { return !wanted[t] })
	})
	sort.SliceStable(levels, func(i, j int) bool {
		if a, b := len(covered[levels[i]]), len(covered[levels[j]]); a != b {
			return a > b
		}
		return levels[i] < levels[j]
	})
	left := map[string]bool{}
	for t, ok := range wanted {
		if ok {
			left[t] = true
		}
	}
	var out []string
	for _, l := range levels {
		if slices.ContainsFunc(covered[l], func(t string) bool { return left[t] }) {
			out = append(out, l)
			for _, t := range covered[l] {
				delete(left, t)
			}
		}
	}
	for _, t := range c.things {
		if left[t.Role] {
			out = append(out, t.Role)
		}
	}
	return out
}

// others are the roles of names that cover nothing in the catalogue: clusters, operations and blueprints.
func (c *catalogue) others(names []string) []string {
	return slices.DeleteFunc(slices.Clone(names), func(n string) bool {
		return strings.HasPrefix(n, definitionsPrefix) || strings.HasPrefix(n, packagesPrefix) || n == roles.RoleAll
	})
}

// unlimited are what a first ceiling leaves as it was, this page limiting definitions and packages alone.
func (c *catalogue) unlimited() []string {
	var out []string
	for _, n := range []string{roles.RoleClustersAll, roles.ClusterOperateRole(roles.RoleClustersAll), roles.RoleBlueprintsAll, roles.RoleOperationsAll} {
		if _, ok := c.roles[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

// Access is what the Tenant's projects, or with project set that one, may use, as far as the person reaches it.
func (s *Store) Access(ctx context.Context, user string, groups []string, platformAdmin bool, tenant, project string) (*Access, error) {
	set, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant)
	if err != nil {
		return nil, err
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	c, err := s.catalogue(ctx)
	if err != nil {
		return nil, err
	}
	out := &Access{Tenant: tenant, Project: project, Projects: set.Projects, HubDefault: c.def, CanLimit: set.Can.Policies && !set.Platform && project == "", CanGive: set.Can.People && !set.Platform}
	var p *v1alpha1.Project
	if project != "" {
		if p = h.inTenant(tenant, project); p == nil {
			return nil, ErrNotReached
		}
	}
	out.Things = c.states(h, tenant, p)
	return out, nil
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

func (c *catalogue) states(h *hub, tenant string, p *v1alpha1.Project) []Thing {
	level := h.level(tenant)
	out := slices.Clone(c.things)
	for i := range out {
		t := &out[i]
		t.AllowedAbove = true
		// Where it is given above, whether or not it is allowed here.
		given := ""
		for j := len(level) - 1; j >= 0; j-- {
			if at := level[j]; (j > 0 || p != nil) && c.holds(at.Spec.Grants, t.Role) {
				given = alias(at) + " gives it to all its projects"
			}
		}
		if c.def != "" && c.holds([]string{c.def}, t.Role) {
			given = "The hub gives it to every project"
		}
		t.GivenAbove = given != ""
		for j, at := range level {
			if len(at.Spec.Ceiling) == 0 || c.holds(at.Spec.Ceiling, t.Role) {
				continue
			}
			t.State, t.Why = AccessNotAllowed, "Not allowed for "+alias(at)
			t.AllowedAbove = t.AllowedAbove && j == 0 && p == nil
		}
		switch {
		case t.State != "":
		case given != "":
			t.State, t.Why = AccessGiven, given
		case p == nil && c.holds(level[0].Spec.Grants, t.Role):
			t.State, t.Why = AccessGiven, alias(level[0])+" gives it to all its projects"
		case p != nil && c.holds(p.Spec.Grants, t.Role):
			t.State, t.Why = AccessGiven, "Given to this project"
		case p != nil:
			t.State, t.Why = AccessCanBeGiven, "Not given to this project"
		default:
			t.State, t.Why = AccessCanBeGiven, "No project has it until it is given"
		}
	}
	return out
}

// SetAccess puts things, by their roles, in state for the Tenant's projects or for one of them, as the person.
func (s *Store) SetAccess(ctx context.Context, user string, groups []string, tenant, project string, things []string, state string) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	c, err := s.catalogue(ctx)
	if err != nil {
		return err
	}
	var p *v1alpha1.Project
	if project != "" {
		if p = h.inTenant(tenant, project); p == nil || state == AccessNotAllowed {
			return ErrNotReached
		}
	}
	if h.by[tenant] == nil {
		return ErrNotReached
	}
	now := map[string]Thing{}
	for _, t := range c.states(h, tenant, p) {
		now[t.Role] = t
	}
	for _, role := range things {
		switch t, ok := now[role]; {
		case !ok:
			return ErrNotReached
		case !t.AllowedAbove:
			return notAllowed("%s: %s", t.Name, strings.ToLower(t.Why[:1])+t.Why[1:])
		case t.GivenAbove && state == AccessCanBeGiven:
			return notAllowed("%s cannot be held back: a level above gives it to every project here", t.Name)
		}
	}
	// pick is what names cover, with things added or taken away.
	pick := func(names []string, with bool) map[string]bool {
		out := map[string]bool{}
		for _, t := range c.things {
			out[t.Role] = c.holds(names, t.Role)
		}
		for _, t := range things {
			out[t] = with
		}
		return out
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
		at.Spec.Grants = append(c.others(at.Spec.Grants), c.names(pick(at.Spec.Grants, state == AccessGiven))...)
		return w.Update(ctx, at)
	}
	return s.change(ctx, user, groups, tenant, func(t *v1alpha1.Tenant) {
		switch {
		case len(t.Spec.Ceiling) == 0 && state == AccessNotAllowed:
			all := map[string]bool{}
			for _, x := range c.things {
				all[x.Role] = !slices.Contains(things, x.Role)
			}
			t.Spec.Ceiling = append(c.unlimited(), c.names(all)...)
		case len(t.Spec.Ceiling) > 0:
			allowed := pick(t.Spec.Ceiling, state != AccessNotAllowed)
			t.Spec.Ceiling = append(c.others(t.Spec.Ceiling), c.names(allowed)...)
			// With nothing left out, there is no limit to write.
			if sameSet(c.others(t.Spec.Ceiling), c.unlimited()) && !slices.ContainsFunc(c.things, func(x Thing) bool { return !allowed[x.Role] }) {
				t.Spec.Ceiling = nil
			}
		}
		given := state == AccessGiven
		if slices.ContainsFunc(things, func(x string) bool { return c.holds(t.Spec.Grants, x) != given && !(given && now[x].GivenAbove) }) {
			t.Spec.Grants = append(c.others(t.Spec.Grants), c.names(pick(t.Spec.Grants, given))...)
		}
	})
}
