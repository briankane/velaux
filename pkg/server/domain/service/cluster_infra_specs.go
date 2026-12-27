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
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"

	cuelang "cuelang.org/go/cue"
	"cuelang.org/go/cue/ast"
	"cuelang.org/go/cue/cuecontext"
	"cuelang.org/go/cue/literal"
	"cuelang.org/go/cue/parser"
	"cuelang.org/go/cue/token"
	"github.com/Masterminds/semver/v3"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// ClusterSpecKind is something of a cluster that is written, and then published a version at a time.
type ClusterSpecKind string

const (
	// ClusterSpecPlane is a ClusterPlane.
	ClusterSpecPlane ClusterSpecKind = "planes"
	// ClusterSpecBlueprint is a ClusterBlueprint.
	ClusterSpecBlueprint ClusterSpecKind = "blueprints"
)

const (
	changeAdded   = "added"
	changeRemoved = "removed"
	changeChanged = "changed"
	changeMoved   = "moved"

	sectionDetails    = "details"
	sectionParameters = "parameters"
	sectionPolicies   = "policies"
	sectionWorkflow   = "workflow"

	// shortValue is the longest text that is shown of a value that changed.
	shortValue = 60
)

// parameterName is one that $(parameter.<name>) can read.
var parameterName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]*$`)

// written is a ClusterPlane or a ClusterBlueprint with its newest version.
type written interface {
	object() client.Object
	// annotation is what asks for a version.
	annotation() string
	spec() interface{}
	set(to apisv1.EditClusterSpecRequest) error
	status() *v1alpha1.PublishedStatus
	// newest reads the newest version: what it was written as, its number and whether version is published too.
	newest(ctx context.Context, cli client.Client) (*newestSpec, error)
	missing() error
}

type newestSpec struct {
	// spec is nil where nothing is published.
	spec    interface{}
	version string
	hash    string
	has     map[string]bool
}

type writtenPlane struct{ *v1beta1.ClusterPlane }

func (w writtenPlane) object() client.Object             { return w.ClusterPlane }
func (w writtenPlane) annotation() string                { return v1alpha1.AnnotationPlaneVersion }
func (w writtenPlane) spec() interface{}                 { return w.Spec }
func (w writtenPlane) status() *v1alpha1.PublishedStatus { return &w.Status }
func (w writtenPlane) missing() error                    { return bcode.ErrNoSuchClusterPlane }
func (w writtenPlane) set(to apisv1.EditClusterSpecRequest) error {
	var spec v1beta1.ClusterPlaneSpec
	if err := strictly(to.Spec, &spec); err != nil {
		return err
	}
	if to.Parameters != nil {
		cue, err := parameterCUE(*to.Parameters)
		if err != nil {
			return err
		}
		spec.Parameter = cue
	}
	if to.Steps != nil {
		is, err := stepsFrom(*to.Steps)
		if err != nil {
			return err
		}
		switch {
		case len(is) == 0:
			spec.Workflow = nil
		case spec.Workflow == nil:
			spec.Workflow = &v1beta1.Workflow{Steps: is}
		default:
			spec.Workflow.Steps = is
		}
	}
	w.Spec = spec
	return nil
}

func (w writtenPlane) newest(ctx context.Context, cli client.Client) (*newestSpec, error) {
	var all v1beta1.ClusterPlaneRevisionList
	if err := cli.List(ctx, &all, client.InNamespace(w.Namespace)); err != nil {
		return nil, clusterInfraError(err)
	}
	out := &newestSpec{has: map[string]bool{}}
	for _, r := range all.Items {
		if r.Name != kvtenancy.RevisionName(w.Name, r.Spec.Version) {
			continue
		}
		out.has[r.Spec.Version] = true
		if out.spec == nil || kvfleet.CompareVersions(r.Spec.Version, out.version) > 0 {
			out.spec, out.version, out.hash = planeAsWritten(&r), r.Spec.Version, r.Spec.Hash
		}
	}
	return out, nil
}

type writtenBlueprint struct{ *v1beta1.ClusterBlueprint }

func (w writtenBlueprint) object() client.Object             { return w.ClusterBlueprint }
func (w writtenBlueprint) annotation() string                { return v1alpha1.AnnotationBlueprintVersion }
func (w writtenBlueprint) spec() interface{}                 { return w.Spec }
func (w writtenBlueprint) status() *v1alpha1.PublishedStatus { return &w.Status }
func (w writtenBlueprint) missing() error                    { return bcode.ErrNoSuchClusterBlueprint }
func (w writtenBlueprint) set(to apisv1.EditClusterSpecRequest) error {
	var spec v1beta1.ClusterBlueprintSpec
	if err := strictly(to.Spec, &spec); err != nil {
		return err
	}
	if to.Steps != nil || to.Parameters != nil {
		return bcode.ErrClusterSpecRequest
	}
	w.Spec = spec
	return nil
}

func (w writtenBlueprint) newest(ctx context.Context, cli client.Client) (*newestSpec, error) {
	var all v1beta1.ClusterBlueprintRevisionList
	if err := cli.List(ctx, &all, client.InNamespace(w.Namespace)); err != nil {
		return nil, clusterInfraError(err)
	}
	out := &newestSpec{has: map[string]bool{}}
	for _, r := range all.Items {
		if r.Name != kvtenancy.RevisionName(w.Name, r.Spec.Version) {
			continue
		}
		out.has[r.Spec.Version] = true
		if out.spec == nil || kvfleet.CompareVersions(r.Spec.Version, out.version) > 0 {
			out.spec, out.version, out.hash = blueprintAsWritten(&r, w.Spec), r.Spec.Version, r.Spec.Hash
		}
	}
	return out, nil
}

// strictly reads raw, and refuses a field that is not there, which would be dropped without a word.
func strictly(raw json.RawMessage, into interface{}) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(into); err != nil {
		return bcode.ErrClusterSpecRequest.SetMessage(bcode.ErrClusterSpecRequest.Message + ": " + err.Error())
	}
	return nil
}

func blankSpec(of ClusterSpecKind, namespace, name string) (written, error) {
	at := metav1.ObjectMeta{Namespace: namespace, Name: name}
	switch of {
	case ClusterSpecPlane:
		return writtenPlane{&v1beta1.ClusterPlane{ObjectMeta: at}}, nil
	case ClusterSpecBlueprint:
		return writtenBlueprint{&v1beta1.ClusterBlueprint{ObjectMeta: at}}, nil
	}
	return nil, bcode.ErrClusterSpecRequest
}

func (s *clusterInfraServiceImpl) written(ctx context.Context, of ClusterSpecKind, namespace, name string) (written, error) {
	w, err := blankSpec(of, namespace, name)
	if err != nil {
		return nil, err
	}
	if err := s.KubeClient.Get(ctx, types.NamespacedName{Namespace: namespace, Name: name}, w.object()); err != nil {
		return nil, clusterSpecError(w, err)
	}
	return w, nil
}

func clusterSpecError(w written, err error) error {
	switch told := clusterInfraError(err); {
	case apierrors.IsAlreadyExists(err):
		return bcode.ErrClusterSpecExists
	case apierrors.IsNotFound(err) && errors.Is(told, bcode.ErrSpokeClusterNotExist):
		return w.missing()
	case errors.Is(told, bcode.ErrSpokeClusterChanged):
		return bcode.ErrClusterSpecChanged
	default:
		return told
	}
}

func (s *clusterInfraServiceImpl) ClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string) (*apisv1.ClusterSpecToEdit, error) {
	w, err := s.written(ctx, of, namespace, name)
	if err != nil {
		return nil, err
	}
	if err := s.hubLetsChange(ctx, w.object()); err != nil {
		return nil, clusterSpecError(w, err)
	}
	newest, err := w.newest(ctx, s.KubeClient)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ClusterSpecToEdit{Version: versionWritten(w)}
	if out.Spec, err = json.Marshal(w.spec()); err != nil {
		return nil, err
	}
	if newest.spec != nil {
		if out.Published, err = json.Marshal(newest.spec); err != nil {
			return nil, err
		}
		out.Changes = specChanges(newest.spec, w.spec(), true)
	}
	if p, ok := w.(writtenPlane); ok {
		if p.Spec.Workflow != nil {
			if out.Steps, err = stepsTo(p.Spec.Workflow.Steps); err != nil {
				return nil, err
			}
		}
		if params, plain := planeParameters(p.Spec.Parameter); plain {
			out.Parameters = params
		}
		out.Definitions = s.planeDefinitions(ctx, p.ClusterPlane)
	}
	return out, nil
}

func (s *clusterInfraServiceImpl) CreateClusterSpec(ctx context.Context, of ClusterSpecKind, request apisv1.CreateClusterSpecRequest) (*apisv1.ClusterInfraRef, error) {
	w, err := blankSpec(of, cmp.Or(request.Namespace, velatypes.DefaultKubeVelaNS), request.Name)
	if err != nil {
		return nil, err
	}
	if err := w.set(apisv1.EditClusterSpecRequest{Spec: request.Spec}); err != nil {
		return nil, err
	}
	if err := s.KubeClient.Create(ctx, w.object()); err != nil {
		return nil, clusterSpecError(w, err)
	}
	return &apisv1.ClusterInfraRef{Name: w.object().GetName(), Namespace: w.object().GetNamespace()}, nil
}

func (s *clusterInfraServiceImpl) EditClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string, request apisv1.EditClusterSpecRequest) (*apisv1.ClusterSpecVersion, error) {
	return s.changeSpec(ctx, of, namespace, name, request.Version, func(w written, newest *newestSpec) (string, error) {
		if err := w.set(request); err != nil {
			return "", err
		}
		return newest.ifWritten(w), nil
	})
}

func (s *clusterInfraServiceImpl) DiscardClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name, version string) (*apisv1.ClusterSpecVersion, error) {
	return s.changeSpec(ctx, of, namespace, name, version, func(w written, newest *newestSpec) (string, error) {
		if newest.spec == nil {
			return "", bcode.ErrClusterSpecNeverPublished
		}
		raw, err := json.Marshal(newest.spec)
		if err != nil {
			return "", err
		}
		if err := w.set(apisv1.EditClusterSpecRequest{Spec: raw}); err != nil {
			return "", err
		}
		return newest.ifWritten(w), nil
	})
}

func (s *clusterInfraServiceImpl) PublishClusterSpec(ctx context.Context, of ClusterSpecKind, namespace, name string, request apisv1.PublishClusterSpecRequest) (*apisv1.ClusterSpecVersion, error) {
	publish := strings.TrimPrefix(strings.TrimSpace(request.Publish), "v")
	if _, err := semver.StrictNewVersion(publish); err != nil {
		return nil, bcode.ErrClusterSpecVersion
	}
	return s.changeSpec(ctx, of, namespace, name, request.Version, func(_ written, newest *newestSpec) (string, error) {
		if newest.has[publish] {
			return "", bcode.ErrClusterSpecVersionTaken
		}
		return publish, nil
	})
}

// ifWritten is the newest version where w is what it was written as, which leaves nothing to publish.
func (n *newestSpec) ifWritten(w written) string {
	if n.spec != nil && kvtenancy.SpecHash(w.spec()) == n.hash {
		return n.version
	}
	return ""
}

// versionWritten tells one state of what people write from another. The resourceVersion does not: KubeVela's writes to the status
// move it.
func versionWritten(w written) string {
	return kvtenancy.SpecHash([]interface{}{w.object().GetUID(), w.object().GetAnnotations()[w.annotation()], w.spec()})
}

// changeSpec changes what is written, where it is still what version names. change says which version it asks to publish, if any.
func (s *clusterInfraServiceImpl) changeSpec(ctx context.Context, of ClusterSpecKind, namespace, name, version string, change func(w written, newest *newestSpec) (string, error)) (*apisv1.ClusterSpecVersion, error) {
	if version == "" {
		return nil, bcode.ErrClusterSpecRequest
	}
	var w written
	var refused error
	// The API server refuses the write where anything has moved since the read, the status included.
	err := retry.RetryOnConflict(retry.DefaultBackoff, func() error {
		if w, refused = s.written(ctx, of, namespace, name); refused != nil {
			return nil
		}
		if versionWritten(w) != version {
			refused = bcode.ErrClusterSpecChanged
			return nil
		}
		var newest *newestSpec
		if newest, refused = w.newest(ctx, s.KubeClient); refused != nil {
			return nil
		}
		var publish string
		if publish, refused = change(w, newest); refused != nil {
			return nil
		}
		asks := maps.Clone(w.object().GetAnnotations())
		delete(asks, w.annotation())
		if publish != "" {
			if asks == nil {
				asks = map[string]string{}
			}
			asks[w.annotation()] = publish
		}
		w.object().SetAnnotations(asks)
		return s.KubeClient.Update(ctx, w.object())
	})
	switch {
	case refused != nil:
		return nil, refused
	case err != nil:
		return nil, clusterSpecError(w, err)
	}
	return &apisv1.ClusterSpecVersion{Version: versionWritten(w)}, nil
}

// mayChange fills in what the person asking may do to of.
func (s *clusterInfraServiceImpl) mayChange(ctx context.Context, of client.Object, p *apisv1.ClusterSpecPublication) {
	edit, publish := s.may(ctx, "update"), s.may(ctx, "publish")
	if (edit || publish) && s.hubLetsChange(ctx, of) == nil {
		p.Editable, p.Publishable = edit, publish
	}
}

func planePublication(p *v1beta1.ClusterPlane, newest *v1beta1.ClusterPlaneRevision, own map[string]bool) apisv1.ClusterSpecPublication {
	w := writtenPlane{p}
	if newest == nil {
		return publication(w, nil, own)
	}
	return publication(w, planeAsWritten(newest), own)
}

// blueprintPublication takes the versions of b with the newest first.
func blueprintPublication(b *v1beta1.ClusterBlueprint, versions []*v1beta1.ClusterBlueprintRevision) apisv1.ClusterSpecPublication {
	own := map[string]bool{}
	for _, r := range versions {
		own[r.Name] = true
	}
	w := writtenBlueprint{b}
	if len(versions) == 0 {
		return publication(w, nil, own)
	}
	return publication(w, blueprintAsWritten(versions[0], b.Spec), own)
}

func publication(w written, newest interface{}, own map[string]bool) apisv1.ClusterSpecPublication {
	out := apisv1.ClusterSpecPublication{Changed: newest == nil}
	if newest != nil {
		out.Changes = specChanges(newest, w.spec(), false)
		out.Changed = len(out.Changes) > 0
	}
	asked := w.object().GetAnnotations()[w.annotation()]
	if asked == "" || own[kvtenancy.RevisionName(w.object().GetName(), asked)] {
		return out
	}
	out.Publishing = strings.TrimPrefix(asked, "v")
	// A draft is what it was before the version was asked for.
	if c := meta.FindStatusCondition(w.status().Conditions, "Published"); c != nil && c.Status == metav1.ConditionFalse && c.Reason != "Draft" && c.Reason != "VersionChanged" {
		out.Problem = c.Message
	}
	return out
}

// planeAsWritten is a version with the definitions it was written with, and not at the versions that publishing it added. Where
// the author wrote a version too, it can't be told which are whose, so all of them stay.
func planeAsWritten(r *v1beta1.ClusterPlaneRevision) v1beta1.ClusterPlaneSpec {
	bare := *r.Spec.Plane.DeepCopy()
	for i := range bare.Components {
		c := &bare.Components[i]
		c.Type = unpinned(c.Type)
		for j := range c.Traits {
			c.Traits[j].Type = unpinned(c.Traits[j].Type)
		}
	}
	for i := range bare.Sources {
		bare.Sources[i].Type = unpinned(bare.Sources[i].Type)
	}
	for i := range bare.Policies {
		if p := &bare.Policies[i]; p.Type == "override" && p.Properties != nil {
			p.Properties = unpinnedOverride(p.Properties)
		}
	}
	if r.Spec.Hash == kvtenancy.SpecHash(bare) {
		return bare
	}
	return r.Spec.Plane
}

func unpinnedOverride(properties *runtime.RawExtension) *runtime.RawExtension {
	v := decoded(properties.Raw)
	props, _ := v.(map[string]interface{})
	components, _ := props["components"].([]interface{})
	bare := func(of interface{}) {
		if m, ok := of.(map[string]interface{}); ok {
			if typ, ok := m["type"].(string); ok {
				m["type"] = unpinned(typ)
			}
		}
	}
	for _, c := range components {
		bare(c)
		if m, ok := c.(map[string]interface{}); ok {
			traits, _ := m["traits"].([]interface{})
			for _, t := range traits {
				bare(t)
			}
		}
	}
	raw, err := json.Marshal(v)
	if err != nil {
		return properties
	}
	return &runtime.RawExtension{Raw: raw}
}

// triedPlanes is how many planes a blueprint can have for every way of writing them to be tried.
const triedPlanes = 8

// blueprintAsWritten is a version with a revision on only the planes that were written with one: publishing puts one on the
// others. The version's hash is of what was written, which tells when the right ones are bare. The planes that now has bare are
// tried first.
func blueprintAsWritten(r *v1beta1.ClusterBlueprintRevision, now v1beta1.ClusterBlueprintSpec) v1beta1.ClusterBlueprintSpec {
	planes := r.Spec.Blueprint.Planes
	with := func(bare func(i int) bool) (*v1beta1.ClusterBlueprintSpec, bool) {
		out := r.Spec.Blueprint.DeepCopy()
		for i := range out.Planes {
			if bare(i) {
				out.Planes[i].Ref.Revision = ""
			}
		}
		return out, r.Spec.Hash == kvtenancy.SpecHash(*out)
	}
	bareNow := map[string]bool{}
	for _, p := range now.Planes {
		bareNow[p.Name] = p.Ref.Revision == ""
	}
	if out, ok := with(func(i int) bool { return bareNow[planes[i].Name] }); ok {
		return *out
	}
	if out, ok := with(func(int) bool { return true }); ok {
		return *out
	}
	if len(planes) <= triedPlanes {
		for set := range 1 << len(planes) {
			if out, ok := with(func(i int) bool { return set&(1<<i) != 0 }); ok {
				return *out
			}
		}
	}
	return r.Spec.Blueprint
}

// specChanges is what differs between two versions of a plane or a blueprint. values is whether to say what each is set to.
func specChanges(was, is interface{}, values bool) []apisv1.ClusterSpecChange {
	var out []apisv1.ClusterSpecChange
	from, to := specSections(was), specSections(is)
	for _, section := range []string{"planes", "requires", "components", "sources", sectionPolicies, sectionWorkflow, "triggers", sectionParameters, "outputs", sectionDetails} {
		a, b := from[section], to[section]
		var same []string
		for _, name := range b.names {
			old, ok := a.items[name]
			if !ok {
				out = append(out, apisv1.ClusterSpecChange{Section: section, Name: name, Kind: changeAdded})
				continue
			}
			same = append(same, name)
			if fields := fieldChanges(nil, old, b.items[name], values, section == sectionPolicies); len(fields) > 0 {
				out = append(out, apisv1.ClusterSpecChange{Section: section, Name: name, Kind: changeChanged, Fields: fields})
			}
		}
		var before []string
		for _, name := range a.names {
			if _, ok := b.items[name]; !ok {
				out = append(out, apisv1.ClusterSpecChange{Section: section, Name: name, Kind: changeRemoved})
				continue
			}
			before = append(before, name)
		}
		if section == sectionWorkflow && !slices.Equal(before, same) {
			out = append(out, apisv1.ClusterSpecChange{Section: section, Kind: changeMoved})
		}
	}
	return out
}

// specItems is the parts of a section by name, in the order they are written.
type specItems struct {
	names []string
	items map[string]interface{}
}

func (i *specItems) add(name string, v interface{}) {
	if i.items == nil {
		i.items = map[string]interface{}{}
	}
	if _, ok := i.items[name]; !ok {
		i.names = append(i.names, name)
	}
	i.items[name] = v
}

func specSections(spec interface{}) map[string]*specItems {
	raw, _ := json.Marshal(spec)
	fields, _ := decoded(raw).(map[string]interface{})
	out := map[string]*specItems{}
	in := func(section string) *specItems {
		if out[section] == nil {
			out[section] = &specItems{}
		}
		return out[section]
	}
	for _, section := range []string{"planes", "requires", "components", "sources", sectionPolicies, sectionWorkflow, "triggers", sectionParameters, "outputs", sectionDetails} {
		in(section)
	}
	named := func(section string, list interface{}) {
		all, _ := list.([]interface{})
		for i, v := range all {
			name := nameOf(v)
			if name == "" {
				name = strconv.Itoa(i + 1)
			}
			in(section).add(name, v)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(fields)) {
		switch v := fields[key].(type) {
		case []interface{}:
			named(key, v)
		case map[string]interface{}:
			if key != sectionWorkflow {
				in(sectionDetails).add(key, map[string]interface{}{key: v})
				continue
			}
			named(sectionWorkflow, v["steps"])
			for _, k := range slices.Sorted(maps.Keys(v)) {
				if k != "steps" {
					in(sectionDetails).add(k, map[string]interface{}{k: v[k]})
				}
			}
		case string:
			if key != "parameter" {
				in(sectionDetails).add(key, map[string]interface{}{key: v})
				continue
			}
			params, plain := planeParameters(v)
			if !plain {
				in(sectionParameters).add("", map[string]interface{}{"cue": v})
			}
			for _, p := range params {
				if plain {
					raw, _ := json.Marshal(p)
					in(sectionParameters).add(p.Name, decoded(raw))
				}
			}
		}
	}
	return out
}

// nameOf is what tells v from the others of its list. A trait has a type and no name.
func nameOf(v interface{}) string {
	m, _ := v.(map[string]interface{})
	if name, _ := m["name"].(string); name != "" {
		return name
	}
	typ, _ := m["type"].(string)
	return unpinned(typ)
}

// byName is a list as an object, where each of it has a name of its own.
func byName(v interface{}) (map[string]interface{}, bool) {
	if m, ok := v.(map[string]interface{}); ok {
		return m, true
	}
	list, ok := v.([]interface{})
	if !ok || len(list) == 0 {
		return nil, false
	}
	out := map[string]interface{}{}
	for _, x := range list {
		name := nameOf(x)
		if _, twice := out[name]; name == "" || twice {
			return nil, false
		}
		out[name] = x
	}
	return out, true
}

// openFields are those whose value is never a password, so that it can be shown to anybody.
var openFields = map[string]bool{"type": true, "ref.revision": true, "ref.name": true, "version": true, "autoUpdate": true, "use": true, "blueprint": true,
	"stage": true, "inPlace.from": true, "requirements.kubernetes.minVersion": true}

func fieldChanges(path []string, was, is interface{}, values, override bool) []apisv1.ClusterSpecFieldChange {
	if reflect.DeepEqual(was, is) {
		return nil
	}
	a, okA := byName(was)
	b, okB := byName(is)
	at := strings.Join(path, ".")
	show := func(v interface{}) interface{} {
		if !values && !openFields[at] {
			return nil
		}
		switch v := v.(type) {
		case string:
			if len(v) > shortValue || strings.Contains(v, "\n") {
				return nil
			}
			return v
		case bool, float64:
			return v
		}
		return nil
	}
	if len(path) == 0 || okA && okB {
		var out []apisv1.ClusterSpecFieldChange
		keys := map[string]bool{}
		for k := range a {
			keys[k] = true
		}
		for k := range b {
			keys[k] = true
		}
		for _, k := range slices.Sorted(maps.Keys(keys)) {
			out = append(out, fieldChanges(append(slices.Clone(path), k), a[k], b[k], values, override)...)
		}
		return out
	}
	from, _ := was.(string)
	to, _ := is.(string)
	// Publishing puts the version on a type that was written without one.
	if path[len(path)-1] == "type" && to != "" && !strings.Contains(to, "@") && unpinned(from) == to && (override || !slices.Contains(path, "properties")) {
		return nil
	}
	change := apisv1.ClusterSpecFieldChange{Path: at, Kind: changeChanged, From: show(was), To: show(is)}
	// A list that is gone, or that is new, is said for each it has.
	switch {
	case was == nil && okB && isList(is):
		return eachOf(path, b, changeAdded)
	case is == nil && okA && isList(was):
		return eachOf(path, a, changeRemoved)
	case was == nil:
		change.Kind = changeAdded
	case is == nil:
		change.Kind = changeRemoved
	}
	return []apisv1.ClusterSpecFieldChange{change}
}

func isList(v interface{}) bool { _, ok := v.([]interface{}); return ok }

func eachOf(path []string, all map[string]interface{}, kind string) []apisv1.ClusterSpecFieldChange {
	var out []apisv1.ClusterSpecFieldChange
	for _, k := range slices.Sorted(maps.Keys(all)) {
		out = append(out, apisv1.ClusterSpecFieldChange{Path: strings.Join(append(slices.Clone(path), k), "."), Kind: kind})
	}
	return out
}

// planeParameters is what a plane's CUE parameter lists. It is plain where each is a string, a number or a bool, with no more to
// it than a default and what it is for.
func planeParameters(cue string) ([]apisv1.ClusterPlaneParameterToEdit, bool) {
	out := []apisv1.ClusterPlaneParameterToEdit{}
	file, err := parser.ParseFile("parameter", cue, parser.ParseComments)
	if err != nil {
		return nil, false
	}
	all := cuecontext.New().CompileString(cue)
	// A comment that is on no parameter has no place in a table.
	plain := len(ast.Comments(file)) == 0
	for _, d := range file.Decls {
		f, ok := d.(*ast.Field)
		if !ok {
			plain = false
			continue
		}
		name, _, err := ast.LabelName(f.Label)
		if err != nil || strings.HasPrefix(name, "#") || strings.HasPrefix(name, "_") {
			plain = false
			continue
		}
		p := apisv1.ClusterPlaneParameterToEdit{ClusterPlaneParameter: apisv1.ClusterPlaneParameter{Name: name}}
		typ, def, ok := plainType(f.Value)
		if !ok {
			typ, def = evaluatedType(all, name)
		}
		p.Type, p.Default = typ, def
		p.Required = f.Constraint != token.OPTION && def == nil && all.LookupPath(cuelang.MakePath(cuelang.Str(name))).Validate(cuelang.Concrete(true)) != nil
		var usage bool
		p.Description, usage = usageOf(f)
		plain = plain && ok && usage && len(f.Attrs) == 0 && !(f.Constraint == token.OPTION && def != nil)
		out = append(out, p)
	}
	return out, plain
}

// parameterCUE is the CUE that planeParameters reads all back from.
func parameterCUE(all []apisv1.ClusterPlaneParameterToEdit) (string, error) {
	refused := func(name, why string) error {
		return bcode.ErrClusterSpecRequest.SetMessage(fmt.Sprintf("parameter %q %s", name, why))
	}
	seen := map[string]bool{}
	var out strings.Builder
	for _, p := range all {
		if !parameterName.MatchString(p.Name) {
			return "", refused(p.Name, "needs a name of letters, digits and underscores")
		}
		if seen[p.Name] {
			return "", refused(p.Name, "is there twice")
		}
		seen[p.Name] = true
		if p.Description != "" {
			fmt.Fprintf(&out, "// +usage=%s\n", strings.Join(strings.Fields(p.Description), " "))
		}
		if !slices.Contains([]string{"string", "int", "number", "bool"}, p.Type) {
			return "", refused(p.Name, "has no type")
		}
		def := ""
		switch v := p.Default.(type) {
		case nil:
		case string:
			if p.Type != "string" {
				return "", refused(p.Name, "has a default of another type")
			}
			def = literal.String.Quote(v)
		case bool:
			if p.Type != "bool" {
				return "", refused(p.Name, "has a default of another type")
			}
			def = strconv.FormatBool(v)
		case float64:
			if p.Type != "number" && (p.Type != "int" || v != math.Trunc(v)) {
				return "", refused(p.Name, "has a default of another type")
			}
			def = strconv.FormatFloat(v, 'f', -1, 64)
		default:
			return "", refused(p.Name, "has a default of another type")
		}
		switch {
		case def != "":
			fmt.Fprintf(&out, "%s: *%s | %s\n", p.Name, def, p.Type)
		case p.Required:
			fmt.Fprintf(&out, "%s: %s\n", p.Name, p.Type)
		default:
			fmt.Fprintf(&out, "%s?: %s\n", p.Name, p.Type)
		}
	}
	return out.String(), nil
}

// usageOf is what the comment above a field says it is for, and whether its comments say no more than that.
func usageOf(f *ast.Field) (string, bool) {
	var usage string
	var notes []string
	only := true
	for _, g := range ast.Comments(f) {
		only = only && g.Doc
		for _, c := range g.List {
			text := strings.TrimSpace(strings.TrimPrefix(c.Text, "//"))
			if of, ok := strings.CutPrefix(text, "+usage="); ok && usage == "" {
				usage = strings.TrimSpace(of)
				continue
			}
			only = only && !strings.HasPrefix(text, "+")
			if g.Doc && text != "" && !strings.HasPrefix(text, "+") {
				notes = append(notes, text)
			}
		}
	}
	if usage != "" {
		return usage, only && len(notes) == 0
	}
	return strings.Join(notes, " "), only
}

// plainType is the type of v and its default, where v is a type or *default | type.
func plainType(v ast.Expr) (string, interface{}, bool) {
	if id, ok := v.(*ast.Ident); ok {
		switch id.Name {
		case "string", "int", "number", "bool":
			return id.Name, nil, true
		}
		return "", nil, false
	}
	or, ok := v.(*ast.BinaryExpr)
	if !ok || or.Op != token.OR {
		return "", nil, false
	}
	mark, ok := or.X.(*ast.UnaryExpr)
	if !ok || mark.Op != token.MUL {
		return "", nil, false
	}
	typ, def, ok := plainType(or.Y)
	if !ok || def != nil {
		return "", nil, false
	}
	if def = literalOf(mark.X); def == nil {
		return typ, nil, false
	}
	return typ, def, true
}

// evaluatedType is what plainType says, of a parameter that takes evaluating to tell, such as *"dev" | "prod".
func evaluatedType(all cuelang.Value, name string) (string, interface{}) {
	v := all.LookupPath(cuelang.MakePath(cuelang.Str(name).Optional()))
	typ := map[cuelang.Kind]string{cuelang.StringKind: "string", cuelang.IntKind: "int", cuelang.FloatKind: "number", cuelang.NumberKind: "number", cuelang.BoolKind: "bool"}[v.IncompleteKind()]
	if typ == "" {
		return "", nil
	}
	def, ok := v.Default()
	if !ok || !def.IsConcrete() {
		return typ, nil
	}
	if typ == "int" || typ == "number" {
		n, err := def.Float64()
		if err != nil {
			return typ, nil
		}
		return typ, n
	}
	var out interface{}
	if err := def.Decode(&out); err != nil {
		return typ, nil
	}
	return typ, out
}

func literalOf(v ast.Expr) interface{} {
	sign := ""
	if u, ok := v.(*ast.UnaryExpr); ok && u.Op == token.SUB {
		sign, v = "-", u.X
	}
	lit, ok := v.(*ast.BasicLit)
	if !ok {
		return nil
	}
	switch lit.Kind {
	case token.STRING:
		if s, err := literal.Unquote(lit.Value); err == nil && sign == "" {
			return s
		}
	case token.INT, token.FLOAT:
		if n, err := strconv.ParseFloat(sign+lit.Value, 64); err == nil {
			return n
		}
	case token.TRUE:
		return true
	case token.FALSE:
		return false
	}
	return nil
}

// planeDefinitions is what p uses, at what publishing it now would keep. Policies and workflow steps are kept at a version only
// where p names it.
func (s *clusterInfraServiceImpl) planeDefinitions(ctx context.Context, p *v1beta1.ClusterPlane) []apisv1.ClusterPlaneDefinition {
	var out []apisv1.ClusterPlaneDefinition
	use := func(kind, typ, by string) {
		i := slices.IndexFunc(out, func(d apisv1.ClusterPlaneDefinition) bool { return d.Kind == kind && d.Name == typ })
		if i < 0 {
			i = len(out)
			out = append(out, apisv1.ClusterPlaneDefinition{Kind: kind, Name: typ})
		}
		if !slices.Contains(out[i].UsedBy, by) {
			out[i].UsedBy = append(out[i].UsedBy, by)
		}
	}
	for _, c := range p.Spec.Components {
		use(componentKind, c.Type, c.Name)
	}
	for _, c := range p.Spec.Components {
		for _, t := range c.Traits {
			use(traitKind, t.Type, c.Name)
		}
	}
	for _, x := range p.Spec.Sources {
		use(definitionTypeSource, x.Type, x.Name)
	}
	for _, x := range p.Spec.Policies {
		use(definitionTypePolicy, x.Type, x.Name)
	}
	if p.Spec.Workflow != nil {
		for _, step := range p.Spec.Workflow.Steps {
			use(surfaceWorkflowStep, step.Type, step.Name)
			for _, sub := range step.SubSteps {
				use(surfaceWorkflowStep, sub.Type, sub.Name)
			}
		}
	}
	for i := range out {
		d := &out[i]
		name, version, pinned := strings.Cut(d.Name, "@")
		parts := strings.Split(name, "/")
		switch {
		case pinned:
			d.Name, d.Version = name, version
		case len(parts) > 1:
			d.Version = parts[len(parts)-2]
		case d.Kind == definitionTypePolicy || d.Kind == surfaceWorkflowStep:
			d.Latest = true
		default:
			at, err := s.definitionVersion(ctx, d.Kind, p.Namespace, name)
			d.Version, d.Latest = at, err == nil && at == ""
		}
	}
	return out
}

// definitionVersion is the version that a definition sets, looked up in namespace and then in vela-system.
func (s *clusterInfraServiceImpl) definitionVersion(ctx context.Context, kind, namespace, name string) (string, error) {
	var err error
	for _, ns := range []string{namespace, velatypes.DefaultKubeVelaNS} {
		at, version := types.NamespacedName{Namespace: ns, Name: name}, ""
		switch kind {
		case componentKind:
			def := &v1beta1.ComponentDefinition{}
			err = s.KubeClient.Get(ctx, at, def)
			version = def.Spec.Version
		case traitKind:
			def := &v1beta1.TraitDefinition{}
			err = s.KubeClient.Get(ctx, at, def)
			version = def.Spec.Version
		case definitionTypeSource:
			def := &v1beta1.SourceDefinition{}
			err = s.KubeClient.Get(ctx, at, def)
			version = def.Spec.Version
		default:
			return "", fmt.Errorf("a %s is not kept at a version", kind)
		}
		if err == nil && version != "" {
			return "v" + strings.TrimPrefix(version, "v"), nil
		}
		if err == nil || !apierrors.IsNotFound(err) {
			return "", err
		}
	}
	return "", err
}
