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

package tenancy

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/Masterminds/semver/v3"
	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// What the Platform sets up for Tenants: a blueprint is a list of planes, each Tenant follows one, and its values say where
// it differs. Planes and blueprints are written as code; this says who follows which.

// Ref names a blueprint, at a version or with none the newest.
type Ref struct {
	Name, Namespace, Version string
}

func (r *Ref) written() *v1alpha1.BlueprintRef {
	if r == nil {
		return nil
	}
	out := &v1alpha1.BlueprintRef{Name: r.Name, Namespace: r.Namespace}
	if r.Version != "" {
		out.Revision = kvtenancy.RevisionName(r.Name, r.Version)
	}
	return out
}

func refOf(b *v1alpha1.BlueprintRef) *Ref {
	if b == nil || b.Name == "" {
		return nil
	}
	return &Ref{Name: b.Name, Namespace: b.Namespace, Version: strings.TrimPrefix(b.Revision, kvtenancy.RevisionName(b.Name, ""))}
}

// PlaneSets are the components a plane sets up in one of its scopes: tenant, project or destination.
type PlaneSets struct {
	Scope      string
	Components []string
	// Exposed says of a component whether a Tenant's people are shown nothing of it (Hidden) or may read it (Detail).
	Exposed map[string]string
}

// BlueprintPlane is a plane in a blueprint. After names those that go first.
type BlueprintPlane struct {
	Name, Title, Version string
	After                []string
	Sets                 []PlaneSets
}

// BlueprintRevision is a published version of a blueprint.
type BlueprintRevision struct {
	Version string
	Planes  []BlueprintPlane
}

// Blueprint is one that Tenants may follow, its newest version first.
type Blueprint struct {
	Name, Namespace, Title, Description string
	Revisions                           []BlueprintRevision
}

// PublishedPlane is a plane at its newest version, and the blueprints whose newest has it.
type PublishedPlane struct {
	Name, Namespace, Title, Description, Version string
	Sets                                         []PlaneSets
	UsedBy                                       []string
}

// TenantFollows is what a Tenant follows and how that is doing.
type TenantFollows struct {
	Name, Alias, Parent string
	Depth               int
	// Own is the blueprint named on the Tenant itself.
	Own *Ref
	// Title and Version are of the one it follows, From the Tenant above that names it.
	Title, Version, From string
	FromDefault          bool
	// Values is set where the Tenant differs from the blueprint.
	Values bool
	// NotReady counts the places something is not set up in, and Problem says what is wrong first.
	NotReady int
	Problem  string
	// Upgrade is its move to Version, where that waits for an Operation. What the person may do about it is not said.
	Upgrade *TenantUpgrade
}

// Blueprints are the hub's, and who follows which.
type Blueprints struct {
	Default    *Ref
	Tenants    []TenantFollows
	Blueprints []Blueprint
	Planes     []PublishedPlane
}

func titled(o client.Object) string {
	return cmp.Or(o.GetAnnotations()[kvtenancy.AnnotationAlias], o.GetName())
}

func setsOf(s v1alpha1.TenantPlaneSpec) []PlaneSets {
	out := []PlaneSets{}
	for _, name := range []v1alpha1.PlaneScopeName{v1alpha1.PlaneScopeTenant, v1alpha1.PlaneScopeProject, v1alpha1.PlaneScopeDestination} {
		if at := s.Scopes.Get(name); at != nil && len(at.Components) > 0 {
			sets := PlaneSets{Scope: string(name)}
			for _, c := range at.Components {
				sets.Components = append(sets.Components, c.Name)
				if e := s.Exposure(c.Name); e != v1alpha1.PlaneName {
					if sets.Exposed == nil {
						sets.Exposed = map[string]string{}
					}
					sets.Exposed[c.Name] = string(e)
				}
			}
			out = append(out, sets)
		}
	}
	return out
}

// shown are sets as a Tenant's own people see them: what is hidden is left out, and nothing says that it was.
func shown(sets []PlaneSets) []PlaneSets {
	out := []PlaneSets{}
	for _, s := range sets {
		at := PlaneSets{Scope: s.Scope}
		for _, c := range s.Components {
			if s.Exposed[c] != string(v1alpha1.PlaneHidden) {
				at.Components = append(at.Components, c)
			}
		}
		if len(at.Components) > 0 {
			out = append(out, at)
		}
	}
	return out
}

// published is every plane and blueprint, with what they are called.
type published struct {
	kvtenancy.Published
	blueprints []v1alpha1.TenantBlueprint
	planes     []v1alpha1.TenantPlane
	def        *v1alpha1.BlueprintRef
}

func (s *Store) published(ctx context.Context) (*published, error) {
	p := &published{}
	var err error
	if p.Published, err = kvtenancy.LoadPublished(ctx, s.Client); err != nil {
		return nil, err
	}
	var bl v1alpha1.TenantBlueprintList
	if err := s.Client.List(ctx, &bl); err != nil {
		return nil, err
	}
	var pl v1alpha1.TenantPlaneList
	if err := s.Client.List(ctx, &pl); err != nil {
		return nil, err
	}
	p.blueprints, p.planes = bl.Items, pl.Items
	p.def, err = kvtenancy.DefaultBlueprint(ctx, s.Client)
	return p, err
}

// MaySetBlueprints is whether the hub lets the person say what Tenants follow, which it keeps for its admins.
func (s *Store) MaySetBlueprints(ctx context.Context, user string, groups []string) bool {
	c, err := s.person(user, groups)
	return err == nil && s.allowed(ctx, c, "update", "tenants", "") && s.MaySetRules(ctx, user, groups)
}

func (p *published) blueprintTitle(namespace, name string) string {
	for i := range p.blueprints {
		if b := &p.blueprints[i]; b.Namespace == namespace && b.Name == name {
			return titled(b)
		}
	}
	return name
}

func (p *published) planeTitle(namespace, name, fallback string) string {
	for i := range p.planes {
		if x := &p.planes[i]; x.Namespace == namespace && x.Name == name && x.Annotations[kvtenancy.AnnotationAlias] != "" {
			return titled(x)
		}
	}
	return fallback
}

func (p *published) revision(rev *v1alpha1.TenantBlueprintRevision) BlueprintRevision {
	out := BlueprintRevision{Version: rev.Spec.Version, Planes: []BlueprintPlane{}}
	for _, bp := range rev.Spec.Blueprint.Planes {
		home := cmp.Or(bp.Ref.Namespace, rev.Namespace)
		x := BlueprintPlane{Name: bp.Name, Title: p.planeTitle(home, bp.Ref.Name, bp.Name), After: bp.DependsOn,
			Version: strings.TrimPrefix(bp.Ref.Revision, kvtenancy.RevisionName(bp.Ref.Name, ""))}
		if r := p.Planes[home+"/"+bp.Ref.Revision]; r != nil {
			x.Sets = setsOf(r.Spec.Plane)
		}
		out.Planes = append(out.Planes, x)
	}
	return out
}

// newest sorts versions with the highest first.
func newest(a, b string) int {
	x, errX := semver.NewVersion(a)
	y, errY := semver.NewVersion(b)
	if errX != nil || errY != nil {
		return strings.Compare(b, a)
	}
	return y.Compare(x)
}

// rootFirst is a Tenant and those above it as KubeVela lists them.
func (h *hub) rootFirst(name string) []*v1alpha1.Tenant {
	out := h.level(name)
	slices.Reverse(out)
	return out
}

// Blueprints are what there is to follow and who follows it, for the Platform's admins.
func (s *Store) Blueprints(ctx context.Context, platformAdmin bool) (*Blueprints, error) {
	if !platformAdmin {
		return nil, ErrNotReached
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.published(ctx)
	if err != nil {
		return nil, err
	}
	out := &Blueprints{Default: refOf(p.def), Tenants: []TenantFollows{}, Blueprints: []Blueprint{}, Planes: []PublishedPlane{}}
	uses := map[string][]string{}
	for i := range p.blueprints {
		b := &p.blueprints[i]
		x := Blueprint{Name: b.Name, Namespace: b.Namespace, Title: titled(b), Description: b.Spec.Description}
		revs := []*v1alpha1.TenantBlueprintRevision{}
		for _, r := range p.Published.Blueprints {
			if r.Namespace == b.Namespace && r.Name == kvtenancy.RevisionName(b.Name, r.Spec.Version) {
				revs = append(revs, r)
			}
		}
		slices.SortFunc(revs, func(a, b *v1alpha1.TenantBlueprintRevision) int { return newest(a.Spec.Version, b.Spec.Version) })
		for _, r := range revs {
			x.Revisions = append(x.Revisions, p.revision(r))
		}
		if len(revs) == 0 {
			continue
		}
		for _, pl := range revs[0].Spec.Blueprint.Planes {
			k := cmp.Or(pl.Ref.Namespace, b.Namespace) + "/" + pl.Ref.Name
			uses[k] = append(uses[k], x.Title)
		}
		out.Blueprints = append(out.Blueprints, x)
	}
	for i := range p.planes {
		pl := &p.planes[i]
		r := p.Planes[pl.Namespace+"/"+pl.Status.LatestRevision]
		if r == nil {
			continue
		}
		used := append([]string{}, uses[pl.Namespace+"/"+pl.Name]...)
		slices.Sort(used)
		out.Planes = append(out.Planes, PublishedPlane{Name: pl.Name, Namespace: pl.Namespace, Title: titled(pl), Description: r.Spec.Plane.Description,
			Version: r.Spec.Version, Sets: setsOf(r.Spec.Plane), UsedBy: used})
	}
	places, err := s.RulePlaces(ctx)
	if err != nil {
		return nil, err
	}
	for _, at := range places {
		t, level := h.by[at.Name], h.rootFirst(at.Name)
		x := TenantFollows{Name: at.Name, Alias: at.Alias, Parent: at.Parent, Depth: len(level) - 1, Own: refOf(t.Spec.BlueprintRef), Values: t.Spec.Values != nil}
		if f := kvtenancy.Follow(level, p.def); f != nil {
			x.Title, x.Version = p.blueprintTitle(f.Ref.Namespace, f.Ref.Name), refOf(&f.Ref).Version
			switch {
			case f.From == kvtenancy.FromDefault:
				x.FromDefault = true
			case f.From != at.Name:
				x.From = alias(h.by[f.From])
			}
			if rev, err := p.Blueprint(f.Ref); err == nil {
				x.Version = rev.Spec.Version
			}
			x.NotReady, x.Problem = notReady(t)
			x.Upgrade = s.heldUpgrade(ctx, t, func() string { return x.Version })
		}
		out.Tenants = append(out.Tenants, x)
	}
	return out, nil
}

func notReady(t *v1alpha1.Tenant) (int, string) {
	places := map[string]bool{}
	if t.Status.Blueprint != nil {
		for _, pl := range t.Status.Blueprint.Planes {
			for _, u := range pl.Unhealthy {
				places[u.Place] = true
			}
		}
	}
	if c := meta.FindStatusCondition(t.Status.Conditions, "BlueprintReady"); c != nil && c.Status == metav1.ConditionFalse {
		return len(places), c.Message
	}
	return len(places), ""
}

// followable checks that ref names a blueprint that is published.
func (p *published) followable(ref *v1alpha1.BlueprintRef) (*v1alpha1.TenantBlueprintRevision, error) {
	at := *ref
	at.Namespace = cmp.Or(at.Namespace, kvtenancy.PlatformTenant())
	rev, err := p.Blueprint(at)
	if err != nil {
		return nil, notAllowed("%s", err.Error())
	}
	return rev, nil
}

func sameRef(a, b *Ref) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

// DefaultChange is the hub's default from now on, none leaving Tenants that name none with nothing set up, and what it was
// when the person looked.
type DefaultChange struct{ Was, To *Ref }

// SetDefaultBlueprint writes the hub's default, as the person.
func (s *Store) SetDefaultBlueprint(ctx context.Context, user string, groups []string, platformAdmin bool, ch DefaultChange) error {
	if !platformAdmin {
		return ErrNotReached
	}
	p, err := s.published(ctx)
	if err != nil {
		return err
	}
	if !sameRef(refOf(p.def), ch.Was) {
		return ErrAccessChanged
	}
	if ch.To != nil {
		if _, err := p.followable(ch.To.written()); err != nil {
			return err
		}
	}
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	cfg := &configv1alpha1.Config{ObjectMeta: metav1.ObjectMeta{Namespace: kvtenancy.PlatformTenant(), Name: kvtenancy.ConfigName}}
	err = s.Client.Get(ctx, client.ObjectKeyFromObject(cfg), cfg)
	if client.IgnoreNotFound(err) != nil {
		return err
	}
	// Edited as it is written, so a property this VelaUX does not know stays.
	props := map[string]any{}
	if cfg.Spec.Properties != nil {
		if err := json.Unmarshal(cfg.Spec.Properties.Raw, &props); err != nil {
			return fmt.Errorf("the %s Config: %w", kvtenancy.ConfigName, err)
		}
	}
	delete(props, "defaultBlueprint")
	if ch.To != nil {
		props["defaultBlueprint"] = ch.To.written()
	}
	raw, merr := json.Marshal(props)
	if merr != nil {
		return merr
	}
	cfg.Spec.Properties = &runtime.RawExtension{Raw: raw}
	if cfg.Spec.TemplateRef == nil {
		// Its template refuses a setting KubeVela would pass over. A hub from before it has none.
		at := configv1alpha1.ConfigTemplateReference{Name: kvtenancy.ConfigName, Namespace: kvtenancy.PlatformTenant()}
		found := s.Client.Get(ctx, client.ObjectKey{Namespace: at.Namespace, Name: at.Name}, &configv1alpha1.ConfigTemplate{})
		if client.IgnoreNotFound(found) != nil {
			return found
		}
		if found == nil {
			cfg.Spec.TemplateRef = &at
		}
	}
	if apierrors.IsNotFound(err) {
		return c.Create(ctx, cfg)
	}
	return c.Update(ctx, cfg)
}

// PlaneForm is what may be set on a plane for a Tenant: Inherited is what it gets with nothing set, and Values what is set.
type PlaneForm struct {
	Name, Title string
	// Parameter is CUE.
	Parameter         string
	Inherited, Values map[string]any
}

// following is what tenant follows, with ref in place of what is written on it, and without its own values.
func (h *hub) following(tenant string, ref *v1alpha1.BlueprintRef, def *v1alpha1.BlueprintRef) *kvtenancy.Following {
	level := h.rootFirst(tenant)
	t := level[len(level)-1].DeepCopy()
	t.Spec.BlueprintRef, t.Spec.Values = ref, nil
	level[len(level)-1] = t
	return kvtenancy.Follow(level, def)
}

// BlueprintForm is what may be set for a Tenant following ref, or with none the one it would follow with none of its own, and
// what runs before it moves to that from where it is, or nil.
func (s *Store) BlueprintForm(ctx context.Context, platformAdmin bool, tenant string, ref *Ref) ([]PlaneForm, *UpgradeHook, error) {
	if !platformAdmin {
		return nil, nil, ErrNotReached
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, nil, err
	}
	t := h.by[tenant]
	if t == nil {
		return nil, nil, ErrNotReached
	}
	p, err := s.published(ctx)
	if err != nil {
		return nil, nil, err
	}
	planes, err := p.form(h, tenant, ref)
	if err != nil {
		return nil, nil, err
	}
	return planes, s.tenantUpgradeHook(ctx, p, t, h.following(tenant, ref.written(), p.def)), nil
}

func (p *published) form(h *hub, tenant string, ref *Ref) ([]PlaneForm, error) {
	out := []PlaneForm{}
	f := h.following(tenant, ref.written(), p.def)
	if f == nil {
		return out, nil
	}
	rev, err := p.followable(&f.Ref)
	if err != nil {
		return nil, err
	}
	own := valuesOf(h.by[tenant])
	for i, pl := range p.For(rev, f) {
		if pl.Revision == nil || strings.TrimSpace(pl.Revision.Spec.Plane.Parameter) == "" {
			continue
		}
		at := rev.Spec.Blueprint.Planes[i].Ref
		out = append(out, PlaneForm{Name: pl.Name, Title: p.planeTitle(pl.Home, at.Name, pl.Name), Parameter: pl.Revision.Spec.Plane.Parameter, Inherited: pl.Params, Values: own[pl.Name]})
	}
	return out, nil
}

func valuesOf(t *v1alpha1.Tenant) map[string]map[string]any {
	out := map[string]map[string]any{}
	if t.Spec.Values != nil {
		_ = json.Unmarshal(t.Spec.Values.Raw, &out)
	}
	return out
}

// TenantBlueprintChange is what a Tenant follows from now on, none for the one above it or the default, and its values by
// plane; and what they were when the person looked.
type TenantBlueprintChange struct {
	Tenant            string
	Was, To           *Ref
	WasValues, Values map[string]map[string]any
}

// SetTenantBlueprint writes a Tenant's blueprint and where it differs from it, as the person.
func (s *Store) SetTenantBlueprint(ctx context.Context, user string, groups []string, platformAdmin bool, ch TenantBlueprintChange) error {
	if !platformAdmin {
		return ErrNotReached
	}
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	t := h.by[ch.Tenant]
	if t == nil {
		return ErrNotReached
	}
	p, err := s.published(ctx)
	if err != nil {
		return err
	}
	if !sameRef(refOf(t.Spec.BlueprintRef), ch.Was) || !sameValues(valuesOf(t), ch.WasValues) {
		return ErrAccessChanged
	}
	forms, err := p.form(h, ch.Tenant, ch.To)
	if err != nil {
		return err
	}
	values := map[string]map[string]any{}
	for name, v := range ch.Values {
		i := slices.IndexFunc(forms, func(f PlaneForm) bool { return f.Name == name })
		if i < 0 {
			if len(v) == 0 {
				continue
			}
			return notAllowed("the blueprint has no plane %s with anything to set", name)
		}
		if d := differs(forms[i].Inherited, v); len(d) > 0 {
			values[name] = d
		}
	}
	next := t.DeepCopy()
	next.Spec.BlueprintRef, next.Spec.Values = ch.To.written(), nil
	if len(values) > 0 {
		raw, err := json.Marshal(values)
		if err != nil {
			return err
		}
		next.Spec.Values = &runtime.RawExtension{Raw: raw}
		level := h.rootFirst(ch.Tenant)
		level[len(level)-1] = next
		f := kvtenancy.Follow(level, p.def)
		rev, err := p.followable(&f.Ref)
		if err != nil {
			return err
		}
		for _, pl := range p.For(rev, f) {
			if pl.Err != nil && values[pl.Name] != nil {
				return notAllowed("%s: %s", pl.Name, pl.Err.Error())
			}
		}
	}
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	return c.Update(ctx, next)
}

func sameValues(a, b map[string]map[string]any) bool {
	return len(a) == 0 && len(b) == 0 || reflect.DeepEqual(a, b)
}

// differs is what of v is not in base already, so the rest goes on following it.
func differs(base, v map[string]any) map[string]any {
	out := map[string]any{}
	for k, x := range v {
		old, there := base[k]
		if there && reflect.DeepEqual(old, x) {
			continue
		}
		if m, ok := x.(map[string]any); ok {
			if o, ok := old.(map[string]any); ok {
				x = differs(o, m)
			}
		}
		out[k] = x
	}
	return out
}

// SetUpPlane is a plane as a Tenant's own admins see it: never why a place is not ready, which may name what they are not
// told of.
type SetUpPlane struct {
	Title, Version string
	// SharedWith is the Tenant above that has it set up once for all below it.
	SharedWith string
	Sets       []PlaneSets
	// NotReady are places it is not set up in yet.
	NotReady []string
	// Hidden is set, for the Platform's admins alone, where the Tenant's own people are shown nothing of it.
	Hidden bool
	// Parameter is CUE and Params what it came to. Only what is marked in it is for showing.
	Parameter string
	Params    map[string]any
}

// SetUpFor is what the Platform set up for a Tenant the person reaches.
func (s *Store) SetUpFor(ctx context.Context, user string, groups []string, platformAdmin bool, tenant string) ([]SetUpPlane, error) {
	if _, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant); err != nil {
		return nil, err
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	out := []SetUpPlane{}
	now := h.by[tenant].Status.Blueprint
	if now == nil {
		return out, nil
	}
	p, err := s.published(ctx)
	if err != nil {
		return nil, err
	}
	rev := p.Published.Blueprints[now.Namespace+"/"+now.Revision]
	if rev == nil {
		return out, nil
	}
	top := ""
	if f := kvtenancy.Follow(h.rootFirst(tenant), p.def); f != nil && f.Top != tenant {
		top = f.Top
	}
	params := map[string]kvtenancy.Plane{}
	if f := kvtenancy.Follow(h.rootFirst(tenant), p.def); f != nil {
		for _, pl := range p.For(rev, f) {
			params[pl.Name] = pl
		}
	}
	for _, x := range p.revision(rev).Planes {
		at := SetUpPlane{Title: x.Title, Version: x.Version, Sets: x.Sets, Hidden: len(shown(x.Sets)) == 0 && len(x.Sets) > 0}
		if !platformAdmin {
			if at.Hidden {
				continue
			}
			at.Sets = shown(x.Sets)
		}
		if pl := params[x.Name]; pl.Revision != nil && pl.Err == nil {
			at.Parameter, at.Params = pl.Revision.Spec.Plane.Parameter, pl.Params
		}
		status := now.Planes
		if top != "" && slices.ContainsFunc(x.Sets, func(s PlaneSets) bool { return s.Scope == string(v1alpha1.PlaneScopeTenant) }) {
			at.SharedWith = alias(h.by[top])
			if b := h.by[top].Status.Blueprint; b != nil {
				for _, pl := range b.Planes {
					if pl.Scope == v1alpha1.PlaneScopeTenant {
						status = append(slices.Clone(status), pl)
					}
				}
			}
		}
		for _, pl := range status {
			if pl.Name != x.Name || pl.Hidden && !platformAdmin {
				continue
			}
			for _, u := range pl.Unhealthy {
				if !slices.Contains(at.NotReady, u.Place) {
					at.NotReady = append(at.NotReady, u.Place)
				}
			}
		}
		out = append(out, at)
	}
	return out, nil
}
