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
	"sort"

	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// The kinds a project reads from elsewhere, as the Access page names them.
const (
	KindConfig   = "Config"
	KindTemplate = "ConfigTemplate"
	KindProject  = "Project"
)

// Readable is something a Tenant's projects, or one of them, may read: a Config or template held above, an object
// another project or Tenant shares, or the whole of another project.
type Readable struct {
	Kind, Name, Alias string
	// Template is the one a Config is made from.
	Template string
	// From is who holds it, as people know them, and Namespace where.
	From, Namespace string
	// Private keeps one the Tenant holds itself from the projects below. Own marks those, the only ones changed here.
	Private, Own bool
	// Use is set where the project may do more than read.
	Use bool
}

// Readables are what the Tenant's projects, or with project set that one, may read beyond their own namespaces, and
// whether the person may change what this Tenant keeps private. Templates are told to a platform admin alone.
func (s *Store) Readables(ctx context.Context, user string, groups []string, platformAdmin bool, tenant, project string) ([]Readable, bool, error) {
	if _, err := s.TenantSettings(ctx, user, groups, platformAdmin, tenant); err != nil {
		return nil, false, err
	}
	h, err := s.read(ctx)
	if err != nil {
		return nil, false, err
	}
	var out []Readable
	may := false
	level := h.level(tenant)
	if tenant != kvtenancy.PlatformTenant() {
		if p := h.by[kvtenancy.PlatformTenant()]; p != nil {
			level = append(level, p)
		}
	}
	for i, t := range level {
		own := i == 0
		var configs configv1alpha1.ConfigList
		if err := s.Client.List(ctx, &configs, client.InNamespace(home(t))); err != nil {
			return nil, false, err
		}
		for _, c := range configs.Items {
			if access.IsSettings(c.Namespace, c.Name, c.Spec.TemplateRef) {
				continue // KubeVela's own, which no project reads
			}
			r := Readable{Kind: KindConfig, Name: c.Name, Alias: c.Spec.Alias, From: alias(t), Namespace: c.Namespace, Private: c.Labels[access.LabelPrivate] == "true", Own: own && project == ""}
			if c.Spec.TemplateRef != nil {
				r.Template = c.Spec.TemplateRef.Name
			}
			// What is private is its owner's to know of.
			if !r.Private || r.Own {
				out = append(out, r)
			}
		}
		// The templates behind Configs are the Platform's business: a Tenant's people work with the Configs.
		if !platformAdmin {
			continue
		}
		var templates configv1alpha1.ConfigTemplateList
		if err := s.Client.List(ctx, &templates, client.InNamespace(home(t))); err != nil {
			return nil, false, err
		}
		for _, c := range templates.Items {
			r := Readable{Kind: KindTemplate, Name: c.Name, Alias: c.Spec.Alias, From: alias(t), Namespace: c.Namespace, Private: c.Labels[access.LabelPrivate] == "true", Own: own && project == ""}
			if !r.Private || r.Own {
				out = append(out, r)
			}
		}
	}
	if project != "" {
		p := h.inTenant(tenant, project)
		if p == nil {
			return nil, false, ErrNotReached
		}
		shared, err := s.sharedWith(ctx, h, p)
		if err != nil {
			return nil, false, err
		}
		out = append(out, shared...)
	} else {
		w, err := s.person(user, groups)
		if err != nil {
			return nil, false, err
		}
		may = s.allowedIn(ctx, w, "update", configv1alpha1.Group, "configs", home(level[0]))
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		return out[i].Name < out[j].Name
	})
	return out, may, nil
}

// sharedWith is what other projects and Tenants let p reach, read from the bindings the Tenant controller wrote for it.
func (s *Store) sharedWith(ctx context.Context, h *hub, p *v1alpha1.Project) ([]Readable, error) {
	var rbs rbacv1.RoleBindingList
	if err := s.Client.List(ctx, &rbs, client.MatchingLabels{kvtenancy.LabelManaged: "true"}); err != nil {
		return nil, err
	}
	ns := kvtenancy.ProjectNamespace(p)
	from := map[string]string{}
	for _, t := range h.by {
		from[home(t)] = alias(t)
	}
	for i := range h.projects {
		for _, n := range namespaces(&h.projects[i]) {
			from[n] = h.projectName(&h.projects[i])
		}
	}
	seen := map[Readable]bool{}
	var out []Readable
	add := func(r Readable) {
		if !seen[r] {
			seen[r] = true
			out = append(out, r)
		}
	}
	for _, b := range rbs.Items {
		if contains(namespaces(p), b.Namespace) || !bindsProject(b.Subjects, ns) {
			continue
		}
		who := from[b.Namespace]
		if who == "" {
			who = b.Namespace
		}
		switch {
		case b.RoleRef.Kind == "ClusterRole" && (b.RoleRef.Name == kvtenancy.RoleProjectReader || b.RoleRef.Name == kvtenancy.RoleProjectUser):
			add(Readable{Kind: KindProject, Name: who, From: who, Namespace: b.Namespace, Use: b.RoleRef.Name == kvtenancy.RoleProjectUser})
		case b.RoleRef.Kind == "Role":
			role := &rbacv1.Role{}
			if err := s.Client.Get(ctx, client.ObjectKey{Namespace: b.Namespace, Name: b.RoleRef.Name}, role); apierrors.IsNotFound(err) {
				continue
			} else if err != nil {
				return nil, err
			}
			for _, rule := range role.Rules {
				for _, resource := range rule.Resources {
					names := rule.ResourceNames
					if len(names) == 0 {
						// A rule naming nothing covers every object.
						names = []string{"*"}
					}
					for _, n := range names {
						add(Readable{Kind: sharedKind(resource), Name: n, From: who, Namespace: b.Namespace, Use: writes(rule.Verbs)})
					}
				}
			}
		}
	}
	return out, nil
}

func bindsProject(subjects []rbacv1.Subject, ns string) bool {
	for _, s := range subjects {
		if s.Kind == rbacv1.ServiceAccountKind && s.Namespace == ns && s.Name == access.ProjectServiceAccount {
			return true
		}
	}
	return false
}

func sharedKind(resource string) string {
	switch resource {
	case "configs":
		return KindConfig
	case "secrets":
		return "Secret"
	case "configmaps":
		return "ConfigMap"
	}
	return resource
}

func writes(verbs []string) bool {
	for _, v := range verbs {
		if v != "get" && v != "list" && v != "watch" {
			return true
		}
	}
	return false
}

// SetPrivate keeps a Config or template the Tenant holds from the projects below, or lets them read it, as the person.
func (s *Store) SetPrivate(ctx context.Context, user string, groups []string, tenant, kind, name string, private bool) error {
	t := &v1alpha1.Tenant{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: tenant}, t); err != nil {
		return err
	}
	var obj client.Object
	switch kind {
	case KindConfig:
		obj = &configv1alpha1.Config{}
	case KindTemplate:
		obj = &configv1alpha1.ConfigTemplate{}
	default:
		return ErrNotReached
	}
	w, err := s.person(user, groups)
	if err != nil {
		return err
	}
	if err := w.Get(ctx, client.ObjectKey{Namespace: home(t), Name: name}, obj); err != nil {
		return err
	}
	was := obj.DeepCopyObject().(client.Object)
	labels := map[string]string{}
	for k, v := range obj.GetLabels() {
		labels[k] = v
	}
	if private {
		labels[access.LabelPrivate] = "true"
	} else {
		delete(labels, access.LabelPrivate)
	}
	obj.SetLabels(labels)
	return w.Patch(ctx, obj, client.MergeFrom(was))
}
