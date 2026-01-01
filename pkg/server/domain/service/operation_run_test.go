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
	"slices"
	"strings"
	"testing"

	"cuelang.org/go/cue/cuecontext"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	k8sschema "k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/endpoints/request"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	paramschema "github.com/oam-dev/kubevela/pkg/schema"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// runHub is an operationHub that serves KubeVela's views too, and admits the Operations created in it.
type runHub struct {
	*operationHub
	// templates and destinations are the views of each namespace.
	templates    map[string][]views.OperationTemplate
	destinations map[string][]views.Destination
	viewErr      map[string]error
	// refusal is what KubeVela says to an Operation, if it refuses it.
	refusal error
	created []*v2alpha1.Operation
	askedBy []string
	dryRuns int
	// editors are the people and groups that may see and change what is in vela-system, and denies what KubeVela says to an
	// Application there.
	editors map[string]bool
	denies  string
	// blind has nobody see what is in vela-system, though editors may write there.
	blind bool
	// grants are the writes of Applications, each as <person>[ (dry run)].
	grants []string
	// before runs ahead of each write of an Application that isn't a dry run.
	before func()
}

// system is why whoever ctx acts as may not touch obj, if it is in vela-system and they are no editor.
func (h *runHub) system(ctx context.Context, namespace string) error {
	u, ok := request.UserFrom(ctx)
	if namespace != "vela-system" || h.editors == nil {
		return nil
	}
	if ok && u != nil && (h.editors[u.GetName()] || slices.ContainsFunc(u.GetGroups(), func(g string) bool { return h.editors[g] })) {
		return nil
	}
	return apierrors.NewForbidden(k8sschema.GroupResource{Group: "core.oam.dev", Resource: "applications"}, "", errors.New("no"))
}

func (h *runHub) granting(ctx context.Context, obj client.Object, dryRun []string) error {
	u, _ := request.UserFrom(ctx)
	who := u.GetName()
	if len(dryRun) > 0 {
		who += " (dry run)"
	} else if h.before != nil {
		h.before()
	}
	h.grants = append(h.grants, who)
	if err := h.system(ctx, obj.GetNamespace()); err != nil {
		return err
	}
	if h.denies != "" {
		return denied(h.denies)
	}
	return nil
}

func rawOf(t *testing.T, v interface{}) *runtime.RawExtension {
	raw, err := json.Marshal(v)
	require.NoError(t, err)
	return &runtime.RawExtension{Raw: raw}
}

func asUnstructured(v interface{}) unstructured.Unstructured {
	raw, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	u := unstructured.Unstructured{}
	if err := json.Unmarshal(raw, &u.Object); err != nil {
		panic(err)
	}
	return u
}

func runnableHub(t *testing.T, objs ...client.Object) *runHub {
	h := &runHub{operationHub: operationsHub(t, personMay{}, []string{"shop"}, objs...), templates: map[string][]views.OperationTemplate{},
		destinations: map[string][]views.Destination{}, viewErr: map[string]error{}}
	h.svc.KubeClient = utils.NewAuthClient(h.reviews(interceptor.NewClient(h.cli, interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			l, ok := list.(*unstructured.UnstructuredList)
			if !ok {
				return c.List(ctx, list, opts...)
			}
			ns := (&client.ListOptions{}).ApplyOptions(opts).Namespace
			if u, ok := request.UserFrom(ctx); ok {
				h.askedBy = append(h.askedBy, u.GetName())
			}
			if err := h.viewErr[l.GetKind()+"/"+ns]; err != nil {
				return err
			}
			switch l.GetKind() {
			case "OperationTemplateList":
				for _, v := range h.templates[ns] {
					l.Items = append(l.Items, asUnstructured(v))
				}
			case "DestinationList":
				for _, v := range h.destinations[ns] {
					l.Items = append(l.Items, asUnstructured(v))
				}
			}
			return nil
		},
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
			u, ok := obj.(*unstructured.Unstructured)
			if !ok {
				if h.blind && key.Namespace == "vela-system" {
					return apierrors.NewForbidden(k8sschema.GroupResource{Group: "core.oam.dev", Resource: "applications"}, key.Name, errors.New("no"))
				}
				if err := h.system(ctx, key.Namespace); err != nil {
					return err
				}
				return c.Get(ctx, key, obj, opts...)
			}
			for _, v := range h.templates[key.Namespace] {
				if v.Name == key.Name {
					*u = asUnstructured(v)
					return nil
				}
			}
			return apierrors.NewNotFound(k8sschema.GroupResource{Resource: "operationtemplates"}, key.Name)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if err := h.granting(ctx, obj, (&client.PatchOptions{}).ApplyOptions(opts).DryRun); err != nil {
				return err
			}
			return c.Patch(ctx, obj, patch, opts...)
		},
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if app, ok := obj.(*v1beta1.Application); ok {
				if err := h.granting(ctx, app, (&client.CreateOptions{}).ApplyOptions(opts).DryRun); err != nil {
					return err
				}
				return c.Create(ctx, app, opts...)
			}
			u, _ := request.UserFrom(ctx)
			h.askedBy = append(h.askedBy, u.GetName())
			if len((&client.CreateOptions{}).ApplyOptions(opts).DryRun) > 0 {
				h.dryRuns++
			}
			if h.refusal != nil {
				return h.refusal
			}
			op := obj.(*v2alpha1.Operation)
			h.created = append(h.created, op.DeepCopy())
			if len(op.Spec.Clusters) == 0 {
				op.Spec.Clusters = []string{"eu-central-1", "eu-west-1"}
			}
			return nil
		},
	})))
	return h
}

func offeredTemplate(t *testing.T, name string, attach v2alpha1.OperationAttach) views.OperationTemplate {
	return views.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Name: "vela-system." + name},
		Spec: views.OperationTemplateSpec{Home: "vela-system", Name: name, Attach: rawOf(t, attach), Impact: "safe"}}
}

func deployedPayments(ns string) *v1beta1.Application {
	return &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: "payments", Labels: map[string]string{"tier": "gold"}},
		Spec: v1beta1.ApplicationSpec{Components: []common.ApplicationComponent{{Name: "db", Type: "postgres"}, {Name: "web", Type: "webservice"}}},
		Status: common.AppStatus{Services: []common.ApplicationComponentStatus{
			{Name: "db", Cluster: "eu-west-1"}, {Name: "db", Cluster: "eu-central-1"}, {Name: "web", Cluster: "eu-west-1"}, {Name: "web"}}}}
}

var paymentsApp = &model.Application{Name: "payments", Project: "shop"}

func TestListOperationTemplates(t *testing.T) {
	h := runnableHub(t, deployedPayments("shop"), deployedPayments("shop-dev"))
	two := offeredTemplate(t, "failover", v2alpha1.OperationAttach{Scope: "Application"})
	two.Spec.Impact, two.Spec.StartDelay, two.Spec.SuspendTargetReconciliation = "irreversible", "1m30s", true
	two.Spec.Approval = rawOf(t, v2alpha1.OperationApproval{Count: ptr.To[int32](2), Before: "promote"})
	h.templates["shop"] = []views.OperationTemplate{
		offeredTemplate(t, "rotate", v2alpha1.OperationAttach{Scope: "Component", AllowedComponentTypes: []string{"postgres"}}),
		two,
		offeredTemplate(t, "silver", v2alpha1.OperationAttach{Scope: "Application", Selector: &metav1.LabelSelector{MatchLabels: map[string]string{"tier": "silver"}}}),
		offeredTemplate(t, "move", v2alpha1.OperationAttach{Scope: "Component", Hook: &v2alpha1.OperationHook{Migrate: &v2alpha1.OperationMigration{From: "a", To: "b"}}}),
		offeredTemplate(t, "leave", v2alpha1.OperationAttach{Scope: "Tenant", Hook: &v2alpha1.OperationHook{Remove: &v2alpha1.OperationRemoval{}}}),
		offeredTemplate(t, "tidy", v2alpha1.OperationAttach{Scope: "None"}),
	}
	h.templates["shop-dev"] = []views.OperationTemplate{offeredTemplate(t, "any", v2alpha1.OperationAttach{Scope: "Component"})}

	got, err := h.svc.ListOperationTemplates(signedInAs("niamh", "shop"), paymentsApp)
	require.NoError(t, err)
	assert.Empty(t, got.Unreadable)
	found := map[string][]apisv1.OperationTemplateTarget{}
	for _, o := range got.Templates {
		found[o.Env+"/"+o.Name] = o.Targets
	}
	assert.Equal(t, map[string][]apisv1.OperationTemplateTarget{
		"prod/rotate":   {{Component: "db", Type: "postgres"}},
		"prod/failover": {{}},
		"dev/any":       {{Component: "db", Type: "postgres"}, {Component: "web", Type: "webservice"}},
	}, found, "only those that fit the application, and none that nobody may run")
	assert.Equal(t, []string{"niamh", "niamh"}, h.askedBy)
	for _, o := range got.Templates {
		if o.Name == "failover" {
			assert.Equal(t, "vela-system.failover", o.ID)
			assert.Equal(t, int32(2), *o.Approval.Count)
			assert.Equal(t, "1m30s", o.StartDelay)
			assert.True(t, o.SuspendTargetReconciliation)
		}
	}
}

func TestOperationTemplatesOfAnEnvironmentThatGivesNone(t *testing.T) {
	forbidden := apierrors.NewForbidden(k8sschema.GroupResource{Resource: "operationtemplates"}, "", nil)
	for name, tc := range map[string]struct {
		objs       []client.Object
		err        error
		unreadable []string
	}{
		"not deployed":           {},
		"a hub with no views":    {objs: []client.Object{deployedPayments("shop")}, err: &meta.NoKindMatchError{}},
		"one that can't be read": {objs: []client.Object{deployedPayments("shop")}, err: forbidden, unreadable: []string{"prod"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := runnableHub(t, tc.objs...)
			h.viewErr["OperationTemplateList/shop"] = tc.err
			got, err := h.svc.ListOperationTemplates(signedInAs("niamh", "shop"), paymentsApp)
			require.NoError(t, err)
			assert.Equal(t, []*apisv1.OperationTemplateBase{}, got.Templates)
			assert.Equal(t, tc.unreadable, got.Unreadable)
		})
	}
}

func TestDetailOperationTemplate(t *testing.T) {
	h := runnableHub(t, deployedPayments("shop"))
	form, err := paramschema.ParseValueToSchema(cuecontext.New().CompileString(`parameter: {
	// +usage=The version to move to
	version: string
	keep:    *3 | int
	region:  *"eu" | "us"
	note?:   string
}`))
	require.NoError(t, err)
	raw, err := form.MarshalJSON()
	require.NoError(t, err)
	upgrade := offeredTemplate(t, "upgrade", v2alpha1.OperationAttach{Scope: "Component", AllowedComponentTypes: []string{"postgres"}})
	upgrade.Spec.Schema = &runtime.RawExtension{Raw: raw}
	upgrade.Spec.Parameters = []views.OperationParameter{{Name: "version", Required: true}, {Name: "keep"}, {Name: "region"}, {Name: "note"}}
	upgrade.Spec.Steps = []views.OperationTemplateStep{{Name: "snapshot", Impact: "safe"}, {Name: "group", Parallel: true, Steps: []views.OperationTemplateStep{{Name: "swap", Impact: "irreversible"}}}}
	upgrade.Spec.Parallel = true
	h.templates["shop"] = []views.OperationTemplate{upgrade, offeredTemplate(t, "once", v2alpha1.OperationAttach{Scope: "Application", RunOnce: true})}
	h.destinations["shop"] = []views.Destination{
		{Spec: views.DestinationSpec{Cluster: "eu-west-1", Env: "shop", Alias: "Dublin", Labels: map[string]string{"region": "west"}}},
		{Spec: views.DestinationSpec{Cluster: "us-east-1", Env: "shop"}},
	}
	ctx := signedInAs("niamh", "shop")

	got, err := h.svc.DetailOperationTemplate(ctx, paymentsApp, "prod", "vela-system.upgrade", "db")
	require.NoError(t, err)
	required := map[string]bool{}
	for _, p := range got.UISchema {
		required[p.JSONKey] = p.Validate.Required
		if p.JSONKey == "region" {
			assert.Equal(t, "eu", p.Validate.DefaultValue)
			assert.Len(t, p.Validate.Options, 2)
		}
	}
	assert.Equal(t, map[string]bool{"version": true, "keep": false, "region": false, "note": false}, required)
	assert.Equal(t, "swap", got.Steps[1].Steps[0].Name)
	assert.True(t, got.Parallel)
	assert.True(t, got.Steps[1].Parallel)
	assert.Equal(t, []apisv1.OperationCluster{{Name: "eu-central-1"}, {Name: "eu-west-1", Alias: "Dublin", Labels: map[string]string{"region": "west"}}}, got.Clusters,
		"those the component is in, and only the labels KubeVela shows")

	got, err = h.svc.DetailOperationTemplate(ctx, paymentsApp, "prod", "vela-system.once", "")
	require.NoError(t, err)
	assert.Empty(t, got.Clusters, "it runs on the hub")

	h.viewErr["DestinationList/shop"] = &meta.NoKindMatchError{}
	got, err = h.svc.DetailOperationTemplate(ctx, paymentsApp, "prod", "vela-system.upgrade", "db")
	require.NoError(t, err)
	assert.Equal(t, []apisv1.OperationCluster{{Name: "eu-central-1"}, {Name: "eu-west-1"}}, got.Clusters)

	for name, at := range map[string][3]string{
		"one they may not run":                {"prod", "vela-system.secret", "db"},
		"one that doesn't fit":                {"prod", "vela-system.upgrade", "web"},
		"another project's environment":       {"bank-prod", "vela-system.upgrade", "db"},
		"an environment it isn't deployed to": {"dev", "vela-system.upgrade", "db"},
	} {
		_, err := h.svc.DetailOperationTemplate(ctx, paymentsApp, at[0], at[1], at[2])
		assert.ErrorIs(t, err, bcode.ErrOperationTemplateNotExist, name)
	}
}

func TestRunOperation(t *testing.T) {
	h := runnableHub(t, deployedPayments("shop"))
	ctx := signedInAs("niamh", "shop")
	got, err := h.svc.RunOperation(ctx, paymentsApp, apisv1.RunOperationRequest{Env: "prod", Template: "rotate", Component: "db", Clusters: []string{"eu-west-1"},
		Parameters: map[string]interface{}{"keep": 3}, TTLSeconds: ptr.To[int32](0), DeleteFailed: true})
	require.NoError(t, err)
	assert.Regexp(t, `^rotate-db-\d{8}-[0-9a-f]{4}$`, got.Name)
	assert.Equal(t, "payments", got.AppName)
	require.Len(t, h.created, 1)
	op := h.created[0]
	assert.Equal(t, "shop", op.Namespace)
	assert.Nil(t, op.Spec.Invoker, "KubeVela writes who asked")
	assert.Equal(t, databaseOf("payments"), op.Spec.Target)
	assert.Equal(t, []string{"eu-west-1"}, op.Spec.Clusters)
	assert.JSONEq(t, `{"keep":3}`, string(op.Spec.Parameters.Raw))
	assert.Equal(t, &v2alpha1.OperationRetention{TTLSecondsAfterFinished: ptr.To[int32](0), OnFailure: "Delete"}, op.Spec.Retention)
	assert.Equal(t, []string{"niamh"}, h.askedBy)

	_, err = h.svc.RunOperation(ctx, paymentsApp, apisv1.RunOperationRequest{Env: "prod", Template: "failover"})
	require.NoError(t, err)
	assert.Equal(t, v2alpha1.OperationSpec{Template: "failover", Target: &v2alpha1.OperationTarget{Kind: "Application", Name: "payments"}}, h.created[1].Spec,
		"what is left out is KubeVela's to settle")
	assert.Zero(t, h.dryRuns)

	h.refusal = denied("spec.target: Forbidden: niamh may not operate on Application payments in shop")
	_, err = h.svc.RunOperation(ctx, paymentsApp, apisv1.RunOperationRequest{Env: "prod", Template: "failover"})
	var refused *bcode.Bcode
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, bcode.ErrOperationRefused.BusinessCode, refused.BusinessCode)
	assert.Equal(t, "niamh may not operate on Application payments in shop", refused.Message)

	_, err = h.svc.RunOperation(ctx, paymentsApp, apisv1.RunOperationRequest{Env: "bank-prod", Template: "failover"})
	assert.ErrorIs(t, err, bcode.ErrOperationTemplateNotExist, "another project's environment")
}

func TestCheckOperation(t *testing.T) {
	const lacks = "spec.template: Forbidden: OperationTemplate vela-system/upgrade runs as system:serviceaccount:vela-system:db-operator, which may not in shop: patch secrets, create jobs.batch"
	may := func(access string) metav1.StatusCause {
		return metav1.StatusCause{Type: oamoperation.CauseLacksAccess, Field: "spec.template", Message: access}
	}
	for name, tc := range map[string]struct {
		refusal error
		want    apisv1.OperationCheck
	}{
		"goes ahead": {want: apisv1.OperationCheck{Clusters: []string{"eu-central-1", "eu-west-1"}}},
		"its parameters": {refusal: denied("spec.parameters: Invalid value: parameter.version: incomplete value string"),
			want: apisv1.OperationCheck{Refused: "parameter.version: incomplete value string", OnlyParameters: true}},
		"more than its parameters": {refusal: denied("[spec.parameters: Invalid value: version is missing, spec.clusters[0]: Forbidden: db is not in cluster x]"),
			want: apisv1.OperationCheck{Refused: "[version is missing, db is not in cluster x]"}},
		"a template that is not there for them, which the API server quotes": {refusal: denied(`spec.template: Not found: "no OperationTemplate rotate in shop or vela-system"`),
			want: apisv1.OperationCheck{Refused: "no OperationTemplate rotate in shop or vela-system"}},
		"what its account may not do": {refusal: denied(lacks, may("patch secrets"), may("create jobs.batch")),
			want: apisv1.OperationCheck{Refused: strings.TrimPrefix(lacks, "spec.template: Forbidden: "),
				Lacks: &apisv1.OperationLacks{RunsAs: "system:serviceaccount:vela-system:db-operator", Namespace: "shop", Access: []string{"patch secrets", "create jobs.batch"}}}},
		"what its account may not do, in a sentence that reads another way": {refusal: denied("it may not", may("patch secrets")),
			want: apisv1.OperationCheck{Refused: "it may not", Lacks: &apisv1.OperationLacks{Access: []string{"patch secrets"}}}},
		"what its account may not do, with no causes": {refusal: denied(lacks), want: apisv1.OperationCheck{Refused: strings.TrimPrefix(lacks, "spec.template: Forbidden: ")}},
	} {
		t.Run(name, func(t *testing.T) {
			h := runnableHub(t, deployedPayments("shop"))
			h.refusal = tc.refusal
			got, err := h.svc.CheckOperation(signedInAs("niamh", "shop"), paymentsApp, apisv1.RunOperationRequest{Env: "prod", Template: "rotate", Component: "db"})
			require.NoError(t, err)
			assert.Equal(t, tc.want, *got)
			assert.Equal(t, 1, h.dryRuns, "nothing is created")
		})
	}
	h := runnableHub(t)
	h.refusal = apierrors.NewInternalError(assert.AnError)
	_, err := h.svc.CheckOperation(signedInAs("niamh", "shop"), paymentsApp, apisv1.RunOperationRequest{Env: "prod", Template: "rotate"})
	assert.Error(t, err, "KubeVela not answering is not a refusal")
}
