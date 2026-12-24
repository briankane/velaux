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
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/oam"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const (
	// operationAccessLabel marks an Application VelaUX made to give an OperationTemplate's account its access.
	operationAccessLabel = "velaux.oam.dev/operation-access"
	// operationPermissions is KubeVela's component for an account and what it may do in each namespace.
	operationPermissions = "operation-permissions"
	// maxApplicationName is the longest name that still fits the labels KubeVela writes it to.
	maxApplicationName = 63
)

// DetailOperationAccess is what gives a template's own account the access it needs in one of app's environments. Whether the
// person may grant it is settled by a dry run of the grant as them.
func (o *operationServiceImpl) DetailOperationAccess(ctx context.Context, app *model.Application, envName, id, component string) (*apisv1.OperationAccess, error) {
	return o.access(ctx, app, envName, id, component, func(context.Context, *accessGrant, *apisv1.OperationAccess) error { return nil })
}

// GrantOperationAccess gives the account that access as the person, if it is still what revision stands for.
func (o *operationServiceImpl) GrantOperationAccess(ctx context.Context, app *model.Application, envName, id, component, revision string) (*apisv1.OperationAccess, error) {
	if _, err := o.access(ctx, app, envName, id, component, func(ctx context.Context, grant *accessGrant, told *apisv1.OperationAccess) error {
		if !told.MayGrant {
			return bcode.ErrOperationAccessRefused.SetMessage(told.Why)
		}
		if told.Revision != revision {
			return bcode.ErrOperationAccessChanged
		}
		return grant.write(ctx, o.KubeClient)
	}); err != nil {
		return nil, err
	}
	return o.DetailOperationAccess(ctx, app, envName, id, component)
}

// access works out the access and does something with it, as the person. KubeVela writes the Application's status at any time,
// so both are done again where one of those writes came between.
func (o *operationServiceImpl) access(ctx context.Context, app *model.Application, envName, id, component string,
	do func(context.Context, *accessGrant, *apisv1.OperationAccess) error) (told *apisv1.OperationAccess, err error) {
	err = retry.RetryOnConflict(retry.DefaultRetry, func() error {
		found, err := o.runnable(ctx, app, envName, id, component)
		if err != nil {
			return err
		}
		account, requires, err := accountOf(found.view)
		if err != nil {
			return err
		}
		if account.Name == "" || len(requires) == 0 {
			return bcode.ErrOperationNoAccount
		}
		as := asThemselves(ctx)
		grant, err := o.accessGrant(as, account, found.env.Namespace, requires)
		if err != nil {
			return err
		}
		if told, err = grant.told(); err != nil {
			return err
		}
		return do(as, grant, told)
	})
	switch {
	case err == nil:
		return told, nil
	case apierrors.IsAlreadyExists(err), apierrors.IsConflict(err), apierrors.IsNotFound(err):
		return nil, bcode.ErrOperationAccessChanged
	case isRefusal(err):
		return nil, bcode.ErrOperationAccessRefused.SetMessage(refusalOf(err))
	}
	return nil, err
}

// accountOf is the ServiceAccount a template names, with what its steps need, or nothing where it names none.
func accountOf(view *views.OperationTemplate) (types.NamespacedName, []v2alpha1.OperationAccess, error) {
	if view.Spec.RunAs == nil {
		return types.NamespacedName{}, nil, nil
	}
	runAs := &v2alpha1.OperationRunAs{}
	if err := json.Unmarshal(view.Spec.RunAs.Raw, runAs); err != nil {
		return types.NamespacedName{}, nil, err
	}
	if runAs.ServiceAccountName == "" {
		return types.NamespacedName{}, nil, nil
	}
	return types.NamespacedName{Namespace: view.Spec.Home, Name: runAs.ServiceAccountName}, runAs.Requires, nil
}

// asThemselves is ctx acting as the person and not as their project, which says nothing of what they may do in vela-system.
// Where Tenants grant people access under their own groups, a project's calls are made as themselves already.
func asThemselves(ctx context.Context) context.Context {
	if _, ok := utils.OwnGroupsFrom(ctx); ok {
		return ctx
	}
	name, _ := utils.UsernameFrom(ctx)
	roles, _ := utils.UserRoleFrom(ctx)
	return utils.WithUserInProject(ctx, name, "", roles)
}

// actsAsPerson is whether calls made with ctx are the person's, and not VelaUX's own.
func actsAsPerson(ctx context.Context) bool {
	name, ok := utils.UsernameFrom(ctx)
	return ok && name != "" && features.APIServerFeatureGate.Enabled(features.APIServerEnableImpersonation)
}

// accessGrant is the change that gives an account its access in a namespace, as the person who asked can see it.
type accessGrant struct {
	account   types.NamespacedName
	namespace string
	requires  []v2alpha1.OperationAccess
	// was is the Application as it stands, or nil where there is none or the person can't see it, and app what it becomes.
	was, app *v1beta1.Application
	// rules, added and alsoIn are as an OperationAccess has them, and given is whether was gives all of it already.
	rules, added []v2alpha1.OperationAccess
	alsoIn       []string
	given        bool
	// foreign is what VelaUX didn't make and so leaves alone, unseen whether the person may not see what is there, and why
	// the reason they can't grant it.
	foreign, unseen bool
	why             string
	// noAccount is whether the ServiceAccount is known not to be there.
	noAccount bool
}

func accessApplicationName(account string) string {
	name := "operation-access-" + account
	if len(name) <= maxApplicationName {
		return name
	}
	sum := fmt.Sprintf("-%x", sha256.Sum256([]byte(name)))[:9]
	return strings.TrimRight(name[:maxApplicationName-len(sum)], "-.") + sum
}

func (o *operationServiceImpl) accessGrant(ctx context.Context, account types.NamespacedName, namespace string, requires []v2alpha1.OperationAccess) (*accessGrant, error) {
	g := &accessGrant{account: account, namespace: namespace, requires: requires, rules: requires, added: requires}
	g.app = &v1beta1.Application{
		TypeMeta: metav1.TypeMeta{APIVersion: v1beta1.SchemeGroupVersion.String(), Kind: v1beta1.ApplicationKind},
		ObjectMeta: metav1.ObjectMeta{Namespace: account.Namespace, Name: accessApplicationName(account.Name),
			// VelaUX doesn't list what comes from within the system as one of its applications.
			Labels: map[string]string{operationAccessLabel: "true", velatypes.LabelSourceOfTruth: velatypes.FromInner}},
	}
	if err := g.compose(map[string]interface{}{"serviceAccountName": account.Name}, nil, nil); err != nil {
		return nil, err
	}
	if !actsAsPerson(ctx) {
		g.unseen, g.why = true, "VelaUX doesn't act as you on this hub, so a hub admin has to do this"
		return g, nil
	}
	if err := o.seeAccess(ctx, g); err != nil {
		if !apierrors.IsForbidden(err) {
			return nil, err
		}
		g.unseen = true
	}
	switch {
	case g.foreign:
		return g, nil
	case account.Namespace != velatypes.DefaultKubeVelaNS:
		g.why = fmt.Sprintf("The account is in %s. VelaUX only sets up those in %s", account.Namespace, velatypes.DefaultKubeVelaNS)
		return g, nil
	}
	err := g.write(ctx, o.KubeClient, client.DryRunAll)
	switch {
	case err == nil && g.unseen:
		g.why = "You may not see all that is there already, so a hub admin has to do this"
	case err == nil:
	case isRefusal(err) && strings.Contains(err.Error(), "denied the request: "):
		g.why = refusalOf(err)
	case apierrors.IsForbidden(err):
		g.why = fmt.Sprintf("You may not change Applications in %s", account.Namespace)
	case apierrors.IsAlreadyExists(err) && g.unseen:
		g.why = "You may not see all that is there already, so a hub admin has to do this"
	case isRefusal(err):
		g.why = refusalOf(err)
	default:
		return nil, err
	}
	return g, nil
}

// seeAccess works out what is there already, which it says nothing of where the person may not see it.
func (o *operationServiceImpl) seeAccess(ctx context.Context, g *accessGrant) error {
	was := &v1beta1.Application{}
	err := o.KubeClient.Get(ctx, client.ObjectKeyFromObject(g.app), was)
	if client.IgnoreNotFound(err) != nil {
		return err
	}
	if err == nil {
		if why := foreignApplication(was, g.account.Name); why != "" {
			g.leave(fmt.Sprintf("The Application %s/%s %s", was.Namespace, was.Name, why))
		} else if err := g.extend(was); err != nil {
			return err
		}
	}
	role := "operation-" + g.account.Name
	for _, one := range []struct {
		kind, namespace, name string
		obj                   client.Object
	}{
		{"ServiceAccount", g.account.Namespace, g.account.Name, &corev1.ServiceAccount{}},
		{"Role", g.namespace, role, &rbacv1.Role{}},
		{"RoleBinding", g.namespace, role, &rbacv1.RoleBinding{}},
	} {
		err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: one.namespace, Name: one.name}, one.obj)
		if apierrors.IsNotFound(err) {
			g.noAccount = g.noAccount || one.kind == "ServiceAccount"
			continue
		}
		if err != nil {
			return err
		}
		if !ownedBy(one.obj, g.app) {
			g.leave(fmt.Sprintf("The %s %s/%s is there already, and VelaUX didn't make it", one.kind, one.namespace, one.name))
		}
	}
	return nil
}

func (g *accessGrant) leave(why string) {
	g.foreign = true
	if g.why == "" {
		g.why = why
	}
}

// foreignApplication is why app isn't VelaUX's to change, or empty where it is.
func foreignApplication(app *v1beta1.Application, account string) string {
	labels, annotations := app.Labels, app.Annotations
	for _, by := range []struct{ mark, tool string }{
		{labels["kustomize.toolkit.fluxcd.io/name"], "Flux"},
		{labels["helm.toolkit.fluxcd.io/name"], "Flux"},
		{labels["argocd.argoproj.io/instance"], "Argo CD"},
		{annotations["argocd.argoproj.io/tracking-id"], "Argo CD"},
		{annotations["meta.helm.sh/release-name"], "Helm"},
		{labels["app.kubernetes.io/instance"], "another tool"},
		{labels["app.kubernetes.io/managed-by"], "another tool"},
		{labels[oam.LabelAppName], "another Application"},
	} {
		if by.mark != "" {
			return fmt.Sprintf("is managed by %s, so change it there", by.tool)
		}
	}
	switch {
	case len(app.OwnerReferences) > 0:
		return "belongs to something else"
	case labels[operationAccessLabel] != "true":
		return "is there already, and VelaUX didn't make it"
	case !app.DeletionTimestamp.IsZero():
		return "is being deleted"
	}
	if len(app.Spec.Components) == 1 && app.Spec.Components[0].Type == operationPermissions && len(app.Spec.Policies) == 0 && app.Spec.Workflow == nil {
		if p, err := permissionsOf(app); err == nil && p.ServiceAccountName == account {
			return ""
		}
	}
	return "has been changed by hand"
}

// permissions are what the component says that a grant changes.
type permissions struct {
	ServiceAccountName string                     `json:"serviceAccountName"`
	Namespaces         []string                   `json:"namespaces"`
	Rules              []v2alpha1.OperationAccess `json:"rules"`
}

func permissionsOf(app *v1beta1.Application) (*permissions, error) {
	p := &permissions{}
	if raw := app.Spec.Components[0].Properties; raw != nil {
		if err := json.Unmarshal(raw.Raw, p); err != nil {
			return nil, err
		}
	}
	if p.ServiceAccountName == "" {
		p.ServiceAccountName = app.Spec.Components[0].Name
	}
	return p, nil
}

// extend has the grant change was rather than make an Application.
func (g *accessGrant) extend(was *v1beta1.Application) error {
	has, err := permissionsOf(was)
	if err != nil {
		return err
	}
	properties := map[string]interface{}{}
	if raw := was.Spec.Components[0].Properties; raw != nil {
		if err := json.Unmarshal(raw.Raw, &properties); err != nil {
			return err
		}
	}
	g.was, g.app = was, was.DeepCopy()
	return g.compose(properties, has.Namespaces, has.Rules)
}

// compose sets the Application's one component to properties, with the namespace and what is needed there added to those it
// has.
func (g *accessGrant) compose(properties map[string]interface{}, namespaces []string, rules []v2alpha1.OperationAccess) error {
	g.added = nil
	for _, r := range g.requires {
		if !covered(r, rules) {
			g.added = append(g.added, r)
		}
	}
	g.rules = append(slices.Clone(rules), g.added...)
	g.alsoIn = slices.DeleteFunc(slices.Clone(namespaces), func(ns string) bool { return ns == g.namespace })
	g.given = len(g.added) == 0 && slices.Contains(namespaces, g.namespace)
	if !slices.Contains(namespaces, g.namespace) {
		namespaces = append(slices.Clone(namespaces), g.namespace)
	}
	properties["namespaces"], properties["rules"] = namespaces, g.rules
	raw, err := json.Marshal(properties)
	if err != nil {
		return err
	}
	if len(g.app.Spec.Components) == 0 {
		g.app.Spec.Components = []common.ApplicationComponent{{Name: "account", Type: operationPermissions}}
	}
	g.app.Spec.Components[0].Properties = &runtime.RawExtension{Raw: raw}
	return nil
}

// covered is whether rules already allow all that r does.
func covered(r v2alpha1.OperationAccess, rules []v2alpha1.OperationAccess) bool {
	has := func(of []string, one string) bool { return slices.Contains(of, one) || slices.Contains(of, "*") }
	names := r.ResourceNames
	if len(names) == 0 {
		names = []string{""}
	}
	for _, group := range r.APIGroups {
		for _, resource := range r.Resources {
			for _, verb := range r.Verbs {
				for _, name := range names {
					if !slices.ContainsFunc(rules, func(a v2alpha1.OperationAccess) bool {
						return has(a.APIGroups, group) && has(a.Resources, resource) && has(a.Verbs, verb) &&
							(len(a.ResourceNames) == 0 || (name != "" && slices.Contains(a.ResourceNames, name)))
					}) {
						return false
					}
				}
			}
		}
	}
	return true
}

// write makes the change, as whoever ctx acts as. One to an Application that has changed since it was read is refused.
func (g *accessGrant) write(ctx context.Context, cli client.Client, opts ...client.PatchOption) error {
	app := g.app.DeepCopy()
	if g.was != nil {
		return cli.Patch(ctx, app, client.MergeFromWithOptions(g.was, client.MergeFromWithOptimisticLock{}), opts...)
	}
	create := make([]client.CreateOption, 0, len(opts))
	for _, opt := range opts {
		o, ok := opt.(client.CreateOption)
		if !ok {
			return errors.New("not an option to create with")
		}
		create = append(create, o)
	}
	return cli.Create(ctx, app, create...)
}

// told is the grant as the person is shown it.
func (g *accessGrant) told() (*apisv1.OperationAccess, error) {
	out := &apisv1.OperationAccess{Account: g.account.String(), Namespace: g.namespace, Application: g.app.Namespace + "/" + g.app.Name,
		Rules: g.rules, Added: g.added, AlsoIn: g.alsoIn, MayGrant: g.why == "", Why: g.why}
	var err error
	if g.foreign {
		// The Application would be refused what somebody else made, so this adds to it and changes none of it.
		out.Application, out.Rules, out.Added, out.AlsoIn = "", g.requires, nil, nil
		out.YAML, err = g.bindingYAML()
	} else {
		out.YAML, err = g.applicationYAML()
		if g.was != nil && g.given {
			out.State, out.Message = accessState(g.was)
		}
	}
	if err != nil {
		return nil, err
	}
	uid := ""
	if g.was != nil {
		uid = string(g.was.UID)
	}
	out.Revision = fmt.Sprintf("%x", sha256.Sum256([]byte(uid+"\n"+out.YAML)))
	return out, nil
}

// accessState is how far KubeVela has got with app as it now is.
func accessState(app *v1beta1.Application) (apisv1.OperationAccessState, string) {
	if app.Status.ObservedGeneration != app.Generation {
		return apisv1.OperationAccessApplying, ""
	}
	switch app.Status.Phase { //nolint:exhaustive // any other is on its way to one of these
	case common.ApplicationRunning:
		return apisv1.OperationAccessReady, ""
	case common.ApplicationWorkflowFailed, common.ApplicationWorkflowTerminated:
		message := ""
		if w := app.Status.Workflow; w != nil {
			message = w.Message
			for _, s := range w.Steps {
				if s.Message != "" {
					message = s.Message
				}
			}
		}
		return apisv1.OperationAccessFailed, message
	}
	return apisv1.OperationAccessApplying, ""
}

// applicationYAML is the Application to hand to somebody who may write it. Applied over one that serves other namespaces, one
// made without seeing it would take their access away, so it says to create it.
func (g *accessGrant) applicationYAML() (string, error) {
	metadata := map[string]interface{}{"name": g.app.Name, "namespace": g.app.Namespace}
	if len(g.app.Labels) > 0 {
		metadata["labels"] = g.app.Labels
	}
	properties := map[string]interface{}{}
	if err := json.Unmarshal(g.app.Spec.Components[0].Properties.Raw, &properties); err != nil {
		return "", err
	}
	raw, err := yaml.Marshal(map[string]interface{}{
		"apiVersion": v1beta1.SchemeGroupVersion.String(), "kind": v1beta1.ApplicationKind, "metadata": metadata,
		"spec": map[string]interface{}{"components": []interface{}{
			map[string]interface{}{"name": g.app.Spec.Components[0].Name, "type": operationPermissions, "properties": properties}}},
	})
	if err != nil {
		return "", err
	}
	head := "# Use kubectl create, not apply: over one that is there already,\n" +
		"# apply would take access from the other namespaces it has.\n" +
		"# If there is one, add the namespace and any missing rules to it.\n"
	if g.was != nil {
		head = fmt.Sprintf("# This is the Application at generation %d with the change made.\n# If it has changed since, copy this again.\n", g.was.Generation)
	}
	return head + string(raw), nil
}

// bindingYAML gives the account what it needs in the namespace, beside whatever is there.
func (g *accessGrant) bindingYAML() (string, error) {
	name := "operation-" + g.account.Name + "-access"
	in := map[string]interface{}{"name": name, "namespace": g.namespace}
	docs := []interface{}{
		map[string]interface{}{"apiVersion": rbacv1.SchemeGroupVersion.String(), "kind": "Role", "metadata": in, "rules": g.requires},
		map[string]interface{}{"apiVersion": rbacv1.SchemeGroupVersion.String(), "kind": "RoleBinding", "metadata": in,
			"roleRef":  map[string]interface{}{"apiGroup": rbacv1.GroupName, "kind": "Role", "name": name},
			"subjects": []interface{}{map[string]interface{}{"kind": "ServiceAccount", "name": g.account.Name, "namespace": g.account.Namespace}}},
	}
	if g.noAccount {
		docs = append([]interface{}{map[string]interface{}{"apiVersion": "v1", "kind": "ServiceAccount",
			"metadata": map[string]interface{}{"name": g.account.Name, "namespace": g.account.Namespace}}}, docs...)
	}
	parts := make([]string, 0, len(docs))
	for _, d := range docs {
		raw, err := yaml.Marshal(d)
		if err != nil {
			return "", err
		}
		parts = append(parts, string(raw))
	}
	return strings.Join(parts, "---\n"), nil
}
