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

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func hubJoiner(idp *fakeIdP) apisv1.TokenIntegration {
	return apisv1.TokenIntegration{
		Name: "ci", Type: model.TokenIntegrationGitHub, Issuer: idp.URL, Audience: "api://velaux",
		Rules: []apisv1.TokenRule{{
			Claims:      []apisv1.ClaimMatch{{Claim: "repository", Op: model.ClaimEquals, Value: "acme/platform"}},
			Account:     "hub-joiner",
			Permissions: []string{"hubs-join"},
		}},
	}
}

func TestAnInstallDeclaresWhoMayMintJoinTokens(t *testing.T) {
	ctx := context.Background()
	idp := newIdP(t)
	_, store := serviceKeys(t)
	require.NoError(t, (&permissionSetServiceImpl{Store: store}).Init(ctx), "the built-in sets, as at every start")
	svc := &tokenIntegrationServiceImpl{Store: store, Portal: true}

	require.NoError(t, svc.ApplyInstalled(ctx, []apisv1.TokenIntegration{hubJoiner(idp)}))

	account := &model.User{Name: "hub-joiner"}
	require.NoError(t, store.Get(ctx, account), "the install makes the account its rule acts as")
	assert.True(t, account.Service)
	assert.True(t, account.Installed)

	in, err := svc.SignIn(ctx, idp.token(t, gh("acme/platform", "refs/heads/main")))
	require.NoError(t, err)
	assert.Equal(t, "hub-joiner", in.Account)
	assert.Equal(t, []string{"hubs-join"}, in.Permissions)

	user := &model.User{Name: "hub-joiner"}
	require.NoError(t, store.Get(ctx, user))
	perms, err := grantedPermissions(ctx, store, user, "", true)
	require.NoError(t, err)
	require.Len(t, perms, 1, "the account itself holds what its tokens may do, as a key's creator must")
	assert.Equal(t, []string{"hub:*"}, perms[0].Resources)
	assert.Equal(t, []string{"join"}, perms[0].Actions)

	got, err := svc.GetTokenIntegration(ctx, "ci")
	require.NoError(t, err)
	assert.True(t, got.Installed)
}

func TestApplyingTheSameInstallAgainChangesNothing(t *testing.T) {
	ctx := context.Background()
	idp := newIdP(t)
	_, store := serviceKeys(t)
	svc := &tokenIntegrationServiceImpl{Store: store, Portal: true}
	require.NoError(t, svc.ApplyInstalled(ctx, []apisv1.TokenIntegration{hubJoiner(idp)}))
	require.NoError(t, svc.ApplyInstalled(ctx, []apisv1.TokenIntegration{hubJoiner(idp)}), "every replica applies it at every start")

	_, err := svc.SignIn(ctx, idp.token(t, gh("acme/platform", "refs/heads/main")))
	require.NoError(t, err)
	grants, err := listGrants(ctx, store, "")
	require.NoError(t, err)
	assert.Len(t, grants, 1)
}

func TestAnInstalledIntegrationIsChangedOnlyByTheInstall(t *testing.T) {
	ctx := context.Background()
	idp := newIdP(t)
	_, store := serviceKeys(t)
	svc := &tokenIntegrationServiceImpl{Store: store, Portal: true}
	require.NoError(t, svc.ApplyInstalled(ctx, []apisv1.TokenIntegration{hubJoiner(idp)}))

	changed := hubJoiner(idp)
	changed.Audience = "api://elsewhere"
	_, err := svc.UpdateTokenIntegration(ctx, "ci", changed)
	assert.Equal(t, bcode.ErrTokenIntegrationInstalled, err)
	assert.Equal(t, bcode.ErrTokenIntegrationInstalled, svc.DeleteTokenIntegration(ctx, "ci"))
}

func TestAnIntegrationDroppedFromTheInstallGoes(t *testing.T) {
	ctx := context.Background()
	idp := newIdP(t)
	svc, store := githubLike(t, idp)
	require.NoError(t, svc.ApplyInstalled(ctx, []apisv1.TokenIntegration{hubJoiner(idp)}))

	require.NoError(t, svc.ApplyInstalled(ctx, nil))

	_, err := svc.GetTokenIntegration(ctx, "ci")
	assert.Equal(t, bcode.ErrTokenIntegrationNotFound, err)
	account := &model.User{Name: "hub-joiner"}
	require.NoError(t, store.Get(ctx, account), "kept, for what it did")
	assert.True(t, account.Disabled)
	grants, err := listGrants(ctx, store, "")
	require.NoError(t, err)
	assert.Empty(t, grants)
	_, err = svc.GetTokenIntegration(ctx, "github")
	assert.NoError(t, err, "one made here is the install's to leave alone")
}

func TestAnInstallNeverTakesOverWhatWasMadeHere(t *testing.T) {
	ctx := context.Background()
	idp := newIdP(t)
	svc, store := githubLike(t, idp)
	taken := hubJoiner(idp)
	taken.Name = "github"
	people := hubJoiner(idp)
	people.Name, people.Rules[0].Account = "people", "admin"
	require.NoError(t, store.Add(ctx, &model.User{Name: "admin"}))

	err := svc.ApplyInstalled(ctx, []apisv1.TokenIntegration{taken, people, hubJoiner(idp)})
	require.Error(t, err)
	assert.Contains(t, err.Error(), `"github" was made here`)
	assert.Contains(t, err.Error(), `"admin" is not a service account`)

	got, err := svc.GetTokenIntegration(ctx, "github")
	require.NoError(t, err)
	assert.False(t, got.Installed)
	_, err = svc.GetTokenIntegration(ctx, "ci")
	assert.NoError(t, err, "the rest of the install still applies")
}

func TestTheFirstAdminCanStillBeSetUpBesideTheInstallsAccounts(t *testing.T) {
	ctx := context.Background()
	s := newSignIns(t)
	require.NoError(t, s.store.Add(ctx, &model.User{Name: "hub-joiner", Service: true, Installed: true}))

	configured, err := s.users.AdminConfigured(ctx)
	require.NoError(t, err)
	assert.False(t, configured.Configured, "a service account is no admin: nobody could set one up")
}
