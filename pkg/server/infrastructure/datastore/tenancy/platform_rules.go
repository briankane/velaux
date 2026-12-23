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
	"context"
	"encoding/json"
	"slices"
	"sort"
	"strings"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/accessrules"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// The Platform's two kinds of rule.
const (
	// RuleCluster opens cluster-scoped kinds, from cluster-scoped-access Configs.
	RuleCluster = "cluster"
	// RuleNamespace opens namespaces no project owns, from platform-namespace-access Configs.
	RuleNamespace = "namespace"
)

var ruleTemplates = map[string]string{
	accessrules.TemplateClusterScopedAccess: RuleCluster, accessrules.TemplatePlatformNamespaceAccess: RuleNamespace}

// RuleKind is a kind written, and the names it may have; none where the rule does not say.
type RuleKind struct {
	Kind  string
	Names []string
}

// PlatformRule is one of the Platform's rules for Tenants and projects, and whom it is for.
type PlatformRule struct {
	Kind string
	// Config holds it, in the Platform's namespace.
	Config, Name, Title string
	Write               []RuleKind
	Read                []string
	// Namespaces are those a RuleNamespace opens.
	Namespaces []string
	// Clusters are those it covers, or none for all.
	Clusters []string
	// OwnNames holds what is written to names starting with the project's Tenant.
	OwnNames          bool
	Tenants, Projects []string
}

// platformRules are the rules for Tenants and projects in the Platform's Configs, by kind and name. A Config KubeVela
// does not read is left out, as nothing in it applies.
func (s *Store) platformRules(ctx context.Context) ([]PlatformRule, error) {
	var list configv1alpha1.ConfigList
	if err := s.Client.List(ctx, &list, client.InNamespace(kvtenancy.PlatformTenant())); err != nil {
		return nil, err
	}
	var out []PlatformRule
	for _, cfg := range list.Items {
		kind := ruleKind(&cfg)
		if kind == "" {
			continue
		}
		raw := cfg.Spec.Properties.Raw
		if _, err := accessrules.Parse(cfg.Namespace, cfg.Name, cfg.Spec.TemplateRef.Name, raw); err != nil {
			continue
		}
		rule := func(name, title string, sel accessrules.TenantSelection) PlatformRule {
			return PlatformRule{Kind: kind, Config: cfg.Name, Name: name, Title: title, Clusters: sel.Clusters,
				Tenants: append([]string{}, sel.Tenants...), Projects: append([]string{}, sel.Projects...)}
		}
		if kind == RuleCluster {
			var props accessrules.ClusterScopedAccess
			if err := json.Unmarshal(raw, &props); err != nil {
				return nil, err
			}
			for _, r := range props.Rules {
				if r.Tenants == nil && r.Projects == nil {
					continue
				}
				v := rule(r.Name, r.Title, r.TenantSelection)
				v.Read, v.OwnNames = r.Read, r.EnforceTenantPrefix
				for _, w := range r.Write {
					v.Write = append(v.Write, RuleKind(w))
				}
				out = append(out, v)
			}
			continue
		}
		var props accessrules.PlatformNamespaceAccess
		if err := json.Unmarshal(raw, &props); err != nil {
			return nil, err
		}
		for _, r := range props.Rules {
			v := rule(r.Name, r.Title, r.TenantSelection)
			v.Namespaces = r.Namespaces
			for _, k := range []struct {
				on   bool
				kind string
			}{{r.Configs, "Config.v1alpha1.config.oam.dev"}, {r.ConfigMaps, "ConfigMap.v1"}, {r.Secrets, "Secret.v1"}} {
				if k.on {
					v.Read = append(v.Read, k.kind)
				}
			}
			for _, x := range r.Rules {
				writes := slices.ContainsFunc(x.Verbs, func(verb string) bool { return !slices.Contains([]string{"get", "list", "watch"}, verb) })
				for _, k := range x.Kinds {
					if writes {
						v.Write = append(v.Write, RuleKind{Kind: k})
					} else {
						v.Read = append(v.Read, k)
					}
				}
			}
			out = append(out, v)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		return a.Kind+"/"+a.Name+"/"+a.Config < b.Kind+"/"+b.Name+"/"+b.Config
	})
	return out, nil
}

// ruleKind is the kind of rule cfg holds, or "".
func ruleKind(cfg *configv1alpha1.Config) string {
	ref := cfg.Spec.TemplateRef
	if ref == nil || cfg.Spec.Properties == nil || (ref.Namespace != "" && ref.Namespace != kvtenancy.PlatformTenant()) {
		return ""
	}
	return ruleTemplates[ref.Name]
}

// PlatformRules are the Platform's rules and whom each is for, for its admins.
func (s *Store) PlatformRules(ctx context.Context, platformAdmin bool) ([]PlatformRule, error) {
	if !platformAdmin {
		return nil, ErrNotReached
	}
	return s.platformRules(ctx)
}

// MaySetRules is whether the hub lets the person write the Platform's rules. A VelaUX admin need not be a hub admin.
func (s *Store) MaySetRules(ctx context.Context, user string, groups []string) bool {
	if s.Allowed != nil {
		return s.Allowed("update", "configs", "")
	}
	c, err := s.person(user, groups)
	if err != nil {
		return false
	}
	r := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
		Verb: "update", Group: configv1alpha1.Group, Resource: "configs", Namespace: kvtenancy.PlatformTenant()}}}
	return c.Create(ctx, r) == nil && r.Status.Allowed
}

// RulePlace is a Tenant a rule may be for, and its own projects by their names there.
type RulePlace struct {
	Name, Alias, Parent string
	Projects            []string
}

// RulePlaces are the Tenants, the Platform's own left out, each after the one above it.
func (s *Store) RulePlaces(ctx context.Context) ([]RulePlace, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	var out []RulePlace
	for name, t := range h.by {
		if name == kvtenancy.PlatformTenant() {
			continue
		}
		at := RulePlace{Name: name, Alias: alias(t), Parent: t.Spec.Parent, Projects: []string{}}
		for i := range h.projects {
			if kvtenancy.ProjectTenant(&h.projects[i]) == name {
				at.Projects = append(at.Projects, h.projects[i].Name)
			}
		}
		sort.Strings(at.Projects)
		out = append(out, at)
	}
	path := func(p RulePlace) string {
		level := h.level(p.Name)
		var names []string
		for i := len(level) - 1; i >= 0; i-- {
			names = append(names, level[i].Name)
		}
		return strings.Join(names, "/")
	}
	sort.Slice(out, func(i, j int) bool { return path(out[i]) < path(out[j]) })
	return out, nil
}

// RuleFor is whom a rule is for from now on, and whom it was when the person looked.
type RuleFor struct {
	Kind, Config, Name      string
	WasTenants, WasProjects []string
	Tenants, Projects       []string
}

// SetRuleFor writes whom one rule is for, as the person, and leaves the rest of its Config alone.
func (s *Store) SetRuleFor(ctx context.Context, user string, groups []string, platformAdmin bool, ch RuleFor) error {
	if !platformAdmin {
		return ErrNotReached
	}
	h, err := s.read(ctx)
	if err != nil {
		return err
	}
	for _, t := range ch.Tenants {
		if h.by[t] == nil {
			return notAllowed("there is no Tenant %s", t)
		}
	}
	for _, p := range ch.Projects {
		if !slices.ContainsFunc(h.projects, func(x v1alpha1.Project) bool { return kvtenancy.ProjectRef(&x) == p }) {
			return notAllowed("there is no project %s", p)
		}
	}
	cfg := &configv1alpha1.Config{}
	if err := s.Client.Get(ctx, client.ObjectKey{Namespace: kvtenancy.PlatformTenant(), Name: ch.Config}, cfg); err != nil {
		return err
	}
	if ruleKind(cfg) != ch.Kind || ch.Kind == "" {
		return notAllowed("%s holds no such rules", ch.Config)
	}
	// Edited as it is written, so a field this VelaUX does not know stays.
	var props map[string]interface{}
	if err := json.Unmarshal(cfg.Spec.Properties.Raw, &props); err != nil {
		return err
	}
	rules, _ := props["rules"].([]interface{})
	at := slices.IndexFunc(rules, func(r interface{}) bool { m, _ := r.(map[string]interface{}); return m["name"] == ch.Name })
	if at < 0 {
		return ErrAccessChanged
	}
	rule := rules[at].(map[string]interface{})
	if !sameSet(stringsOf(rule["tenants"]), ch.WasTenants) || !sameSet(stringsOf(rule["projects"]), ch.WasProjects) {
		return ErrAccessChanged
	}
	// An empty list says the rule is for nobody, which leaving it out would not.
	rule["tenants"] = append([]string{}, ch.Tenants...)
	delete(rule, "projects")
	if len(ch.Projects) > 0 {
		rule["projects"] = ch.Projects
	}
	raw, err := json.Marshal(props)
	if err != nil {
		return err
	}
	cfg.Spec.Properties = &runtime.RawExtension{Raw: raw}
	c, err := s.person(user, groups)
	if err != nil {
		return err
	}
	return c.Update(ctx, cfg)
}

func stringsOf(v interface{}) []string {
	list, _ := v.([]interface{})
	var out []string
	for _, x := range list {
		if s, ok := x.(string); ok {
			out = append(out, s)
		}
	}
	return out
}

// RuleChoice is a rule a Tenant was given, without whom else it is for. From says who gives it already, where it is
// not the person's to take or leave here.
type RuleChoice struct {
	PlatformRule
	Taken bool
	From  string
}

// RuleChoices are the rules given to a Tenant, at a scope, and whether the person may choose among them.
type RuleChoices struct {
	Rules []RuleChoice
	Can   bool
}

// TenantRules are the Platform's rules given to a Tenant or one above it, or at ScopeProject to that project too, and
// which are taken there.
func (s *Store) TenantRules(ctx context.Context, user string, groups []string, platformAdmin bool, tenant, scope, project string) (*RuleChoices, error) {
	set, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant)
	if err != nil {
		return nil, err
	}
	choices, _, err := s.tenantRules(ctx, tenant, scope, project)
	if err != nil {
		return nil, err
	}
	return &RuleChoices{Rules: choices, Can: set.Can.People && !set.Platform}, nil
}

func (s *Store) tenantRules(ctx context.Context, tenant, scope, project string) ([]RuleChoice, *v1alpha1.Project, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, nil, err
	}
	var p *v1alpha1.Project
	if scope == ScopeProject {
		p = h.inTenant(tenant, project)
	}
	if h.by[tenant] == nil || scope == ScopeLimit || (scope == ScopeProject) != (p != nil) {
		return nil, nil, ErrNotReached
	}
	rules, err := s.platformRules(ctx)
	if err != nil {
		return nil, nil, err
	}
	level := h.level(tenant)
	out := []RuleChoice{}
	for _, r := range rules {
		direct := p != nil && slices.Contains(r.Projects, kvtenancy.ProjectRef(p))
		given := slices.ContainsFunc(level, func(t *v1alpha1.Tenant) bool { return slices.Contains(r.Tenants, t.Name) })
		if !direct && !given {
			continue
		}
		c := RuleChoice{PlatformRule: r}
		c.Config, c.Tenants, c.Projects = "", nil, nil
		for i, t := range level {
			switch takes := slices.Contains(*tenantTakes(t, r.Kind), r.Name); {
			case !takes:
			case i == 0 && p == nil:
				c.Taken = true
			default:
				c.From = alias(t)
			}
		}
		if p != nil {
			c.Taken = slices.Contains(*projectTakes(p, r.Kind), r.Name)
		}
		if direct {
			c.From = "the Platform"
		}
		out = append(out, c)
	}
	return out, p, nil
}

func tenantTakes(t *v1alpha1.Tenant, kind string) *[]string {
	if kind == RuleCluster {
		return &t.Spec.ClusterScopedRules
	}
	return &t.Spec.PlatformNamespaceRules
}

func projectTakes(p *v1alpha1.Project, kind string) *[]string {
	if kind == RuleCluster {
		return &p.Spec.ClusterScopedRules
	}
	return &p.Spec.PlatformNamespaceRules
}

// ID tells the rule from one of the other kind with its name.
func (r PlatformRule) ID() string { return r.Kind + "/" + r.Name }

// RulesChange is what is taken at a scope from now on, and what was when the person looked, by ID.
type RulesChange struct {
	Scope, Project string
	Was, Taken     []string
}

// SetTenantRules writes the rules taken for all a Tenant's projects, or for one, as the person. One it names that the
// Tenant was not given stays as it is, and is not told of.
func (s *Store) SetTenantRules(ctx context.Context, user string, groups []string, tenant string, ch RulesChange) error {
	choices, p, err := s.tenantRules(ctx, tenant, ch.Scope, ch.Project)
	if err != nil {
		return err
	}
	var was []string
	given := map[string]bool{}
	for _, c := range choices {
		given[c.ID()] = true
		if c.Taken {
			was = append(was, c.ID())
		}
	}
	for _, id := range ch.Taken {
		if !given[id] {
			return notAllowed("%s is not one there is to tick", id)
		}
	}
	if !sameSet(was, ch.Was) {
		return ErrAccessChanged
	}
	next := func(kind string, now []string) []string {
		var out []string
		for _, n := range now {
			if !given[kind+"/"+n] {
				out = append(out, n)
			}
		}
		for _, id := range ch.Taken {
			if n, ok := strings.CutPrefix(id, kind+"/"); ok {
				out = append(out, n)
			}
		}
		return out
	}
	if p != nil {
		at := &v1alpha1.Project{}
		if err := s.Client.Get(ctx, client.ObjectKeyFromObject(p), at); err != nil {
			return err
		}
		for _, k := range []string{RuleCluster, RuleNamespace} {
			*projectTakes(at, k) = next(k, *projectTakes(at, k))
		}
		c, err := s.person(user, groups)
		if err != nil {
			return err
		}
		return c.Update(ctx, at)
	}
	return s.change(ctx, user, groups, tenant, func(t *v1alpha1.Tenant) {
		for _, k := range []string{RuleCluster, RuleNamespace} {
			*tenantTakes(t, k) = next(k, *tenantTakes(t, k))
		}
	})
}

// InUse is an Application using what its project may no longer.
type InUse struct {
	Namespace, Application string
	// Project is <tenant>/<project>.
	Project string
	Uses    []string
	Since   time.Time
}

// What vela-core writes on an Application that uses something its project may no longer.
const (
	conditionAccessWithdrawn = "AccessWithdrawn"
	withdrawnPrefix          = "Its project may no longer use: "
)

// StillInUse are the Applications vela-core found using what their projects may no longer, for the Platform's admins.
func (s *Store) StillInUse(ctx context.Context, platformAdmin bool) ([]InUse, error) {
	if !platformAdmin {
		return nil, ErrNotReached
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	held := map[string]string{}
	for i := range h.projects {
		p := &h.projects[i]
		for _, ns := range namespaces(p) {
			held[ns] = kvtenancy.ProjectTenant(p) + "/" + p.Name
		}
	}
	var apps v1beta1.ApplicationList
	if err := s.Client.List(ctx, &apps); err != nil {
		return nil, err
	}
	out := []InUse{}
	for i := range apps.Items {
		a := &apps.Items[i]
		c := a.Status.GetCondition(conditionAccessWithdrawn)
		if c.Status != corev1.ConditionTrue || held[a.Namespace] == "" {
			continue
		}
		out = append(out, InUse{Namespace: a.Namespace, Application: a.Name, Project: held[a.Namespace],
			Uses: strings.Split(strings.TrimPrefix(c.Message, withdrawnPrefix), "; "), Since: c.LastTransitionTime.Time})
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Project+"/"+out[i].Application < out[j].Project+"/"+out[j].Application
	})
	return out, nil
}
