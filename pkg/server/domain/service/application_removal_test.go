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
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	oamv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/condition"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

type prodOnly struct{ EnvService }

func (prodOnly) GetEnv(context.Context, string) (*model.Env, error) {
	return &model.Env{Name: "prod", Namespace: "shop"}, nil
}

type prodBinding struct{ EnvBindingService }

func (prodBinding) GetEnvBinding(context.Context, *model.Application, string) (*model.EnvBinding, error) {
	return &model.EnvBinding{Name: "prod", AppDeployName: "store"}, nil
}

func lastBackup() *v2alpha1.OperationTemplate {
	tmpl := &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "last-backup"}}
	tmpl.Spec.Attach = v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeApplication, RequiredComponentTypes: []string{"postgres"},
		Hook: &v2alpha1.OperationHook{Remove: &v2alpha1.OperationRemoval{}}}
	tmpl.Spec.Workflow.Steps = []oamv1alpha1.WorkflowStep{{WorkflowStepBase: oamv1alpha1.WorkflowStepBase{
		Name: "remove", Type: oamoperation.RemoveStepType, Meta: &oamv1alpha1.WorkflowStepMeta{Alias: "Remove the store"}}}}
	return tmpl
}

func TestAnApplicationsStatusSaysWhatRunsBeforeItsRemovalAndHowThatStands(t *testing.T) {
	op := oamoperation.NewRemoval("", v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetApplication, Name: "store"}, v2alpha1.OperationRemoved{UID: "uid-1"}).Name
	for name, tc := range map[string]struct {
		component, reason, message string
		deleted                    bool
		hook                       *apis.RemovalHook
		want                       *apis.Removal
	}{
		"one with a hook":                   {component: "postgres", hook: &apis.RemovalHook{Template: "last-backup", Step: "Remove the store"}},
		"one with none":                     {component: "webservice"},
		"one KubeVela has yet to look at":   {component: "postgres", deleted: true, want: &apis.Removal{State: "Going"}},
		"one whose Operation can't be made": {component: "postgres", deleted: true, reason: kvtenancy.RemovalOperationRefused, message: "two templates", want: &apis.Removal{State: "Waiting", Reason: "two templates"}},
		"one whose Operation runs":          {component: "postgres", deleted: true, reason: kvtenancy.RemovalWaitingForOperation, want: &apis.Removal{State: "Running", Operation: op, CanOpen: true}},
		"one that failed":                   {component: "postgres", deleted: true, reason: kvtenancy.RemovalOperationFailed, want: &apis.Removal{State: "Failed", Operation: op, CanOpen: true}},
	} {
		t.Run(name, func(t *testing.T) {
			app := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "store", UID: "uid-1"}}
			app.Spec.Components = []common.ApplicationComponent{{Name: "db", Type: tc.component}}
			app.Generation, app.Annotations = 2, map[string]string{model.AnnotationDeployedGeneration: "1"}
			if tc.deleted {
				app.Finalizers, app.DeletionTimestamp = []string{"test/held"}, &metav1.Time{Time: metav1.Now().Rfc3339Copy().Time}
			}
			if tc.reason != "" {
				app.Status.Conditions = []condition.Condition{{Type: kvtenancy.ConditionRemovalHeld, Status: corev1.ConditionTrue, Reason: condition.ConditionReason(tc.reason), Message: tc.message}}
			}
			svc := &applicationServiceImpl{KubeClient: addonHub(app, lastBackup()), EnvService: prodOnly{}, EnvBindingService: prodBinding{}}
			got, err := svc.GetApplicationStatus(context.Background(), &model.Application{Name: "store"}, "prod")
			require.NoError(t, err)
			assert.Equal(t, tc.hook, got.RemovalHook)
			assert.Equal(t, !tc.deleted, got.ChangedOutsideVelaUX, "its deletion is no change to deploy")
			if tc.want == nil {
				require.Nil(t, got.Removal)
				return
			}
			require.NotNil(t, got.Removal)
			require.False(t, got.Removal.Deleted.IsZero())
			got.Removal.Deleted = tc.want.Deleted
			assert.Equal(t, tc.want, got.Removal)
			assert.Equal(t, common.ApplicationDeleting, got.Phase)
		})
	}
}

func TestTheOperationThatRemovesAnApplicationIsInItsEnvironment(t *testing.T) {
	removal := func(kind v2alpha1.OperationTargetKind, removed v2alpha1.OperationRemoved) *v2alpha1.Operation {
		op := oamoperation.NewRemoval("last-backup", v2alpha1.OperationTarget{Kind: kind, Name: "store"}, removed)
		op.Namespace = "shop"
		return op
	}
	places := &operationPlaces{envs: []*model.Env{{Name: "prod", Namespace: "shop", Project: "team"}}, apps: map[string]map[string]string{"prod": {"store": "store"}}}
	got := places.place(removal(v2alpha1.OperationTargetApplication, v2alpha1.OperationRemoved{UID: "u", Application: &v2alpha1.OperationRemovedApplication{}}), "team", "")
	require.NotNil(t, got)
	assert.Equal(t, []string{"prod", "store"}, []string{got.Env, got.AppName})
	leaves := removal(v2alpha1.OperationTargetComponent, v2alpha1.OperationRemoved{UID: "u"})
	leaves.Spec.Target.Application, leaves.Spec.Target.Name = "store", "db"
	got = places.place(leaves, "team", "")
	require.NotNil(t, got, "a component's is with its application")
	assert.Equal(t, []string{"prod", "store"}, []string{got.Env, got.AppName})
	assert.Nil(t, places.place(removal(v2alpha1.OperationTargetAddon, v2alpha1.OperationRemoved{UID: "u", Addon: &v2alpha1.OperationRemovedAddon{}}), "team", ""))
}
