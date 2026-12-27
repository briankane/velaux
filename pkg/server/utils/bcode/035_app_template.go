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
	// ErrAppTemplatesNotServed means the hub does not say which templates a project may install
	ErrAppTemplatesNotServed = NewBcode(400, 35001, "this hub does not serve Application templates")
	// ErrAppTemplateNotFound means no template of that name and version is there for the project
	ErrAppTemplateNotFound = NewBcode(404, 35002, "the project has no such template, or no such version of it")
	// ErrAppTemplatePlace means an env or a destination that is not the project's
	ErrAppTemplatePlace = NewBcode(400, 35003, "the project cannot install there")
	// ErrAppTemplateNameTaken means an Application of that name is there already
	ErrAppTemplateNameTaken = NewBcode(409, 35004, "an application of this name already exists. Choose another name")
	// ErrAppTemplateRefused means the hub refused the install; the message says why
	ErrAppTemplateRefused = NewBcode(400, 35005, "the hub refused the install")
)
