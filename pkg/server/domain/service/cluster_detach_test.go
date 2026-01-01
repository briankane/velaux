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

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apiserver/pkg/endpoints/request"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	clustergatewayv1alpha1 "github.com/oam-dev/cluster-gateway/pkg/apis/cluster/v1alpha1"
	clustergatewaycommon "github.com/oam-dev/cluster-gateway/pkg/common"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	"github.com/kubevela/velaux/pkg/server/utils"
)

func TestDetachingAClusterTakesKubeVelasAccessOffIt(t *testing.T) {
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true"))
	for name, stored := range map[string]bool{"one that VelaUX stores": true, "one joined with the CLI": false} {
		t.Run(name, func(t *testing.T) {
			ctx := utils.WithUserRole(utils.WithUsername(context.Background(), "alice"), []string{"admin"})
			store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common2.Scheme).Build())
			require.NoError(t, err)
			if stored {
				require.NoError(t, store.Add(ctx, &model.Cluster{Name: "eu"}))
			}
			hub := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(
				&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "eu", Namespace: multicluster.ClusterGatewaySecretNamespace, Labels: map[string]string{
					clustergatewaycommon.LabelKeyClusterEndpointType:   string(clustergatewayv1alpha1.ClusterEndpointTypeConst),
					clustergatewaycommon.LabelKeyClusterCredentialType: string(clustergatewayv1alpha1.CredentialTypeX509Certificate),
				}}},
				binding("on-the-hub", true),
			).Build()
			spoke := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(binding("platform", true), binding("their-own", false)).
				WithInterceptorFuncs(interceptor.Funcs{
					DeleteAllOf: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteAllOfOption) error {
						assert.Equal(t, "eu", multicluster.ClusterNameInContext(ctx))
						_, asSomeone := request.UserFrom(ctx)
						assert.False(t, asSomeone, "it is done as VelaUX")
						assert.NoError(t, hub.Get(ctx, client.ObjectKey{Namespace: multicluster.ClusterGatewaySecretNamespace, Name: "eu"}, &corev1.Secret{}),
							"while the cluster can still be reached")
						return c.DeleteAllOf(ctx, obj, opts...)
					},
				}).Build()

			svc := &clusterServiceImpl{Store: store, K8sClient: utils.NewAuthClient(hub), ServerKubeClient: spoke}
			_, err = svc.DeleteKubeCluster(ctx, "eu")
			require.NoError(t, err)

			assert.Equal(t, []string{"their-own"}, bindings(t, spoke))
			assert.Equal(t, []string{"on-the-hub"}, bindings(t, hub))
			secrets := &corev1.SecretList{}
			require.NoError(t, hub.List(ctx, secrets))
			assert.Empty(t, secrets.Items)
		})
	}
}

func binding(name string, kubeVelas bool) *rbacv1.ClusterRoleBinding {
	b := &rbacv1.ClusterRoleBinding{ObjectMeta: metav1.ObjectMeta{Name: name}}
	if kubeVelas {
		b.Labels = map[string]string{multicluster.LabelClusterAccess: "true"}
	}
	return b
}

func bindings(t *testing.T, cli client.Client) (names []string) {
	list := &rbacv1.ClusterRoleBindingList{}
	require.NoError(t, cli.List(context.Background(), list))
	for _, b := range list.Items {
		names = append(names, b.Name)
	}
	return names
}
