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
	d, synced, err := velauxData(ctx, ds)
	if err != nil {
		return nil, err
	}
	plan := kvtenancy.FromVelaUX(d)
	m := &Migration{Time: time.Now().UTC(), Report: append(synced, plan.Report...)}
	for i := range plan.Tenants {
		t := plan.Tenants[i]
		if err := c.Create(ctx, &t); apierrors.IsAlreadyExists(err) {
			m.Report = append(m.Report, fmt.Sprintf("Tenant %s exists already: left as it is", t.Name))
			continue
		} else if err != nil {
			return nil, fmt.Errorf("create Tenant %s: %w", t.Name, err)
		}
		m.Tenants = append(m.Tenants, t.Name)
	}
	for i := range plan.Projects {
		p := plan.Projects[i]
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

// velauxData reads what VelaUX made, with a report line for each record its sync made instead.
func velauxData(ctx context.Context, ds datastore.DataStore) (kvtenancy.VelaUXData, []string, error) {
	d := kvtenancy.VelaUXData{PlatformRoles: map[string][]string{}, Roles: map[string]map[string][]string{}}
	var synced []string
	list := func(q datastore.Entity) ([]datastore.Entity, error) {
		es, err := ds.List(ctx, q, nil)
		if err != nil {
			return nil, fmt.Errorf("read %s: %w", q.TableName(), err)
		}
		return es, nil
	}
	es, err := list(&model.Project{})
	if err != nil {
		return d, synced, err
	}
	for _, e := range es {
		p := e.(*model.Project)
		d.Projects = append(d.Projects, kvtenancy.VelaUXProject{Name: p.Name, Alias: p.Alias, Description: p.Description, Owner: p.Owner, Namespace: p.Namespace})
	}
	if es, err = list(&model.Env{}); err != nil {
		return d, synced, err
	}
	for _, e := range es {
		v := e.(*model.Env)
		if v.Description == model.AutoGenDesc {
			synced = append(synced, fmt.Sprintf("env %s (namespace %s) was synced from its Applications, not made in VelaUX: run vela access migrate for it", v.Name, v.Namespace))
			continue
		}
		d.Envs = append(d.Envs, kvtenancy.VelaUXEnv{Name: v.Name, Alias: v.Alias, Description: v.Description, Project: v.Project, Namespace: v.Namespace, Targets: v.Targets})
	}
	if es, err = list(&model.Target{}); err != nil {
		return d, synced, err
	}
	for _, e := range es {
		t := e.(*model.Target)
		if t.Cluster == nil {
			continue
		}
		if strings.HasPrefix(t.Name, model.AutoGenTargetNamePrefix) {
			synced = append(synced, fmt.Sprintf("target %s was synced from Applications, not made in VelaUX: run vela access migrate for it", t.Name))
			continue
		}
		d.Targets = append(d.Targets, kvtenancy.VelaUXTarget{Name: t.Name, Alias: t.Alias, Description: t.Description, Project: t.Project,
			Cluster: t.Cluster.ClusterName, Namespace: t.Cluster.Namespace, Variable: t.Variable})
	}
	if es, err = list(&model.ProjectUser{}); err != nil {
		return d, synced, err
	}
	for _, e := range es {
		u := e.(*model.ProjectUser)
		d.Members = append(d.Members, kvtenancy.VelaUXMember{Username: u.Username, Project: u.ProjectName, Roles: u.UserRoles})
	}
	if es, err = list(&model.User{}); err != nil {
		return d, synced, err
	}
	for _, e := range es {
		if u := e.(*model.User); len(u.UserRoles) > 0 {
			d.PlatformRoles[u.Name] = u.UserRoles
		}
	}
	if es, err = list(&model.Role{}); err != nil {
		return d, synced, err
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
	return d, synced, nil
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
