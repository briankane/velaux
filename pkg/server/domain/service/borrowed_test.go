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
	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	accessv1alpha1 "github.com/oam-dev/kubevela/apis/access.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access/sessions"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

// Somebody in no project works in the one they hold a role in, until they no longer hold it.
func TestAProjectIsAPersonsWhileTheyHoldARoleInIt(t *testing.T) {
	ctx, c, ts := tenantHub(t)
	ps := NewTestProjectService(ts, c)
	_, err := ps.CreateProject(ctx, apisv1.CreateProjectRequest{Name: "web", Owner: "ada"})
	require.NoError(t, err)
	_, err = ps.CreateProject(ctx, apisv1.CreateProjectRequest{Name: "bank", Owner: "ada"})
	require.NoError(t, err)
	require.NoError(t, ts.Add(ctx, &model.User{Name: "conor"}))
	require.NoError(t, c.Create(ctx, &accessv1alpha1.AccessRole{ObjectMeta: metav1.ObjectMeta{Namespace: "retail-web", Name: "support"},
		Spec: accessv1alpha1.AccessRoleSpec{Role: "operator", AssumableBy: []rbacv1.Subject{{Kind: rbacv1.UserKind, Name: "conor"}}}}))
	ts.Sessions = &tenancy.Sessions{Client: ts.Client, As: func(user string, _ []string) (client.Client, error) {
		return interceptor.NewClient(c.(client.WithWatch), interceptor.Funcs{Create: func(ctx context.Context, w client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			switch o := o.(type) {
			case *authorizationv1.SelfSubjectAccessReview:
				o.Status.Allowed = true
				return nil
			case *authenticationv1.SelfSubjectReview:
				o.Status.UserInfo.Username = user
				return nil
			case *accessv1alpha1.AccessSession:
				sealed, err := sessions.Seal(o.Spec.PublicKey, "token")
				o.Status = accessv1alpha1.AccessSessionStatus{Phase: accessv1alpha1.SessionOpen, SealedToken: sealed, ExpiresAt: &metav1.Time{Time: time.Now().Add(time.Hour)}}
				if err != nil {
					return err
				}
				return w.Create(ctx, o, opts...)
			}
			return w.Create(ctx, o, opts...)
		}}), nil
	}}
	us := &userServiceImpl{Store: ts, ProjectService: ps, RbacService: &rbacServiceImpl{Store: ts, KubeClient: c}}
	as := context.WithValue(ctx, &apisv1.CtxKeyUser, "conor")
	mine := func() (info, listed []string) {
		got, err := us.DetailLoginUserInfo(as)
		require.NoError(t, err)
		for _, p := range got.Projects {
			info = append(info, p.Name+":"+p.Roles[0].Name)
			require.Contains(t, got.ProjectPermissions, p.Name)
		}
		list, err := ps.ListUserProjects(as, "conor")
		require.NoError(t, err)
		for _, p := range list {
			listed = append(listed, p.Name)
		}
		return info, listed
	}
	info, listed := mine()
	require.Empty(t, info)
	require.Empty(t, listed)

	_, err = ts.Sessions.Assume(as, "conor", nil, "web", "support", time.Hour, "", false)
	require.NoError(t, err)
	info, listed = mine()
	require.Equal(t, []string{"web:support"}, info)
	require.Equal(t, []string{"web"}, listed)
	u, err := us.GetUser(as, "conor")
	require.NoError(t, err)
	detail, err := us.DetailUser(as, u)
	require.NoError(t, err)
	require.Empty(t, detail.Projects, "they are still no member of it")

	require.NoError(t, c.DeleteAllOf(ctx, &accessv1alpha1.AccessSession{}, client.InNamespace("retail-web")))
	info, listed = mine()
	require.Empty(t, info)
	require.Empty(t, listed)
}
