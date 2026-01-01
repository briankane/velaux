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
	"time"

	"github.com/stretchr/testify/require"

	"github.com/kubevela/velaux/pkg/server/domain/hubidentity"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func TestASignInKeepsTheNameTheHubKnows(t *testing.T) {
	hubidentity.Connectors = map[string]hubidentity.Connector{"corp": {UsernameClaim: "email", UsernamePrefix: "oidc:"}, "bare": {UsernameClaim: "preferred_username"}}
	t.Cleanup(func() { hubidentity.Connectors = nil })
	ctx := context.Background()
	s := newSignIns(t)
	signIn := func(claims dexClaims) (*model.User, error) {
		base, err := s.dex(claims).login(ctx)
		if err != nil {
			return nil, err
		}
		u, err := s.users.GetUser(ctx, base.Name)
		require.NoError(t, err)
		return u, nil
	}
	ann := dexClaims{Email: "ann@acme.com", EmailVerified: true, Sub: dexSubject("1", "corp")}
	u, err := signIn(ann)
	require.NoError(t, err)
	require.Equal(t, "oidc:ann@acme.com", u.HubName)
	require.Equal(t, "corp", u.HubNameVia)

	// The same person through a connector the hub does not know keeps the name, which that session does not use.
	u, err = signIn(dexClaims{Email: "ann@acme.com", EmailVerified: true, Sub: dexSubject("9", "github")})
	require.NoError(t, err)
	require.Equal(t, "oidc:ann@acme.com", u.HubName)
	name, _ := hubidentity.Of(u, "github")
	require.Equal(t, u.Name, name)

	ann.EmailVerified = false
	u, err = signIn(ann)
	require.NoError(t, err)
	require.Empty(t, u.HubName, "an email no longer verified names nobody")

	ann.EmailVerified = true
	_, err = signIn(ann)
	require.NoError(t, err)
	_, err = signIn(dexClaims{Email: "eve@acme.com", PreferredUsername: "oidc:ann@acme.com", Sub: dexSubject("2", "bare")})
	require.ErrorIs(t, err, bcode.ErrHubNameTaken)
	_, err = signIn(dexClaims{Email: "eve@acme.com", PreferredUsername: "system:admin", Sub: dexSubject("2", "bare")})
	require.ErrorIs(t, err, bcode.ErrHubNameReserved)
}

func TestASessionKeepsItsConnectorThroughARefresh(t *testing.T) {
	ctx := context.Background()
	s := newSignIns(t)
	h := s.dex(dexClaims{Email: "ann@acme.com", Sub: dexSubject("1", "corp")})
	base, err := h.login(ctx)
	require.NoError(t, err)
	require.Equal(t, "corp", h.connector())
	require.Empty(t, s.dex(dexClaims{Sub: dexSubject("1", "local")}).connector(), "Dex's own passwords are no connector")

	_, refresh, err := s.auth.issueTokens(&model.User{Name: base.Name}, session{via: h.via(), connector: h.connector(), signedInAt: time.Now().Unix()})
	require.NoError(t, err)
	res, err := s.auth.RefreshToken(ctx, refresh)
	require.NoError(t, err)
	for _, tok := range []string{res.AccessToken, res.RefreshToken} {
		claims, err := ParseToken(tok)
		require.NoError(t, err)
		require.Equal(t, "corp", claims.Connector)
	}
}
