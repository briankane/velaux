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
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apiserver/pkg/endpoints/request"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/utils"
)

func TestGrantUXOnCluster(t *testing.T) {
	scheme := runtime.NewScheme()
	require.NoError(t, clientgoscheme.AddToScheme(scheme))
	legacy := &rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: "kubevela:ux"},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: "view"},
		Subjects:   []rbacv1.Subject{{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: utils.UXDefaultGroup}},
	}
	var clusters []string
	cli := fake.NewClientBuilder().WithScheme(scheme).WithObjects(legacy).WithInterceptorFuncs(interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			clusters = append(clusters, multicluster.ClusterNameInContext(ctx))
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			clusters = append(clusters, multicluster.ClusterNameInContext(ctx))
			return c.Update(ctx, obj, opts...)
		},
	}).Build()

	// A second join of the same cluster finds every object and leaves it as it should be.
	require.NoError(t, grantUXOnCluster(context.Background(), cli, "spoke", false))
	require.NoError(t, grantUXOnCluster(context.Background(), cli, "spoke", false))

	group := func(name string) []rbacv1.Subject {
		return []rbacv1.Subject{{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: name}}
	}
	admin := &rbacv1.ClusterRoleBinding{}
	require.NoError(t, cli.Get(context.Background(), client.ObjectKey{Name: utils.UXAdminGroup}, admin))
	assert.Equal(t, rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: "cluster-admin"}, admin.RoleRef)
	assert.Equal(t, group(utils.UXAdminGroup), admin.Subjects)

	role := &rbacv1.ClusterRole{}
	require.NoError(t, cli.Get(context.Background(), client.ObjectKey{Name: utils.UXReaderGroup}, role))
	assert.Equal(t, uxReaderRules, role.Rules)
	for _, r := range role.Rules {
		assert.NotContains(t, r.Resources, "secrets", "the reader reads no Secrets")
		assert.Subset(t, []string{"get", "list", "watch"}, r.Verbs, "the reader only reads")
	}
	reader := &rbacv1.ClusterRoleBinding{}
	require.NoError(t, cli.Get(context.Background(), client.ObjectKey{Name: utils.UXReaderGroup}, reader))
	assert.Equal(t, rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: utils.UXReaderGroup}, reader.RoleRef)
	assert.Equal(t, group(utils.UXReaderGroup), reader.Subjects)

	kept := &rbacv1.ClusterRoleBinding{}
	require.NoError(t, cli.Get(context.Background(), client.ObjectKey{Name: "kubevela:ux"}, kept))
	assert.Equal(t, legacy.RoleRef, kept.RoleRef, "an existing kubevela:ux binding is left as its admin made it")

	for _, c := range clusters {
		assert.Equal(t, "spoke", c)
	}
}

// Where KubeVela says what people hold on joined clusters, VelaUX must not give its admins more.
func TestAdminsOnlyReadClustersWhoseAccessKubeVelaKeeps(t *testing.T) {
	ctx := context.Background()
	hub := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "hub"}},
		&configv1alpha1.ConfigTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "cluster-access"}}).Build()
	spoke := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "eu"}}).Build()
	at := func(ctx context.Context) client.WithWatch {
		if c := multicluster.ClusterNameInContext(ctx); c == "" || c == multicluster.ClusterLocalName {
			return hub
		}
		return spoke
	}
	cli := interceptor.NewClient(hub, interceptor.Funcs{
		Get: func(ctx context.Context, _ client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			return at(ctx).Get(ctx, key, obj, opts...)
		},
		Create: func(ctx context.Context, _ client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			return at(ctx).Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, _ client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			return at(ctx).Update(ctx, obj, opts...)
		},
		Delete: func(ctx context.Context, _ client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			return at(ctx).Delete(ctx, obj, opts...)
		},
	})
	// One joined before has the wide binding.
	require.NoError(t, bindGroup(multicluster.ContextWithClusterName(ctx, "eu"), cli, utils.UXAdminGroup, "cluster-admin"))
	svc := &clusterServiceImpl{K8sClient: cli, ServerKubeClient: cli}
	for range 2 {
		require.NoError(t, svc.grantUXOnJoined(ctx, "eu"))
	}
	var l rbacv1.ClusterRoleBindingList
	require.NoError(t, spoke.List(ctx, &l))
	got := map[string][]string{}
	for _, b := range l.Items {
		got[b.RoleRef.Name] = append(got[b.RoleRef.Name], b.Subjects[0].Kind+" "+b.Subjects[0].Name)
	}
	assert.Equal(t, map[string][]string{
		"view":                          {"Group " + utils.UXAdminGroup},
		utils.UXAdminGroup + ":cluster": {"Group " + utils.UXAdminGroup},
		utils.UXReaderGroup:             {"Group " + utils.UXReaderGroup},
		"cluster-admin":                 {"User " + utils.UXServerUser},
	}, got)
	for _, r := range uxClusterRules {
		assert.NotContains(t, r.Resources, "secrets")
		assert.Subset(t, []string{"get", "list", "watch"}, r.Verbs)
	}

	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common2.Scheme).Build())
	require.NoError(t, err)
	svc.Store = store
	require.NoError(t, svc.grantUXOnEveryCluster(ctx))
	admin := &rbacv1.ClusterRoleBinding{}
	require.NoError(t, hub.Get(ctx, client.ObjectKey{Name: utils.UXAdminGroup}, admin))
	assert.Equal(t, "cluster-admin", admin.RoleRef.Name, "the hub is not a joined cluster")
}

// A hub may be joined to itself, where its admins would otherwise lose the hub.
func TestAHubJoinedToItselfKeepsItsAdmins(t *testing.T) {
	ctx := context.Background()
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(
		&corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "kube-system", UID: "one"}},
		&configv1alpha1.ConfigTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "cluster-access"}}).Build()
	svc := &clusterServiceImpl{K8sClient: cli, ServerKubeClient: cli}
	require.NoError(t, grantUXOnCluster(ctx, cli, multicluster.ClusterLocalName, false))
	require.NoError(t, svc.grantUXOnJoined(ctx, "itself"))
	admin := &rbacv1.ClusterRoleBinding{}
	require.NoError(t, cli.Get(ctx, client.ObjectKey{Name: utils.UXAdminGroup}, admin))
	assert.Equal(t, "cluster-admin", admin.RoleRef.Name)
}

func TestEveryJoinedClusterIsGrantedAtStart(t *testing.T) {
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true"))
	ctx := context.Background()
	storeCli := fake.NewClientBuilder().WithScheme(common2.Scheme).Build()
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, storeCli)
	require.NoError(t, err)
	for _, name := range []string{"local", "eu", "gone"} {
		require.NoError(t, store.Add(ctx, &model.Cluster{Name: name}))
	}

	// written records, per cluster, who each write to it was made as.
	written := map[string][]string{}
	recording := func(failOn string) client.Client {
		note := func(ctx context.Context) error {
			c := multicluster.ClusterNameInContext(ctx)
			if c == failOn {
				return fmt.Errorf("cluster %s is unreachable", c)
			}
			who := "the server client"
			if u, ok := request.UserFrom(ctx); ok && u != nil {
				who = u.GetName()
			}
			written[c] = append(written[c], who)
			return nil
		}
		return fake.NewClientBuilder().WithScheme(common2.Scheme).WithInterceptorFuncs(interceptor.Funcs{
			Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
				if err := note(ctx); err != nil {
					return err
				}
				return c.Get(ctx, key, obj, opts...)
			},
		}).Build()
	}

	svc := &clusterServiceImpl{Store: store, K8sClient: utils.NewAuthClient(recording("")), ServerKubeClient: recording("gone")}
	require.NoError(t, svc.grantUXOnEveryCluster(ctx), "an unreachable spoke does not stop the start")
	require.NotEmpty(t, written["local"])
	for _, who := range written["local"] {
		assert.Equal(t, utils.UXServerUser, who, "the hub is written as VelaUX's admin")
	}
	require.NotEmpty(t, written["eu"])
	for _, who := range written["eu"] {
		assert.Equal(t, "the server client", who, "a spoke is written as VelaUX, through its cluster credential")
	}

	svc.K8sClient = utils.NewAuthClient(recording("local"))
	err = svc.grantUXOnEveryCluster(ctx)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bind the group kubevela:ux:admin to cluster-admin", "the hub's refusal says what to bind")
}

func TestClustersAreReadAsVelaUXsAdmin(t *testing.T) {
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true"))
	ctx := context.Background()
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common2.Scheme).Build())
	require.NoError(t, err)
	var who []string
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithInterceptorFuncs(interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*corev1.SecretList); ok {
				name := "the ServiceAccount"
				if u, ok := request.UserFrom(ctx); ok && u != nil {
					name = u.GetName()
				}
				who = append(who, name)
			}
			return c.List(ctx, list, opts...)
		},
	}).Build()
	viewer := utils.WithUserRole(utils.WithUsername(ctx, "alice"), []string{"cluster-viewer"})
	svc := &clusterServiceImpl{Store: store, K8sClient: utils.NewAuthClient(cli)}
	_, _ = svc.ListKubeClusters(viewer, "", 0, 0)
	require.NotEmpty(t, who, "listing clusters reads their Secrets")
	for _, w := range who {
		assert.Equal(t, utils.UXServerUser, w, "cluster credentials are read by VelaUX, never as the person")
	}
}

func TestAnUpgradeMakesItsBindingsThroughTheGroupItHadBefore(t *testing.T) {
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true"))
	ctx := context.Background()
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common2.Scheme).Build())
	require.NoError(t, err)

	// An install from before the split: only kubevela:ux is bound to cluster-admin.
	var used []string
	hub := fake.NewClientBuilder().WithScheme(common2.Scheme).Build()
	allowed := func(ctx context.Context) error {
		u, _ := request.UserFrom(ctx)
		for _, g := range u.GetGroups() {
			bound := &rbacv1.ClusterRoleBinding{}
			if g == utils.UXDefaultGroup || hub.Get(context.Background(), client.ObjectKey{Name: g}, bound) == nil {
				used = append(used, g)
				return nil
			}
		}
		return kerrors.NewForbidden(rbacv1.Resource("clusterrolebindings"), "", fmt.Errorf("%v is bound to nothing", u.GetGroups()))
	}
	cli := interceptor.NewClient(hub, interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if err := allowed(ctx); err != nil {
				return err
			}
			return c.Get(ctx, key, obj, opts...)
		},
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if err := allowed(ctx); err != nil {
				return err
			}
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if err := allowed(ctx); err != nil {
				return err
			}
			return c.Update(ctx, obj, opts...)
		},
	})
	svc := &clusterServiceImpl{Store: store, K8sClient: utils.NewAuthClient(cli)}
	require.NoError(t, svc.grantUXOnEveryCluster(ctx), "the upgrade needs no binding made by hand")
	assert.Contains(t, used, utils.UXDefaultGroup)
	admin := &rbacv1.ClusterRoleBinding{}
	require.NoError(t, hub.Get(ctx, client.ObjectKey{Name: utils.UXAdminGroup}, admin))
	assert.Equal(t, "cluster-admin", admin.RoleRef.Name)

	used = nil
	require.NoError(t, svc.grantUXOnEveryCluster(ctx))
	assert.NotContains(t, used, utils.UXDefaultGroup, "once its own group is bound, VelaUX no longer acts in kubevela:ux")
}
