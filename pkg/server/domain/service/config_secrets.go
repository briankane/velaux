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
	"sort"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/types"

	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// notConfigSources are the Secret types no config reads its properties from.
var notConfigSources = map[corev1.SecretType]bool{
	"helm.sh/release.v1":                 true,
	corev1.SecretTypeServiceAccountToken: true,
}

// ListSecrets lists the Secrets a config's properties may come from: those in the
// namespace the config is made in, the project's or the system's. It reads as the
// signed-in user, through the impersonating client, so Kubernetes decides which they see.
func (u *configServiceImpl) ListSecrets(ctx context.Context, project string) ([]*apis.SecretSummary, error) {
	ns := GlobalConfigNamespace
	if !isGlobal(project) {
		pro, err := u.ProjectService.GetProject(ctx, project)
		if err != nil {
			return nil, err
		}
		ns = pro.GetNamespace()
	}
	var list corev1.SecretList
	if err := u.KubeClient.List(ctx, &list, client.InNamespace(ns)); err != nil {
		if apierrors.IsForbidden(err) {
			return nil, bcode.ErrSecretsForbidden
		}
		return nil, err
	}
	secrets := []*apis.SecretSummary{}
	for _, s := range list.Items {
		if notConfigSources[s.Type] || s.Labels[types.LabelConfigCatalog] != "" {
			continue
		}
		keys := make([]string, 0, len(s.Data))
		for k := range s.Data {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		secrets = append(secrets, &apis.SecretSummary{Name: s.Name, Type: string(s.Type), Keys: keys})
	}
	sort.Slice(secrets, func(i, j int) bool { return secrets[i].Name < secrets[j].Name })
	return secrets, nil
}
