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

package sync

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/repository"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
)

// failing is a datastore that cannot write the workflows of one app.
type failing struct {
	datastore.DataStore
	app string
}

func (f *failing) Put(ctx context.Context, e datastore.Entity) error {
	if w, ok := e.(*model.Workflow); ok && w.AppPrimaryKey == f.app {
		return errors.New("no room")
	}
	return f.DataStore.Put(ctx, e)
}

type placing struct {
	*testing.T
	c    client.Client
	ds   *failing
	sync *PlacementSync
}

// placementHub has project web of Tenant retail, whose environment prod is on the clusters that match a label.
func placementHub(t *testing.T) *placing {
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithStatusSubresource(&v1alpha1.Project{}).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "retail"}},
		&v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-retail", Name: "web"}, Spec: v1alpha1.ProjectSpec{Environments: []v1alpha1.ProjectEnvironment{
			{Name: "prod", AllowedDestinations: []v1alpha1.DestinationSelector{{ClusterSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"tier": "prod"}}, Envs: []string{"retail-web-prod"}}}}}}},
	).Build()
	ds, err := kubeapi.New(t.Context(), datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	f := &failing{DataStore: ds}
	return &placing{T: t, c: c, ds: f, sync: &PlacementSync{KubeClient: c, Store: &tenancy.Store{DataStore: f, Client: c}}}
}

// on is the clusters that match from now on.
func (p *placing) on(clusters ...string) {
	pr := &v1alpha1.Project{}
	require.NoError(p, p.c.Get(p.Context(), client.ObjectKey{Namespace: "vela-tenant-retail", Name: "web"}, pr))
	var at []string
	for _, c := range clusters {
		at = append(at, c+"/retail-web-prod")
	}
	pr.Status = v1alpha1.ProjectStatus{Namespace: "retail-web", Phase: v1alpha1.NamespaceReady,
		Environments: []v1alpha1.EnvironmentStatus{{Name: "prod", Namespace: "retail-web-prod", Phase: v1alpha1.NamespaceReady, Destinations: at}}}
	require.NoError(p, p.c.Status().Update(p.Context(), pr))
}

func (p *placing) env() *model.Env {
	env := &model.Env{Name: "web-prod"}
	require.NoError(p, p.sync.Store.Get(p.Context(), env))
	return env
}

// bind has app deploy to prod as it is now.
func (p *placing) bind(name string, recorded bool) {
	ctx, ds, env := p.Context(), p.sync.Store, p.env()
	app := &model.Application{Name: name, Project: "web"}
	b := &model.EnvBinding{AppPrimaryKey: name, Name: env.Name}
	if recorded {
		b.PlacedTargets = env.Targets
	}
	steps, policies, err := repository.GenEnvWorkflowStepsAndPolicies(ctx, p.c, ds, env, app)
	require.NoError(p, err)
	require.NoError(p, ds.Add(ctx, app))
	require.NoError(p, ds.Add(ctx, b))
	require.NoError(p, ds.Add(ctx, &model.Workflow{Name: repository.ConvertWorkflowName(env.Name), AppPrimaryKey: name, EnvName: env.Name, Steps: steps}))
	require.NoError(p, ds.BatchAdd(ctx, policies))
}

func (p *placing) workflow(app string) *model.Workflow {
	w, err := repository.GetWorkflowForApp(p.Context(), p.sync.Store, &model.Application{Name: app}, "workflow-web-prod")
	require.NoError(p, err)
	return w
}

func (p *placing) steps(app string) []string {
	out := []string{}
	for _, s := range p.workflow(app).Steps {
		out = append(out, s.Name)
	}
	return out
}

func (p *placing) placed(app string) []string {
	ps, err := p.sync.Store.List(p.Context(), &model.ApplicationPolicy{AppPrimaryKey: app}, nil)
	require.NoError(p, err)
	out := []string{}
	for _, x := range ps {
		out = append(out, x.(*model.ApplicationPolicy).Name)
	}
	return out
}

func TestAppsFollowTheClustersOfTheirEnvironment(t *testing.T) {
	p := placementHub(t)
	p.on("eu")
	p.bind("cart", true)
	eu, us, asia := "web-prod-eu", "web-prod-us", "web-prod-asia"
	require.Equal(t, []string{eu}, p.steps("cart"))

	p.on("eu", "us")
	require.NoError(t, p.sync.place(t.Context()))
	require.Equal(t, []string{eu, us}, p.steps("cart"), "one more cluster")
	require.ElementsMatch(t, []string{eu, us}, p.placed("cart"))

	p.on("us")
	require.NoError(t, p.sync.place(t.Context()))
	require.Equal(t, []string{us}, p.steps("cart"), "one gone, with others left")
	require.Equal(t, []string{us}, p.placed("cart"))

	p.on("us", "asia")
	require.NoError(t, p.sync.place(t.Context()))
	w := p.workflow("cart")
	w.Steps = w.Steps[:1]
	require.NoError(t, p.sync.Store.Put(t.Context(), w))
	for _, now := range [][]string{{"us", "asia"}, {}, {"us", "asia"}, {"us", "asia", "eu"}} {
		p.on(now...)
		require.NoError(t, p.sync.place(t.Context()))
		require.NotContains(t, p.steps("cart"), asia, "a step somebody took out stays out: %v", now)
		require.Contains(t, p.steps("cart"), us, "%v", now)
	}
	require.Equal(t, []string{us, eu}, p.steps("cart"))
}

func TestAppsBoundBeforeTheirPlacementWasRecorded(t *testing.T) {
	p := placementHub(t)
	p.on()
	p.bind("nowhere", false)
	p.on("eu")
	p.bind("old", false)
	p.on("eu", "us")
	require.NoError(t, p.sync.place(t.Context()))
	require.Equal(t, []string{"web-prod-eu", "web-prod-us"}, p.steps("nowhere"), "it would go to the hub")
	require.Equal(t, []string{"web-prod-eu"}, p.steps("old"), "us may have been taken out")
	p.on("eu", "us", "asia")
	require.NoError(t, p.sync.place(t.Context()))
	require.Equal(t, []string{"web-prod-eu", "web-prod-asia"}, p.steps("old"))
}

func TestAnAppThatCannotBePlacedIsTriedAgain(t *testing.T) {
	was, wasRetry := placementSettles, placementRetry
	placementSettles, placementRetry = time.Millisecond, 10*time.Millisecond
	p := placementHub(t)
	p.on("eu")
	p.bind("broken", true)
	p.bind("cart", true)
	p.on("eu", "us")
	p.ds.app = "broken"
	require.ErrorContains(t, p.sync.place(t.Context()), "environment web-prod: app broken")
	require.Equal(t, []string{"web-prod-eu", "web-prod-us"}, p.steps("cart"), "the others do not wait for it")

	p.ds.app = ""
	ctx, stop := context.WithCancel(t.Context())
	done, changed := make(chan struct{}), make(chan struct{}, 1)
	changed <- struct{}{}
	go func() { p.sync.run(ctx, changed); close(done) }()
	require.Eventually(t, func() bool { return len(p.steps("broken")) == 2 }, 5*time.Second, 10*time.Millisecond)
	stop()
	<-done
	placementSettles, placementRetry = was, wasRetry
}
