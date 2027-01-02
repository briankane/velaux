/*
Copyright 2027 The KubeVela Authors.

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
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	accessv1alpha1 "github.com/oam-dev/kubevela/apis/access.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/sessions"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/chart/charttest"
)

// answering is a hub where each person may do what may lists, as "verb resource/name namespace".
func answering(t *testing.T, may map[string][]string, objs ...client.Object) (*Sessions, client.Client) {
	t.Helper()
	c := fake.NewClientBuilder().WithScheme(common.Scheme).WithObjects(objs...).Build()
	return &Sessions{Client: charttest.AsInstalled(t, c), As: func(user string, _ []string) (client.Client, error) {
		return interceptor.NewClient(c, interceptor.Funcs{Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			switch r := o.(type) {
			case *authenticationv1.SelfSubjectReview:
				r.Status.UserInfo.Username = user
				return nil
			case *authorizationv1.SelfSubjectAccessReview:
				a := r.Spec.ResourceAttributes
				r.Status.Allowed = slices.Contains(may[user], a.Verb+" "+a.Resource+"/"+a.Name+" "+a.Namespace)
				return nil
			}
			return c.Create(ctx, o, opts...)
		}}), nil
	}}, c
}

func sessionOf(ns, name, user, role, request string, phase accessv1alpha1.SessionPhase) *accessv1alpha1.AccessSession {
	s := &accessv1alpha1.AccessSession{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Annotations: map[string]string{sessions.AnnotationUser: user}},
		Spec: accessv1alpha1.AccessSessionSpec{Role: role, Reason: "INC-42"}, Status: accessv1alpha1.AccessSessionStatus{Phase: phase}}
	if request != "" {
		s.Labels = map[string]string{LabelRequest: request}
	}
	if phase == accessv1alpha1.SessionOpen {
		at := metav1.NewTime(time.Now().Add(time.Hour).Truncate(time.Second))
		s.Status.ExpiresAt = &at
	}
	return s
}

func inTenant(ns, tenant string) *corev1.Namespace {
	return &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: ns, Labels: map[string]string{kvtenancy.LabelTenant: tenant}}}
}

// Whoever lets somebody in may see them out, and so may the Tenant's admins.
func TestTheSessionsAPersonMayEnd(t *testing.T) {
	ctx := context.Background()
	project := func(name string) *v1alpha1.Project {
		return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-tenant-eagle", Name: name}, Status: v1alpha1.ProjectStatus{Namespace: "eagle-" + name, Phase: v1alpha1.NamespaceReady}}
	}
	gone := sessionOf("eagle-claims", "gone", "conor", "support", "", accessv1alpha1.SessionOpen)
	past := metav1.NewTime(time.Now().Add(-time.Minute))
	gone.Status.ExpiresAt = &past
	exempt := sessionOf("eagle-quotes", "exempt", "conor", "limited", "", accessv1alpha1.SessionOpen)
	exempt.Spec.Exemption = true
	ends := "patch accesssessions/ "
	s, c := answering(t, map[string][]string{
		"olga":   {ends + "eagle-claims", "approve roles/support eagle-claims", ends + "eagle-quotes"},
		"reader": {"approve roles/support eagle-claims"},
		"above":  {ends + "eagle-quotes", "exempt roles/support eagle-quotes", "exempt roles/limited eagle-quotes"},
		"lee":    {ends + "eagle-claims", ends + "eagle-quotes", ends + "vela-system", "update tenants/eagle "},
		"root":   {ends + "vela-system", "update tenants/ "},
	},
		&v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "eagle"}}, project("claims"), project("quotes"),
		inTenant("eagle-claims", "eagle"), inTenant("eagle-quotes", "eagle"), &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "vela-system"}},
		sessionOf("eagle-claims", "one", "conor", "support", "a", accessv1alpha1.SessionOpen),
		sessionOf("eagle-claims", "own", "olga", "support", "b", accessv1alpha1.SessionOpen),
		sessionOf("eagle-claims", "waits", "kit", "support", "c", accessv1alpha1.SessionPending),
		sessionOf("eagle-claims", "ended", "kit", "support", "d", accessv1alpha1.SessionEnded), gone,
		sessionOf("eagle-quotes", "two", "priya", "support", "", accessv1alpha1.SessionOpen), exempt,
		sessionOf("vela-system", "hub", "conor", "clusters-full", "", accessv1alpha1.SessionOpen),
	)
	may := func(user string) []string {
		found, err := s.Ending(ctx, user, nil)
		require.NoError(t, err)
		out := []string{}
		for _, r := range found {
			require.False(t, r.ExpiresAt.IsZero())
			require.Equal(t, "INC-42", r.Reason)
			out = append(out, r.User+" "+r.Role+" "+r.Project)
		}
		slices.Sort(out)
		return out
	}
	require.Equal(t, []string{"conor support claims"}, may("olga"), "not their own, one waiting, ended or past its time, nor where they approve nothing")
	require.Empty(t, may("reader"), "the hub would refuse them")
	require.Equal(t, []string{"conor limited quotes"}, may("above"), "an exemption's approver ends only an exemption")
	require.Equal(t, []string{"conor limited quotes", "conor support claims", "olga support claims", "priya support quotes"}, may("lee"), "a Tenant's admin, in their Tenant")
	require.Equal(t, []string{"conor clusters-full vela-system"}, may("root"), "a hub admin, in no Tenant")

	found, err := s.Ending(ctx, "olga", nil)
	require.NoError(t, err)
	_, err = s.EndFor(ctx, "reader", nil, found[0].ID)
	require.ErrorContains(t, err, "no open session")
	who, err := s.EndFor(ctx, "olga", nil, found[0].ID)
	require.NoError(t, err)
	require.Equal(t, "conor", who)
	end := func(ns, name string) string {
		var got accessv1alpha1.AccessSession
		require.NoError(t, c.Get(ctx, client.ObjectKey{Namespace: ns, Name: name}, &got))
		return got.Annotations[accessv1alpha1.AnnotationEnd]
	}
	require.Equal(t, "olga", end("eagle-claims", "one"), "in their own name")
	require.Empty(t, end("eagle-claims", "own"))
	require.Empty(t, may("olga"), "it is being ended")
}

// The label that ties sessions together is the requester's to write, so it joins only what reads the same.
func TestARequestHoldsOnlyWhatTheApproverIsShown(t *testing.T) {
	ctx := context.Background()
	pending := accessv1alpha1.SessionPending
	other := sessionOf("eagle-claims", "reason", "conor", "support", "a", pending)
	other.Spec.Reason = "something else"
	s, _ := answering(t, map[string][]string{"olga": {"approve roles/support eagle-claims", "approve roles/support eagle-quotes", "approve roles/admin eagle-claims"}},
		sessionOf("eagle-claims", "one", "conor", "support", "a", pending), sessionOf("eagle-claims", "two", "conor", "support", "a", pending),
		sessionOf("eagle-claims", "copied", "mallory", "support", "a", pending),
		sessionOf("eagle-claims", "more", "conor", "admin", "a", pending),
		sessionOf("eagle-quotes", "elsewhere", "conor", "support", "a", pending), other)
	found, err := s.Requests(ctx, "olga", nil)
	require.NoError(t, err)
	ids, held := map[string]bool{}, []int{}
	for _, r := range found {
		ids[r.ID] = true
		held = append(held, len(r.sessions))
	}
	slices.Sort(held)
	require.Equal(t, []int{1, 1, 1, 1, 2}, held)
	require.Len(t, ids, 5)
}
