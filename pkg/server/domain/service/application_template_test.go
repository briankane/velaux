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

	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// fromRedis is a live Application made from the template redis.
func fromRedis() *v1beta1.Application {
	return &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Namespace: "team-shop", Name: "cache"},
		Spec: v1beta1.ApplicationSpec{Template: &v1beta1.ApplicationTemplateRef{Name: "redis", Version: "1.2.0"}}}
}

func requireTemplateRefusal(t *testing.T, err error) {
	t.Helper()
	var refused *bcode.Bcode
	require.ErrorAs(t, err, &refused)
	require.Equal(t, bcode.ErrApplicationFromTemplate.BusinessCode, refused.BusinessCode)
	require.Contains(t, refused.Message, "redis")
}

func TestDeployNeverReplacesATemplate(t *testing.T) {
	ctx := context.Background()
	live := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(fromRedis()).Build()
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, live)
	require.NoError(t, err)
	app := &model.Application{Name: "cache", Project: "shop"}
	for _, e := range []datastore.Entity{app,
		&model.Env{Name: "prod", Namespace: "team-shop", Project: "shop"},
		&model.EnvBinding{AppPrimaryKey: "cache", Name: "prod", AppDeployName: "cache"},
		// Added before VelaUX kept what an Application is made from.
		&model.ApplicationComponent{AppPrimaryKey: "cache", Name: "web", Type: "webservice", Properties: &model.JSONStruct{"image": "nginx"}},
	} {
		require.NoError(t, store.Add(ctx, e))
	}
	envs := NewTestEnvService(store, live)
	svc := &applicationServiceImpl{Store: store, KubeClient: live, EnvService: envs,
		EnvBindingService: &envBindingServiceImpl{Store: store, KubeClient: live, EnvService: envs},
		WorkflowService:   &workflowServiceImpl{Store: store, KubeClient: live, EnvService: envs}}
	_, err = svc.renderOAMApplication(ctx, app, "", "prod", "")
	requireTemplateRefusal(t, err)
}

func TestTheApplicationAPINeverReplacesATemplate(t *testing.T) {
	ctx := context.Background()
	live := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(fromRedis()).Build()
	err := (&oamApplicationServiceImpl{KubeClient: live}).CreateOrUpdateOAMApplication(ctx,
		apisv1.ApplicationRequest{Components: []common.ApplicationComponent{{Name: "web", Type: "webservice"}}}, "cache", "team-shop", "")
	requireTemplateRefusal(t, err)
	kept := &v1beta1.Application{}
	require.NoError(t, live.Get(ctx, client.ObjectKeyFromObject(fromRedis()), kept))
	require.Equal(t, "redis", kept.Spec.Template.Name)
	require.Empty(t, kept.Spec.Components)
}
