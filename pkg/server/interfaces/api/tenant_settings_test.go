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

package api

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/chart/charttest"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
)

// The hub knows VelaUX's admins by their group, not by name, so a Tenant is written in it for them alone.
func TestTenantsAreWrittenInTheAdminGroupForPlatformAdminsOnly(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	var user string
	var groups []string
	ts := &tenancy.Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c, Allowed: func(string, string, string) bool { return true },
		As: func(u string, g []string) (client.Client, error) {
			user, groups = u, g
			return c, nil
		}}
	require.NoError(t, ts.Add(ctx, &model.User{Name: "ada", Groups: []string{"leads"}, UserRoles: []string{service.AdminRole}}))
	require.NoError(t, ts.Add(ctx, &model.User{Name: "cat", Groups: []string{"leads"}, UserRoles: []string{"cluster-viewer"}}))
	create := func(ctx context.Context, who, tenant string) {
		user, groups = "", nil
		r := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"name":"`+tenant+`"}`))
		r.Header.Set("Content-Type", restful.MIME_JSON)
		res := restful.NewResponse(httptest.NewRecorder())
		res.SetRequestAccepts(restful.MIME_JSON)
		(&tenantSettings{Store: ts}).createTop(restful.NewRequest(r.WithContext(context.WithValue(ctx, &apis.CtxKeyUser, who))), res)
		require.Equal(t, who, user, "always under the person's own name")
	}

	create(ctx, "ada", "one")
	require.Equal(t, []string{"leads", utils.UXAdminGroup}, groups)
	create(ctx, "cat", "two")
	require.Equal(t, []string{"leads"}, groups)
	create(service.WithPortalCeiling(ctx, service.PortalCeilingProject), "ada", "three")
	require.Equal(t, []string{"leads"}, groups, "a portal's ceiling holds an admin on these pages too")

	stored := &model.User{Name: "ada"}
	require.NoError(t, ts.Get(ctx, stored))
	require.Equal(t, []string{"leads"}, stored.Groups)
}

func TestSessionsAreAskedForWithoutTheAdminGroup(t *testing.T) {
	ctx := context.WithValue(context.Background(), &apis.CtxKeyUser, "ada")
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	ts := &tenancy.Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c, Sessions: &tenancy.Sessions{}}
	require.NoError(t, ts.Add(ctx, &model.User{Name: "ada", Groups: []string{"leads"}, UserRoles: []string{service.AdminRole}}))
	_, u, err := (&session{Store: ts}).who(restful.NewRequest(httptest.NewRequest(http.MethodGet, "/", nil).WithContext(ctx)))
	require.NoError(t, err)
	require.Equal(t, []string{"leads"}, u.Groups, "an admin assumes a role, and approves one, only as themselves")
}

func TestTheTenantPagesAskTheHubInNoGroupItWasNotGiven(t *testing.T) {
	ctx := context.Background()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	ts := &tenancy.Store{DataStore: ds, Client: charttest.AsInstalled(t, c), Admin: c, Sessions: &tenancy.Sessions{}}
	eve := &model.User{Name: "eve"}
	eve.SetSignInGroups([]string{"leads", "system:masters"})
	eve.SetScimGroups([]string{"from-the-portal"})
	require.NoError(t, ts.Add(ctx, eve))
	req := restful.NewRequest(httptest.NewRequest("GET", "/", nil).WithContext(context.WithValue(ctx, &apis.CtxKeyUser, "eve")))

	_, u, err := (&tenantSettings{Store: ts}).who(req)
	require.NoError(t, err)
	require.Equal(t, []string{"leads"}, u.Groups)
	_, u, err = (&session{Store: ts}).who(req)
	require.NoError(t, err)
	require.Equal(t, []string{"leads"}, u.Groups)
}
