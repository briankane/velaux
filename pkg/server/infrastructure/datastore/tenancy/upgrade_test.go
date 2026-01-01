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
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

var onItSince = metav1.NewTime(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))

// heldAt has the Tenant called name wait at 1.9.0 of standard for reason, or for nothing where that is empty.
func heldAt(t *testing.T, ctx context.Context, s *Store, name, reason, message string) *v1alpha1.Tenant {
	t.Helper()
	o := s.tenantNow(t, ctx, name)
	o.UID = types.UID("uid-" + name)
	o.Status.Blueprint = &v1alpha1.BlueprintStatus{Name: "standard", Namespace: "vela-system", Revision: "standard-v1.9.0", From: "default", Since: &onItSince}
	if reason != "" {
		o.Status.Conditions = []metav1.Condition{{Type: kvtenancy.ConditionUpgradeHeld, Status: metav1.ConditionTrue, Reason: reason, Message: message, LastTransitionTime: metav1.Now()}}
	}
	require.NoError(t, s.Client.Update(ctx, o))
	return o
}

// upgradeOp is the Operation made at that upgrades o to version, from where change leaves it.
func upgradeOp(t *testing.T, ctx context.Context, s *Store, o *v1alpha1.Tenant, to string, at time.Time, change func(*v2alpha1.OperationUpgraded)) *v2alpha1.Operation {
	t.Helper()
	up := v2alpha1.OperationUpgraded{UID: o.UID, Namespace: o.Name, From: "1.9.0", To: to, Revision: "standard-v1.9.0",
		Tenant: &v2alpha1.OperationUpgradedTenant{Blueprint: "standard", BlueprintNamespace: "vela-system", Since: &onItSince, Path: []string{o.Name}}}
	if change != nil {
		change(&up)
	}
	op := oamoperation.NewUpgrade("back-up", o, tenantTarget(o.Name), up, nil)
	op.CreationTimestamp = metav1.NewTime(at)
	require.NoError(t, s.Client.Create(ctx, op))
	return op
}

func TestSettingsSayHowATenantsUpgradeStands(t *testing.T) {
	may := func(verbs ...string) map[string]bool {
		out := map[string]bool{}
		for _, v := range verbs {
			out[v] = true
		}
		return out
	}
	const op = "op"
	for name, tc := range map[string]struct {
		reason, message string
		may             map[string]bool
		asked           bool
		want            *TenantUpgrade
	}{
		"one that nothing holds":                        {},
		"one behind the Tenant above it":                {reason: kvtenancy.RemovalWaitingForOthers, message: "waits for Tenant x", want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalWaiting, Reason: "waits for Tenant x"}}},
		"one whose Operation can't be":                  {reason: kvtenancy.RemovalOperationRefused, message: "two templates", may: may("get"), want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalWaiting, Reason: "two templates"}}},
		"one whose Operation is not over":               {reason: kvtenancy.RemovalWaitingForOperation, may: may("get", "update", "patch"), want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalRunning, Operation: op}, CanOpen: true}},
		"one that failed":                               {reason: kvtenancy.RemovalOperationFailed, want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalFailed, Operation: op}}},
		"one that failed, to who may change the Tenant": {reason: kvtenancy.RemovalOperationFailed, may: may("update", "patch"), want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalFailed, Operation: op}, CanRestart: true}},
		"one that failed, to who may only patch it":     {reason: kvtenancy.RemovalOperationFailed, may: may("patch"), want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalFailed, Operation: op}}},
		"one that failed, to who may only update it":    {reason: kvtenancy.RemovalOperationFailed, may: may("update"), want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalFailed, Operation: op}}},
		"one KubeVela could not restart":                {reason: kvtenancy.RemovalRestartRefused, may: may("update", "patch"), want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalFailed, Operation: op}, RestartRefused: true}},
		"one somebody has just asked to restart":        {reason: kvtenancy.RemovalOperationFailed, asked: true, may: may("update", "patch"), want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalRunning, Operation: op}}},
		"one asked again after it was refused":          {reason: kvtenancy.RemovalRestartRefused, asked: true, want: &TenantUpgrade{Upgrade: Upgrade{State: RemovalRunning, Operation: op}}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, s := planned(t)
			require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "standard"}}))
			s.Allowed = func(verb, resource, name string) bool {
				return tc.may[verb] && (resource == "tenants" && name == "shop" || resource == "operations" && verb == "get")
			}
			shop := heldAt(t, ctx, s, "shop", tc.reason, tc.message)
			if tc.asked {
				shop.Annotations = map[string]string{kvtenancy.AnnotationRestartUpgrade: "cat"}
				require.NoError(t, s.Client.Update(ctx, shop))
			}
			begun := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
			made := upgradeOp(t, ctx, s, shop, "1.10.0", begun, nil)
			check := func(got *TenantUpgrade) {
				t.Helper()
				if tc.want == nil {
					require.Nil(t, got)
					return
				}
				require.NotNil(t, got)
				want := *tc.want
				want.From, want.To, want.Started = "1.9.0", "1.10.0", got.Started
				require.False(t, got.Started.IsZero())
				if want.Operation != "" {
					want.Operation = made.Name
					require.True(t, got.Started.Equal(begun))
				}
				require.Equal(t, want, *got)
			}
			own, err := s.TenantSettings(ctx, "cat", nil, true, "shop")
			require.NoError(t, err)
			check(own.Upgrade)
			above, err := s.TenantSettings(ctx, "cat", nil, true, "retail")
			require.NoError(t, err)
			require.Nil(t, above.Upgrade)
			check(above.Children[0].Upgrade)

			b, err := s.Blueprints(ctx, true)
			require.NoError(t, err)
			if got := followedBy(b, "shop").Upgrade; got != nil {
				require.False(t, got.CanOpen || got.CanRestart, "it is not said there")
				got.CanOpen, got.CanRestart = tc.want.CanOpen, tc.want.CanRestart
				check(got)
			} else {
				check(nil)
			}
			require.Nil(t, followedBy(b, "retail").Upgrade)
		})
	}
}

func TestTheOperationATenantsUpgradeWaitsFor(t *testing.T) {
	ctx, s := planned(t)
	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "standard"}}))
	shop := heldAt(t, ctx, s, "shop", kvtenancy.RemovalWaitingForOperation, "")
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	waits := func() string {
		t.Helper()
		op, err := TenantUpgradeOperation(ctx, s.Client, s.tenantNow(t, ctx, "shop"))
		require.NoError(t, err)
		if op == nil {
			return ""
		}
		return op.Name
	}
	later := metav1.NewTime(onItSince.Add(time.Hour))
	upgradeOp(t, ctx, s, shop, "1.10.0", at.Add(time.Hour), func(up *v2alpha1.OperationUpgraded) { up.Tenant.Since = &later })
	upgradeOp(t, ctx, s, shop, "1.10.0", at.Add(time.Hour), func(up *v2alpha1.OperationUpgraded) { up.Tenant.Blueprint = "pci" })
	upgradeOp(t, ctx, s, shop, "1.10.0", at.Add(time.Hour), func(up *v2alpha1.OperationUpgraded) { up.Tenant.BlueprintNamespace = "other" })
	upgradeOp(t, ctx, s, shop, "1.10.0", at.Add(time.Hour), func(up *v2alpha1.OperationUpgraded) { up.Revision = "standard-v1.8.0" })
	blog := s.tenantNow(t, ctx, "blog")
	blog.UID = "uid-blog"
	upgradeOp(t, ctx, s, blog, "1.10.0", at.Add(time.Hour), nil)
	require.Empty(t, waits(), "none of these takes it from where it is")

	first := upgradeOp(t, ctx, s, shop, "1.9.5", at, nil)
	require.Equal(t, first.Name, waits())
	second := upgradeOp(t, ctx, s, shop, "1.10.0", at.Add(time.Minute), nil)
	require.Equal(t, second.Name, waits(), "the version it moves to has changed since")

	own, err := s.TenantSettings(ctx, "cat", nil, true, "shop")
	require.NoError(t, err)
	require.Equal(t, "1.10.0", own.Upgrade.To)

	now := s.tenantNow(t, ctx, "shop")
	now.Finalizers = []string{"test/held"}
	require.NoError(t, s.Client.Update(ctx, now))
	require.NoError(t, s.Client.Delete(ctx, now))
	require.Empty(t, waits(), "one that is being removed is not upgraded")
	own, err = s.TenantSettings(ctx, "cat", nil, true, "shop")
	require.NoError(t, err)
	require.Nil(t, own.Upgrade)
}

func TestOfTwoUpgradesMadeInOneSecondTheOneThatIsNotOverCounts(t *testing.T) {
	ctx, s := planned(t)
	shop := heldAt(t, ctx, s, "shop", kvtenancy.RemovalWaitingForOperation, "")
	at := time.Date(2026, 12, 30, 10, 0, 0, 0, time.UTC)
	ops := []*v2alpha1.Operation{upgradeOp(t, ctx, s, shop, "1.9.5", at, nil), upgradeOp(t, ctx, s, shop, "1.10.0", at, nil)}
	for i, over := range ops {
		over.Status.Phase = v2alpha1.OperationPhaseCancelled
		require.NoError(t, s.Client.Update(ctx, over))
		other := ops[1-i]
		other.Status.Phase = v2alpha1.OperationPhaseRunning
		require.NoError(t, s.Client.Update(ctx, other))
		got, err := TenantUpgradeOperation(ctx, s.Client, shop)
		require.NoError(t, err)
		require.Equal(t, other.Name, got.Name)
	}
}

func TestAnUpgradeWhoseOperationWentStillSaysWhereItGoes(t *testing.T) {
	ctx, s := planned(t)
	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: &Ref{Name: "standard"}}))
	heldAt(t, ctx, s, "shop", kvtenancy.RemovalOperationFailed, "")
	own, err := s.TenantSettings(ctx, "cat", nil, true, "shop")
	require.NoError(t, err)
	require.Equal(t, []string{"1.9.0", "1.10.0", ""}, []string{own.Upgrade.From, own.Upgrade.To, own.Upgrade.Operation})
	require.False(t, own.Upgrade.CanRestart || own.Upgrade.CanOpen)

	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{Was: &Ref{Name: "standard"}}))
	own, err = s.TenantSettings(ctx, "cat", nil, true, "shop")
	require.NoError(t, err)
	require.Empty(t, own.Upgrade.To, "it follows nothing")
}

func TestTheBlueprintFormSaysWhatRunsBeforeTheTenantMoves(t *testing.T) {
	ctx, s := planned(t)
	step := func(kind, alias string) wfTypesv1alpha1.WorkflowStep {
		return wfTypesv1alpha1.WorkflowStep{WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: kind, Type: kind, Meta: &wfTypesv1alpha1.WorkflowStepMeta{Alias: alias}}}
	}
	template := func(name string) *v2alpha1.OperationTemplate {
		tmpl := &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}}
		tmpl.Spec.Attach = v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeTenant, Hook: &v2alpha1.OperationHook{Upgrade: &v2alpha1.OperationUpgrade{Blueprint: "standard"}}}
		tmpl.Spec.Workflow.Steps = []wfTypesv1alpha1.WorkflowStep{step("x", "Back Up"), step(oamoperation.UpgradeStepType, "Move the Tenant")}
		return tmpl
	}
	hook := func(tenant string, ref *Ref) *UpgradeHook {
		t.Helper()
		_, hook, err := s.BlueprintForm(ctx, true, tenant, ref)
		require.NoError(t, err)
		return hook
	}
	standard := &Ref{Name: "standard"}
	heldAt(t, ctx, s, "shop", "", "")
	require.Nil(t, hook("shop", standard), "nothing runs first")
	require.NoError(t, s.Client.Create(ctx, template("back-up")))
	want := &UpgradeHook{Template: "back-up", Step: "Move the Tenant", From: "1.9.0", To: "1.10.0"}
	require.Equal(t, want, hook("shop", standard))
	require.Nil(t, hook("shop", &Ref{Name: "standard", Version: "1.9.0"}), "it is there")
	require.Nil(t, hook("shop", &Ref{Name: "pci"}), "another blueprint is no upgrade")
	require.Nil(t, hook("shop", nil), "it would follow nothing")
	require.Nil(t, hook("blog", standard), "it is on none yet")
	require.NoError(t, s.SetDefaultBlueprint(ctx, "u", nil, true, DefaultChange{To: standard}))
	require.Equal(t, want, hook("shop", nil), "by the default")

	require.NoError(t, s.Client.Create(ctx, template("another")))
	require.Nil(t, hook("shop", standard), "two for one upgrade is the platform's to put right, and stops nobody opening the form")
}
