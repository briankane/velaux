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
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/config"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func secret(ns, name string, typ corev1.SecretType, labels map[string]string, keys ...string) *corev1.Secret {
	data := map[string][]byte{}
	for _, k := range keys {
		data[k] = []byte("value-of-" + k)
	}
	return &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: ns, Labels: labels},
		Type:       typ,
		Data:       data,
	}
}

func secretsService(t *testing.T, funcs interceptor.Funcs, objs ...client.Object) *configServiceImpl {
	t.Helper()
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(objs...).WithInterceptorFuncs(funcs).Build()
	return &configServiceImpl{KubeClient: cli, Factory: config.NewConfigFactory(cli), ProjectService: shopProject{}}
}

// A Config's properties may come from a Secret, so the form offers the Secrets
// where the Config is made: names, types and keys, never what they hold.
func TestListSecretsOffersTheConfigNamespacesSecrets(t *testing.T) {
	svc := secretsService(t, interceptor.Funcs{},
		secret("team-shop", "hf-credentials", corev1.SecretTypeOpaque, nil, "token", "properties"),
		secret("team-shop", "ghcr-pull", corev1.SecretTypeDockerConfigJson, nil, corev1.DockerConfigJsonKey),
		secret("team-shop", "sh.helm.release.v1.shop.v1", "helm.sh/release.v1", nil, "release"),
		secret("team-shop", "builder-token", corev1.SecretTypeServiceAccountToken, nil, "token"),
		secret("team-shop", "made-by-velaux", corev1.SecretTypeOpaque, map[string]string{types.LabelConfigCatalog: types.VelaCoreConfig}, "registry"),
		secret("team-other", "not-ours", corev1.SecretTypeOpaque, nil, "token"),
		secret(types.DefaultKubeVelaNS, "shared-admin", corev1.SecretTypeOpaque, nil, "password"),
	)

	got, err := svc.ListSecrets(context.Background(), "shop")
	require.NoError(t, err)
	assert.Equal(t, []*apis.SecretSummary{
		{Name: "ghcr-pull", Type: string(corev1.SecretTypeDockerConfigJson), Keys: []string{corev1.DockerConfigJsonKey}},
		{Name: "hf-credentials", Type: string(corev1.SecretTypeOpaque), Keys: []string{"properties", "token"}},
	}, got, "a project's Config offers its namespace's Secrets, leaving out release records, tokens and Configs")

	got, err = svc.ListSecrets(context.Background(), NoProject)
	require.NoError(t, err)
	assert.Equal(t, []*apis.SecretSummary{
		{Name: "shared-admin", Type: string(corev1.SecretTypeOpaque), Keys: []string{"password"}},
	}, got, "a shared Config offers the system namespace's Secrets")
}

// The list is read as the signed-in user, so Kubernetes decides what they see;
// a refusal reaches the form as one it can fall back from.
func TestListSecretsPassesOnARefusal(t *testing.T) {
	svc := secretsService(t, interceptor.Funcs{
		List: func(ctx context.Context, cli client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			return apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", nil)
		},
	})

	_, err := svc.ListSecrets(context.Background(), NoProject)
	assert.ErrorIs(t, err, bcode.ErrSecretsForbidden)
}
