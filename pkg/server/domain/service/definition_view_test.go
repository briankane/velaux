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

	"github.com/stretchr/testify/require"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

func TestDefinitionsAreUnusableWhereTheProjectsViewLeavesThemOut(t *testing.T) {
	view := func(home, name string) unstructured.Unstructured {
		return unstructured.Unstructured{Object: map[string]interface{}{"spec": map[string]interface{}{"home": home, "name": name, "kind": "component"}}}
	}
	var asked []client.ListOption
	c := fake.NewClientBuilder().WithInterceptorFuncs(interceptor.Funcs{List: func(_ context.Context, _ client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
		asked = opts
		l := list.(*unstructured.UnstructuredList)
		lo := &client.ListOptions{}
		lo.ApplyOptions(opts)
		switch lo.Namespace {
		case "shop-dev":
			l.Items = []unstructured.Unstructured{view("vela-system", "webservice"), view("shop", "shop-api")}
		case "shop-prod":
			l.Items = []unstructured.Unstructured{view("vela-system", "webservice")}
		default:
			return errors.New("the server could not find the requested resource")
		}
		return nil
	}}).Build()
	defs := []*apisv1.DefinitionBase{{Name: "webservice", Namespace: "vela-system"}, {Name: "shop-api", Namespace: "shop"}, {Name: "k8s-objects", Namespace: "vela-system"}}

	rest := markUnusableByView(context.Background(), c, defs, []string{"shop-dev", "shop-prod", "plain"}, "component")
	require.Equal(t, []string{"plain"}, rest, "a namespace with no view is left to the restrictions")
	require.Empty(t, defs[0].UnusableIn)
	require.Equal(t, []string{"shop-prod"}, defs[1].UnusableIn)
	require.Equal(t, []string{"shop-dev", "shop-prod"}, defs[2].UnusableIn, "what no grant reaches")
	lo := &client.ListOptions{}
	lo.ApplyOptions(asked)
	require.Equal(t, "vela.oam.dev/kind=component", lo.LabelSelector.String(), "the view is listed by kind")
}
