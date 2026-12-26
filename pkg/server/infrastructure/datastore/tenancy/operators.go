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
	"strings"

	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// operatingRoles are the project roles that run operations, as they are listed.
var operatingRoles = []v1alpha1.ProjectRole{v1alpha1.ProjectRoleAdmin, v1alpha1.ProjectRoleDeveloper, v1alpha1.ProjectRoleOperator}

// OperatingRole is what a project role runs and approves, by impact.
type OperatingRole struct {
	Role         string
	Run, Approve []string
}

// OperatedCluster is a cluster a project deploys to and the project roles that run operations there.
type OperatedCluster struct {
	Name  string
	Roles []string
}

// Operators are who runs and approves the operations a Tenant's projects are given, and for one project, where.
type Operators struct {
	Roles    []OperatingRole
	Clusters []OperatedCluster
	// CanRoles is whether the person sets Roles, which is the level above's, and CanClusters whether they set Clusters.
	CanRoles, CanClusters bool
}

// accessRoles is the access-roles Config, or what holds with none.
func (s *Store) accessRoles(ctx context.Context) roles.Config {
	cfg := &configv1alpha1.Config{}
	if err := s.Client.Get(ctx, client.ObjectKey{Namespace: kvtenancy.PlatformTenant(), Name: roles.ConfigName}, cfg); err != nil {
		return roles.Parity()
	}
	var raw []byte
	if cfg.Spec.Properties != nil {
		raw = cfg.Spec.Properties.Raw
	}
	out, err := roles.ParseConfig(raw)
	if err != nil {
		return roles.Parity()
	}
	return out
}

func impacts(of []v1alpha1.OperationImpact) []string {
	out := []string{}
	for _, i := range roles.Impacts {
		if slices.Contains(of, i) {
			out = append(out, string(i))
		}
	}
	return out
}

func operating(level []*v1alpha1.Tenant, cfg roles.Config) []OperatingRole {
	out := make([]OperatingRole, 0, len(operatingRoles))
	for _, r := range operatingRoles {
		out = append(out, OperatingRole{Role: string(r), Run: impacts(kvtenancy.RoleImpacts(r, level, cfg)), Approve: impacts(kvtenancy.RoleApprovals(r, level, cfg))})
	}
	return out
}

// operated are the clusters p deploys to, the hub first, where its Applications are.
func operated(p *v1alpha1.Project) []OperatedCluster {
	names := []string{}
	for _, d := range p.Status.Destinations {
		if c, _, _ := strings.Cut(d, "/"); c != multicluster.ClusterLocalName && !slices.Contains(names, c) {
			names = append(names, c)
		}
	}
	slices.Sort(names)
	out := []OperatedCluster{}
	for _, c := range append([]string{multicluster.ClusterLocalName}, names...) {
		var only []string
		for _, r := range operatingRoles {
			if slices.Contains(p.Spec.OperateClusters[r], c) {
				only = append(only, string(r))
			}
		}
		if only == nil {
			// One no role is named for is every role's.
			for _, r := range operatingRoles {
				only = append(only, string(r))
			}
		}
		out = append(out, OperatedCluster{Name: c, Roles: only})
	}
	return out
}

// Operators reads who runs and approves operations in a Tenant the person reaches, and with project named, where in it.
func (s *Store) Operators(ctx context.Context, user string, groups []string, platformAdmin bool, tenant, project string) (*Operators, error) {
	set, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant)
	if err != nil {
		return nil, err
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	out := &Operators{Roles: operating(h.rootFirst(tenant), s.accessRoles(ctx)), CanRoles: set.Can.Policies && !set.Platform, CanClusters: set.Can.People && !set.Platform}
	if project != "" {
		p := h.inTenant(tenant, project)
		if p == nil {
			return nil, ErrNotReached
		}
		out.Clusters = operated(p)
	}
	return out, nil
}

// SetOperatingRoles writes what each project role runs and approves under tenant, as the person. was is what they saw. What
// is as the level above has it is not written, so it goes on following that.
func (s *Store) SetOperatingRoles(ctx context.Context, user string, groups []string, tenant string, was, now []OperatingRole) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	if h.by[tenant] == nil {
		return ErrNotReached
	}
	cfg, level := s.accessRoles(ctx), h.rootFirst(tenant)
	above := operating(level[:len(level)-1], cfg)
	return s.changeIf(ctx, user, groups, tenant, func(t *v1alpha1.Tenant) error {
		if !sameRoles(operating(append(slices.Clone(level[:len(level)-1]), t), cfg), was) {
			return ErrAccessChanged
		}
		for _, r := range now {
			i := slices.IndexFunc(above, func(o OperatingRole) bool { return o.Role == r.Role })
			if i < 0 {
				return notAllowed("%s is not a role that runs operations", r.Role)
			}
			own := t.Spec.ProjectRoles[v1alpha1.ProjectRole(r.Role)]
			own.OperationImpact, own.ApproveImpact = differing(r.Run, above[i].Run), differing(r.Approve, above[i].Approve)
			if unset(own) {
				delete(t.Spec.ProjectRoles, v1alpha1.ProjectRole(r.Role))
				continue
			}
			if t.Spec.ProjectRoles == nil {
				t.Spec.ProjectRoles = map[v1alpha1.ProjectRole]v1alpha1.ProjectRoleSettings{}
			}
			t.Spec.ProjectRoles[v1alpha1.ProjectRole(r.Role)] = own
		}
		return nil
	})
}

// differing is now where it is not what the level above has, and nil where it is.
func differing(now, above []string) []v1alpha1.OperationImpact {
	if sameSet(now, above) {
		return nil
	}
	out := []v1alpha1.OperationImpact{}
	for _, i := range roles.Impacts {
		if slices.Contains(now, string(i)) {
			out = append(out, i)
		}
	}
	return out
}

func sameRoles(a, b []OperatingRole) bool {
	return len(a) == len(b) && !slices.ContainsFunc(a, func(x OperatingRole) bool {
		return !slices.ContainsFunc(b, func(y OperatingRole) bool {
			return x.Role == y.Role && sameSet(x.Run, y.Run) && sameSet(x.Approve, y.Approve)
		})
	})
}

// SetOperatedClusters writes which project roles run operations on each of a project's clusters, as the person.
func (s *Store) SetOperatedClusters(ctx context.Context, user string, groups []string, tenant, project string, was, now []OperatedCluster) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	p := h.inTenant(tenant, project)
	if p == nil {
		return ErrNotReached
	}
	at := &v1alpha1.Project{}
	if err := s.Client.Get(ctx, client.ObjectKeyFromObject(p), at); err != nil {
		return err
	}
	there := operated(at)
	if len(there) != len(was) || slices.ContainsFunc(there, func(x OperatedCluster) bool {
		return !slices.ContainsFunc(was, func(y OperatedCluster) bool { return x.Name == y.Name && sameSet(x.Roles, y.Roles) })
	}) {
		return ErrAccessChanged
	}
	next := map[v1alpha1.ProjectRole][]string{}
	for _, c := range now {
		switch {
		case !slices.ContainsFunc(there, func(x OperatedCluster) bool { return x.Name == c.Name }):
			return notAllowed("the project does not deploy to %s", c.Name)
		case len(c.Roles) == 0:
			// A cluster no role is named for is every role's.
			return notAllowed("leave at least one role on %s", c.Name)
		case len(c.Roles) == len(operatingRoles):
			continue
		}
		for _, r := range operatingRoles {
			if slices.Contains(c.Roles, string(r)) {
				next[r] = append(next[r], c.Name)
			}
		}
	}
	at.Spec.OperateClusters = nil
	if len(next) > 0 {
		at.Spec.OperateClusters = next
	}
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	return c.Update(ctx, at)
}
