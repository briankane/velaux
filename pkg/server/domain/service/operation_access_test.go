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
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/yaml"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const accessApp = "operation-access-db-operator"

var (
	patchSecrets = v2alpha1.OperationAccess{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get", "patch"}}
	createJobs   = v2alpha1.OperationAccess{APIGroups: []string{"batch"}, Resources: []string{"jobs"}, Verbs: []string{"create"}}
	readPods     = v2alpha1.OperationAccess{APIGroups: []string{""}, Resources: []string{"pods"}, Verbs: []string{"get"}}
)

type rules = []v2alpha1.OperationAccess

// accessHub offers rotate in prod and dev, which runs as vela-system/db-operator. grainne may edit vela-system.
func accessHub(t *testing.T, objs ...client.Object) *runHub {
	h := runnableHub(t, append(objs, deployedPayments("shop"), deployedPayments("shop-dev"))...)
	h.editors = map[string]bool{"grainne": true, utils.UXAdminGroup: true}
	for _, ns := range []string{"shop", "shop-dev"} {
		h.templates[ns] = []views.OperationTemplate{accountTemplate(t, "rotate", "vela-system", "db-operator", patchSecrets, createJobs)}
	}
	return h
}

func accountTemplate(t *testing.T, name, home, account string, requires ...v2alpha1.OperationAccess) views.OperationTemplate {
	out := offeredTemplate(t, name, v2alpha1.OperationAttach{Scope: "Application"})
	out.Name, out.Spec.Home = home+"."+name, home
	out.Spec.RunAs = rawOf(t, v2alpha1.OperationRunAs{Mode: v2alpha1.OperationRunAsPlatform, ServiceAccountName: account, Requires: requires})
	return out
}

// granting is the Application as VelaUX makes it, changed by change.
func granting(t *testing.T, namespaces []string, has rules, change func(*v1beta1.Application)) *v1beta1.Application {
	app := &v1beta1.Application{
		ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: accessApp, UID: "one", Generation: 3, Labels: map[string]string{operationAccessLabel: "true"}},
		Spec: v1beta1.ApplicationSpec{Components: []common.ApplicationComponent{{Name: "account", Type: operationPermissions,
			Properties: rawOf(t, map[string]interface{}{"serviceAccountName": "db-operator", "namespaces": namespaces, "rules": has, "templateAuthors": []string{"kept"}})}}},
		Status: common.AppStatus{Phase: common.ApplicationRunning, ObservedGeneration: 3},
	}
	if change != nil {
		change(app)
	}
	return app
}

func labelsOf(app string) map[string]string {
	return map[string]string{"app.oam.dev/name": app, "app.oam.dev/namespace": "vela-system"}
}

func (h *runHub) grantedBy(t *testing.T) (*v1beta1.Application, *permissions) {
	app := &v1beta1.Application{}
	require.NoError(t, h.cli.Get(context.Background(), types.NamespacedName{Namespace: "vela-system", Name: accessApp}, app))
	p, err := permissionsOf(app)
	require.NoError(t, err)
	return app, p
}

func (h *runHub) accessIn(t *testing.T, who, env string) *apisv1.OperationAccess {
	t.Helper()
	got, err := h.svc.DetailOperationAccess(signedInAs(who, "shop"), paymentsApp, env, "vela-system.rotate", "")
	require.NoError(t, err)
	return got
}

func TestSomebodyWhoMayGrantsAccess(t *testing.T) {
	h := accessHub(t)
	ctx := signedInAs("grainne", "shop")
	seen := h.accessIn(t, "grainne", "prod")
	assert.True(t, seen.MayGrant, seen.Why)
	assert.Equal(t, []string{"grainne (dry run)"}, h.grants, "asked of KubeVela as the person, and nothing made")
	assert.Equal(t, "vela-system/db-operator", seen.Account)
	assert.Equal(t, "shop", seen.Namespace)
	assert.Equal(t, rules{patchSecrets, createJobs}, seen.Rules, "all the template requires")
	assert.Empty(t, seen.AlsoIn)
	assert.Empty(t, seen.State)

	got, err := h.svc.GrantOperationAccess(ctx, paymentsApp, "prod", "vela-system.rotate", "", seen.Revision)
	require.NoError(t, err)
	assert.Equal(t, apisv1.OperationAccessApplying, got.State, "KubeVela has yet to take it up")
	assert.Contains(t, h.grants, "grainne")
	app, p := h.grantedBy(t)
	assert.Equal(t, &permissions{ServiceAccountName: "db-operator", Namespaces: []string{"shop"}, Rules: rules{patchSecrets, createJobs}}, p)
	assert.Equal(t, "true", app.Labels[operationAccessLabel])
	assert.Empty(t, foreignApplication(app, "db-operator"), "it knows its own again")

	in := h.accessIn(t, "grainne", "dev")
	assert.Equal(t, []string{"shop"}, in.AlsoIn)
	assert.Empty(t, in.Added)
	_, err = h.svc.GrantOperationAccess(ctx, paymentsApp, "dev", "vela-system.rotate", "", in.Revision)
	require.NoError(t, err)
	_, p = h.grantedBy(t)
	assert.Equal(t, []string{"shop", "shop-dev"}, p.Namespaces, "a second namespace joins the same Application")
}

func TestAPlatformAdminGrantsAsAnAdmin(t *testing.T) {
	h := accessHub(t)
	ctx := utils.WithUserInProject(signedInAs("niamh", "shop"), "niamh", "shop", []string{model.RoleAdmin})
	seen, err := h.svc.DetailOperationAccess(ctx, paymentsApp, "prod", "vela-system.rotate", "")
	require.NoError(t, err)
	assert.True(t, seen.MayGrant, seen.Why)
}

// What a project may do in vela-system is not what one of its members may.
func TestAProjectsAccessGrantsNothing(t *testing.T) {
	h := accessHub(t)
	h.editors = map[string]bool{utils.KubeVelaProjectGroupPrefix + "shop": true}
	got := h.accessIn(t, "niamh", "prod")
	assert.False(t, got.MayGrant)
	assert.Equal(t, "You may not change Applications in vela-system", got.Why)
}

func TestNobodyGrantsOverWhatTheyMayNotSee(t *testing.T) {
	h := accessHub(t)
	h.blind = true
	got := h.accessIn(t, "grainne", "prod")
	assert.False(t, got.MayGrant)
	assert.Contains(t, got.Why, "You may not see all that is there already")
	_, err := h.svc.GrantOperationAccess(signedInAs("grainne", "shop"), paymentsApp, "prod", "vela-system.rotate", "", got.Revision)
	assert.Error(t, err)
	assert.NotContains(t, h.grants, "grainne")
}

func TestADeveloperIsGivenTheYAMLAlone(t *testing.T) {
	h := accessHub(t, granting(t, []string{"bank"}, rules{readPods}, nil))
	got := h.accessIn(t, "niamh", "prod")
	assert.False(t, got.MayGrant)
	assert.Equal(t, "You may not change Applications in vela-system", got.Why)
	assert.NotContains(t, got.YAML, "bank", "nor told of what they may not see")
	assert.Empty(t, got.AlsoIn)
	assert.Contains(t, got.YAML, "kubectl create, not apply")
	app := &v1beta1.Application{}
	require.NoError(t, yaml.Unmarshal([]byte(got.YAML), app))
	p, err := permissionsOf(app)
	require.NoError(t, err)
	assert.Equal(t, &permissions{ServiceAccountName: "db-operator", Namespaces: []string{"shop"}, Rules: rules{patchSecrets, createJobs}}, p)

	_, err = h.svc.GrantOperationAccess(signedInAs("niamh", "shop"), paymentsApp, "prod", "vela-system.rotate", "", got.Revision)
	assert.Equal(t, bcode.ErrOperationAccessRefused.SetMessage(got.Why), err)
	assert.NotContains(t, h.grants, "niamh", "it never gets as far as a write")
	_, p = h.grantedBy(t)
	assert.Equal(t, []string{"bank"}, p.Namespaces)
}

func TestVelaUXNeverGrantsWithItsOwnAccess(t *testing.T) {
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=false"))
	t.Cleanup(func() { _ = features.APIServerMutableFeatureGate.Set("EnableImpersonation=true") })
	h := accessHub(t, granting(t, []string{"bank"}, rules{readPods}, nil))
	h.editors = nil
	got := h.accessIn(t, "niamh", "prod")
	assert.False(t, got.MayGrant)
	assert.Contains(t, got.Why, "doesn't act as you")
	assert.NotContains(t, got.YAML, "bank")
	assert.Empty(t, h.grants)
	_, err := h.svc.GrantOperationAccess(signedInAs("niamh", "shop"), paymentsApp, "prod", "vela-system.rotate", "", got.Revision)
	assert.Error(t, err)
	assert.Empty(t, h.grants)
}

func TestRulesThatAreThereStay(t *testing.T) {
	h := accessHub(t, granting(t, []string{"bank"}, rules{readPods, patchSecrets}, nil))
	seen := h.accessIn(t, "grainne", "prod")
	assert.Equal(t, rules{readPods, patchSecrets, createJobs}, seen.Rules, "the namespace gets those there already too")
	assert.Equal(t, rules{createJobs}, seen.Added)
	assert.Equal(t, []string{"bank"}, seen.AlsoIn)
	assert.Contains(t, seen.YAML, "at generation 3")
	_, err := h.svc.GrantOperationAccess(signedInAs("grainne", "shop"), paymentsApp, "prod", "vela-system.rotate", "", seen.Revision)
	require.NoError(t, err)
	app, p := h.grantedBy(t)
	assert.Equal(t, []string{"bank", "shop"}, p.Namespaces)
	assert.Equal(t, rules{readPods, patchSecrets, createJobs}, p.Rules)
	properties := map[string]interface{}{}
	require.NoError(t, json.Unmarshal(app.Spec.Components[0].Properties.Raw, &properties))
	assert.Equal(t, []interface{}{"kept"}, properties["templateAuthors"])
}

func TestCovered(t *testing.T) {
	any := v2alpha1.OperationAccess{APIGroups: []string{"*"}, Resources: []string{"*"}, Verbs: []string{"*"}}
	named := patchSecrets
	named.ResourceNames = []string{"db"}
	for name, tc := range map[string]struct {
		r    v2alpha1.OperationAccess
		by   rules
		want bool
	}{
		"nothing":                  {patchSecrets, nil, false},
		"the same":                 {patchSecrets, rules{patchSecrets}, true},
		"everything":               {patchSecrets, rules{any}, true},
		"a verb each":              {patchSecrets, rules{{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get"}}, {APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"patch"}}}, true},
		"one verb short":           {patchSecrets, rules{{APIGroups: []string{""}, Resources: []string{"secrets"}, Verbs: []string{"get"}}}, false},
		"another group":            {createJobs, rules{{APIGroups: []string{""}, Resources: []string{"jobs"}, Verbs: []string{"create"}}}, false},
		"some objects by all":      {named, rules{patchSecrets}, true},
		"all objects by some":      {patchSecrets, rules{named}, false},
		"everything by some of it": {any, rules{patchSecrets}, false},
	} {
		assert.Equal(t, tc.want, covered(tc.r, tc.by), name)
	}
}

func TestWhatVelaUXDidNotMakeIsLeftAlone(t *testing.T) {
	account := func(labels map[string]string) client.Object {
		return &corev1.ServiceAccount{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "db-operator", Labels: labels}}
	}
	labelled := func(k, v string) client.Object {
		return granting(t, []string{"bank"}, nil, func(a *v1beta1.Application) { a.Labels[k] = v })
	}
	for name, tc := range map[string]struct {
		obj       client.Object
		why       string
		noAccount bool
	}{
		"an account":               {obj: account(nil), why: "ServiceAccount vela-system/db-operator is there already"},
		"another Application's":    {obj: account(labelsOf("something")), why: "ServiceAccount vela-system/db-operator is there already"},
		"a Role":                   {obj: &rbacv1.Role{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "operation-db-operator"}}, why: "Role shop/operation-db-operator is there already", noAccount: true},
		"a RoleBinding":            {obj: &rbacv1.RoleBinding{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "operation-db-operator"}}, why: "RoleBinding shop/operation-db-operator is there already", noAccount: true},
		"an unmarked Application":  {obj: labelled(operationAccessLabel, ""), why: "VelaUX didn't make it", noAccount: true},
		"one of Argo CD's":         {obj: labelled("argocd.argoproj.io/instance", "platform"), why: "managed by Argo CD", noAccount: true},
		"one of Flux's":            {obj: labelled("kustomize.toolkit.fluxcd.io/name", "platform"), why: "managed by Flux", noAccount: true},
		"one of another tool's":    {obj: labelled("app.kubernetes.io/instance", "platform"), why: "managed by another tool", noAccount: true},
		"one annotated by Argo CD": {obj: granting(t, nil, nil, func(a *v1beta1.Application) { a.Annotations = map[string]string{"argocd.argoproj.io/tracking-id": "x"} }), why: "managed by Argo CD", noAccount: true},
		"one with more in it": {obj: granting(t, nil, nil, func(a *v1beta1.Application) {
			a.Spec.Components = append(a.Spec.Components, common.ApplicationComponent{Name: "x", Type: "webservice"})
		}), why: "changed by hand", noAccount: true},
		"one for another account": {obj: granting(t, nil, nil, func(a *v1beta1.Application) {
			a.Spec.Components[0].Properties = &runtime.RawExtension{Raw: []byte(`{"serviceAccountName":"other"}`)}
		}), why: "changed by hand", noAccount: true},
	} {
		t.Run(name, func(t *testing.T) {
			h := accessHub(t, tc.obj)
			got := h.accessIn(t, "grainne", "prod")
			assert.False(t, got.MayGrant)
			assert.Contains(t, got.Why, tc.why)
			assert.NotContains(t, got.YAML, "kind: Application", "KubeVela would refuse it")
			assert.Contains(t, got.YAML, "name: operation-db-operator-access")
			assert.Equal(t, tc.noAccount, strings.Contains(got.YAML, "kind: ServiceAccount\nmetadata"), got.YAML)
			_, err := h.svc.GrantOperationAccess(signedInAs("grainne", "shop"), paymentsApp, "prod", "vela-system.rotate", "", got.Revision)
			assert.Error(t, err)
			assert.Empty(t, h.grants)
			now := tc.obj.DeepCopyObject().(client.Object)
			require.NoError(t, h.cli.Get(context.Background(), client.ObjectKeyFromObject(tc.obj), now))
			assert.Equal(t, "999", now.GetResourceVersion(), "untouched")
		})
	}
	t.Run("but its own", func(t *testing.T) {
		h := accessHub(t, account(labelsOf(accessApp)), granting(t, []string{"bank"}, nil, nil))
		assert.True(t, h.accessIn(t, "grainne", "prod").MayGrant)
	})
}

func TestAGrantIsOfWhatThePersonSaw(t *testing.T) {
	ctx := signedInAs("grainne", "shop")
	grant := func(h *runHub, revision string) error {
		_, err := h.svc.GrantOperationAccess(ctx, paymentsApp, "prod", "vela-system.rotate", "", revision)
		return err
	}
	update := func(h *runHub, change func(*v1beta1.Application)) {
		app, _ := h.grantedBy(t)
		change(app)
		require.NoError(t, h.cli.Update(context.Background(), app))
	}
	t.Run("not of more the template has come to need", func(t *testing.T) {
		h := accessHub(t)
		seen := h.accessIn(t, "grainne", "prod")
		h.templates["shop"][0] = accountTemplate(t, "rotate", "vela-system", "db-operator", patchSecrets, createJobs, readPods)
		assert.ErrorIs(t, grant(h, seen.Revision), bcode.ErrOperationAccessChanged)
		assert.NotContains(t, h.grants, "grainne")
	})
	t.Run("nor of an Application changed since", func(t *testing.T) {
		h := accessHub(t, granting(t, []string{"bank"}, rules{readPods}, nil))
		seen := h.accessIn(t, "grainne", "prod")
		h.before = func() {
			h.before = nil
			update(h, func(a *v1beta1.Application) { *a = *withRules(t, a, "till", readPods) })
		}
		assert.ErrorIs(t, grant(h, seen.Revision), bcode.ErrOperationAccessChanged)
		_, p := h.grantedBy(t)
		assert.Equal(t, []string{"till"}, p.Namespaces, "the other change stands")
	})
	t.Run("but a status written meanwhile doesn't stop it", func(t *testing.T) {
		h := accessHub(t, granting(t, []string{"bank"}, rules{readPods}, nil))
		seen := h.accessIn(t, "grainne", "prod")
		h.before = func() {
			h.before = nil
			update(h, func(a *v1beta1.Application) { a.Status.Phase = common.ApplicationRendering })
		}
		require.NoError(t, grant(h, seen.Revision))
		_, p := h.grantedBy(t)
		assert.Equal(t, []string{"bank", "shop"}, p.Namespaces)
	})
}

func withRules(t *testing.T, app *v1beta1.Application, namespace string, has ...v2alpha1.OperationAccess) *v1beta1.Application {
	out := granting(t, []string{namespace}, has, nil)
	out.ResourceVersion = app.ResourceVersion
	out.Generation = app.Generation + 1
	return out
}

func TestTemplatesThatAreNotForVelaUXToSetUp(t *testing.T) {
	h := accessHub(t)
	own := accountTemplate(t, "tidy", "shop", "tidier", readPods)
	project := offeredTemplate(t, "plain", v2alpha1.OperationAttach{Scope: "Application"})
	project.Spec.RunAs = rawOf(t, v2alpha1.OperationRunAs{Mode: v2alpha1.OperationRunAsPlatform, Requires: rules{readPods}})
	h.templates["shop"] = append(h.templates["shop"], own, project)
	ctx := signedInAs("grainne", "shop")

	got, err := h.svc.DetailOperationAccess(ctx, paymentsApp, "prod", "shop.tidy", "")
	require.NoError(t, err)
	assert.False(t, got.MayGrant)
	assert.Contains(t, got.Why, "The account is in shop")
	assert.Contains(t, got.YAML, "namespace: shop")
	assert.NotContains(t, got.YAML, "vela-system")
	assert.Empty(t, h.grants)

	_, err = h.svc.DetailOperationAccess(ctx, paymentsApp, "prod", "vela-system.plain", "")
	assert.ErrorIs(t, err, bcode.ErrOperationNoAccount)
	for id, account := range map[string]string{"vela-system.plain": "", "vela-system.rotate": "vela-system/db-operator", "shop.tidy": "shop/tidier"} {
		d, err := h.svc.DetailOperationTemplate(ctx, paymentsApp, "prod", id, "")
		require.NoError(t, err)
		assert.Equal(t, account, d.Account, id)
	}
}

func TestKubeVelaHasTheLastWordOnAGrant(t *testing.T) {
	h := accessHub(t)
	h.denies = "operation-permissions may not be used here"
	got := h.accessIn(t, "grainne", "prod")
	assert.False(t, got.MayGrant)
	assert.Equal(t, h.denies, got.Why)
}

func TestHowFarAGrantHasGot(t *testing.T) {
	for name, tc := range map[string]struct {
		change  func(*v1beta1.Application)
		state   apisv1.OperationAccessState
		message string
	}{
		"given":        {func(*v1beta1.Application) {}, apisv1.OperationAccessReady, ""},
		"not taken up": {func(a *v1beta1.Application) { a.Generation = 4 }, apisv1.OperationAccessApplying, ""},
		"on its way":   {func(a *v1beta1.Application) { a.Status.Phase = common.ApplicationRunningWorkflow }, apisv1.OperationAccessApplying, ""},
		"it went wrong": {func(a *v1beta1.Application) {
			a.Status.Phase, a.Status.Workflow = common.ApplicationWorkflowFailed, &common.WorkflowStatus{Message: "no such namespace"}
		}, apisv1.OperationAccessFailed, "no such namespace"},
		"not for this namespace": {func(a *v1beta1.Application) { *a = *withRules(t, a, "bank", patchSecrets, createJobs) }, "", ""},
	} {
		h := accessHub(t, granting(t, []string{"shop"}, rules{patchSecrets, createJobs}, tc.change))
		got := h.accessIn(t, "grainne", "prod")
		assert.Equal(t, tc.state, got.State, name)
		assert.Equal(t, tc.message, got.Message, name)
	}
}

func TestAccessApplicationName(t *testing.T) {
	assert.Equal(t, accessApp, accessApplicationName("db-operator"))
	long := strings.Repeat("a", 60)
	assert.Len(t, accessApplicationName(long), maxApplicationName)
	assert.NotEqual(t, accessApplicationName(long+"b"), accessApplicationName(long+"c"))
}
