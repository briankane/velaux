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
	"sort"
	"strings"

	"github.com/tidwall/gjson"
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
// username, on a Project. VelaUX sets them at each sign-in.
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
	switch r := e.(type) {
	case *model.Env:
		if !isSynced(r) {
			return s.addEnv(ctx, r)
		}
	case *model.Target:
		if !isSynced(r) {
			return s.addTarget(ctx, r)
		}
	}
	if found, err := s.find(ctx, e); err != nil {
		return err
	} else if found != nil {
		return datastore.ErrRecordExist
	}
	if r, ok := e.(*model.Project); ok {
		return s.addProject(ctx, r)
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

// hub is what the records are read from: every Tenant and every Project.
type hub struct {
	tenants  []v1alpha1.Tenant
	projects []v1alpha1.Project
	by       map[string]*v1alpha1.Tenant
	// names are what VelaUX calls each Project, by its namespace and name.
	names map[string]string

	envsC []*env
	tgsC  []*target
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
	h := &hub{tenants: ts.Items, by: map[string]*v1alpha1.Tenant{}, names: map[string]string{}}
	for i := range h.tenants {
		h.by[h.tenants[i].Name] = &h.tenants[i]
	}
	for _, p := range ps.Items {
		// One refused its namespace holds nothing to show.
		if h.by[kvtenancy.ProjectTenant(&p)] != nil && p.Status.Phase != v1alpha1.NamespaceConflict {
			h.projects = append(h.projects, p)
		}
	}
	h.nameProjects()
	return h, nil
}

// synced are the envs and targets VelaUX's sync made from Applications it found, kept in its own datastore so that
// showing an Application adopts nothing. An env gives way to the project that comes to hold its namespace.
func (s *Store) synced(ctx context.Context, h *hub, table string) ([]datastore.Entity, error) {
	var q datastore.Entity = &model.Env{}
	if table == (&model.Target{}).TableName() {
		q = &model.Target{}
	}
	all, err := s.DataStore.List(ctx, q, nil)
	if err != nil {
		return nil, err
	}
	held, names, targets := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, e := range h.envs() {
		held[e.namespace()] = true
		names[e.name] = true
	}
	for _, t := range h.targets() {
		targets[t.name] = true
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
			if targets[r.Name] {
				continue
			}
			project = r.Project
		}
		if isSynced(x) && h.project(project) != nil {
			out = append(out, x)
		}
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
		for i := range h.projects {
			if h.inScope(ctx, &h.projects[i]) {
				out = append(out, h.projectOf(&h.projects[i]))
			}
		}
	case (&model.Env{}).TableName():
		for _, e := range h.envs() {
			if h.inScope(ctx, e.p) {
				out = append(out, h.envOf(e))
			}
		}
	case (&model.Target{}).TableName():
		for _, t := range h.targets() {
			if h.inScope(ctx, t.p) {
				out = append(out, h.targetOf(t))
			}
		}
	case (&model.ProjectUser{}).TableName():
		who, err := s.hubNames(ctx)
		if err != nil {
			return nil, err
		}
		for i := range h.projects {
			if h.inScope(ctx, &h.projects[i]) {
				for _, u := range who.members(h.membersOf(&h.projects[i])) {
					out = append(out, u)
				}
			}
		}
		return out, nil
	}
	if table == (&model.Project{}).TableName() {
		return out, nil
	}
	more, err := s.synced(ctx, h, table)
	if err != nil {
		return nil, err
	}
	for _, e := range more {
		project := ""
		switch r := e.(type) {
		case *model.Env:
			project = r.Project
		case *model.Target:
			project = r.Project
		}
		if h.inScope(ctx, h.project(project)) {
			out = append(out, e)
		}
	}
	return out, nil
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
func (s *Store) edit(ctx context.Context, obj client.Object, key client.ObjectKey, change func() error) error {
	err := retry.RetryOnConflict(retry.DefaultRetry, func() error {
		if err := s.Client.Get(ctx, key, obj); err != nil {
			return err
		}
		if err := change(); err != nil {
			return err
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
