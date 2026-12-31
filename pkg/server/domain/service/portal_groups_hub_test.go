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
	"testing"

	"github.com/emicklei/go-restful/v3"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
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
)

// A hub that takes no roles on the Global Portal's word takes none through a group the portal signs either, though its
// API server binds that group.
func TestPortalSignedGroupsGiveNothingOnAHubThatTakesNoPortalRoles(t *testing.T) {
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

	const signedIn = "a group Kubernetes keeps, from a sign-in on the hub itself"
	for name, groups := range map[string][]string{
		"no group at all":          nil,
		"a group the hub binds":    {"web-leads"},
		"a group Kubernetes keeps": {"system:masters"},
		signedIn:                   {"system:masters"},
	} {
		t.Run(name, func(t *testing.T) {
			var user *model.User
			ceiling := ""
			if name == signedIn {
				user = &model.User{Name: "eve", Email: "eve@example.com"}
				user.SetSignInGroups(groups)
				require.NoError(t, hub.Store.Add(ctx, user))
			} else {
				var err error
				user, ceiling, err = arrive(t, hub, portal, groups...)
				require.NoError(t, err)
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
			if passed == nil {
				return
			}
			t.Errorf("VelaUX lets %s create an application in the project", user.Name)
			if _, err := hubAs.CoreV1().ConfigMaps("retail-web").Create(passed, &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{GenerateName: "from-the-portal-"}}, metav1.CreateOptions{}); err == nil {
				t.Error("and the hub lets the same call write in the project's namespace")
			}
			if _, err := hubAs.CoreV1().Secrets("kube-system").List(passed, metav1.ListOptions{}); err == nil {
				t.Error("and read kube-system's Secrets")
			}
		})
	}
}
