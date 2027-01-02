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

package v1

import "time"

// PublishedAppTemplate is an Application template on the hub, as the Platform sees it.
type PublishedAppTemplate struct {
	// Version is the newest release, and is empty where nothing has been published.
	AppTemplate
	// Problem is why the version last sent to the hub is not published.
	Problem string `json:"problem,omitempty"`
	// Installs are absent for somebody who may not list every project's Applications.
	Installs *AppTemplateInstalls `json:"installs,omitempty"`
	// Access is who may install it, and is absent with Tenants off.
	Access *AppTemplateAccess `json:"access,omitempty"`
	// Changed is that a definition its newest release uses is not what it was when that was published.
	Changed bool `json:"changed,omitempty"`
}

// AppTemplateInstalls count the Applications made from a template.
type AppTemplateInstalls struct {
	Total int `json:"total"`
	// Behind are those on a version older than the newest release.
	Behind int `json:"behind"`
}

// AppTemplateAccess is who may install a template.
type AppTemplateAccess struct {
	// Role is the one that grants it.
	Role     string      `json:"role"`
	Everyone bool        `json:"everyone,omitempty"`
	Tenants  []NameAlias `json:"tenants"`
	// Projects are those given it by themselves.
	Projects []NameAlias `json:"projects"`
}

// ListPublishedAppTemplatesResponse are the hub's Application templates.
type ListPublishedAppTemplatesResponse struct {
	Templates []PublishedAppTemplate `json:"templates"`
}

// PublishedAppTemplateDetail is a template with its versions and what is made from it.
type PublishedAppTemplateDetail struct {
	PublishedAppTemplate
	Readme   string               `json:"readme,omitempty"`
	Releases []AppTemplateRelease `json:"releases"`
	Made     []AppTemplateMade    `json:"made"`
}

// AppTemplateRelease is a published version.
type AppTemplateRelease struct {
	Version     string                  `json:"version"`
	Published   time.Time               `json:"published"`
	Installs    int                     `json:"installs"`
	Definitions []AppTemplateDefinition `json:"definitions"`
}

// AppTemplateDefinition is a definition an install uses, with no grant of its own on it.
type AppTemplateDefinition struct {
	Kind    string `json:"kind"`
	Type    string `json:"type"`
	Version string `json:"version,omitempty"`
	// Changed is that it has changed on the hub since the template was published, and Now is its version there, where it
	// has one. Gone is that the hub has it no more.
	Changed bool   `json:"changed,omitempty"`
	Now     string `json:"now,omitempty"`
	Gone    bool   `json:"gone,omitempty"`
}

// AppTemplateMade is an Application made from a template.
type AppTemplateMade struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Project   string `json:"project,omitempty"`
	Version   string `json:"version"`
	Behind    bool   `json:"behind,omitempty"`
}

// ListAppTemplateRegistriesResponse are the names of the registries templates can be published from.
type ListAppTemplateRegistriesResponse struct {
	Registries []string `json:"registries"`
}

// RegistryAppTemplate is a template in a registry.
type RegistryAppTemplate struct {
	Name string `json:"name"`
	// Versions are newest first.
	Versions []string `json:"versions"`
	// Newest is the newest release, or the newest of all where none is one.
	Newest string `json:"newest"`
	// Published are the versions the hub has under this name.
	Published []string `json:"published"`
}

// ListRegistryAppTemplatesResponse are the templates in a registry.
type ListRegistryAppTemplatesResponse struct {
	Templates []RegistryAppTemplate `json:"templates"`
}

// PublishAppTemplateRequest names a version of a template in a registry.
type PublishAppTemplateRequest struct {
	Registry string `json:"registry" validate:"required"`
	Name     string `json:"name" validate:"checkname"`
	Version  string `json:"version" validate:"required"`
}

// AppTemplatePublishCheck is what publishing a version would do, or why it would be refused.
type AppTemplatePublishCheck struct {
	AppTemplate
	Readme string `json:"readme,omitempty"`
	// Published is set where the hub has this very version.
	Published bool `json:"published,omitempty"`
	// Problems are all there is to put right first.
	Problems    []string                `json:"problems"`
	Definitions []AppTemplateDefinition `json:"definitions"`
}

// PublishAppTemplateResponse is the version published.
type PublishAppTemplateResponse struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	// Pending is set where the hub had not answered in time.
	Pending bool `json:"pending,omitempty"`
}
