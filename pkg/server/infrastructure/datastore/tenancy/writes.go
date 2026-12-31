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
	"errors"
	"fmt"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/emicklei/go-restful/v3"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	clustercommon "github.com/oam-dev/cluster-gateway/pkg/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access"
	"github.com/oam-dev/kubevela/pkg/access/roles"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/utils"
)

// ErrNotAllowed is a write refused by the hub or by what the project's Tenant may reach.
var ErrNotAllowed = errors.New("not allowed")

// refusal is an ErrNotAllowed told to the person as it is written.
type refusal struct{ why string }

func (r refusal) Error() string        { return r.why }
func (r refusal) Is(target error) bool { return target == ErrNotAllowed }
func (r refusal) As(target any) bool {
	if e, ok := target.(*restful.ServiceError); ok {
		*e = restful.NewError(http.StatusForbidden, r.why)
		return true
	}
	return false
}

func notAllowed(format string, args ...any) error { return refusal{fmt.Sprintf(format, args...)} }

// HubReason is what the hub said, without the API server's preamble.
func HubReason(err error) string {
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		if m := status.Status().Message; m != "" {
			if i := strings.LastIndex(m, "denied request: "); i >= 0 {
				return m[i+len("denied request: "):]
			}
			return m
		}
	}
	return err.Error()
}

// hubError is what a write to the hub failed with, a refusal in the hub's own words.
func hubError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrNotAllowed):
		return err
	case apierrors.IsNotFound(err):
		return datastore.ErrRecordNotExist
	case apierrors.IsForbidden(err), apierrors.IsInvalid(err):
		return refusal{HubReason(err)}
	}
	return datastore.NewDBError(err)
}

// writer is who a Project is written as: the person whose request it is, so that the hub's own rules decide, or
// VelaUX itself where no one asked, as when signing in sets the roles a person's groups give them.
func (s *Store) writer(ctx context.Context) (c client.Client, person bool, err error) {
	user, _ := utils.HubNameFrom(ctx)
	if user == "" {
		// Nobody asked: VelaUX says so where it writes for itself, as at a sign-in, and anything else is held to its own account.
		if utils.ActsAsVelaUX(ctx) {
			return s.admin(), false, nil
		}
		return s.Client, false, nil
	}
	groups, _ := utils.OwnGroupsFrom(ctx)
	if utils.ActsAsAdmin(ctx) {
		groups = append(slices.Clone(groups), utils.UXAdminGroup)
	}
	c, err = s.person(user, groups)
	return c, true, err
}

// outside is what of a Project reaches past its own name, which only a hub admin sets.
func outside(p *v1alpha1.Project) []v1alpha1.ProjectEnvironment {
	out := []v1alpha1.ProjectEnvironment{{Namespace: p.Spec.Namespace, AllowedDestinations: p.Spec.AllowedDestinations}}
	for _, e := range p.Spec.Environments {
		if e.Namespace != "" || len(e.AllowedDestinations) > 0 || e.Adoption != nil {
			out = append(out, e)
		}
	}
	return out
}

// projectTenant is the Tenant a project made in VelaUX goes in: the one the person is working in, else the shared one.
func projectTenant(ctx context.Context) string {
	if t := tenantFrom(ctx); t != "" && t != kvtenancy.PlatformTenant() {
		return t
	}
	return kvtenancy.MigratedTenant
}

// ClaimedNamespace is the hub namespace project holds, or "" while it holds none: it is new, or waits for someone.
func (s *Store) ClaimedNamespace(ctx context.Context, project string) (string, error) {
	h, err := s.read(ctx)
	if err != nil {
		return "", err
	}
	if p := h.project(project); p != nil && p.Status.Phase == v1alpha1.NamespaceReady {
		return p.Status.Namespace, nil
	}
	return "", nil
}

// ProjectNamespace is the namespace the Tenant controller makes for a new VelaUX project given none.
func (s *Store) ProjectNamespace(ctx context.Context, project string) string {
	return projectTenant(ctx) + "-" + kvtenancy.DNSLabel(project)
}

func setProjectAnnotations(p *v1alpha1.Project, r *model.Project) {
	a := annotations(p)
	setOrDrop(a, kvtenancy.AnnotationAlias, r.Alias)
	setOrDrop(a, kvtenancy.AnnotationDescription, r.Description)
	setOrDrop(a, kvtenancy.AnnotationVelaUXOwner, r.Owner)
}

// addProject writes a VelaUX project as a Project of the Tenant the person is in. A namespace chosen for it is
// adopted, which only a hub admin may do; otherwise the Tenant controller makes one.
func (s *Store) addProject(ctx context.Context, r *model.Project) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	c, _, err := s.writer(ctx)
	if err != nil {
		return err
	}
	tenant := projectTenant(ctx)
	if h.by[tenant] == nil {
		if tenant != kvtenancy.MigratedTenant {
			return notAllowed("Tenant %s not found", tenant)
		}
		if err := c.Create(ctx, kvtenancy.MigrationTenant(tenant, "projects made in VelaUX")); err != nil && !apierrors.IsAlreadyExists(err) {
			return hubError(err)
		}
	}
	if err := ensureTenantNamespace(ctx, s.admin(), tenant); err != nil {
		return datastore.NewDBError(err)
	}
	p := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: kvtenancy.TenantNamespace(tenant), Name: kvtenancy.DNSLabel(r.Name)}}
	if r.Namespace != "" && r.Namespace != s.ProjectNamespace(ctx, r.Name) {
		p.Spec.Namespace = r.Namespace
	}
	setProjectAnnotations(p, r)
	if err := c.Create(ctx, p); apierrors.IsAlreadyExists(err) {
		return datastore.ErrRecordExist
	} else if err != nil {
		return hubError(err)
	}
	h.put(p)
	*r = *h.projectOf(h.at(p))
	return nil
}

func (s *Store) writeProject(ctx context.Context, r *model.Project) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	p := h.project(r.Name)
	if p == nil {
		return datastore.ErrRecordNotExist
	}
	_, err = s.editProject(ctx, p, func(p *v1alpha1.Project) error {
		setProjectAnnotations(p, r)
		return nil
	})
	return err
}

// put is the hub with p as it now stands.
func (h *hub) put(p *v1alpha1.Project) {
	h.envsC, h.tgsC, h.names = nil, nil, map[string]string{}
	if at := h.at(p); at != nil {
		*at = *p
	} else {
		h.projects = append(h.projects, *p)
	}
	h.nameProjects()
}

func (h *hub) at(p *v1alpha1.Project) *v1alpha1.Project {
	for i := range h.projects {
		if h.projects[i].Namespace == p.Namespace && h.projects[i].Name == p.Name {
			return &h.projects[i]
		}
	}
	return nil
}

// editProject changes the Project as it stands now, again on a conflict, and returns it written.
func (s *Store) editProject(ctx context.Context, at *v1alpha1.Project, change func(*v1alpha1.Project) error) (*v1alpha1.Project, error) {
	c, person, err := s.writer(ctx)
	if err != nil {
		return nil, err
	}
	p := &v1alpha1.Project{}
	err = retry.RetryOnConflict(retry.DefaultRetry, func() error {
		p = &v1alpha1.Project{}
		if err := s.Client.Get(ctx, client.ObjectKeyFromObject(at), p); err != nil {
			return err
		}
		before := p.DeepCopy()
		if err := change(p); err != nil {
			return err
		}
		if !person && !equality.Semantic.DeepEqual(outside(before), outside(p)) {
			return notAllowed("a hub admin chooses namespaces outside a project's name")
		}
		if equality.Semantic.DeepEqual(before, p) {
			return nil
		}
		return c.Update(ctx, p)
	})
	return p, hubError(err)
}

// removeProject deletes the Project; its namespaces stay.
func (s *Store) removeProject(ctx context.Context, r *model.Project) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	c, _, err := s.writer(ctx)
	if err != nil {
		return err
	}
	if p := h.project(r.Name); p != nil {
		if err := c.Delete(ctx, p); client.IgnoreNotFound(err) != nil {
			return hubError(err)
		}
	}
	return nil
}

func environment(p *v1alpha1.Project, name string) *v1alpha1.ProjectEnvironment {
	for _, e := range access.ProjectEnvironments(p) {
		if e.Name == name {
			return &e
		}
	}
	return nil
}

// addEnv writes a new VelaUX env as an environment of its Project. Its Applications live in the project's namespace
// and deploy to <tenant>-<project>-<env>; one given a namespace adopts it, which only a hub admin may do.
func (s *Store) addEnv(ctx context.Context, r *model.Env) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	p := h.project(r.Project)
	if p == nil {
		return datastore.ErrRecordNotExist
	}
	key, adopt := kvtenancy.DNSLabel(r.Name), r.Namespace
	switch {
	case r.Namespace == kvtenancy.ProjectNamespace(p) && hidesDefault(p):
		key, adopt = v1alpha1.DefaultEnvironment, ""
	case key == v1alpha1.DefaultEnvironment || environment(p, key) != nil:
		return datastore.ErrRecordExist
	case r.Namespace == access.EnvironmentNamespace(p, v1alpha1.ProjectEnvironment{Name: key}):
		adopt = ""
	case adopt != "":
		for i := range h.projects {
			if contains(namespaces(&h.projects[i]), adopt) {
				return datastore.ErrRecordExist
			}
		}
		for _, e := range h.envs() {
			if e.e.Namespace == adopt {
				return datastore.ErrRecordExist
			}
		}
	}
	return s.setEnv(ctx, h, p, key, adopt, r)
}

// setEnv writes r as p's environment key and reads it back into r, under the name VelaUX has for it.
func (s *Store) setEnv(ctx context.Context, h *hub, p *v1alpha1.Project, key, adopt string, r *model.Env) error {
	named, err := s.targetRecords(ctx, h, p, r.Targets)
	if err != nil {
		return err
	}
	ns := access.EnvironmentNamespace(p, v1alpha1.ProjectEnvironment{Name: key, Namespace: adopt})
	if len(r.Targets) == 0 {
		if err := s.within(ctx, h, p, ns, clusterTargets(r.Clusters)); err != nil {
			return err
		}
	}
	if err := s.within(ctx, h, p, ns, named); err != nil {
		return err
	}
	written, err := s.editProject(ctx, p, func(p *v1alpha1.Project) error {
		putEnv(p, key, adopt, r, named)
		return nil
	})
	if err != nil {
		return err
	}
	h.put(written)
	for _, e := range h.envs() {
		if e.p == h.at(written) && e.e.Name == key {
			*r = *h.envOf(e)
			return nil
		}
	}
	return nil
}

func sameSet(a, b []string) bool {
	a, b = slices.Clone(a), slices.Clone(b)
	slices.Sort(a)
	slices.Sort(b)
	return slices.Equal(slices.Compact(a), slices.Compact(b))
}

func (s *Store) writeEnv(ctx context.Context, r *model.Env) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	old := h.env(r.Name)
	if old == nil {
		if isSynced(r) {
			return s.keepSynced(ctx, r)
		}
		return datastore.ErrRecordNotExist
	}
	was := h.envOf(old)
	targets, clusters := !sameSet(was.Targets, r.Targets), r.Clusters != nil && !sameSet(was.Clusters, r.Clusters)
	switch {
	case targets:
		return s.setEnv(ctx, h, old.p, old.e.Name, old.e.Namespace, r)
	case clusters && len(old.e.AllowedDestinations) > 0:
		return notAllowed("a hub admin chose where env %s deploys: they change it on the project", r.Name)
	case clusters:
		if err := s.within(ctx, h, old.p, access.EnvironmentNamespace(old.p, old.e), clusterTargets(r.Clusters)); err != nil {
			return err
		}
	}
	_, err = s.editProject(ctx, old.p, func(p *v1alpha1.Project) error {
		if clusters {
			setEnvironment(p, old.e.Name, func(e *v1alpha1.ProjectEnvironment) { e.Clusters = r.Clusters })
		}
		about(p, kvtenancy.AnnotationVelaUXEnvironments, old.e.Name, envInfo(old.e.Name, r))
		return nil
	})
	return err
}

func clusterTargets(clusters []string) []kvtenancy.VelaUXTarget {
	var out []kvtenancy.VelaUXTarget
	for _, c := range clusters {
		out = append(out, kvtenancy.VelaUXTarget{Cluster: c})
	}
	return out
}

func envInfo(key string, r *model.Env) kvtenancy.VelaUXInfo {
	info := kvtenancy.VelaUXInfo{Alias: r.Alias, Description: r.Description}
	if info.Alias == key {
		info.Alias = ""
	}
	return info
}

// setEnvironment changes p's environment name, writing the default one down if it was not.
func setEnvironment(p *v1alpha1.Project, name string, change func(*v1alpha1.ProjectEnvironment)) {
	for i := range p.Spec.Environments {
		if e := &p.Spec.Environments[i]; e.Name == name || e.Name == "" && name == v1alpha1.DefaultEnvironment {
			change(e)
			return
		}
	}
	e := v1alpha1.ProjectEnvironment{Name: name}
	change(&e)
	p.Spec.Environments = append([]v1alpha1.ProjectEnvironment{e}, p.Spec.Environments...)
}

// targetRecords are the targets named, as p has them, or as the sync kept them.
func (s *Store) targetRecords(ctx context.Context, h *hub, p *v1alpha1.Project, names []string) ([]kvtenancy.VelaUXTarget, error) {
	var out []kvtenancy.VelaUXTarget
	for _, n := range names {
		if t := h.target(n); t != nil && t.p == p {
			out = append(out, kvtenancy.VelaUXTarget{Name: t.key, Known: t.info.Name, Alias: t.info.Alias, Description: t.info.Description, Cluster: t.cluster, Namespace: t.namespace, Variable: t.info.Variable})
			continue
		}
		tg := &model.Target{Name: n}
		if s.DataStore.Get(ctx, tg) == nil && isSynced(tg) && tg.Project == h.projectName(p) && tg.Cluster != nil {
			out = append(out, kvtenancy.VelaUXTarget{Name: n, Known: n, Cluster: tg.Cluster.ClusterName, Namespace: tg.Cluster.Namespace})
		}
	}
	return out, nil
}

// within refuses targets the project's Tenant is not allowed, naming who allows them: VelaUX, which writes for people
// who may not, must not widen a Tenant, nor write what the Tenant controller would withhold.
func (s *Store) within(ctx context.Context, h *hub, p *v1alpha1.Project, ns string, targets []kvtenancy.VelaUXTarget) error {
	level := h.level(kvtenancy.ProjectTenant(p))
	var joined corev1.SecretList
	for _, t := range targets {
		env := t.Namespace
		if env == "" {
			env = ns
		}
		if t.Cluster == multicluster.ClusterLocalName && (env == ns || contains(namespaces(p), env)) {
			continue
		}
		if joined.Items == nil {
			if err := s.admin().List(ctx, &joined, client.InNamespace(multicluster.ClusterGatewaySecretNamespace), client.HasLabels{clustercommon.LabelKeyClusterCredentialType}); err != nil {
				return datastore.NewDBError(err)
			}
		}
		c := roles.Cluster{Name: t.Cluster}
		for _, j := range joined.Items {
			if j.Name == t.Cluster {
				c.Labels = j.Labels
			}
		}
		// An env under the project's name, or in the namespace it holds, needs its clusters allowed and no more.
		what, outside := "cluster "+t.Cluster, kvtenancy.ClusterWithinCeiling(level, c)
		if env != ns {
			what, outside = env+" on cluster "+t.Cluster, kvtenancy.DestinationWithinCeiling(level, c, env)
		}
		if outside != "" {
			who := "a hub admin adds it under Admin > Tenants"
			if parent := h.by[kvtenancy.ProjectTenant(p)].Spec.Parent; parent != "" {
				who = "an admin of " + alias(h.by[parent]) + " adds it on its Child Tenants tab"
			}
			return notAllowed("Tenant %s may not deploy to %s: %s", alias(h.by[kvtenancy.ProjectTenant(p)]), what, who)
		}
	}
	return nil
}

func about(p *v1alpha1.Project, annotation, name string, info kvtenancy.VelaUXInfo) {
	all := fromJSON[kvtenancy.VelaUXInfo](p.Annotations, annotation)
	if info.Name == "" && info.Alias == "" && info.Description == "" && len(info.Variable) == 0 {
		delete(all, name)
	} else {
		all[name] = info
	}
	setJSON(annotations(p), annotation, all, len(all) == 0)
}

// dropEnv takes the environment key off p with what is part of it, leaving the targets it deployed through to spare.
// The others naming it go too, unless it is to be written again.
func dropEnv(p *v1alpha1.Project, key string, again bool) {
	gone := map[string]bool{key: true}
	for _, e := range p.Spec.Environments {
		if partOf(p, e) == key {
			gone[e.Name] = true
		}
	}
	spare := fromJSON[spareTarget](p.Annotations, annotationSpareTargets)
	info := fromJSON[kvtenancy.VelaUXInfo](p.Annotations, kvtenancy.AnnotationVelaUXTargets)
	p.Spec.Targets = slices.DeleteFunc(p.Spec.Targets, func(t v1alpha1.Target) bool {
		e := t.Environment
		if e == "" {
			e = v1alpha1.DefaultEnvironment
		}
		if !gone[e] || again && info[t.Name].Name == "" {
			return false
		}
		if at := destinations(p, e); len(t.Clusters) == 1 && info[t.Name].Name != "" {
			for _, d := range at {
				if c, ns := split(d); c == t.Clusters[0] {
					if ns == access.EnvironmentNamespace(p, *environment(p, e)) {
						ns = ""
					}
					spare[t.Name] = spareTarget{VelaUXInfo: info[t.Name], Cluster: c, Namespace: ns}
				}
			}
		}
		about(p, kvtenancy.AnnotationVelaUXTargets, t.Name, kvtenancy.VelaUXInfo{})
		return true
	})
	setJSON(annotations(p), annotationSpareTargets, spare, len(spare) == 0)
	p.Spec.Environments = slices.DeleteFunc(p.Spec.Environments, func(e v1alpha1.ProjectEnvironment) bool {
		name := e.Name
		if name == "" {
			name = v1alpha1.DefaultEnvironment
		}
		return gone[name]
	})
	about(p, kvtenancy.AnnotationVelaUXEnvironments, key, kvtenancy.VelaUXInfo{})
	if key == v1alpha1.DefaultEnvironment {
		delete(p.Annotations, kvtenancy.AnnotationVelaUXEnv)
		p.Spec.Environments = append([]v1alpha1.ProjectEnvironment{{Name: key, Clusters: hubOnlyClusters}}, p.Spec.Environments...)
	}
}

func split(d string) (string, string) {
	for i := range d {
		if d[i] == '/' {
			return d[:i], d[i+1:]
		}
	}
	return d, ""
}

// putEnv writes r on p as environment key, in place of the one there, by the rules migration follows. What stays under
// the project's name is written as clusters alone, which its own admins may set.
func putEnv(p *v1alpha1.Project, key, adopt string, r *model.Env, targets []kvtenancy.VelaUXTarget) {
	var old v1alpha1.ProjectEnvironment
	isNew := true
	if e := environment(p, key); e != nil && (key != v1alpha1.DefaultEnvironment || !hidesDefault(p)) {
		old, isNew = *e, false
	}
	named := p.Annotations[kvtenancy.AnnotationVelaUXEnv] != "" || key == v1alpha1.DefaultEnvironment && isNew
	ns := access.EnvironmentNamespace(p, v1alpha1.ProjectEnvironment{Name: key, Namespace: adopt})
	dropEnv(p, key, true)
	made := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: p.Namespace, Name: p.Name, Annotations: map[string]string{}},
		Spec: v1alpha1.ProjectSpec{Namespace: kvtenancy.ProjectNamespace(p)}}
	byName := map[string]kvtenancy.VelaUXTarget{}
	env := kvtenancy.VelaUXEnv{Name: key, Namespace: ns}
	for _, t := range targets {
		byName[t.Name] = t
		env.Targets = append(env.Targets, t.Name)
	}
	kvtenancy.VelaUXEnvironments(made, []kvtenancy.VelaUXEnv{env}, byName, func(string, ...interface{}) {})
	for _, e := range made.Spec.Environments {
		if e.Name != key {
			if e.Name != v1alpha1.DefaultEnvironment {
				p.Spec.Environments = append(p.Spec.Environments, e)
			}
			continue
		}
		e.Namespace, e.Adoption = adopt, old.Adoption
		if len(targets) == 0 && len(r.Clusters) > 0 {
			e.Clusters = r.Clusters
		}
		own := !slices.ContainsFunc(e.AllowedDestinations, func(d v1alpha1.DestinationSelector) bool { return d.Envs[0] != ns })
		if own && len(e.AllowedDestinations) > 0 && len(old.AllowedDestinations) == 0 {
			for _, d := range e.AllowedDestinations {
				if !contains(e.Clusters, d.Clusters[0]) {
					e.Clusters = append(e.Clusters, d.Clusters[0])
				}
			}
			e.AllowedDestinations = nil
		}
		setEnvironment(p, key, func(at *v1alpha1.ProjectEnvironment) { *at = e })
		if key == v1alpha1.DefaultEnvironment && named {
			annotations(p)[kvtenancy.AnnotationVelaUXEnv] = r.Name
		}
	}
	about(p, kvtenancy.AnnotationVelaUXEnvironments, key, envInfo(key, r))
	spare := fromJSON[spareTarget](p.Annotations, annotationSpareTargets)
	for _, t := range made.Spec.Targets {
		p.Spec.Targets = append(p.Spec.Targets, t)
		delete(spare, t.Name)
	}
	setJSON(annotations(p), annotationSpareTargets, spare, len(spare) == 0)
	for n, i := range fromJSON[kvtenancy.VelaUXInfo](made.Annotations, kvtenancy.AnnotationVelaUXTargets) {
		about(p, kvtenancy.AnnotationVelaUXTargets, n, i)
	}
}

// removeEnv takes the environment off its Project; its namespace stays. What the sync kept is VelaUX's own.
func (s *Store) removeEnv(ctx context.Context, r *model.Env) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	e := h.env(r.Name)
	if e == nil {
		return s.DataStore.Delete(ctx, r)
	}
	if e.isDefault() && e.p.Annotations[kvtenancy.AnnotationVelaUXEnv] == "" {
		return notAllowed("env %s is the project's own namespace, so it goes with the project", r.Name)
	}
	_, err = s.editProject(ctx, e.p, func(p *v1alpha1.Project) error {
		dropEnv(p, e.e.Name, false)
		return nil
	})
	return err
}

// addTarget keeps a new target on its Project to spare, until an env uses it.
func (s *Store) addTarget(ctx context.Context, r *model.Target) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	p := h.project(r.Project)
	if p == nil {
		return datastore.ErrRecordNotExist
	}
	key := kvtenancy.DNSLabel(r.Name)
	for _, t := range h.targets() {
		if t.p == p && t.key == key {
			return datastore.ErrRecordExist
		}
	}
	if r.Environment != "" {
		return s.addEnvTarget(ctx, h, p, key, r)
	}
	at := spareTarget{VelaUXInfo: kvtenancy.VelaUXInfo{Name: h.projectName(p) + "-" + key, Alias: r.Alias, Description: r.Description, Variable: r.Variable}}
	if r.Cluster != nil {
		at.Cluster, at.Namespace = r.Cluster.ClusterName, r.Cluster.Namespace
	}
	written, err := s.editProject(ctx, p, func(p *v1alpha1.Project) error {
		spare := fromJSON[spareTarget](p.Annotations, annotationSpareTargets)
		spare[key] = at
		setJSON(annotations(p), annotationSpareTargets, spare, false)
		return nil
	})
	if err != nil {
		return err
	}
	h.put(written)
	for _, t := range h.targets() {
		if t.p == h.at(written) && t.key == key {
			*r = *h.targetOf(t)
			return nil
		}
	}
	return nil
}

// addEnvTarget writes a new target of one of p's envs, some of its clusters or all of them.
func (s *Store) addEnvTarget(ctx context.Context, h *hub, p *v1alpha1.Project, key string, r *model.Target) error {
	e := h.env(r.Environment)
	if e == nil || e.p != p {
		return notAllowed("project %s has no environment %s", h.projectName(p), r.Environment)
	}
	has := h.envOf(e).Clusters
	for _, c := range r.Clusters {
		if !contains(has, c) {
			return notAllowed("environment %s does not deploy to cluster %s: add it to the environment first", r.Environment, c)
		}
	}
	written, err := s.editProject(ctx, p, func(p *v1alpha1.Project) error {
		p.Spec.Targets = append(p.Spec.Targets, v1alpha1.Target{Name: key, Environment: e.e.Name, Clusters: r.Clusters})
		about(p, kvtenancy.AnnotationVelaUXTargets, key, kvtenancy.VelaUXInfo{Alias: r.Alias, Description: r.Description, Variable: r.Variable})
		return nil
	})
	if err != nil {
		return err
	}
	h.put(written)
	for _, t := range h.targets() {
		if t.p == h.at(written) && t.key == key {
			*r = *h.targetOf(t)
			return nil
		}
	}
	return nil
}

func (s *Store) writeTarget(ctx context.Context, r *model.Target) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	t := h.target(r.Name)
	if t == nil {
		if isSynced(r) {
			return s.keepSynced(ctx, r)
		}
		return datastore.ErrRecordNotExist
	}
	info := kvtenancy.VelaUXInfo{Name: t.info.Name, Alias: r.Alias, Description: r.Description, Variable: r.Variable}
	if info.Alias == t.key {
		info.Alias = ""
	}
	at := kvtenancy.VelaUXTarget{Name: t.key, Known: t.info.Name, Alias: info.Alias, Description: r.Description, Variable: r.Variable}
	if r.Cluster != nil {
		at.Cluster, at.Namespace = r.Cluster.ClusterName, r.Cluster.Namespace
	}
	if t.spare {
		_, err := s.editProject(ctx, t.p, func(p *v1alpha1.Project) error {
			spare := fromJSON[spareTarget](p.Annotations, annotationSpareTargets)
			spare[t.key] = spareTarget{VelaUXInfo: info, Cluster: at.Cluster, Namespace: at.Namespace}
			setJSON(annotations(p), annotationSpareTargets, spare, false)
			return nil
		})
		return err
	}
	if at.Cluster == t.cluster && at.Namespace == t.namespace {
		_, err := s.editProject(ctx, t.p, func(p *v1alpha1.Project) error {
			about(p, kvtenancy.AnnotationVelaUXTargets, t.key, info)
			return nil
		})
		return err
	}
	var e *env
	for _, x := range h.envs() {
		if x.p == t.p && x.e.Name == t.environment {
			e = x
		}
	}
	if e == nil || !t.own() || !hasTarget(t.p, t.key) {
		return notAllowed("target %s comes from the project's environments or its Tenant: change it there", r.Name)
	}
	rec := h.envOf(e)
	named, err := s.targetRecords(ctx, h, t.p, rec.Targets)
	if err != nil {
		return err
	}
	for i := range named {
		if named[i].Name == t.key {
			named[i] = at
		}
	}
	if err := s.within(ctx, h, t.p, access.EnvironmentNamespace(e.p, e.e), named); err != nil {
		return err
	}
	_, err = s.editProject(ctx, t.p, func(p *v1alpha1.Project) error {
		putEnv(p, e.e.Name, e.e.Namespace, rec, named)
		return nil
	})
	return err
}

func hasTarget(p *v1alpha1.Project, key string) bool {
	return slices.ContainsFunc(p.Spec.Targets, func(x v1alpha1.Target) bool { return x.Name == key })
}

func (s *Store) removeTarget(ctx context.Context, r *model.Target) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	t := h.target(r.Name)
	if t == nil {
		return s.DataStore.Delete(ctx, r)
	}
	if !t.spare && !hasTarget(t.p, t.key) {
		return notAllowed("target %s comes from the project's environments or its Tenant: change it there", r.Name)
	}
	_, err = s.editProject(ctx, t.p, func(p *v1alpha1.Project) error {
		spare := fromJSON[spareTarget](p.Annotations, annotationSpareTargets)
		delete(spare, t.key)
		setJSON(annotations(p), annotationSpareTargets, spare, len(spare) == 0)
		p.Spec.Targets = slices.DeleteFunc(p.Spec.Targets, func(x v1alpha1.Target) bool { return x.Name == t.key })
		about(p, kvtenancy.AnnotationVelaUXTargets, t.key, kvtenancy.VelaUXInfo{})
		return nil
	})
	return err
}

// writeMember sets a user's roles in the project: built-in roles as members, others for VelaUX alone. What they have
// from a Tenant comes with it, so written back with their record it is no membership.
func (s *Store) writeMember(ctx context.Context, u *model.ProjectUser) error {
	u, err := s.memberOnHub(ctx, u)
	if err != nil {
		return err
	}
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	p := h.project(u.ProjectName)
	if p == nil {
		return datastore.ErrRecordNotExist
	}
	from, had := h.inherited(kvtenancy.ProjectTenant(p))[u.Username], own(p)[u.Username]
	keep := slices.DeleteFunc(slices.Clone(u.UserRoles), func(r string) bool { return contains(from, r) && !contains(had, r) })
	_, err = s.editProject(ctx, p, func(p *v1alpha1.Project) error {
		setMember(p, u.Username, keep, u.GroupRoles)
		return nil
	})
	return err
}

func (s *Store) removeMember(ctx context.Context, u *model.ProjectUser) error {
	u, err := s.memberOnHub(ctx, u)
	if err != nil {
		return err
	}
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	p := h.project(u.ProjectName)
	if p == nil {
		return datastore.ErrRecordNotExist
	}
	if _, mine := own(p)[u.Username]; !mine {
		if _, theirs := h.inherited(kvtenancy.ProjectTenant(p))[u.Username]; theirs {
			return notAllowed("%s is in this project through its Tenant: remove them in Tenant settings", u.Username)
		}
	}
	_, err = s.editProject(ctx, p, func(p *v1alpha1.Project) error {
		setMember(p, u.Username, nil, nil)
		return nil
	})
	return err
}

func setMember(p *v1alpha1.Project, user string, roles, groupRoles []string) {
	var held []v1alpha1.ProjectRole
	var custom []string
	for _, r := range roles {
		if role, ok := kvtenancy.VelaUXRoles[r]; ok {
			held = append(held, role)
		} else {
			custom = append(custom, r)
		}
	}
	p.Spec.Members = kvtenancy.SetHeld(p.Spec.Members, rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: user},
		slices.Collect(maps.Values(kvtenancy.VelaUXRoles)), held)
	setUserRoles(p, kvtenancy.AnnotationVelaUXMemberRoles, user, custom)
	setUserRoles(p, annotationGroupRoles, user, groupRoles)
}

func setUserRoles(p *v1alpha1.Project, annotation, user string, roles []string) {
	all := rolesByUser(p, annotation)
	if len(roles) == 0 {
		delete(all, user)
	} else {
		all[user] = roles
	}
	setJSON(annotations(p), annotation, all, len(all) == 0)
}
