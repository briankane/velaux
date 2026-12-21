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
	"fmt"
	"sort"
	"sync"
	"time"

	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"
	"sigs.k8s.io/controller-runtime/pkg/client"

	accessv1alpha1 "github.com/oam-dev/kubevela/apis/access.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/access"
	"github.com/oam-dev/kubevela/pkg/access/sessions"
	"github.com/oam-dev/kubevela/pkg/utils/common"
)

// AssumableRole is a role a person may assume in a VelaUX project: an AccessRole of that name in some of the
// Tenant's namespaces.
type AssumableRole struct {
	Name          string        `json:"name"`
	Role          string        `json:"role,omitempty"`
	Namespaces    []string      `json:"namespaces"`
	MaxDuration   time.Duration `json:"maxDuration,omitempty"`
	RequireReason bool          `json:"requireReason,omitempty"`
}

// Session is an open session VelaUX holds for a person, in one namespace.
type Session struct {
	Namespace string    `json:"namespace"`
	Role      string    `json:"role"`
	Name      string    `json:"name"`
	ExpiresAt time.Time `json:"expiresAt"`
	token     string
}

// Sessions opens KEP-2.37 sessions for people as they pick a role in VelaUX, and keeps their tokens in memory: a
// person's calls into a namespace they hold a session in are made with its token.
type Sessions struct {
	// Config is VelaUX's own; a session is asked for impersonating the person, as admission requires.
	Config *rest.Config
	// Client reads Tenants, Projects and AccessRoles as VelaUX.
	Client client.Client
	// Wait is how long a session may take to open.
	Wait time.Duration

	mu   sync.Mutex
	open map[string]map[string]Session
}

func (s *Sessions) as(user string, groups []string) (client.Client, error) {
	cfg := rest.CopyConfig(s.Config)
	cfg.WrapTransport = nil
	cfg.Impersonate = rest.ImpersonationConfig{UserName: user, Groups: append(append([]string{}, groups...), "system:authenticated")}
	return client.New(cfg, client.Options{Scheme: common.Scheme})
}

// namespaces are the project's: every Project of its Tenant.
func (s *Sessions) namespaces(ctx context.Context, project string) ([]string, error) {
	var ps v1alpha1.ProjectList
	if err := s.Client.List(ctx, &ps); err != nil {
		return nil, err
	}
	var out []string
	for _, p := range ps.Items {
		if p.Spec.Tenant == project {
			out = append(out, p.Name)
		}
	}
	sort.Strings(out)
	return out, nil
}

// StandingGrants reports whether the project's Tenant gives its members standing roles; false means they work
// through sessions.
func (s *Sessions) StandingGrants(ctx context.Context, project string) (bool, error) {
	t := &v1alpha1.Tenant{}
	if err := s.Client.Get(ctx, client.ObjectKey{Name: project}, t); err != nil {
		return true, client.IgnoreNotFound(err)
	}
	return t.Spec.StandingGrants == nil || *t.Spec.StandingGrants, nil
}

// Assumable are the roles the person may assume in the project, by the same check the minter makes.
func (s *Sessions) Assumable(ctx context.Context, user string, groups []string, project string) ([]AssumableRole, error) {
	nss, err := s.namespaces(ctx, project)
	if err != nil {
		return nil, err
	}
	me, err := s.as(user, groups)
	if err != nil {
		return nil, err
	}
	byName := map[string]*AssumableRole{}
	for _, ns := range nss {
		var ars accessv1alpha1.AccessRoleList
		if err := s.Client.List(ctx, &ars, client.InNamespace(ns)); err != nil {
			return nil, err
		}
		for _, ar := range ars.Items {
			review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
				Namespace: ns, Verb: access.VerbAssume, Group: "access.oam.dev", Resource: "roles", Name: ar.Name}}}
			if err := me.Create(ctx, review); err != nil {
				return nil, err
			}
			if !review.Status.Allowed {
				continue
			}
			r := byName[ar.Name]
			if r == nil {
				r = &AssumableRole{Name: ar.Name, Role: ar.Spec.Role, MaxDuration: ar.Spec.MaxDuration.Duration}
				byName[ar.Name] = r
			}
			r.Namespaces = append(r.Namespaces, ns)
			r.RequireReason = r.RequireReason || ar.Spec.RequireReason
			if d := ar.Spec.MaxDuration.Duration; d > 0 && (r.MaxDuration == 0 || d < r.MaxDuration) {
				r.MaxDuration = d
			}
		}
	}
	out := make([]AssumableRole, 0, len(byName))
	for _, r := range byName {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// Assume opens a session for the role in each of the project's namespaces the person may assume it in, as them,
// and keeps the tokens.
func (s *Sessions) Assume(ctx context.Context, user string, groups []string, project, role string, d time.Duration, reason string) ([]Session, error) {
	roles, err := s.Assumable(ctx, user, groups, project)
	if err != nil {
		return nil, err
	}
	var target *AssumableRole
	for i := range roles {
		if roles[i].Name == role {
			target = &roles[i]
		}
	}
	if target == nil {
		return nil, fmt.Errorf("you may not assume %s in %s", role, project)
	}
	me, err := s.as(user, groups)
	if err != nil {
		return nil, err
	}
	who := &authenticationv1.SelfSubjectReview{}
	if err := me.Create(ctx, who); err != nil {
		return nil, fmt.Errorf("asking the API server who you are: %w", err)
	}
	wait := s.Wait
	if wait == 0 {
		wait = 30 * time.Second
	}
	var opened []Session
	for _, ns := range target.Namespaces {
		pub, priv, err := sessions.NewKey()
		if err != nil {
			return opened, err
		}
		sess := &accessv1alpha1.AccessSession{ObjectMeta: metav1.ObjectMeta{Namespace: ns, GenerateName: role + "-",
			Annotations: map[string]string{sessions.AnnotationUser: who.Status.UserInfo.Username, sessions.AnnotationGroups: sessions.JoinGroups(who.Status.UserInfo.Groups)}},
			Spec: accessv1alpha1.AccessSessionSpec{Role: role, Duration: metav1.Duration{Duration: d}, Reason: reason, PublicKey: pub}}
		if err := me.Create(ctx, sess); err != nil {
			return opened, fmt.Errorf("the hub refused the session in %s: %w", ns, err)
		}
		deadline := time.Now().Add(wait)
		for sess.Status.Phase == "" || sess.Status.Phase == accessv1alpha1.SessionPending {
			if time.Now().After(deadline) {
				return opened, fmt.Errorf("session %s/%s did not open within %s", ns, sess.Name, wait)
			}
			time.Sleep(500 * time.Millisecond)
			if err := s.Client.Get(ctx, client.ObjectKeyFromObject(sess), sess); err != nil {
				return opened, err
			}
		}
		if sess.Status.Phase != accessv1alpha1.SessionOpen {
			return opened, fmt.Errorf("session %s/%s is %s: %s", ns, sess.Name, sess.Status.Phase, sess.Status.Message)
		}
		tok, err := sessions.Open(pub, priv, sess.Status.SealedToken)
		if err != nil {
			return opened, err
		}
		o := Session{Namespace: ns, Role: role, Name: sess.Name, ExpiresAt: sess.Status.ExpiresAt.Time, token: tok}
		s.keep(user, o)
		opened = append(opened, o)
	}
	return opened, nil
}

func (s *Sessions) keep(user string, o Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open == nil {
		s.open = map[string]map[string]Session{}
	}
	if s.open[user] == nil {
		s.open[user] = map[string]Session{}
	}
	s.open[user][o.Namespace] = o
}

// Open are the person's sessions still open in the project's namespaces.
func (s *Sessions) Open(ctx context.Context, user, project string) ([]Session, error) {
	nss, err := s.namespaces(ctx, project)
	if err != nil {
		return nil, err
	}
	var out []Session
	for _, ns := range nss {
		if o, ok := s.session(user, ns); ok {
			out = append(out, o)
		}
	}
	return out, nil
}

func (s *Sessions) session(user, ns string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.open[user][ns]
	if ok && time.Now().After(o.ExpiresAt) {
		delete(s.open[user], ns)
		return Session{}, false
	}
	return o, ok
}

// Token is the token of the person's open session in the namespace.
func (s *Sessions) Token(user, ns string) (string, bool) {
	o, ok := s.session(user, ns)
	return o.token, ok
}

// End ends the person's sessions in the project: deleting a session revokes its token within seconds.
func (s *Sessions) End(ctx context.Context, user string, groups []string, project string) error {
	open, err := s.Open(ctx, user, project)
	if err != nil {
		return err
	}
	me, err := s.as(user, groups)
	if err != nil {
		return err
	}
	for _, o := range open {
		sess := &accessv1alpha1.AccessSession{ObjectMeta: metav1.ObjectMeta{Namespace: o.Namespace, Name: o.Name}}
		if err := me.Delete(ctx, sess); client.IgnoreNotFound(err) != nil {
			return err
		}
		s.mu.Lock()
		delete(s.open[user], o.Namespace)
		s.mu.Unlock()
	}
	return nil
}
