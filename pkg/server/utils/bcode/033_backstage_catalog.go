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

package bcode

var (
	// ErrBackstageCatalogQuery is a catalog read with a malformed hub, namespace or link base.
	ErrBackstageCatalogQuery = NewBcode(400, 33001, "hub and excludeNamespaces take names (lower case, digits and -), and linkBase an http or https address")
)

var (
	// ErrBackstageCatalogHubUnreachable is a hub a Global Portal cannot read
	// the catalog from now. Backstage keeps that hub's entities as they were.
	ErrBackstageCatalogHubUnreachable = NewBcode(503, 33002, "the hub is unreachable")
	// ErrBackstageCatalogHub is a hub that answered a Global Portal's catalog read with an error.
	ErrBackstageCatalogHub = NewBcode(502, 33003, "the hub could not serve its catalog")
)

var (
	// ErrBackstageTemplateQuery is a templates read with a malformed component or trait name.
	ErrBackstageTemplateQuery = NewBcode(400, 33004, "components and traits take names (lower case, digits and -) or *, comma-separated")
)
