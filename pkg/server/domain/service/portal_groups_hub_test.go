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
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/envtest"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/auth"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	apiserverutils "github.com/kubevela/velaux/pkg/server/utils"
)

// The hub's API server is given the groups its own sign-in and directory put a person in, the portal's where the hub
// takes every project role on its word, and never one that Kubernetes or KubeVela keeps.
func TestWhichOfAPersonsGroupsReachTheHub(t *testing.T) {
	env := &envtest.Environment{}
	cfg, err := env.Start()
	require.NoError(t, err)
	t.Cleanup(func() { _ = env.Stop() })
	admin := kubernetes.NewForConfigOrDie(cfg)
	ctx := context.Background()
	_, err = admin.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "retail-web"}}, metav1.CreateOptions{})
	require.NoError(t, err)
	_, err = admin.RbacV1().Roles("retail-web").Create(ctx, &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Name: "leads"},
		Rules: []rbacv1.PolicyRule{{APIGroups: []string{"*"}, Resources: []string{"*"}, Verbs: []string{"*"}}}}, metav1.CreateOptions{})
	require.NoError(t, err)
	_, err = admin.RbacV1().RoleBindings("retail-web").Create(ctx, &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Name: "leads"},
		RoleRef:  rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: "leads"},
		Subjects: []rbacv1.Subject{{APIGroup: rbacv1.GroupName, Kind: rbacv1.GroupKind, Name: "web-leads"}}}, metav1.CreateOptions{})
	require.NoError(t, err)
	acting := rest.CopyConfig(cfg)
	acting.Wrap(auth.NewImpersonatingRoundTripper)
	hubAs := kubernetes.NewForConfigOrDie(acting)

	hub, portal := scimHub(t, "")
	tctx, c, ts := tenantHub(t)
	ts.DataStore = hub.Store
	require.NoError(t, ts.Add(tctx, &model.User{Name: "ada"}))
	_, err = NewTestProjectService(ts, c).CreateProject(tctx, apisv1.CreateProjectRequest{Name: "web", Owner: "ada"})
	require.NoError(t, err)
	projects := &v1alpha1.ProjectList{}
	require.NoError(t, c.List(ctx, projects))
	require.Len(t, projects.Items, 1)
	projects.Items[0].Status = v1alpha1.ProjectStatus{Namespace: "retail-web", Phase: v1alpha1.NamespaceReady}
	require.NoError(t, c.Update(ctx, &projects.Items[0], &client.UpdateOptions{}))
	ts.Asker = &tenancy.Asker{Config: cfg}
	rbac := &rbacServiceImpl{Store: ts}

	bound, kept := []string{"web-leads"}, []string{"system:masters", "kubevela:ux:admin", "vela:admins"}
	for _, tc := range []struct {
		name string
		// portal, scim and signIn are the person's groups as the portal signs them, as this hub's own directory holds
		// them and as they signed in with.
		portal, scim, signIn []string
		takes                string
		direct, want         bool
	}{
		{name: "no group"},
		{name: "a bound group, from the portal", portal: bound},
		{name: "a bound group, from the portal, where the hub takes roles that view", portal: bound, takes: model.PortalRolesView},
		{name: "a bound group, from the portal, where the hub takes all project roles", portal: bound, takes: model.PortalRolesAll, want: true},
		{name: "a bound group the portal gave, in a later sign-in on the hub", portal: bound, direct: true},
		{name: "a bound group from sign-in", signIn: bound, direct: true, want: true},
		{name: "a bound group from sign-in, which the portal signs too", signIn: bound, portal: bound, want: true},
		{name: "a bound group from the hub's own directory", scim: bound, direct: true, want: true},
		{name: "Kubernetes' own groups, from the portal", portal: kept, takes: model.PortalRolesAll},
		{name: "Kubernetes' own groups, from sign-in", signIn: kept, direct: true},
		{name: "Kubernetes' own groups, from the hub's own directory", scim: kept, direct: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			trust, err := hub.trust(ctx)
			require.NoError(t, err)
			_, err = hub.UpdatePortalTrust(ctx, apisv1.PortalTrust{PortalKey: trust.PortalKey, PortalProjectRoles: tc.takes})
			require.NoError(t, err)
			hub.groupsSynced = nil
			user, ceiling, err := arrive(t, hub, portal)
			require.NoError(t, err)
			user.SetSignInGroups(tc.signIn)
			require.NoError(t, hub.Store.Put(ctx, user))
			if len(tc.portal) > 0 {
				user, ceiling, err = arrive(t, hub, portal, tc.portal...)
				require.NoError(t, err)
			}
			for _, g := range tc.scim {
				held := &model.ScimGroup{ID: "scim-" + strings.ReplaceAll(g, ":", "-"), DisplayName: g, Members: []string{user.Name}}
				require.NoError(t, hub.Store.Add(ctx, held))
				t.Cleanup(func() { _ = hub.Store.Delete(ctx, held) })
			}
			if len(tc.scim) > 0 {
				user.SetScimGroups(tc.scim)
				require.NoError(t, hub.Store.Put(ctx, user))
			}
			if tc.direct {
				ceiling = ""
			}

			req := &http.Request{Header: http.Header{"Accept": []string{"application/json"}}, URL: &url.URL{RawQuery: "project=web"}}
			reqCtx := context.WithValue(req.Context(), &apisv1.CtxKeyUser, user.Name)
			if ceiling != "" {
				reqCtx = WithPortalCeiling(reqCtx, ceiling)
			}
			res := restful.NewResponse(httptest.NewRecorder())
			res.SetRequestAccepts("application/json")
			var passed context.Context
			rbac.CheckPerm("project/application", "create")(restful.NewRequest(req.WithContext(reqCtx)), res, &restful.FilterChain{Target: func(r *restful.Request, _ *restful.Response) {
				passed = r.Request.Context()
			}})
			require.Equal(t, tc.want, passed != nil, "VelaUX lets them create an application in the project")

			// Whatever VelaUX's own check says, the hub is asked as somebody in no more groups than these.
			name, groups := OnHub(ctx, ts, user)
			as := apiserverutils.ContextWithUserInfo(apiserverutils.WithProject(apiserverutils.WithOwnGroups(apiserverutils.WithUsername(ctx, name), groups), "web"))
			_, err = hubAs.CoreV1().ConfigMaps("retail-web").Create(as, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{GenerateName: "made-"}}, metav1.CreateOptions{})
			require.Equal(t, tc.want, err == nil, "the hub lets them write in the project's namespace: %v", err)
			_, err = hubAs.CoreV1().Secrets("kube-system").List(as, metav1.ListOptions{})
			require.True(t, apierrors.IsForbidden(err), "kube-system's Secrets: %v", err)
		})
	}
}
