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
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/tidwall/gjson"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
)

// Store is a DataStore whose project, env, target and member tables are Tenants and Projects on the hub. Client
// acts as VelaUX itself.
type Store struct {
	datastore.DataStore
	Client client.Client
	// Asker answers what a person may do in a project; nil leaves VelaUX's own roles in charge.
	Asker *Asker
	// Sessions holds the sessions people open from VelaUX.
	Sessions *Sessions
	// As and Allowed stand in for acting as the person and asking the hub, in tests.
	As      func(user string, groups []string) (client.Client, error)
	Allowed func(verb, resource, name string) bool
}

var _ datastore.DataStore = &Store{}

// annotationGroupRoles are the VelaUX roles members hold through their identity provider's groups, as JSON lists by
// username, on a Tenant. VelaUX sets them at each sign-in.
const annotationGroupRoles = "velaux.oam.dev/group-roles"

var tables = map[string]bool{
	(&model.Project{}).TableName():     true,
	(&model.Env{}).TableName():         true,
	(&model.Target{}).TableName():      true,
	(&model.ProjectUser{}).TableName(): true,
}

// Kept reports whether the table is held on Tenants and Projects.
func Kept(table string) bool { return tables[table] }

// Add implements datastore.DataStore.
func (s *Store) Add(ctx context.Context, e datastore.Entity) error {
	if e == nil {
		return datastore.ErrNilEntity
	}
	if !Kept(e.TableName()) {
		return s.DataStore.Add(ctx, e)
	}
	if e.PrimaryKey() == "" {
		return datastore.ErrPrimaryEmpty
	}
	if found, err := s.find(ctx, e); err != nil {
		return err
	} else if found != nil {
		return datastore.ErrRecordExist
	}
	return s.write(ctx, e)
}

// BatchAdd implements datastore.DataStore.
func (s *Store) BatchAdd(ctx context.Context, es []datastore.Entity) error {
	var rest []datastore.Entity
	for _, e := range es {
		if e != nil && Kept(e.TableName()) {
			if err := s.Add(ctx, e); err != nil {
				return err
			}
			continue
		}
		rest = append(rest, e)
	}
	if len(rest) == 0 {
		return nil
	}
	return s.DataStore.BatchAdd(ctx, rest)
}

// Put implements datastore.DataStore.
func (s *Store) Put(ctx context.Context, e datastore.Entity) error {
	if e == nil {
		return datastore.ErrNilEntity
	}
	if !Kept(e.TableName()) {
		return s.DataStore.Put(ctx, e)
	}
	if found, err := s.find(ctx, e); err != nil {
		return err
	} else if found == nil {
		return datastore.ErrRecordNotExist
	}
	return s.write(ctx, e)
}

// Delete implements datastore.DataStore.
func (s *Store) Delete(ctx context.Context, e datastore.Entity) error {
	if e == nil {
		return datastore.ErrNilEntity
	}
	if !Kept(e.TableName()) {
		return s.DataStore.Delete(ctx, e)
	}
	if found, err := s.find(ctx, e); err != nil {
		return err
	} else if found == nil {
		return datastore.ErrRecordNotExist
	}
	return s.remove(ctx, e)
}

// Get implements datastore.DataStore.
func (s *Store) Get(ctx context.Context, e datastore.Entity) error {
	if e == nil {
		return datastore.ErrNilEntity
	}
	if !Kept(e.TableName()) {
		return s.DataStore.Get(ctx, e)
	}
	if e.PrimaryKey() == "" {
		return datastore.ErrPrimaryEmpty
	}
	found, err := s.find(ctx, e)
	if err != nil {
		return err
	}
	if found == nil {
		return datastore.ErrRecordNotExist
	}
	return copyInto(found, e)
}

// IsExist implements datastore.DataStore.
func (s *Store) IsExist(ctx context.Context, e datastore.Entity) (bool, error) {
	if e == nil {
		return false, datastore.ErrNilEntity
	}
	if !Kept(e.TableName()) {
		return s.DataStore.IsExist(ctx, e)
	}
	found, err := s.find(ctx, e)
	return found != nil, err
}

// List implements datastore.DataStore.
func (s *Store) List(ctx context.Context, q datastore.Entity, op *datastore.ListOptions) ([]datastore.Entity, error) {
	if q == nil {
		return nil, datastore.ErrNilEntity
	}
	if !Kept(q.TableName()) {
		return s.DataStore.List(ctx, q, op)
	}
	all, err := s.records(ctx, q.TableName())
	if err != nil {
		return nil, err
	}
	var filter *datastore.FilterOptions
	if op != nil {
		filter = &op.FilterOptions
	}
	items := matching(all, q, filter)
	if op != nil && len(op.SortBy) > 0 {
		sortBy(items, op.SortBy)
	}
	if op != nil && op.PageSize > 0 && op.Page > 0 {
		skip := op.PageSize * (op.Page - 1)
		if skip >= len(items) {
			return []datastore.Entity{}, nil
		}
		items = items[skip:]
		if op.PageSize < len(items) {
			items = items[:op.PageSize]
		}
	}
	out := make([]datastore.Entity, 0, len(items))
	for _, it := range items {
		e, err := datastore.NewEntity(q)
		if err != nil {
			return nil, err
		}
		if err := copyInto(it, e); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, nil
}

// Count implements datastore.DataStore.
func (s *Store) Count(ctx context.Context, q datastore.Entity, op *datastore.FilterOptions) (int64, error) {
	if q == nil {
		return 0, datastore.ErrNilEntity
	}
	if !Kept(q.TableName()) {
		return s.DataStore.Count(ctx, q, op)
	}
	all, err := s.records(ctx, q.TableName())
	if err != nil {
		return 0, err
	}
	return int64(len(matching(all, q, op))), nil
}

// find reads one record whatever tenant ctx is scoped to: the scope narrows lists, never a lookup.
func (s *Store) find(ctx context.Context, e datastore.Entity) (datastore.Entity, error) {
	all, err := s.records(context.WithValue(ctx, tenantKey{}, ""), e.TableName())
	if err != nil {
		return nil, err
	}
	for _, r := range all {
		if r.PrimaryKey() == e.PrimaryKey() {
			return r, nil
		}
	}
	return nil, nil
}

// hub is what the records are read from: every Tenant, and every Project by name.
type hub struct {
	tenants  []v1alpha1.Tenant
	projects []v1alpha1.Project
	by       map[string]*v1alpha1.Tenant
	parentOf map[string]bool
	// bare counts the envs claiming each name, for envName.
	bare map[string]int
}

func (s *Store) read(ctx context.Context) (*hub, error) {
	var ts v1alpha1.TenantList
	if err := s.Client.List(ctx, &ts); err != nil {
		return nil, datastore.NewDBError(err)
	}
	var ps v1alpha1.ProjectList
	if err := s.Client.List(ctx, &ps); err != nil {
		return nil, datastore.NewDBError(err)
	}
	h := &hub{tenants: ts.Items, projects: ps.Items, by: map[string]*v1alpha1.Tenant{}, parentOf: map[string]bool{}}
	for i := range h.tenants {
		h.by[h.tenants[i].Name] = &h.tenants[i]
		if p := h.tenants[i].Spec.Parent; p != "" {
			h.parentOf[p] = true
		}
	}
	return h, nil
}

// envs are the Projects that are VelaUX envs: every Project of a Tenant that is not refused its namespace.
func (h *hub) envs() []*v1alpha1.Project {
	var out []*v1alpha1.Project
	for i := range h.projects {
		p := &h.projects[i]
		if h.by[kvtenancy.ProjectTenant(p)] != nil && p.Status.Phase != v1alpha1.NamespaceConflict {
			out = append(out, p)
		}
	}
	return out
}

// synced are the envs and targets VelaUX's sync made from Applications it found, kept in its own datastore so that
// showing an Application adopts nothing. An env gives way to the Project that comes to hold its namespace.
func (s *Store) synced(ctx context.Context, h *hub, table string) ([]datastore.Entity, error) {
	var q datastore.Entity = &model.Env{}
	if table == (&model.Target{}).TableName() {
		q = &model.Target{}
	}
	all, err := s.DataStore.List(ctx, q, nil)
	if err != nil {
		return nil, err
	}
	held, names := map[string]bool{}, map[string]bool{}
	for _, p := range h.envs() {
		held[kvtenancy.ProjectNamespace(p)] = true
		names[h.envName(p)] = true
	}
	var out []datastore.Entity
	for _, x := range all {
		project := ""
		switch r := x.(type) {
		case *model.Env:
			if held[r.Namespace] || names[r.Name] {
				continue
			}
			project = r.Project
		case *model.Target:
			project = r.Project
		}
		t := h.by[project]
		if !isSynced(x) || t == nil {
			continue
		}
		if tg, ok := x.(*model.Target); ok {
			if _, own := namedTargets(t)[tg.Name]; own {
				continue
			}
		}
		out = append(out, x)
	}
	return out, nil
}

// isSynced reports whether e is an env or target VelaUX's sync made.
func isSynced(e datastore.Entity) bool {
	switch r := e.(type) {
	case *model.Env:
		return r.Description == model.AutoGenDesc
	case *model.Target:
		return strings.HasPrefix(r.Name, model.AutoGenTargetNamePrefix)
	}
	return false
}

// keepSynced writes a synced record to VelaUX's own datastore.
func (s *Store) keepSynced(ctx context.Context, e datastore.Entity) error {
	exists, err := s.DataStore.IsExist(ctx, e)
	if err != nil {
		return err
	}
	if exists {
		return s.DataStore.Put(ctx, e)
	}
	return s.DataStore.Add(ctx, e)
}

func (s *Store) records(ctx context.Context, table string) ([]datastore.Entity, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	var out []datastore.Entity
	switch table {
	case (&model.Project{}).TableName():
		for i := range h.tenants {
			if t := &h.tenants[i]; h.shownAsProject(t) && h.inScope(ctx, t.Name) {
				out = append(out, projectOf(t))
			}
		}
	case (&model.Env{}).TableName():
		for _, p := range h.envs() {
			if h.inScope(ctx, kvtenancy.ProjectTenant(p)) {
				out = append(out, envOf(p, h.envName(p)))
			}
		}
		more, err := s.synced(ctx, h, table)
		if err != nil {
			return nil, err
		}
		for _, e := range more {
			if h.inScope(ctx, e.(*model.Env).Project) {
				out = append(out, e)
			}
		}
	case (&model.Target{}).TableName():
		for i := range h.tenants {
			if !h.inScope(ctx, h.tenants[i].Name) {
				continue
			}
			for _, t := range targetsOf(&h.tenants[i]) {
				out = append(out, t)
			}
		}
		more, err := s.synced(ctx, h, table)
		if err != nil {
			return nil, err
		}
		for _, e := range more {
			if h.inScope(ctx, e.(*model.Target).Project) {
				out = append(out, e)
			}
		}
	case (&model.ProjectUser{}).TableName():
		for i := range h.tenants {
			if !h.inScope(ctx, h.tenants[i].Name) {
				continue
			}
			for _, u := range membersOf(&h.tenants[i], h.admins(h.tenants[i].Name)) {
				out = append(out, u)
			}
		}
	}
	return out, nil
}

// home is the namespace of a Tenant's VelaUX project, which holds its Configs and pipelines: the one holding the
// Tenant's shared objects, or until the Tenant controller has settled it, the one it asks for.
func home(t *v1alpha1.Tenant) string {
	if t.Status.Namespace == "" && t.Spec.Namespace != "" {
		return t.Spec.Namespace
	}
	return kvtenancy.SharedNamespace(t)
}

// ProjectNamespace is the namespace of a new VelaUX project given none: its Tenant's.
func (s *Store) ProjectNamespace(project string) string { return kvtenancy.TenantNamespace(project) }

func stamp(b *model.BaseModel, m metav1.ObjectMeta) {
	b.CreateTime = m.CreationTimestamp.Time
	b.UpdateTime = m.CreationTimestamp.Time
}

func projectOf(t *v1alpha1.Tenant) *model.Project {
	p := &model.Project{Name: t.Name, Alias: t.Annotations[kvtenancy.AnnotationAlias], Owner: t.Annotations[kvtenancy.AnnotationVelaUXOwner],
		Description: t.Annotations[kvtenancy.AnnotationDescription], Namespace: home(t)}
	stamp(&p.BaseModel, t.ObjectMeta)
	return p
}

// envName is p's env name, unique across the hub as VelaUX keys envs: the name VelaUX gave it, else the Project's
// name, else, where another env holds that name or Projects of several Tenants share it, its hub namespace.
func (h *hub) envName(p *v1alpha1.Project) string {
	if n := p.Annotations[kvtenancy.AnnotationVelaUXEnv]; n != "" {
		return n
	}
	if h.bare == nil {
		h.bare = map[string]int{}
		for _, e := range h.envs() {
			if n := e.Annotations[kvtenancy.AnnotationVelaUXEnv]; n != "" {
				h.bare[n] += 2
			} else {
				h.bare[e.Name]++
			}
		}
	}
	if h.bare[p.Name] > 1 {
		return kvtenancy.ProjectNamespace(p)
	}
	return p.Name
}

func envOf(p *v1alpha1.Project, name string) *model.Env {
	e := &model.Env{Name: name, Alias: p.Annotations[kvtenancy.AnnotationAlias], Description: p.Annotations[kvtenancy.AnnotationDescription],
		Project: kvtenancy.ProjectTenant(p), Namespace: kvtenancy.ProjectNamespace(p)}
	_ = json.Unmarshal([]byte(p.Annotations[kvtenancy.AnnotationVelaUXEnvTargets]), &e.Targets)
	stamp(&e.BaseModel, p.ObjectMeta)
	return e
}

func namedTargets(t *v1alpha1.Tenant) map[string]kvtenancy.VelaUXTargetInfo {
	out := map[string]kvtenancy.VelaUXTargetInfo{}
	_ = json.Unmarshal([]byte(t.Annotations[kvtenancy.AnnotationVelaUXTargets]), &out)
	return out
}

func targetsOf(t *v1alpha1.Tenant) []*model.Target {
	var out []*model.Target
	for name, info := range namedTargets(t) {
		tg := &model.Target{Name: name, Alias: info.Alias, Description: info.Description, Project: t.Name,
			Cluster: &model.ClusterTarget{ClusterName: info.Cluster, Namespace: info.Namespace}, Variable: info.Variable}
		stamp(&tg.BaseModel, t.ObjectMeta)
		out = append(out, tg)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

func rolesByUser(t *v1alpha1.Tenant, annotation string) map[string][]string {
	out := map[string][]string{}
	_ = json.Unmarshal([]byte(t.Annotations[annotation]), &out)
	return out
}

// velauxRole is the VelaUX role a project role is.
func velauxRole(r v1alpha1.ProjectRole) string {
	for name, role := range kvtenancy.VelaUXRoles {
		if role == r {
			return name
		}
	}
	return ""
}

func membersOf(t *v1alpha1.Tenant, admins map[string]bool) []*model.ProjectUser {
	roles := map[string][]string{}
	for _, m := range t.Spec.Members {
		if m.Subject.Kind != rbacv1.UserKind {
			continue
		}
		if r := velauxRole(m.Role); r != "" {
			roles[m.Subject.Name] = append(roles[m.Subject.Name], r)
		} else if _, ok := roles[m.Subject.Name]; !ok && len(m.Assume) > 0 {
			roles[m.Subject.Name] = nil
		}
	}
	for u, rs := range rolesByUser(t, kvtenancy.AnnotationVelaUXMemberRoles) {
		roles[u] = append(roles[u], rs...)
	}
	groups := rolesByUser(t, annotationGroupRoles)
	for u := range groups {
		if _, ok := roles[u]; !ok {
			roles[u] = nil
		}
	}
	for u, standing := range admins {
		if rs, ok := roles[u]; standing && !contains(rs, roleProjectAdmin) {
			roles[u] = append(rs, roleProjectAdmin)
		} else if !ok {
			roles[u] = nil
		}
	}
	var out []*model.ProjectUser
	for u, rs := range roles {
		sort.Strings(rs)
		pu := &model.ProjectUser{Username: u, ProjectName: t.Name, UserRoles: rs, GroupRoles: groups[u]}
		stamp(&pu.BaseModel, t.ObjectMeta)
		out = append(out, pu)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Username < out[j].Username })
	return out
}

func copyInto(from, to datastore.Entity) error {
	b, err := json.Marshal(from)
	if err != nil {
		return datastore.NewDBError(err)
	}
	if err := json.Unmarshal(b, to); err != nil {
		return datastore.NewDBError(err)
	}
	return nil
}

// matching keeps the records whose index holds every indexed field of q, and every filter, as the kubeapi driver
// reads them: fields and In and IsNotExist on the index, fuzzy queries on the record's JSON.
func matching(all []datastore.Entity, q datastore.Entity, op *datastore.FilterOptions) []datastore.Entity {
	var out []datastore.Entity
next:
	for _, e := range all {
		idx := e.Index()
		for k, v := range q.Index() {
			if fmt.Sprint(idx[k]) != fmt.Sprint(v) {
				continue next
			}
		}
		if op != nil {
			for _, in := range op.In {
				v, ok := idx[in.Key]
				if !ok || !contains(in.Values, fmt.Sprint(v)) {
					continue next
				}
			}
			for _, ne := range op.IsNotExist {
				if v, ok := idx[ne.Key]; ok && fmt.Sprint(v) != "" {
					continue next
				}
			}
			if len(op.Queries) > 0 {
				b, _ := json.Marshal(e)
				for _, fq := range op.Queries {
					r := gjson.GetBytes(b, fq.Key)
					if r.Type != gjson.String || !strings.Contains(r.Str, fq.Query) {
						continue next
					}
				}
			}
		}
		out = append(out, e)
	}
	return out
}

func contains(vs []string, v string) bool {
	for _, x := range vs {
		if x == v {
			return true
		}
	}
	return false
}

func sortBy(items []datastore.Entity, by []datastore.SortOption) {
	docs := make([][]byte, len(items))
	for i, e := range items {
		docs[i], _ = json.Marshal(e)
	}
	idx := make([]int, len(items))
	for i := range idx {
		idx[i] = i
	}
	sort.SliceStable(idx, func(a, b int) bool {
		for _, o := range by {
			x, y := gjson.GetBytes(docs[idx[a]], o.Key), gjson.GetBytes(docs[idx[b]], o.Key)
			c := strings.Compare(x.String(), y.String())
			if x.Type == gjson.Number && y.Type == gjson.Number {
				c = compareFloat(x.Num, y.Num)
			}
			if c != 0 {
				return (c < 0) == (o.Order != datastore.SortOrderDescending)
			}
		}
		return false
	})
	sorted := make([]datastore.Entity, len(items))
	for i, j := range idx {
		sorted[i] = items[j]
	}
	copy(items, sorted)
}

func compareFloat(a, b float64) int {
	switch {
	case a < b:
		return -1
	case a > b:
		return 1
	}
	return 0
}

// edit changes a Tenant or Project and writes it, again on a conflict.
func (s *Store) edit(ctx context.Context, obj client.Object, key client.ObjectKey, change func() error, project ...func(*v1alpha1.Project)) error {
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := s.Client.Get(ctx, key, obj); err != nil {
			return err
		}
		if err := change(); err != nil {
			return err
		}
		if p, ok := obj.(*v1alpha1.Project); ok {
			for _, f := range project {
				f(p)
			}
		}
		return s.Client.Update(ctx, obj)
	})
	switch {
	case err == nil:
		return nil
	case apierrors.IsNotFound(err):
		return datastore.ErrRecordNotExist
	}
	return datastore.NewDBError(err)
}

func setOrDrop(m map[string]string, k, v string) {
	if v == "" {
		delete(m, k)
		return
	}
	m[k] = v
}

func setJSON(m map[string]string, k string, v interface{}, empty bool) {
	if empty {
		delete(m, k)
		return
	}
	b, _ := json.Marshal(v)
	m[k] = string(b)
}

func annotations(o metav1.Object) map[string]string {
	if o.GetAnnotations() == nil {
		o.SetAnnotations(map[string]string{})
	}
	return o.GetAnnotations()
}

func (s *Store) write(ctx context.Context, e datastore.Entity) error {
	switch r := e.(type) {
	case *model.Project:
		return s.writeProject(ctx, r)
	case *model.Env:
		return s.writeEnv(ctx, r)
	case *model.Target:
		return s.writeTarget(ctx, r)
	case *model.ProjectUser:
		return s.writeMember(ctx, r)
	}
	return datastore.ErrEntityInvalid
}

func (s *Store) remove(ctx context.Context, e datastore.Entity) error {
	switch r := e.(type) {
	case *model.Project:
		return s.removeProject(ctx, r)
	case *model.Env:
		return s.removeEnv(ctx, r)
	case *model.Target:
		return s.removeTarget(ctx, r)
	case *model.ProjectUser:
		return s.removeMember(ctx, r)
	}
	return datastore.ErrEntityInvalid
}

// writeProject writes a VelaUX project as a Tenant. A namespace chosen for it holds the Tenant's shared objects and
// is its one Project's as well, so Applications can live there; otherwise the project uses its Tenant's namespace.
func (s *Store) writeProject(ctx context.Context, p *model.Project) error {
	ns := p.Namespace
	if ns == s.ProjectNamespace(p.Name) {
		ns = ""
	}
	t := &v1alpha1.Tenant{}
	err := s.Client.Get(ctx, client.ObjectKey{Name: p.Name}, t)
	if apierrors.IsNotFound(err) {
		t = &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: p.Name, Annotations: map[string]string{}},
			Spec: v1alpha1.TenantSpec{Namespace: ns}}
		setProjectAnnotations(t, p)
		if err := s.Client.Create(ctx, t); err != nil {
			return datastore.NewDBError(err)
		}
		if ns == "" {
			return nil
		}
		if err := ensureTenantNamespace(ctx, s.Client, p.Name); err != nil {
			return datastore.NewDBError(err)
		}
		hp := kvtenancy.AdoptingProject(ns, p.Name)
		if err := s.Client.Create(ctx, hp); err != nil && !apierrors.IsAlreadyExists(err) {
			return datastore.NewDBError(err)
		}
		return nil
	}
	if err != nil {
		return datastore.NewDBError(err)
	}
	return s.edit(ctx, t, client.ObjectKey{Name: p.Name}, func() error {
		setProjectAnnotations(t, p)
		return nil
	})
}

func setProjectAnnotations(t *v1alpha1.Tenant, p *model.Project) {
	a := annotations(t)
	setOrDrop(a, kvtenancy.AnnotationAlias, p.Alias)
	setOrDrop(a, kvtenancy.AnnotationDescription, p.Description)
	setOrDrop(a, kvtenancy.AnnotationVelaUXOwner, p.Owner)
}

// removeProject deletes the Tenant and its home Project. VelaUX deletes a project's envs first; their namespaces stay.
func (s *Store) removeProject(ctx context.Context, p *model.Project) error {
	t := &v1alpha1.Tenant{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: p.Name}, t); apierrors.IsNotFound(err) {
		return nil
	} else if err != nil {
		return datastore.NewDBError(err)
	}
	var pl v1alpha1.ProjectList
	if err := s.Client.List(ctx, &pl, client.InNamespace(kvtenancy.TenantNamespace(t.Name))); err != nil {
		return datastore.NewDBError(err)
	}
	for i := range pl.Items {
		if kvtenancy.ProjectNamespace(&pl.Items[i]) != home(t) {
			continue
		}
		if err := s.Client.Delete(ctx, &pl.Items[i]); client.IgnoreNotFound(err) != nil {
			return datastore.NewDBError(err)
		}
	}
	if err := s.Client.Delete(ctx, t); client.IgnoreNotFound(err) != nil {
		return datastore.NewDBError(err)
	}
	return nil
}

// envProject is the Project an env is, by env name.
func (s *Store) envProject(ctx context.Context, name string) (*v1alpha1.Project, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range h.envs() {
		if h.envName(p) == name {
			return p, nil
		}
	}
	return nil, datastore.ErrRecordNotExist
}

// pins are the Project's targets for an env's named targets, from its Tenant.
func (s *Store) pins(ctx context.Context, e *model.Env) ([]v1alpha1.DestinationSelector, error) {
	t := &v1alpha1.Tenant{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: e.Project}, t); err != nil {
		return nil, datastore.NewDBError(err)
	}
	named := namedTargets(t)
	var out []v1alpha1.DestinationSelector
	for _, n := range e.Targets {
		info, ok := named[n]
		if !ok {
			tg := &model.Target{Name: n}
			if s.DataStore.Get(ctx, tg) != nil || !isSynced(tg) || tg.Project != e.Project || tg.Cluster == nil {
				continue
			}
			info = kvtenancy.VelaUXTargetInfo{Cluster: tg.Cluster.ClusterName, Namespace: tg.Cluster.Namespace}
		}
		if pin, ok := kvtenancy.VelaUXPin(info, e.Namespace); ok {
			out = append(out, pin)
		}
	}
	return out, nil
}

// writeEnv writes a VelaUX env as a Project of its project's Tenant, adopting the namespace VelaUX has made.
func (s *Store) writeEnv(ctx context.Context, e *model.Env) error {
	pins, err := s.pins(ctx, e)
	if err != nil {
		return err
	}
	set := func(p *v1alpha1.Project) {
		a := annotations(p)
		a[kvtenancy.AnnotationVelaUXEnv] = e.Name
		setOrDrop(a, kvtenancy.AnnotationAlias, e.Alias)
		setOrDrop(a, kvtenancy.AnnotationDescription, e.Description)
		setJSON(a, kvtenancy.AnnotationVelaUXEnvTargets, e.Targets, len(e.Targets) == 0)
		p.Spec.AllowedDestinations = pins
	}
	existing, err := s.envProject(ctx, e.Name)
	if errors.Is(err, datastore.ErrRecordNotExist) {
		if isSynced(e) {
			return s.keepSynced(ctx, e)
		}
		h, err := s.read(ctx)
		if err != nil {
			return err
		}
		for _, hp := range h.envs() {
			if kvtenancy.ProjectNamespace(hp) != e.Namespace {
				continue
			}
			if kvtenancy.ProjectTenant(hp) != e.Project {
				return datastore.ErrRecordExist
			}
			// An env made in its project's own namespace is the Project already there.
			return s.edit(ctx, &v1alpha1.Project{}, client.ObjectKeyFromObject(hp), func() error { return nil }, set)
		}
		p := kvtenancy.AdoptingProject(e.Namespace, e.Project)
		set(p)
		if err := s.Client.Create(ctx, p); err != nil {
			return datastore.NewDBError(err)
		}
		return nil
	}
	if err != nil {
		return err
	}
	return s.edit(ctx, &v1alpha1.Project{}, client.ObjectKeyFromObject(existing), func() error { return nil }, set)
}

// removeEnv deletes the env's Project, whose namespace stays, or what the sync kept of it.
func (s *Store) removeEnv(ctx context.Context, e *model.Env) error {
	p, err := s.envProject(ctx, e.Name)
	if errors.Is(err, datastore.ErrRecordNotExist) {
		return s.DataStore.Delete(ctx, e)
	}
	if err != nil {
		return err
	}
	if err := s.Client.Delete(ctx, p); client.IgnoreNotFound(err) != nil {
		return datastore.NewDBError(err)
	}
	return nil
}

// writeTarget keeps a named target on its project's Tenant, and pins every env naming it again.
func (s *Store) writeTarget(ctx context.Context, tg *model.Target) error {
	t := &v1alpha1.Tenant{}
	if isSynced(tg) {
		if err := s.Client.Get(ctx, client.ObjectKey{Name: tg.Project}, t); err != nil {
			return datastore.NewDBError(err)
		}
		if _, own := namedTargets(t)[tg.Name]; !own {
			return s.keepSynced(ctx, tg)
		}
	}
	if err := s.edit(ctx, t, client.ObjectKey{Name: tg.Project}, func() error {
		named := namedTargets(t)
		info := kvtenancy.VelaUXTargetInfo{Alias: tg.Alias, Description: tg.Description, Variable: tg.Variable}
		if tg.Cluster != nil {
			info.Cluster, info.Namespace = tg.Cluster.ClusterName, tg.Cluster.Namespace
		}
		named[tg.Name] = info
		setJSON(annotations(t), kvtenancy.AnnotationVelaUXTargets, named, false)
		return nil
	}); err != nil {
		return err
	}
	return s.repin(ctx, tg.Project, tg.Name)
}

func (s *Store) removeTarget(ctx context.Context, tg *model.Target) error {
	found, err := s.find(ctx, tg)
	if err != nil {
		return err
	}
	project := found.(*model.Target).Project
	t := &v1alpha1.Tenant{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: project}, t); err != nil {
		return datastore.NewDBError(err)
	}
	if _, own := namedTargets(t)[tg.Name]; !own {
		return s.DataStore.Delete(ctx, tg)
	}
	if err := s.edit(ctx, t, client.ObjectKey{Name: project}, func() error {
		named := namedTargets(t)
		delete(named, tg.Name)
		setJSON(annotations(t), kvtenancy.AnnotationVelaUXTargets, named, len(named) == 0)
		return nil
	}); err != nil {
		return err
	}
	return s.repin(ctx, project, tg.Name)
}

// repin writes the pins of every env of the project naming target again.
func (s *Store) repin(ctx context.Context, project, target string) error {
	envs, err := s.records(ctx, (&model.Env{}).TableName())
	if err != nil {
		return err
	}
	for _, x := range envs {
		e := x.(*model.Env)
		if e.Project == project && contains(e.Targets, target) {
			if err := s.writeEnv(ctx, e); err != nil {
				return err
			}
		}
	}
	return nil
}

// roleProjectAdmin is VelaUX's role for what a Tenant's admins hold in each of its projects.
const roleProjectAdmin = "project-admin"

// admins are the users who are admins of tenant or of one above it: true where they hold the role, false where
// they take it for a session.
func (h *hub) admins(tenant string) map[string]bool {
	out := map[string]bool{}
	for _, n := range chain(h.by, tenant) {
		for _, a := range h.by[n].Spec.Admins {
			if a.Subject.Kind == rbacv1.UserKind {
				out[a.Subject.Name] = out[a.Subject.Name] || !a.Assume
			}
		}
	}
	return out
}

// writeMember sets a user's roles on the project's Tenant: built-in roles as members, others for VelaUX alone.
func (s *Store) writeMember(ctx context.Context, u *model.ProjectUser) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	// A Tenant admin's role comes with being one; written back with their record, it is not a membership.
	roles := u.UserRoles
	if own := h.by[u.ProjectName]; own != nil && h.admins(own.Name)[u.Username] {
		member := slices.ContainsFunc(membersOf(own, nil), func(m *model.ProjectUser) bool {
			return m.Username == u.Username && contains(m.UserRoles, roleProjectAdmin)
		})
		if !member {
			roles = slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return r == roleProjectAdmin })
		}
	}
	t := &v1alpha1.Tenant{}
	return s.edit(ctx, t, client.ObjectKey{Name: u.ProjectName}, func() error {
		setMember(t, u.Username, roles, u.GroupRoles)
		return nil
	})
}

func (s *Store) removeMember(ctx context.Context, u *model.ProjectUser) error {
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	t := &v1alpha1.Tenant{}
	if own := h.by[u.ProjectName]; own != nil {
		if _, admin := h.admins(own.Name)[u.Username]; admin && !slices.ContainsFunc(membersOf(own, nil), func(m *model.ProjectUser) bool { return m.Username == u.Username }) {
			return datastore.NewDBError(fmt.Errorf("%s is an admin of the Tenant: remove them in Tenant settings", u.Username))
		}
	}
	return s.edit(ctx, t, client.ObjectKey{Name: u.ProjectName}, func() error {
		setMember(t, u.Username, nil, nil)
		return nil
	})
}

func setMember(t *v1alpha1.Tenant, user string, roles, groupRoles []string) {
	var members []v1alpha1.Member
	for _, m := range t.Spec.Members {
		if m.Subject.Kind == rbacv1.UserKind && m.Subject.Name == user && velauxRole(m.Role) != "" {
			if len(m.Assume) > 0 {
				members = append(members, v1alpha1.Member{Subject: m.Subject, Assume: m.Assume})
			}
			continue
		}
		members = append(members, m)
	}
	var custom []string
	for _, r := range roles {
		role, ok := kvtenancy.VelaUXRoles[r]
		if !ok {
			custom = append(custom, r)
			continue
		}
		members = append(members, v1alpha1.Member{Role: role, Subject: rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: user}})
	}
	t.Spec.Members = members
	setUserRoles(t, kvtenancy.AnnotationVelaUXMemberRoles, user, custom)
	setUserRoles(t, annotationGroupRoles, user, groupRoles)
}

func setUserRoles(t *v1alpha1.Tenant, annotation, user string, roles []string) {
	all := rolesByUser(t, annotation)
	if len(roles) == 0 {
		delete(all, user)
	} else {
		all[user] = roles
	}
	setJSON(annotations(t), annotation, all, len(all) == 0)
}
