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

	cuexv1alpha1 "github.com/kubevela/pkg/apis/cue/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/cue/cuex/describe"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// PackageService lists the CUE packages a definition can import: the Package
// resources in the cluster and the packages built into KubeVela.
type PackageService interface {
	ListPackages(ctx context.Context) ([]*apisv1.PackageBase, error)
	DetailPackage(ctx context.Context, namespace, name string) (*apisv1.PackageDetail, error)
	DetailBuiltinPackage(ctx context.Context, path, variant string) (*apisv1.PackageDetail, error)
}

type packageServiceImpl struct {
	KubeClient client.Client `inject:"kubeClient"`
}

// NewPackageService lists the CUE packages a definition can import.
func NewPackageService() PackageService {
	return &packageServiceImpl{}
}

func (s *packageServiceImpl) ListPackages(ctx context.Context) ([]*apisv1.PackageBase, error) {
	var list cuexv1alpha1.PackageList
	if err := s.KubeClient.List(ctx, &list); err != nil && !apierrors.IsNotFound(err) {
		return nil, err
	}
	describe.Sort(list.Items)
	out := make([]*apisv1.PackageBase, 0, len(list.Items))
	for i := range list.Items {
		out = append(out, describe.Summarize(&list.Items[i]))
	}
	for _, b := range describe.Builtins() {
		out = append(out, b.Summary())
	}
	return out, nil
}

func (s *packageServiceImpl) DetailPackage(ctx context.Context, namespace, name string) (*apisv1.PackageDetail, error) {
	var pkg cuexv1alpha1.Package
	if err := s.KubeClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, &pkg); err != nil {
		if apierrors.IsNotFound(err) {
			return nil, bcode.ErrPackageNotExist
		}
		return nil, err
	}
	return describe.Describe(&pkg), nil
}

// DetailBuiltinPackage reads a package built into the KubeVela this VelaUX is built against; a running controller of
// another version may differ.
func (s *packageServiceImpl) DetailBuiltinPackage(_ context.Context, path, variant string) (*apisv1.PackageDetail, error) {
	for _, b := range describe.Builtins() {
		if b.Package.GetPath() == path && b.Variant() == variant {
			return b.Detail(), nil
		}
	}
	return nil, bcode.ErrPackageNotExist
}
