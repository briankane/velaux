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
	"encoding/json"
	"fmt"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
)

// MigrationRecord is the ConfigMap, in VelaUX's namespace, saying the migration ran and what it could not map. While
// it exists the datastore's project, env, target and member tables are only read by the migration, never again.
const MigrationRecord = "velaux-tenancy-migration"

// Migration is what the one-time migration did.
type Migration struct {
	Time     time.Time `json:"time"`
	Tenants  []string  `json:"tenants,omitempty"`
	Projects []string  `json:"projects,omitempty"`
	Report   []string  `json:"report,omitempty"`
}

// Migrate writes the datastore's projects, envs, targets and members as Tenants and Projects once, adopting the
// namespaces in place, and records it in namespace. Envs and targets VelaUX's sync made from Applications it found
// are left to vela access migrate, which reads those namespaces themselves, and reported. A Tenant or Project already on the hub is left as it is and
// reported. Run again, it returns the record.
func Migrate(ctx context.Context, ds datastore.DataStore, c client.Client, namespace string) (*Migration, error) {
	if m, err := ReadMigration(ctx, c, namespace); err != nil || m != nil {
		return m, err
	}
	d, err := velauxData(ctx, ds)
	if err != nil {
		return nil, err
	}
	if d.Labels, err = namespaceLabels(ctx, c); err != nil {
		return nil, err
	}
	plan := kvtenancy.FromVelaUX(d)
	if err := namesFree(ctx, c, plan.Projects); err != nil {
		return nil, err
	}
	m := &Migration{Time: time.Now().UTC(), Report: append(plan.Synced, plan.Report...)}
	for i := range plan.Tenants {
		t := plan.Tenants[i]
		if err := c.Create(ctx, &t); apierrors.IsAlreadyExists(err) {
			m.Report = append(m.Report, fmt.Sprintf("Tenant %s exists already and is left as it is. Its projects deploy to %s: a hub admin allows it what it is missing", t.Name, places(t.Spec.AllowedDestinations)))
			continue
		} else if err != nil {
			return nil, fmt.Errorf("create Tenant %s: %w", t.Name, err)
		}
		m.Tenants = append(m.Tenants, t.Name)
	}
	for i := range plan.Projects {
		p := plan.Projects[i]
		if err := ensureTenantNamespace(ctx, c, kvtenancy.ProjectTenant(&p)); err != nil {
			return nil, err
		}
		if err := c.Create(ctx, &p); apierrors.IsAlreadyExists(err) {
			m.Report = append(m.Report, fmt.Sprintf("Project %s exists already: left as it is", p.Name))
			continue
		} else if err != nil {
			return nil, fmt.Errorf("create Project %s: %w", p.Name, err)
		}
		m.Projects = append(m.Projects, p.Name)
	}
	b, _ := json.Marshal(m)
	rec := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: MigrationRecord, Namespace: namespace}, Data: map[string]string{"migration": string(b)}}
	if err := c.Create(ctx, rec); err != nil {
		return nil, fmt.Errorf("record the migration: %w", err)
	}
	return m, nil
}

// namesFree refuses to migrate over a Project another Tenant has under a name VelaUX uses: VelaUX's Applications know
// their project by that name, and would become the other's.
func namesFree(ctx context.Context, c client.Client, plan []v1alpha1.Project) error {
	h, err := (&Store{Client: c}).read(ctx)
	if err != nil {
		return err
	}
	for i := range plan {
		if at := h.project(plan[i].Name); at != nil && at.Namespace != plan[i].Namespace {
			return fmt.Errorf("Tenant %s has a project %s already, and so does VelaUX: rename one, or label VelaUX's namespace %s: %s if they are the same project",
				kvtenancy.ProjectTenant(at), at.Name, kvtenancy.LabelMigrateTenant, kvtenancy.ProjectTenant(at))
		}
	}
	return nil
}

// places are destinations as a person reads them.
func places(ds []v1alpha1.DestinationSelector) string {
	var out []string
	for _, d := range ds {
		out = append(out, strings.Join(d.Envs, ", ")+" on "+strings.Join(d.Clusters, ", "))
	}
	if len(out) == 0 {
		return "the hub alone"
	}
	return strings.Join(out, "; ")
}

// ensureTenantNamespace makes tenant's own namespace, where its Projects are written, if its controller has not yet.
func ensureTenantNamespace(ctx context.Context, c client.Client, tenant string) error {
	if tenant == kvtenancy.PlatformTenant() {
		return nil
	}
	if err := c.Create(ctx, kvtenancy.TenantNamespaceObject(tenant)); err != nil && !apierrors.IsAlreadyExists(err) {
		return fmt.Errorf("make the namespace of Tenant %s: %w", tenant, err)
	}
	return nil
}

// ReadMigration is the migration's record, or nil before it has run.
func ReadMigration(ctx context.Context, c client.Client, namespace string) (*Migration, error) {
	rec := &corev1.ConfigMap{}
	if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: MigrationRecord}, rec); apierrors.IsNotFound(err) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	m := &Migration{}
	if err := json.Unmarshal([]byte(rec.Data["migration"]), m); err != nil {
		return nil, fmt.Errorf("read the migration record: %w", err)
	}
	return m, nil
}

func velauxData(ctx context.Context, ds datastore.DataStore) (kvtenancy.VelaUXData, error) {
	d := kvtenancy.VelaUXData{PlatformRoles: map[string][]string{}, Roles: map[string]map[string][]string{}}
	list := func(q datastore.Entity) ([]datastore.Entity, error) {
		es, err := ds.List(ctx, q, nil)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", q.TableName(), err)
		}
		return es, nil
	}
	es, err := list(&model.Project{})
	if err != nil {
		return d, err
	}
	for _, e := range es {
		p := e.(*model.Project)
		d.Projects = append(d.Projects, kvtenancy.VelaUXProject{Name: p.Name, Alias: p.Alias, Description: p.Description, Owner: p.Owner, Namespace: p.Namespace})
	}
	if es, err = list(&model.Env{}); err != nil {
		return d, err
	}
	for _, e := range es {
		v := e.(*model.Env)
		d.Envs = append(d.Envs, kvtenancy.VelaUXEnv{Name: v.Name, Alias: v.Alias, Description: v.Description, Project: v.Project, Namespace: v.Namespace, Targets: v.Targets})
	}
	if es, err = list(&model.Target{}); err != nil {
		return d, err
	}
	for _, e := range es {
		t := e.(*model.Target)
		if t.Cluster == nil {
			continue
		}
		d.Targets = append(d.Targets, kvtenancy.VelaUXTarget{Name: t.Name, Alias: t.Alias, Description: t.Description, Project: t.Project,
			Cluster: t.Cluster.ClusterName, Namespace: t.Cluster.Namespace, Variable: t.Variable})
	}
	if es, err = list(&model.ProjectUser{}); err != nil {
		return d, err
	}
	for _, e := range es {
		u := e.(*model.ProjectUser)
		d.Members = append(d.Members, kvtenancy.VelaUXMember{Username: u.Username, Project: u.ProjectName, Roles: u.UserRoles})
	}
	if es, err = list(&model.User{}); err != nil {
		return d, err
	}
	for _, e := range es {
		if u := e.(*model.User); len(u.UserRoles) > 0 {
			d.PlatformRoles[u.Name] = u.UserRoles
		}
	}
	if es, err = list(&model.Role{}); err != nil {
		return d, err
	}
	for _, e := range es {
		r := e.(*model.Role)
		if r.Project == "" {
			continue
		}
		if d.Roles[r.Project] == nil {
			d.Roles[r.Project] = map[string][]string{}
		}
		d.Roles[r.Project][r.Name] = r.Permissions
	}
	return d, nil
}

// namespaceLabels are the hub namespaces' labels, which steer a project to its Tenant.
func namespaceLabels(ctx context.Context, c client.Client) (map[string]map[string]string, error) {
	var nl corev1.NamespaceList
	if err := c.List(ctx, &nl); err != nil {
		return nil, fmt.Errorf("read the namespaces: %w", err)
	}
	out := map[string]map[string]string{}
	for _, n := range nl.Items {
		out[n.Name] = n.Labels
	}
	return out, nil
}

// Ready reports whether VelaUX, on a hub that serves Tenants, keeps its records on them: once its datastore has
// been migrated, when migrate (--tenancy-migrate) asks it to migrate now, or once vela access migrate has written
// a Tenant besides the Platform. Otherwise why says what turns it on.
func Ready(ctx context.Context, c client.Client, namespace string, migrate bool) (bool, string, error) {
	if migrate {
		return true, "", nil
	}
	if m, err := ReadMigration(ctx, c, namespace); err != nil || m != nil {
		return m != nil, "", err
	}
	var tl v1alpha1.TenantList
	if err := c.List(ctx, &tl); err != nil {
		return false, "", err
	}
	for _, t := range tl.Items {
		if t.Name != kvtenancy.PlatformTenant() {
			return true, "", nil
		}
	}
	return false, "the hub serves Tenants, but VelaUX's projects are not on them yet: start VelaUX with --tenancy-migrate to move the projects and envs it made, and run vela access migrate for namespaces it only synced", nil
}
