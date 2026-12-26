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

package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// memberOf is the projects each person is in, and listers those of them in which each may list applications.
type memberOf struct {
	ProjectService
	in map[string][]string
}

func (m memberOf) ListUserProjects(_ context.Context, user string) ([]*apisv1.ProjectBase, error) {
	var out []*apisv1.ProjectBase
	for _, p := range m.in[user] {
		out = append(out, &apisv1.ProjectBase{Name: p})
	}
	return out, nil
}

type listers struct {
	RBACService
	in  map[string]bool
	err error
}

func (l listers) ActIn(ctx context.Context, project, resource string, actions ...string) (context.Context, bool, error) {
	return ctx, resource == "application" && len(actions) == 1 && actions[0] == "list" && l.in[project], l.err
}

// signedIn is visiting, with the name that VelaUX's own records have the person by.
func signedIn(user string) context.Context {
	return context.WithValue(visiting(user), &apisv1.CtxKeyUser, user)
}

func service(name, cluster string, healthy bool, message string) common.ApplicationComponentStatus {
	return common.ApplicationComponentStatus{Name: name, Cluster: cluster, Healthy: healthy, Message: message}
}

func deployedApp(namespace, name string, phase common.ApplicationPhase, services ...common.ApplicationComponentStatus) *v1beta1.Application {
	app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, CreationTimestamp: metav1.Unix(1000, 0)}}
	app.Status.Phase, app.Status.Services = phase, services
	return app
}

// withApplications is a hub where niamh is in shop and stores, and may list the applications of shop alone.
func withApplications(t *testing.T, objs ...client.Object) *fleetHub {
	h := aFleetHub(t, append(aFleet(), objs...)...)
	h.svc.ProjectService = memberOf{in: map[string][]string{"niamh": {"shop", "stores"}}}
	h.svc.RBACService = listers{in: map[string]bool{"shop": true, "bank": true}}
	ctx := context.Background()
	for _, e := range []*model.Env{{Name: "prod", Namespace: "shop-prod", Project: "shop"}, {Name: "stores-prod", Namespace: "stores-prod", Project: "stores"}, {Name: "bank-prod", Namespace: "bank-prod", Project: "bank"}} {
		require.NoError(t, h.svc.Store.Add(ctx, e))
	}
	for _, b := range []*model.EnvBinding{{AppPrimaryKey: "cart", Name: "prod", AppDeployName: "cart-live"}, {AppPrimaryKey: "web", Name: "prod"},
		{AppPrimaryKey: "till", Name: "stores-prod", AppDeployName: "till"}, {AppPrimaryKey: "ledger", Name: "bank-prod", AppDeployName: "ledger"}} {
		require.NoError(t, h.svc.Store.Add(ctx, b))
	}
	require.NoError(t, h.svc.Store.Add(ctx, &model.Application{Name: "cart", Alias: "Shopping Cart", Project: "shop"}))
	return h
}

func TestTheApplicationsOnACluster(t *testing.T) {
	started := metav1.NewTime(time.Now().Add(-time.Hour).Truncate(time.Second))
	cart := deployedApp("shop-prod", "cart-live", common.ApplicationUnhealthy,
		service("api", "llm-eu", true, "ready"), service("db", "llm-eu", false, "no disk"), service("api", "data-eu", false, "elsewhere"), service("api", "", true, ""))
	cart.Status.Workflow = &common.WorkflowStatus{StartTime: started}
	web := deployedApp("shop-prod", "web", common.ApplicationRunning, service("front", "data-eu", false, ""))
	web.Status.AppliedResources = []common.ClusterObjectReference{{Cluster: "llm-eu", ObjectReference: corev1.ObjectReference{Kind: "ConfigMap", Name: "x"}}}
	h := withApplications(t, cart, web,
		deployedApp("shop-prod", "only-on-data", common.ApplicationRunning, service("x", "data-eu", true, "")),
		// In a project niamh is in and may not list, in one niamh is not in, and one VelaUX does not know.
		deployedApp("stores-prod", "till", common.ApplicationRunning, service("till", "llm-eu", true, "")),
		deployedApp("bank-prod", "ledger", common.ApplicationRunning, service("ledger", "llm-eu", true, "")),
		deployedApp("somewhere", "cart-live", common.ApplicationRunning, service("api", "llm-eu", true, "")),
		func() client.Object {
			app := deployedApp("shop-prod", "llm-eu-serve", common.ApplicationRunning, service("api", "llm-eu", true, ""))
			app.Labels = map[string]string{labelMadeByPlane: "serve"}
			return app
		}())
	got, err := h.svc.ListClusterApplications(signedIn("niamh"), "llm-eu")
	require.NoError(t, err)
	assert.Equal(t, 3, got.Hidden)
	require.Len(t, got.Applications, 2)
	require.NotNil(t, got.Applications[0].DeployedAt)
	assert.True(t, started.Equal(got.Applications[0].DeployedAt))
	assert.Equal(t, int64(1000), got.Applications[1].DeployedAt.Unix(), "as it was made, before its workflow starts")
	got.Applications[0].DeployedAt, got.Applications[1].DeployedAt = nil, nil
	assert.Equal(t, apisv1.ClusterApplication{Name: "cart", Alias: "Shopping Cart", Project: "shop", Env: "prod", Health: apisv1.ClusterApplicationUnhealthy,
		Components: []apisv1.ClusterApplicationComponent{{Name: "api"}, {Name: "db", Message: "no disk"}}, AlsoOn: []string{"data-eu", "local"}}, got.Applications[0])
	assert.Equal(t, apisv1.ClusterApplication{Name: "web", Project: "shop", Env: "prod", Health: apisv1.ClusterApplicationUnknown,
		Components: []apisv1.ClusterApplicationComponent{}, AlsoOn: []string{"data-eu"}}, got.Applications[1], "a component elsewhere says nothing of this cluster")

	none, err := h.svc.ListClusterApplications(signedIn("niamh"), "bare")
	require.NoError(t, err)
	assert.JSONEq(t, `{"applications":[],"hidden":0}`, shownAs(t, none))
	stranger, err := h.svc.ListClusterApplications(signedIn("oisin"), "llm-eu")
	require.NoError(t, err)
	assert.JSONEq(t, `{"applications":[],"hidden":5}`, shownAs(t, stranger))
	_, err = h.svc.ListClusterApplications(signedIn("niamh"), "gone")
	assert.ErrorIs(t, err, bcode.ErrSpokeClusterNotExist)

	h.svc.RBACService = listers{err: errors.New("no store")}
	_, err = h.svc.ListClusterApplications(signedIn("niamh"), "llm-eu")
	assert.ErrorContains(t, err, "no store")
}

func TestHealthOnOneCluster(t *testing.T) {
	trait := service("api", "eu", false, "")
	trait.Traits = []common.ApplicationTraitStatus{{Type: "scaler", Healthy: true, Message: "2"}, {Type: "ingress", Message: "no address"}}
	for name, tc := range map[string]struct {
		app     *v1beta1.Application
		want    apisv1.ClusterApplicationHealth
		message string
	}{
		"healthy here, though not elsewhere": {deployedApp("a", "a", common.ApplicationUnhealthy, service("api", "eu", true, "fine"), service("api", "us", false, "bad")), apisv1.ClusterApplicationHealthy, ""},
		"being deployed":                     {deployedApp("a", "a", common.ApplicationRunningWorkflow, service("api", "eu", false, "0/1")), apisv1.ClusterApplicationProgressing, "0/1"},
		"its workflow failed":                {deployedApp("a", "a", common.ApplicationWorkflowFailed, service("api", "eu", false, "0/1")), apisv1.ClusterApplicationUnhealthy, "0/1"},
		"a trait is not healthy":             {deployedApp("a", "a", common.ApplicationUnhealthy, trait), apisv1.ClusterApplicationUnhealthy, "ingress: no address"},
	} {
		t.Run(name, func(t *testing.T) {
			got := onCluster(tc.app, "eu")
			assert.Equal(t, tc.want, got.Health)
			assert.Equal(t, []apisv1.ClusterApplicationComponent{{Name: "api", Message: tc.message}}, got.Components)
		})
	}
	app := deployedApp("a", "a", common.ApplicationRunningWorkflow)
	app.Status.AppliedResources = []common.ClusterObjectReference{{Cluster: "eu"}}
	assert.Equal(t, apisv1.ClusterApplicationProgressing, onCluster(app, "eu").Health)
	assert.Nil(t, onCluster(app, "us"))
}
