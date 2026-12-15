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

// Package backstagecatalog maps KubeVela Applications to Backstage catalog
// entities: each Application a System, each component a Component, each
// backstage-location trait a Location. Without a hub the names and fields are
// the backstage addon's connector's, so Backstage reads either the same way.
// With a hub, as a Global Portal asks for, every name is qualified with it.
package backstagecatalog

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"regexp"
	"strings"

	"sigs.k8s.io/yaml"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
)

const (
	// AnnCatalog set to "false" leaves an Application out of the catalog.
	AnnCatalog = "backstage.oam.dev/catalog"
	// AnnOwner, AnnDomain and AnnSystem on an Application name its owner, its
	// System's domain, and a System of someone else's to join.
	AnnOwner  = "backstage.oam.dev/owner"
	AnnDomain = "backstage.oam.dev/domain"
	AnnSystem = "backstage.oam.dev/system"
	// AnnDescription, AnnTitle and AnnTags describe the Application's System.
	AnnDescription = "backstage.oam.dev/description"
	AnnTitle       = "backstage.oam.dev/title"
	AnnTags        = "backstage.oam.dev/tags"

	// AnnHealth is the Application's health on its System, a component's on its Component.
	AnnHealth = "kubevela.io/health"
	// AnnWorkflowPhase is the Application's workflow phase, on its System.
	AnnWorkflowPhase = "kubevela.io/workflow-phase"
	// AnnHub is the hub an entity came from, on a Global Portal.
	AnnHub = "kubevela.io/hub"
	// AnnKubernetesCluster sends Backstage's Kubernetes plugin to the hub alone.
	AnnKubernetesCluster = "backstage.io/kubernetes-cluster"

	traitComponent = "backstage-component"
	traitLocation  = "backstage-location"
	defaultOwner   = "group:default/kubevela"
	defaultDomain  = "domain:default/kubevela"
	maxNameLength  = 63
)

// integrationPrefixes are the Application annotations copied onto its
// entities: Backstage's own and the well-known integration annotations.
var integrationPrefixes = []string{
	"backstage.io/", "github.com/", "gitlab.com/", "dev.azure.com/", "jenkins.io/", "circleci.com/", "buildkite.com/",
	"sonarqube.org/", "snyk.io/", "pagerduty.com/", "opsgenie.com/", "sentry.io/", "rollbar.com/", "lighthouse.com/",
	"datadoghq.com/", "grafana/", "argocd/", "jira/", "vault.io/",
}

// ownLabelDomains are label prefixes Kubernetes and KubeVela write, left off the entities.
var ownLabelDomains = []string{"oam.dev", "kubernetes.io", "k8s.io"}

var tagInvalid = regexp.MustCompile(`[^a-z0-9:+#]+`)

// Entity is a Backstage catalog entity.
type Entity struct {
	APIVersion string                 `json:"apiVersion"`
	Kind       string                 `json:"kind"`
	Metadata   *EntityMeta            `json:"metadata"`
	Spec       map[string]interface{} `json:"spec"`
}

// EntityMeta is an entity's metadata.
type EntityMeta struct {
	Name        string            `json:"name"`
	Namespace   string            `json:"namespace,omitempty"`
	Title       string            `json:"title,omitempty"`
	Description string            `json:"description,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Links       []EntityLink      `json:"links,omitempty"`
}

// EntityLink is a link on an entity's page.
type EntityLink struct {
	URL   string `json:"url"`
	Title string `json:"title,omitempty"`
	Icon  string `json:"icon,omitempty"`
	Type  string `json:"type,omitempty"`
}

// trait is the properties of the backstage and backstage-location traits.
type trait struct {
	Type        string            `json:"type,omitempty"`
	LifeCycle   string            `json:"lifecycle,omitempty"`
	Owner       string            `json:"owner,omitempty"`
	System      string            `json:"system,omitempty"`
	Description string            `json:"description,omitempty"`
	Title       string            `json:"title,omitempty"`
	Tags        []string          `json:"tags,omitempty"`
	Annotations map[string]string `json:"annotations,omitempty"`
	Labels      map[string]string `json:"labels,omitempty"`
	Links       []EntityLink      `json:"links,omitempty"`
	Targets     []string          `json:"targets,omitempty"`
}

// Application is an Application CR and what VelaUX knows of it.
type Application struct {
	CR *v1beta1.Application
	// Name is the name VelaUX knows it by, which its link opens.
	Name string
	// Health and WorkflowPhase are VelaUX's words for its state; empty says nothing.
	Health, WorkflowPhase string
}

// Options shape the entities.
type Options struct {
	// LinkBase is VelaUX's address for "Open in VelaUX" links; empty adds none.
	LinkBase string
	// Hub qualifies every name and points the links and the Kubernetes plugin at it.
	Hub string
}

// Listed is false for an Application annotated out of the catalog or in one of exclude.
func Listed(cr *v1beta1.Application, exclude []string) bool {
	for _, ns := range exclude {
		if cr.Namespace == ns {
			return false
		}
	}
	return cr.Annotations[AnnCatalog] != "false"
}

// Entities is app's System (unless it names another's), a Component per
// component, and a Location per backstage-location trait.
func Entities(app Application, o Options) []Entity {
	cr := app.CR
	ann := cr.Annotations
	qualify := func(name string) string { return qualified(o.Hub, name) }
	owner := firstOf(ann[AnnOwner], defaultOwner)
	system := ann[AnnSystem]
	appAnnotations := integrationAnnotations(ann)
	appLabels := ownLabelsDropped(cr.Labels)
	appTags := sanitizeTags(splitTags(ann[AnnTags]))
	link := o.link(app.Name)
	hubTag := []string{}
	if o.Hub != "" {
		hubTag = []string{"hub:" + o.Hub}
		appAnnotations[AnnHub] = o.Hub
		appAnnotations[AnnKubernetesCluster] = o.Hub
	}

	var out []Entity
	if system == "" {
		system = qualify(cr.Name)
		annotations := copyOf(appAnnotations)
		setIf(annotations, AnnHealth, app.Health)
		setIf(annotations, AnnWorkflowPhase, app.WorkflowPhase)
		domain := defaultDomain
		if o.Hub != "" {
			domain = "domain:default/" + o.Hub
		}
		out = append(out, Entity{
			APIVersion: entityAPIVersion,
			Kind:       "System",
			Metadata: &EntityMeta{
				Name:        system,
				Namespace:   cr.Namespace,
				Title:       ann[AnnTitle],
				Description: ann[AnnDescription],
				Tags:        sanitizeTags(concat(appTags, []string{"vela-app", cr.Namespace}, hubTag)),
				Annotations: emptyAsNil(annotations),
				Labels:      appLabels,
				Links:       link,
			},
			Spec: map[string]interface{}{"owner": owner, "domain": firstOf(ann[AnnDomain], domain)},
		})
	}

	health := componentHealth(cr.Status.Services)
	for _, comp := range cr.Spec.Components {
		bt, _ := traitOf(comp, "backstage", traitComponent)
		annotations := map[string]string{
			"backstage.io/kubernetes-label-selector": "app.oam.dev/name=" + cr.Name + ",app.oam.dev/component=" + comp.Name,
			"backstage.io/kubernetes-namespace":      cr.Namespace,
		}
		for k, v := range appAnnotations {
			annotations[k] = v
		}
		for k, v := range bt.Annotations {
			annotations[k] = v
		}
		setIf(annotations, AnnHealth, health[comp.Name])
		labels := appLabels
		if len(bt.Labels) > 0 {
			labels = bt.Labels
		}
		tags := appTags
		if len(bt.Tags) > 0 {
			tags = bt.Tags
		}
		spec := map[string]interface{}{
			"type":      firstOf(bt.Type, comp.Type),
			"lifecycle": firstOf(bt.LifeCycle, "default"),
			"owner":     firstOf(bt.Owner, owner),
			"system":    firstOf(bt.System, system),
		}
		if len(comp.DependsOn) > 0 {
			deps := make([]string, 0, len(comp.DependsOn))
			for _, d := range comp.DependsOn {
				deps = append(deps, "component:"+cr.Namespace+"/"+EntityName(qualify(cr.Name), d))
			}
			spec["dependsOn"] = deps
		}
		out = append(out, Entity{
			APIVersion: entityAPIVersion,
			Kind:       "Component",
			Metadata: &EntityMeta{
				Name:        EntityName(qualify(cr.Name), comp.Name),
				Namespace:   cr.Namespace,
				Title:       firstOf(bt.Title, comp.Name),
				Description: bt.Description,
				Tags:        sanitizeTags(concat(tags, []string{"vela-component", cr.Namespace}, hubTag)),
				Annotations: annotations,
				Labels:      labels,
				Links:       append(append([]EntityLink{}, bt.Links...), link...),
			},
			Spec: spec,
		})

		if loc, ok := traitOf(comp, traitLocation); ok {
			out = append(out, Entity{
				APIVersion: entityAPIVersion,
				Kind:       "Location",
				Metadata:   &EntityMeta{Name: EntityName(qualify(cr.Name), comp.Name), Namespace: cr.Namespace},
				Spec:       map[string]interface{}{"type": firstOf(loc.Type, "url"), "targets": loc.Targets},
			})
		}
	}
	return out
}

// entityAPIVersion is the Backstage catalog API every entity is written in.
const entityAPIVersion = "backstage.io/v1alpha1"

// Location is a url Location for Backstage to read target from.
func Location(name, description, target string) Entity {
	return Entity{
		APIVersion: entityAPIVersion,
		Kind:       "Location",
		Metadata:   &EntityMeta{Name: name, Description: description},
		Spec:       map[string]interface{}{"type": "url", "target": target},
	}
}

// HubDomain is the Domain a Global Portal writes for hub, titled with its alias.
func HubDomain(hub, alias, linkBase string) Entity {
	d := Entity{
		APIVersion: entityAPIVersion,
		Kind:       "Domain",
		Metadata: &EntityMeta{
			Name:        hub,
			Title:       alias,
			Annotations: map[string]string{AnnHub: hub},
			Tags:        []string{"hub:" + hub},
		},
		Spec: map[string]interface{}{"owner": defaultOwner},
	}
	if linkBase != "" {
		d.Metadata.Links = []EntityLink{{URL: strings.TrimSuffix(linkBase, "/") + "/hubs/" + hub + "/applications", Title: "Open in VelaUX", Icon: "dashboard"}}
	}
	return d
}

// YAML is entities as multi-document YAML, as a url Location reads them.
func YAML(entities []Entity) ([]byte, error) {
	var out []byte
	for _, e := range entities {
		doc, err := yaml.Marshal(e)
		if err != nil {
			return nil, err
		}
		out = append(out, "---\n"...)
		out = append(out, doc...)
	}
	return out, nil
}

// EntityName names a component's entity after its Application, as two
// Applications in a namespace may each have a component of the same name.
func EntityName(app, component string) string {
	return fit(app + "-" + component)
}

// fit cuts a name past Backstage's 63 characters and gives it a hash.
func fit(name string) string {
	if len(name) <= maxNameLength {
		return name
	}
	sum := sha256.Sum256([]byte(name))
	return strings.TrimRight(name[:maxNameLength-9], "-_.") + "-" + hex.EncodeToString(sum[:])[:8]
}

// qualified is name on hub, or name itself without one. Hub names never hold
// a dot, so the first dot ends the hub.
func qualified(hub, name string) string {
	if hub == "" {
		return name
	}
	return fit(hub + "." + name)
}

func (o Options) link(name string) []EntityLink {
	if o.LinkBase == "" {
		return nil
	}
	base := strings.TrimSuffix(o.LinkBase, "/")
	if o.Hub != "" {
		base += "/hubs/" + o.Hub
	}
	return []EntityLink{{URL: base + "/applications/" + name, Title: "Open in VelaUX", Icon: "dashboard"}}
}

// componentHealth is each component's health from the Application's status:
// unhealthy where any of its workloads is.
func componentHealth(services []common.ApplicationComponentStatus) map[string]string {
	out := map[string]string{}
	for _, s := range services {
		switch {
		case !s.Healthy:
			out[s.Name] = "unhealthy"
		case out[s.Name] == "":
			out[s.Name] = "healthy"
		}
	}
	return out
}

// traitOf reads the first trait of one of types on comp.
func traitOf(comp common.ApplicationComponent, types ...string) (trait, bool) {
	for _, tr := range comp.Traits {
		for _, t := range types {
			if tr.Type != t {
				continue
			}
			var bt trait
			if tr.Properties != nil && len(tr.Properties.Raw) > 0 {
				if err := json.Unmarshal(tr.Properties.Raw, &bt); err != nil {
					return trait{}, false
				}
			}
			return bt, true
		}
	}
	return trait{}, false
}

func integrationAnnotations(ann map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range ann {
		for _, p := range integrationPrefixes {
			if strings.HasPrefix(k, p) {
				out[k] = v
				break
			}
		}
	}
	return out
}

func ownLabelsDropped(labels map[string]string) map[string]string {
	if len(labels) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range labels {
		if !ownLabel(k) {
			out[k] = v
		}
	}
	return out
}

func ownLabel(key string) bool {
	i := strings.Index(key, "/")
	if i < 0 {
		return false
	}
	domain := key[:i]
	for _, d := range ownLabelDomains {
		if domain == d || strings.HasSuffix(domain, "."+d) {
			return true
		}
	}
	return false
}

func splitTags(raw string) []string {
	var out []string
	for _, t := range strings.Split(raw, ",") {
		if t = strings.TrimSpace(t); t != "" {
			out = append(out, t)
		}
	}
	return out
}

// sanitizeTags lowercases tags into Backstage's form (words of [a-z0-9:+#]
// joined by "-"), dropping empty and repeated ones.
func sanitizeTags(tags []string) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, t := range tags {
		t = strings.Trim(tagInvalid.ReplaceAllString(strings.ToLower(strings.TrimSpace(t)), "-"), "-")
		if len(t) > maxNameLength {
			t = strings.TrimRight(t[:maxNameLength], "-")
		}
		if t == "" || seen[t] {
			continue
		}
		seen[t] = true
		out = append(out, t)
	}
	return out
}

func concat(lists ...[]string) []string {
	var out []string
	for _, l := range lists {
		out = append(out, l...)
	}
	return out
}

func copyOf(m map[string]string) map[string]string {
	out := make(map[string]string, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func emptyAsNil(m map[string]string) map[string]string {
	if len(m) == 0 {
		return nil
	}
	return m
}

func setIf(m map[string]string, k, v string) {
	if v != "" {
		m[k] = v
	}
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}
