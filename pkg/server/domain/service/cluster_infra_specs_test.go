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
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const overriding = `{"components":[{"name":"gw","properties":{"a":1},"traits":[{"type":"scaler"}],"type":"helmchart"}]}`

// anIngress is a plane published at 1.0.0 as KubeVela does it, with its definitions at their versions.
func anIngress() (*v1beta1.ClusterPlane, *v1beta1.ClusterPlaneRevision) {
	gw := fleetComponent("gw", "helmchart", `{"chart":"envoy","password":"`+neverShown+`","version":"1.5.0"}`)
	gw.Traits = []common.ApplicationTrait{{Type: "scaler", Properties: raw(`{"replicas":2}`)}}
	p := &v1beta1.ClusterPlane{ObjectMeta: fleetMeta("ingress"), Spec: v1beta1.ClusterPlaneSpec{Description: "Gateway", Parameter: "// +usage=How many\nreplicas: *2 | int\ndomain: string\n",
		Components: []common.ApplicationComponent{gw}, Sources: []v1beta1.ClusterPlaneSource{{Name: "allow", Type: "http-get"}},
		Policies: []v1beta1.AppPolicy{{Name: "less", Type: "override", Properties: raw(overriding)}}}}
	p.Annotations = map[string]string{v1alpha1.AnnotationPlaneVersion: "1.0.0"}
	r := &v1beta1.ClusterPlaneRevision{ObjectMeta: fleetMeta("ingress-v1.0.0"), Spec: v1beta1.ClusterPlaneRevisionSpec{Version: "1.0.0", Hash: kvtenancy.SpecHash(p.Spec), Plane: *p.Spec.DeepCopy()}}
	at := &r.Spec.Plane
	at.Components[0].Type, at.Components[0].Traits[0].Type, at.Sources[0].Type = "helmchart@v1.2.0", "scaler@v1.0.0", "http-get@v2.0.0"
	at.Policies[0].Properties = raw(strings.NewReplacer(`"scaler"`, `"scaler@v1.0.0"`, `"helmchart"`, `"helmchart@v1.2.0"`).Replace(overriding))
	return p, r
}

func specOf(t *testing.T, h *fleetHub, of ClusterSpecKind, name string) *apisv1.ClusterSpecToEdit {
	t.Helper()
	got, err := h.svc.ClusterSpec(visiting("niamh"), of, fleetNamespace, name)
	require.NoError(t, err)
	return got
}

func planeNow(t *testing.T, h *fleetHub, name string) *v1beta1.ClusterPlane {
	t.Helper()
	p := &v1beta1.ClusterPlane{}
	require.NoError(t, h.cli.Get(context.Background(), client.ObjectKey{Namespace: fleetNamespace, Name: name}, p))
	return p
}

func detailPlane(t *testing.T, h *fleetHub, user, name string) *apisv1.ClusterPlane {
	t.Helper()
	got, err := h.svc.DetailClusterPlane(visiting(user), fleetNamespace, name)
	require.NoError(t, err)
	return got
}

func TestAPublishedPlaneHasNoChanges(t *testing.T) {
	p, r := anIngress()
	h := editing(t, p, r)
	got := detailPlane(t, h, "niamh", "ingress")
	assert.False(t, got.Unpublished.Changed, "the versions that publishing puts on definitions are not changes: %v", got.Unpublished.Changes)
	assert.True(t, got.Unpublished.Editable)
	assert.Equal(t, "helmchart", got.Unpublished.Spec.Components[0].Type)
	assert.Equal(t, []apisv1.ClusterPlaneParameter{{Name: "replicas", Type: "int", Description: "How many"}, {Name: "domain", Type: "string", Required: true}}, got.Unpublished.Spec.Parameters)
	var written v1beta1.ClusterPlaneSpec
	require.NoError(t, json.Unmarshal(specOf(t, h, ClusterSpecPlane, "ingress").Published, &written))
	assert.Equal(t, r.Spec.Hash, kvtenancy.SpecHash(written), "the version is given as it was written")
	assert.False(t, detailPlane(t, h, "oisin", "ingress").Unpublished.Editable)
}

func TestEditPublishAndDiscardAPlane(t *testing.T) {
	p, r := anIngress()
	h := editing(t, p, r)
	edit := specOf(t, h, ClusterSpecPlane, "ingress")
	spec := strings.NewReplacer(`"1.5.0"`, `"1.6.0"`, `"Gateway"`, `"Gateway API"`).Replace(string(edit.Spec))
	change := apisv1.EditClusterSpecRequest{Spec: json.RawMessage(spec), Version: edit.Version,
		Steps: &[]apisv1.WorkflowStep{{WorkflowStepBase: apisv1.WorkflowStepBase{Name: "go", Type: "apply-component", Properties: map[string]interface{}{"component": "gw"}}}}}
	left, err := h.svc.EditClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "ingress", change)
	require.NoError(t, err)
	now := planeNow(t, h, "ingress")
	assert.Empty(t, now.Annotations, "nothing is published by an edit")
	assert.Equal(t, left.Version, specOf(t, h, ClusterSpecPlane, "ingress").Version)
	now.Status.Conditions = []metav1.Condition{{Type: "Published", Status: metav1.ConditionFalse, Reason: "Draft"}}
	require.NoError(t, h.svc.KubeClient.Update(visiting("niamh"), now))
	assert.Equal(t, left.Version, specOf(t, h, ClusterSpecPlane, "ingress").Version, "what KubeVela says of it is no change to it")
	assert.Equal(t, "go", now.Spec.Workflow.Steps[0].Name)
	assert.Contains(t, h.calls, fleetCall{"update", "ClusterPlane", "niamh", "kubevela:ux:reader"})

	want := []apisv1.ClusterSpecChange{
		{Section: "components", Name: "gw", Kind: "changed", Fields: []apisv1.ClusterSpecFieldChange{{Path: "properties.version", Kind: "changed"}}},
		{Section: "workflow", Name: "go", Kind: "added"},
		{Section: "details", Name: "description", Kind: "changed", Fields: []apisv1.ClusterSpecFieldChange{{Path: "description", Kind: "changed"}}},
	}
	shown := detailPlane(t, h, "oisin", "ingress")
	assert.Equal(t, want, shown.Unpublished.Changes, "what a value is can be a password")
	assert.NotContains(t, shownAs(t, shown), neverShown)
	want[0].Fields[0].From, want[0].Fields[0].To = "1.5.0", "1.6.0"
	want[2].Fields[0].From, want[2].Fields[0].To = "Gateway", "Gateway API"
	assert.Equal(t, want, specOf(t, h, ClusterSpecPlane, "ingress").Changes)

	_, err = h.svc.EditClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "ingress", change)
	isCode(t, bcode.ErrClusterSpecChanged, err, "it was changed since")

	for version, code := range map[string]*bcode.Bcode{"1.0.0": bcode.ErrClusterSpecVersionTaken, "v1.0.0": bcode.ErrClusterSpecVersionTaken, "1.1": bcode.ErrClusterSpecVersion, "": bcode.ErrClusterSpecVersion} {
		_, err = h.svc.PublishClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "ingress", apisv1.PublishClusterSpecRequest{Publish: version, Version: left.Version})
		isCode(t, code, err, version)
	}
	left, err = h.svc.PublishClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "ingress", apisv1.PublishClusterSpecRequest{Publish: "v1.1.0", Version: left.Version})
	require.NoError(t, err)
	assert.Equal(t, "1.1.0", planeNow(t, h, "ingress").Annotations[v1alpha1.AnnotationPlaneVersion])
	assert.Equal(t, "1.1.0", detailPlane(t, h, "niamh", "ingress").Unpublished.Publishing)

	_, err = h.svc.DiscardClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "ingress", left.Version)
	require.NoError(t, err)
	now = planeNow(t, h, "ingress")
	assert.Equal(t, r.Spec.Hash, kvtenancy.SpecHash(now.Spec))
	assert.Equal(t, "1.0.0", now.Annotations[v1alpha1.AnnotationPlaneVersion], "it is that version again")
	assert.False(t, detailPlane(t, h, "niamh", "ingress").Unpublished.Changed)
}

func TestDiscardKeepsAVersionThatTheAuthorWrote(t *testing.T) {
	p, r := anIngress()
	p.Spec.Components[0].Type = "helmchart@v1.2.0"
	r.Spec.Hash = kvtenancy.SpecHash(p.Spec)
	p.Spec.Components[0].Type = "helmchart@v2.0.0"
	h := editing(t, p, r)
	got := specOf(t, h, ClusterSpecPlane, "ingress")
	require.Len(t, got.Changes, 1)
	assert.Equal(t, []apisv1.ClusterSpecFieldChange{{Path: "type", Kind: "changed", From: "helmchart@v1.2.0", To: "helmchart@v2.0.0"}}, got.Changes[0].Fields)
	_, err := h.svc.DiscardClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "ingress", got.Version)
	require.NoError(t, err)
	assert.Equal(t, "helmchart@v1.2.0", planeNow(t, h, "ingress").Spec.Components[0].Type)
	assert.False(t, detailPlane(t, h, "niamh", "ingress").Unpublished.Changed)
}

func TestWhyAPlaneIsNotPublished(t *testing.T) {
	p, r := anIngress()
	p.Annotations[v1alpha1.AnnotationPlaneVersion] = "2.0.0"
	for reason, want := range map[string]string{"Draft": "", "VersionChanged": "", "Invalid": "why", "Waiting": "why"} {
		p.Status.Conditions = []metav1.Condition{{Type: "Published", Status: metav1.ConditionFalse, Reason: reason, Message: "why"}}
		got := detailPlane(t, editing(t, p.DeepCopy(), r.DeepCopy()), "niamh", "ingress").Unpublished
		assert.Equal(t, "2.0.0", got.Publishing, reason)
		assert.Equal(t, want, got.Problem, reason)
	}
}

func TestABlueprintsChanges(t *testing.T) {
	b := &v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("std"), Spec: v1beta1.ClusterBlueprintSpec{Planes: []v1beta1.ClusterBlueprintPlane{{Name: "net", Ref: v1beta1.BlueprintReference{Name: "net"}, Properties: raw(`{"token":"` + neverShown + `"}`)}}}}
	r := blueprintRevision("std", "1.0.0", nil, *b.Spec.Planes[0].DeepCopy())
	r.Spec.Hash = kvtenancy.SpecHash(b.Spec)
	r.Spec.Blueprint.Planes[0].Ref.Revision = "net-v1.0.0"
	h := editing(t, b, r)
	h.svc.RBACService = updaters{who: map[string]bool{"niamh": true}}
	got, err := h.svc.DetailClusterBlueprint(visiting("niamh"), fleetNamespace, "std")
	require.NoError(t, err)
	assert.False(t, got.Unpublished.Changed, "the plane was written with no version: %v", got.Unpublished.Changes)

	edit := specOf(t, h, ClusterSpecBlueprint, "std")
	spec := strings.NewReplacer(`"ref":{"name":"net"}`, `"ref":{"name":"net","revision":"net-v1.1.0"}`, neverShown, neverShown+"2").Replace(string(edit.Spec))
	_, err = h.svc.EditClusterSpec(visiting("niamh"), ClusterSpecBlueprint, fleetNamespace, "std", apisv1.EditClusterSpecRequest{Spec: json.RawMessage(spec), Version: edit.Version})
	require.NoError(t, err)
	got, err = h.svc.DetailClusterBlueprint(visiting("oisin"), fleetNamespace, "std")
	require.NoError(t, err)
	assert.Equal(t, []apisv1.ClusterSpecChange{{Section: "planes", Name: "net", Kind: "changed", Fields: []apisv1.ClusterSpecFieldChange{
		{Path: "properties.token", Kind: "changed"}, {Path: "ref.revision", Kind: "added", To: "net-v1.1.0"}}}}, got.Unpublished.Changes)
	assert.NotContains(t, shownAs(t, got), neverShown)
}

func TestCreateAPlaneOrABlueprint(t *testing.T) {
	h := editing(t)
	made, err := h.svc.CreateClusterSpec(visiting("niamh"), ClusterSpecBlueprint, apisv1.CreateClusterSpecRequest{Namespace: fleetNamespace, Name: "new", Spec: json.RawMessage(`{"description":"New"}`)})
	require.NoError(t, err)
	assert.Equal(t, "new", made.Name)
	got, err := h.svc.DetailClusterBlueprint(visiting("niamh"), fleetNamespace, "new")
	require.NoError(t, err)
	assert.True(t, got.Unpublished.Changed)
	_, err = h.svc.CreateClusterSpec(visiting("niamh"), ClusterSpecBlueprint, apisv1.CreateClusterSpecRequest{Namespace: fleetNamespace, Name: "new", Spec: json.RawMessage(`{}`)})
	isCode(t, bcode.ErrClusterSpecExists, err)
	_, err = h.svc.CreateClusterSpec(visiting("niamh"), ClusterSpecPlane, apisv1.CreateClusterSpecRequest{Name: "p", Spec: json.RawMessage(`{"componnets":[]}`)})
	isCode(t, bcode.ErrClusterSpecRequest, err, "a field that is not there is refused")
	_, err = h.svc.DiscardClusterSpec(visiting("niamh"), ClusterSpecBlueprint, fleetNamespace, "new", specOf(t, h, ClusterSpecBlueprint, "new").Version)
	isCode(t, bcode.ErrClusterSpecNeverPublished, err)
	_, err = h.svc.ClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "none")
	isCode(t, bcode.ErrNoSuchClusterPlane, err)
}

func TestWhatAPlaneIsGivenIsForWhoTheHubLetsChangeIt(t *testing.T) {
	p, r := anIngress()
	h := editing(t, p, r)
	h.fail = func(verb, _ string) error { return refuse("patch", verb) }
	_, err := h.svc.ClusterSpec(visiting("niamh"), ClusterSpecPlane, fleetNamespace, "ingress")
	isCode(t, bcode.ErrClusterInfraForbidden, err)
	assert.False(t, detailPlane(t, h, "niamh", "ingress").Unpublished.Editable)
}

func TestTheVersionsPublishingWouldKeep(t *testing.T) {
	p, r := anIngress()
	p.Spec.Components = append(p.Spec.Components, fleetComponent("limits", "gateway/v1alpha1/rate-limit", `{}`), fleetComponent("old", "worker@v1.0.0", `{}`))
	h := editing(t, p, r,
		&v1beta1.ComponentDefinition{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "helmchart"}, Spec: v1beta1.ComponentDefinitionSpec{Version: "1.2.0"}},
		&v1beta1.TraitDefinition{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "scaler"}})
	assert.Equal(t, []apisv1.ClusterPlaneDefinition{
		{Kind: "component", Name: "helmchart", UsedBy: []string{"gw"}, Version: "v1.2.0"},
		{Kind: "component", Name: "gateway/v1alpha1/rate-limit", UsedBy: []string{"limits"}, Version: "v1alpha1"},
		{Kind: "component", Name: "worker", UsedBy: []string{"old"}, Version: "v1.0.0"},
		{Kind: "trait", Name: "scaler", UsedBy: []string{"gw"}, Latest: true},
		{Kind: "source", Name: "http-get", UsedBy: []string{"allow"}},
		{Kind: "policy", Name: "override", UsedBy: []string{"less"}, Latest: true},
	}, specOf(t, h, ClusterSpecPlane, "ingress").Definitions, "one that can't be read is neither")
}

func TestPlaneParameters(t *testing.T) {
	all := []apisv1.ClusterPlaneParameterToEdit{
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "domain", Type: "string", Required: true, Description: "Where it answers"}},
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "replicas", Type: "int"}, Default: float64(2)},
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "share", Type: "number"}, Default: -0.5},
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "on", Type: "bool"}, Default: false},
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "text", Type: "string"}, Default: `a "b" \(c)`},
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "maybe", Type: "string"}},
	}
	cue, err := parameterCUE(all)
	require.NoError(t, err)
	got, plain := planeParameters(cue)
	assert.True(t, plain)
	assert.Equal(t, all, got, cue)

	for _, more := range []string{"a: [...string]", "a: {b: int}", "a: int & >1", "// a note\n// +immutable\na: int", "a: int // a note", "// a note\n\na: int", "a: int\n\n// a note\n", "// +usage=one\n// two\na: int", "a: *\"x\" | \"y\"", "if true {a: int}", "a?: *1 | int", "#D: int", "{"} {
		_, plain := planeParameters(more)
		assert.False(t, plain, more)
	}
	got, plain = planeParameters("// How many\n// to run\nreplicas: *1 | int\n")
	assert.True(t, plain, "a comment on a parameter is what it is for")
	assert.Equal(t, []apisv1.ClusterPlaneParameterToEdit{{Default: float64(1),
		ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "replicas", Type: "int", Description: "How many to run"}}}, got)
	for _, bad := range []apisv1.ClusterPlaneParameterToEdit{
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "a-b", Type: "int"}}, {ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "a"}},
		{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "a", Type: "int"}, Default: 1.5}, {ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: "a", Type: "bool"}, Default: "x"},
	} {
		_, err := parameterCUE([]apisv1.ClusterPlaneParameterToEdit{bad})
		isCode(t, bcode.ErrClusterSpecRequest, err, bad)
	}
}

func TestPlaneParametersThatAreNotPlain(t *testing.T) {
	got, plain := planeParameters(`
environment: *"dev" | "prod"
size: "small" | "large"
count: *2 | >1 & <9
tags: [...string]
limits: {cpu: *"1" | string}
who: {name: string}
sizes: size
must!: string
any?: "a" | "b"
`)
	assert.False(t, plain)
	field := func(name, typ string, required bool, def interface{}) apisv1.ClusterPlaneParameterToEdit {
		return apisv1.ClusterPlaneParameterToEdit{Default: def, ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: name, Type: typ, Required: required}}
	}
	assert.Equal(t, []apisv1.ClusterPlaneParameterToEdit{
		field("environment", "string", false, "dev"), field("size", "string", true, nil), field("count", "number", false, float64(2)),
		field("tags", "", false, nil), field("limits", "", false, nil), field("who", "", true, nil), field("sizes", "string", true, nil),
		field("must", "string", true, nil), field("any", "string", false, nil),
	}, got)

	got, _ = planeParameters("a: nothing\nb: *1 | int")
	assert.Equal(t, []apisv1.ClusterPlaneParameterToEdit{field("a", "", true, nil), field("b", "int", false, float64(1))}, got, "CUE that does not compile is still listed")
}

func TestBlueprintAsWritten(t *testing.T) {
	plane := func(name, revision string) v1beta1.ClusterBlueprintPlane {
		return v1beta1.ClusterBlueprintPlane{Name: name, Ref: v1beta1.BlueprintReference{Name: name, Revision: revision}}
	}
	wrote := v1beta1.ClusterBlueprintSpec{Planes: []v1beta1.ClusterBlueprintPlane{plane("gateway", "gateway-v1.3.0"), plane("portal", ""), plane("dns", "")}}
	published := &v1beta1.ClusterBlueprintRevision{Spec: v1beta1.ClusterBlueprintRevisionSpec{Hash: kvtenancy.SpecHash(wrote), Blueprint: v1beta1.ClusterBlueprintSpec{
		Planes: []v1beta1.ClusterBlueprintPlane{plane("gateway", "gateway-v1.3.0"), plane("portal", "portal-v1.0.0"), plane("dns", "dns-v1.0.0")}}}}

	assert.Equal(t, wrote, blueprintAsWritten(published, wrote), "some name a version and some take the newest")
	now := *wrote.DeepCopy()
	now.Planes[0].Ref.Revision, now.Planes[1].Ref.Revision = "", "portal-v1.0.0"
	assert.Equal(t, wrote, blueprintAsWritten(published, now), "whatever is written since")
	published.Spec.Hash = "another"
	assert.Equal(t, published.Spec.Blueprint, blueprintAsWritten(published, now))

	many := v1beta1.ClusterBlueprintSpec{}
	pinned := v1beta1.ClusterBlueprintSpec{}
	for i := range 40 {
		name := fmt.Sprintf("p%d", i)
		is := plane(name, name+"-v1.0.0")
		pinned.Planes = append(pinned.Planes, is)
		if i%2 == 0 {
			is.Ref.Revision = ""
		}
		many.Planes = append(many.Planes, is)
	}
	published.Spec.Hash, published.Spec.Blueprint = kvtenancy.SpecHash(many), pinned
	assert.Equal(t, many, blueprintAsWritten(published, many), "with more planes than can be tried one by one")
}
