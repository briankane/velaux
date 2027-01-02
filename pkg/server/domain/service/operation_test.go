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
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apiextensionsv1 "k8s.io/apiextensions-apiserver/pkg/apis/apiextensions/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/endpoints/request"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	accesspeople "github.com/oam-dev/kubevela/pkg/access/people"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"
	workflowoperation "github.com/oam-dev/kubevela/pkg/workflow/operation"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// personMay answers VelaUX's own permission checks: every action but those denied, in every project but those closed.
type personMay struct {
	RBACService
	denied map[string]bool
	closed map[string]bool
}

func (m personMay) Allows(_ context.Context, _ string, _ func(string) string, actions ...string) (bool, error) {
	return !m.denied[actions[0]], nil
}

func (m personMay) ActIn(ctx context.Context, project, _ string, _ ...string) (context.Context, bool, error) {
	user, _ := ctx.Value(&apisv1.CtxKeyUser).(string)
	return utils.WithUserInProject(ctx, user, project, nil), !m.closed[project], nil
}

type userProjects struct {
	ProjectService
	names []string
}

func (p userProjects) ListUserProjects(context.Context, string) ([]*apisv1.ProjectBase, error) {
	var out []*apisv1.ProjectBase
	for _, n := range p.names {
		out = append(out, &apisv1.ProjectBase{Name: n})
	}
	return out, nil
}

// asked is a request the stand-in for KubeVela's webhook was sent.
type asked struct {
	by      string
	request v2alpha1.OperationRequest
	dryRun  bool
}

// operationHub is a cluster of Operations behind an OperationService. Its webhook checks requests with KubeVela's own rules.
type operationHub struct {
	svc   *operationServiceImpl
	cli   client.WithWatch
	asked []asked
	// refuse, where set, is what KubeVela says to somebody not permitted.
	refuse map[string]string
	// refuseAction is what it says to anybody who asks for an action.
	refuseAction map[v2alpha1.OperationAction]string
	unreadable   map[string]bool
	repeatable   map[string]bool
	// unserved is a hub that doesn't say what may be asked of an Operation.
	unserved bool
	// refuseTenant is what it says to anybody who changes a Tenant.
	refuseTenant string
}

func denied(why string, causes ...metav1.StatusCause) error {
	status := metav1.Status{Status: metav1.StatusFailure, Code: 403, Reason: metav1.StatusReasonForbidden,
		Message: `admission webhook "validating.core.oam.dev.v2alpha1.operations" denied the request: ` + why}
	if len(causes) > 0 {
		status.Details = &metav1.StatusDetails{Causes: causes}
	}
	return &apierrors.StatusError{ErrStatus: status}
}

// requested is the request on op once the merge patch is made to it.
func requested(t *testing.T, op *v2alpha1.Operation, patch client.Patch) *v2alpha1.OperationRequest {
	raw, err := patch.Data(op)
	require.NoError(t, err)
	var change struct {
		Status struct {
			Request map[string]interface{} `json:"request"`
		} `json:"status"`
	}
	require.NoError(t, json.Unmarshal(raw, &change))
	merged := map[string]interface{}{}
	if op.Status.Request != nil {
		merged, err = runtime.DefaultUnstructuredConverter.ToUnstructured(op.Status.Request)
		require.NoError(t, err)
	}
	for field, value := range change.Status.Request {
		if merged[field] = value; value == nil {
			delete(merged, field)
		}
	}
	out := &v2alpha1.OperationRequest{}
	require.NoError(t, runtime.DefaultUnstructuredConverter.FromUnstructured(merged, out))
	return out
}

// reviewing marks what is asked only to answer an OperationReview.
type reviewing struct{}

// reviews is c with KubeVela's API server answering OperationReviews, by what the webhook says to a request through c.
func (h *operationHub) reviews(c client.WithWatch) client.WithWatch {
	return interceptor.NewClient(c, interceptor.Funcs{Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
		u, ok := obj.(*unstructured.Unstructured)
		if !ok || u.GetKind() != "OperationReview" {
			return c.Create(ctx, obj, opts...)
		}
		if h.unserved {
			return &meta.NoKindMatchError{GroupKind: u.GroupVersionKind().GroupKind()}
		}
		review := &views.OperationReview{}
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(u.Object, review); err != nil {
			return err
		}
		var requests []v2alpha1.OperationRequest
		if r := review.Spec.Request; r != nil {
			requests = []v2alpha1.OperationRequest{{Action: v2alpha1.OperationAction(r.Action), Cluster: r.Cluster, Step: r.Step, FailedOnly: r.FailedOnly, Only: r.Only, RefreshInputs: r.RefreshInputs}}
		} else {
			for _, action := range OperationActions {
				requests = append(requests, v2alpha1.OperationRequest{Action: action})
			}
		}
		op := &v2alpha1.Operation{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: u.GetNamespace(), Name: review.Spec.Operation}, op); err != nil {
			return apierrors.NewNotFound(v2alpha1.Resource("operations"), review.Spec.Operation)
		}
		for _, r := range requests {
			ask := func(force bool) error {
				r.Force = force
				return workflowoperation.Ask(context.WithValue(ctx, reviewing{}, true), c, op.DeepCopy(), r, client.DryRunAll)
			}
			err := ask(false)
			answer := views.OperationReviewAction{Action: string(r.Action), Allowed: err == nil}
			if err != nil && r.Action == v2alpha1.OperationActionRestart {
				if forced := ask(true); forced != nil {
					err = forced
				} else {
					answer.Allowed, answer.NeedsForce = true, true
				}
			}
			if err != nil {
				answer.Reason = refusalOf(err)
				for _, c := range causesOf(err) {
					answer.Causes = append(answer.Causes, views.OperationReviewCause{Type: c.Type, Cluster: c.Cluster, Step: c.Step, Message: c.Message})
				}
			}
			review.Status.Actions = append(review.Status.Actions, answer)
		}
		out, err := runtime.DefaultUnstructuredConverter.ToUnstructured(review)
		u.Object = out
		return err
	}})
}

func operationsHub(t *testing.T, rbac RBACService, projects []string, objs ...client.Object) *operationHub {
	t.Helper()
	ctx := context.Background()
	h := &operationHub{refuse: map[string]string{}, unreadable: map[string]bool{}, repeatable: map[string]bool{}}
	h.cli = fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(objs...).WithStatusSubresource(&v2alpha1.Operation{}).
		WithInterceptorFuncs(interceptor.Funcs{
			List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
				o := (&client.ListOptions{}).ApplyOptions(opts)
				if h.unreadable[o.Namespace] {
					return apierrors.NewForbidden(schema.GroupResource{Group: "core.oam.dev", Resource: "operations"}, "", errors.New("no"))
				}
				return c.List(ctx, list, opts...)
			},
			SubResourcePatch: func(ctx context.Context, c client.Client, sub string, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
				who := ""
				if u, ok := request.UserFrom(ctx); ok && u != nil {
					who = u.GetName()
				}
				o := (&client.SubResourcePatchOptions{}).ApplyOptions(opts)
				was := &v2alpha1.Operation{}
				if err := c.Get(ctx, client.ObjectKeyFromObject(obj), was); err != nil {
					return err
				}
				made := requested(t, was, patch)
				if ctx.Value(reviewing{}) == nil {
					h.asked = append(h.asked, asked{by: who, request: *made, dryRun: len(o.DryRun) > 0})
				}
				if why := h.refuse[who]; why != "" {
					return denied(why)
				}
				if why := h.refuseAction[made.Action]; why != "" {
					return denied(why)
				}
				made.By = who
				if err := workflowoperation.Check(was, made, &oamoperation.Assessment{Repeatable: h.repeatable}); err != nil {
					return denied("status.request: Forbidden: "+err.Error(), oamoperation.Causes(err)...)
				}
				if made.Action == v2alpha1.OperationActionApprove {
					if err := workflowoperation.CheckApprover(was, made, accesspeople.Links{}); err != nil {
						return denied("status.request: Forbidden: " + err.Error())
					}
				}
				return c.SubResource(sub).Patch(ctx, obj, patch, opts...)
			},
		}).Build()
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, fake.NewClientBuilder().WithScheme(common2.Scheme).Build())
	require.NoError(t, err)
	for _, e := range []datastore.Entity{
		&model.Env{Name: "prod", Project: "shop", Namespace: "shop"},
		&model.Env{Name: "dev", Project: "shop", Namespace: "shop-dev"},
		&model.Env{Name: "bank-prod", Project: "bank", Namespace: "bank"},
		// Two envs, and two projects, whose Applications live in one namespace.
		&model.Env{Name: "blue", Project: "tills", Namespace: "shared"},
		&model.Env{Name: "green", Project: "tills", Namespace: "shared"},
		&model.Env{Name: "red", Project: "scales", Namespace: "shared"},
		&model.EnvBinding{AppPrimaryKey: "payments", Name: "prod", AppDeployName: "payments"},
		&model.EnvBinding{AppPrimaryKey: "payments", Name: "dev", AppDeployName: "payments"},
		&model.EnvBinding{AppPrimaryKey: "ledger", Name: "bank-prod", AppDeployName: "ledger"},
		&model.EnvBinding{AppPrimaryKey: "till", Name: "blue", AppDeployName: "till-blue"},
		&model.EnvBinding{AppPrimaryKey: "till", Name: "green", AppDeployName: "till-green"},
		&model.EnvBinding{AppPrimaryKey: "scale", Name: "red", AppDeployName: "scale"},
	} {
		require.NoError(t, store.Add(ctx, e))
	}
	h.svc = &operationServiceImpl{Store: store, KubeClient: utils.NewAuthClient(h.reviews(h.cli)), RBACService: rbac, ProjectService: userProjects{names: projects}}
	return h
}

func signedInAs(user, project string) context.Context {
	ctx := context.WithValue(context.Background(), &apisv1.CtxKeyUser, user)
	if project == "" {
		return ctx
	}
	return utils.WithUserInProject(ctx, user, project, nil)
}

func databaseOf(app string) *v2alpha1.OperationTarget {
	return &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetComponent, Name: "db", Application: app}
}

// anOperation is one that niamh started.
func anOperation(ns, name string, target *v2alpha1.OperationTarget, phase v2alpha1.OperationPhase) *v2alpha1.Operation {
	return &v2alpha1.Operation{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, ManagedFields: []metav1.ManagedFieldsEntry{{
			Manager: "vela", Operation: metav1.ManagedFieldsOperationUpdate, APIVersion: "core.oam.dev/v2alpha1", FieldsType: "FieldsV1", FieldsV1: &metav1.FieldsV1{Raw: []byte("{}")}}}},
		Spec:   v2alpha1.OperationSpec{Template: "rotate", Target: target, Invoker: &v2alpha1.OperationInvoker{User: "niamh"}, Clusters: []string{"local"}},
		Status: v2alpha1.OperationStatus{Phase: phase, Template: &v2alpha1.OperationTemplateSnapshot{Name: "rotate", Namespace: "vela-system"}},
	}
}

func awaitingApproval(op *v2alpha1.Operation) *v2alpha1.Operation {
	op.Status.Approval = &v2alpha1.OperationApprovalStatus{Needed: 1, WaitingFor: []v2alpha1.OperationStepRef{{Cluster: "local", Step: "rotate"}}}
	return op
}

func operationNames(ops []*apisv1.OperationBase) []string {
	out := []string{}
	for _, o := range ops {
		out = append(out, o.Name)
	}
	return out
}

func TestListOperations(t *testing.T) {
	ops := []client.Object{
		anOperation("shop", "in-prod", databaseOf("payments"), v2alpha1.OperationPhaseSucceeded),
		anOperation("shop", "no-target", nil, v2alpha1.OperationPhaseRunning),
		anOperation("shop", "not-velaux", databaseOf("by-hand"), v2alpha1.OperationPhaseRunning),
		anOperation("shop-dev", "in-dev", &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetApplication, Name: "payments"}, v2alpha1.OperationPhaseFailed),
		anOperation("bank", "in-bank", databaseOf("ledger"), v2alpha1.OperationPhaseRunning),
		anOperation("shared", "in-green", databaseOf("till-green"), v2alpha1.OperationPhaseRunning),
		anOperation("shared", "in-red", databaseOf("scale"), v2alpha1.OperationPhaseRunning),
		anOperation("shared", "in-any", nil, v2alpha1.OperationPhaseRunning),
	}
	for name, tc := range map[string]struct {
		opts   apisv1.ListOperationOptions
		rbac   personMay
		want   []string
		refuse error
	}{
		"a project's, in every environment":               {opts: apisv1.ListOperationOptions{Project: "shop"}, want: []string{"in-dev", "in-prod", "no-target", "not-velaux"}},
		"one environment's":                               {opts: apisv1.ListOperationOptions{Project: "shop", Env: "dev"}, want: []string{"in-dev"}},
		"one phase":                                       {opts: apisv1.ListOperationOptions{Project: "shop", Status: "Running"}, want: []string{"no-target", "not-velaux"}},
		"every project the person is in":                  {want: []string{"in-any", "in-bank", "in-dev", "in-green", "in-prod", "no-target", "not-velaux"}},
		"none of a project that is closed to them":        {rbac: personMay{closed: map[string]bool{"shop": true}}, want: []string{"in-any", "in-bank", "in-green"}},
		"a project closed to them, asked for by name":     {opts: apisv1.ListOperationOptions{Project: "shop"}, rbac: personMay{closed: map[string]bool{"shop": true}}, refuse: bcode.ErrForbidden},
		"a project they are not in":                       {opts: apisv1.ListOperationOptions{Project: "scales"}, refuse: bcode.ErrForbidden},
		"one env of several in a namespace":               {opts: apisv1.ListOperationOptions{Project: "tills", Env: "green"}, want: []string{"in-any", "in-green"}},
		"not what the namespace holds of another project": {opts: apisv1.ListOperationOptions{Project: "tills"}, want: []string{"in-any", "in-green"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := operationsHub(t, tc.rbac, []string{"shop", "bank", "tills"}, ops...)
			got, err := h.svc.ListOperations(signedInAs("niamh", ""), tc.opts)
			if tc.refuse != nil {
				require.ErrorIs(t, err, tc.refuse)
				return
			}
			require.NoError(t, err)
			assert.ElementsMatch(t, tc.want, operationNames(got.Operations))
			assert.Empty(t, got.Unreadable)
		})
	}
	t.Run("one application's, whatever the environment", func(t *testing.T) {
		h := operationsHub(t, personMay{}, nil, ops...)
		got, err := h.svc.ListApplicationOperations(signedInAs("niamh", "shop"), &model.Application{Name: "payments", Project: "shop"}, "")
		require.NoError(t, err)
		assert.ElementsMatch(t, []string{"in-dev", "in-prod"}, operationNames(got.Operations))
	})
}

func TestTheDefinitionsAnOperationKeepsAreNotSent(t *testing.T) {
	op := anOperation("shop", "in-prod", databaseOf("payments"), v2alpha1.OperationPhaseSucceeded)
	op.Status.Definitions = &v2alpha1.OperationDefinitions{}
	op.Status.Definitions.Data = "a great deal of CUE"
	h := operationsHub(t, personMay{}, []string{"shop"}, op)
	listed, err := h.svc.ListOperations(signedInAs("niamh", ""), apisv1.ListOperationOptions{Project: "shop"})
	require.NoError(t, err)
	require.Len(t, listed.Operations, 1)
	assert.Nil(t, listed.Operations[0].Status.Definitions)
	one, err := h.svc.DetailOperation(signedInAs("niamh", "shop"), "payments", "prod", "in-prod")
	require.NoError(t, err)
	assert.Nil(t, one.Status.Definitions)
}

func TestAListedOperationSaysWhereItIs(t *testing.T) {
	h := operationsHub(t, personMay{}, []string{"tills"},
		anOperation("shared", "in-green", databaseOf("till-green"), v2alpha1.OperationPhaseRunning),
		anOperation("shared", "in-any", nil, v2alpha1.OperationPhaseRunning))
	got, err := h.svc.ListOperations(signedInAs("niamh", ""), apisv1.ListOperationOptions{Project: "tills"})
	require.NoError(t, err)
	by := map[string]*apisv1.OperationBase{}
	for _, o := range got.Operations {
		by[o.Name] = o
	}
	where := func(o *apisv1.OperationBase) []interface{} {
		return []interface{}{o.Env, o.AppName, o.Project, o.SharedNamespace}
	}
	assert.Equal(t, []interface{}{"green", "till", "tills", false}, where(by["in-green"]))
	assert.Equal(t, []interface{}{"blue", "", "tills", true}, where(by["in-any"]),
		"an environment it can be reached through, and word that it may not be for that one")
	assert.Nil(t, by["in-green"].Status.Template, "a list leaves the template out")
	assert.Nil(t, by["in-green"].ManagedFields)
}

func TestAnUnreadableEnvironmentHidesNoOther(t *testing.T) {
	h := operationsHub(t, personMay{}, []string{"shop"},
		anOperation("shop", "in-prod", databaseOf("payments"), v2alpha1.OperationPhaseSucceeded),
		anOperation("shop-dev", "in-dev", databaseOf("payments"), v2alpha1.OperationPhaseSucceeded))
	h.unreadable["shop"] = true
	got, err := h.svc.ListOperations(signedInAs("niamh", ""), apisv1.ListOperationOptions{Project: "shop"})
	require.NoError(t, err)
	assert.Equal(t, []string{"in-dev"}, operationNames(got.Operations))
	assert.Equal(t, []string{"prod"}, got.Unreadable)
}

func TestOperationsAreReadAsThePerson(t *testing.T) {
	var readAs []string
	h := operationsHub(t, personMay{}, []string{"shop"}, anOperation("shop", "in-prod", databaseOf("payments"), v2alpha1.OperationPhaseSucceeded))
	h.svc.KubeClient = utils.NewAuthClient(interceptor.NewClient(h.cli, interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			u, _ := request.UserFrom(ctx)
			readAs = append(readAs, u.GetName(), u.GetGroups()[0])
			return c.List(ctx, list, opts...)
		},
	}))
	_, err := h.svc.ListOperations(signedInAs("niamh", ""), apisv1.ListOperationOptions{Project: "shop", Env: "prod"})
	require.NoError(t, err)
	assert.Equal(t, []string{"niamh", "kubevela:project:shop"}, readAs)
}

func TestWhatAPersonMayDo(t *testing.T) {
	suspended := func(op *v2alpha1.Operation) *v2alpha1.Operation {
		op.Status.Workflows = []v2alpha1.OperationWorkflowStatus{{Cluster: "local", Suspend: true}}
		return op
	}
	pending := func(op *v2alpha1.Operation) *v2alpha1.Operation {
		op.Status.Request = &v2alpha1.OperationRequest{Action: v2alpha1.OperationActionSuspend, By: "niamh"}
		return op
	}
	const (
		restart, resume, suspend = v2alpha1.OperationActionRestart, v2alpha1.OperationActionResume, v2alpha1.OperationActionSuspend
		terminate, approve       = v2alpha1.OperationActionTerminate, v2alpha1.OperationActionApprove
		running, held            = v2alpha1.OperationPhaseRunning, v2alpha1.OperationPhaseSuspended
		failed, finished         = v2alpha1.OperationPhaseFailed, v2alpha1.OperationPhaseSucceeded
	)
	type actions []v2alpha1.OperationAction
	for name, tc := range map[string]struct {
		op      *v2alpha1.Operation
		who     string
		rbac    personMay
		refuse  string
		want    actions
		refused string
	}{
		"a running one":                             {op: anOperation("shop", "op", nil, running), who: "niamh", want: actions{suspend, terminate}},
		"a failed one":                              {op: anOperation("shop", "op", nil, failed), who: "niamh", want: actions{restart}},
		"a finished one, which takes force":         {op: anOperation("shop", "op", nil, finished), who: "niamh", want: actions{restart}},
		"a suspended one":                           {op: suspended(anOperation("shop", "op", nil, held)), who: "niamh", want: actions{restart, resume, terminate}},
		"one waiting for approval, somebody else's": {op: awaitingApproval(anOperation("shop", "op", nil, held)), who: "oisin", want: actions{approve, restart, terminate}},
		"one waiting for approval, their own": {op: awaitingApproval(anOperation("shop", "op", nil, held)), who: "niamh", want: actions{restart, terminate},
			refused: "operation op was created by niamh, so somebody else must approve it"},
		"one already asked to do something":       {op: pending(anOperation("shop", "op", nil, running)), who: "niamh", want: actions{terminate}},
		"less what VelaUX's own roles leave out":  {op: anOperation("shop", "op", nil, running), who: "niamh", rbac: personMay{denied: map[string]bool{"terminate": true}}, want: actions{suspend}},
		"nothing, where KubeVela would refuse it": {op: anOperation("shop", "op", nil, running), who: "niamh", refuse: "spec.template: Forbidden: niamh may not invoke rotate"},
		"no approval, where KubeVela would refuse it": {op: awaitingApproval(anOperation("shop", "op", nil, held)), who: "oisin", refuse: "oisin may not approve rotate",
			refused: "oisin may not approve rotate"},
	} {
		for hub, unserved := range map[string]bool{"a hub that says": false, "a hub that has to be tried": true} {
			t.Run(name+"/"+hub, func(t *testing.T) {
				h := operationsHub(t, tc.rbac, []string{"shop"}, tc.op)
				h.unserved = unserved
				h.refuse[tc.who] = tc.refuse
				got, err := h.svc.DetailOperation(signedInAs(tc.who, "shop"), "", "prod", "op")
				require.NoError(t, err)
				assert.ElementsMatch(t, tc.want, got.May)
				assert.Equal(t, tc.refused, got.ApprovalRefused)
				assert.Equal(t, tc.who, got.You)
				if !unserved {
					assert.Empty(t, h.asked, "a hub that says is not tried")
				}
				for _, a := range h.asked {
					assert.True(t, a.dryRun, "finding out does nothing")
					assert.Equal(t, tc.who, a.by)
				}
			})
		}
	}
}

func TestDetailOperation(t *testing.T) {
	h := operationsHub(t, personMay{}, []string{"shop"},
		anOperation("shop", "op", databaseOf("payments"), v2alpha1.OperationPhaseSucceeded),
		anOperation("shared", "scales-op", databaseOf("scale"), v2alpha1.OperationPhaseSucceeded))

	got, err := h.svc.DetailOperation(signedInAs("niamh", "shop"), "payments", "prod", "op")
	require.NoError(t, err)
	assert.Equal(t, []string{"prod", "payments", "rotate"}, []string{got.Env, got.AppName, got.Status.Template.Name})

	for name, tc := range map[string]struct {
		project, app, env, op string
		want                  error
	}{
		"no such Operation":                                           {"shop", "", "prod", "gone", bcode.ErrOperationNotExist},
		"no such environment":                                         {"shop", "", "nowhere", "op", bcode.ErrOperationNotExist},
		"another application's":                                       {"shop", "web", "prod", "op", bcode.ErrOperationNotExist},
		"another project's, in a namespace of it":                     {"tills", "", "blue", "scales-op", bcode.ErrOperationNotExist},
		"an environment of a project the call was not authorized for": {"bank", "", "prod", "op", bcode.ErrProjectNotAuthorized},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := h.svc.DetailOperation(signedInAs("niamh", tc.project), tc.app, tc.env, tc.op)
			require.ErrorIs(t, err, tc.want)
		})
	}
}

func TestAMigrationItsApplicationHasDropped(t *testing.T) {
	waits := func(op string) *v1beta1.Application {
		app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "payments"}}
		app.Status.Services = []common.ApplicationComponentStatus{{Name: "db"}, {Name: "db", Migration: &common.ComponentMigrationStatus{Operation: op}}}
		return app
	}
	for name, tc := range map[string]struct {
		app   *v1beta1.Application
		phase v2alpha1.OperationPhase
		want  bool
	}{
		"its application waits for it":      {waits("op"), v2alpha1.OperationPhaseFailed, false},
		"its application waits for another": {waits("op-2"), v2alpha1.OperationPhaseFailed, true},
		"its application is gone":           {nil, v2alpha1.OperationPhaseCancelled, true},
		"it is still going":                 {waits(""), v2alpha1.OperationPhaseSuspended, false},
		"it is done":                        {waits(""), v2alpha1.OperationPhaseSucceeded, false},
	} {
		t.Run(name, func(t *testing.T) {
			op := anOperation("shop", "op", databaseOf("payments"), tc.phase)
			op.Spec.Migration = &v2alpha1.OperationMove{From: "aws/bucket", To: "gcp/bucket"}
			objs := []client.Object{op}
			if tc.app != nil {
				objs = append(objs, tc.app)
			}
			h := operationsHub(t, personMay{}, []string{"shop"}, objs...)
			if tc.want {
				h.refuse["niamh"] = "status.request: Forbidden: db is no longer to be migrated to gcp/bucket: Application payments has it as aws/bucket"
			}
			got, err := h.svc.DetailOperation(signedInAs("niamh", "shop"), "payments", "prod", "op")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.Dropped)
			if tc.want {
				assert.NotContains(t, got.May, v2alpha1.OperationActionRestart)
			} else if tc.phase == v2alpha1.OperationPhaseFailed {
				assert.Contains(t, got.May, v2alpha1.OperationActionRestart)
			}
		})
	}
}

func TestAnOperationsLoops(t *testing.T) {
	step := func(name string, phase workflowv1alpha1.WorkflowStepPhase) workflowv1alpha1.StepStatus {
		return workflowv1alpha1.StepStatus{ID: name + "-id", Name: name, Phase: phase}
	}
	loop := wfTypesv1alpha1.WorkflowStep{
		WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: "save", Type: "step-group"},
		SubSteps:         []wfTypesv1alpha1.WorkflowStepBase{{Name: "dump", Type: "read"}, {Name: "check", Type: "read"}},
		ForEach:          &wfTypesv1alpha1.ForEach{Mode: workflowv1alpha1.WorkflowModeDAG, Key: []string{"name"}, Items: &apiextensionsv1.JSON{Raw: []byte(`"$(params.dbs)"`)}},
	}
	op := anOperation("shop", "op", nil, v2alpha1.OperationPhaseRunning)
	op.Status.Template.Spec.Workflow.Steps = []wfTypesv1alpha1.WorkflowStep{loop, {WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: "tell"}}}
	op.Status.Workflows = []v2alpha1.OperationWorkflowStatus{{
		Cluster: "local", ContextBackend: &corev1.ObjectReference{Name: "workflow-op-context"},
		Steps: []v2alpha1.OperationWorkflowStepStatus{{WorkflowStepStatus: workflowv1alpha1.WorkflowStepStatus{
			StepStatus:     step("save", workflowv1alpha1.WorkflowStepPhaseRunning),
			SubStepsStatus: []workflowv1alpha1.StepStatus{step("save-orders-dump", workflowv1alpha1.WorkflowStepPhaseSucceeded), step("save-users-check", workflowv1alpha1.WorkflowStepPhaseRunning)},
		}}},
	}, {Cluster: "eu"}}
	kept := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "workflow-op-context"}, Data: map[string]string{
		"save-id.for-each-items": `[{"name":"orders"},{"name":"users"}]`, "save-id.for-each-keys": `["orders","users"]`,
	}}

	h := operationsHub(t, personMay{}, []string{"shop"}, op, kept)
	got, err := h.svc.DetailOperation(signedInAs("niamh", "shop"), "", "prod", "op")
	require.NoError(t, err)
	save := got.Loops["local"]["save"]
	assert.Equal(t, workflowv1alpha1.WorkflowModeDAG, save.Mode)
	assert.Equal(t, []string{"orders", "users"}, save.Labels)
	assert.Len(t, save.Items, 2)
	assert.Equal(t, map[string]int{"save-orders-dump": 0, "save-users-check": 1}, save.Iterations)
	assert.Empty(t, got.Loops["eu"]["save"].Items, "a loop not reached has no items yet")
	assert.NotContains(t, got.Loops["local"], "tell")

	op.Status.Template.Spec.Workflow.Steps[0].ForEach.Key = nil
	op.Status.Workflows[0].Steps[0].SubStepsStatus[0].Name, op.Status.Workflows[0].Steps[0].SubStepsStatus[1].Name = "save-0-dump", "save-1-check"
	op.ResourceVersion = ""
	h = operationsHub(t, personMay{}, []string{"shop"}, op)
	got, err = h.svc.DetailOperation(signedInAs("niamh", "shop"), "", "prod", "op")
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"save-0-dump": 0, "save-1-check": 1}, got.Loops["local"]["save"].Iterations,
		"passes show by number once the context is gone")
}

func TestAnActionIsAskedForAsThePerson(t *testing.T) {
	const running, held = v2alpha1.OperationPhaseRunning, v2alpha1.OperationPhaseSuspended
	suspended := anOperation("shop", "op", nil, held)
	suspended.Status.Workflows = []v2alpha1.OperationWorkflowStatus{{Cluster: "local", Suspend: true}}
	// What an earlier request said must not carry over into the next.
	left := anOperation("shop", "op", nil, running)
	left.Status.Request = &v2alpha1.OperationRequest{Action: v2alpha1.OperationActionRestart, By: "conor", Step: "dump", Force: true, Only: true}

	for name, tc := range map[string]struct {
		op      *v2alpha1.Operation
		who     string
		ask     v2alpha1.OperationRequest
		refuse  string
		refused string
	}{
		"approve":   {op: awaitingApproval(anOperation("shop", "op", nil, held)), who: "oisin", ask: v2alpha1.OperationRequest{Action: v2alpha1.OperationActionApprove}},
		"resume":    {op: suspended, who: "niamh", ask: v2alpha1.OperationRequest{Action: v2alpha1.OperationActionResume}},
		"suspend":   {op: anOperation("shop", "op", nil, running), who: "niamh", ask: v2alpha1.OperationRequest{Action: v2alpha1.OperationActionSuspend}},
		"terminate": {op: left, who: "niamh", ask: v2alpha1.OperationRequest{Action: v2alpha1.OperationActionTerminate}},
		"nobody's own approval": {op: awaitingApproval(anOperation("shop", "op", nil, held)), who: "niamh", ask: v2alpha1.OperationRequest{Action: v2alpha1.OperationActionApprove},
			refused: "operation op was created by niamh, so somebody else must approve it"},
		"nothing KubeVela won't let them do": {op: anOperation("shop", "op", nil, running), who: "niamh", ask: v2alpha1.OperationRequest{Action: v2alpha1.OperationActionSuspend},
			refuse: "niamh may not operate on payments", refused: "niamh may not operate on payments"},
	} {
		t.Run(name, func(t *testing.T) {
			h := operationsHub(t, personMay{}, nil, tc.op.DeepCopy())
			h.refuse[tc.who] = tc.refuse
			// A name in the request is KubeVela's to write, not the caller's.
			tc.ask.By = "somebody-else"
			got, err := h.svc.ActOnOperation(signedInAs(tc.who, "shop"), "", "prod", "op", tc.ask)
			require.NotEmpty(t, h.asked)
			assert.False(t, h.asked[0].dryRun)
			assert.Equal(t, tc.who, h.asked[0].by)
			if tc.refused != "" {
				var b *bcode.Bcode
				require.ErrorAs(t, err, &b)
				assert.Equal(t, bcode.ErrOperationRefused.BusinessCode, b.BusinessCode)
				assert.Equal(t, tc.refused, b.Message)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "op", got.Name)
			assert.Equal(t, v2alpha1.OperationRequest{Action: tc.ask.Action}, h.asked[0].request, "nothing but the action, with the name left to KubeVela")
		})
	}
	t.Run("not on another application's", func(t *testing.T) {
		h := operationsHub(t, personMay{}, nil, anOperation("shop", "op", databaseOf("payments"), running))
		_, err := h.svc.ActOnOperation(signedInAs("niamh", "shop"), "web", "prod", "op", v2alpha1.OperationRequest{Action: v2alpha1.OperationActionTerminate})
		require.ErrorIs(t, err, bcode.ErrOperationNotExist)
		assert.Empty(t, h.asked)
	})
}

// ranOperation is one whose steps dump, load and tell have come to these phases in each cluster.
func ranOperation(phase v2alpha1.OperationPhase, clusters map[string][]workflowv1alpha1.WorkflowStepPhase) *v2alpha1.Operation {
	op := anOperation("shop", "op", nil, phase)
	op.Spec.Clusters = nil
	names := []string{"dump", "load", "tell"}
	for _, n := range names {
		op.Status.Template.Spec.Workflow.Steps = append(op.Status.Template.Spec.Workflow.Steps, wfTypesv1alpha1.WorkflowStep{WorkflowStepBase: wfTypesv1alpha1.WorkflowStepBase{Name: n, Type: n}})
	}
	for _, cluster := range []string{"eu", "us"} {
		phases, ok := clusters[cluster]
		if !ok {
			continue
		}
		op.Spec.Clusters = append(op.Spec.Clusters, cluster)
		w := v2alpha1.OperationWorkflowStatus{Cluster: cluster, Phase: workflowv1alpha1.WorkflowStateSucceeded}
		for i, p := range phases {
			if p == workflowv1alpha1.WorkflowStepPhaseFailed {
				w.Phase = workflowv1alpha1.WorkflowStateFailed
			}
			w.Steps = append(w.Steps, v2alpha1.OperationWorkflowStepStatus{WorkflowStepStatus: workflowv1alpha1.WorkflowStepStatus{
				StepStatus: workflowv1alpha1.StepStatus{ID: names[i], Name: names[i], Type: names[i], Phase: p}}})
		}
		op.Status.Workflows = append(op.Status.Workflows, w)
	}
	return op
}

func TestCheckRestart(t *testing.T) {
	const ok, bad, skipped = workflowv1alpha1.WorkflowStepPhaseSucceeded, workflowv1alpha1.WorkflowStepPhaseFailed, workflowv1alpha1.WorkflowStepPhaseSkipped
	type phases = map[string][]workflowv1alpha1.WorkflowStepPhase
	failed := func() *v2alpha1.Operation {
		return ranOperation(v2alpha1.OperationPhaseFailed, phases{"eu": {ok, bad, skipped}})
	}
	for name, tc := range map[string]struct {
		op         *v2alpha1.Operation
		ask        v2alpha1.OperationRequest
		repeatable []string
		refuse     string
		want       apisv1.RestartCheck
	}{
		"goes ahead where every step may run twice": {op: failed(), repeatable: []string{"dump", "load"}},
		"needs force where one may not": {op: failed(), repeatable: []string{"dump"},
			want: apisv1.RestartCheck{NeedsForce: true, Reason: "restarting operation op needs force: this runs load again, and no definition says that is safe (idempotent: true)",
				Causes: []apisv1.OperationCause{{Type: "OperationStepNotRepeatable", Cluster: "eu", Step: "load", Message: "no definition says step load is safe to run again"}}}},
		"every cause of needing force": {op: ranOperation(v2alpha1.OperationPhaseSucceeded, phases{"eu": {ok, ok, ok}}), repeatable: []string{"dump", "load"},
			want: apisv1.RestartCheck{NeedsForce: true, Reason: "restarting operation op needs force: it has Succeeded; this runs tell again, and no definition says that is safe (idempotent: true)",
				Causes: []apisv1.OperationCause{
					{Type: "OperationSucceeded", Cluster: "eu", Message: "it has Succeeded"},
					{Type: "OperationStepNotRepeatable", Cluster: "eu", Step: "tell", Message: "no definition says step tell is safe to run again"},
				}}},
		"a step that can't run alone": {op: failed(), ask: v2alpha1.OperationRequest{Step: "load", Only: true}, repeatable: []string{"dump", "load", "tell"},
			want: apisv1.RestartCheck{Refused: "operation op cannot run step load alone in cluster eu: tell was skipped when it failed. Restart from it instead",
				Causes: []apisv1.OperationCause{{Type: "OperationStepNotAlone", Cluster: "eu", Step: "tell", Message: "tell was skipped when it failed"}}}},
		"a step never reached": {op: failed(), ask: v2alpha1.OperationRequest{Step: "nope"},
			want: apisv1.RestartCheck{Refused: "operation op has run no step nope"}},
		"somebody KubeVela won't let": {op: failed(), refuse: "niamh may not invoke rotate", want: apisv1.RestartCheck{Refused: "niamh may not invoke rotate"}},
	} {
		for hub, unserved := range map[string]bool{"a hub that says": false, "a hub that has to be tried": true} {
			t.Run(name+"/"+hub, func(t *testing.T) {
				h := operationsHub(t, personMay{}, nil, tc.op)
				h.unserved = unserved
				h.refuse["niamh"] = tc.refuse
				for _, r := range tc.repeatable {
					h.repeatable[r] = true
				}
				got, err := h.svc.CheckRestart(signedInAs("niamh", "shop"), "", "prod", "op", tc.ask)
				require.NoError(t, err)
				assert.Equal(t, tc.want, *got)
				if !unserved {
					assert.Empty(t, h.asked, "a hub that says is not tried")
				}
				for _, a := range h.asked {
					assert.True(t, a.dryRun, "checking restarts nothing")
					assert.Equal(t, v2alpha1.OperationActionRestart, a.request.Action)
					assert.Equal(t, tc.ask.Only, a.request.Only)
				}
			})
		}
	}
}

func TestCausesOf(t *testing.T) {
	assert.Empty(t, causesOf(denied("no")), "an older KubeVela gives none")
	assert.Empty(t, causesOf(errors.New("no")))
	assert.Equal(t, []apisv1.OperationCause{{Type: "OperationSucceeded", Cluster: "eu-1.dev"}, {Type: "FieldValueInvalid", Message: "it says"}},
		causesOf(denied("no", oamoperation.ClusterCause(oamoperation.CauseSucceeded, "eu-1.dev", ""), metav1.StatusCause{Type: "FieldValueInvalid", Field: "spec.clusters[0]", Message: "it says"})))
}
