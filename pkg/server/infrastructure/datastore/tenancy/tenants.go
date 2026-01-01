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

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// The Tenant a request is scoped to narrows what lists return; it is never a boundary, which the hub's RBAC is.

type tenantKey struct{}

// WithTenant scopes ctx to the tenant named, or to every tenant when name is empty.
func WithTenant(ctx context.Context, name string) context.Context {
	if name == "" {
		return ctx
	}
	return context.WithValue(ctx, tenantKey{}, name)
}

func tenantFrom(ctx context.Context) string {
	name, _ := ctx.Value(tenantKey{}).(string)
	return name
}

// Tenant is a tenant as the switcher offers it.
type Tenant struct {
	Name  string
	Alias string
	// Path is the aliases from the outermost tenant down to this one.
	Path []string
	// Projects are the projects at any depth under the Tenant, its own included.
	Projects []string
	// Platform is set for the Tenant holding the system namespace.
	Platform bool
	// AllowedDestinations are what the level above lets it reach. HubOnly is set when nobody above or it was allowed any.
	AllowedDestinations []v1alpha1.DestinationSelector
	HubOnly             bool
}

// chain is the tenant and every tenant above it, nearest first; a loop ends it.
func chain(by map[string]*v1alpha1.Tenant, name string) []string {
	var out []string
	seen := map[string]bool{}
	for t, ok := by[name]; ok && !seen[t.Name]; t, ok = by[t.Spec.Parent] {
		seen[t.Name] = true
		out = append(out, t.Name)
	}
	return out
}

// hubOnly reports whether tenant name and those above it have been allowed no destinations.
func (h *hub) hubOnly(name string) bool {
	return roles.NothingAllowed(h.level(name))
}

// level are tenant name and those above it.
func (h *hub) level(name string) []*v1alpha1.Tenant {
	var out []*v1alpha1.Tenant
	for _, n := range chain(h.by, name) {
		out = append(out, h.by[n])
	}
	return out
}

// under reports whether tenant name sits at or below tenant top.
func under(by map[string]*v1alpha1.Tenant, name, top string) bool {
	for _, n := range chain(by, name) {
		if n == top {
			return true
		}
	}
	return false
}

// inScope reports whether p sits in the Tenant ctx is scoped to.
func (h *hub) inScope(ctx context.Context, p *v1alpha1.Project) bool {
	top := tenantFrom(ctx)
	return top == "" || p != nil && under(h.by, kvtenancy.ProjectTenant(p), top)
}

// home is the namespace holding a Tenant's shared objects, or until the Tenant controller has settled it, the one it
// asks for.
func home(t *v1alpha1.Tenant) string {
	if t.Status.Namespace == "" && t.Spec.Namespace != "" {
		return t.Spec.Namespace
	}
	return kvtenancy.SharedNamespace(t)
}

// projectsUnder are the names of the projects at any depth under a Tenant, its own included.
func (h *hub) projectsUnder(tenant string) []string {
	out := []string{}
	for i := range h.projects {
		if p := &h.projects[i]; under(h.by, kvtenancy.ProjectTenant(p), tenant) {
			out = append(out, h.projectName(p))
		}
	}
	sort.Strings(out)
	return out
}

func alias(t *v1alpha1.Tenant) string {
	if a := t.Annotations[kvtenancy.AnnotationAlias]; a != "" {
		return a
	}
	return t.Name
}

func holds(subjects []rbacv1.Subject, user string, groups []string) bool {
	for _, s := range subjects {
		if (s.Kind == rbacv1.UserKind && s.Name == user) || (s.Kind == rbacv1.GroupKind && contains(groups, s.Name)) {
			return true
		}
	}
	return false
}

func adminSubjects(as []v1alpha1.TenantAdmin) []rbacv1.Subject {
	out := make([]rbacv1.Subject, 0, len(as))
	for _, a := range as {
		out = append(out, a.Subject)
	}
	return out
}

func memberSubjects(ms []v1alpha1.Member) []rbacv1.Subject {
	out := make([]rbacv1.Subject, 0, len(ms))
	for _, m := range ms {
		out = append(out, m.Subject)
	}
	return out
}

// reached are the Tenants a person is in, as an admin or a member of it or of one above it, and those above one they are
// in, or a Project of; a platform admin reaches every one.
func (h *hub) reached(user string, groups []string, platformAdmin bool) map[string]bool {
	out := map[string]bool{}
	reach := func(tenant string) {
		for _, n := range chain(h.by, tenant) {
			out[n] = true
		}
	}
	for i := range h.tenants {
		t := &h.tenants[i]
		if platformAdmin || slices.ContainsFunc(h.level(t.Name), func(above *v1alpha1.Tenant) bool {
			return holds(adminSubjects(above.Spec.Admins), user, groups) || holds(memberSubjects(above.Spec.Members), user, groups)
		}) {
			reach(t.Name)
		}
	}
	for i := range h.projects {
		if p := &h.projects[i]; holds(memberSubjects(p.Spec.Members), user, groups) {
			reach(kvtenancy.ProjectTenant(p))
		}
	}
	return out
}

// Tenants are the tenants a person is offered: those where they are an admin or a member of the tenant, of one above or
// below it, or of a Project of it or of one below. A platform admin is offered every tenant.
func (s *Store) Tenants(ctx context.Context, user string, groups []string, platformAdmin bool) ([]Tenant, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	by := h.by
	reached := h.reached(user, groups, platformAdmin)
	var out []Tenant
	for name := range reached {
		up := chain(by, name)
		t := Tenant{Name: name, Alias: alias(by[name]), Platform: name == kvtenancy.PlatformTenant(),
			AllowedDestinations: by[name].Spec.AllowedDestinations, HubOnly: h.hubOnly(name)}
		for i := len(up) - 1; i >= 0; i-- {
			t.Path = append(t.Path, alias(by[up[i]]))
		}
		t.Projects = h.projectsUnder(name)
		out = append(out, t)
	}
	sort.Slice(out, func(i, j int) bool { return strings.Join(out[i].Path, "/") < strings.Join(out[j].Path, "/") })
	return out, nil
}
