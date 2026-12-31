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
	"testing"

	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/service"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

type restarts struct {
	service.OperationService
	asked []v2alpha1.OperationTarget
	// upgrades are the Tenants whose upgrades were asked for again.
	upgrades []string
	err      error
}

func (r *restarts) RestartUpgrade(_ context.Context, tenant string) error {
	r.upgrades = append(r.upgrades, tenant)
	return r.err
}

func (r *restarts) RestartRemoval(_ context.Context, target v2alpha1.OperationTarget) error {
	r.asked = append(r.asked, target)
	return r.err
}

// Whoever leads the Tenant above may restart a removal or an upgrade without being let open the Tenant.
func TestARemovalOrAnUpgradeIsRestartedByWhoCannotOpenTheTenant(t *testing.T) {
	withSessions(t, parsingSessions{})
	c := fake.NewClientBuilder().WithScheme(common.Scheme).Build()
	ds, err := kubeapi.New(context.Background(), datastore.Config{Database: "kubevela"}, c)
	require.NoError(t, err)
	store := &tenancy.Store{DataStore: ds, Client: c}
	require.NoError(t, store.Add(context.Background(), &model.User{Name: "admin"}))
	ops := &restarts{}
	ws := (&tenantSettings{Store: store, OperationService: ops}).GetWebServiceRoute()

	code, body := callRoute(t, ws, http.MethodPost, "/api/v1/tenant_settings/acme/removal/restart")
	require.Equal(t, http.StatusOK, code, body)
	code, body = callRoute(t, ws, http.MethodPost, "/api/v1/tenant_settings/acme/removal/restart?project=shop")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, []v2alpha1.OperationTarget{{Kind: v2alpha1.OperationTargetTenant, Name: "acme"},
		{Kind: v2alpha1.OperationTargetProject, Tenant: "acme", Name: "shop"}}, ops.asked)

	code, body = callRoute(t, ws, http.MethodPost, "/api/v1/tenant_settings/acme/upgrade/restart")
	require.Equal(t, http.StatusOK, code, body)
	require.Equal(t, []string{"acme"}, ops.upgrades)

	ops.err = bcode.ErrUpgradeNotYours
	code, body = callRoute(t, ws, http.MethodPost, "/api/v1/tenant_settings/acme/upgrade/restart")
	require.Equal(t, http.StatusForbidden, code, body)
	require.Contains(t, body, "33011")

	ops.err = bcode.ErrRemovalNotYours
	code, body = callRoute(t, ws, http.MethodPost, "/api/v1/tenant_settings/acme/removal/restart")
	require.Equal(t, http.StatusForbidden, code, body)
	require.Contains(t, body, "33009")
}
