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
	"slices"

	"k8s.io/klog/v2"

	"github.com/kubevela/velaux/pkg/server/domain/hubidentity"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
)

// OnHub is the username and groups ctx's call acts on the hub as, for u: the only ones to hand its API server, where any
// binding may name a group. A group u has on the Global Portal's word alone is left out unless the hub takes every
// project role on that word, since VelaUX cannot tell what a binding gives.
func OnHub(ctx context.Context, store datastore.DataStore, u *model.User) (string, []string) {
	known := *u
	known.Groups = slices.Clone(u.Groups)
	fromScim := func(g string) bool { return slices.Contains(u.ScimGroups, g) && !slices.Contains(u.SignInGroups, g) }
	if slices.ContainsFunc(known.Groups, fromScim) {
		own, all, err := scimGroupsTaken(ctx, store, u.Name)
		if err != nil {
			klog.Errorf("the SCIM groups of %q are left out on the hub, as what it takes from the portal cannot be read: %s", u.Name, err.Error())
		}
		if !all {
			known.Groups = slices.DeleteFunc(known.Groups, func(g string) bool { return fromScim(g) && !slices.Contains(own, g) })
		}
	}
	return hubidentity.Of(&known, SignInConnectorFrom(ctx))
}

// scimGroupsTaken are the groups this VelaUX's own SCIM directory has the user in, and whether the hub takes the
// portal's too.
func scimGroupsTaken(ctx context.Context, store datastore.DataStore, user string) (own []string, all bool, err error) {
	t := model.NewPortalTrust()
	if err := store.Get(ctx, t); err != nil && !errors.Is(err, datastore.ErrRecordNotExist) {
		return nil, false, err
	}
	if t.PortalProjectRoles == model.PortalRolesAll {
		return nil, true, nil
	}
	entities, err := store.List(ctx, &model.ScimGroup{}, &datastore.ListOptions{})
	if err != nil {
		return nil, false, err
	}
	groups := make([]*model.ScimGroup, 0, len(entities))
	for _, e := range entities {
		groups = append(groups, e.(*model.ScimGroup))
	}
	return scimGroupsOf(groups, user), false, nil
}
