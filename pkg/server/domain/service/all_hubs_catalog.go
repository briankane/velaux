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
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"sort"
	"strings"
	"sync"

	"k8s.io/klog/v2"

	"github.com/kubevela/velaux/pkg/server/domain/service/backstagecatalog"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// hubCatalogPath is where a hub serves its Backstage catalog.
const hubCatalogPath = "/api/v1/catalog/backstage/catalog-info.yaml"

// catalogLeftOut remembers the hubs logged as left out of the catalog index,
// so each is logged once.
var catalogLeftOut sync.Map

// CatalogHubs is the hubs whose Backstage catalog the caller may read on a
// portal: every hub they may enter, by name, but those last seen serving no
// catalog. A hub that is down, or not checked yet, stays in, so Backstage
// keeps its entities rather than dropping its Location.
func (f *allHubsServiceImpl) CatalogHubs(ctx context.Context, user string) ([]string, error) {
	hubs, err := f.hubsFor(ctx, HubRead{}, user)
	if err != nil {
		return nil, err
	}
	names := []string{}
	for _, h := range hubs {
		if h.Health != nil && h.Health.LastSeen != nil && !h.Health.BackstageCatalog {
			if _, logged := catalogLeftOut.LoadOrStore(h.Name, true); !logged {
				klog.Infof("hub %s is left out of the Backstage catalog: its VelaUX does not serve one", h.Name)
			}
			continue
		}
		catalogLeftOut.Delete(h.Name)
		names = append(names, h.Name)
	}
	sort.Strings(names)
	return names, nil
}

// HubCatalog is one hub's Backstage catalog, read as the caller through the
// All Hubs cache: the hub's Domain, then its entities, every name qualified
// with the hub. A hub that cannot be read now is ErrBackstageCatalogHubUnreachable,
// wrapping a HubBusyError where it asked to be left a while.
func (f *allHubsServiceImpl) HubCatalog(ctx context.Context, user, hub string, read CatalogRead) ([]backstagecatalog.Entity, error) {
	hubs, err := f.hubsFor(ctx, HubRead{Hub: hub}, user)
	if err != nil {
		return nil, err
	}
	h := hubs[0]
	q := url.Values{}
	q.Set("hub", h.Name)
	q.Set("excludeNamespaces", strings.Join(read.ExcludeNamespaces, ","))
	if read.LinkBase != "" {
		q.Set("linkBase", read.LinkBase)
	}
	ctx, cancel := context.WithTimeout(ctx, hubReadTimeout)
	defer cancel()
	_, e := f.answer(ctx, h.Name, hubCatalogPath+"?"+q.Encode(), user, false)
	if e.err != nil {
		return nil, catalogReadError(h.Name, e.err)
	}
	var entities []backstagecatalog.Entity
	if err := json.Unmarshal(e.body, &entities); err != nil {
		return nil, bcode.ErrBackstageCatalogHub.SetMessage(fmt.Sprintf("hub %s served a catalog that could not be read: %s", h.Name, err))
	}
	return append([]backstagecatalog.Entity{backstagecatalog.HubDomain(h.Name, h.Alias, read.LinkBase)}, entities...), nil
}

// catalogReadError is why hub's catalog could not be read, as Backstage
// should take it: a read to try again later, a refusal, or the hub's error.
func catalogReadError(hub string, err error) error {
	var busy *HubBusyError
	var code *bcode.Bcode
	switch {
	case errors.As(err, &busy):
		return fmt.Errorf("%w: %w", bcode.ErrBackstageCatalogHubUnreachable.SetMessage("hub "+hub+" is busy"), busy)
	case errors.Is(err, bcode.ErrHubUnreachable), errors.Is(err, context.DeadlineExceeded), errors.Is(err, context.Canceled):
		return bcode.ErrBackstageCatalogHubUnreachable.SetMessage("hub " + hub + " is unreachable")
	case errors.Is(err, errNoPermission):
		return bcode.ErrForbidden.SetMessage("hub " + hub + ": " + errNoPermission.Error())
	case errors.As(err, &code) && code.HTTPCode < 500:
		return code
	}
	return bcode.ErrBackstageCatalogHub.SetMessage("hub " + hub + " could not serve its catalog: " + reason(err))
}
