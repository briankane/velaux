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
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	oamv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

type prodWorkflow struct{ WorkflowService }

func (prodWorkflow) GetWorkflow(context.Context, *model.Application, string) (*model.Workflow, error) {
	return &model.Workflow{Name: "deploy-prod", EnvName: "prod"}, nil
}

func goodbye(name string) *v2alpha1.OperationTemplate {
	tmpl := &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}}
	tmpl.Spec.Attach = v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeComponent, AllowedComponentTypes: []string{"postgres"},
		Hook: &v2alpha1.OperationHook{Remove: &v2alpha1.OperationRemoval{}}}
	tmpl.Spec.Workflow.Steps = []oamv1alpha1.WorkflowStep{{WorkflowStepBase: oamv1alpha1.WorkflowStepBase{
		Name: "remove", Type: oamoperation.RemoveStepType, Meta: &oamv1alpha1.WorkflowStepMeta{Alias: "Remove the database"}}}}
	return tmpl
}

func TestWhatADeploymentOrARecyclingTakesDownIsToldBeforehand(t *testing.T) {
	db := apis.LeavingComponent{Component: "db", Type: "postgres", Cluster: "local", Template: "last-backup", Step: "Remove the database"}
	web := apis.LeavingComponent{Component: "web", Type: "webservice", Cluster: "local"}
	refused := db
	refused.Template, refused.Step = "", ""
	for name, tc := range map[string]struct {
		// has are the components the application has in VelaUX, and hooks the templates there are.
		has, hooks   []string
		workflow     string
		none, going  bool
		want         []apis.LeavingComponent
		refusedNames string
	}{
		"a deployment that changes nothing":          {has: []string{"db", "web"}, hooks: []string{"last-backup"}, workflow: "deploy-prod"},
		"a deployment without the database":          {has: []string{"web"}, hooks: []string{"last-backup"}, workflow: "deploy-prod", want: []apis.LeavingComponent{db}},
		"a deployment without what nothing runs for": {has: []string{"db"}, hooks: []string{"last-backup"}, workflow: "deploy-prod", want: []apis.LeavingComponent{web}},
		"a recycling":                        {has: []string{"db", "web"}, hooks: []string{"last-backup"}, want: []apis.LeavingComponent{db, web}},
		"two templates for it":               {has: []string{"web"}, hooks: []string{"farewell", "last-backup"}, workflow: "deploy-prod", want: []apis.LeavingComponent{refused}, refusedNames: "farewell"},
		"a first deployment":                 {has: []string{"db", "web"}, workflow: "deploy-prod", none: true},
		"one that is being recycled already": {has: []string{"web"}, hooks: []string{"last-backup"}, workflow: "deploy-prod", going: true},
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			live := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "store", Generation: 1}}
			live.Spec.Components = []common.ApplicationComponent{{Name: "db", Type: "postgres"}, {Name: "web", Type: "webservice"}}
			if tc.going {
				live.Finalizers, live.DeletionTimestamp = []string{"test/held"}, &metav1.Time{Time: metav1.Now().Time}
			}
			cli := addonHub()
			if !tc.none {
				tracker := &v1beta1.ResourceTracker{ObjectMeta: metav1.ObjectMeta{Name: "store-v1-shop", Labels: map[string]string{
					"app.oam.dev/name": "store", "app.oam.dev/namespace": "shop"}}}
				tracker.Spec.Type, tracker.Spec.ApplicationGeneration = v1beta1.ResourceTrackerTypeVersioned, 1
				for _, c := range live.Spec.Components {
					mr := v1beta1.ManagedResource{OAMObjectReference: common.OAMObjectReference{Component: c.Name}}
					mr.APIVersion, mr.Kind, mr.Namespace, mr.Name = "v1", "ConfigMap", "shop", c.Name
					tracker.Spec.ManagedResources = append(tracker.Spec.ManagedResources, mr)
				}
				cli = addonHub(live, tracker)
			}
			for _, h := range tc.hooks {
				require.NoError(t, cli.Create(ctx, goodbye(h)))
			}
			store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, cli)
			require.NoError(t, err)
			types := map[string]string{"db": "postgres", "web": "webservice"}
			for _, c := range tc.has {
				require.NoError(t, store.Add(ctx, &model.ApplicationComponent{AppPrimaryKey: "store", Name: c, Type: types[c]}))
			}
			svc := &applicationServiceImpl{Store: store, KubeClient: cli, EnvService: prodOnly{}, EnvBindingService: prodBinding{}, WorkflowService: prodWorkflow{}}
			got, err := svc.ListLeavingComponents(ctx, &model.Application{Name: "store"}, "prod", tc.workflow)
			require.NoError(t, err)
			for i := range got.Components {
				if tc.refusedNames != "" {
					assert.Contains(t, got.Components[i].Refused, tc.refusedNames)
					got.Components[i].Refused = ""
				}
			}
			assert.Equal(t, fmt.Sprint(tc.want), fmt.Sprint(got.Components))
		})
	}
}
