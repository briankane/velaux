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

	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
)

type syncOnlyRBAC struct{ RBACService }

func (syncOnlyRBAC) SyncDefaultRoleAndUsersForProject(context.Context, *model.Project) error {
	return nil
}

func TestTheFirstAdminClaimsOnlyProjectsWithNoOwner(t *testing.T) {
	ctx := context.Background()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common.Scheme).Build())
	require.NoError(t, err)
	require.NoError(t, ds.Add(ctx, &model.Project{Name: "shop", Owner: "ann"}))
	require.NoError(t, ds.Add(ctx, &model.Project{Name: "orphan"}))

	u := &userServiceImpl{Store: ds, RbacService: syncOnlyRBAC{}}
	require.NoError(t, u.InitDefaultProjectEnvTarget(ctx, "default", "admin"))

	shop, orphan := &model.Project{Name: "shop"}, &model.Project{Name: "orphan"}
	require.NoError(t, ds.Get(ctx, shop))
	require.NoError(t, ds.Get(ctx, orphan))
	require.Equal(t, "ann", shop.Owner, "a project with an owner keeps it")
	require.Equal(t, "admin", orphan.Owner)
}

func TestAProjectsBuiltInRolesComeBackBesideACustomOne(t *testing.T) {
	ctx := context.Background()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common.Scheme).Build())
	require.NoError(t, err)
	p := &rbacServiceImpl{Store: ds}
	require.NoError(t, p.SyncDefaultRoleAndUsersForProject(ctx, &model.Project{Name: "shop"}))
	require.NoError(t, ds.Delete(ctx, &model.Role{Name: "project-viewer", Project: "shop"}))
	require.NoError(t, ds.Add(ctx, &model.Role{Name: "deployer", Project: "shop", Permissions: []string{"app-management"}}))

	require.NoError(t, p.ensureProjectRoles(ctx, "shop"))
	viewer := &model.Role{Name: "project-viewer", Project: "shop"}
	require.NoError(t, ds.Get(ctx, viewer), "the built-in role is back though a custom one exists")
	require.NotEmpty(t, viewer.Permissions)
}

// A project VelaUX gave its roles before there was an operator's has neither that role nor its permission.
func TestAProjectGetsTheOperatorsRole(t *testing.T) {
	ctx := context.Background()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common.Scheme).Build())
	require.NoError(t, err)
	p := &rbacServiceImpl{Store: ds}
	require.NoError(t, p.SyncDefaultRoleAndUsersForProject(ctx, &model.Project{Name: "shop"}))
	require.NoError(t, ds.Delete(ctx, &model.Role{Name: "project-operator", Project: "shop"}))
	require.NoError(t, ds.Delete(ctx, &model.Permission{Name: permOperationManagement, Project: "shop"}))

	require.NoError(t, p.ensureProjectRoles(ctx, "shop"))
	operator := &model.Role{Name: "project-operator", Project: "shop"}
	require.NoError(t, ds.Get(ctx, operator))
	perms, err := p.listPermPolices(ctx, "shop", operator.Permissions)
	require.NoError(t, err)
	require.Len(t, perms, len(operator.Permissions), "every permission its role names")

	may := func(resource string, action string) bool {
		ra := &RequestResourceAction{}
		ra.SetResourceWithName(resource, func(string) string { return "shop" })
		ra.SetActions([]string{action})
		return ra.Match(perms)
	}
	for _, action := range []string{"create", "approve", "restart", "detail"} {
		require.True(t, may("project:{projectName}/application:{appName}/operation:{operationName}", action), action)
	}
	require.True(t, may("project:{projectName}/application:{appName}", "detail"))
	require.False(t, may("project:{projectName}/application:{appName}", "deploy"))
	require.False(t, may("project:{projectName}/application:{appName}/component:{compName}", "update"))
}

// A first write cut short leaves permissions and no roles, or some of each.
func TestAProjectsRolesAreFinishedWhenTheFirstWriteWasCutShort(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	p := &rbacServiceImpl{Store: ds}
	require.NoError(t, ds.Add(ctx, &model.Permission{Name: permAppView, Project: "shop", Resources: []string{"project:shop/application:*"}, Actions: []string{"list"}}))

	require.NoError(t, p.ensureProjectRoles(ctx, "shop"))
	n, err := ds.Count(ctx, &model.Role{Project: "shop"}, nil)
	require.NoError(t, err)
	require.Equal(t, int64(4), n)
	perms, err := p.listPermPolices(ctx, "shop", builtInProjectRoles("shop")[0].Permissions)
	require.NoError(t, err)
	require.Len(t, perms, len(builtInProjectRoles("shop")[0].Permissions), "every permission its role names")
}

func TestAProjectsRolesAreWrittenThoughTheRequestIsGone(t *testing.T) {
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			return c.Create(ctx, obj, opts...)
		}}).Build()
	ds, err := kubeapi.New(context.Background(), datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	gone, cancel := context.WithCancel(context.Background())
	cancel()
	require.NoError(t, (&rbacServiceImpl{Store: ds}).ensureProjectRoles(gone, "shop"))
	n, err := ds.Count(context.Background(), &model.Role{Project: "shop"}, nil)
	require.NoError(t, err)
	require.Equal(t, int64(4), n)
}
