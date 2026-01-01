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
	"testing"

	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/roles"
)

func TestWhoMayInstallATemplate(t *testing.T) {
	const redis, data = "vela:templates:vela-system.redis", "vela:templates:category:database"
	templates = []roles.ApplicationTemplate{{Namespace: "vela-system", Name: "redis", Category: "database"}, {Namespace: "vela-system", Name: "preview"}}
	defer func() { templates = nil }()
	ctx, s := generated(t, roles.FreshInstall())
	may := func(name string) TemplateInstallers {
		t.Helper()
		all, err := s.TemplateInstallers(ctx)
		require.NoError(t, err)
		return all(name)
	}
	names := func(in TemplateInstallers) (out []string) {
		for _, x := range in.Tenants {
			out = append(out, x.Name)
		}
		return out
	}
	require.Empty(t, may("redis"), "nobody has it to begin with")

	a, _ := accessAt(t, ctx, s, "retail", ScopeTenant, "")
	require.NoError(t, tick(ctx, s, "retail", ScopeTenant, "", a.Ticked, append(a.Ticked, data)...))
	require.Contains(t, names(may("redis")), "retail", "through its category")
	require.Empty(t, may("preview"))

	limit, _ := accessAt(t, ctx, s, "retail", ScopeLimit, "")
	require.NoError(t, tick(ctx, s, "retail", ScopeLimit, "", limit.Ticked, aws))
	require.NotContains(t, names(may("redis")), "retail", "its limit takes away what it was given")

	acmes := tenantOf(t, ctx, s, "acme")
	acmes.Spec.Grants = append(acmes.Spec.Grants, roles.RoleTemplatesAll)
	require.NoError(t, s.Client.Update(ctx, acmes))
	require.Contains(t, names(may("preview")), "acme")
	require.Contains(t, names(may("preview")), "blog", "a Tenant gets what those above it give")
	require.False(t, may("preview").Everyone)

	list := &v1alpha1.ProjectList{}
	require.NoError(t, s.Client.List(ctx, list, client.InNamespace("vela-tenant-retail")))
	require.NotEmpty(t, list.Items)
	p := &list.Items[0]
	p.Spec.Grants = append(p.Spec.Grants, redis)
	require.NoError(t, s.Client.Update(ctx, p))
	require.Empty(t, may("redis").Projects, "the limit holds for a project as well")
}
