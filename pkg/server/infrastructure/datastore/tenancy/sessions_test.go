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
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	accessv1alpha1 "github.com/oam-dev/kubevela/apis/access.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/utils/common"
)

func TestASessionsTokenIsKeptUntilItEnds(t *testing.T) {
	s := &Sessions{}
	s.keep("ann", Session{Namespace: "shop-dev", Role: "developer", Name: "developer-x", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Minute), token: "t1"})
	s.keep("ann", Session{Namespace: "shop-prod", Role: "developer", Name: "developer-y", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(-time.Second), token: "t2"})
	s.keep("cat", Session{Namespace: "shop-dev", Role: "developer", Name: "developer-z", Phase: accessv1alpha1.SessionPending})

	tok, ok := s.Token("ann", "shop-dev")
	require.True(t, ok)
	require.Equal(t, "t1", tok)
	_, ok = s.Token("ann", "shop-prod")
	require.False(t, ok, "an expired session's token is never used")
	_, ok = s.Token("bob", "shop-dev")
	require.False(t, ok, "a session is its own person's")
	_, ok = s.Token("cat", "shop-dev")
	require.False(t, ok, "a session waiting for approval has no token yet")
	_, ok = s.session("cat", "shop-dev")
	require.True(t, ok, "but is kept until it is answered")
}

func TestForgetDropsOnlyThatPersonsAnswers(t *testing.T) {
	a := &Asker{cache: map[string]answer{"ann|g|shop": {role: "admin"}, "anna|g|shop": {role: "viewer"}}}
	a.Forget("ann")
	require.Equal(t, map[string]answer{"anna|g|shop": {role: "viewer"}}, a.cache)
}

// clusters-full and its like are asked for with no project picked, and count wherever the person then goes.
func TestRolesOverTheHub(t *testing.T) {
	ctx := context.Background()
	role := func(name string, spec accessv1alpha1.AccessRoleSpec) *accessv1alpha1.AccessRole {
		return &accessv1alpha1.AccessRole{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}, Spec: spec}
	}
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		role("clusters-full", accessv1alpha1.AccessRoleSpec{Grants: []string{"vela-clusters-operator"}, RequireReason: true, RequireApproval: &accessv1alpha1.Approval{Count: 1}}),
		role("not-sams", accessv1alpha1.AccessRoleSpec{Grants: []string{"vela-clusters-admin"}}),
		role("admin", accessv1alpha1.AccessRoleSpec{Role: "admin"}),
		role("publisher", accessv1alpha1.AccessRoleSpec{Grants: []string{"vela-templates-publisher"}, GrantScope: accessv1alpha1.GrantScopeNamespace}),
	).Build()
	s := &Sessions{Client: c, asUser: func(string, []string) (client.Client, error) {
		return interceptor.NewClient(c, interceptor.Funcs{Create: func(_ context.Context, _ client.WithWatch, o client.Object, _ ...client.CreateOption) error {
			r := o.(*authorizationv1.SelfSubjectAccessReview)
			r.Status.Allowed = r.Spec.ResourceAttributes.Name != "not-sams"
			return nil
		}}), nil
	}}
	roles, err := s.Assumable(ctx, "sam", nil, HubRoles)
	require.NoError(t, err)
	require.Len(t, roles, 1, "the namespace's own roles are its project's")
	require.Equal(t, "clusters-full", roles[0].Name)
	require.True(t, roles[0].RequireReason && roles[0].RequireApproval)

	s.keep("sam", Session{Namespace: "vela-system", Role: "clusters-full", hub: true, token: "tok", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Hour)})
	tok, ok := s.HubToken("sam")
	require.True(t, ok)
	require.Equal(t, "tok", tok)
	_, ok = s.Token("sam", "vela-system")
	require.False(t, ok, "what they may do in the namespace stays their own")
	for _, project := range []string{HubRoles, "shop"} {
		open, err := s.Open(ctx, "sam", project)
		require.NoError(t, err)
		require.Len(t, open, 1, project)
	}

	s.keep("kit", Session{Namespace: "vela-system", Role: "admin", token: "tok", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Hour)})
	_, ok = s.HubToken("kit")
	require.False(t, ok, "a role in the namespace is not one over the hub")
	open, err := s.Open(ctx, "kit", "shop")
	require.NoError(t, err)
	require.Empty(t, open)
}
