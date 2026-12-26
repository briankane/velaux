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

// Package tenancy keeps VelaUX's projects, envs, targets and members on KubeVela's Tenants and Projects
// (KEP-2.36): a project is a Tenant, an env a Project of it, a target a pin, a member a Tenant member. Every other
// table stays in the datastore.
package tenancy

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/access"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/domain/model"
)

// A VelaUX project is a Project, its envs are the environments and its targets the targets. VelaUX keys each by a
// name unique across the hub, where Kubernetes keeps them unique in a Tenant or Project. The oldest Project keeps its
// name and a later one gets its Tenant's before it, so that nothing made in one Tenant renames what another has.

// annotationSpareTargets are the targets made in VelaUX that no env uses yet, as JSON by name: a Project's targets
// each name an environment.
const annotationSpareTargets = "velaux.oam.dev/spare-targets"

type spareTarget struct {
	kvtenancy.VelaUXInfo
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace,omitempty"`
}

func fromJSON[T any](m map[string]string, k string) map[string]T {
	out := map[string]T{}
	_ = json.Unmarshal([]byte(m[k]), &out)
	return out
}

// hidesDefault reports whether VelaUX had no env in the namespace of a project it brought, which its default
// environment would otherwise show as one people never made.
func hidesDefault(p *v1alpha1.Project) bool {
	return strings.HasPrefix(p.Annotations[kvtenancy.AnnotationMigratedFrom], "velaux ") && p.Annotations[kvtenancy.AnnotationVelaUXEnv] == ""
}

// free is the first of names not in used, which it joins; the last is numbered if none is free.
func free(used map[string]bool, names ...string) string {
	last := names[len(names)-1]
	for i := 2; i < 100; i++ {
		names = append(names, fmt.Sprintf("%s-%d", last, i))
	}
	for _, n := range names {
		if !used[n] {
			used[n] = true
			return n
		}
	}
	return ""
}

func (h *hub) nameProjects() {
	sort.SliceStable(h.projects, func(i, j int) bool {
		a, b := &h.projects[i], &h.projects[j]
		if !a.CreationTimestamp.Equal(&b.CreationTimestamp) {
			return a.CreationTimestamp.Before(&b.CreationTimestamp)
		}
		return a.Namespace+"/"+a.Name < b.Namespace+"/"+b.Name
	})
	used := map[string]bool{}
	for i := range h.projects {
		p := &h.projects[i]
		h.names[p.Namespace+"/"+p.Name] = free(used, p.Name, kvtenancy.ProjectTenant(p)+"-"+p.Name)
	}
}

func (h *hub) projectName(p *v1alpha1.Project) string { return h.names[p.Namespace+"/"+p.Name] }

func (h *hub) project(name string) *v1alpha1.Project {
	for i := range h.projects {
		if h.projectName(&h.projects[i]) == name {
			return &h.projects[i]
		}
	}
	return nil
}

// env is one of a Project's environments as a VelaUX env.
type env struct {
	p    *v1alpha1.Project
	e    v1alpha1.ProjectEnvironment
	name string
}

func (e *env) isDefault() bool { return e.e.Name == v1alpha1.DefaultEnvironment }

// adopted is set where the env has a hub namespace of its own; otherwise its Applications live in the project's.
func (e *env) adopted() bool { return e.e.Namespace != "" }

func (e *env) namespace() string {
	if e.adopted() {
		return e.e.Namespace
	}
	return kvtenancy.ProjectNamespace(e.p)
}

// refused reports whether the Tenant controller refused the environment its namespace: it is another's.
func refused(p *v1alpha1.Project, name string) bool {
	return slices.ContainsFunc(p.Status.Environments, func(s v1alpha1.EnvironmentStatus) bool {
		return s.Name == name && s.Phase == v1alpha1.NamespaceConflict
	})
}

// envs are the environments shown as VelaUX envs: all but a default one VelaUX had no env for (hidesDefault), those
// that are part of another (partOf), and those refused their namespace.
func (h *hub) envs() []*env {
	if h.envsC != nil {
		return h.envsC
	}
	out := []*env{}
	used := map[string]bool{}
	for i := range h.projects {
		p := &h.projects[i]
		for _, pe := range access.ProjectEnvironments(p) {
			e := &env{p: p, e: pe}
			if e.isDefault() && hidesDefault(p) || partOf(p, pe) != "" || refused(p, pe.Name) {
				continue
			}
			long := h.projectName(p) + "-" + pe.Name
			switch {
			case e.isDefault() && p.Annotations[kvtenancy.AnnotationVelaUXEnv] != "":
				e.name = free(used, p.Annotations[kvtenancy.AnnotationVelaUXEnv], long)
			case e.isDefault() && kvtenancy.ProjectTenant(p) == kvtenancy.PlatformTenant():
				e.name = free(used, p.Name, long)
			case e.adopted():
				e.name = free(used, pe.Name, long)
			default:
				e.name = free(used, long)
			}
			out = append(out, e)
		}
	}
	h.envsC = out
	return out
}

func (h *hub) env(name string) *env {
	for _, e := range h.envs() {
		if e.name == name {
			return e
		}
	}
	return nil
}

// partOf is the environment e belongs to in VelaUX, or "". An env deploying to two namespaces of a cluster is two
// environments on the Project, the second with one of the first's destinations and nothing else.
func partOf(p *v1alpha1.Project, e v1alpha1.ProjectEnvironment) string {
	if e.Namespace != "" || len(e.Clusters) > 0 || len(e.AllowedDestinations) != 1 || e.Name == v1alpha1.DefaultEnvironment {
		return ""
	}
	for _, o := range p.Spec.Environments {
		if o.Name != e.Name && len(o.AllowedDestinations) > 1 && slices.ContainsFunc(o.AllowedDestinations, func(d v1alpha1.DestinationSelector) bool {
			return slices.Equal(d.Clusters, e.AllowedDestinations[0].Clusters) && slices.Equal(d.Envs, e.AllowedDestinations[0].Envs)
		}) {
			return o.Name
		}
	}
	return ""
}

// destinations are where an environment is, as <cluster>/<namespace>: what its spec names, so that a record reads back
// as it was written, else what the Tenant controller worked out.
func destinations(p *v1alpha1.Project, name string) []string {
	for _, e := range access.ProjectEnvironments(p) {
		if e.Name != name {
			continue
		}
		var out []string
		plain := true
		on := map[string]bool{}
		add := func(cluster, ns string) {
			if !on[cluster] {
				on[cluster] = true
				out = append(out, cluster+"/"+ns)
			}
		}
		for _, d := range e.AllowedDestinations {
			plain = plain && d.ClusterSelector == nil
			for _, c := range d.Clusters {
				add(c, d.Envs[0])
			}
		}
		for _, c := range e.Clusters {
			plain = plain && !strings.HasPrefix(c, "set:")
			if len(e.AllowedDestinations) == 0 {
				add(c, access.EnvironmentNamespace(p, e))
			}
		}
		if plain && len(out) > 0 {
			return out
		}
	}
	for _, s := range p.Status.Environments {
		if s.Name == name {
			return s.Destinations
		}
	}
	return nil
}

// target is one cluster of a Project's target, or of an environment, as a VelaUX target. An env deploys through one for
// each of its clusters: those VelaUX had or was given for it (own), else ones it is given. The Project's other targets
// only name an environment, for topologies to use.
type target struct {
	p *v1alpha1.Project
	// key is the target's name on the Project.
	key, environment, cluster, namespace, name string
	info                                       kvtenancy.VelaUXInfo
	// spare is one no env uses yet; given one VelaUX shows for a cluster of an environment with no targets.
	spare, given bool
}

func (t *target) own() bool { return t.given || !t.spare && t.info.Name != "" }

func (h *hub) targets() []*target {
	if h.tgsC != nil {
		return h.tgsC
	}
	out := []*target{}
	for i := range h.projects {
		p := &h.projects[i]
		info := fromJSON[kvtenancy.VelaUXInfo](p.Annotations, kvtenancy.AnnotationVelaUXTargets)
		covered := map[string]bool{}
		add := func(key, environment string, at []string) {
			whole := environment
			for _, e := range p.Spec.Environments {
				if o := partOf(p, e); e.Name == environment && o != "" {
					whole = o
				}
			}
			for _, d := range at {
				cluster, ns, _ := strings.Cut(d, "/")
				t := &target{p: p, key: key, environment: whole, cluster: cluster, namespace: ns, info: info[key], name: key}
				if len(at) > 1 {
					t.name = key + "-" + cluster
				}
				if t.own() {
					covered[whole+"/"+cluster] = true
				}
				out = append(out, t)
			}
		}
		for _, t := range p.Spec.Targets {
			e := t.Environment
			if e == "" {
				e = v1alpha1.DefaultEnvironment
			}
			at := destinations(p, e)
			if t.ClusterSelector != nil || slices.ContainsFunc(t.Clusters, func(c string) bool { return strings.HasPrefix(c, "set:") }) {
				at = nil
				for _, s := range p.Status.Targets {
					if s.Name == t.Name && s.Tenant == "" {
						at = s.Destinations
					}
				}
			} else if len(t.Clusters) > 0 {
				at = slices.DeleteFunc(slices.Clone(at), func(d string) bool {
					c, _, _ := strings.Cut(d, "/")
					return !slices.Contains(t.Clusters, c)
				})
			}
			add(t.Name, e, at)
		}
		for _, s := range p.Status.Targets {
			if s.Tenant != "" {
				add(s.Name, s.Environment, s.Destinations)
			}
		}
		spare := fromJSON[spareTarget](p.Annotations, annotationSpareTargets)
		for _, name := range slices.Sorted(maps.Keys(spare)) {
			sp := spare[name]
			out = append(out, &target{p: p, key: name, name: name, cluster: sp.Cluster, namespace: sp.Namespace, info: sp.VelaUXInfo, spare: true})
		}
		// VelaUX deploys to targets, so an environment is given one for each cluster it has none on.
		for _, e := range access.ProjectEnvironments(p) {
			if refused(p, e.Name) || partOf(p, e) != "" || e.Name == v1alpha1.DefaultEnvironment && hidesDefault(p) {
				continue
			}
			for _, d := range destinations(p, e.Name) {
				cluster, ns, _ := strings.Cut(d, "/")
				if covered[e.Name+"/"+cluster] {
					continue
				}
				key := e.Name + "-" + cluster
				out = append(out, &target{p: p, key: key, environment: e.Name, cluster: cluster, namespace: ns, name: key, info: info[key], given: true})
			}
		}
	}
	used := map[string]bool{}
	for _, t := range out {
		long := h.projectName(t.p) + "-" + t.name
		if t.info.Name != "" && t.name == t.key {
			t.name = free(used, t.info.Name, long)
		} else {
			t.name = free(used, long)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].name < out[j].name })
	h.tgsC = out
	return out
}

func (h *hub) target(name string) *target {
	for _, t := range h.targets() {
		if t.name == name {
			return t
		}
	}
	return nil
}

func stamp(b *model.BaseModel, m metav1.ObjectMeta) {
	b.CreateTime = m.CreationTimestamp.Time
	b.UpdateTime = m.CreationTimestamp.Time
}

func (h *hub) projectOf(p *v1alpha1.Project) *model.Project {
	out := &model.Project{Name: h.projectName(p), Alias: p.Annotations[kvtenancy.AnnotationAlias], Owner: p.Annotations[kvtenancy.AnnotationVelaUXOwner],
		Description: p.Annotations[kvtenancy.AnnotationDescription], Namespace: kvtenancy.ProjectNamespace(p),
		Tenant: kvtenancy.ProjectTenant(p), TenantAlias: alias(h.by[kvtenancy.ProjectTenant(p)])}
	if out.Description == "" {
		out.Description = p.Spec.Description
	}
	if t := h.by[kvtenancy.ProjectTenant(p)]; out.Alias == "" && t.Name == kvtenancy.PlatformTenant() {
		out.Alias = alias(t)
	}
	stamp(&out.BaseModel, p.ObjectMeta)
	return out
}

func (h *hub) envOf(e *env) *model.Env {
	info := fromJSON[kvtenancy.VelaUXInfo](e.p.Annotations, kvtenancy.AnnotationVelaUXEnvironments)[e.e.Name]
	out := &model.Env{Name: e.name, Alias: info.Alias, Description: info.Description, Project: h.projectName(e.p), Namespace: e.namespace(),
		InProject: !e.adopted() && !e.isDefault(), Fixed: len(e.e.AllowedDestinations) > 0}
	if out.Alias == "" && out.Name == h.projectName(e.p)+"-"+e.e.Name {
		out.Alias = e.e.Name
	}
	for _, t := range h.targets() {
		if t.p == e.p && t.own() && t.environment == e.e.Name {
			out.Targets = append(out.Targets, t.name)
		}
	}
	for _, d := range destinations(e.p, e.e.Name) {
		cluster, _, _ := strings.Cut(d, "/")
		out.Clusters = append(out.Clusters, cluster)
	}
	stamp(&out.BaseModel, e.p.ObjectMeta)
	return out
}

func (h *hub) targetOf(t *target) *model.Target {
	out := &model.Target{Name: t.name, Alias: t.info.Alias, Description: t.info.Description, Project: h.projectName(t.p), Variable: t.info.Variable,
		Cluster: &model.ClusterTarget{ClusterName: t.cluster, Namespace: t.namespace}}
	out.Fixed, out.Given = !t.spare && !hasTarget(t.p, t.key), t.given
	for _, e := range h.envs() {
		if e.p == t.p && e.e.Name == t.environment {
			out.Environment = e.name
		}
	}
	if out.Alias == "" && out.Name != t.key && out.Name != t.info.Name {
		out.Alias = t.key
	}
	stamp(&out.BaseModel, t.p.ObjectMeta)
	return out
}

func rolesByUser(p *v1alpha1.Project, annotation string) map[string][]string {
	return fromJSON[[]string](p.Annotations, annotation)
}

// roleProjectOperator is VelaUX's role for who runs Operations and changes nothing else.
const roleProjectOperator = "project-operator"

// builtInRoles are VelaUX's built-in project roles and the project roles they are.
var builtInRoles = func() map[string]v1alpha1.ProjectRole {
	out := maps.Clone(kvtenancy.VelaUXRoles)
	out[roleProjectOperator] = v1alpha1.ProjectRoleOperator
	return out
}()

// velauxRole is the VelaUX role a project role is, or "" where VelaUX has none for it.
func velauxRole(r v1alpha1.ProjectRole) string {
	for name, role := range builtInRoles {
		if role == r {
			return name
		}
	}
	return ""
}

// roleProjectAdmin is VelaUX's role for what a Tenant's admins hold in each of its projects.
const roleProjectAdmin = "project-admin"

func addMembers(roles map[string][]string, members []v1alpha1.Member) {
	for _, m := range members {
		if m.Subject.Kind != rbacv1.UserKind {
			continue
		}
		if r := velauxRole(m.Role); r != "" {
			if !contains(roles[m.Subject.Name], r) {
				roles[m.Subject.Name] = append(roles[m.Subject.Name], r)
			}
		} else if _, ok := roles[m.Subject.Name]; !ok {
			roles[m.Subject.Name] = nil
		}
	}
}

// inherited are the roles users have in every project of tenant, from it and the Tenants above: a member's, and an
// admin's as project-admin, or none where they take it for a session.
func (h *hub) inherited(tenant string) map[string][]string {
	out := map[string][]string{}
	for _, n := range chain(h.by, tenant) {
		addMembers(out, h.by[n].Spec.Members)
		for _, a := range h.by[n].Spec.Admins {
			if a.Subject.Kind != rbacv1.UserKind {
				continue
			}
			if !a.Assume && !contains(out[a.Subject.Name], roleProjectAdmin) {
				out[a.Subject.Name] = append(out[a.Subject.Name], roleProjectAdmin)
			} else if _, ok := out[a.Subject.Name]; !ok {
				out[a.Subject.Name] = nil
			}
		}
	}
	return out
}

// own are the roles users have in p itself.
func own(p *v1alpha1.Project) map[string][]string {
	out := map[string][]string{}
	addMembers(out, p.Spec.Members)
	for u, rs := range rolesByUser(p, kvtenancy.AnnotationVelaUXMemberRoles) {
		out[u] = append(out[u], rs...)
	}
	for u := range rolesByUser(p, annotationGroupRoles) {
		if _, ok := out[u]; !ok {
			out[u] = nil
		}
	}
	return out
}

func (h *hub) membersOf(p *v1alpha1.Project) []*model.ProjectUser {
	roles := own(p)
	for u, rs := range h.inherited(kvtenancy.ProjectTenant(p)) {
		if _, ok := roles[u]; !ok {
			roles[u] = nil
		}
		for _, r := range rs {
			if !contains(roles[u], r) {
				roles[u] = append(roles[u], r)
			}
		}
	}
	groups := rolesByUser(p, annotationGroupRoles)
	var out []*model.ProjectUser
	for u, rs := range roles {
		sort.Strings(rs)
		pu := &model.ProjectUser{Username: u, ProjectName: h.projectName(p), UserRoles: rs, GroupRoles: groups[u]}
		stamp(&pu.BaseModel, p.ObjectMeta)
		out = append(out, pu)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

// namespaces are the hub namespaces p's Applications live in.
func namespaces(p *v1alpha1.Project) []string {
	out := []string{kvtenancy.ProjectNamespace(p)}
	for _, ns := range access.HubNamespaces(p) {
		if !contains(out, ns) {
			out = append(out, ns)
		}
	}
	return out
}

var hubOnlyClusters = []string{multicluster.ClusterLocalName}

// ProjectIn is the project whose Applications live in the hub namespace ns, or nil.
func (s *Store) ProjectIn(ctx context.Context, ns string) (*model.Project, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	for i := range h.projects {
		if p := &h.projects[i]; contains(namespaces(p), ns) {
			return h.projectOf(p), nil
		}
	}
	return nil, nil
}

// InNoProject are the Applications whose namespaces no project holds, by namespace.
func (s *Store) InNoProject(ctx context.Context) (map[string][]string, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	for i := range h.projects {
		for _, ns := range namespaces(&h.projects[i]) {
			held[ns] = true
		}
	}
	var apps v1beta1.ApplicationList
	if err := s.Client.List(ctx, &apps); err != nil {
		return nil, err
	}
	out := map[string][]string{}
	for _, a := range apps.Items {
		if !held[a.Namespace] {
			out[a.Namespace] = append(out[a.Namespace], a.Name)
		}
	}
	return out, nil
}
