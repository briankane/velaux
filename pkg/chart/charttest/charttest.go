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

// Package charttest renders the VelaUX chart for tests, and holds a client to what it lets VelaUX's own account do.
package charttest

import (
	"context"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"helm.sh/helm/v3/pkg/chart/loader"
	"helm.sh/helm/v3/pkg/chartutil"
	"helm.sh/helm/v3/pkg/engine"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/yaml"
)

// serverRole is the name of the roles VelaUX's ServiceAccount holds on a hub.
const serverRole = "kubevela:ux:server"

// Rules are what a hub's VelaUX may do as its own ServiceAccount: over the cluster, under "", and in each namespace.
func Rules(t testing.TB, values map[string]any) map[string][]rbacv1.PolicyRule {
	t.Helper()
	_, file, _, _ := runtime.Caller(0)
	chrt, err := loader.Load(filepath.Join(filepath.Dir(file), "../../../charts/velaux"))
	require.NoError(t, err)
	vals, err := chartutil.ToRenderValues(chrt, values, chartutil.ReleaseOptions{Name: "velaux", Namespace: "vela-system", IsInstall: true}, chartutil.DefaultCapabilities)
	require.NoError(t, err)
	files, err := engine.Render(chrt, vals)
	require.NoError(t, err)
	out := map[string][]rbacv1.PolicyRule{}
	for name, body := range files {
		if filepath.Base(name) != "rbac-hub.yaml" {
			continue
		}
		for _, doc := range strings.Split(body, "\n---") {
			// A ClusterRole reads as a Role with no namespace.
			role := &rbacv1.Role{}
			require.NoError(t, yaml.Unmarshal([]byte(doc), role))
			if role.Name == serverRole && strings.HasSuffix(role.Kind, "Role") {
				out[role.Namespace] = append(out[role.Namespace], role.Rules...)
			}
		}
	}
	require.NotEmpty(t, out[""], "the chart gives %s no ClusterRole", serverRole)
	return out
}

// Allows reports whether rules take in the verb on the resource, as RBAC matches it.
func Allows(rules map[string][]rbacv1.PolicyRule, verb string, on schema.GroupResource, namespace, name string) bool {
	at := rules[""]
	if namespace != "" {
		at = append(slices.Clone(at), rules[namespace]...)
	}
	return slices.ContainsFunc(at, func(r rbacv1.PolicyRule) bool {
		return slices.Contains(r.Verbs, verb) && slices.Contains(r.APIGroups, on.Group) && slices.Contains(r.Resources, on.Resource) &&
			(len(r.ResourceNames) == 0 || slices.Contains(r.ResourceNames, name))
	})
}

// AsInstalled is c refusing what the chart does not let VelaUX's own ServiceAccount do.
func AsInstalled(t testing.TB, fake client.Client) client.Client {
	t.Helper()
	c, ok := fake.(client.WithWatch)
	require.True(t, ok, "a fake client is needed")
	rules := Rules(t, nil)
	check := func(c client.Client, verb string, obj any, namespace, name string) error {
		var gvk schema.GroupVersionKind
		var err error
		switch o := obj.(type) {
		case client.Object:
			gvk, err = apiutil.GVKForObject(o, c.Scheme())
		case client.ObjectList:
			gvk, err = apiutil.GVKForObject(o, c.Scheme())
			gvk.Kind = strings.TrimSuffix(gvk.Kind, "List")
		}
		if err != nil {
			return err
		}
		plural, _ := meta.UnsafeGuessKindToResource(gvk)
		if Allows(rules, verb, plural.GroupResource(), namespace, name) {
			return nil
		}
		return apierrors.NewForbidden(plural.GroupResource(), name, errNotGranted{verb, namespace})
	}
	return interceptor.NewClient(c, interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if err := check(c, "get", obj, key.Namespace, key.Name); err != nil {
				return err
			}
			return c.Get(ctx, key, obj, opts...)
		},
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if err := check(c, "list", list, (&client.ListOptions{}).ApplyOptions(opts).Namespace, ""); err != nil {
				return err
			}
			return c.List(ctx, list, opts...)
		},
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if err := check(c, "create", obj, obj.GetNamespace(), ""); err != nil {
				return err
			}
			return c.Create(ctx, obj, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if err := check(c, "update", obj, obj.GetNamespace(), obj.GetName()); err != nil {
				return err
			}
			return c.Update(ctx, obj, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if err := check(c, "patch", obj, obj.GetNamespace(), obj.GetName()); err != nil {
				return err
			}
			return c.Patch(ctx, obj, patch, opts...)
		},
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			if err := check(c, "delete", obj, obj.GetNamespace(), obj.GetName()); err != nil {
				return err
			}
			return c.Delete(ctx, obj, opts...)
		},
	})
}

type errNotGranted struct{ verb, namespace string }

func (e errNotGranted) Error() string {
	where := "over the cluster"
	if e.namespace != "" {
		where = "in " + e.namespace
	}
	return "the chart does not let VelaUX's ServiceAccount " + e.verb + " it " + where
}
