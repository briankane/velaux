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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func catalogGrants(t *testing.T) (*permissionSetServiceImpl, datastore.DataStore) {
	t.Helper()
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).Build()
	store, err := kubeapi.New(context.Background(), datastore.Config{Database: "kubevela"}, cli)
	require.NoError(t, err)
	svc := &permissionSetServiceImpl{Store: store}
	require.NoError(t, svc.Init(context.Background()))
	return svc, store
}

func catalogReaderGrants(t *testing.T, svc *permissionSetServiceImpl) []*apisv1.PermissionSetGrant {
	t.Helper()
	grants, err := svc.ListGrants(context.Background(), "catalog-reader", "")
	require.NoError(t, err)
	return grants
}

// The install grants the portal's catalog account catalog-reader and
// schema-reader in every project, on the portal's service account alone.
func TestTheInstallGrantsThePortalsCatalogAccount(t *testing.T) {
	ctx := context.Background()
	svc, _ := catalogGrants(t)
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "backstage"))
	grants := catalogReaderGrants(t, svc)
	require.Len(t, grants, 1)
	g := grants[0]
	assert.Equal(t, apisv1.GrantSubject{Kind: model.GrantToServiceAccount, Name: "backstage"}, g.Subject)
	assert.Equal(t, model.AllProjects, g.Project)
	assert.Equal(t, installedCreator, g.Creator)

	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "backstage"))
	assert.Len(t, catalogReaderGrants(t, svc), 1, "kept, not made twice")

	schemas, err := svc.ListGrants(ctx, "schema-reader", "")
	require.NoError(t, err)
	require.Len(t, schemas, 1, "for the software templates")
	assert.Equal(t, apisv1.GrantSubject{Kind: model.GrantToServiceAccount, Name: "backstage"}, schemas[0].Subject)
	assert.Equal(t, model.AllProjects, schemas[0].Project)
	assert.True(t, schemas[0].Installed)
}

func TestARevokedInstallGrantComesBack(t *testing.T) {
	ctx := context.Background()
	svc, store := catalogGrants(t)
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "backstage"))
	id := catalogReaderGrants(t, svc)[0].ID
	assert.ErrorIs(t, svc.Revoke(ctx, "catalog-reader", id, ""), bcode.ErrGrantInstalled, "refused to the API")
	require.NoError(t, store.Delete(ctx, &model.PermissionSetGrant{ID: id}))
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "backstage"))
	assert.Len(t, catalogReaderGrants(t, svc), 1, "put back on the next pass")
}

func TestAnotherAccountTakesTheGrantsPlace(t *testing.T) {
	ctx := context.Background()
	svc, _ := catalogGrants(t)
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "backstage"))
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "catalog"))
	grants := catalogReaderGrants(t, svc)
	require.Len(t, grants, 1)
	assert.Equal(t, "catalog", grants[0].Subject.Name)

	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, ""))
	assert.Empty(t, catalogReaderGrants(t, svc), "unset, the install's grant goes")
	schemas, err := svc.ListGrants(ctx, "schema-reader", "")
	require.NoError(t, err)
	assert.Empty(t, schemas)
}

// A grant made by hand for the same account is the admin's and left alone.
func TestAGrantMadeByHandIsLeftAlone(t *testing.T) {
	ctx := context.Background()
	svc, _ := catalogGrants(t)
	_, err := svc.Grant(ctx, "catalog-reader", model.AllProjects, "admin", apisv1.GrantSubject{Kind: model.GrantToServiceAccount, Name: "backstage"})
	require.NoError(t, err)
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, ""))
	assert.Len(t, catalogReaderGrants(t, svc), 1)
}

// The token integrations' own pass never takes the catalog grant for one of theirs.
func TestTheInstalledIntegrationsLeaveTheCatalogGrant(t *testing.T) {
	ctx := context.Background()
	svc, store := catalogGrants(t)
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "backstage"))
	require.NoError(t, (&tokenIntegrationServiceImpl{Store: store}).installGrants(ctx, map[string]map[string]bool{}))
	assert.Len(t, catalogReaderGrants(t, svc), 1)
}

// The install's grant is listed as installed, so the UI offers no Revoke; one
// made by hand is not.
func TestTheInstallGrantIsListedAsInstalled(t *testing.T) {
	ctx := context.Background()
	svc, _ := catalogGrants(t)
	require.NoError(t, svc.KeepPortalCatalogGrant(ctx, "backstage"))
	_, err := svc.Grant(ctx, "catalog-reader", "shop", "admin", apisv1.GrantSubject{Kind: model.GrantToUser, Name: "dana"})
	require.NoError(t, err)
	installed := map[string]bool{}
	for _, g := range catalogReaderGrants(t, svc) {
		installed[g.Subject.Name] = g.Installed
	}
	assert.Equal(t, map[string]bool{"backstage": true, "dana": false}, installed)
}
