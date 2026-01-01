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

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	"github.com/oam-dev/kubevela/pkg/oam"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/tenancy/grants"
)

// Named is a Tenant or a project, and what people call it.
type Named struct{ Name, Alias string }

// TemplateInstallers are who may install an application template.
type TemplateInstallers struct {
	// Everyone is set where the hub gives it to every Tenant. A Tenant's limit can still take it away.
	Everyone bool
	Tenants  []Named
	// Projects are those given it by themselves, where their Tenant is not.
	Projects []Named
}

// TemplateInstallers reads who may install the hub's templates, to ask of each by name.
func (s *Store) TemplateInstallers(ctx context.Context) (func(template string) TemplateInstallers, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	c, err := grants.Load(ctx, s.Client)
	if err != nil {
		return nil, err
	}
	return func(template string) TemplateInstallers {
		role := roles.TemplateRole(oam.SystemDefinitionNamespace, template)
		out := TemplateInstallers{Everyone: c.Default != "" && c.Holds([]string{c.Default}, role)}
		within := func(level []*v1alpha1.Tenant) bool {
			return !slices.ContainsFunc(limitsOn(level, ScopeTenant), func(l []string) bool { return !c.Holds(l, role) })
		}
		has := map[string]bool{}
		for i := range h.tenants {
			t := &h.tenants[i]
			level := h.level(t.Name)
			if t.Name == kvtenancy.PlatformTenant() || !within(level) {
				continue
			}
			if out.Everyone || slices.ContainsFunc(level, func(l *v1alpha1.Tenant) bool { return c.Holds(l.Spec.Grants, role) }) {
				has[t.Name] = true
				out.Tenants = append(out.Tenants, Named{Name: t.Name, Alias: alias(t)})
			}
		}
		for i := range h.projects {
			p := &h.projects[i]
			tenant := kvtenancy.ProjectTenant(p)
			if !has[tenant] && c.Holds(p.Spec.Grants, role) && within(h.level(tenant)) {
				out.Projects = append(out.Projects, Named{Name: h.projectName(p), Alias: h.projectOf(p).Alias})
			}
		}
		byName := func(a, b Named) int { return cmp.Or(cmp.Compare(a.Alias, b.Alias), cmp.Compare(a.Name, b.Name)) }
		slices.SortFunc(out.Tenants, byName)
		slices.SortFunc(out.Projects, byName)
		return out
	}, nil
}
