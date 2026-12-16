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

// Command backstage-template-schemas writes the parameter schemas the
// Backstage template tests read: for each definition file given, the OpenAPI
// schema and the default UI schema KubeVela's controller would write to its
// schema ConfigMap, as <type>-<name>.json.
//
//	go run ./hack/backstage-template-schemas -out <dir> <definition.cue>...
//
// The shipped definitions come from a kubevela checkout:
//
//	git -C ../kubevela archive v1.12.0 vela-templates/definitions/internal | tar -x -C /tmp/defs
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"github.com/kubevela/pkg/cue/cuex"
	"github.com/oam-dev/kubevela/pkg/definition"
	"github.com/oam-dev/kubevela/pkg/schema"
)

func main() {
	out := flag.String("out", "", "directory to write the schemas to")
	flag.Parse()
	if *out == "" || flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: backstage-template-schemas -out <dir> <definition.cue>...")
		os.Exit(2)
	}
	// Offline: no cluster's external CUE packages.
	cuex.EnableExternalPackageForDefaultCompiler = false
	failed := 0
	for _, path := range flag.Args() {
		if err := write(*out, path); err != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", path, err)
			failed++
		}
	}
	fmt.Printf("%d written, %d failed\n", flag.NArg()-failed, failed)
	if failed > 0 {
		os.Exit(1)
	}
}

func write(out, path string) error {
	src, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return err
	}
	def := definition.Definition{}
	if err := def.FromCUEString(string(src), nil); err != nil {
		return err
	}
	template, _, err := unstructuredString(def.Object, "spec", "schematic", "cue", "template")
	if err != nil {
		return err
	}
	ps, err := schema.GenerateParameterSchemas(context.Background(), template)
	if err != nil {
		return err
	}
	kind := map[string]string{"ComponentDefinition": "component", "TraitDefinition": "trait"}[def.GetKind()]
	if kind == "" {
		return fmt.Errorf("a %s, not a component or trait", def.GetKind())
	}
	body, err := json.MarshalIndent(map[string]any{
		"name":        def.GetName(),
		"annotations": def.GetAnnotations(),
		"labels":      def.GetLabels(),
		"spec":        withoutSchematic(def.Object["spec"]),
		"openapi":     ps.OpenAPI,
		"ui":          ps.UI,
	}, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(out, kind+"-"+def.GetName()+".json"), append(body, '\n'), 0o600)
}

// withoutSchematic is a definition's spec less its template, which the tests
// read through the schemas alone.
func withoutSchematic(spec any) any {
	m, ok := spec.(map[string]any)
	if !ok {
		return spec
	}
	out := map[string]any{}
	for k, v := range m {
		if k != "schematic" && k != "status" {
			out[k] = v
		}
	}
	return out
}

func unstructuredString(obj map[string]any, path ...string) (string, bool, error) {
	var cur any = obj
	for _, p := range path {
		m, ok := cur.(map[string]any)
		if !ok {
			return "", false, fmt.Errorf("no %v", path)
		}
		cur = m[p]
	}
	s, ok := cur.(string)
	if !ok {
		return "", false, fmt.Errorf("no %v", path)
	}
	return s, true, nil
}
