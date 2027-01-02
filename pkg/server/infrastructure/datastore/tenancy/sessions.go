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
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"sync"
	"time"

	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/google/uuid"

	authenticationv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	corev1 "k8s.io/api/core/v1"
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
	Name string `json:"name"`
	// Project is where it may be assumed, as VelaUX knows it, or HubRoles for one over the whole hub.
	Project       string        `json:"project,omitempty"`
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
	Namespace string `json:"namespace"`
	// Project is the project it was asked for in, as VelaUX knows it, or HubRoles for one over the whole hub.
	Project   string                      `json:"project,omitempty"`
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
	// ExpiresAt is when an open one ends.
	ExpiresAt time.Time `json:"expiresAt,omitempty"`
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

	// As is a client acting as a person; it defaults to one impersonating them.
	As func(user string, groups []string) (client.Client, error)

	mu   sync.Mutex
	open map[string]map[string]Session
}

// HubRoles stands for a project where the roles over the whole hub are asked for, such as clusters-full.
const HubRoles = "_hub"

// EveryProject stands for a project where all the person may assume, and all they hold, is asked for.
const EveryProject = "_all"

// overHub reports whether ar is a role over the whole hub, rather than over the namespace it is in.
func overHub(ar *accessv1alpha1.AccessRole) bool {
	return ar.Namespace == kvtenancy.PlatformTenant() && ar.Spec.Role == "" && ar.Spec.GrantScope != accessv1alpha1.GrantScopeNamespace
}

func (s *Sessions) as(user string, groups []string) (client.Client, error) {
	if s.As != nil {
		return s.As(user, groups)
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
	switch project {
	case HubRoles:
		return []string{kvtenancy.PlatformTenant()}, nil
	case EveryProject:
		return nil, nil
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

// places are the projects the person may ask of, by namespace: the one named, or every one in the Tenant ctx
// is scoped to.
func (s *Sessions) places(ctx context.Context, project string) (map[string]string, error) {
	if project == HubRoles {
		return map[string]string{kvtenancy.PlatformTenant(): HubRoles}, nil
	}
	h, _, err := s.project(ctx, project)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for i := range h.projects {
		p := &h.projects[i]
		if name := h.projectName(p); name == project || (project == EveryProject && h.inScope(ctx, p)) {
			out[kvtenancy.ProjectNamespace(p)] = name
		}
	}
	return out, nil
}

// Assumable are the roles the person may assume in the project, by the same check the minter makes. Of every project's,
// only those that name the person or a group of theirs are asked about: a hub may have thousands.
func (s *Sessions) Assumable(ctx context.Context, user string, groups []string, project string) ([]AssumableRole, error) {
	places, err := s.places(ctx, project)
	if err != nil {
		return nil, err
	}
	me, err := s.as(user, groups)
	if err != nil {
		return nil, err
	}
	var ars accessv1alpha1.AccessRoleList
	var in []client.ListOption
	if project != EveryProject {
		if len(places) == 0 {
			return []AssumableRole{}, nil
		}
		for ns := range places {
			in = append(in, client.InNamespace(ns))
		}
	}
	if err := s.Client.List(ctx, &ars, in...); err != nil {
		return nil, err
	}
	known := append([]string{"system:authenticated"}, groups...)
	out := []AssumableRole{}
	for i := range ars.Items {
		ar := &ars.Items[i]
		where, ok := places[ar.Namespace]
		switch {
		case project == EveryProject && overHub(ar):
			where = HubRoles
		case !ok, project == HubRoles && !overHub(ar), project == EveryProject && !holds(ar.Spec.AssumableBy, user, known):
			continue
		}
		review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
			Namespace: ar.Namespace, Verb: access.VerbAssume, Group: "access.oam.dev", Resource: "roles", Name: ar.Name}}}
		if err := me.Create(ctx, review); err != nil {
			return nil, err
		}
		if !review.Status.Allowed {
			continue
		}
		out = append(out, AssumableRole{Name: ar.Name, Project: where, Role: ar.Spec.Role, Namespaces: []string{ar.Namespace}, MaxDuration: ar.Spec.MaxDuration.Duration,
			RequireReason: ar.Spec.RequireReason, RequireApproval: ar.Spec.RequireApproval != nil, Limited: len(ar.Spec.Limits) > 0, hub: overHub(ar)})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Project != out[j].Project {
			return out[i].Project < out[j].Project
		}
		return out[i].Name < out[j].Name
	})
	return out, nil
}

// Assume asks for a session of the role in each of the project's namespaces the person may assume it in, as them,
// and keeps what the hub answers: open ones with their tokens, ones waiting for approval with their keys. exemption
// asks to pass the role's limits.
func (s *Sessions) Assume(ctx context.Context, user string, groups []string, project, role string, d time.Duration, reason string, exemption bool) ([]Session, error) {
	if project == EveryProject {
		return nil, fmt.Errorf("name the project to assume %s in", role)
	}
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
	in := map[string]string{}
	if len(nss) > 0 {
		in[nss[0]] = project
	}
	if project == EveryProject {
		h, _, err := s.project(ctx, "")
		if err != nil {
			return nil, err
		}
		for i := range h.projects {
			in[kvtenancy.ProjectNamespace(&h.projects[i])] = h.projectName(&h.projects[i])
		}
		nss = s.held(user)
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
		o.Project = in[ns]
		if o.hub {
			o.Project = HubRoles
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

// held are the namespaces the person has a session in, open or waiting.
func (s *Sessions) held(user string) []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.open[user]))
	for ns := range s.open[user] {
		out = append(out, ns)
	}
	sort.Strings(out)
	return out
}

// Borrowed are the projects, in the Tenant ctx is scoped to, that the person has a session open in, and the role they
// hold there.
func (s *Sessions) Borrowed(ctx context.Context, user string) (map[string]string, error) {
	if len(s.held(user)) == 0 {
		return nil, nil
	}
	open, err := s.Open(ctx, user, EveryProject)
	if err != nil {
		return nil, err
	}
	places, err := s.places(ctx, EveryProject)
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, o := range open {
		if in, ok := places[o.Namespace]; ok && o.Phase == accessv1alpha1.SessionOpen && !o.hub {
			out[in] = o.Role
		}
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

// End ends the person's sessions in the project, or withdraws those waiting, leaving one over the whole hub: the
// hub revokes a token within seconds, and keeps the session as the record its limits count.
func (s *Sessions) End(ctx context.Context, user string, groups []string, project string) error {
	held, err := s.Open(ctx, user, project)
	if err != nil {
		return err
	}
	me, err := s.answerer(ctx, user, groups)
	if err != nil {
		return err
	}
	for _, o := range held {
		if o.hub && project != HubRoles && project != EveryProject {
			continue
		}
		if err := me.end(ctx, client.ObjectKey{Namespace: o.Namespace, Name: o.Name}); err != nil {
			return err
		}
		s.drop(user, o)
	}
	return nil
}

// answerer is somebody who answers for the sessions of others, and what the hub says they may do.
type answerer struct {
	client.Client
	name   string
	groups []string
	asked  map[authorizationv1.ResourceAttributes]bool
}

func (s *Sessions) answerer(ctx context.Context, user string, groups []string) (*answerer, error) {
	me, err := s.as(user, groups)
	if err != nil {
		return nil, err
	}
	who := &authenticationv1.SelfSubjectReview{}
	if err := me.Create(ctx, who); err != nil {
		return nil, fmt.Errorf("asking the API server who you are: %w", err)
	}
	return &answerer{Client: me, name: who.Status.UserInfo.Username, groups: who.Status.UserInfo.Groups, asked: map[authorizationv1.ResourceAttributes]bool{}}, nil
}

func (a *answerer) may(ctx context.Context, what authorizationv1.ResourceAttributes) (bool, error) {
	if ok, known := a.asked[what]; known {
		return ok, nil
	}
	review := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &what}}
	if err := a.Create(ctx, review); err != nil {
		return false, err
	}
	a.asked[what] = review.Status.Allowed
	return review.Status.Allowed, nil
}

// mayAnswer is whether they hold verb on the role of sess.
func (a *answerer) mayAnswer(ctx context.Context, sess *accessv1alpha1.AccessSession, verb string) (bool, error) {
	return a.may(ctx, authorizationv1.ResourceAttributes{Namespace: sess.Namespace, Verb: verb, Group: "access.oam.dev", Resource: "roles", Name: sess.Spec.Role})
}

// others are the sessions in phase that are somebody else's and that the person may answer for, as the person is shown
// them: those of one assumption are one request.
func (s *Sessions) others(ctx context.Context, me *answerer, phase accessv1alpha1.SessionPhase, may func(*accessv1alpha1.AccessSession) (bool, error)) ([]Request, error) {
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
	byID := map[string]*Request{}
	var ids []string
	for i := range list.Items {
		sess := &list.Items[i]
		if sess.Status.Phase != phase || sess.Annotations[sessions.AnnotationUser] == me.name {
			continue
		}
		ok, err := may(sess)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		next := Request{Project: project[sess.Namespace], User: sess.Annotations[sessions.AnnotationUser], Role: sess.Spec.Role,
			Reason: sess.Spec.Reason, Exemption: sess.Spec.Exemption, Message: sess.Status.Message, Asked: sess.CreationTimestamp.Time}
		if next.Project == "" {
			next.Project = sess.Namespace
		}
		next.ID = requestID(sess, next)
		r := byID[next.ID]
		if r == nil {
			r = &next
			byID[next.ID] = r
			ids = append(ids, next.ID)
		}
		if at := sess.Status.ExpiresAt; at != nil && at.After(r.ExpiresAt) {
			r.ExpiresAt = at.Time
		}
		r.sessions = append(r.sessions, client.ObjectKeyFromObject(sess))
	}
	out := make([]Request, 0, len(ids))
	for _, id := range ids {
		out = append(out, *byID[id])
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Asked.Before(out[j].Asked) })
	return out, nil
}

// requestID is the same for the sessions of one assumption. Their label is the requester's to write, so it joins only
// those that read the same: an answer is for no more than what was shown.
func requestID(sess *accessv1alpha1.AccessSession, r Request) string {
	tie := sess.Labels[LabelRequest]
	if tie == "" {
		tie = sess.Namespace + "/" + sess.Name
	}
	sum := sha256.Sum256([]byte(fmt.Sprintf("%q %q %q %q %q %t", tie, r.Project, r.User, r.Role, r.Reason, r.Exemption)))
	return hex.EncodeToString(sum[:16])
}

// Requests are the assumptions waiting for the person's answer: sessions waiting in any project that they may
// approve (or, for an exemption, exempt), by the same check the minter makes. Their own are never among them.
func (s *Sessions) Requests(ctx context.Context, user string, groups []string) ([]Request, error) {
	me, err := s.answerer(ctx, user, groups)
	if err != nil {
		return nil, err
	}
	return s.requests(ctx, me)
}

func (s *Sessions) requests(ctx context.Context, me *answerer) ([]Request, error) {
	return s.others(ctx, me, accessv1alpha1.SessionPending, func(sess *accessv1alpha1.AccessSession) (bool, error) {
		if sess.Spec.Exemption {
			return me.mayAnswer(ctx, sess, access.VerbExempt)
		}
		return me.mayAnswer(ctx, sess, access.VerbApprove)
	})
}

// Ending are the open sessions of others that the person may end, by the check the hub makes: they may approve the role,
// or administer the Tenant it is in, or the hub where it is in none.
func (s *Sessions) Ending(ctx context.Context, user string, groups []string) ([]Request, error) {
	me, err := s.answerer(ctx, user, groups)
	if err != nil {
		return nil, err
	}
	return s.ending(ctx, me)
}

func (s *Sessions) ending(ctx context.Context, me *answerer) ([]Request, error) {
	return s.others(ctx, me, accessv1alpha1.SessionOpen, func(sess *accessv1alpha1.AccessSession) (bool, error) {
		if at := sess.Status.ExpiresAt; at == nil || !at.After(time.Now()) || sess.Annotations[accessv1alpha1.AnnotationEnd] != "" {
			return false, nil
		}
		ok, err := me.may(ctx, authorizationv1.ResourceAttributes{Namespace: sess.Namespace, Verb: "patch", Group: "access.oam.dev", Resource: "accesssessions"})
		if err != nil || !ok {
			return false, err
		}
		if ok, err := me.mayAnswer(ctx, sess, access.VerbApprove); err != nil || ok {
			return ok, err
		}
		if sess.Spec.Exemption {
			if ok, err := me.mayAnswer(ctx, sess, access.VerbExempt); err != nil || ok {
				return ok, err
			}
		}
		ns := &corev1.Namespace{}
		if err := s.Client.Get(ctx, client.ObjectKey{Name: sess.Namespace}, ns); err != nil {
			return false, client.IgnoreNotFound(err)
		}
		return me.may(ctx, authorizationv1.ResourceAttributes{Verb: "update", Group: "core.oam.dev", Resource: "tenants", Name: ns.Labels[kvtenancy.LabelTenant]})
	})
}

// EndFor ends a session of somebody else's that Ending lists, in the person's name, and says whose it was.
func (s *Sessions) EndFor(ctx context.Context, user string, groups []string, id string) (string, error) {
	me, err := s.answerer(ctx, user, groups)
	if err != nil {
		return "", err
	}
	open, err := s.ending(ctx, me)
	if err != nil {
		return "", err
	}
	for _, r := range open {
		if r.ID != id {
			continue
		}
		for _, key := range r.sessions {
			if err := me.end(ctx, key); err != nil {
				return "", err
			}
		}
		return r.User, nil
	}
	return "", fmt.Errorf("there is no open session %s for you to end", id)
}

// end marks a session ended in the person's name; one that is gone has ended.
func (a *answerer) end(ctx context.Context, key client.ObjectKey) error {
	var sess accessv1alpha1.AccessSession
	if err := a.Get(ctx, key, &sess); err != nil {
		return client.IgnoreNotFound(err)
	}
	patch := client.MergeFrom(sess.DeepCopy())
	metav1.SetMetaDataAnnotation(&sess.ObjectMeta, accessv1alpha1.AnnotationEnd, a.name)
	return a.Patch(ctx, &sess, patch)
}

// Decide answers a request, as the person, for each of its sessions they may answer.
func (s *Sessions) Decide(ctx context.Context, user string, groups []string, id string, d accessv1alpha1.Decision) error {
	me, err := s.answerer(ctx, user, groups)
	if err != nil {
		return err
	}
	requests, err := s.requests(ctx, me)
	if err != nil {
		return err
	}
	for _, r := range requests {
		if r.ID != id {
			continue
		}
		for _, key := range r.sessions {
			a := &accessv1alpha1.AccessApproval{ObjectMeta: metav1.ObjectMeta{Namespace: key.Namespace, GenerateName: key.Name + "-",
				Annotations: map[string]string{sessions.AnnotationUser: me.name, sessions.AnnotationGroups: sessions.JoinGroups(me.groups)}},
				Spec: accessv1alpha1.AccessApprovalSpec{Session: key.Name, Decision: d}}
			if err := me.Create(ctx, a); err != nil {
				return err
			}
		}
		return nil
	}
	return fmt.Errorf("there is no request %s waiting for you", id)
}
