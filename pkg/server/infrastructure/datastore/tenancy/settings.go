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
	"maps"
	"sort"
	"strings"

	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	clusterv1alpha1 "github.com/oam-dev/cluster-gateway/pkg/apis/cluster/v1alpha1"
	clustercommon "github.com/oam-dev/cluster-gateway/pkg/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	"github.com/oam-dev/kubevela/pkg/accessrules"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
)

// A Tenant is administered as the person: VelaUX reads it, asks the hub what the person may change, and writes as
// them, so the hub's admission decides every change. A platform admin's groups hold VelaUX's admin group.

// ErrNotReached is a Tenant the person is in no part of.
var ErrNotReached = errors.New("tenant not found")

// Settings are a Tenant as its settings page shows it.
type Settings struct {
	// Platform is set for the Tenant holding the system namespace.
	Platform bool
	Name     string
	Alias    string
	Parent   string
	Path     []string
	Admins   []v1alpha1.TenantAdmin
	Members  []v1alpha1.Member
	Children []Child
	// Projects are the Projects the Tenant owns itself.
	Projects []string
	// Removal is how its own removal stands, if somebody has deleted it, and ProjectRemovals those of its Projects by name.
	Removal         *Removal
	ProjectRemovals map[string]*Removal
	// Upgrade is how its move to a later version of its blueprint stands, if that waits for an Operation.
	Upgrade *TenantUpgrade
	// ChildHook and ProjectHook are what runs before a Tenant below it, or one of its Projects, is removed.
	ChildHook, ProjectHook *RemovalHook
	// Home is the namespace holding its shared Configs and definitions, and HomeProject the Project sharing it, if any.
	Home        string
	HomeProject string
	// Sharing is what the Tenant and its Projects share with other Tenants; Connections are the Platform's that
	// touch the Tenant, which bound it.
	Sharing             []Sharing
	Connections         []accessrules.Connection
	Sessions            map[v1alpha1.ProjectRole]*v1alpha1.SessionLimits
	AllowedDestinations []v1alpha1.DestinationSelector
	Attributes          map[string]string
	// HubOnly is set when neither it nor a Tenant above was allowed any destination.
	HubOnly bool
	// Clusters are those the person may give the Tenant; none when its destinations are not theirs to set.
	Clusters []Cluster
	Can      Can
}

// Cluster is a joined cluster, local being the hub.
type Cluster struct {
	Name, Alias string
	// Labels are those its admins gave it, KubeVela's own left out.
	Labels map[string]string
}

// Sharing is one sharing rule: a Project's, or with Project empty, the Tenant's own shared objects'. Closed says
// what of it reaches nobody.
type Sharing struct {
	Project string
	Rule    v1alpha1.SharingRule
	Closed  []string
}

// Child is a Tenant directly below.
type Child struct {
	Name                string
	Alias               string
	Projects            int
	AllowedDestinations []v1alpha1.DestinationSelector
	HubOnly             bool
	Removal             *Removal
	Upgrade             *TenantUpgrade
}

// Can is what the person may change: People are the Tenant's admins and members, Children and Projects what sits
// below it, Policies what it may reach, which is the level above's.
type Can struct {
	People   bool
	Children bool
	Projects bool
	Policies bool
}

// Policies are the fields the level above sets.
type Policies struct {
	Sessions            map[v1alpha1.ProjectRole]*v1alpha1.SessionLimits
	AllowedDestinations []v1alpha1.DestinationSelector
	Attributes          map[string]string
}

func (s *Store) person(user string, groups []string) (client.Client, error) {
	if s.As != nil {
		return s.As(user, groups)
	}
	if s.Sessions == nil {
		return nil, errors.New("tenancy is off")
	}
	return s.Sessions.as(user, groups)
}

func (s *Store) allowed(ctx context.Context, c client.Client, verb, resource, name string) bool {
	if s.Allowed != nil {
		return s.Allowed(verb, resource, name)
	}
	r := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
		Verb: verb, Group: "core.oam.dev", Resource: resource, Name: name}}}
	return c.Create(ctx, r) == nil && r.Status.Allowed
}

// allowedIn asks the hub whether the person may do verb in one namespace.
func (s *Store) allowedIn(ctx context.Context, c client.Client, verb, group, resource, namespace string) bool {
	if s.Allowed != nil {
		return s.Allowed(verb, resource, namespace)
	}
	r := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
		Verb: verb, Group: group, Resource: resource, Namespace: namespace}}}
	return c.Create(ctx, r) == nil && r.Status.Allowed
}

// TenantSettings reads a Tenant the person reaches, and what they may change of it.
func (s *Store) TenantSettings(ctx context.Context, user string, groups []string, platformAdmin bool, name string) (*Settings, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	t, ok := h.by[name]
	if !ok || !h.reached(user, groups, platformAdmin)[name] {
		return nil, ErrNotReached
	}
	out := &Settings{Name: t.Name, Alias: alias(t), Parent: t.Spec.Parent, Admins: t.Spec.Admins, Members: t.Spec.Members,
		Home: home(t), AllowedDestinations: t.Spec.AllowedDestinations, Attributes: t.Spec.Attributes, HubOnly: h.hubOnly(name), Sessions: map[v1alpha1.ProjectRole]*v1alpha1.SessionLimits{}}
	c, err := s.person(user, groups)
	if err != nil {
		return nil, err
	}
	out.Removal, out.Upgrade = s.removal(ctx, c, t, tenantTarget(t.Name)), s.upgrade(ctx, c, h, t)
	up := chain(h.by, name)
	for i := len(up) - 1; i >= 0; i-- {
		out.Path = append(out.Path, alias(h.by[up[i]]))
	}
	for r, ps := range t.Spec.ProjectRoles {
		if ps.Sessions != nil {
			out.Sessions[r] = ps.Sessions
		}
	}
	for i := range h.tenants {
		if below := &h.tenants[i]; below.Spec.Parent == name {
			out.Children = append(out.Children, Child{Name: below.Name, Alias: alias(below), Projects: len(h.projectsUnder(below.Name)), AllowedDestinations: below.Spec.AllowedDestinations,
				HubOnly: h.hubOnly(below.Name), Removal: s.removal(ctx, c, below, tenantTarget(below.Name)), Upgrade: s.upgrade(ctx, c, h, below)})
		}
	}
	sort.Slice(out.Children, func(i, j int) bool { return out.Children[i].Alias < out.Children[j].Alias })
	for i := range h.projects {
		if p := &h.projects[i]; kvtenancy.ProjectTenant(p) == name {
			out.Projects = append(out.Projects, p.Name)
			if r := s.removal(ctx, c, p, projectTarget(p)); r != nil {
				if out.ProjectRemovals == nil {
					out.ProjectRemovals = map[string]*Removal{}
				}
				out.ProjectRemovals[p.Name] = r
			}
			if kvtenancy.ProjectNamespace(p) == out.Home {
				out.HomeProject = p.Name
			}
		}
	}
	sort.Strings(out.Projects)
	if err := s.sharing(ctx, h, t, out); err != nil {
		return nil, err
	}
	if out.Platform = name == kvtenancy.PlatformTenant(); out.Platform {
		// The Platform holds the system namespace alone, and only a hub admin chooses its people.
		hubAdmin := s.allowed(ctx, c, "update", "tenants", "")
		out.Can = Can{People: hubAdmin, Policies: hubAdmin}
		return out, nil
	}
	own := s.allowed(ctx, c, "update", "tenants", name)
	out.Can = Can{People: own, Children: own, Projects: own && s.allowedIn(ctx, c, "create", v1alpha1.Group, "projects", kvtenancy.TenantNamespace(name))}
	if out.Can.Children {
		out.ChildHook = removalHook(ctx, s.Client, v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant})
	}
	if out.Can.Projects {
		out.ProjectHook = removalHook(ctx, s.Client, v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetProject})
	}
	if t.Spec.Parent == "" {
		out.Can.Policies = s.allowed(ctx, c, "update", "tenants", "")
	} else {
		out.Can.Policies = s.allowed(ctx, c, "update", "tenants", t.Spec.Parent)
	}
	if out.Can.Policies {
		if out.Clusters, err = s.clusters(ctx, h.level(t.Spec.Parent)); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ProjectClusters are the clusters the project's envs may use, the hub first.
func (s *Store) ProjectClusters(ctx context.Context, project string) ([]Cluster, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	p := h.project(project)
	if p == nil {
		return nil, datastore.ErrRecordNotExist
	}
	return s.clusters(ctx, h.level(kvtenancy.ProjectTenant(p)))
}

// clusters are the joined clusters the Tenants of level allow, the hub first.
func (s *Store) clusters(ctx context.Context, level []*v1alpha1.Tenant) ([]Cluster, error) {
	var joined corev1.SecretList
	if err := s.admin().List(ctx, &joined, client.InNamespace(multicluster.ClusterGatewaySecretNamespace),
		client.HasLabels{clustercommon.LabelKeyClusterCredentialType}); err != nil {
		return nil, err
	}
	sort.Slice(joined.Items, func(i, j int) bool { return joined.Items[i].Name < joined.Items[j].Name })
	var out []Cluster
	if roles.WithinDestinationCeiling(level, roles.Cluster{Name: multicluster.ClusterLocalName}) {
		out = append(out, Cluster{Name: multicluster.ClusterLocalName})
	}
	for _, c := range joined.Items {
		if roles.WithinDestinationCeiling(level, roles.Cluster{Name: c.Name, Labels: c.Labels}) {
			labels := maps.Clone(c.Labels)
			maps.DeleteFunc(labels, func(k, _ string) bool { return strings.HasPrefix(k, "cluster.core.oam.dev/") })
			out = append(out, Cluster{Name: c.Name, Alias: c.Annotations[clusterv1alpha1.AnnotationClusterAlias], Labels: labels})
		}
	}
	return out, nil
}

// change applies edit to the Tenant and writes it as the person.
func (s *Store) change(ctx context.Context, user string, groups []string, name string, edit func(*v1alpha1.Tenant)) error {
	return s.changeIf(ctx, user, groups, name, func(t *v1alpha1.Tenant) error {
		edit(t)
		return nil
	})
}

// changeIf is change where edit may refuse.
func (s *Store) changeIf(ctx context.Context, user string, groups []string, name string, edit func(*v1alpha1.Tenant) error) error {
	t := &v1alpha1.Tenant{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: name}, t); err != nil {
		return err
	}
	if err := edit(t); err != nil {
		return err
	}
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	return c.Update(ctx, t)
}

// SetPeople writes a Tenant's admins and members.
func (s *Store) SetPeople(ctx context.Context, user string, groups []string, name string, admins []v1alpha1.TenantAdmin, members []v1alpha1.Member) error {
	who, err := s.hubNames(ctx)
	if err != nil {
		return err
	}
	for i := range admins {
		who.subject(&admins[i].Subject)
	}
	for i := range members {
		who.subject(&members[i].Subject)
	}
	return s.change(ctx, user, groups, name, func(t *v1alpha1.Tenant) {
		t.Spec.Admins, t.Spec.Members = admins, members
	})
}

// sharing fills in what t and its Projects share, and the connections from or to t or a Tenant above it.
func (s *Store) sharing(ctx context.Context, h *hub, t *v1alpha1.Tenant, out *Settings) error {
	conns, _, err := kvtenancy.PlatformConfigs(ctx, s.Client)
	if err != nil {
		return err
	}
	for _, c := range conns {
		if under(h.by, t.Name, c.From) || under(h.by, t.Name, c.To) {
			out.Connections = append(out.Connections, c)
		}
	}
	add := func(project string, rules []v1alpha1.SharingRule) {
		for _, r := range rules {
			out.Sharing = append(out.Sharing, Sharing{Project: project, Rule: r, Closed: kvtenancy.Closed(h.by, conns, t.Name, r)})
		}
	}
	add("", t.Spec.SharingRules)
	for i := range h.projects {
		if p := &h.projects[i]; kvtenancy.ProjectTenant(p) == t.Name {
			add(p.Name, p.Spec.SharingRules)
		}
	}
	return nil
}

// SetSharing writes the sharing rules of a Project of the Tenant, or with project empty, of the Tenant itself.
func (s *Store) SetSharing(ctx context.Context, user string, groups []string, name, project string, rules []v1alpha1.SharingRule) error {
	if project == "" {
		return s.change(ctx, user, groups, name, func(t *v1alpha1.Tenant) { t.Spec.SharingRules = rules })
	}
	p := &v1alpha1.Project{}
	if err := s.Client.Get(ctx, client.ObjectKey{Namespace: kvtenancy.TenantNamespace(name), Name: project}, p); err != nil {
		return err
	}
	p.Spec.SharingRules = rules
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	return c.Update(ctx, p)
}

// SetPolicies writes what a Tenant may reach: session rules per role, targets and attributes. A role's other
// settings are kept.
func (s *Store) SetPolicies(ctx context.Context, user string, groups []string, name string, p Policies) error {
	return s.change(ctx, user, groups, name, func(t *v1alpha1.Tenant) {
		t.Spec.AllowedDestinations, t.Spec.Attributes = p.AllowedDestinations, p.Attributes
		roles := t.Spec.ProjectRoles
		if roles == nil {
			roles = map[v1alpha1.ProjectRole]v1alpha1.ProjectRoleSettings{}
		}
		for r, rs := range roles {
			rs.Sessions = p.Sessions[r]
			roles[r] = rs
		}
		for r, sl := range p.Sessions {
			if _, ok := roles[r]; !ok {
				roles[r] = v1alpha1.ProjectRoleSettings{Sessions: sl}
			}
		}
		for r, rs := range roles {
			if unset(rs) {
				delete(roles, r)
			}
		}
		if len(roles) == 0 {
			roles = nil
		}
		t.Spec.ProjectRoles = roles
	})
}

// unset reports whether a Tenant says nothing of a project role. An empty list says something: none.
func unset(rs v1alpha1.ProjectRoleSettings) bool {
	return rs.Sessions == nil && rs.OperationImpact == nil && rs.ApproveImpact == nil && rs.DestinationAccess == nil
}

// AddChild creates a Tenant below name, as the person.
func (s *Store) AddChild(ctx context.Context, user string, groups []string, name, child, childAlias string) error {
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	t := &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: child}, Spec: v1alpha1.TenantSpec{Parent: name}}
	if childAlias != "" {
		t.Annotations = map[string]string{kvtenancy.AnnotationAlias: childAlias}
	}
	return c.Create(ctx, t)
}

// AddProject creates a Project of name, as the person.
func (s *Store) AddProject(ctx context.Context, user string, groups []string, name, project string) error {
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	return c.Create(ctx, &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: kvtenancy.TenantNamespace(name), Name: project}})
}

// Remove deletes the child Tenant or the Project of name that obj names, as the person; its namespaces stay, as its deletion
// policy says.
func (s *Store) Remove(ctx context.Context, user string, groups []string, name string, obj client.Object) error {
	if _, ok := obj.(*v1alpha1.Project); ok {
		obj.SetNamespace(kvtenancy.TenantNamespace(name))
	}
	if err := s.Client.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
		return err
	}
	switch o := obj.(type) {
	case *v1alpha1.Tenant:
		if o.Spec.Parent != name {
			return ErrNotReached
		}
	case *v1alpha1.Project:
		if kvtenancy.ProjectTenant(o) != name {
			return ErrNotReached
		}
	}
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	return c.Delete(ctx, obj)
}
