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

package utils

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apiserver/pkg/endpoints/request"

	"github.com/kubevela/velaux/pkg/features"
)

func TestVelaUXActsUnderTheNameTheHubKnows(t *testing.T) {
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true"))
	actsAs := func(ctx context.Context) (string, []string) {
		u, ok := request.UserFrom(ContextWithUserInfo(ctx))
		require.True(t, ok)
		return u.GetName(), u.GetGroups()
	}
	ctx := WithProject(WithUsername(context.Background(), "sso-1"), "shop")
	name, _ := actsAs(ctx)
	require.Equal(t, "sso-1", name)
	name, groups := actsAs(WithOwnGroups(WithHubName(ctx, "oidc:ann"), []string{"oidc:leads"}))
	require.Equal(t, "oidc:ann", name)
	require.Equal(t, []string{"oidc:leads", "system:authenticated"}, groups)
	own, _ := UsernameFrom(WithHubName(ctx, "oidc:ann"))
	require.Equal(t, "sso-1", own, "VelaUX's own records keep VelaUX's name")
}
