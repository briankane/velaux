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
	"sort"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// The Access page is a tree of what can be granted: every definition, package function, application
// template and operation, and the levels they are in.
// Each is one generated role, and ticking it grants that role, so a level's later members follow. What a level above
// does not allow is never sent, nor that anything was left out.

// The trees.
const (
	TreeDefinitions = "definition"
	TreePackages    = "package"
	TreeTemplates   = "template"
	TreeOperations  = "operation"
)

// setCatalog marks the packages in the levels that span packages.
const setCatalog = "catalog"

// Level is what a role selects: everything matching each field set. A single definition or function names itself.
type Level struct {
	Tree string
	// Module is a definition's module, or a package.
	Module string
	// Type is a definition's type, what a function does (read, list or write), or an operation's impact.
	Type string
	// Groups are a definition's category, or what a function works with.
	Groups []string
	// Set is standard or privileged for definitions, and catalog for packages.
	Set string
	// Version is the API version a module's definition is shipped under, and Prerelease is set for an alpha or a
	// beta. A module's level with neither is its stable versions.
	Version    string
	Prerelease bool
	Name       string
}

// covers reports whether everything in b is in a, now and later, and a is not b.
func (a Level) covers(b Level) bool {
	if a.Tree != b.Tree || a.Name != "" {
		return false
	}
	for _, f := range [][2]string{{a.Module, b.Module}, {a.Type, b.Type}, {a.Set, b.Set}, {a.Version, b.Version}} {
		if f[0] != "" && f[0] != f[1] {
			return false
		}
	}
	if a.Tree == TreeDefinitions && a.Module != "" && a.Prerelease != b.Prerelease {
		return false
	}
	if slices.ContainsFunc(a.Groups, func(g string) bool { return !slices.Contains(b.Groups, g) }) {
		return false
	}
	return b.Name != "" || a.Module != b.Module || a.Type != b.Type || a.Set != b.Set || a.Version != b.Version || a.Prerelease != b.Prerelease || len(a.Groups) != len(b.Groups)
}

// Node is a level or a single thing, with the role that grants it.
type Node struct {
	Level
	Role string
	// Deprecated is "true", or what to use instead.
	Deprecated string
}

// Source is what a level above gives already, and who gives it.
type Source struct {
	Level
	From string
}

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

type catalogue struct {
	rules map[string][]rbacv1.PolicyRule
	nodes []Node
	byID  map[string]Node
	def   string
}

func (s *Store) catalogue(ctx context.Context) (*catalogue, error) {
	var list rbacv1.ClusterRoleList
	if err := s.Client.List(ctx, &list, client.MatchingLabels{roles.LabelManaged: "true"}); err != nil {
		return nil, err
	}
	c := &catalogue{rules: map[string][]rbacv1.PolicyRule{}, byID: map[string]Node{}}
	segments := map[string]string{}
	for _, k := range roles.DefinitionKinds {
		segments[k.Label] = k.Segment
	}
	for _, r := range list.Items {
		c.rules[r.Name] = r.Rules
	}
	// Functions first learn their groups and whether they are the hub's, from the roles that list them.
	groups, catalog := map[string][]string{}, map[string]bool{}
	names := func(r rbacv1.ClusterRole) (out []string) {
		for _, rule := range r.Rules {
			if slices.Contains(rule.Resources, roles.ResourceFunctions) {
				out = append(out, rule.ResourceNames...)
			}
		}
		return out
	}
	for _, r := range list.Items {
		parts := strings.Split(strings.TrimPrefix(r.Name, "vela:packages:"), ":")
		switch {
		case !strings.HasPrefix(r.Name, "vela:packages:"):
		case len(parts) == 3 && parts[1] == "group":
			for _, fn := range names(r) {
				groups[fn] = append(groups[fn], parts[2])
			}
		case len(parts) == 1 && parts[0] != "all":
			for _, fn := range names(r) {
				catalog[fn] = true
			}
		}
	}
	for _, r := range list.Items {
		shown, deprecated := r.Annotations[roles.AnnotationName], r.Annotations[roles.AnnotationDeprecated]
		if kind := segments[r.Labels[roles.LabelKind]]; kind != "" {
			l := Level{Tree: TreeDefinitions, Module: r.Labels[roles.LabelModule], Type: kind, Set: "standard", Version: r.Labels[roles.LabelVersion],
				Prerelease: r.Labels[roles.LabelPrerelease] == "true", Name: strings.TrimPrefix(shown, kvtenancy.PlatformTenant()+"/")}
			if written := r.Annotations[roles.AnnotationType]; written != "" {
				l.Name = written
			}
			if g := r.Labels[roles.LabelCategory]; g != "" {
				l.Groups = []string{g}
			}
			if r.Labels[roles.LabelPrivileged] == "true" {
				l.Set = "privileged"
			}
			c.add(Node{Level: l, Role: r.Name, Deprecated: deprecated})
			continue
		}
		if rest, ok := strings.CutPrefix(r.Name, "vela:definitions:"); ok {
			if l, ok := definitionLevel(strings.Split(rest, ":")); ok {
				c.add(Node{Level: l, Role: r.Name})
			}
			continue
		}
		if rest, ok := strings.CutPrefix(r.Name, "vela:templates:"); ok {
			l := Level{Tree: TreeTemplates}
			if category, is := strings.CutPrefix(rest, "category:"); is {
				l.Groups = []string{category}
			} else if r.Name != roles.RoleTemplatesAll {
				name, own := strings.CutPrefix(shown, kvtenancy.PlatformTenant()+"/")
				if !own {
					// A Tenant's own, which is not granted here.
					continue
				}
				l.Name = name
				if g := r.Labels[roles.LabelTemplateCategory]; g != "" {
					l.Groups = []string{g}
				}
			}
			c.add(Node{Level: l, Role: r.Name})
			continue
		}
		if l, ok := operationLevel(r); ok {
			c.add(Node{Level: l, Role: r.Name})
			continue
		}
		rest, ok := strings.CutPrefix(r.Name, "vela:packages:")
		if !ok {
			continue
		}
		parts, fns := strings.Split(rest, ":"), names(r)
		if len(parts) == 1 || parts[0] == "groups" {
			l := Level{Tree: TreePackages}
			switch {
			case parts[0] == "groups":
				l.Groups, l.Set = parts[1:], setCatalog
			case parts[0] != "all":
				l.Type, l.Set = parts[0], setCatalog
			}
			c.add(Node{Level: l, Role: r.Name})
			continue
		}
		l := Level{Tree: TreePackages, Module: shown}
		if len(fns) > 0 && catalog[fns[0]] || slices.ContainsFunc(fns, func(fn string) bool { return catalog[fn] }) {
			l.Set = setCatalog
		}
		switch parts[1] {
		case "none", "functions":
			// What reaches nothing is never checked; a function's own role is written once it is named.
			continue
		case "all":
			if !slices.ContainsFunc(list.Items, func(o rbacv1.ClusterRole) bool {
				e, ok := strings.CutPrefix(o.Name, "vela:packages:"+parts[0]+":")
				return ok && (e == "read" || e == "list" || e == "write")
			}) {
				continue
			}
		case "group":
			l.Groups = parts[2:3]
			if len(parts) > 3 {
				l.Type = parts[3]
			}
		default:
			l.Type = parts[1]
			for _, fn := range fns {
				one := l
				one.Name, one.Groups = strings.TrimPrefix(fn, shown+"."), groups[fn]
				role := roles.FunctionRole(shown, one.Name)
				c.rules[role] = []rbacv1.PolicyRule{{Verbs: []string{"use"}, APIGroups: []string{roles.GroupCue}, Resources: []string{roles.ResourceFunctions}, ResourceNames: []string{fn}}}
				c.add(Node{Level: one, Role: role, Deprecated: deprecated})
			}
		}
		c.add(Node{Level: l, Role: r.Name, Deprecated: deprecated})
	}
	sort.Slice(c.nodes, func(i, j int) bool { return c.nodes[i].Role < c.nodes[j].Role })
	b := &rbacv1.ClusterRoleBinding{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: roles.DefaultGrantBinding}, b); client.IgnoreNotFound(err) != nil {
		return nil, err
	}
	c.def = b.RoleRef.Name
	return c, nil
}

func (c *catalogue) add(n Node) {
	if _, ok := c.byID[n.Role]; !ok {
		c.byID[n.Role] = n
		c.nodes = append(c.nodes, n)
	}
}

// definitionLevel reads a level's role name after its prefix: a type, then a module and
// its version or prereleases, a category or a set.
func definitionLevel(parts []string) (Level, bool) {
	l := Level{Tree: TreeDefinitions}
	if slices.ContainsFunc(roles.DefinitionKinds, func(k roles.DefinitionKind) bool { return k.Segment == parts[0] }) {
		l.Type, parts = parts[0], parts[1:]
	}
	for len(parts) > 0 {
		switch {
		case parts[0] == "all" && len(parts) == 1:
			return l, true
		case (parts[0] == "standard" || parts[0] == "privileged") && len(parts) == 1:
			l.Set = parts[0]
			return l, true
		case parts[0] == "module" && len(parts) > 1:
			l.Module, parts = parts[1], parts[2:]
		case l.Module != "" && len(parts) == 1 && parts[0] == "prerelease":
			l.Prerelease = true
			return l, true
		case l.Module != "" && len(parts) == 1 && roles.IsVersion(parts[0]):
			l.Version, l.Prerelease = parts[0], roles.IsPrerelease(parts[0])
			return l, true
		case parts[0] == "category" && len(parts) > 1:
			l.Groups, parts = []string{parts[1]}, parts[2:]
		default:
			// A project's or Tenant's own definition, which is not granted here.
			return l, false
		}
	}
	return l, true
}

// operationLevel reads the role of an operation, or of the operations of a module or a category. Those of an impact are what
// project roles are bound to, and those that approve or skip are not granted here.
func operationLevel(r rbacv1.ClusterRole) (Level, bool) {
	rest, ok := strings.CutPrefix(r.Name, operationsPrefix)
	l := Level{Tree: TreeOperations}
	if !ok || r.Name == roles.RoleOperationsAll {
		return l, ok
	}
	kind, value, level := strings.Cut(rest, ":")
	switch {
	case !level && r.Annotations[roles.AnnotationName] != "":
		name, hubs := strings.CutPrefix(r.Annotations[roles.AnnotationName], kvtenancy.PlatformTenant()+"/")
		l.Name, l.Module, l.Type = name, r.Labels[roles.LabelOperationModule], r.Labels[roles.LabelImpact]
		if g := r.Labels[roles.LabelOperationCategory]; g != "" {
			l.Groups = []string{g}
		}
		// What KubeVela runs as a Tenant, a project or an addon goes is run in no project, so there is nobody here to give it to.
		return l, hubs && !slices.Contains([]string{"Tenant", "Project", "Addon"}, r.Labels[labelOperationScope])
	case kind == "module" && !strings.Contains(value, ":"):
		l.Module = value
		return l, true
	case kind == "category" && !strings.Contains(value, ":"):
		l.Groups = []string{value}
		return l, true
	}
	return l, false
}

const operationsPrefix = "vela:operations:"

// labelOperationScope is, on an operation's role, what its template attaches to. A role without it is listed.
const labelOperationScope = "access.oam.dev/operation-scope"

// isOperation tells the roles a Tenant or a project lists as operations from those it lists as grants.
func isOperation(role string) bool { return strings.HasPrefix(role, operationsPrefix) }

// given are the roles of one list or the other.
func given(all []string, operations bool) []string {
	return slices.DeleteFunc(slices.Clone(all), func(r string) bool { return isOperation(r) != operations })
}

// holds reports whether the roles named allow all that role does.
func (c *catalogue) holds(names []string, role string) bool {
	var rules []rbacv1.PolicyRule
	for _, n := range names {
		if n == role {
			return true
		}
		rules = append(rules, c.rules[n]...)
	}
	want := c.rules[role]
	return len(want) > 0 && !slices.ContainsFunc(want, func(r rbacv1.PolicyRule) bool { return !kvtenancy.Covers(rules, r) })
}

// visible are the single things every limit allows, and the levels with one of them in.
func (c *catalogue) visible(limits [][]string) []Node {
	var things []Node
	for _, n := range c.nodes {
		if n.Name != "" && !slices.ContainsFunc(limits, func(l []string) bool { return !c.holds(l, n.Role) }) {
			things = append(things, n)
		}
	}
	out := slices.Clone(things)
	for _, n := range c.nodes {
		if n.Name == "" && slices.ContainsFunc(things, func(t Node) bool { return n.covers(t.Level) }) {
			out = append(out, n)
		}
	}
	return out
}

// levelsOf are what a role gives, as levels of the trees.
func (c *catalogue) levelsOf(role string) []Level {
	if role == roles.RoleAll {
		return []Level{{Tree: TreeDefinitions}, {Tree: TreePackages}, {Tree: TreeTemplates}, {Tree: TreeOperations}}
	}
	if n, ok := c.byID[role]; ok {
		return []Level{n.Level}
	}
	return nil
}

// untouched are what a first limit leaves as it was: what this page did not show.
func (c *catalogue) untouched(shown map[string]Node) []string {
	var out []string
	hidden := []string{roles.RoleClustersAll, roles.ClusterOperateRole(roles.RoleClustersAll)}
	for _, n := range []string{roles.RoleOperationsAll, roles.RoleTemplatesAll} {
		if _, ok := shown[n]; !ok {
			hidden = append(hidden, n)
		}
	}
	for _, n := range hidden {
		if _, ok := c.rules[n]; ok {
			out = append(out, n)
		}
	}
	return out
}

// limitsOn are the ceilings what is ticked at scope sits under.
func limitsOn(level []*v1alpha1.Tenant, scope string) [][]string {
	if scope == ScopeLimit {
		level = level[1:]
	}
	var out [][]string
	for _, t := range level {
		if len(t.Spec.Ceiling) > 0 {
			out = append(out, t.Spec.Ceiling)
		}
	}
	return out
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
	out.Nodes = c.visible(limitsOn(level, scope))
	out.Limited = len(level[0].Spec.Ceiling) > 0
	out.Ticked = ticked(out.Nodes, namedAt(level[0], p, scope))
	if scope == ScopeLimit {
		if !out.Limited {
			out.Ticked = widest(out.Nodes)
		}
		return out, nil
	}
	out.Limited = false
	above := func(role, from string) {
		for _, l := range c.levelsOf(role) {
			if slices.ContainsFunc(out.Nodes, func(n Node) bool { return n.Role == role || l.covers(n.Level) }) {
				out.Above = append(out.Above, Source{Level: l, From: from})
			}
		}
	}
	if c.def != "" {
		above(c.def, "the hub")
	}
	if o := s.accessRoles(ctx).DefaultOperations; o != "" && o != "none" {
		above(o, "the hub")
	}
	for i := len(level) - 1; i >= 0; i-- {
		if i > 0 || p != nil {
			for _, g := range slices.Concat(level[i].Spec.Grants, level[i].Spec.Operations) {
				above(g, alias(level[i]))
			}
		}
	}
	return out, nil
}

func (s *Store) accessAt(ctx context.Context, tenant, scope, project string) (*hub, *catalogue, *v1alpha1.Project, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, nil, nil, err
	}
	c, err := s.catalogue(ctx)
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

// ticked are the nodes names tick, vela:all being every tree.
func ticked(nodes []Node, names []string) []string {
	out := []string{}
	all := slices.Contains(names, roles.RoleAll)
	for _, n := range nodes {
		if slices.Contains(names, n.Role) || all && n.Name == "" && !slices.ContainsFunc(nodes, func(o Node) bool { return o.covers(n.Level) }) {
			out = append(out, n.Role)
		}
	}
	return out
}

// widest are the fewest nodes covering every one.
func widest(nodes []Node) []string {
	out := []string{}
	for _, n := range nodes {
		if !slices.ContainsFunc(nodes, func(o Node) bool { return o.covers(n.Level) }) {
			out = append(out, n.Role)
		}
	}
	return out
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
	nodes := c.visible(limitsOn(level, ch.Scope))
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
		shown := ticked(nodes, now)
		if ch.Scope == ScopeLimit && len(now) == 0 {
			shown = widest(nodes)
		}
		if !sameSet(shown, ch.Was) {
			return nil, ErrAccessChanged
		}
		out := slices.DeleteFunc(slices.Clone(now), func(r string) bool { return r == roles.RoleAll || by[r].Role != "" })
		for _, r := range ch.Ticked {
			if !slices.ContainsFunc(ch.Ticked, func(o string) bool { return by[o].covers(by[r].Level) }) && !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
		return out, nil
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
		at.Spec.Grants, at.Spec.Operations = given(all, false), given(all, true)
		return w.Update(ctx, at)
	}
	return s.changeIf(ctx, user, groups, tenant, func(t *v1alpha1.Tenant) error {
		if ch.Scope == ScopeTenant {
			all, err := next(namedAt(t, nil, ScopeTenant))
			if err != nil {
				return err
			}
			t.Spec.Grants, t.Spec.Operations = given(all, false), given(all, true)
			return nil
		}
		first := len(t.Spec.Ceiling) == 0
		ceiling, err := next(t.Spec.Ceiling)
		if err != nil {
			return err
		}
		if first {
			ceiling = append(c.untouched(by), ceiling...)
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
