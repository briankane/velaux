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
	"testing"

	"github.com/stretchr/testify/require"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/oam"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func formField(key, uiType string, more ...interface{}) fields {
	out := fields{"jsonKey": key, "uiType": uiType, "sort": int64(1), "label": key, "description": ""}
	for i := 0; i+1 < len(more); i += 2 {
		out[more[i].(string)] = more[i+1]
	}
	return out
}

// installedCache is a cache in project shop, made from redis 1.1.0 with parameters, and what VelaUX holds of it.
func installedCache(t *testing.T, h *libraryHub, parameters string, annotations map[string]string) (*appTemplateServiceImpl, *model.Application) {
	t.Helper()
	ctx := context.Background()
	ref := &v1beta1.ApplicationTemplateRef{Name: "redis", Version: "1.1.0"}
	require.NoError(t, h.Client.Create(ctx, &v1beta1.Application{
		ObjectMeta: metav1.ObjectMeta{Namespace: "shop-prod", Name: "cache", Generation: 4, Annotations: annotations},
		Spec:       v1beta1.ApplicationSpec{Template: ref, Parameters: &runtime.RawExtension{Raw: []byte(parameters)}},
		Status:     common.AppStatus{AppliedResources: []common.ClusterObjectReference{{}, {Cluster: "prod-eu"}}},
	}))
	store, err := kubeapi.New(ctx, datastore.Config{Database: "kubevela"}, h.Client)
	require.NoError(t, err)
	app := &model.Application{Name: "cache-shop", Alias: "Our Cache", Project: "shop", Template: ref, Labels: map[string]string{model.LabelSyncNamespace: "shop-prod"}}
	for _, e := range []datastore.Entity{&model.Project{Name: "shop", Namespace: "shop-home"}, app,
		&model.EnvBinding{AppPrimaryKey: "cache-shop", Name: "prod", AppDeployName: "cache"},
		&model.ApplicationRevision{AppPrimaryKey: "cache-shop", Version: "cache-v1", ApplyAppConfig: "spec:\n  template: {name: redis, version: 1.2.0}\n  parameters: {size: large}\n"},
		&model.ApplicationRevision{AppPrimaryKey: "cache-shop", Version: "cache-v0", ApplyAppConfig: "spec:\n  components: []\n"}} {
		require.NoError(t, store.Add(ctx, e))
	}
	return h.service(store), app
}

func liveCache(t *testing.T, h *libraryHub) *v1beta1.Application {
	t.Helper()
	app := &v1beta1.Application{}
	require.NoError(t, h.Client.Get(context.Background(), client.ObjectKey{Namespace: "shop-prod", Name: "cache"}, app))
	return app
}

func TestAnApplicationSaysWhichTemplateItIsMadeFrom(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	svc, app := installedCache(t, h, `{"size":"small","colour":"red"}`, nil)
	got, err := svc.TemplateOfApplication(ctx, app, "", "")
	require.NoError(t, err)
	require.Equal(t, []string{"Redis", "1.1.0", "1.1.0", "1.2.0"}, []string{got.Title, got.Version, got.Installed, got.Update})
	require.Equal(t, []string{"1.2.0", "1.1.0"}, got.Versions)
	require.Equal(t, map[string]interface{}{"size": "small"}, got.Parameters)
	require.Equal(t, []string{"colour"}, got.Dropped, "the version takes no colour")
	require.Equal(t, int64(4), got.Generation)
	require.Equal(t, "shop-home", got.ConfigNamespace)
	require.Equal(t, []string{"local", "prod-eu"}, []string{got.Objects[0].Cluster, got.Objects[1].Cluster})

	got, err = svc.TemplateOfApplication(ctx, app, "", "cache-v1")
	require.NoError(t, err)
	require.Equal(t, "1.2.0", got.Version, "a revision has a version of its own")
	require.Equal(t, map[string]interface{}{"size": "large"}, got.Parameters)
	_, err = svc.TemplateOfApplication(ctx, app, "", "cache-v0")
	require.Equal(t, bcode.ErrAppNotFromTemplate.BusinessCode, codeOf(t, err))

	h.withdrawn = "1.1.0"
	got, err = svc.TemplateOfApplication(ctx, app, "", "")
	require.NoError(t, err)
	require.True(t, got.Withdrawn)
	require.Equal(t, []string{"1.2.0", "Redis"}, []string{got.Update, got.Title}, "there is still a version to move to")

	app.Template = nil
	_, err = svc.TemplateOfApplication(ctx, app, "", "")
	require.Equal(t, bcode.ErrAppNotFromTemplate.BusinessCode, codeOf(t, err))
}

func TestAChangeIsShownBeforeItIsSaved(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	svc, app := installedCache(t, h, `{"size":"small"}`, nil)
	req := apisv1.ChangeApplicationTemplateRequest{Version: "1.2.0", Generation: 4, Parameters: fields{"size": "large"}}
	got, err := svc.PreviewTemplateChange(ctx, app, req)
	require.NoError(t, err)
	require.Equal(t, &apisv1.ApplicationTemplateChange{From: "1.1.0", To: "1.2.0",
		Parameters: []apisv1.ParameterChange{{Name: "size", Label: "Size", Change: "changed", Was: "small", Is: "large"}},
		Objects: []apisv1.ObjectChange{
			{AppTemplateObject: apisv1.AppTemplateObject{Kind: "Secret", Name: "cache", Component: "cache"}},
			{AppTemplateObject: apisv1.AppTemplateObject{Kind: "StatefulSet", Name: "cache", Component: "cache"}, Change: "changed"},
			{AppTemplateObject: apisv1.AppTemplateObject{Kind: "Service", Name: "cache", Component: "cache"}, Change: "removed"},
		}}, got)
	require.Equal(t, "1.1.0", liveCache(t, h).Spec.Template.Version, "a preview writes nothing")

	made, err := svc.ChangeApplicationTemplate(ctx, app, req)
	require.NoError(t, err)
	require.Equal(t, &apisv1.InstallAppTemplateResponse{Name: "cache", Namespace: "shop-prod", ConfigNamespace: "shop-home",
		RunsIn: []apisv1.ClusterTarget{{ClusterName: "local", Namespace: "shop-prod"}}}, made)
	live := liveCache(t, h)
	require.Equal(t, "1.2.0", live.Spec.Template.Version)
	require.JSONEq(t, `{"size":"large"}`, string(live.Spec.Parameters.Raw))
	require.Empty(t, oam.GetPublishVersion(live))

	got, err = svc.PreviewTemplateChange(ctx, app, req)
	require.NoError(t, err)
	require.True(t, got.Unchanged)

	req.Generation, req.Parameters = 3, fields{"size": "small"}
	_, err = svc.ChangeApplicationTemplate(ctx, app, req)
	require.Equal(t, bcode.ErrAppTemplateChanged.BusinessCode, codeOf(t, err), "somebody else changed it")
	_, err = svc.PreviewTemplateChange(ctx, app, req)
	require.Equal(t, bcode.ErrAppTemplateChanged.BusinessCode, codeOf(t, err))
}

func TestAPublishedApplicationIsPublishedAgain(t *testing.T) {
	h := newLibraryHub(t)
	svc, app := installedCache(t, h, `{"size":"small"}`, map[string]string{oam.AnnotationPublishVersion: "one"})
	_, err := svc.ChangeApplicationTemplate(context.Background(), app, apisv1.ChangeApplicationTemplateRequest{Version: "1.1.0", Generation: 4})
	require.NoError(t, err)
	live := liveCache(t, h)
	require.NotEqual(t, "one", oam.GetPublishVersion(live), "it is deployed only when this changes")
	require.Nil(t, live.Spec.Parameters)
}

func TestARefusedChangeSaysWhy(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	svc, app := installedCache(t, h, `{"size":"small"}`, nil)
	req := apisv1.ChangeApplicationTemplateRequest{Version: "1.2.0", Generation: 4, Parameters: fields{"size": "huge"}}
	h.refuse = &apierrors.StatusError{ErrStatus: metav1.Status{Code: 400, Message: "size: must be small or large"}}
	got, err := svc.PreviewTemplateChange(ctx, app, req)
	require.NoError(t, err)
	require.Equal(t, "size: must be small or large", got.Refused)
	require.Len(t, got.Parameters, 1)
	_, err = svc.ChangeApplicationTemplate(ctx, app, req)
	require.Equal(t, bcode.ErrAppTemplateRefused.BusinessCode, codeOf(t, err))
	h.refuse, h.noRender = nil, true
	got, err = svc.PreviewTemplateChange(ctx, app, req)
	require.NoError(t, err)
	require.True(t, got.Unknown && got.Refused == "", "it is admitted, so it can be saved")
}

func TestASecretParameterIsKeptAndNeverShown(t *testing.T) {
	ctx := context.Background()
	h := newLibraryHub(t)
	users := formField("users", "Structs", "subParameters", []interface{}{formField("name", "Input"), formField("pin", "Password")})
	h.forms = map[string]interface{}{
		"1.1.0": []interface{}{formField("password", "Password"), formField("token", "Password"), users},
		"1.2.0": []interface{}{formField("password", "Password"), formField("token", "Input"), users},
	}
	svc, app := installedCache(t, h, `{"password":"hunter2","token":"hunter3","users":[{"name":"ann","pin":"hunter4"},{"name":"bo","pin":"hunter5"}]}`, nil)
	noSecret := func(v interface{}) {
		t.Helper()
		raw, err := json.Marshal(v)
		require.NoError(t, err)
		require.NotContains(t, string(raw), "hunter")
	}
	got, err := svc.TemplateOfApplication(ctx, app, "1.2.0", "")
	require.NoError(t, err)
	noSecret(got)
	require.Equal(t, []string{"token"}, got.Dropped, "it would be shown in a field that hides nothing")

	// The first user goes, and the second keeps a pin of their own.
	held := got.Parameters["users"].([]interface{})
	req := apisv1.ChangeApplicationTemplateRequest{Version: "1.2.0", Generation: 4, Parameters: fields{"password": got.Parameters["password"], "users": held[1:]}}
	change, err := svc.PreviewTemplateChange(ctx, app, req)
	require.NoError(t, err)
	noSecret(change)
	require.Equal(t, []string{"token", "users"}, []string{change.Parameters[0].Name, change.Parameters[1].Name})
	require.True(t, change.Parameters[0].Hidden && change.Parameters[1].Hidden)
	_, err = svc.ChangeApplicationTemplate(ctx, app, req)
	require.NoError(t, err)
	require.JSONEq(t, `{"password":"hunter2","users":[{"name":"bo","pin":"hunter5"}]}`, string(liveCache(t, h).Spec.Parameters.Raw))

	req.Parameters = fields{"password": heldSecret + "token"}
	_, err = svc.PreviewTemplateChange(ctx, app, req)
	require.Equal(t, bcode.ErrAppTemplateSecretLost.BusinessCode, codeOf(t, err))
}
