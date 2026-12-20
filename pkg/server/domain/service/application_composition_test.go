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
	"testing"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// compositionClient is a fake cluster holding objects as written: the
// ResourceTracker stays unstructured, as a KubeVela with compositions serves
// fields this module's types do not have.
func compositionClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(s))
	s.AddKnownTypes(v1beta1.SchemeGroupVersion, &v1beta1.Application{}, &v1beta1.ApplicationList{})
	metav1.AddToGroupVersion(s, v1beta1.SchemeGroupVersion)
	return fake.NewClientBuilder().WithScheme(s).WithObjects(objs...).Build()
}

func tracker(t *testing.T, doc string) *unstructured.Unstructured {
	t.Helper()
	obj := &unstructured.Unstructured{}
	require.NoError(t, obj.UnmarshalJSON([]byte(doc)))
	return obj
}

var shopKey = types.NamespacedName{Namespace: "team-a", Name: "shop"}

// A composition's parts are read from the Application's root tracker, with
// what they record and observe; their properties, outputs and Secrets never.
func TestCompositionPartsFromTheTracker(t *testing.T) {
	rt := tracker(t, `{"apiVersion":"core.oam.dev/v1beta1","kind":"ResourceTracker","metadata":{"name":"shop-team-a"},
	"spec":{"type":"root","compositions":[
		{"path":"orders","type":"shop-db","settled":true,"healthy":true,"children":[{"name":"db"},{"name":"user"}],
		 "properties":{"name":"orders"},"outputs":{"host":"h"}},
		{"path":"orders/db","cluster":"local","type":"dbaas-database","settled":true,"healthy":true,"message":"available",
		 "records":[{"kind":"dbaas-database","id":{"id":"db-1"},"at":"https://db.example.com/databases/db-1","desired":"ab"}],
		 "observed":{"observedAt":"2026-12-20T10:00:00Z","exists":true,"drift":["size"],"keep":{"health":"available"}}},
		{"path":"orders/user","type":"dbaas-user","settled":true,"healthy":false,"failed":true,"message":"denied","orphan":true,
		 "secrets":["shop-orders-user"],"driftHold":{"fields":["name"]}}]}}`)
	parts, err := compositionParts(context.Background(), compositionClient(t, rt), shopKey)
	require.NoError(t, err)
	require.Len(t, parts, 3)
	require.Equal(t, apisv1.CompositionPart{Path: "orders", Component: "orders", Type: "shop-db", Settled: true, Healthy: true,
		Children: []string{"db", "user"}}, parts[0])
	db := parts[1]
	require.Equal(t, "orders", db.Component)
	require.Equal(t, "local", db.Cluster)
	require.Equal(t, []apisv1.CompositionRecord{{Kind: "dbaas-database", ID: map[string]interface{}{"id": "db-1"},
		At: "https://db.example.com/databases/db-1"}}, db.Records)
	require.Equal(t, &apisv1.CompositionObservation{ObservedAt: "2026-12-20T10:00:00Z", Exists: true, Drift: []string{"size"}}, db.Observed)
	user := parts[2]
	require.True(t, user.Failed)
	require.True(t, user.Orphan)
	require.True(t, user.DriftHeld)
}

// No tracker, or one from a KubeVela without compositions, has no parts.
func TestCompositionPartsWithoutCompositions(t *testing.T) {
	parts, err := compositionParts(context.Background(), compositionClient(t), shopKey)
	require.NoError(t, err)
	require.Empty(t, parts)
	rt := tracker(t, `{"apiVersion":"core.oam.dev/v1beta1","kind":"ResourceTracker","metadata":{"name":"shop-team-a"},"spec":{"type":"root"}}`)
	parts, err = compositionParts(context.Background(), compositionClient(t, rt), shopKey)
	require.NoError(t, err)
	require.Empty(t, parts)
}

func planSecret(data map[string]string) *corev1.Secret {
	s := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "shop-composition-plan", Namespace: "team-a"}, Data: map[string][]byte{}}
	for k, v := range data {
		s.Data[k] = []byte(v)
	}
	return s
}

const heldDB = `{"component":"orders","cluster":"local","approved":"0000000000000000","planned":"ea6bc72b693bc54d",
	"changes":[{"path":"orders/db","type":"dbaas-database","action":"update","fields":["size"],
	"calls":[{"method":"PATCH","url":"https://db.example.com/databases/db-1"}]}],
	"waiting":["orders/db: what follows needs the API's answer to the change, known after apply"]}`

// The held plans are read from the Application's plan Secret, in order.
func TestCompositionPlansFromTheSecret(t *testing.T) {
	cli := compositionClient(t, planSecret(map[string]string{
		"orders.local.json": heldDB,
		"cache.east.json":   `{"component":"cache","cluster":"east","approved":"","planned":"1111","changes":[{"path":"cache","type":"x","action":"create"}]}`,
	}))
	plans, err := compositionPlans(context.Background(), cli, shopKey)
	require.NoError(t, err)
	require.Len(t, plans, 2)
	require.Equal(t, "cache", plans[0].Component)
	require.Equal(t, apisv1.HeldCompositionPlan{Component: "orders", Cluster: "local", Approved: "0000000000000000", Planned: "ea6bc72b693bc54d",
		Changes: []apisv1.CompositionPlanChange{{Path: "orders/db", Type: "dbaas-database", Action: "update", Fields: []string{"size"},
			Calls: []apisv1.CompositionPlanCall{{Method: "PATCH", URL: "https://db.example.com/databases/db-1"}}}},
		Waiting: []string{"orders/db: what follows needs the API's answer to the change, known after apply"}}, plans[1])

	none, err := compositionPlans(context.Background(), compositionClient(t), shopKey)
	require.NoError(t, err)
	require.Empty(t, none)
}

// Approving writes the held plan's hash into the pin for its cluster, and
// keeps the pins of the component's other clusters.
func TestApproveCompositionPlan(t *testing.T) {
	ctx := context.Background()
	app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "shop", Namespace: "team-a", Annotations: map[string]string{
		"plan.composition.oam.dev/orders": "east=2222,local=0000000000000000", "team": "orders"}}}
	cli := compositionClient(t, app, planSecret(map[string]string{"orders.local.json": heldDB}))
	require.NoError(t, approveCompositionPlan(ctx, cli, shopKey, "orders", "local", "ea6bc72b693bc54d"))
	got := &v1beta1.Application{}
	require.NoError(t, cli.Get(ctx, shopKey, got))
	require.Equal(t, "east=2222,local=ea6bc72b693bc54d", got.Annotations["plan.composition.oam.dev/orders"])
	require.Equal(t, "orders", got.Annotations["team"])
}

// Only the plan held now is approved: a hash the reviewer did not see, or
// a placement not held, is refused.
func TestApproveCompositionPlanRefusesWhatIsNotHeld(t *testing.T) {
	ctx := context.Background()
	app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "shop", Namespace: "team-a"}}
	cli := compositionClient(t, app, planSecret(map[string]string{"orders.local.json": heldDB}))
	require.ErrorIs(t, approveCompositionPlan(ctx, cli, shopKey, "orders", "local", "ffffffffffffffff"), bcode.ErrCompositionPlanChanged)
	require.ErrorIs(t, approveCompositionPlan(ctx, cli, shopKey, "orders", "east", "ea6bc72b693bc54d"), bcode.ErrCompositionPlanNotHeld)
	require.ErrorIs(t, approveCompositionPlan(ctx, compositionClient(t, app), shopKey, "orders", "local", "ea6bc72b693bc54d"), bcode.ErrCompositionPlanNotHeld)
}
