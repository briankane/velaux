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

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

// removed deletes o, which something holds, and has KubeVela say reason of it unless that is empty.
func removed(t *testing.T, ctx context.Context, c client.Client, o client.Object, reason, message string) {
	t.Helper()
	require.NoError(t, c.Get(ctx, client.ObjectKeyFromObject(o), o))
	o.SetFinalizers([]string{"test/held"})
	o.SetUID(types.UID("uid-" + o.GetName()))
	if reason != "" {
		status := metav1.ConditionTrue
		if reason == kvtenancy.RemovalReleased {
			status = metav1.ConditionFalse
		}
		*kvtenancy.RemovalConditions(o) = []metav1.Condition{{Type: kvtenancy.ConditionRemovalHeld, Status: status, Reason: reason, Message: message}}
	}
	require.NoError(t, c.Update(ctx, o))
	require.NoError(t, c.Delete(ctx, o))
}

func TestSettingsSayHowARemovalStands(t *testing.T) {
	for name, tc := range map[string]struct {
		reason, message string
		may             map[string]bool
		asked           bool
		want            Removal
	}{
		"one KubeVela has yet to look at":            {want: Removal{State: RemovalGoing}},
		"one that nothing holds":                     {reason: kvtenancy.RemovalReleased, want: Removal{State: RemovalGoing}},
		"one behind another":                         {reason: kvtenancy.RemovalWaitingForOthers, message: "waits for Tenant x", want: Removal{State: RemovalWaiting, Reason: "waits for Tenant x"}},
		"one whose Operation can't be made":          {reason: kvtenancy.RemovalOperationRefused, message: "two templates", want: Removal{State: RemovalWaiting, Reason: "two templates"}},
		"one whose Operation is not over":            {reason: kvtenancy.RemovalWaitingForOperation, message: "waits for Operation x", may: map[string]bool{"delete": true}, want: Removal{State: RemovalRunning, Operation: "op"}},
		"one that failed":                            {reason: kvtenancy.RemovalOperationFailed, want: Removal{State: RemovalFailed, Operation: "op"}},
		"one that failed, to who may open it":        {reason: kvtenancy.RemovalOperationFailed, may: map[string]bool{"get": true}, want: Removal{State: RemovalFailed, Operation: "op", CanOpen: true}},
		"one that failed, to who deleted it":         {reason: kvtenancy.RemovalOperationFailed, may: map[string]bool{"delete": true, "patch": true}, want: Removal{State: RemovalFailed, Operation: "op", CanRestart: true}},
		"one that failed, to who may only delete it": {reason: kvtenancy.RemovalOperationFailed, may: map[string]bool{"delete": true}, want: Removal{State: RemovalFailed, Operation: "op"}},
		"one that failed, to who may only change it": {reason: kvtenancy.RemovalOperationFailed, may: map[string]bool{"patch": true}, want: Removal{State: RemovalFailed, Operation: "op"}},
		"one KubeVela could not restart":             {reason: kvtenancy.RemovalRestartRefused, message: "Operation x could not be restarted", may: map[string]bool{"delete": true, "patch": true}, want: Removal{State: RemovalFailed, Operation: "op", RestartRefused: true}},
		"one somebody has just asked to restart":     {reason: kvtenancy.RemovalOperationFailed, asked: true, may: map[string]bool{"delete": true, "patch": true}, want: Removal{State: RemovalRunning, Operation: "op"}},
		"one asked again after it was refused":       {reason: kvtenancy.RemovalRestartRefused, asked: true, may: map[string]bool{"delete": true, "patch": true}, want: Removal{State: RemovalRunning, Operation: "op"}},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, s := acme(t)
			s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
			var asked []string
			s.Allowed = func(verb, resource, name string) bool {
				if tc.may[verb] {
					asked = append(asked, verb+" "+resource+" "+name)
				}
				return tc.may[verb]
			}
			shop := &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "shop"}}
			store := &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Namespace: kvtenancy.TenantNamespace("retail"), Name: "store"}}
			if tc.asked {
				for _, o := range []client.Object{shop, store} {
					require.NoError(t, s.Client.Get(ctx, client.ObjectKeyFromObject(o), o))
					o.SetAnnotations(map[string]string{kvtenancy.AnnotationRestartRemoval: "cat"})
					require.NoError(t, s.Client.Update(ctx, o))
				}
			}
			removed(t, ctx, s.Client, shop, tc.reason, tc.message)
			removed(t, ctx, s.Client, store, tc.reason, tc.message)
			check := func(got *Removal, target v2alpha1.OperationTarget, uid string) {
				t.Helper()
				require.NotNil(t, got)
				require.False(t, got.Deleted.IsZero())
				want := tc.want
				want.Deleted = got.Deleted
				if want.Operation != "" {
					want.Operation = oamoperation.NewRemoval("", target, v2alpha1.OperationRemoved{UID: types.UID(uid)}).Name
				}
				require.Equal(t, want, *got)
			}
			tenant := v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant, Name: "shop"}
			project := v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetProject, Tenant: "retail", Name: "store"}

			above, err := s.TenantSettings(ctx, "cat", nil, true, "retail")
			require.NoError(t, err)
			require.Nil(t, above.Removal, "its own is not being removed")
			check(above.Children[0].Removal, tenant, "uid-shop")
			check(above.ProjectRemovals["store"], project, "uid-store")
			if tc.want.CanRestart {
				require.Subset(t, asked, []string{"delete tenants shop", "delete projects store", "patch tenants shop", "patch projects store"})
			}

			own, err := s.TenantSettings(ctx, "cat", nil, true, "shop")
			require.NoError(t, err)
			check(own.Removal, tenant, "uid-shop")
			require.Empty(t, own.ProjectRemovals)
		})
	}
}

func TestSettingsSayWhatRunsBeforeARemoval(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	may := true
	s.Allowed = func(string, string, string) bool { return may }
	template := func(name string, scope v2alpha1.OperationAttachScope, steps ...wfTypesv1alpha1.WorkflowStep) *v2alpha1.OperationTemplate {
		tmpl := &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}}
		tmpl.Spec.Attach = v2alpha1.OperationAttach{Scope: scope, Hook: &v2alpha1.OperationHook{Remove: &v2alpha1.OperationRemoval{}}}
		tmpl.Spec.Workflow.Steps = steps
		return tmpl
	}
	step := func(name, kind, alias string) wfTypesv1alpha1.WorkflowStep {
		return wfTypesv1alpha1.WorkflowStep{WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: name, Type: kind, Meta: &wfTypesv1alpha1.WorkflowStepMeta{Alias: alias}}}
	}
	hooks := func() (child, project *RemovalHook) {
		t.Helper()
		got, err := s.TenantSettings(ctx, "cat", nil, true, "retail")
		require.NoError(t, err)
		return got.ChildHook, got.ProjectHook
	}
	child, project := hooks()
	require.Nil(t, child)
	require.Nil(t, project)

	require.NoError(t, s.Client.Create(ctx, template("offboard-tenant", "Tenant", step("export", "x", "Export"), step("remove", "remove-target", "Remove the Tenant"))))
	require.NoError(t, s.Client.Create(ctx, template("archive", "Project", step("remove", "remove-target", ""))))
	child, project = hooks()
	require.Equal(t, &RemovalHook{Template: "offboard-tenant", Step: "Remove the Tenant"}, child)
	require.Equal(t, &RemovalHook{Template: "archive", Step: "remove"}, project)

	may = false
	child, project = hooks()
	require.Nil(t, child, "whoever may delete nothing is told nothing")
	require.Nil(t, project)

	may = true
	require.NoError(t, s.Client.Create(ctx, template("another", "Tenant")))
	child, _ = hooks()
	require.Nil(t, child, "two for one removal is the platform's to put right, and stops nobody reading the page")
}
