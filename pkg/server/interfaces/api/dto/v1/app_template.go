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

import "encoding/json"

// AppTemplate is an Application template a project may install.
type AppTemplate struct {
	Name        string   `json:"name"`
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description,omitempty"`
	Category    string   `json:"category,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	Icon        string   `json:"icon,omitempty"`
	// Version is the one described: the newest release, unless another was asked for.
	Version string `json:"version"`
	// Versions are newest first.
	Versions []string `json:"versions"`
}

// ListAppTemplatesResponse are the Application templates a project may install.
type ListAppTemplatesResponse struct {
	Templates []AppTemplate `json:"templates"`
}

// AppTemplateDetail is what installing a template asks for.
type AppTemplateDetail struct {
	AppTemplate
	Readme string `json:"readme,omitempty"`
	// UISchema is the form for its parameters.
	UISchema json.RawMessage `json:"uiSchema,omitempty"`
	// Places are the project's envs, or the project alone with Tenants on.
	Places []AppTemplatePlace `json:"places"`
}

// AppTemplatePlace is an env an Application can be installed in, or with no name the project itself.
type AppTemplatePlace struct {
	Env   string `json:"env,omitempty"`
	Alias string `json:"alias,omitempty"`
	// Destinations are to choose from with Tenants on. An env goes to all of its targets.
	Destinations []AppTemplateDestination `json:"destinations,omitempty"`
}

// AppTemplateDestination is a namespace of a cluster the project may deploy to.
type AppTemplateDestination struct {
	Name      string `json:"name"`
	Cluster   string `json:"cluster"`
	Alias     string `json:"alias,omitempty"`
	Namespace string `json:"namespace"`
}

// InstallAppTemplateRequest is an Application to make from a template.
type InstallAppTemplateRequest struct {
	Name    string `json:"name" validate:"checkname"`
	Version string `json:"version,omitempty"`
	// Env is the env to install in, with Tenants off.
	Env string `json:"env,omitempty"`
	// Destinations are the names of where it goes. None is where the Application is.
	Destinations []string               `json:"destinations,omitempty"`
	Parameters   map[string]interface{} `json:"parameters,omitempty"`
}

// AppTemplatePreview is what an install would make, or why the hub refuses it.
type AppTemplatePreview struct {
	Refused string              `json:"refused,omitempty"`
	Objects []AppTemplateObject `json:"objects,omitempty"`
	// Unknown is set where the hub takes the Application and cannot say beforehand what it makes.
	Unknown bool `json:"unknown,omitempty"`
}

// AppTemplateObject is an object an install would make, without what is in it.
type AppTemplateObject struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Component string `json:"component,omitempty"`
}

// InstallAppTemplateResponse names the Application that was made.
type InstallAppTemplateResponse struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// RunsIn are the namespaces it goes to.
	RunsIn []ClusterTarget `json:"runsIn"`
	// ConfigNamespace is where the project's Configs are, which have to be sent to any other namespace it runs in.
	ConfigNamespace string `json:"configNamespace"`
}

// ApplicationTemplateDetail is the template an application is made from, and the form that changes it. AppTemplate's version is
// the one the form is for.
type ApplicationTemplateDetail struct {
	AppTemplate
	// Installed is the version the application runs.
	Installed string `json:"installed"`
	// Update is the newest release, where the application runs an older version.
	Update string `json:"update,omitempty"`
	// Withdrawn is set where the hub has no such template, or not at this version, for the project any more.
	Withdrawn bool            `json:"withdrawn,omitempty"`
	UISchema  json.RawMessage `json:"uiSchema,omitempty"`
	// Parameters are those the version takes. A secret is held by a stand-in, which a change sends back to keep it.
	Parameters map[string]interface{} `json:"parameters"`
	// Dropped are the parameters set now that the version does not take.
	Dropped []string `json:"dropped,omitempty"`
	// Generation is of the Application this was read from.
	Generation int64 `json:"generation"`
	// Objects are what the application has made.
	Objects []ApplicationTemplateObject `json:"objects"`
	// ConfigNamespace is where the project's Configs are.
	ConfigNamespace string `json:"configNamespace"`
}

// ApplicationTemplateObject is an object an application has made.
type ApplicationTemplateObject struct {
	Kind      string `json:"kind"`
	Name      string `json:"name"`
	Namespace string `json:"namespace,omitempty"`
	Cluster   string `json:"cluster,omitempty"`
}

// ChangeApplicationTemplateRequest moves an application to a version of its template, with all of its parameters.
type ChangeApplicationTemplateRequest struct {
	Version    string                 `json:"version" validate:"required"`
	Parameters map[string]interface{} `json:"parameters,omitempty"`
	// Generation is of the Application the change was made to.
	Generation int64 `json:"generation" validate:"required"`
	// Revision is the one the parameters were read from, if any.
	Revision string `json:"revision,omitempty"`
}

// ApplicationTemplateChange is what a change does, or why the hub refuses it.
type ApplicationTemplateChange struct {
	Refused string `json:"refused,omitempty"`
	// Unchanged is set where there is nothing to save.
	Unchanged  bool              `json:"unchanged,omitempty"`
	From       string            `json:"from"`
	To         string            `json:"to"`
	Parameters []ParameterChange `json:"parameters"`
	// Objects are all it makes afterwards, and what it no longer makes.
	Objects []ObjectChange `json:"objects"`
	// Unknown is set where the hub takes the change and cannot say beforehand what it makes.
	Unknown bool `json:"unknown,omitempty"`
}

// The ways a parameter or an object changes.
const (
	ChangeAdded   = "added"
	ChangeRemoved = "removed"
	ChangeChanged = "changed"
)

// ParameterChange is a parameter whose value changes. A hidden one says only that it does.
type ParameterChange struct {
	Name   string      `json:"name"`
	Label  string      `json:"label,omitempty"`
	Change string      `json:"change"`
	Was    interface{} `json:"was,omitempty"`
	Is     interface{} `json:"is,omitempty"`
	Hidden bool        `json:"hidden,omitempty"`
}

// ObjectChange is an object and how it changes, or no change.
type ObjectChange struct {
	AppTemplateObject
	Change string `json:"change,omitempty"`
}
