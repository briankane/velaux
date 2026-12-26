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
	"testing"

	"github.com/stretchr/testify/require"
	authorizationv1 "k8s.io/api/authorization/v1"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
)

func TestProjectRolesAreAskedOfKubernetes(t *testing.T) {
	ctx, c, s := migrated(t)
	held := theProject(t, c, "shop")
	held.Status = v1alpha1.ProjectStatus{Namespace: "migrated-shop", Phase: v1alpha1.NamespaceReady}
	for _, e := range []string{"dev", "prod"} {
		held.Status.Environments = append(held.Status.Environments, v1alpha1.EnvironmentStatus{Name: e, Namespace: "shop-" + e, Phase: v1alpha1.NamespaceReady})
	}
	require.NoError(t, c.Update(ctx, held))
	write := []authorizationv1.ResourceRule{{Verbs: []string{"create", "list"}, APIGroups: []string{"core.oam.dev"}, Resources: []string{"applications"}}}
	read := []authorizationv1.ResourceRule{{Verbs: []string{"list"}, APIGroups: []string{"core.oam.dev"}, Resources: []string{"applications"}}}
	asked := 0
	s.Asker = &Asker{Rules: func(_ context.Context, user string, groups []string, ns string) ([]authorizationv1.ResourceRule, error) {
		asked++
		switch {
		case user == "bob" && ns == "shop-prod":
			return read, nil
		case user == "bob" && ns == "shop-dev":
			return write, nil
		case len(groups) == 1 && groups[0] == "shop-devs" && ns == "shop-dev":
			return write, nil
		case user == "ops" && ns == "shop-prod":
			return append(read, authorizationv1.ResourceRule{Verbs: []string{"create"}, APIGroups: []string{"core.oam.dev"}, Resources: []string{"operations"}}), nil
		}
		return nil, nil
	}}

	roles, err := s.ProjectRoles(ctx, "bob", nil, "shop")
	require.NoError(t, err)
	require.Equal(t, []string{"app-developer", "deployer"}, roles, "the highest role in any env, and the custom roles VelaUX keeps")
	n := asked
	_, err = s.ProjectRoles(ctx, "bob", nil, "shop")
	require.NoError(t, err)
	require.Equal(t, n, asked, "answers are kept a moment")

	roles, err = s.ProjectRoles(ctx, "dan", []string{"shop-devs"}, "shop")
	require.NoError(t, err)
	require.Equal(t, []string{"app-developer"}, roles, "a group member no VelaUX record names")

	roles, err = s.ProjectRoles(ctx, "ann", nil, "shop")
	require.NoError(t, err)
	require.Empty(t, roles, "a member Kubernetes allows nothing has no role, whatever the project lists")

	roles, err = s.ProjectRoles(ctx, "ops", nil, "shop")
	require.NoError(t, err)
	require.Equal(t, []string{"project-operator"}, roles, "who may run Operations and change nothing else")

	roles, err = s.ProjectRoles(ctx, "bob", nil, "nowhere")
	require.NoError(t, err)
	require.Empty(t, roles)
}
