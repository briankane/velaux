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
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"

	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// roleOrder ranks VelaUX's built-in project roles, highest first.
var roleOrder = []string{"project-admin", "app-developer", roleProjectOperator, "project-viewer"}

// Asker asks the API server what a person may do, as them: KEP-2.37 has VelaUX take a person's project role from
// Kubernetes, not its datastore.
type Asker struct {
	// Config is VelaUX's own; a review is made impersonating the person.
	Config *rest.Config
	// Rules is what the person may do in a namespace; it defaults to a SelfSubjectRulesReview.
	Rules func(ctx context.Context, user string, groups []string, namespace string) ([]authorizationv1.ResourceRule, error)
	// TTL is how long an answer is kept.
	TTL time.Duration
	// Token is the person's open session in a namespace, whose role's rules are theirs there.
	Token func(user, namespace string) (string, bool)
	// Refused drops the person's session whose token the hub no longer takes.
	Refused func(user, token string)

	mu    sync.Mutex
	cache map[string]answer
}

type answer struct {
	role string
	at   time.Time
}

func (a *Asker) rules(ctx context.Context, user string, groups []string, ns string) ([]authorizationv1.ResourceRule, error) {
	if a.Rules != nil {
		return a.Rules(ctx, user, groups, ns)
	}
	if tok, ok := a.token(user, ns); ok {
		rules, err := reviewRules(ctx, AsToken(a.Config, tok), ns)
		if !apierrors.IsUnauthorized(err) || a.Refused == nil {
			return rules, err
		}
		a.Refused(user, tok)
	}
	cfg := rest.CopyConfig(a.Config)
	cfg.WrapTransport = nil
	cfg.Impersonate = rest.ImpersonationConfig{UserName: user, Groups: append(append([]string{}, groups...), "system:authenticated")}
	return reviewRules(ctx, cfg, ns)
}

// reviewRules is what whoever cfg signs in as may do in the namespace.
func reviewRules(ctx context.Context, cfg *rest.Config, ns string) ([]authorizationv1.ResourceRule, error) {
	cs, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return nil, err
	}
	r, err := cs.AuthorizationV1().SelfSubjectRulesReviews().Create(ctx,
		&authorizationv1.SelfSubjectRulesReview{Spec: authorizationv1.SelfSubjectRulesReviewSpec{Namespace: ns}}, metav1.CreateOptions{})
	if err != nil {
		return nil, err
	}
	return r.Status.ResourceRules, nil
}

func (a *Asker) token(user, ns string) (string, bool) {
	if a.Token == nil {
		return "", false
	}
	return a.Token(user, ns)
}

// Forget drops what is kept for user, as their sessions change.
func (a *Asker) Forget(user string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	for k := range a.cache {
		if strings.HasPrefix(k, user+"|") {
			delete(a.cache, k)
		}
	}
}

// AsToken is cfg's server, authenticated by token alone: no client certificate, no impersonation.
func AsToken(cfg *rest.Config, token string) *rest.Config {
	return &rest.Config{Host: cfg.Host, APIPath: cfg.APIPath, BearerToken: token, QPS: cfg.QPS, Burst: cfg.Burst,
		TLSClientConfig: rest.TLSClientConfig{Insecure: cfg.Insecure, ServerName: cfg.ServerName, CAFile: cfg.CAFile, CAData: cfg.CAData}}
}

// Role is the highest VelaUX role user holds in any of the namespaces, or "".
func (a *Asker) Role(ctx context.Context, user string, groups []string, namespaces []string) (string, error) {
	g := append([]string{}, groups...)
	sort.Strings(g)
	ns := append([]string{}, namespaces...)
	sort.Strings(ns)
	key := user + "|" + strings.Join(g, ",") + "|" + strings.Join(ns, ",")
	ttl := a.TTL
	if ttl == 0 {
		ttl = 10 * time.Second
	}
	a.mu.Lock()
	if v, ok := a.cache[key]; ok && time.Since(v.at) < ttl {
		a.mu.Unlock()
		return v.role, nil
	}
	a.mu.Unlock()
	best := len(roleOrder)
	for _, n := range ns {
		rules, err := a.rules(ctx, user, groups, n)
		if err != nil {
			return "", err
		}
		for i, r := range roleOrder {
			if r == roleOf(rules) && i < best {
				best = i
			}
		}
	}
	role := ""
	if best < len(roleOrder) {
		role = roleOrder[best]
	}
	a.mu.Lock()
	if a.cache == nil {
		a.cache = map[string]answer{}
	}
	a.cache[key] = answer{role: role, at: time.Now()}
	a.mu.Unlock()
	return role, nil
}

// roleOf is the built-in VelaUX role that rules amount to: a viewer who may start Operations is an operator.
func roleOf(rules []authorizationv1.ResourceRule) string {
	role := kvtenancy.VelaUXRoleOf(rules)
	has := func(in []string, want string) bool { return slices.Contains(in, want) || slices.Contains(in, "*") }
	if role == "project-viewer" && slices.ContainsFunc(rules, func(r authorizationv1.ResourceRule) bool {
		return len(r.ResourceNames) == 0 && has(r.Verbs, "create") && has(r.APIGroups, "core.oam.dev") && has(r.Resources, "operations")
	}) {
		return roleProjectOperator
	}
	return role
}

// ProjectRoles are user's VelaUX roles in the project: the built-in role Kubernetes gives them in its namespaces, and
// the custom roles VelaUX alone keeps for them.
func (s *Store) ProjectRoles(ctx context.Context, user string, groups []string, project string) ([]string, error) {
	h, err := s.read(ctx)
	if err != nil {
		return nil, err
	}
	p := h.project(project)
	if p == nil {
		return nil, nil
	}
	var roles []string
	if s.Asker != nil {
		role, err := s.Asker.Role(ctx, user, groups, namespaces(p))
		if err != nil {
			return nil, err
		}
		if role != "" {
			roles = append(roles, role)
		}
	}
	return append(roles, rolesByUser(p, kvtenancy.AnnotationVelaUXMemberRoles)[user]...), nil
}
