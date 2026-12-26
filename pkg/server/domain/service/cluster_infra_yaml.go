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
	"errors"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// hiddenValue is in the place of a value that can be a password.
const hiddenValue = "(hidden)"

// appliedCopies are the annotations that hold a copy of the object as it was applied, settings and all.
var appliedCopies = []string{"kubectl.kubernetes.io/last-applied-configuration", "objectset.rio.cattle.io/applied", "kapp.k14s.io/original"}

// settingsIn is where the objects shown as YAML hold values that a blueprint, a pool or a plane was given or gave, and what
// signs in to a cluster. Every path is looked for in each of them.
var settingsIn = [][]string{
	{"spec", "properties", "*", "*"},
	{"spec", "plane", "sources", "*", "properties"},
	{"spec", "plane", "components", "*", "properties"},
	{"spec", "plane", "components", "*", "traits", "*", "properties"},
	{"spec", "plane", "policies", "*", "properties"},
	{"spec", "plane", "workflow", "steps", "*", "properties"},
	{"spec", "plane", "workflow", "steps", "*", "subSteps", "*", "properties"},
	{"spec", "plane", "workflow", "steps", "*", "forEach", "items"},
	{"spec", "plane", "triggers", "*", "source", "properties"},
	{"spec", "plane", "triggers", "*", "operation", "parameters"},
	{"spec", "template", "spec", "properties", "*", "*"},
	{"spec", "credential", "credentialProvider", "config"},
	{"spec", "template", "spec", "credential", "credentialProvider", "config"},
	{"status", "clusterInfo", "apiServerEndpoint"},
	{"status", "planes", "*", "outputs", "*"},
	{"status", "planes", "*", "run"},
	{"status", "planes", "*", "given"},
	{"status", "outputs", "*"},
	{"status", "run"},
	{"status", "shared", "*", "outputs", "*"},
	{"status", "requirements", "*", "clusters", "*", "planes", "*", "outputs", "*"},
}

func (s *clusterInfraServiceImpl) ClusterYAML(ctx context.Context, name string) (*apisv1.ClusterInfraYAML, error) {
	sc, err := s.spoke(ctx, name)
	if err != nil {
		return nil, err
	}
	return yamlWithoutSettings(sc, v1beta1.SpokeClusterKind)
}

func (s *clusterInfraServiceImpl) SharedInfrastructureYAML(ctx context.Context, namespace, name string) (*apisv1.ClusterInfraYAML, error) {
	si := &v1beta1.SharedInfrastructure{}
	if err := s.KubeClient.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, si); err != nil {
		if told := clusterInfraError(err); !apierrors.IsNotFound(err) || !errors.Is(told, bcode.ErrSpokeClusterNotExist) {
			return nil, told
		}
		return nil, bcode.ErrNoSuchSharedInfrastructure
	}
	return yamlWithoutSettings(si, v1beta1.SharedInfrastructureKind)
}

func (s *clusterInfraServiceImpl) ClusterPoolYAML(ctx context.Context, namespace, name string) (*apisv1.ClusterInfraYAML, error) {
	pool, err := s.pool(ctx, namespace, name)
	if err != nil {
		return nil, err
	}
	return yamlWithoutSettings(pool, clusterPoolKind)
}

// yamlWithoutSettings is o as YAML with its settings hidden. It has the fields that VelaUX knows of, since whether another
// holds a setting is not known.
func yamlWithoutSettings(o client.Object, kind string) (*apisv1.ClusterInfraYAML, error) {
	raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(o)
	if err != nil {
		return nil, err
	}
	raw["apiVersion"], raw["kind"] = v1beta1.SchemeGroupVersion.String(), kind
	withoutUpkeep(raw)
	out := &apisv1.ClusterInfraYAML{}
	for _, path := range settingsIn {
		_, hidden := hide(raw, path...)
		out.Hidden = out.Hidden || hidden
	}
	text, err := yaml.Marshal(raw)
	if err != nil {
		return nil, err
	}
	out.YAML = string(text)
	return out, nil
}

// withoutUpkeep takes out of an object what the tools that apply it keep there for themselves.
func withoutUpkeep(o map[string]interface{}) {
	meta, _ := o["metadata"].(map[string]interface{})
	delete(meta, "managedFields")
	annotations, _ := meta["annotations"].(map[string]interface{})
	for _, name := range appliedCopies {
		delete(annotations, name)
	}
	if len(annotations) == 0 {
		delete(meta, "annotations")
	}
}

// hide is v with whatever is at path hidden, and whether anything was. A * is every key of a map or element of a list. A plain
// value in the way of the path is hidden too.
func hide(v interface{}, path ...string) (interface{}, bool) {
	if v == nil {
		return nil, false
	}
	if len(path) == 0 {
		return hiddenValue, true
	}
	hidden := false
	switch x := v.(type) {
	case map[string]interface{}:
		for k := range x {
			if path[0] == "*" || path[0] == k {
				to, did := hide(x[k], path[1:]...)
				x[k], hidden = to, hidden || did
			}
		}
	case []interface{}:
		if path[0] != "*" {
			return hiddenValue, true
		}
		for i := range x {
			to, did := hide(x[i], path[1:]...)
			x[i], hidden = to, hidden || did
		}
	default:
		return hiddenValue, true
	}
	return v, hidden
}
