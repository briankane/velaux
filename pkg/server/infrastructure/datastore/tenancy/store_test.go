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
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/emicklei/go-restful/v3"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/validation/field"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/chart/charttest"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/utils"
)

// shop is VelaUX's datastore as an install has it: project shop with envs dev (on the hub) and prod (on eu), a
// custom role and a platform admin.
func shop(t *testing.T) (context.Context, client.Client, datastore.DataStore) {
	t.Helper()
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	for _, e := range []datastore.Entity{
		&model.Project{Name: "shop", Alias: "Shop", Owner: "ann", Namespace: "shop"},
		&model.Env{Name: "dev", Alias: "Development", Project: "shop", Namespace: "shop-dev", Targets: []string{"hub-dev"}},
		&model.Env{Name: "prod", Project: "shop", Namespace: "shop-prod", Targets: []string{"eu"}},
		&model.Target{Name: "hub-dev", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "local", Namespace: "shop-dev"}},
		&model.Target{Name: "eu", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "shop"}},
		&model.ProjectUser{Username: "ann", ProjectName: "shop", UserRoles: []string{"project-admin"}},
		&model.ProjectUser{Username: "bob", ProjectName: "shop", UserRoles: []string{"app-developer", "deployer"}},
		&model.Role{Name: "deployer", Project: "shop", Permissions: []string{"app-management"}},
		&model.User{Name: "admin", UserRoles: []string{"admin"}},
	} {
		require.NoError(t, ds.Add(ctx, e))
	}
	return ctx, c, ds
}

func TestMigrateNeverMixesTwoProjects(t *testing.T) {
	ctx, c, ds := shop(t)
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "media"}}))
	theirs := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-media", Name: "shop"}}
	require.NoError(t, c.Create(ctx, theirs))
	_, err := Migrate(ctx, ds, c, "vela-system")
	require.ErrorContains(t, err, "Tenant media has a project shop already")
	require.True(t, apierrors.IsNotFound(c.Get(ctx, client.ObjectKey{Name: "migrated"}, &v1alpha1.Tenant{})), "nothing is written")

	require.NoError(t, c.Delete(ctx, theirs))
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "migrated"}}))
	m, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	require.Contains(t, strings.Join(m.Report, "\n"), "Tenant migrated exists already and is left as it is. Its projects deploy to ")
	tn := &v1alpha1.Tenant{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "migrated"}, tn))
	require.Empty(t, tn.Spec.AllowedDestinations, "migration widens no one's Tenant")
}

func at(cluster, ns string) v1alpha1.DestinationSelector {
	return v1alpha1.DestinationSelector{Clusters: []string{cluster}, Envs: []string{ns}}
}

func theProject(t *testing.T, c client.Client, name string) *v1alpha1.Project {
	t.Helper()
	p := &v1alpha1.Project{}
	require.NoError(t, c.Get(context.Background(), client.ObjectKey{Namespace: "vela-tenant-migrated", Name: name}, p))
	return p
}

func TestMigrateKeepsAProjectAProject(t *testing.T) {
	ctx, c, ds := shop(t)
	m, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	require.Equal(t, []string{"migrated"}, m.Tenants)
	require.Equal(t, []string{"shop"}, m.Projects)
	require.Contains(t, m.Report, "user admin holds VelaUX platform roles admin: there is no hub membership to map them to yet; bind them as hub admins are bound today")
	home := &corev1.Namespace{}
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "vela-tenant-migrated"}, home), "a hub refuses a Project in a namespace that is not there")
	require.Equal(t, model.AutoGenDesc, kvtenancy.VelaUXSyncedDescription, "KubeVela knows a synced record by VelaUX's own mark")

	p := theProject(t, c, "shop")
	require.Equal(t, []v1alpha1.ProjectEnvironment{{Name: "default", Clusters: []string{"local"}},
		{Name: "dev", Namespace: "shop-dev", Clusters: []string{"local"}},
		{Name: "prod", Namespace: "shop-prod", AllowedDestinations: []v1alpha1.DestinationSelector{at("eu", "shop")}}}, p.Spec.Environments)

	require.NoError(t, c.Delete(ctx, p))
	again, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	require.Equal(t, m.Projects, again.Projects, "a second start reads the record")
	require.True(t, apierrors.IsNotFound(c.Get(ctx, client.ObjectKeyFromObject(p), &v1alpha1.Project{})), "and writes nothing again")
}

// migrated is shop after migration, read through the Store.
func migrated(t *testing.T) (context.Context, client.Client, *Store) {
	t.Helper()
	ctx, c, ds := shop(t)
	_, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	return asPerson(ctx), c, &Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c, As: func(string, []string) (client.Client, error) { return c, nil }}
}

// asPerson is ctx for a request a person made; in these tests the hub lets them do anything.
func asPerson(ctx context.Context) context.Context { return utils.WithUsername(ctx, "ada") }

func TestWhatVelaUXHadReadsBackAsItWas(t *testing.T) {
	ctx, _, before := shop(t)
	_, _, s := migrated(t)
	byName := []datastore.SortOption{{Key: "name", Order: datastore.SortOrderAscending}}
	for _, q := range []datastore.Entity{&model.Project{}, &model.Env{}, &model.Target{}, &model.ProjectUser{}} {
		want, err := before.List(ctx, q, &datastore.ListOptions{SortBy: byName})
		require.NoError(t, err)
		got, err := s.List(ctx, q, &datastore.ListOptions{SortBy: byName})
		require.NoError(t, err)
		require.Len(t, got, len(want), q.TableName())
		for i := range want {
			for _, e := range []datastore.Entity{want[i], got[i]} {
				e.SetCreateTime(time.Time{})
				e.SetUpdateTime(time.Time{})
				switch r := e.(type) {
				case *model.Project:
					r.Tenant, r.TenantAlias = "", ""
				case *model.Env:
					r.Clusters, r.Fixed = nil, false
				case *model.Target:
					r.Environment, r.Given = "", false
				}
			}
			require.Equal(t, want[i], got[i], q.TableName())
		}
	}
	n, err := s.Count(ctx, &model.Target{Project: "shop"}, nil)
	require.NoError(t, err)
	require.Equal(t, int64(2), n)
	page, err := s.List(ctx, &model.ProjectUser{ProjectName: "shop"}, &datastore.ListOptions{Page: 2, PageSize: 1})
	require.NoError(t, err)
	require.Len(t, page, 1)
	require.Equal(t, "bob", page[0].(*model.ProjectUser).Username)
	require.ErrorIs(t, s.Get(ctx, &model.Env{Name: "gone"}), datastore.ErrRecordNotExist)
}

func TestEnvsAndTargetsAreWrittenOnTheProject(t *testing.T) {
	ctx, c, s := migrated(t)
	allow(t, c, at("eu-west", "shop"), at("eu", "qa"))
	envOf := func(name string) *v1alpha1.ProjectEnvironment {
		for _, e := range theProject(t, c, "shop").Spec.Environments {
			if e.Name == name {
				return &e
			}
		}
		return nil
	}
	targets := func() map[string]string {
		out := map[string]string{}
		for _, x := range theProject(t, c, "shop").Spec.Targets {
			out[x.Name] = x.Environment + "@" + strings.Join(x.Clusters, ",")
		}
		return out
	}
	require.ErrorIs(t, s.Add(ctx, &model.Env{Name: "dev", Project: "shop", Namespace: "elsewhere"}), datastore.ErrRecordExist)
	require.ErrorIs(t, s.Add(ctx, &model.Env{Name: "dup", Project: "shop", Namespace: "shop-dev"}), datastore.ErrRecordExist, "a namespace is one env's")

	added := &model.Target{Name: "eu-qa", Alias: "QA", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "qa"}}
	require.NoError(t, s.Add(ctx, added))
	require.Equal(t, "shop-eu-qa", added.Name, "what is made now is named with its project; what VelaUX had keeps its name")
	require.NotContains(t, targets(), "eu-qa", "a target of the Project's names an environment")
	spare := &model.Target{Name: "shop-eu-qa"}
	require.NoError(t, s.Get(ctx, spare), "VelaUX has it all the same")
	require.Equal(t, "QA", spare.Alias)

	require.NoError(t, s.Add(ctx, &model.Env{Name: "qa", Alias: "Quality", Project: "shop", Namespace: "shop-qa", Targets: []string{"shop-eu-qa"}}))
	require.Equal(t, &v1alpha1.ProjectEnvironment{Name: "qa", Namespace: "shop-qa", AllowedDestinations: []v1alpha1.DestinationSelector{at("eu", "qa")}}, envOf("qa"))
	require.Equal(t, map[string]string{"eu": "prod@eu", "eu-qa": "qa@eu", "hub-dev": "dev@local"}, targets())
	plain := &model.Env{Name: "load", Project: "shop"}
	require.NoError(t, s.Add(ctx, plain))
	require.Equal(t, []string{"shop-load", "load"}, []string{plain.Name, plain.Alias}, "people see the name they gave it")
	require.NoError(t, s.Delete(ctx, plain))
	qa := &model.Env{Name: "qa"}
	require.NoError(t, s.Get(ctx, qa))
	require.Equal(t, []interface{}{"Quality", "shop", "shop-qa", []string{"shop-eu-qa"}, false}, []interface{}{qa.Alias, qa.Project, qa.Namespace, qa.Targets, qa.InProject})
	require.NoError(t, s.Get(ctx, spare))
	require.Equal(t, "QA", spare.Alias, "it keeps what people call it")

	require.NoError(t, s.Put(ctx, &model.Target{Name: "eu", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu-west", Namespace: "shop"}}))
	require.Equal(t, []v1alpha1.DestinationSelector{at("eu-west", "shop")}, envOf("prod").AllowedDestinations, "an env follows its target")
	require.Equal(t, "prod@eu-west", targets()["eu"])

	err := s.Put(ctx, &model.Target{Name: "eu", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "us", Namespace: "shop"}})
	require.ErrorIs(t, err, ErrNotAllowed)
	require.ErrorContains(t, err, "Tenant Migrated may not deploy to shop on cluster us: a hub admin adds it under Admin > Tenants")
	require.Equal(t, "prod@eu-west", targets()["eu"], "nothing is written that would be withheld")

	require.NoError(t, s.Delete(ctx, &model.Env{Name: "qa"}))
	require.Nil(t, envOf("qa"))
	require.NoError(t, s.Get(ctx, spare), "its target outlives it")
	require.NoError(t, s.Delete(ctx, spare))
	require.ErrorIs(t, s.Get(ctx, spare), datastore.ErrRecordNotExist)
	require.NotNil(t, envOf("dev"), "the others are as they were")
}

// allow adds destinations to what the shared Tenant may reach.
func allow(t *testing.T, c client.Client, more ...v1alpha1.DestinationSelector) {
	t.Helper()
	tn := &v1alpha1.Tenant{}
	require.NoError(t, c.Get(context.Background(), client.ObjectKey{Name: "migrated"}, tn))
	tn.Spec.AllowedDestinations = append(tn.Spec.AllowedDestinations, more...)
	require.NoError(t, c.Update(context.Background(), tn))
}

func TestAnEnvOnTwoNamespacesOfAClusterStaysOneEnv(t *testing.T) {
	ctx, c, s := migrated(t)
	allow(t, c, at("eu", "canary"))
	require.NoError(t, s.Add(ctx, &model.Target{Name: "canary", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "canary"}}))
	require.NoError(t, s.Put(ctx, &model.Env{Name: "prod", Project: "shop", Namespace: "shop-prod", Targets: []string{"eu", "shop-canary"}}))
	require.Len(t, theProject(t, c, "shop").Spec.Environments, 4, "on the Project it is two")
	envs, err := s.List(ctx, &model.Env{}, nil)
	require.NoError(t, err)
	require.Len(t, envs, 2)
	prod := &model.Env{Name: "prod"}
	require.NoError(t, s.Get(ctx, prod))
	require.ElementsMatch(t, []string{"eu", "shop-canary"}, prod.Targets)
	require.NoError(t, s.Put(ctx, &model.Env{Name: "prod", Project: "shop", Namespace: "shop-prod", Targets: []string{"eu"}}))
	require.Len(t, theProject(t, c, "shop").Spec.Environments, 3, "and one again")
}

func TestMembersAreTheProjects(t *testing.T) {
	ctx, c, s := migrated(t)
	require.NoError(t, s.Put(ctx, &model.ProjectUser{Username: "bob", ProjectName: "shop", UserRoles: []string{"project-viewer"}}))
	require.NoError(t, s.Add(ctx, &model.ProjectUser{Username: "cat", ProjectName: "shop", UserRoles: []string{"app-developer"}}))
	subject := func(name string) rbacv1.Subject {
		return rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: name}
	}
	p := theProject(t, c, "shop")
	require.ElementsMatch(t, []v1alpha1.Member{{Role: v1alpha1.ProjectRoleAdmin, Subject: subject("ann")}, {Role: v1alpha1.ProjectRoleViewer, Subject: subject("bob")},
		{Role: v1alpha1.ProjectRoleDeveloper, Subject: subject("cat")}}, p.Spec.Members)
	require.NotContains(t, p.Annotations, kvtenancy.AnnotationVelaUXMemberRoles, "bob's custom role went with his change")

	require.NoError(t, s.Add(ctx, &model.ProjectUser{Username: "dan", ProjectName: "shop", GroupRoles: []string{"project-viewer"}}))
	dan := &model.ProjectUser{Username: "dan", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, dan))
	require.Equal(t, []string{"project-viewer"}, dan.GroupRoles, "roles through groups stay VelaUX's until sign-in sets them again")
}

func TestAProjectMadeInVelaUX(t *testing.T) {
	ctx, c, s := migrated(t)
	require.NoError(t, s.Add(ctx, &model.Project{Name: "blog", Alias: "Blog", Owner: "cat", Namespace: "blog"}))
	require.Equal(t, "blog", theProject(t, c, "blog").Spec.Namespace, "one given a namespace adopts it")
	require.NoError(t, s.Add(ctx, &model.Project{Name: "news", Namespace: s.ProjectNamespace(ctx, "news")}))
	require.Empty(t, theProject(t, c, "news").Spec.Namespace, "one given none has the controller make it")
	blog := func() *v1alpha1.Project { return theProject(t, c, "blog") }
	first := &model.Env{Name: "blog-default"}
	require.NoError(t, s.Get(ctx, first), "it can be deployed to at once")
	require.Equal(t, "blog", first.Namespace)
	require.ErrorIs(t, s.Delete(ctx, first), ErrNotAllowed, "it goes with the project")
	require.ErrorIs(t, s.Add(ctx, &model.Env{Name: "main", Project: "blog", Namespace: "blog"}), datastore.ErrRecordExist, "that is its default env")

	dev := &model.Env{Name: "dev", Project: "blog"}
	require.NoError(t, s.Add(ctx, dev))
	require.Equal(t, []v1alpha1.ProjectEnvironment{{Name: "dev", Clusters: []string{"local"}}}, blog().Spec.Environments, "one given no namespace is under the project's name")
	require.Equal(t, []interface{}{"blog-dev", "dev", "blog", true, []string{"local"}, []string{"blog-dev-local"}},
		[]interface{}{dev.Name, dev.Alias, dev.Namespace, dev.InProject, dev.Clusters, dev.Targets})
	err := s.Add(ctx, &model.Env{Name: "prod", Project: "blog", Clusters: []string{"us"}})
	require.ErrorContains(t, err, "Tenant Migrated may not deploy to cluster us: a hub admin adds it")
	require.NoError(t, s.Add(ctx, &model.Env{Name: "prod", Project: "blog", Clusters: []string{"eu", "local"}}))
	require.Equal(t, v1alpha1.ProjectEnvironment{Name: "prod", Clusters: []string{"eu", "local"}}, *environment(blog(), "prod"))
	prod := &model.Env{Name: "blog-prod"}
	require.NoError(t, s.Get(ctx, prod), "shop's prod keeps the name it had")
	require.Equal(t, []string{"blog-prod-eu", "blog-prod-local"}, prod.Targets)
	prod.Clusters, prod.Description = []string{"eu"}, "Live"
	require.NoError(t, s.Put(ctx, prod))
	require.Equal(t, []string{"eu"}, environment(blog(), "prod").Clusters)
	require.NoError(t, s.Get(ctx, prod))
	require.Equal(t, []interface{}{[]string{"blog-prod-eu"}, "Live"}, []interface{}{prod.Targets, prod.Description})
	require.Empty(t, blog().Spec.Targets)

	both := &model.Target{Name: "both", Project: "blog", Environment: "blog-prod", Clusters: []string{"local"}}
	require.ErrorContains(t, s.Add(ctx, both), "environment blog-prod does not deploy to cluster local")
	both.Clusters = []string{"eu"}
	require.NoError(t, s.Add(ctx, both))
	require.Equal(t, []v1alpha1.Target{{Name: "both", Environment: "prod", Clusters: []string{"eu"}}}, blog().Spec.Targets)
	require.Equal(t, []interface{}{"blog-both", "blog-prod", false}, []interface{}{both.Name, both.Environment, both.Fixed})
	require.NoError(t, s.Get(ctx, prod))
	require.Equal(t, []string{"blog-prod-eu"}, prod.Targets, "what the env's Applications deploy through stays as it was")
	prod.Targets = nil
	require.NoError(t, s.Put(ctx, prod))
	require.Equal(t, []v1alpha1.Target{{Name: "both", Environment: "prod", Clusters: []string{"eu"}}}, blog().Spec.Targets, "editing the env keeps targets that name it")
	require.NoError(t, s.Delete(ctx, both))
	require.Empty(t, blog().Spec.Targets)

	require.NoError(t, s.Add(ctx, &model.Target{Name: "live", Project: "blog", Cluster: &model.ClusterTarget{ClusterName: "eu"}}))
	require.NoError(t, s.Add(ctx, &model.Env{Name: "stage", Project: "blog", Targets: []string{"blog-live"}}))
	require.Equal(t, v1alpha1.ProjectEnvironment{Name: "stage", Clusters: []string{"eu"}}, *environment(blog(), "stage"), "a target with no namespace is in the env's own")
	live := &model.Target{Name: "blog-live"}
	require.NoError(t, s.Get(ctx, live))
	require.Equal(t, &model.ClusterTarget{ClusterName: "eu", Namespace: "migrated-blog-stage"}, live.Cluster)
	require.NoError(t, s.Delete(ctx, &model.Env{Name: "blog-stage"}))
	require.NoError(t, s.Get(ctx, live))
	require.Empty(t, live.Cluster.Namespace, "to spare again, for any env")

	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "media"}}))
	require.NoError(t, s.Add(WithTenant(ctx, "media"), &model.Project{Name: "video", Namespace: "media-video"}))
	require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-media", Name: "video"}, &v1alpha1.Project{}), "it goes in the Tenant the person is working in")

	require.NoError(t, s.Delete(ctx, &model.Project{Name: "blog"}))
	require.True(t, apierrors.IsNotFound(c.Get(ctx, client.ObjectKey{Namespace: "vela-tenant-migrated", Name: "blog"}, &v1alpha1.Project{})))
	require.NoError(t, c.Get(ctx, client.ObjectKey{Name: "migrated"}, &v1alpha1.Tenant{}), "its Tenant stays")
}

// A project written in YAML has one hub namespace and environments declared on it.
func TestAProjectDeclaredInYAML(t *testing.T) {
	ctx, c, s := migrated(t)
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "media"}}))
	video := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-media", Name: "video"}, Spec: v1alpha1.ProjectSpec{
		Environments: []v1alpha1.ProjectEnvironment{{Name: "prod", Clusters: []string{"eu", "us"}}, {Name: "dev", Clusters: []string{"local"}}},
		Targets:      []v1alpha1.Target{{Name: "everywhere", Environment: "prod"}}},
		Status: v1alpha1.ProjectStatus{Namespace: "media-video", Phase: v1alpha1.NamespaceReady,
			Environments: []v1alpha1.EnvironmentStatus{{Name: "default", Namespace: "media-video", Phase: v1alpha1.NamespaceReady, Destinations: []string{"local/media-video"}}},
			Targets:      []v1alpha1.TargetStatus{{Name: "shared", Tenant: "media", Environment: "prod", Destinations: []string{"eu/media-video-prod"}}}}}
	require.NoError(t, c.Create(ctx, video))
	list := func(q datastore.Entity) map[string]datastore.Entity {
		es, err := s.List(WithTenant(ctx, "media"), q, nil)
		require.NoError(t, err)
		out := map[string]datastore.Entity{}
		for _, e := range es {
			out[e.PrimaryKey()] = e
		}
		return out
	}
	envs := list(&model.Env{})
	require.ElementsMatch(t, []string{"video-default", "video-prod", "video-dev"}, slices.Collect(maps.Keys(envs)))
	require.Equal(t, "prod", envs["video-prod"].(*model.Env).Alias)
	prod := envs["video-prod"].(*model.Env)
	require.Equal(t, []interface{}{"media-video", true}, []interface{}{prod.Namespace, prod.InProject}, "its Applications live in the project's namespace")
	require.ElementsMatch(t, []string{"video-prod-eu", "video-prod-us"}, prod.Targets, "an env deploys once to each cluster, whatever targets name it")
	targets := list(&model.Target{})
	require.Equal(t, &model.ClusterTarget{ClusterName: "us", Namespace: "media-video-prod"}, targets["video-everywhere-us"].(*model.Target).Cluster)
	require.Equal(t, []string{"video-dev-local"}, envs["video-dev"].(*model.Env).Targets, "one nobody made a target for can still be deployed to")
	require.Equal(t, &model.ClusterTarget{ClusterName: "local", Namespace: "media-video-dev"}, targets["video-dev-local"].(*model.Target).Cluster)

	before := *video.Spec.DeepCopy()
	prod.Alias = "Production"
	require.NoError(t, s.Put(ctx, prod))
	after := &v1alpha1.Project{}
	require.NoError(t, c.Get(ctx, client.ObjectKeyFromObject(video), after))
	require.Equal(t, before, after.Spec, "VelaUX changes how it is known, never what was declared")
	require.ErrorIs(t, s.Put(ctx, &model.Target{Name: "video-shared", Project: "video", Cluster: &model.ClusterTarget{ClusterName: "us", Namespace: "x"}}), ErrNotAllowed)
	require.ErrorIs(t, s.Delete(ctx, &model.Target{Name: "video-shared"}), ErrNotAllowed)
}

// What reaches past a project's name is a hub admin's to set, so VelaUX never writes it for anyone as itself.
func TestTheHubDecidesAsThePerson(t *testing.T) {
	ctx, c, s := migrated(t)
	before := theProject(t, c, "shop")
	grab := &model.Env{Name: "grab", Project: "shop", Namespace: "payroll"}
	require.ErrorIs(t, s.Add(context.Background(), grab), ErrNotAllowed, "no one asked")
	require.NoError(t, s.Put(utils.AsVelaUXAdmin(context.Background()), &model.ProjectUser{Username: "ann", ProjectName: "shop", UserRoles: []string{"project-admin"}, GroupRoles: []string{"x"}}),
		"signing in still sets what groups give")

	s.As = func(user string, _ []string) (client.Client, error) {
		require.Equal(t, "ada", user)
		return interceptor.NewClient(c.(client.WithWatch), interceptor.Funcs{Update: func(context.Context, client.WithWatch, client.Object, ...client.UpdateOption) error {
			return apierrors.NewInvalid(v1alpha1.SchemeGroupVersion.WithKind("Project").GroupKind(), "shop", field.ErrorList{field.Forbidden(nil,
				"ValidatingAdmissionPolicy 'p' with binding 'p' denied request: a hub admin sets them")})
		}}), nil
	}
	err := s.Add(ctx, grab)
	require.ErrorIs(t, err, ErrNotAllowed)
	require.Contains(t, err.Error(), "a hub admin sets them")
	require.NotContains(t, err.Error(), "ValidatingAdmissionPolicy")
	var asHTTP restful.ServiceError
	require.ErrorAs(t, err, &asHTTP)
	require.Equal(t, 403, asHTTP.Code)
	require.Equal(t, before.Spec.Environments, theProject(t, c, "shop").Spec.Environments)
}

func TestAPlatformAdminsProjectsAreWrittenInTheAdminGroup(t *testing.T) {
	ctx, c, s := migrated(t)
	var got []string
	s.As = func(_ string, groups []string) (client.Client, error) {
		got = groups
		return c, nil
	}
	ctx = utils.WithOwnGroups(ctx, []string{"leads"})
	require.NoError(t, s.Add(ctx, &model.Project{Name: "one"}))
	require.Equal(t, []string{"leads"}, got)
	require.NoError(t, s.Add(utils.WithUserRole(ctx, []string{model.RoleAdmin}), &model.Project{Name: "two"}))
	require.Equal(t, []string{"leads", utils.UXAdminGroup}, got)
}

func TestNamesSharedByTenantsStayApart(t *testing.T) {
	ctx, c, s := migrated(t)
	later := metav1.Now()
	made := map[string]string{kvtenancy.AnnotationMigratedFrom: "velaux project shop"}
	for _, tenant := range []string{"media", "a"} {
		require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: tenant}}))
	}
	for _, p := range []client.ObjectKey{{Namespace: "vela-tenant-media", Name: "shop"}, {Namespace: "vela-tenant-a", Name: "media-shop"}} {
		require.NoError(t, c.Create(ctx, &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: p.Namespace, Name: p.Name, CreationTimestamp: later, Annotations: made},
			Spec: v1alpha1.ProjectSpec{Environments: []v1alpha1.ProjectEnvironment{{Name: "prod", Namespace: p.Name + "-live"}}}}))
	}
	seen := map[string]bool{}
	for _, q := range []datastore.Entity{&model.Project{}, &model.Env{}} {
		all, err := s.List(ctx, q, nil)
		require.NoError(t, err)
		for _, e := range all {
			k := q.TableName() + " " + e.PrimaryKey()
			require.False(t, seen[k], "one name, one thing: %s", k)
			seen[k] = true
		}
	}
	p := &model.Project{Name: "shop"}
	require.NoError(t, s.Get(ctx, p))
	require.Equal(t, "shop", p.Namespace, "the older keeps its name, whatever another Tenant makes")
	e := &model.Env{Name: "prod"}
	require.NoError(t, s.Get(ctx, e))
	require.Equal(t, []string{"shop", "shop-prod"}, []string{e.Project, e.Namespace})
}

func TestAnEnvRefusedItsNamespaceIsNotShown(t *testing.T) {
	ctx, c, s := migrated(t)
	p := theProject(t, c, "shop")
	p.Spec.Environments = append(p.Spec.Environments, v1alpha1.ProjectEnvironment{Name: "grab", Namespace: "payroll"})
	require.NoError(t, c.Update(ctx, p))
	require.NoError(t, s.Get(ctx, &model.Env{Name: "grab"}))
	p.Status.Environments = append(p.Status.Environments, v1alpha1.EnvironmentStatus{Name: "grab", Namespace: "payroll", Phase: v1alpha1.NamespaceConflict})
	require.NoError(t, c.Update(ctx, p))
	require.ErrorIs(t, s.Get(ctx, &model.Env{Name: "grab"}), datastore.ErrRecordNotExist, "payroll's Applications are not this project's")
}

func TestStoreLeavesOtherTablesToTheDatastore(t *testing.T) {
	ctx, _, s := migrated(t)
	require.NoError(t, s.Add(ctx, &model.Application{Name: "web", Project: "shop"}))
	app := &model.Application{Name: "web"}
	require.NoError(t, s.DataStore.Get(ctx, app))
	require.Equal(t, "shop", app.Project)

	require.NoError(t, s.Put(ctx, &model.Project{Name: "shop", Alias: "The Shop", Owner: "ann", Namespace: "shop"}))
	old := &model.Project{Name: "shop"}
	require.NoError(t, s.DataStore.Get(ctx, old))
	require.Equal(t, "Shop", old.Alias, "the datastore's own records stay as they were")
}

func TestStoreReadsAnEnvInItsProjectsOwnNamespace(t *testing.T) {
	ctx := utils.AsVelaUXAdmin(context.Background())
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	require.NoError(t, ds.Add(ctx, &model.Project{Name: "default", Owner: "admin", Namespace: "default"}))
	require.NoError(t, ds.Add(ctx, &model.Env{Name: "default", Project: "default", Namespace: "default"}))
	_, err = Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	s := &Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c}

	envs, err := s.List(ctx, &model.Env{Project: "default"}, nil)
	require.NoError(t, err)
	require.Len(t, envs, 1, "VelaUX's own default env shares its project's namespace")
	require.Equal(t, "default", envs[0].(*model.Env).Namespace)

	require.NoError(t, s.Delete(ctx, &model.Env{Name: "default"}))
	require.Equal(t, "default", theProject(t, c, "default").Spec.Namespace, "the project keeps its namespace")
	envs, err = s.List(ctx, &model.Env{Project: "default"}, nil)
	require.NoError(t, err)
	require.Empty(t, envs)
	require.NoError(t, s.Add(ctx, &model.Env{Name: "default", Project: "default", Namespace: "default"}), "and it can be an env again")
}

func TestAMemberWhoMayOnlyAssumeIsAMemberAndKeepsIt(t *testing.T) {
	ctx, c, s := migrated(t)
	tenant := theProject(t, c, "shop")
	eve := rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: "eve"}
	tenant.Spec.Members = append(tenant.Spec.Members, v1alpha1.Member{Subject: eve, Assume: []v1alpha1.ProjectRole{v1alpha1.ProjectRoleDeveloper}})
	require.NoError(t, c.Update(ctx, tenant))

	pu := &model.ProjectUser{Username: "eve", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, pu), "listed though she holds nothing standing")
	require.Empty(t, pu.UserRoles)

	require.NoError(t, s.Put(ctx, &model.ProjectUser{Username: "eve", ProjectName: "shop", UserRoles: []string{"project-viewer"}}))
	tenant = theProject(t, c, "shop")
	var hers []v1alpha1.Member
	for _, m := range tenant.Spec.Members {
		if m.Subject.Name == "eve" {
			hers = append(hers, m)
		}
	}
	require.ElementsMatch(t, []v1alpha1.Member{
		{Subject: eve, Assume: []v1alpha1.ProjectRole{v1alpha1.ProjectRoleDeveloper}},
		{Subject: eve, Role: v1alpha1.ProjectRoleViewer},
	}, hers, "a VelaUX role change leaves what she may assume")
}

func TestAMemberOfAnyRoleIsAMember(t *testing.T) {
	ctx, c, s := migrated(t)
	shop := theProject(t, c, "shop")
	person := func(name string) rbacv1.Subject {
		return rbacv1.Subject{APIGroup: rbacv1.GroupName, Kind: rbacv1.UserKind, Name: name}
	}
	shop.Spec.Members = append(shop.Spec.Members,
		v1alpha1.Member{Subject: person("ops"), Role: v1alpha1.ProjectRoleOperator},
		v1alpha1.Member{Subject: person("amy"), Role: v1alpha1.ProjectRoleAuthor})
	require.NoError(t, c.Update(ctx, shop))

	ops, amy := &model.ProjectUser{Username: "ops", ProjectName: "shop"}, &model.ProjectUser{Username: "amy", ProjectName: "shop"}
	require.NoError(t, s.Get(ctx, ops))
	require.Equal(t, []string{"project-operator"}, ops.UserRoles)
	require.NoError(t, s.Get(ctx, amy), "listed though VelaUX has no role for an author")
	require.Empty(t, amy.UserRoles)

	require.NoError(t, s.Put(ctx, &model.ProjectUser{Username: "amy", ProjectName: "shop", UserRoles: []string{"project-operator"}}))
	require.Contains(t, theProject(t, c, "shop").Spec.Members, v1alpha1.Member{Subject: person("amy"), Role: v1alpha1.ProjectRoleOperator})
	require.Contains(t, theProject(t, c, "shop").Spec.Members, v1alpha1.Member{Subject: person("amy"), Role: v1alpha1.ProjectRoleAuthor}, "and keeps the role VelaUX doesn't show")
}

func TestMigrateTakesOnlyWhatVelaUXMade(t *testing.T) {
	ctx, c, ds := shop(t)
	for _, e := range []datastore.Entity{
		&model.Env{Name: model.AutoGenEnvNamePrefix + "orders", Project: "shop", Namespace: "orders", Description: model.AutoGenDesc,
			Targets: []string{model.AutoGenTargetNamePrefix + "eu-orders"}},
		&model.Target{Name: model.AutoGenTargetNamePrefix + "eu-orders", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "orders"}},
	} {
		require.NoError(t, ds.Add(ctx, e))
	}
	m, err := Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	require.Equal(t, []string{"shop"}, m.Projects)
	require.Len(t, theProject(t, c, "shop").Spec.Environments, 3, "the env synced from namespace orders is left out")
	require.Contains(t, m.Report, "env "+model.AutoGenEnvNamePrefix+"orders (namespace orders) was synced from its Applications, not made in VelaUX: run vela access migrate for it")
	require.Contains(t, m.Report, "target "+model.AutoGenTargetNamePrefix+"eu-orders was synced from Applications, not made in VelaUX: run vela access migrate for it")
}

func TestTenancyWaitsForAMigration(t *testing.T) {
	ctx, c, ds := shop(t)
	on, why, err := Ready(ctx, c, "vela-system", false)
	require.NoError(t, err)
	require.False(t, on, "nothing migrated: VelaUX stays on its datastore")
	require.Contains(t, why, "--tenancy-migrate")

	platform, _ := kvtenancy.PlatformObjects()
	require.NoError(t, c.Create(ctx, platform))
	on, _, _ = Ready(ctx, c, "vela-system", false)
	require.False(t, on, "the Platform Tenant is KubeVela's own, not a migration")

	on, _, _ = Ready(ctx, c, "vela-system", true)
	require.True(t, on, "--tenancy-migrate migrates")

	_, err = Migrate(ctx, ds, c, "vela-system")
	require.NoError(t, err)
	on, _, _ = Ready(ctx, c, "vela-system", false)
	require.True(t, on, "once migrated, it stays on")

	ctx, c, _ = shop(t)
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "migrated"}}))
	on, _, _ = Ready(ctx, c, "vela-system", false)
	require.True(t, on, "Tenants written by vela access migrate")
}

func TestASyncedEnvIsVelaUXsAloneUntilItsNamespaceIsMigrated(t *testing.T) {
	ctx, c, s := migrated(t)
	synced := func() *model.Env {
		return &model.Env{Name: "syc-orders", Project: "shop", Namespace: "orders", Description: model.AutoGenDesc, Targets: []string{"syc-eu-orders"}}
	}
	count := func() int {
		var pl v1alpha1.ProjectList
		require.NoError(t, c.List(ctx, &pl))
		return len(pl.Items)
	}
	before := count()
	require.NoError(t, s.Add(ctx, &model.Target{Name: "syc-eu-orders", Project: "shop", Cluster: &model.ClusterTarget{ClusterName: "eu", Namespace: "orders"}}))
	require.NoError(t, s.Add(ctx, synced()))
	require.Equal(t, before, count(), "the sync adopts nothing")
	require.Len(t, theProject(t, c, "shop").Spec.Environments, 3)

	got := &model.Env{Name: "syc-orders"}
	require.NoError(t, s.Get(ctx, got), "VelaUX still shows it")
	require.Equal(t, "orders", got.Namespace)
	require.NoError(t, s.Get(ctx, &model.Target{Name: "syc-eu-orders"}))
	again := synced()
	again.Alias = "Orders"
	require.NoError(t, s.Put(ctx, again))
	require.NoError(t, s.Get(ctx, got))
	require.Equal(t, "Orders", got.Alias)

	allow(t, c, at("eu", "orders"))
	require.NoError(t, s.Add(ctx, &model.Env{Name: "eu", Project: "shop", Namespace: "shop-eu", Targets: []string{"syc-eu-orders"}}))
	envs, err := s.List(ctx, &model.Env{Name: "eu"}, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"syc-eu-orders"}, envs[0].(*model.Env).Targets, "an env may use a synced target")

	require.NoError(t, c.Create(ctx, &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-risk", Name: "desk"}, Spec: v1alpha1.ProjectSpec{Namespace: "orders"}}))
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "risk"}}))
	envs, err = s.List(ctx, &model.Env{Namespace: "orders"}, nil)
	require.NoError(t, err)
	require.Len(t, envs, 1)
	require.Equal(t, "desk", envs[0].(*model.Env).Project, "once a Project holds the namespace, it is the env")
	require.ErrorIs(t, s.Add(ctx, &model.Env{Name: "mine", Project: "shop", Namespace: "orders"}), datastore.ErrRecordExist)
}

func TestAProjectThatHoldsNoNamespaceIsNoEnv(t *testing.T) {
	ctx, c, s := migrated(t)
	p := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-risk", Name: "dev"}, Spec: v1alpha1.ProjectSpec{Namespace: "shop-dev"}}
	p.Status.Phase = v1alpha1.NamespaceConflict
	require.NoError(t, c.Create(ctx, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "risk"}}))
	require.NoError(t, c.Create(ctx, p))
	envs, err := s.List(ctx, &model.Env{Namespace: "shop-dev"}, nil)
	require.NoError(t, err)
	require.Len(t, envs, 1)
}
