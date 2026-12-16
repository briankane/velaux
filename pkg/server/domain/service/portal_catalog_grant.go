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
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"

	"k8s.io/klog/v2"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
)

// portalCatalogGrantPrefix starts the ID of the grant the install makes to a
// Global Portal's catalog account. It is not installedGrantPrefix, whose
// grants the token integrations' pass takes back when they do not name them.
const portalCatalogGrantPrefix = "portal-catalog-"

// portalCatalogSets are what a portal's catalog account is granted: the
// catalog's entities, and the definition schemas its software templates are
// drawn from.
var portalCatalogSets = []string{"catalog-reader", "schema-reader"}

// keptByInstall is whether grant id is one the install keeps, which the API
// refuses to revoke.
func keptByInstall(id string) bool {
	return strings.HasPrefix(id, portalCatalogGrantPrefix)
}

func portalCatalogGrantID(set, account string) string {
	sum := sha256.Sum256([]byte(set + "/" + account))
	return portalCatalogGrantPrefix + hex.EncodeToString(sum[:12])
}

func (s *permissionSetServiceImpl) KeepPortalCatalogGrant(ctx context.Context, account string) error {
	grants, err := listGrants(ctx, s.Store, "")
	if err != nil {
		return err
	}
	want := map[string]string{}
	if account != "" {
		for _, set := range portalCatalogSets {
			want[portalCatalogGrantID(set, account)] = set
		}
	}
	var errs []error
	have := map[string]bool{}
	for _, g := range grants {
		if !strings.HasPrefix(g.ID, portalCatalogGrantPrefix) {
			continue
		}
		if set, ok := want[g.ID]; ok && g.Set == set && g.SubjectKind == model.GrantToServiceAccount && g.SubjectName == account && g.Project == model.AllProjects {
			have[g.ID] = true
			continue
		}
		if err := s.Store.Delete(ctx, &model.PermissionSetGrant{ID: g.ID}); err != nil {
			errs = append(errs, err)
			continue
		}
		klog.Infof("took back the install's %s grant to %s", g.Set, g.SubjectName)
	}
	for _, set := range portalCatalogSets {
		id := portalCatalogGrantID(set, account)
		if account == "" || have[id] {
			continue
		}
		g := &model.PermissionSetGrant{ID: id, Set: set, SubjectKind: model.GrantToServiceAccount, SubjectName: account,
			Project: model.AllProjects, Creator: installedCreator}
		if err := s.Store.Add(ctx, g); err != nil && !errors.Is(err, datastore.ErrRecordExist) {
			errs = append(errs, err)
		} else {
			klog.Infof("granted %s in every project to the Global Portal's service account %s, as the install asks", set, account)
		}
	}
	return errors.Join(errs...)
}
