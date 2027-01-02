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
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	authorizationv1 "k8s.io/api/authorization/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	accessv1alpha1 "github.com/oam-dev/kubevela/apis/access.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/chart/charttest"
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
		&accessv1alpha1.AccessSession{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "clusters-full-x"},
			Status: accessv1alpha1.AccessSessionStatus{Phase: accessv1alpha1.SessionOpen}},
	).Build()
	s := &Sessions{Client: charttest.AsInstalled(t, c), As: func(string, []string) (client.Client, error) {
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

	s.keep("sam", Session{Namespace: "vela-system", Role: "clusters-full", Name: "clusters-full-x", hub: true, token: "tok", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Hour)})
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

// A session may be ended with the CLI, revoked by an admin or deleted, none of which passes through VelaUX.
func TestASessionGoneFromTheHubIsDropped(t *testing.T) {
	ctx := context.Background()
	at := func(name string, phase accessv1alpha1.SessionPhase) client.Object {
		return &accessv1alpha1.AccessSession{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}, Status: accessv1alpha1.AccessSessionStatus{Phase: phase}}
	}
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(at("open", accessv1alpha1.SessionOpen),
		at("ended", accessv1alpha1.SessionEnded), at("expired", accessv1alpha1.SessionExpired)).Build()
	for _, phase := range []accessv1alpha1.SessionPhase{accessv1alpha1.SessionOpen, accessv1alpha1.SessionPending} {
		for _, name := range []string{"ended", "expired", "deleted"} {
			s := &Sessions{Client: charttest.AsInstalled(t, c)}
			s.keep("sam", Session{Namespace: "vela-system", Role: "clusters-full", Name: name, hub: true, token: "tok", Phase: phase, ExpiresAt: time.Now().Add(time.Hour)})
			open, err := s.Open(ctx, "sam", HubRoles)
			require.NoError(t, err)
			require.Empty(t, open, "%s, held as %s", name, phase)
			_, ok := s.session("sam", "vela-system")
			require.False(t, ok, "%s, held as %s", name, phase)
		}
	}
	s := &Sessions{Client: charttest.AsInstalled(t, c)}
	s.keep("sam", Session{Namespace: "vela-system", Name: "open", hub: true, token: "tok", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Hour)})
	open, err := s.Open(ctx, "sam", HubRoles)
	require.NoError(t, err)
	require.Len(t, open, 1)
}

func TestARefusedTokenIsDropped(t *testing.T) {
	s := &Sessions{}
	for _, ns := range []string{"shop", "bank"} {
		s.keep("sam", Session{Namespace: ns, token: "tok-" + ns, Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Hour)})
	}
	s.Refused("sam", "an older one")
	s.Refused("sam", "tok-shop")
	s.Refused("kit", "tok-bank")
	_, ok := s.Token("sam", "shop")
	require.False(t, ok)
	_, ok = s.Token("sam", "bank")
	require.True(t, ok, "another session, and a newer one in its place, are kept")
}

func TestTheAskerAsksAsThePersonOnceTheirSessionIsGone(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") == "Bearer tok" {
			asked = append(asked, "session")
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"kind":"Status","apiVersion":"v1","status":"Failure","reason":"Unauthorized","code":401}`))
			return
		}
		asked = append(asked, r.Header.Get("Impersonate-User"))
		_, _ = w.Write([]byte(`{"kind":"SelfSubjectRulesReview","apiVersion":"authorization.k8s.io/v1","status":{"resourceRules":[{"verbs":["get"],"apiGroups":[""],"resources":["pods"]}]}}`))
	}))
	defer srv.Close()
	s := &Sessions{}
	s.keep("sam", Session{Namespace: "shop", token: "tok", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Hour)})
	a := &Asker{Config: &rest.Config{Host: srv.URL}, Token: s.Token, Refused: s.Refused}
	rules, err := a.rules(context.Background(), "sam", nil, "shop")
	require.NoError(t, err)
	require.Len(t, rules, 1)
	require.Equal(t, []string{"session", "sam"}, asked)
	_, ok := s.Token("sam", "shop")
	require.False(t, ok)
}

// Somebody let into a customer's project may be in none of their own, so there is no project to ask about.
func TestRolesAndSessionsInEveryProject(t *testing.T) {
	ctx := context.Background()
	sam := rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "sam"}
	support := rbacv1.Subject{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "support"}
	role := func(ns, name string, by ...rbacv1.Subject) *accessv1alpha1.AccessRole {
		return &accessv1alpha1.AccessRole{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name}, Spec: accessv1alpha1.AccessRoleSpec{Role: "operator", AssumableBy: by}}
	}
	project := func(tenant, name string) *v1alpha1.Project {
		return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-" + tenant, Name: name}, Status: v1alpha1.ProjectStatus{Namespace: tenant + "-" + name, Phase: v1alpha1.NamespaceReady}}
	}
	session := func(ns, name string, phase accessv1alpha1.SessionPhase) *accessv1alpha1.AccessSession {
		return &accessv1alpha1.AccessSession{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name}, Status: accessv1alpha1.AccessSessionStatus{Phase: phase}}
	}
	hubRole := role("vela-system", "clusters-full")
	hubRole.Spec = accessv1alpha1.AccessRoleSpec{Grants: []string{"vela-clusters-operator"}}
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "eagle"}}, &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "finch"}},
		project("eagle", "claims"), project("eagle", "quotes"), project("finch", "web"),
		role("eagle-claims", "support", support), role("eagle-quotes", "support", sam), role("eagle-quotes", "refused", sam),
		role("finch-web", "developer", rbacv1.Subject{Kind: rbacv1.UserKind, Name: "kit"}), role("somewhere", "support", sam), hubRole,
		session("eagle-claims", "one", accessv1alpha1.SessionOpen), session("eagle-quotes", "two", accessv1alpha1.SessionPending), session("vela-system", "three", accessv1alpha1.SessionOpen),
	).Build()
	asked := 0
	s := &Sessions{Client: charttest.AsInstalled(t, c), As: func(string, []string) (client.Client, error) {
		return interceptor.NewClient(c, interceptor.Funcs{Create: func(_ context.Context, _ client.WithWatch, o client.Object, _ ...client.CreateOption) error {
			if r, ok := o.(*authorizationv1.SelfSubjectAccessReview); ok {
				r.Status.Allowed = r.Spec.ResourceAttributes.Name != "refused"
				asked++
			}
			return nil
		}}), nil
	}}
	offered := func(ctx context.Context) []string {
		roles, err := s.Assumable(ctx, "sam", []string{"support"}, EveryProject)
		require.NoError(t, err)
		var out []string
		for _, r := range roles {
			out = append(out, r.Project+"/"+r.Name)
		}
		return out
	}
	require.Equal(t, []string{"_hub/clusters-full", "claims/support", "quotes/support"}, offered(ctx))
	require.Equal(t, 4, asked, "the hub is asked only of roles that name them, and of the hub's own")
	require.Equal(t, []string{"_hub/clusters-full"}, offered(WithTenant(ctx, "finch")), "within the Tenant they are in")

	_, err := s.Assume(ctx, "sam", nil, EveryProject, "support", time.Hour, "", false)
	require.ErrorContains(t, err, "name the project")

	later := time.Now().Add(time.Hour)
	s.keep("sam", Session{Namespace: "eagle-claims", Role: "support", Name: "one", token: "t", Phase: accessv1alpha1.SessionOpen, ExpiresAt: later})
	s.keep("sam", Session{Namespace: "eagle-quotes", Role: "support", Name: "two", Phase: accessv1alpha1.SessionPending})
	s.keep("sam", Session{Namespace: "vela-system", Role: "clusters-full", Name: "three", hub: true, token: "t", Phase: accessv1alpha1.SessionOpen, ExpiresAt: later})
	open, err := s.Open(ctx, "sam", EveryProject)
	require.NoError(t, err)
	var in []string
	for _, o := range open {
		in = append(in, o.Project+"/"+o.Name)
	}
	require.Equal(t, []string{"claims/one", "quotes/two", "_hub/three"}, in)
	open, err = s.Open(ctx, "sam", "claims")
	require.NoError(t, err)
	require.Len(t, open, 2, "the project's, and the one over the hub")

	borrowed, err := s.Borrowed(ctx, "sam")
	require.NoError(t, err)
	require.Equal(t, map[string]string{"claims": "support"}, borrowed, "not one waiting, nor over the hub")
	borrowed, err = s.Borrowed(WithTenant(ctx, "finch"), "sam")
	require.NoError(t, err)
	require.Empty(t, borrowed, "within the Tenant they are in")
	borrowed, err = s.Borrowed(ctx, "kit")
	require.NoError(t, err)
	require.Empty(t, borrowed)

	for _, c := range []struct {
		end  string
		left []string
	}{{"claims", []string{"quotes/two", "_hub/three"}}, {HubRoles, []string{"quotes/two"}}, {EveryProject, nil}} {
		require.NoError(t, s.End(ctx, "sam", nil, c.end), c.end)
		open, err := s.Open(ctx, "sam", EveryProject)
		require.NoError(t, err)
		var left []string
		for _, o := range open {
			left = append(left, o.Project+"/"+o.Name)
		}
		require.Equal(t, c.left, left, "after ending %s", c.end)
	}
}
