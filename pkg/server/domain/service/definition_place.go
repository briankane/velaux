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
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/access"

	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// Where a definition is: its project's namespace, that of a Tenant above the project, or the system namespace.
const (
	definitionScopeProject = "project"
	definitionScopeTenant  = "tenant"
	definitionScopeGlobal  = "global"
)

// DefinitionScope is where a request's definition is looked for. Project
// names the project whose namespace holds its own; Scope is "project",
// "tenant", "global", or empty for the project's one, else its nearest
// Tenant's, else the global one, as KubeVela finds a definition for an
// Application in the project's namespace.
type DefinitionScope struct {
	Project string
	Scope   string
}

type definitionScopeKey struct{}

// WithDefinitionScope sets where the definition services called with ctx look.
// Without it they look in the system namespace alone.
func WithDefinitionScope(ctx context.Context, scope DefinitionScope) context.Context {
	return context.WithValue(ctx, definitionScopeKey{}, scope)
}

func definitionScopeFrom(ctx context.Context) DefinitionScope {
	scope, _ := ctx.Value(definitionScopeKey{}).(DefinitionScope)
	return scope
}

// definitionPlace is where a definition is read and written: a namespace and
// the clients for it. Definitions are read as VelaUX, behind VelaUX's own
// permissions, as a project member's Kubernetes role holds none. A project's
// are written as VelaUX too; a Tenant's and the system namespace's as the user.
type definitionPlace struct {
	namespace string
	scope     string
	read      client.Client
	write     client.Client
}

// systemPlace is the system namespace, where the platform's definitions are.
func (d *definitionServiceImpl) systemPlace() definitionPlace {
	return definitionPlace{namespace: types.DefaultKubeVelaNS, scope: definitionScopeGlobal, read: d.ServerKubeClient, write: d.KubeClient}
}

// placeOf is where the definition kind/name of the request's scope is. A Tenant's or a global one the request's project may not use
// is not found, as one that does not exist is.
func (d *definitionServiceImpl) placeOf(ctx context.Context, kind, name string) (definitionPlace, error) {
	global := d.systemPlace()
	scope := definitionScopeFrom(ctx)
	switch scope.Scope {
	case definitionScopeGlobal:
		return global, d.toldOf(ctx, scope.Project, global.namespace, kind, name)
	case definitionScopeProject, definitionScopeTenant, "":
	default:
		return definitionPlace{}, bcode.ErrDefinitionScope
	}
	if scope.Project == "" {
		if scope.Scope != "" {
			return definitionPlace{}, bcode.ErrProjectIsNotExist
		}
		return global, nil
	}
	namespace, err := projectNamespace(ctx, d.Store, scope.Project)
	if err != nil {
		return definitionPlace{}, err
	}
	project := definitionPlace{namespace: namespace, scope: definitionScopeProject, read: d.ServerKubeClient, write: d.ServerKubeClient}
	if scope.Scope == definitionScopeProject {
		return project, nil
	}
	var places []definitionPlace
	if scope.Scope == "" {
		places = append(places, project)
	}
	tenants, err := d.tenantPlaces(ctx, namespace)
	if err != nil {
		return definitionPlace{}, err
	}
	for _, place := range append(places, tenants...) {
		def := &unstructured.Unstructured{}
		def.SetAPIVersion(definitionAPIVersion)
		def.SetKind(kind)
		err = place.read.Get(ctx, client.ObjectKey{Namespace: place.namespace, Name: name}, def)
		if apierrors.IsNotFound(err) {
			continue
		}
		if err != nil {
			return definitionPlace{}, err
		}
		if place.scope == definitionScopeTenant {
			return place, d.toldOf(ctx, scope.Project, place.namespace, kind, name)
		}
		return place, nil
	}
	if scope.Scope == definitionScopeTenant {
		return definitionPlace{}, bcode.ErrDefinitionNotFound
	}
	return global, d.toldOf(ctx, scope.Project, global.namespace, kind, name)
}

// tenantPlaces are the namespaces of the Tenants above the project in namespace, nearest first; none with VelaUX off
// Tenants. One the project shares with its Tenant is the project's place already.
func (d *definitionServiceImpl) tenantPlaces(ctx context.Context, namespace string) ([]definitionPlace, error) {
	if _, ok := d.Store.(*tenancy.Store); !ok {
		return nil, nil
	}
	above, err := access.TenantNamespacesAbove(ctx, d.ServerKubeClient, namespace)
	if err != nil {
		return nil, err
	}
	var places []definitionPlace
	for _, ns := range above {
		if ns != namespace {
			places = append(places, definitionPlace{namespace: ns, scope: definitionScopeTenant, read: d.ServerKubeClient, write: d.KubeClient})
		}
	}
	return places, nil
}

// toldOf refuses, as not found, a definition in home, not the project's own, that the project may not use. No project is the hub's own request.
func (d *definitionServiceImpl) toldOf(ctx context.Context, project, home, kind, name string) error {
	if project == "" {
		return nil
	}
	may, err := projectMayUse(ctx, d.Store, d.ServerKubeClient, project, strings.ToLower(strings.TrimSuffix(kind, "Definition")))
	if err != nil {
		return err
	}
	if may != nil && !may(home, name) {
		return bcode.ErrDefinitionNotFound
	}
	return nil
}

// withProjectDefinitions is the definitions a project can use: its own, then
// inherited, each home's in the order KubeVela looks in them after the
// project's, the global ones last. One of the same name nearer the project
// overrides those after it.
//
// A picker (not all) asks for the namespaces its Applications run in, and gets
// one definition per name: the project's where its namespace is among them,
// usable only there; else the nearest inherited one, as KubeVela finds no other.
func withProjectDefinitions(project []*apisv1.DefinitionBase, inherited [][]*apisv1.DefinitionBase, projectNamespace string, namespaces []string, all bool) []*apisv1.DefinitionBase {
	inProject := len(namespaces) == 0 || slices.Contains(namespaces, projectNamespace)
	nearer, offered := map[string]bool{}, map[string]bool{}
	var out []*apisv1.DefinitionBase
	for _, def := range project {
		def.Namespace, def.Scope = projectNamespace, definitionScopeProject
		nearer[def.Name] = true
		if !all {
			if !inProject {
				continue
			}
			for _, ns := range namespaces {
				if ns != projectNamespace {
					def.UnusableIn = append(def.UnusableIn, ns)
				}
			}
		}
		offered[def.Name] = true
		out = append(out, def)
	}
	for _, home := range inherited {
		for _, def := range home {
			def.Overridden = nearer[def.Name]
			if all || !offered[def.Name] {
				out = append(out, def)
			}
		}
		for _, def := range home {
			nearer[def.Name], offered[def.Name] = true, true
		}
	}
	return out
}
