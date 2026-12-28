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

	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/google/uuid"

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
	// RequireApproval is set when a session waits for an approver before it opens.
	RequireApproval bool `json:"requireApproval,omitempty"`
	// Limited is set when the role caps how many sessions open in a window.
	Limited bool `json:"limited,omitempty"`
	hub     bool
}

// Session is a session VelaUX holds for a person, in one namespace: open, or waiting for approval.
type Session struct {
	Namespace string                      `json:"namespace"`
	Role      string                      `json:"role"`
	Name      string                      `json:"name"`
	Phase     accessv1alpha1.SessionPhase `json:"phase"`
	Message   string                      `json:"message,omitempty"`
	ExpiresAt time.Time                   `json:"expiresAt,omitempty"`
	// hub is set for a role over the whole hub, whose rights are not its namespace's.
	hub     bool
	token   string
	public  string
	private *[32]byte
}

// LabelRequest ties the sessions VelaUX opens for one assumption, one per namespace, so an approver answers them
// together.
const LabelRequest = "velaux.oam.dev/request"

// Request is an assumption waiting for the person to approve it, across the project's namespaces.
type Request struct {
	ID        string    `json:"id"`
	Project   string    `json:"project"`
	User      string    `json:"user"`
	Role      string    `json:"role"`
	Reason    string    `json:"reason,omitempty"`
	Exemption bool      `json:"exemption,omitempty"`
	Message   string    `json:"message,omitempty"`
	Asked     time.Time `json:"asked"`
	sessions  []client.ObjectKey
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

	// asUser is a client acting as a person; it defaults to one impersonating them.
	asUser func(user string, groups []string) (client.Client, error)

	mu   sync.Mutex
	open map[string]map[string]Session
}

// HubRoles stands for a project where the roles over the whole hub are asked for, such as clusters-full.
const HubRoles = "_hub"

// overHub reports whether ar is a role over the whole hub, rather than over the namespace it is in.
func overHub(ar *accessv1alpha1.AccessRole) bool {
	return ar.Namespace == kvtenancy.PlatformTenant() && ar.Spec.Role == "" && ar.Spec.GrantScope != accessv1alpha1.GrantScopeNamespace
}

func (s *Sessions) as(user string, groups []string) (client.Client, error) {
	if s.asUser != nil {
		return s.asUser(user, groups)
	}
	cfg := rest.CopyConfig(s.Config)
	cfg.WrapTransport = nil
	cfg.Impersonate = rest.ImpersonationConfig{UserName: user, Groups: append(append([]string{}, groups...), "system:authenticated")}
	return client.New(cfg, client.Options{Scheme: common.Scheme})
}

// project is the Project VelaUX knows by name, or nil.
func (s *Sessions) project(ctx context.Context, name string) (*hub, *v1alpha1.Project, error) {
	h, err := (&Store{Client: s.Client}).read(ctx)
	if err != nil {
		return nil, nil, err
	}
	return h, h.project(name), nil
}

// namespaces are where the project's sessions are opened: its own namespace, whose roles reach its others.
func (s *Sessions) namespaces(ctx context.Context, project string) ([]string, error) {
	if project == HubRoles {
		return []string{kvtenancy.PlatformTenant()}, nil
	}
	_, p, err := s.project(ctx, project)
	if err != nil || p == nil {
		return nil, err
	}
	return []string{kvtenancy.ProjectNamespace(p)}, nil
}

// StandingGrants reports whether the project's Tenant, and those above it, give members standing roles; false means
// they work through sessions.
func (s *Sessions) StandingGrants(ctx context.Context, project string) (bool, error) {
	h, p, err := s.project(ctx, project)
	if err != nil || p == nil {
		return true, err
	}
	for _, t := range h.level(kvtenancy.ProjectTenant(p)) {
		if !t.StandingGrantsEnabled() {
			return false, nil
		}
	}
	return true, nil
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
		for i := range ars.Items {
			ar := &ars.Items[i]
			if project == HubRoles && !overHub(ar) {
				continue
			}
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
				r = &AssumableRole{Name: ar.Name, Role: ar.Spec.Role, MaxDuration: ar.Spec.MaxDuration.Duration, hub: overHub(ar)}
				byName[ar.Name] = r
			}
			r.Namespaces = append(r.Namespaces, ns)
			r.RequireReason = r.RequireReason || ar.Spec.RequireReason
			r.RequireApproval = r.RequireApproval || ar.Spec.RequireApproval != nil
			r.Limited = r.Limited || len(ar.Spec.Limits) > 0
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

// Assume asks for a session of the role in each of the project's namespaces the person may assume it in, as them,
// and keeps what the hub answers: open ones with their tokens, ones waiting for approval with their keys. exemption
// asks to pass the role's limits.
func (s *Sessions) Assume(ctx context.Context, user string, groups []string, project, role string, d time.Duration, reason string, exemption bool) ([]Session, error) {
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
		if project == HubRoles {
			return nil, fmt.Errorf("you may not assume %s", role)
		}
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
	request := uuid.NewString()[:8]
	var held []Session
	for _, ns := range target.Namespaces {
		pub, priv, err := sessions.NewKey()
		if err != nil {
			return held, err
		}
		sess := &accessv1alpha1.AccessSession{ObjectMeta: metav1.ObjectMeta{Namespace: ns, GenerateName: role + "-",
			Labels:      map[string]string{LabelRequest: request},
			Annotations: map[string]string{sessions.AnnotationUser: who.Status.UserInfo.Username, sessions.AnnotationGroups: sessions.JoinGroups(who.Status.UserInfo.Groups)}},
			Spec: accessv1alpha1.AccessSessionSpec{Role: role, Duration: metav1.Duration{Duration: d}, Reason: reason, Exemption: exemption, PublicKey: pub}}
		if err := me.Create(ctx, sess); err != nil {
			return held, fmt.Errorf("the hub refused the session in %s: %w", ns, err)
		}
		deadline := time.Now().Add(wait)
		for sess.Status.Phase == "" {
			if time.Now().After(deadline) {
				return held, fmt.Errorf("session %s/%s was not answered within %s", ns, sess.Name, wait)
			}
			time.Sleep(500 * time.Millisecond)
			if err := s.Client.Get(ctx, client.ObjectKeyFromObject(sess), sess); err != nil {
				return held, err
			}
		}
		o := Session{Namespace: ns, Role: role, Name: sess.Name, Phase: sess.Status.Phase, Message: sess.Status.Message, hub: target.hub, public: pub, private: priv}
		switch sess.Status.Phase {
		case accessv1alpha1.SessionOpen:
			if o.token, err = sessions.Open(pub, priv, sess.Status.SealedToken); err != nil {
				return held, err
			}
			o.ExpiresAt = sess.Status.ExpiresAt.Time
		case accessv1alpha1.SessionPending:
		default:
			// The others in this assumption are withdrawn with it.
			_ = s.End(ctx, user, groups, project)
			return held, fmt.Errorf("%s", sess.Status.Message)
		}
		s.keep(user, o)
		held = append(held, o)
	}
	return held, nil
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

// Open are the person's sessions in the project's namespaces, open or waiting for approval, and one over the whole hub, which
// counts wherever they are. Each is read again, since it may be answered, ended or deleted elsewhere: one that was waiting
// and is approved has its token opened; one no longer open or waiting is dropped.
func (s *Sessions) Open(ctx context.Context, user, project string) ([]Session, error) {
	nss, err := s.namespaces(ctx, project)
	if err != nil {
		return nil, err
	}
	if system := kvtenancy.PlatformTenant(); !contains(nss, system) {
		if o, ok := s.session(user, system); ok && o.hub {
			nss = append(nss, system)
		}
	}
	var out []Session
	for _, ns := range nss {
		o, ok := s.session(user, ns)
		if !ok {
			continue
		}
		var sess accessv1alpha1.AccessSession
		if err := s.Client.Get(ctx, client.ObjectKey{Namespace: ns, Name: o.Name}, &sess); client.IgnoreNotFound(err) != nil {
			return nil, err
		}
		was := o.Phase
		// One that is not found has no phase.
		o.Phase, o.Message = sess.Status.Phase, sess.Status.Message
		switch sess.Status.Phase {
		case accessv1alpha1.SessionPending:
		case accessv1alpha1.SessionOpen:
			if was == accessv1alpha1.SessionPending {
				if o.token, err = sessions.Open(o.public, o.private, sess.Status.SealedToken); err != nil {
					return nil, err
				}
				o.ExpiresAt = sess.Status.ExpiresAt.Time
				s.keep(user, o)
			}
		default:
			s.drop(user, o)
			continue
		}
		out = append(out, o)
	}
	return out, nil
}

// drop forgets o, and not a newer session in its place.
func (s *Sessions) drop(user string, o Session) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[user][o.Namespace].Name == o.Name {
		delete(s.open[user], o.Namespace)
	}
}

// Refused drops the person's session that holds token, which the hub no longer takes.
func (s *Sessions) Refused(user, token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for ns, o := range s.open[user] {
		if o.token != "" && o.token == token {
			delete(s.open[user], ns)
		}
	}
}

func (s *Sessions) session(user, ns string) (Session, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	o, ok := s.open[user][ns]
	if ok && o.Phase == accessv1alpha1.SessionOpen && time.Now().After(o.ExpiresAt) {
		delete(s.open[user], ns)
		return Session{}, false
	}
	return o, ok
}

// Token is the token of the person's open session in the namespace. One over the whole hub is not the namespace's: what
// they may do there stays their own.
func (s *Sessions) Token(user, ns string) (string, bool) {
	o, ok := s.session(user, ns)
	return o.token, ok && o.token != "" && !o.hub
}

// HubToken is the token of the person's open session over the whole hub.
func (s *Sessions) HubToken(user string) (string, bool) {
	o, ok := s.session(user, kvtenancy.PlatformTenant())
	return o.token, ok && o.token != "" && o.hub
}

// End ends the person's sessions in the project, or withdraws those waiting: the hub revokes a token within
// seconds, and keeps the session as the record its limits count.
func (s *Sessions) End(ctx context.Context, user string, groups []string, project string) error {
	held, err := s.Open(ctx, user, project)
	if err != nil {
		return err
	}
	me, err := s.as(user, groups)
	if err != nil {
		return err
	}
	who := &authenticationv1.SelfSubjectReview{}
	if err := me.Create(ctx, who); err != nil {
		return fmt.Errorf("asking the API server who you are: %w", err)
	}
	for _, o := range held {
		var sess accessv1alpha1.AccessSession
		if err := me.Get(ctx, client.ObjectKey{Namespace: o.Namespace, Name: o.Name}, &sess); err == nil {
			patch := client.MergeFrom(sess.DeepCopy())
			if sess.Annotations == nil {
				sess.Annotations = map[string]string{}
			}
			sess.Annotations[accessv1alpha1.AnnotationEnd] = who.Status.UserInfo.Username
			if err := me.Patch(ctx, &sess, patch); err != nil {
				return err
			}
		} else if client.IgnoreNotFound(err) != nil {
			return err
		}
		s.drop(user, o)
	}
	return nil
}

// Requests are the assumptions waiting for the person's answer: sessions waiting in any project that they may
// approve (or, for an exemption, exempt), by the same check the minter makes. Their own are never among them.
func (s *Sessions) Requests(ctx context.Context, user string, groups []string) ([]Request, error) {
	var list accessv1alpha1.AccessSessionList
	if err := s.Client.List(ctx, &list); err != nil {
		return nil, err
	}
	h, _, err := s.project(ctx, "")
	if err != nil {
		return nil, err
	}
	project := map[string]string{}
	for i := range h.projects {
		project[kvtenancy.ProjectNamespace(&h.projects[i])] = h.projectName(&h.projects[i])
	}
	me, err := s.as(user, groups)
	if err != nil {
		return nil, err
	}
	who := &authenticationv1.SelfSubjectReview{}
	if err := me.Create(ctx, who); err != nil {
		return nil, fmt.Errorf("asking the API server who you are: %w", err)
	}
	byID := map[string]*Request{}
	var ids []string
	for _, sess := range list.Items {
		requester := sess.Annotations[sessions.AnnotationUser]
		if sess.Status.Phase != accessv1alpha1.SessionPending || requester == who.Status.UserInfo.Username {
			continue
		}
		verb := access.VerbApprove
		if sess.Spec.Exemption {
			verb = access.VerbExempt
		}
		review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
			Namespace: sess.Namespace, Verb: verb, Group: "access.oam.dev", Resource: "roles", Name: sess.Spec.Role}}}
		if err := me.Create(ctx, review); err != nil {
			return nil, err
		}
		if !review.Status.Allowed {
			continue
		}
		id := sess.Labels[LabelRequest]
		if id == "" {
			id = sess.Namespace + "." + sess.Name
		}
		r := byID[id]
		if r == nil {
			r = &Request{ID: id, Project: project[sess.Namespace], User: requester, Role: sess.Spec.Role,
				Reason: sess.Spec.Reason, Exemption: sess.Spec.Exemption, Message: sess.Status.Message, Asked: sess.CreationTimestamp.Time}
			if r.Project == "" {
				r.Project = sess.Namespace
			}
			byID[id] = r
			ids = append(ids, id)
		}
		r.sessions = append(r.sessions, client.ObjectKeyFromObject(&sess))
	}
	out := make([]Request, 0, len(ids))
	for _, id := range ids {
		out = append(out, *byID[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Asked.Before(out[j].Asked) })
	return out, nil
}

// Decide answers a request, as the person, for each of its sessions they may answer.
func (s *Sessions) Decide(ctx context.Context, user string, groups []string, id string, d accessv1alpha1.Decision) error {
	requests, err := s.Requests(ctx, user, groups)
	if err != nil {
		return err
	}
	me, err := s.as(user, groups)
	if err != nil {
		return err
	}
	who := &authenticationv1.SelfSubjectReview{}
	if err := me.Create(ctx, who); err != nil {
		return fmt.Errorf("asking the API server who you are: %w", err)
	}
	for _, r := range requests {
		if r.ID != id {
			continue
		}
		for _, key := range r.sessions {
			a := &accessv1alpha1.AccessApproval{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, GenerateName: key.Name + "-",
				Annotations: map[string]string{sessions.AnnotationUser: who.Status.UserInfo.Username, sessions.AnnotationGroups: sessions.JoinGroups(who.Status.UserInfo.Groups)}},
				Spec: accessv1alpha1.AccessApprovalSpec{Session: key.Name, Decision: d}}
			if err := me.Create(ctx, a); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("there is no request %s waiting for you", id)
}
