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

package hubidentity

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/kubevela/velaux/pkg/server/domain/model"
)

func listed(t *testing.T, raw string) {
	t.Helper()
	c, err := Parse(raw)
	require.NoError(t, err)
	was, only := Connectors, RecordOnly
	Connectors, RecordOnly = c.Connectors, c.RecordOnly
	t.Cleanup(func() { Connectors, RecordOnly = was, only })
}

func TestTheNameTheHubKnows(t *testing.T) {
	listed(t, `{"connectors":{"corp":{"usernameClaim":"email","usernamePrefix":"oidc:"},"raw":{"usernameClaim":"preferred_username"},"id":{"usernameClaim":"sub"}}}`)
	ann := Claims{Email: "ann@acme.com", EmailVerified: true, PreferredUsername: "ann", UserID: "42"}
	unverified := ann
	unverified.EmailVerified = false
	for name, c := range map[string]struct {
		connector string
		claims    Claims
		want      string
	}{
		"an email, with the prefix":     {"corp", ann, "oidc:ann@acme.com"},
		"an email nobody has verified":  {"corp", unverified, ""},
		"a username":                    {"raw", ann, "ann"},
		"an ID":                         {"id", ann, "42"},
		"a connector the hub knows not": {"github", ann, ""},
		"no claim":                      {"raw", Claims{}, ""},
	} {
		got, err := Name(c.connector, c.claims)
		require.NoError(t, err, name)
		require.Equal(t, c.want, got, name)
	}
	for _, name := range []string{"system:admin", "system:serviceaccount:vela-system:x", "kubevela:ux:server", "vela:project"} {
		_, err := Name("raw", Claims{PreferredUsername: name})
		require.ErrorIs(t, err, ErrReserved, name)
	}
}

func TestOnlyASessionThroughTheConnectorIsTheHubsUser(t *testing.T) {
	listed(t, `{"connectors":{"corp":{"usernameClaim":"email","usernamePrefix":"oidc:","groupsPrefix":"oidc:"},"other":{"usernameClaim":"sub"}}}`)
	u := &model.User{Name: "sso-1", HubName: "oidc:ann", HubNameVia: "corp", Groups: []string{"leads"}}
	name, groups := Of(u, "corp")
	require.Equal(t, "oidc:ann", name)
	require.Equal(t, []string{"oidc:leads"}, groups)
	for _, via := range []string{"", "local", "other", "github"} {
		name, groups = Of(u, via)
		require.Equal(t, "sso-1", name, via)
		require.Equal(t, []string{"leads"}, groups, via)
	}
	Connectors["bare"] = Connector{UsernameClaim: "sub"}
	_, groups = Of(&model.User{Name: "sso-1", HubName: "7", HubNameVia: "bare", Groups: []string{"system:masters", "kubevela:ux:admin", "leads"}}, "bare")
	require.Equal(t, []string{"leads"}, groups, "a provider cannot put anybody in the hub's own groups")
	Connectors = nil
	name, _ = Of(u, "corp")
	require.Equal(t, "sso-1", name, "the setting was taken away")
}

func TestNamesMayBeKeptBeforeTheyAreUsed(t *testing.T) {
	listed(t, `{"recordOnly":true,"connectors":{"corp":{"usernameClaim":"email"}}}`)
	name, err := Name("corp", Claims{Email: "ann@acme.com", EmailVerified: true})
	require.NoError(t, err)
	require.Equal(t, "ann@acme.com", name)
	name, _ = Of(&model.User{Name: "sso-1", HubName: name, HubNameVia: "corp"}, "corp")
	require.Equal(t, "sso-1", name)
	require.False(t, Active())
}

func TestParseRefusesWhatItWouldPassOver(t *testing.T) {
	for _, raw := range []string{`{`, `{"connector":{}}`, `{"connectors":{"corp":{}}}`, `{"connectors":{"corp":{"usernameClaim":"name"}}}`,
		`{"connectors":{"corp":{"usernameClaim":"email","prefix":"x"}}}`, `{"connectors":{"local":{"usernameClaim":"email"}}}`} {
		_, err := Parse(raw)
		require.Error(t, err, raw)
	}
	c, err := Parse("")
	require.NoError(t, err)
	require.Empty(t, c)
}
