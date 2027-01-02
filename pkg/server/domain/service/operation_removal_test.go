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
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	authnv1 "k8s.io/api/authentication/v1"
	authorizationv1 "k8s.io/api/authorization/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apiserver/pkg/endpoints/request"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const (
	hubAdmins   = "platform-team"
	hubReaders  = "auditors"
	tenantLeads = "acme-leads"
	uxAdmin     = "kubevela:ux:admin"
)

// asAcme is acme being deleted, and the Operation that removes it as phase and steps have it.
func asAcme(phase v2alpha1.OperationPhase, steps ...workflowv1alpha1.WorkflowStepStatus) (*v1alpha1.Tenant, *v2alpha1.Operation) {
	acme := &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "acme", UID: "uid-1", Annotations: map[string]string{kvtenancy.AnnotationAlias: "Acme"},
		Finalizers: []string{"test/held"}, DeletionTimestamp: &metav1.Time{Time: metav1.Now().Time}}}
	op := oamoperation.NewRemoval("offboard-tenant", v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant, Name: "acme"}, v2alpha1.OperationRemoved{UID: "uid-1"})
	op.Status = v2alpha1.OperationStatus{Phase: phase, Template: &v2alpha1.OperationTemplateSnapshot{Name: "offboard-tenant", Namespace: "vela-system"}}
	w := v2alpha1.OperationWorkflowStatus{Cluster: "local"}
	for _, s := range steps {
		w.Steps = append(w.Steps, v2alpha1.OperationWorkflowStepStatus{WorkflowStepStatus: s})
		op.Status.Template.Spec.Workflow.Steps = append(op.Status.Template.Spec.Workflow.Steps,
			wfTypesv1alpha1.WorkflowStep{WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: s.Name, Type: s.Type}})
	}
	op.Status.Workflows = []v2alpha1.OperationWorkflowStatus{w}
	return acme, op
}

func stepIs(name, kind string, phase workflowv1alpha1.WorkflowStepPhase) workflowv1alpha1.WorkflowStepStatus {
	return workflowv1alpha1.WorkflowStepStatus{StepStatus: workflowv1alpha1.StepStatus{Name: name, Type: kind, Phase: phase}}
}

// removalsHub is a hub with Tenants. Its RBAC lets the platform's people, and VelaUX's admins, do anything in vela-system,
// its auditors read what is there, and the Tenant's leads delete acme.
func removalsHub(t *testing.T, objs ...client.Object) *operationHub {
	t.Helper()
	h := operationsHub(t, personMay{denied: map[string]bool{"restart": true, "skip": true, "terminate": true}}, nil, objs...)
	groups := func(ctx context.Context) []string {
		u, _ := request.UserFrom(ctx)
		if u == nil {
			// It is VelaUX's own account, which may do what its admins may.
			return []string{uxAdmin}
		}
		return u.GetGroups()
	}
	reads := func(ctx context.Context) bool { return slices.Contains(groups(ctx), hubReaders) }
	reaches := func(ctx context.Context) error {
		if g := groups(ctx); !slices.Contains(g, hubAdmins) && !slices.Contains(g, uxAdmin) {
			return apierrors.NewForbidden(schema.GroupResource{Group: "core.oam.dev", Resource: "operations"}, "", nil)
		}
		return nil
	}
	h.svc.KubeClient = utils.NewAuthClient(h.reviews(interceptor.NewClient(h.cli, interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			if key.Namespace == "vela-system" && !reads(ctx) {
				if err := reaches(ctx); err != nil {
					return err
				}
			}
			return c.Get(ctx, key, obj, opts...)
		},
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if (&client.ListOptions{}).ApplyOptions(opts).Namespace == "vela-system" && !reads(ctx) {
				if err := reaches(ctx); err != nil {
					return err
				}
			}
			return c.List(ctx, list, opts...)
		},
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if r, ok := obj.(*authorizationv1.SelfSubjectAccessReview); ok {
				a := r.Spec.ResourceAttributes
				r.Status.Allowed = slices.Contains(groups(ctx), tenantLeads) && (a.Verb == "delete" || a.Verb == "update") && a.Resource == "tenants" && a.Name == "acme" ||
					reaches(ctx) == nil && a.Verb == "get" && a.Resource == "operations" && a.Namespace == "vela-system"
				return nil
			}
			if who, ok := obj.(*authnv1.SelfSubjectReview); ok {
				u, _ := request.UserFrom(ctx)
				require.NotNil(t, u, "it is asked as the person")
				who.Status.UserInfo.Username = u.GetName()
				return nil
			}
			return c.Create(ctx, obj, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if _, ok := obj.(*v1alpha1.Tenant); ok && (h.refuseTenant != "" || !slices.Contains(groups(ctx), tenantLeads)) {
				return apierrors.NewForbidden(schema.GroupResource{Group: "core.oam.dev", Resource: "tenants"}, obj.GetName(), errors.New(h.refuseTenant))
			}
			return c.Patch(ctx, obj, patch, opts...)
		},
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
			if err := reaches(ctx); err != nil {
				return err
			}
			return c.SubResource(sub).Patch(ctx, obj, patch, opts...)
		},
	})))
	store := &tenancy.Store{DataStore: h.svc.Store, Client: h.cli}
	for _, u := range []*model.User{{Name: "niamh", Groups: []string{hubAdmins}}, {Name: "oisin", Groups: []string{tenantLeads}}, {Name: "conor"}, {Name: "left", Groups: []string{hubAdmins}, Disabled: true},
		{Name: "maeve", UserRoles: []string{model.RoleAdmin}}, {Name: "una", Groups: []string{hubReaders}, UserRoles: []string{model.RoleAdmin}}, {Name: "retired", UserRoles: []string{model.RoleAdmin}, Disabled: true}} {
		require.NoError(t, store.Add(context.Background(), u))
	}
	h.svc.Store = store
	return h
}

func TestListRemovals(t *testing.T) {
	acme, op := asAcme(v2alpha1.OperationPhaseFailed)
	other := anOperation("vela-system", "upgrade", nil, v2alpha1.OperationPhaseRunning)
	list := func(h *operationHub, who string, opts apisv1.ListOperationOptions) []string {
		t.Helper()
		got, err := h.svc.ListOperations(signedInAs(who, ""), opts)
		require.NoError(t, err)
		require.Empty(t, got.Unreadable)
		for _, o := range got.Operations {
			assert.Empty(t, o.Env)
			assert.Nil(t, o.Status.Template, "a list leaves the template out")
		}
		return operationNames(got.Operations)
	}
	h := removalsHub(t, acme, op, other)
	assert.Equal(t, []string{op.Name}, list(h, "niamh", apisv1.ListOperationOptions{}), "and nothing else that vela-system holds")
	assert.Equal(t, []string{op.Name}, list(h, "niamh", apisv1.ListOperationOptions{Status: "Failed"}))
	assert.Empty(t, list(h, "niamh", apisv1.ListOperationOptions{Status: "Running"}))
	assert.Empty(t, list(h, "oisin", apisv1.ListOperationOptions{}), "who may not read them is not told of any")
	assert.Empty(t, list(h, "left", apisv1.ListOperationOptions{}))

	got, err := h.svc.ListOperations(WithKeyLimit(signedInAs("niamh", ""), nil, nil), apisv1.ListOperationOptions{})
	require.NoError(t, err)
	assert.Empty(t, got.Operations, "a key is for what its permission sets say, which is nothing of these")

	h.svc.Store = h.svc.Store.(*tenancy.Store).DataStore
	assert.Empty(t, list(h, "niamh", apisv1.ListOperationOptions{}), "a hub without Tenants removes none")
}

func TestARemovalIsInNoEnvironment(t *testing.T) {
	_, op := asAcme(v2alpha1.OperationPhaseFailed)
	h := operationsHub(t, personMay{}, []string{"platform"}, op)
	require.NoError(t, h.svc.Store.Add(context.Background(), &model.Env{Name: "system", Project: "platform", Namespace: "vela-system"}))
	got, err := h.svc.ListOperations(signedInAs("niamh", ""), apisv1.ListOperationOptions{Project: "platform"})
	require.NoError(t, err)
	assert.Empty(t, got.Operations)
	_, err = h.svc.DetailOperation(signedInAs("niamh", "platform"), "", "system", op.Name)
	require.ErrorIs(t, err, bcode.ErrOperationNotExist)
}

func TestDetailRemoval(t *testing.T) {
	const restart, skip = v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip
	failed, done := workflowv1alpha1.WorkflowStepPhaseFailed, workflowv1alpha1.WorkflowStepPhaseSucceeded
	acme, op := asAcme(v2alpha1.OperationPhaseFailed, stepIs("export", "x", failed), stepIs("remove", "remove-target", workflowv1alpha1.WorkflowStepPhaseSkipped))
	other := anOperation("vela-system", "upgrade", nil, v2alpha1.OperationPhaseRunning)
	h := removalsHub(t, acme, op, other)
	got, err := h.svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
	require.NoError(t, err)
	assert.Equal(t, []string{"", "", "Acme", "niamh"}, []string{got.Env, got.Project, got.TargetAlias, got.You})
	assert.ElementsMatch(t, []v2alpha1.OperationAction{restart, skip}, got.May, "the hub alone decides: VelaUX's roles say nothing of vela-system")

	for name, tc := range map[string]struct {
		who, op string
		want    error
	}{
		"who may not read it":      {"oisin", op.Name, bcode.ErrOperationNotExist},
		"one that is not there":    {"niamh", "gone", bcode.ErrOperationNotExist},
		"one that removes nothing": {"niamh", "upgrade", bcode.ErrOperationNotExist},
		"a disabled user":          {"left", op.Name, bcode.ErrUserDisabled},
	} {
		_, err := h.svc.DetailOperation(signedInAs(tc.who, ""), "", "", tc.op)
		require.ErrorIs(t, err, tc.want, name)
	}

	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=false"))
	_, err = h.svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true"))
	require.ErrorIs(t, err, bcode.ErrOperationNotExist, "the hub could not tell who asks")

	t.Run("another Tenant that took the name lends it no alias, and one that went is not skipped", func(t *testing.T) {
		acme, op := asAcme(v2alpha1.OperationPhaseFailed, stepIs("remove", "remove-target", done), stepIs("tell", "x", failed))
		acme.UID = "uid-2"
		h := removalsHub(t, acme, op)
		got, err := h.svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
		require.NoError(t, err)
		assert.Empty(t, got.TargetAlias)
		assert.Equal(t, []v2alpha1.OperationAction{restart}, got.May)
	})
}

func TestSkipARemoval(t *testing.T) {
	acme, op := asAcme(v2alpha1.OperationPhaseFailed)
	h := removalsHub(t, acme, op)
	_, err := h.svc.ActOnOperation(signedInAs("oisin", ""), "", "", op.Name, v2alpha1.OperationRequest{Action: v2alpha1.OperationActionSkip})
	require.ErrorIs(t, err, bcode.ErrOperationNotExist)
	_, err = h.svc.ActOnOperation(signedInAs("niamh", ""), "", "", op.Name, v2alpha1.OperationRequest{Action: v2alpha1.OperationActionSkip})
	require.NoError(t, err)
	assert.Contains(t, h.asked, asked{by: "niamh", request: v2alpha1.OperationRequest{Action: v2alpha1.OperationActionSkip}})
}

// To be let run a migration is not to be let do without it.
func TestAMigrationIsSkippedByWhoMaySkip(t *testing.T) {
	op := anOperation("shop", "move", databaseOf("payments"), v2alpha1.OperationPhaseFailed)
	op.Spec.Migration = &v2alpha1.OperationMove{From: "a", To: "b"}
	may := func(refuse string, migrating bool) []v2alpha1.OperationAction {
		t.Helper()
		app := deployedPayments("shop")
		if migrating {
			app.Status.Services[0].Migration = &common.ComponentMigrationStatus{Operation: op.Name}
		}
		h := operationsHub(t, personMay{}, []string{"shop"}, op.DeepCopy(), app)
		h.refuseAction = map[v2alpha1.OperationAction]string{v2alpha1.OperationAction(refuse): "no"}
		got, err := h.svc.DetailOperation(signedInAs("niamh", "shop"), "", "prod", "move")
		require.NoError(t, err)
		return got.May
	}
	const restart, skip = v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip
	assert.ElementsMatch(t, []v2alpha1.OperationAction{restart, skip}, may("", true))
	assert.Equal(t, []v2alpha1.OperationAction{restart}, may("skip", true))
	assert.Equal(t, []v2alpha1.OperationAction{skip}, may("restart", true))
	assert.Equal(t, []v2alpha1.OperationAction{restart}, may("", false), "nothing waits for one its application dropped")
}

func TestRestartRemoval(t *testing.T) {
	target := v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant, Name: "acme"}
	restart := func(who, refuse string, target v2alpha1.OperationTarget) (string, []asked, error) {
		t.Helper()
		acme, op := asAcme(v2alpha1.OperationPhaseFailed, stepIs("export", "x", workflowv1alpha1.WorkflowStepPhaseFailed))
		h := removalsHub(t, acme, op)
		h.refuseTenant = refuse
		err := h.svc.RestartRemoval(signedInAs(who, ""), target)
		require.NoError(t, h.cli.Get(context.Background(), client.ObjectKeyFromObject(acme), acme))
		return acme.Annotations[kvtenancy.AnnotationRestartRemoval], h.asked, err
	}
	mark, asked, err := restart("oisin", "", target)
	require.NoError(t, err, "by who may delete it, though they can't read the Operation")
	assert.Equal(t, "oisin", mark, "it is asked of the Tenant, by the person themselves")
	assert.Empty(t, asked, "and of the Operation by KubeVela alone")

	for name, tc := range map[string]struct {
		who, refuse string
		target      v2alpha1.OperationTarget
		want        error
	}{
		"somebody with no rights":           {who: "conor", target: target, want: bcode.ErrRemovalNotYours},
		"a hub admin who may not delete it": {who: "niamh", target: target, want: bcode.ErrRemovalNotYours},
		"a disabled user":                   {who: "left", target: target, want: bcode.ErrUserDisabled},
		"another Tenant":                    {who: "oisin", target: v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant, Name: "globex"}, want: bcode.ErrRemovalNotYours},
		"a project of the name":             {who: "oisin", target: v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetProject, Tenant: "acme", Name: "acme"}, want: bcode.ErrRemovalNotYours},
		"one the hub refuses":               {who: "oisin", refuse: "there is nothing to restart", target: target, want: bcode.ErrRemovalNotRestarted},
	} {
		mark, asked, err := restart(tc.who, tc.refuse, tc.target)
		require.ErrorIs(t, err, tc.want, name)
		assert.Empty(t, mark, name)
		assert.Empty(t, asked, name)
	}
}

func TestMayOpenARemoval(t *testing.T) {
	op := kafkaGoing(v2alpha1.OperationPhaseFailed)
	h := removalsHub(t, op)
	for who, want := range map[string]bool{"niamh": true, "maeve": true, "oisin": false, "conor": false, "left": false, "retired": false, "": false} {
		assert.Equal(t, want, h.svc.MayOpenAddonOperation(signedInAs(who, ""), op.Name), "as %q", who)
	}
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=false"))
	defer func() { require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true")) }()
	assert.False(t, h.svc.MayOpenAddonOperation(signedInAs("niamh", ""), op.Name), "the hub could not tell who asks")
}

// kafkaGoing is the Operation that removes the addon kafka.
func kafkaGoing(phase v2alpha1.OperationPhase) *v2alpha1.Operation {
	op := oamoperation.NewRemoval("drain-kafka", v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetAddon, Name: "kafka"}, v2alpha1.OperationRemoved{UID: "uid-2", RemovedBy: &v2alpha1.OperationActor{User: "oisin"}})
	op.Spec.Invoker = &v2alpha1.OperationInvoker{User: "kubevela"}
	op.Status = v2alpha1.OperationStatus{Phase: phase, Template: &v2alpha1.OperationTemplateSnapshot{Name: "drain-kafka", Namespace: "vela-system"},
		Workflows: []v2alpha1.OperationWorkflowStatus{{Cluster: "local"}}}
	return op
}

// maeve is an Administrator of VelaUX, with no rights of their own on the hub.
func TestAnAdministratorSeesToTheRemovalOfAnAddon(t *testing.T) {
	const restart, skip = v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip
	for name, tenants := range map[string]bool{"with Tenants": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			acme, tenant := asAcme(v2alpha1.OperationPhaseFailed)
			op := kafkaGoing(v2alpha1.OperationPhaseFailed)
			h := removalsHub(t, acme, tenant, op)
			if !tenants {
				h.svc.Store = h.svc.Store.(*tenancy.Store).DataStore
			}
			maeve := signedInAs("maeve", "")

			listed, err := h.svc.ListOperations(maeve, apisv1.ListOperationOptions{})
			require.NoError(t, err)
			assert.Equal(t, []string{op.Name}, operationNames(listed.Operations), "and not the Tenant's")
			listed, err = h.svc.ListOperations(maeve, apisv1.ListOperationOptions{Status: "Running"})
			require.NoError(t, err)
			assert.Empty(t, listed.Operations)

			got, err := h.svc.DetailOperation(maeve, "", "", op.Name)
			require.NoError(t, err)
			assert.ElementsMatch(t, []v2alpha1.OperationAction{restart, skip}, got.May)
			assert.True(t, h.svc.MayOpenAddonOperation(maeve, op.Name))
			_, err = h.svc.CheckRestart(maeve, "", "", op.Name, v2alpha1.OperationRequest{})
			require.NoError(t, err)
			_, err = h.svc.ActOnOperation(maeve, "", "", op.Name, v2alpha1.OperationRequest{Action: restart})
			require.NoError(t, err)
			assert.Contains(t, h.asked, asked{by: "maeve", request: v2alpha1.OperationRequest{Action: restart}}, "under their own name")

			before := len(h.asked)
			_, err = h.svc.DetailOperation(maeve, "", "", tenant.Name)
			require.ErrorIs(t, err, bcode.ErrOperationNotExist)
			_, err = h.svc.ActOnOperation(maeve, "", "", tenant.Name, v2alpha1.OperationRequest{Action: skip})
			require.ErrorIs(t, err, bcode.ErrOperationNotExist)
			assert.Len(t, h.asked, before, "a Tenant's is the hub's own business")

			held := WithKeyLimit(maeve, nil, nil)
			for how, ctx := range map[string]context.Context{"nobody": context.Background(), "no Administrator": signedInAs("conor", ""), "a disabled one": signedInAs("retired", ""),
				"a key": held, "the Global Portal, at less than their role": WithPortalCeiling(maeve, PortalCeilingView)} {
				_, err := h.svc.DetailOperation(ctx, "", "", op.Name)
				require.Error(t, err, how)
				_, err = h.svc.ActOnOperation(ctx, "", "", op.Name, v2alpha1.OperationRequest{Action: skip})
				require.Error(t, err, how)
				assert.False(t, h.svc.MayOpenAddonOperation(ctx, op.Name), how)
				listed, err := h.svc.ListOperations(ctx, apisv1.ListOperationOptions{})
				require.NoError(t, err, how)
				assert.Empty(t, listed.Operations, how)
			}
			assert.Len(t, h.asked, before)

			require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=false"))
			defer func() { require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true")) }()
			_, err = h.svc.DetailOperation(maeve, "", "", op.Name)
			require.ErrorIs(t, err, bcode.ErrOperationNotExist, "the hub could not tell who asks")
		})
	}
}

// What an Administrator may do for being one is to restart and skip. The rest is for whoever the hub lets.
func TestAnAdministratorApprovesNothingByTheirRole(t *testing.T) {
	const approve, terminate = v2alpha1.OperationActionApprove, v2alpha1.OperationActionTerminate
	for name, tenants := range map[string]bool{"with Tenants": true, "without": false} {
		t.Run(name, func(t *testing.T) {
			op := awaitingApproval(kafkaGoing(v2alpha1.OperationPhaseSuspended))
			h := removalsHub(t, op)
			if !tenants {
				h.svc.Store = h.svc.Store.(*tenancy.Store).DataStore
			}
			got, err := h.svc.DetailOperation(signedInAs("maeve", ""), "", "", op.Name)
			require.NoError(t, err)
			assert.ElementsMatch(t, []v2alpha1.OperationAction{v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip}, got.May)
			assert.NotEmpty(t, got.ApprovalRefused)
			h.asked = nil
			for _, action := range []v2alpha1.OperationAction{approve, terminate} {
				_, err = h.svc.ActOnOperation(signedInAs("maeve", ""), "", "", op.Name, v2alpha1.OperationRequest{Action: action})
				var refused *bcode.Bcode
				require.ErrorAs(t, err, &refused, action)
				assert.Equal(t, bcode.ErrOperationRefused.BusinessCode, refused.BusinessCode, action)
			}
			assert.Empty(t, h.asked)
		})
	}
	op := awaitingApproval(kafkaGoing(v2alpha1.OperationPhaseSuspended))
	h := removalsHub(t, op)
	listed, err := h.svc.ListOperations(signedInAs("maeve", ""), apisv1.ListOperationOptions{})
	require.NoError(t, err)
	require.Len(t, listed.Operations, 1)
	assert.ElementsMatch(t, []v2alpha1.OperationAction{v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip}, listed.Operations[0].May)
	niamh := &model.User{Name: "niamh", Groups: []string{hubAdmins}, UserRoles: []string{model.RoleAdmin}}
	require.NoError(t, h.svc.Store.Put(context.Background(), niamh))
	got, err := h.svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
	require.NoError(t, err)
	assert.Contains(t, got.May, approve, "being an Administrator takes nothing from what the hub lets them do")
	listed, err = h.svc.ListOperations(signedInAs("niamh", ""), apisv1.ListOperationOptions{})
	require.NoError(t, err)
	require.Len(t, listed.Operations, 1, "it is listed once")
	assert.Contains(t, listed.Operations[0].May, approve)

	op.Spec.Removal.RemovedBy.User = "niamh"
	op.ResourceVersion = ""
	h = removalsHub(t, op)
	require.NoError(t, h.svc.Store.Put(context.Background(), niamh))
	got, err = h.svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
	require.NoError(t, err)
	assert.NotContains(t, got.May, approve, "whoever removed it may not approve it")
}

// una is an Administrator of VelaUX whom the hub lets read every removal, and change none.
func TestAnAdministratorWhoReadsATenantsRemovalMayNotRestartIt(t *testing.T) {
	const restart, skip = v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip
	acme, tenant := asAcme(v2alpha1.OperationPhaseFailed)
	addon := kafkaGoing(v2alpha1.OperationPhaseFailed)
	h := removalsHub(t, acme, tenant, addon)
	una := signedInAs("una", "")
	got, err := h.svc.DetailOperation(una, "", "", tenant.Name)
	require.NoError(t, err)
	assert.Empty(t, got.May)
	_, err = h.svc.ActOnOperation(una, "", "", tenant.Name, v2alpha1.OperationRequest{Action: restart})
	require.Error(t, err)
	assert.Empty(t, h.asked)
	got, err = h.svc.DetailOperation(una, "", "", addon.Name)
	require.NoError(t, err)
	assert.ElementsMatch(t, []v2alpha1.OperationAction{restart, skip}, got.May)
}

// euGone is an Operation that removes cluster eu, as phase has it.
func euGone(phase v2alpha1.OperationPhase) *v2alpha1.Operation {
	op := oamoperation.NewRemoval("drain-cluster", v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetCluster, Name: "eu"}, v2alpha1.OperationRemoved{UID: "uid-3", Namespace: "vela-system"})
	op.Status = v2alpha1.OperationStatus{Phase: phase, Template: &v2alpha1.OperationTemplateSnapshot{Name: "drain-cluster", Namespace: "vela-system"},
		Workflows: []v2alpha1.OperationWorkflowStatus{{Cluster: "eu"}}}
	return op
}

func TestAnAdministratorReadsTheRemovalOfAClusterThatHasGone(t *testing.T) {
	cluster := func(uid types.UID) *v1beta1.SpokeCluster {
		return &v1beta1.SpokeCluster{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "eu", UID: uid}}
	}
	for name, tc := range map[string]struct {
		cluster *v1beta1.SpokeCluster
		reads   bool
	}{
		"it has gone":                         {nil, true},
		"another has its name since":          {cluster("uid-4"), true},
		"it is there, and has it on its page": {cluster("uid-3"), false},
	} {
		t.Run(name, func(t *testing.T) {
			op := euGone(v2alpha1.OperationPhaseSucceeded)
			objs := []client.Object{op}
			if tc.cluster != nil {
				objs = append(objs, tc.cluster)
			}
			h := removalsHub(t, objs...)
			maeve := signedInAs("maeve", "")
			got, err := h.svc.DetailOperation(maeve, "", "", op.Name)
			listed, listErr := h.svc.ListOperations(maeve, apisv1.ListOperationOptions{})
			require.NoError(t, listErr)
			if !tc.reads {
				require.ErrorIs(t, err, bcode.ErrOperationNotExist)
				assert.Empty(t, listed.Operations)
				return
			}
			require.NoError(t, err)
			assert.Empty(t, got.May)
			assert.Equal(t, []string{op.Name}, operationNames(listed.Operations))

			for how, ctx := range map[string]context.Context{"no Administrator": signedInAs("conor", ""), "a disabled one": signedInAs("retired", ""),
				"a key": WithKeyLimit(maeve, nil, nil), "the Global Portal, at less than their role": WithPortalCeiling(maeve, PortalCeilingView)} {
				_, err := h.svc.DetailOperation(ctx, "", "", op.Name)
				require.Error(t, err, how)
				listed, err := h.svc.ListOperations(ctx, apisv1.ListOperationOptions{})
				require.NoError(t, err, how)
				assert.Empty(t, listed.Operations, how)
			}
		})
	}
}

// A step after the cluster has gone can fail or wait for somebody. That is for whoever the hub lets, Administrator or not.
func TestAnAdministratorOnlyReadsTheRemovalOfACluster(t *testing.T) {
	const restart, skip, approve, terminate = v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip, v2alpha1.OperationActionApprove, v2alpha1.OperationActionTerminate
	for name, op := range map[string]*v2alpha1.Operation{
		"it failed":             euGone(v2alpha1.OperationPhaseFailed),
		"it waits for approval": awaitingApproval(euGone(v2alpha1.OperationPhaseSuspended)),
	} {
		t.Run(name, func(t *testing.T) {
			h := removalsHub(t, op)
			maeve := signedInAs("maeve", "")
			got, err := h.svc.DetailOperation(maeve, "", "", op.Name)
			require.NoError(t, err)
			assert.Empty(t, got.May)
			listed, err := h.svc.ListOperations(maeve, apisv1.ListOperationOptions{})
			require.NoError(t, err)
			require.Len(t, listed.Operations, 1)
			assert.Empty(t, listed.Operations[0].May)
			for _, action := range []v2alpha1.OperationAction{restart, skip, approve, terminate} {
				_, err := h.svc.ActOnOperation(maeve, "", "", op.Name, v2alpha1.OperationRequest{Action: action})
				var refused *bcode.Bcode
				require.ErrorAs(t, err, &refused, action)
				assert.Equal(t, bcode.ErrOperationRefused.BusinessCode, refused.BusinessCode, action)
			}
			assert.Empty(t, h.asked)
			got, err = h.svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
			require.NoError(t, err)
			assert.NotEmpty(t, got.May, "the hub lets them")
		})
	}
}

// asUpgrade is acme on 1.0.0 of its blueprint, and the Operation that takes it to 2.0.0 as phase has it.
func asUpgrade(phase v2alpha1.OperationPhase) (*v1alpha1.Tenant, *v2alpha1.Operation) {
	since := metav1.NewTime(time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC))
	acme := &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "acme", UID: "uid-1", Annotations: map[string]string{kvtenancy.AnnotationAlias: "Acme"}}}
	acme.Status = v1alpha1.TenantStatus{Blueprint: &v1alpha1.BlueprintStatus{Name: "standard", Namespace: "vela-system", Revision: "standard-v1.0.0", From: "default", Since: &since},
		Conditions: []metav1.Condition{{Type: kvtenancy.ConditionUpgradeHeld, Status: metav1.ConditionTrue, Reason: kvtenancy.RemovalOperationFailed}}}
	op := oamoperation.NewUpgrade("back-up", acme, v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant, Name: "acme"},
		v2alpha1.OperationUpgraded{UID: "uid-1", Namespace: "vela-tenant-acme", From: "1.0.0", To: "2.0.0", Revision: "standard-v1.0.0",
			Tenant: &v2alpha1.OperationUpgradedTenant{Blueprint: "standard", BlueprintNamespace: "vela-system", Since: &since, Path: []string{"acme"}}}, nil)
	op.Status = v2alpha1.OperationStatus{Phase: phase, Template: &v2alpha1.OperationTemplateSnapshot{Name: "back-up", Namespace: "vela-system"}}
	return acme, op
}

func TestTheOperationThatUpgradesATenant(t *testing.T) {
	const restart, skip = v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip
	open := func(change func(acme *v1alpha1.Tenant, op *v2alpha1.Operation)) *apisv1.OperationBase {
		t.Helper()
		acme, op := asUpgrade(v2alpha1.OperationPhaseFailed)
		if change != nil {
			change(acme, op)
		}
		got, err := removalsHub(t, acme, op).svc.DetailOperation(signedInAs("niamh", ""), "", "", op.Name)
		require.NoError(t, err)
		return got
	}
	got := open(nil)
	assert.Equal(t, "Acme", got.TargetAlias)
	assert.False(t, got.Dropped)
	assert.ElementsMatch(t, []v2alpha1.OperationAction{restart, skip}, got.May)

	for name, change := range map[string]func(acme *v1alpha1.Tenant, op *v2alpha1.Operation){
		"it is on another version since": func(acme *v1alpha1.Tenant, _ *v2alpha1.Operation) { acme.Status.Blueprint.Revision = "standard-v1.5.0" },
		"nothing holds it any more":      func(acme *v1alpha1.Tenant, _ *v2alpha1.Operation) { acme.Status.Conditions = nil },
		"it waits for the Tenant above it": func(acme *v1alpha1.Tenant, _ *v2alpha1.Operation) {
			acme.Status.Conditions[0].Reason = kvtenancy.RemovalWaitingForOthers
		},
		"the Tenant went": func(acme *v1alpha1.Tenant, _ *v2alpha1.Operation) { acme.Name = "globex" },
	} {
		got := open(change)
		assert.True(t, got.Dropped, name)
		assert.Empty(t, got.May, name)
	}
	other := open(func(acme *v1alpha1.Tenant, _ *v2alpha1.Operation) { acme.UID = "uid-2" })
	assert.Empty(t, other.TargetAlias, "another Tenant that took the name lends it no alias")
	assert.True(t, other.Dropped)

	went := open(func(acme *v1alpha1.Tenant, op *v2alpha1.Operation) {
		acme.Status.Conditions = nil
		op.Status.Workflows = []v2alpha1.OperationWorkflowStatus{{Cluster: "local", Steps: []v2alpha1.OperationWorkflowStepStatus{
			{WorkflowStepStatus: stepIs("move", oamoperation.UpgradeStepType, workflowv1alpha1.WorkflowStepPhaseSucceeded)},
			{WorkflowStepStatus: stepIs("check", "x", workflowv1alpha1.WorkflowStepPhaseFailed)}}}}
	})
	assert.False(t, went.Dropped, "it did what it was for")
	assert.Equal(t, []v2alpha1.OperationAction{restart}, went.May)
}

func TestRestartUpgrade(t *testing.T) {
	restart := func(who, refuse, tenant string) (string, []asked, error) {
		t.Helper()
		acme, op := asUpgrade(v2alpha1.OperationPhaseFailed)
		h := removalsHub(t, acme, op)
		h.refuseTenant = refuse
		err := h.svc.RestartUpgrade(signedInAs(who, ""), tenant)
		require.NoError(t, h.cli.Get(context.Background(), client.ObjectKeyFromObject(acme), acme))
		return acme.Annotations[kvtenancy.AnnotationRestartUpgrade], h.asked, err
	}
	mark, asked, err := restart("oisin", "", "acme")
	require.NoError(t, err, "by who may change it, though they can't read the Operation")
	assert.Equal(t, "oisin", mark, "it is asked of the Tenant, by the person themselves")
	assert.Empty(t, asked)

	for name, tc := range map[string]struct {
		who, refuse, tenant string
		want                error
	}{
		"somebody with no rights":           {who: "conor", tenant: "acme", want: bcode.ErrUpgradeNotYours},
		"a hub admin who may not change it": {who: "niamh", tenant: "acme", want: bcode.ErrUpgradeNotYours},
		"a disabled user":                   {who: "left", tenant: "acme", want: bcode.ErrUserDisabled},
		"another Tenant":                    {who: "oisin", tenant: "globex", want: bcode.ErrUpgradeNotYours},
		"one the hub refuses":               {who: "oisin", refuse: "nothing holds it", tenant: "acme", want: bcode.ErrRemovalNotRestarted},
	} {
		mark, asked, err := restart(tc.who, tc.refuse, tc.tenant)
		require.ErrorIs(t, err, tc.want, name)
		assert.Empty(t, mark, name)
		assert.Empty(t, asked, name)
	}
}

func TestWhatWaitsForApprovalHasNotGone(t *testing.T) {
	for _, typ := range []string{oamoperation.RemoveStepType, oamoperation.UpgradeStepType} {
		op := anOperation("shop", "remove-db", databaseOf("payments"), v2alpha1.OperationPhaseSuspended)
		step := v2alpha1.OperationWorkflowStepStatus{}
		step.Name, step.Type, step.Phase = "rotate", typ, workflowv1alpha1.WorkflowStepPhaseRunning
		op.Status.Workflows = []v2alpha1.OperationWorkflowStatus{{Cluster: "local", Steps: []v2alpha1.OperationWorkflowStepStatus{step}}}
		assert.True(t, targetWent(op), typ)
		assert.False(t, targetWent(awaitingApproval(op)), "%s waits for somebody to approve it", typ)
	}
}
