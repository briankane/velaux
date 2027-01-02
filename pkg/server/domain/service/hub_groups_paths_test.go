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
	"k8s.io/apiserver/pkg/endpoints/request"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	apiserverutils "github.com/kubevela/velaux/pkg/server/utils"
)

// A request in a project and one about a removal both reach the hub without the groups Kubernetes and KubeVela keep.
func TestNoPathHandsTheHubAKeptGroup(t *testing.T) {
	require.NoError(t, features.APIServerMutableFeatureGate.Set(string(features.APIServerEnableImpersonation)+"=true"))
	tctx, _, ts := tenantHub(t)
	user := &model.User{Name: "grace"}
	user.SetSignInGroups([]string{"web-leads", "system:masters", "kubevela:ux:admin", "vela:admins"})
	require.NoError(t, ts.Add(tctx, user))
	ctx := context.WithValue(context.Background(), &apisv1.CtxKeyUser, user.Name)

	themselves, err := (&operationServiceImpl{Store: ts}).themselves(ctx)
	require.NoError(t, err)
	for name, acting := range map[string]context.Context{
		"in a project":    apiserverutils.ContextWithUserInfo((&rbacServiceImpl{Store: ts}).actingIn(ctx, user, "web", nil)),
		"about a removal": themselves,
	} {
		who, ok := request.UserFrom(acting)
		require.True(t, ok, name)
		require.Contains(t, who.GetGroups(), "web-leads", name)
		require.NotContains(t, who.GetGroups(), "system:masters", name)
		require.NotContains(t, who.GetGroups(), "vela:admins", name)
	}
}
