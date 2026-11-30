/*
Copyright 2021 The KubeVela Authors.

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
package utils

import (
	"strings"

	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/util/validation"

	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/crate/naming"
)

// DefinitionType is a type as an Application writes it: a definition's name, or a
// crate's crate/line/name, either optionally pinned as @version.
type DefinitionType struct {
	Crate string
	Line  string
	Name  string
	// Object is the name of the definition object the type resolves to.
	Object  string
	Version string
}

// ParseDefinitionType reads typ, saying whether it is well formed. The version is
// not checked here.
func ParseDefinitionType(typ string) (DefinitionType, bool) {
	ref, version, _ := strings.Cut(typ, "@")
	parts := strings.Split(ref, "/")
	switch len(parts) {
	case 1:
		return DefinitionType{Name: ref, Object: ref, Version: version}, ref != ""
	case 3:
		crate, line, name := parts[0], parts[1], parts[2]
		if len(validation.IsDNS1123Label(crate)) > 0 || !naming.IsValidAPIVersion(line) || len(validation.IsDNS1123Subdomain(name)) > 0 {
			return DefinitionType{}, false
		}
		return DefinitionType{Crate: crate, Line: line, Name: name, Object: naming.DefinitionName(crate, line, name), Version: version}, true
	default:
		return DefinitionType{}, false
	}
}

// DefinitionTypeKey names typ's definition object, and its pin if any, with no
// slash, so it can stand in a URL path segment or a permission resource. A type
// that does not parse is its own key.
func DefinitionTypeKey(typ string) string {
	t, ok := ParseDefinitionType(typ)
	if !ok {
		return typ
	}
	if t.Version != "" {
		return t.Object + "@" + t.Version
	}
	return t.Object
}

// TypeOfDefinition is how an Application names def: crate/line/name for a
// crate's, which KubeVela refuses by the object's own name, and the object's name
// for any other. A crate's definition is known by spec.crate and spec.apiVersion,
// or the labels the crate render service stamps; its short name comes from the
// full-name annotation, since the name label is cut to 63 characters, then the
// label, then the object name after its crate-line- prefix.
func TypeOfDefinition(def *unstructured.Unstructured) string {
	name, labels := def.GetName(), def.GetLabels()
	crate, _, _ := unstructured.NestedString(def.Object, "spec", "crate")
	line, _, _ := unstructured.NestedString(def.Object, "spec", "apiVersion")
	if crate == "" || line == "" {
		crate, line = labels[types.LabelDefinitionCrate], labels[types.LabelDefinitionCrateAPIVersion]
	}
	if crate == "" || line == "" {
		return name
	}
	prefix := crate + "-" + line + "-"
	short := ""
	if full := def.GetAnnotations()[types.AnnoDefinitionCrateFullName]; strings.HasPrefix(full, prefix) {
		short = strings.TrimPrefix(full, prefix)
	} else if l := labels[types.LabelDefinitionName]; l != "" {
		short = l
	} else if strings.HasPrefix(name, prefix) {
		short = strings.TrimPrefix(name, prefix)
	}
	if short == "" {
		return name
	}
	return crate + "/" + line + "/" + short
}
