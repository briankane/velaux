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

package tenancy

import (
	"context"
	"slices"

	rbacv1 "k8s.io/api/rbac/v1"

	"github.com/kubevela/velaux/pkg/server/domain/hubidentity"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
)

// hubNames pairs VelaUX's users with what the hub's API server calls them: Tenants and Projects name the hub's, and
// VelaUX's own records its own.
type hubNames struct{ onHub, inVelaUX map[string]string }

func (s *Store) hubNames(ctx context.Context) (hubNames, error) {
	n := hubNames{onHub: map[string]string{}, inVelaUX: map[string]string{}}
	if len(hubidentity.Connectors) == 0 {
		return n, nil
	}
	users, err := s.DataStore.List(ctx, &model.User{}, nil)
	if err != nil {
		return n, err
	}
	for _, e := range users {
		if u := e.(*model.User); u.HubName != "" {
			n.onHub[u.Name], n.inVelaUX[u.HubName] = u.HubName, u.Name
		}
	}
	return n, nil
}

// members are one project's members under VelaUX's names. Somebody named both ways, as while their grants are moved
// from one to the other, is one member with the roles of both.
func (n hubNames) members(on []*model.ProjectUser) []*model.ProjectUser {
	at := map[string]*model.ProjectUser{}
	var out []*model.ProjectUser
	for _, u := range on {
		if name := n.inVelaUX[u.Username]; name != "" {
			u.Username = name
		}
		if same := at[u.Username]; same != nil {
			same.UserRoles, same.GroupRoles = union(same.UserRoles, u.UserRoles), union(same.GroupRoles, u.GroupRoles)
			continue
		}
		at[u.Username] = u
		out = append(out, u)
	}
	return out
}

func union(a, b []string) []string {
	for _, v := range b {
		if !slices.Contains(a, v) {
			a = append(a, v)
		}
	}
	return a
}

// subject puts a VelaUX user picked for a Tenant under the name the hub knows them by.
func (n hubNames) subject(s *rbacv1.Subject) {
	if name := n.onHub[s.Name]; name != "" && s.Kind == rbacv1.UserKind {
		s.Name = name
	}
}

// memberOnHub is u, a member VelaUX writes or removes, under the name the hub knows them by. One the Project still
// has under VelaUX's own name is written there, until their grants are moved.
func (s *Store) memberOnHub(ctx context.Context, u *model.ProjectUser) (*model.ProjectUser, error) {
	n, err := s.hubNames(ctx)
	if err != nil || n.onHub[u.Username] == "" {
		return u, err
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	p := h.project(u.ProjectName)
	if p == nil {
		return nil, datastore.ErrRecordNotExist
	}
	on := own(p)
	_, old := on[u.Username]
	if _, moved := on[n.onHub[u.Username]]; old && !moved {
		return u, nil
	}
	known := *u
	known.Username = n.onHub[u.Username]
	return &known, nil
}
