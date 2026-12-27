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
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

// compositionClient is a fake cluster holding the shop Application and objs.
func compositionClient(t *testing.T, objs ...client.Object) client.Client {
	t.Helper()
	s := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(s))
	require.NoError(t, v1beta1.AddToScheme(s))
	app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: shopKey.Namespace, Name: shopKey.Name}}
	return fake.NewClientBuilder().WithScheme(s).WithObjects(append(objs, app)...).Build()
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
	rt := tracker(t, `{"apiVersion":"core.oam.dev/v1beta1","kind":"ResourceTracker","metadata":{"name":"shop-team-a","labels":{"app.oam.dev/name":"shop","app.oam.dev/namespace":"team-a"}},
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

// No Application, no tracker, or one from a KubeVela without compositions,
// has no parts.
func TestCompositionPartsWithoutCompositions(t *testing.T) {
	parts, err := compositionParts(context.Background(), compositionClient(t), types.NamespacedName{Namespace: "team-a", Name: "gone"})
	require.NoError(t, err)
	require.Empty(t, parts)
	parts, err = compositionParts(context.Background(), compositionClient(t), shopKey)
	require.NoError(t, err)
	require.Empty(t, parts)
	rt := tracker(t, `{"apiVersion":"core.oam.dev/v1beta1","kind":"ResourceTracker","metadata":{"name":"shop-team-a","labels":{"app.oam.dev/name":"shop","app.oam.dev/namespace":"team-a"}},"spec":{"type":"root"}}`)
	parts, err = compositionParts(context.Background(), compositionClient(t, rt), shopKey)
	require.NoError(t, err)
	require.Empty(t, parts)
}
