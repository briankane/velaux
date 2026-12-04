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
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apiserver/pkg/endpoints/request"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/config"
	"github.com/oam-dev/kubevela/pkg/oam"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apis "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	apiserverutils "github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// shopTargets are the shop project's targets.
type shopTargets struct{ TargetService }

func (shopTargets) ListTargets(_ context.Context, _, _ int, project string) (*apis.ListTargetResponse, error) {
	if project != "shop" {
		return &apis.ListTargetResponse{}, nil
	}
	return &apis.ListTargetResponse{Targets: []apis.TargetBase{
		{Name: "prod", Cluster: &apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"}},
		{Name: "eu", Cluster: &apis.ClusterTarget{ClusterName: "eu-1", Namespace: "shop-eu"}},
	}}, nil
}

// onlyVelaUXWritesSystemApps refuses an Application write in the system namespace
// to anyone but VelaUX itself, as the cluster refuses a project's members.
func onlyVelaUXWritesSystemApps() interceptor.Funcs {
	asVelaUX := func(ctx context.Context) bool {
		u, ok := request.UserFrom(apiserverutils.ContextWithUserInfo(ctx))
		if !ok || u == nil {
			return true
		}
		for _, g := range u.GetGroups() {
			if g == apiserverutils.UXAdminGroup {
				return true
			}
		}
		return false
	}
	refuse := func(ctx context.Context, obj client.Object) error {
		if _, ok := obj.(*v1beta1.Application); ok && obj.GetNamespace() == types.DefaultKubeVelaNS && !asVelaUX(ctx) {
			return apierrors.NewForbidden(schema.GroupResource{Group: "core.oam.dev", Resource: "applications"}, obj.GetName(), nil)
		}
		return nil
	}
	return interceptor.Funcs{
		Create: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.CreateOption) error {
			if err := refuse(ctx, obj); err != nil {
				return err
			}
			return c.Create(ctx, obj, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
			if err := refuse(ctx, obj); err != nil {
				return err
			}
			return c.Patch(ctx, obj, patch, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.UpdateOption) error {
			if err := refuse(ctx, obj); err != nil {
				return err
			}
			return c.Update(ctx, obj, opts...)
		},
	}
}

func distributionService(t *testing.T, objs ...client.Object) (*configServiceImpl, client.Client) {
	t.Helper()
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(objs...).
		WithInterceptorFuncs(onlyVelaUXWritesSystemApps()).Build()
	return &configServiceImpl{KubeClient: cli, Factory: config.NewConfigFactory(cli), ProjectService: shopProject{}, TargetService: shopTargets{}}, cli
}

// gone is whether an Application is deleted, or being deleted: KubeVela's orphan
// finalizer holds it until the controller has released what it applied.
func gone(ctx context.Context, cli client.Client, key client.ObjectKey) bool {
	app := &v1beta1.Application{}
	err := cli.Get(ctx, key, app)
	return apierrors.IsNotFound(err) || (err == nil && app.DeletionTimestamp != nil)
}

func memberCtx() context.Context {
	return apiserverutils.WithProject(apiserverutils.WithUsername(context.Background(), "dev"), "shop")
}

func distribute(name string, configs []*apis.NamespacedName, targets ...*apis.ClusterTarget) apis.CreateConfigDistributionRequest {
	return apis.CreateConfigDistributionRequest{Name: name, Configs: configs, Targets: targets}
}

// A distribution's copy runs as ref-objects, which a cluster may allow only in the
// system namespace, so VelaUX writes a project's distributions there, as itself,
// one name per project, with the project's Configs named in full.
func TestADistributionIsWrittenInTheSystemNamespace(t *testing.T) {
	svc, cli := distributionService(t)
	ctx := memberCtx()

	require.NoError(t, svc.CreateConfigDistribution(ctx, "shop", distribute("distribute-hf-token",
		[]*apis.NamespacedName{{Name: "hf-token"}}, &apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"})))

	app := &v1beta1.Application{}
	require.NoError(t, cli.Get(ctx, client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: "shop.distribute-hf-token"}, app))
	assert.Equal(t, "shop", app.Labels[types.LabelConfigProject])
	var spec config.CreateDistributionSpec
	require.NoError(t, json.Unmarshal([]byte(app.Annotations[types.AnnotationConfigDistributionSpec]), &spec))
	assert.Equal(t, []*config.NamespacedName{{Name: "hf-token", Namespace: "team-shop"}}, spec.Configs,
		"the Config is named in the project's namespace, not left to default to the system one")

	got, err := svc.ListConfigDistributions(ctx, "shop")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "distribute-hf-token", got[0].Name, "the project sees the name it gave")

	require.NoError(t, svc.DeleteConfigDistribution(ctx, "shop", "distribute-hf-token", false))
	assert.True(t, gone(ctx, cli, client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: "shop.distribute-hf-token"}))
}

// VelaUX writes with its own reach, so a distribution sends only the project's
// Configs, only to the project's targets, and a project sees and deletes only its own.
func TestADistributionStaysWithinItsProject(t *testing.T) {
	other := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "toys.distribute-key", Namespace: types.DefaultKubeVelaNS,
		Labels: map[string]string{types.LabelConfigProject: "toys", types.LabelConfigCatalog: types.CatalogConfigDistribution, types.LabelSourceOfTruth: types.FromInner}}}
	svc, cli := distributionService(t, other)
	ctx := memberCtx()
	prod := &apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"}

	err := svc.CreateConfigDistribution(ctx, "shop", distribute("d", []*apis.NamespacedName{{Name: "key", Namespace: "team-toys"}}, prod))
	assert.ErrorIs(t, err, bcode.ErrDistributionConfig)
	err = svc.CreateConfigDistribution(ctx, "shop", distribute("d", []*apis.NamespacedName{{Name: "hf-token"}},
		&apis.ClusterTarget{ClusterName: "local", Namespace: "kube-system"}))
	assert.ErrorIs(t, err, bcode.ErrDistributionTarget)

	got, err := svc.ListConfigDistributions(ctx, "shop")
	require.NoError(t, err)
	assert.Empty(t, got)
	assert.ErrorIs(t, svc.DeleteConfigDistribution(ctx, "shop", "toys.distribute-key", false), bcode.ErrNotFoundDistribution)
	assert.NoError(t, cli.Get(ctx, client.ObjectKeyFromObject(other), &v1beta1.Application{}))
}

// A distribution written before lives in the project's namespace. Moving it would
// delete and recreate its copies, so it stays there: it is listed, saved and deleted
// in place, and only a new distribution goes to the system namespace.
func TestAnEarlierDistributionStaysWhereItIs(t *testing.T) {
	old := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "distribute-hf-token", Namespace: "team-shop",
		Labels: map[string]string{types.LabelConfigCatalog: types.CatalogConfigDistribution, types.LabelSourceOfTruth: types.FromInner}}}
	svc, cli := distributionService(t, old)
	ctx := memberCtx()

	require.NoError(t, svc.CreateConfigDistribution(ctx, "shop", distribute("distribute-hf-token",
		[]*apis.NamespacedName{{Name: "hf-token"}}, &apis.ClusterTarget{ClusterName: "eu-1", Namespace: "shop-eu"})))
	saved := &v1beta1.Application{}
	require.NoError(t, cli.Get(ctx, client.ObjectKeyFromObject(old), saved))
	var spec config.CreateDistributionSpec
	require.NoError(t, json.Unmarshal([]byte(saved.Annotations[types.AnnotationConfigDistributionSpec]), &spec))
	assert.Equal(t, "shop-eu", spec.Targets[0].Namespace, "saved in place")
	var system v1beta1.ApplicationList
	require.NoError(t, cli.List(ctx, &system, client.InNamespace(types.DefaultKubeVelaNS)))
	assert.Empty(t, system.Items)

	got, err := svc.ListConfigDistributions(ctx, "shop")
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, "distribute-hf-token", got[0].Name)

	err = svc.CreateConfigDistribution(ctx, "shop", distribute("distribute-hf-token",
		[]*apis.NamespacedName{{Name: "hf-token"}}, &apis.ClusterTarget{ClusterName: "local", Namespace: "kube-system"}))
	assert.ErrorIs(t, err, bcode.ErrDistributionTarget, "the same checks apply in place")

	require.NoError(t, svc.DeleteConfigDistribution(ctx, "shop", "distribute-hf-token", false))
	assert.True(t, gone(ctx, cli, client.ObjectKeyFromObject(old)))
}

func legacyConfig(name, project string) *corev1.Secret {
	labels := map[string]string{types.LabelConfigCatalog: types.VelaCoreConfig}
	if project != "" {
		labels[types.LabelConfigProject] = project
	}
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: types.DefaultKubeVelaNS, Labels: labels}}
}

// A shared config in the system namespace is every project's to distribute, as the
// project's Configs page offers; another project's, or any other Secret there, is not.
func TestADistributionMaySendASharedConfig(t *testing.T) {
	svc, _ := distributionService(t, legacyConfig("registry", ""), legacyConfig("toys-registry", "toys"), legacyConfig("shop-registry", "shop"),
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "signing-key", Namespace: types.DefaultKubeVelaNS}})
	ctx := memberCtx()
	prod := &apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"}
	send := func(name string) error {
		return svc.CreateConfigDistribution(ctx, "shop", distribute("d-"+name,
			[]*apis.NamespacedName{{Name: name, Namespace: types.DefaultKubeVelaNS}}, prod))
	}
	assert.NoError(t, send("registry"))
	assert.NoError(t, send("shop-registry"))
	assert.ErrorIs(t, send("toys-registry"), bcode.ErrDistributionConfig)
	assert.ErrorIs(t, send("signing-key"), bcode.ErrDistributionConfig)
	assert.ErrorIs(t, send("missing"), bcode.ErrDistributionConfig)
}

// The project's Configs list shows where a shared config was sent, from the
// distribution in the system namespace as from one written before in the project's.
func TestASharedConfigShowsWhereTheProjectSentIt(t *testing.T) {
	svc, _ := distributionService(t, legacyConfig("registry", ""))
	ctx := memberCtx()
	require.NoError(t, svc.CreateConfigDistribution(ctx, "shop", distribute(config.DefaultDistributionName("registry"),
		[]*apis.NamespacedName{{Name: "registry", Namespace: types.DefaultKubeVelaNS}}, &apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"})))

	c := &config.Config{Name: "registry", Namespace: types.DefaultKubeVelaNS}
	require.NoError(t, svc.mergeDistributionStatus(ctx, c, &model.Project{Name: "shop", Namespace: "team-shop"}))
	require.Len(t, c.Targets, 1)
	assert.Equal(t, "shop-prod", c.Targets[0].Namespace)
	assert.Equal(t, "local", c.Targets[0].ClusterName)

	other := &config.Config{Name: "registry", Namespace: types.DefaultKubeVelaNS}
	assert.ErrorIs(t, svc.mergeDistributionStatus(ctx, other, &model.Project{Name: "toys", Namespace: "team-toys"}), config.ErrNotFoundDistribution,
		"another project does not see the shop's")
}

// A project's distributions in the system namespace go with the project.
func TestAProjectsDistributionsGoWithIt(t *testing.T) {
	label := func(project string) map[string]string {
		return map[string]string{types.LabelConfigProject: project, types.LabelConfigCatalog: types.CatalogConfigDistribution}
	}
	shop := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "shop.d", Namespace: types.DefaultKubeVelaNS, Labels: label("shop")}}
	toys := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "toys.d", Namespace: types.DefaultKubeVelaNS, Labels: label("toys")}}
	_, cli := distributionService(t, shop, toys)
	require.NoError(t, deleteProjectDistributions(context.Background(), cli, "shop"))
	assert.True(t, gone(context.Background(), cli, client.ObjectKeyFromObject(shop)))
	assert.NoError(t, cli.Get(context.Background(), client.ObjectKeyFromObject(toys), &v1beta1.Application{}))
}

// A distribution's Application name is a label value on every copy, so it keeps to
// 63 characters however long the project and config names; the project still
// sees, and deletes, the name it gave.
func TestALongDistributionNameFitsALabel(t *testing.T) {
	project := "a-project-name-of-31-characters"
	name := "distribute-" + "a-config-name-of-31-characters-"[:31]
	svc, cli := distributionService(t)
	svc.ProjectService = namedProject{name: project}
	svc.TargetService = projectTargets{project: project}
	ctx := context.Background()

	require.NoError(t, svc.CreateConfigDistribution(ctx, project, distribute(name,
		[]*apis.NamespacedName{{Name: "c"}}, &apis.ClusterTarget{ClusterName: "local", Namespace: "prod"})))
	var apps v1beta1.ApplicationList
	require.NoError(t, cli.List(ctx, &apps, client.InNamespace(types.DefaultKubeVelaNS)))
	require.Len(t, apps.Items, 1)
	assert.LessOrEqual(t, len(apps.Items[0].Name), 63)

	got, err := svc.ListConfigDistributions(ctx, project)
	require.NoError(t, err)
	require.Len(t, got, 1)
	assert.Equal(t, name, got[0].Name)
	require.NoError(t, svc.DeleteConfigDistribution(ctx, project, name, false))
	assert.True(t, gone(ctx, cli, client.ObjectKeyFromObject(&apps.Items[0])))
	got, err = svc.ListConfigDistributions(ctx, project)
	require.NoError(t, err)
	assert.Empty(t, got, "one being deleted is not listed")
}

type namedProject struct {
	ProjectService
	name string
}

func (p namedProject) GetProject(_ context.Context, name string) (*model.Project, error) {
	return &model.Project{Name: name, Namespace: p.name}, nil
}

type projectTargets struct {
	TargetService
	project string
}

func (p projectTargets) ListTargets(_ context.Context, _, _ int, project string) (*apis.ListTargetResponse, error) {
	if project != p.project {
		return &apis.ListTargetResponse{}, nil
	}
	return &apis.ListTargetResponse{Targets: []apis.TargetBase{{Name: "prod", Cluster: &apis.ClusterTarget{ClusterName: "local", Namespace: "prod"}}}}, nil
}

// Removing a distribution's copies is a manual act, so deleting a distribution
// asks KubeVela to leave them in the targets.
// Asked to keep the copies, VelaUX deletes a distribution with KubeVela's orphan
// finalizer, which releases them.
func TestDeletingADistributionMayKeepItsCopies(t *testing.T) {
	old := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "distribute-old", Namespace: "team-shop",
		Labels: map[string]string{types.LabelConfigCatalog: types.CatalogConfigDistribution, types.LabelSourceOfTruth: types.FromInner}}}
	var orphaned []string
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(old).WithInterceptorFuncs(interceptor.Funcs{
		Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
			live := &v1beta1.Application{}
			if err := c.Get(ctx, client.ObjectKeyFromObject(obj), live); err == nil && slices.Contains(live.Finalizers, oam.FinalizerOrphanResource) {
				orphaned = append(orphaned, live.Namespace+"/"+live.Name)
			}
			return c.Delete(ctx, obj, opts...)
		},
	}).Build()
	svc := &configServiceImpl{KubeClient: cli, Factory: config.NewConfigFactory(cli), ProjectService: shopProject{}, TargetService: shopTargets{}}
	ctx := context.Background()
	require.NoError(t, svc.CreateConfigDistribution(ctx, "shop", distribute("distribute-new",
		[]*apis.NamespacedName{{Name: "hf-token"}}, &apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"})))

	require.NoError(t, svc.DeleteConfigDistribution(ctx, "shop", "distribute-new", true))
	require.NoError(t, svc.DeleteConfigDistribution(ctx, "shop", "distribute-old", true))
	assert.Equal(t, []string{types.DefaultKubeVelaNS + "/shop.distribute-new", "team-shop/distribute-old"}, orphaned)
}

// copyOf is the copy a distribution left in a target: released, with the mark naming it.
func copyOf(name, namespace, distributedBy string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: namespace,
		Annotations: map[string]string{types.AnnotationConfigDistributedBy: distributedBy}}}
}

// Deleting a distribution recalls it, as `vela config distribute --recall` does: its
// copies go from its targets, and a Secret it did not make stays.
func TestDeletingADistributionRecallsItsCopies(t *testing.T) {
	handMade := &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "hf-token", Namespace: "shop-eu"}}
	svc, cli := distributionService(t, copyOf("hf-token", "shop-prod", types.DefaultKubeVelaNS+"/shop.distribute-hf-token"), handMade)
	ctx := memberCtx()
	require.NoError(t, svc.CreateConfigDistribution(ctx, "shop", distribute("distribute-hf-token", []*apis.NamespacedName{{Name: "hf-token"}},
		&apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"}, &apis.ClusterTarget{ClusterName: "eu-1", Namespace: "shop-eu"})))

	require.NoError(t, svc.DeleteConfigDistribution(ctx, "shop", "distribute-hf-token", false))
	assert.True(t, apierrors.IsNotFound(cli.Get(ctx, client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: "shop.distribute-hf-token"}, &v1beta1.Application{})))
	assert.True(t, apierrors.IsNotFound(cli.Get(ctx, client.ObjectKey{Namespace: "shop-prod", Name: "hf-token"}, &corev1.Secret{})), "the copy is recalled")
	require.NoError(t, cli.Get(ctx, client.ObjectKeyFromObject(handMade), &corev1.Secret{}), "a Secret the distribution did not make stays")
}

// A distribution written before in the project's namespace is recalled there too.
func TestDeletingAnEarlierDistributionRecallsItsCopies(t *testing.T) {
	spec, err := json.Marshal(config.CreateDistributionSpec{Configs: []*config.NamespacedName{{Name: "hf-token", Namespace: "team-shop"}},
		Targets: []*config.ClusterTarget{{ClusterName: "local", Namespace: "shop-prod"}}})
	require.NoError(t, err)
	old := &v1beta1.Application{ObjectMeta: metav1.ObjectMeta{Name: "distribute-old", Namespace: "team-shop",
		Labels:      map[string]string{types.LabelConfigCatalog: types.CatalogConfigDistribution, types.LabelSourceOfTruth: types.FromInner},
		Annotations: map[string]string{types.AnnotationConfigDistributionSpec: string(spec)}}}
	svc, cli := distributionService(t, old, copyOf("hf-token", "shop-prod", "team-shop/distribute-old"))
	ctx := context.Background()

	require.NoError(t, svc.DeleteConfigDistribution(ctx, "shop", "distribute-old", false))
	assert.True(t, apierrors.IsNotFound(cli.Get(ctx, client.ObjectKeyFromObject(old), &v1beta1.Application{})))
	assert.True(t, apierrors.IsNotFound(cli.Get(ctx, client.ObjectKey{Namespace: "shop-prod", Name: "hf-token"}, &corev1.Secret{})))
}

// A recall that fails in a target keeps the distribution, says why, and a second
// delete finishes it.
func TestAFailedRecallKeepsTheDistribution(t *testing.T) {
	refuse := true
	cli := fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(copyOf("hf-token", "shop-prod", types.DefaultKubeVelaNS+"/shop.distribute-hf-token")).
		WithInterceptorFuncs(interceptor.Funcs{
			Delete: func(ctx context.Context, c client.WithWatch, obj client.Object, opts ...client.DeleteOption) error {
				if _, ok := obj.(*corev1.Secret); ok && refuse {
					return apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, obj.GetName(), nil)
				}
				return c.Delete(ctx, obj, opts...)
			},
		}).Build()
	svc := &configServiceImpl{KubeClient: cli, Factory: config.NewConfigFactory(cli), ProjectService: shopProject{}, TargetService: shopTargets{}}
	ctx := context.Background()
	require.NoError(t, svc.CreateConfigDistribution(ctx, "shop", distribute("distribute-hf-token",
		[]*apis.NamespacedName{{Name: "hf-token"}}, &apis.ClusterTarget{ClusterName: "local", Namespace: "shop-prod"})))
	app := client.ObjectKey{Namespace: types.DefaultKubeVelaNS, Name: "shop.distribute-hf-token"}

	err := svc.DeleteConfigDistribution(ctx, "shop", "distribute-hf-token", false)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "shop-prod/hf-token")
	require.NoError(t, cli.Get(ctx, app, &v1beta1.Application{}), "the distribution stays for a retry")

	refuse = false
	require.NoError(t, svc.DeleteConfigDistribution(ctx, "shop", "distribute-hf-token", false))
	assert.True(t, apierrors.IsNotFound(cli.Get(ctx, app, &v1beta1.Application{})))
}
