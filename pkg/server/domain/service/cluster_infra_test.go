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
	"sync"
	"testing"
	"time"

	clustercommon "github.com/oam-dev/cluster-gateway/pkg/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apiserver/pkg/endpoints/request"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	"github.com/oam-dev/kubevela/pkg/oam"
	common2 "github.com/oam-dev/kubevela/pkg/utils/common"

	"github.com/kubevela/velaux/pkg/features"
	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/kubeapi"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// neverShown is in every place of the hub below that holds a credential or a Secret's data.
const neverShown = "hunter2"

const fleetNamespace = "platform"

func fleetMeta(name string) metav1.ObjectMeta {
	return metav1.ObjectMeta{Namespace: fleetNamespace, Name: name, UID: types.UID(name)}
}

func blueprintRevision(blueprint, version string, requires []v1beta1.ClusterBlueprintRequirement, planes ...v1beta1.ClusterBlueprintPlane) *v1beta1.ClusterBlueprintRevision {
	return &v1beta1.ClusterBlueprintRevision{ObjectMeta: fleetMeta(blueprint + "-v" + version),
		Spec: v1beta1.ClusterBlueprintRevisionSpec{Version: version, Blueprint: v1beta1.ClusterBlueprintSpec{Requires: requires, Planes: planes}}}
}

func planeAt(name, version string, dependsOn ...string) v1beta1.ClusterBlueprintPlane {
	return v1beta1.ClusterBlueprintPlane{Name: name, Ref: v1beta1.BlueprintReference{Name: name, Revision: name + "-v" + version}, DependsOn: dependsOn,
		Properties: &runtime.RawExtension{Raw: []byte(`{"password":"` + neverShown + `"}`)}}
}

func planeRevision(name, version string, components ...common.ApplicationComponent) *v1beta1.ClusterPlaneRevision {
	return &v1beta1.ClusterPlaneRevision{ObjectMeta: fleetMeta(name + "-v" + version),
		Spec: v1beta1.ClusterPlaneRevisionSpec{Version: version, Plane: v1beta1.ClusterPlaneSpec{Components: components}}}
}

func fleetComponent(name, typ, properties string) common.ApplicationComponent {
	return common.ApplicationComponent{Name: name, Type: typ, Properties: &runtime.RawExtension{Raw: []byte(properties)}}
}

func spokeOn(name, blueprint, revision string) *v1beta1.SpokeCluster {
	sc := &v1beta1.SpokeCluster{ObjectMeta: fleetMeta(name), Spec: v1beta1.SpokeClusterSpec{Credential: v1beta1.CredentialSpec{
		Type:               v1beta1.CredentialTypeCredentialProvider,
		CredentialProvider: &v1beta1.CredentialProviderCredential{Name: "aws", Config: &runtime.RawExtension{Raw: []byte(`{"token":"` + neverShown + `"}`)}},
	}}}
	sc.Annotations = map[string]string{"kubectl.kubernetes.io/last-applied-configuration": neverShown}
	sc.Status.Connection = v1beta1.ConnectionStateConnected
	sc.Status.ClusterInfo = &v1beta1.SpokeClusterInfo{KubernetesVersion: "v1.34.2", APIServerEndpoint: "https://" + neverShown}
	if blueprint != "" {
		sc.Spec.BlueprintRef = &v1beta1.BlueprintReference{Name: blueprint}
		sc.Status.AssignedBlueprint = &v1beta1.BlueprintReference{Name: blueprint, Revision: revision}
		sc.Status.DispatchedRevision = revision
	}
	return sc
}

func gatewaySecret(name string) *corev1.Secret {
	return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name, Labels: map[string]string{clustercommon.LabelKeyClusterCredentialType: "ServiceAccountToken"}},
		Data: map[string][]byte{"endpoint": []byte("https://" + neverShown), "token": []byte(neverShown)}}
}

// planeDeployed is planes with plane deployed on the cluster of them that is named, as how.
func planeDeployed(planes []v1beta1.SpokeClusterPlane, cluster, plane, version string, how common.AppStatus) []v1beta1.SpokeClusterPlane {
	run := &v1beta1.SpokeClusterPlaneRun{Name: cluster + "-" + plane, Version: version, Generation: 1, Status: how}
	for i := range planes {
		if planes[i].Name == plane {
			planes[i].Run = run
			return planes
		}
	}
	return append(planes, v1beta1.SpokeClusterPlane{Name: plane, Phase: v1beta1.SpokePlaneHealthy, Run: run})
}

// trackerOf is what KubeVela recorded of what plane of sc made in cluster, whole objects and all.
func trackerOf(t *testing.T, sc, plane, cluster string, made ...client.Object) *v1beta1.ResourceTracker {
	rt := &v1beta1.ResourceTracker{ObjectMeta: metav1.ObjectMeta{Name: sc + "-" + plane + "-v1", Labels: map[string]string{
		oam.LabelAppName: sc + "-" + plane, oam.LabelAppNamespace: fleetNamespace, oam.LabelAppUID: sc}},
		Spec: v1beta1.ResourceTrackerSpec{Type: v1beta1.ResourceTrackerTypeVersioned, ApplicationGeneration: 1}}
	for _, o := range made {
		gvk, err := apiutil.GVKForObject(o, common2.Scheme)
		require.NoError(t, err)
		raw, err := runtime.DefaultUnstructuredConverter.ToUnstructured(o)
		require.NoError(t, err)
		u := &unstructured.Unstructured{Object: raw}
		u.SetGroupVersionKind(gvk)
		u.SetLabels(map[string]string{oam.LabelAppComponent: "made"})
		oam.SetCluster(u, cluster)
		rt.AddManagedResource(u, false, false, "")
	}
	return rt
}

// aFleet is data-eu, which llm-eu requires, on its way from llm 1.3.0 to 1.4.0, and apps-eu, which requires every llm.
func aFleet() []client.Object {
	db := []v1beta1.ClusterBlueprintRequirement{{Name: "db", Blueprint: "persistence", Version: ">=2.0.0", Use: v1beta1.RequireOne}}
	data := spokeOn("data-eu", "persistence", "persistence-v2.1.0")
	data.OwnerReferences = []metav1.OwnerReference{{APIVersion: "core.oam.dev/v1beta1", Kind: "ClusterPool", Name: "stores", UID: "stores", Controller: ptr.To(true)}}
	data.Status.Planes = []v1beta1.SpokeClusterPlane{
		{Name: "networking", Phase: v1beta1.SpokePlaneHealthy, Outputs: map[string]string{"podCIDR": "10.42.0.0/16"}},
		{Name: "postgres", Phase: v1beta1.SpokePlaneHealthy, Outputs: map[string]string{"host": "pg.eu", "port": "5432"}}}

	llm := spokeOn("llm-eu", "llm", "llm-v1.3.0")
	llm.Labels = map[string]string{"clusterpool.core.oam.dev/name": "claimed"}
	llm.Status.AssignedBlueprint.Revision = "llm-v1.4.0"
	llm.Status.Rollout = &v1beta1.SpokeClusterRollout{Name: "llm-v1-4-0", UID: "llm-v1-4-0", To: "llm-v1.4.0"}
	was := []v1beta1.SpokeRequiredCluster{{Name: "data-eu", Revision: "persistence-v2.1.0",
		Planes: []v1beta1.SpokeRequiredPlane{{Name: "postgres", Outputs: map[string]string{"host": "pg.eu"}}}}}
	llm.Status.Requirements = []v1beta1.SpokeClusterRequirement{
		{Name: "db", Revision: "llm-v1.3.0", Blueprint: "persistence", Version: ">=2.0.0", Use: v1beta1.RequireOne, Clusters: was, Met: true},
		{Name: "db", Revision: "llm-v1.4.0", Blueprint: "persistence", Version: ">=3.0.0", Use: v1beta1.RequireOne, Message: "no cluster on persistence is at >=3.0.0"},
	}

	apps := spokeOn("apps-eu", "workload", "workload-v3.1.0")
	apps.Status.Requirements = []v1beta1.SpokeClusterRequirement{{Name: "models", Revision: "workload-v3.1.0", Blueprint: "llm", Version: ">=1.3.0", Use: v1beta1.RequireAll, Met: true,
		Clusters: []v1beta1.SpokeRequiredCluster{{Name: "llm-eu", Planes: []v1beta1.SpokeRequiredPlane{{Name: "serve", Outputs: map[string]string{"url": "https://m", "model": "small"}}}}}}}
	for _, plane := range []string{"serve", "base"} {
		llm.Status.Planes = planeDeployed(llm.Status.Planes, "llm-eu", plane, "p1", common.AppStatus{})
	}
	return []client.Object{
		data, llm, apps, spokeOn("bare", "", ""),
		gatewaySecret("data-eu"), gatewaySecret("llm-eu"), gatewaySecret("legacy-dc"),
		&v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("llm")}, &v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("persistence")}, &v1beta1.ClusterBlueprint{ObjectMeta: fleetMeta("llm-v1.0.0")},
		blueprintRevision("persistence", "2.1.0", nil, planeAt("networking", "1.0.0"), planeAt("postgres", "16.0.0", "networking")),
		blueprintRevision("llm", "1.3.0", db, planeAt("serve", "1.0.0")), blueprintRevision("llm", "1.10.0", db, planeAt("serve", "2.0.0")),
		blueprintRevision("llm", "1.4.0", db, planeAt("serve", "2.0.0")),
		blueprintRevision("workload", "3.1.0", nil, planeAt("run", "1.0.0")),
		triggersOf(sourcesOf(planeRevision("postgres", "16.0.0", fleetComponent("db", "helmchart", `{"password":"`+neverShown+`","allowed":["$(context.planes.networking.podCIDR)"]}`)),
			v1beta1.ClusterPlaneSource{Name: "sizes", Type: "configmap-local"}, v1beta1.ClusterPlaneSource{Name: "notice", Type: "http-get", AutoUpdate: true}),
			v1beta1.ClusterPlaneTrigger{Name: "nightly", Source: v1beta1.ClusterPlaneTriggerSource{Type: v1beta1.PlaneTriggerSchedule},
				Operation: v1beta1.ClusterPlaneTriggerOperation{Template: "backup", ServiceAccountName: "database-operations"}}),
		planeRevision("serve", "1.0.0", fleetComponent("api", "webservice", `{"image":"a","env":[{"value":"pg://$(context.requires.db.planes.postgres.host):$(context.requires.db.planes.postgres.port)"}]}`),
			fleetComponent("tenant", "k8s-objects@v1", `{"objects":[{"apiVersion":"core.oam.dev/v1alpha1","kind":"TenantPlane","spec":{"x":"$(context.requires.db.planes.postgres.host)"}}]}`)),
		planeRevision("run", "1.0.0", fleetComponent("config", "config-map", `{"models":"$(context.requires.models)","where":"$(context.cluster.name)"}`)),
		&v1beta1.ClusterRollout{ObjectMeta: fleetMeta("llm-v1-4-0"), Spec: v1beta1.ClusterRolloutSpec{TargetBlueprint: &v1beta1.ClusterRolloutTarget{Name: "llm"}}, Status: v1beta1.ClusterRolloutStatus{Phase: v1beta1.RolloutProgressing}},
	}
}

// visiting is a call by user outside any project, as VelaUX's sign-in check leaves it.
func visiting(user string, roles ...string) context.Context {
	return utils.WithUserInProject(context.Background(), user, "", roles)
}

// fleetCall is a request the hub below was sent, and by whom.
type fleetCall struct{ verb, kind, by, group string }

type fleetHub struct {
	svc   *clusterInfraServiceImpl
	cli   client.Client
	mu    sync.Mutex
	calls []fleetCall
	// fail answers a call with an error.
	fail func(verb, kind string) error
	// refuse is fail for who asks.
	refuse func(fleetCall) error
}

func (h *fleetHub) see(ctx context.Context, verb string, o runtime.Object) error {
	gvk, _ := apiutil.GVKForObject(o, common2.Scheme)
	call := fleetCall{verb: verb, kind: gvk.Kind}
	if u, ok := request.UserFrom(ctx); ok && u != nil {
		call.by, call.group = u.GetName(), u.GetGroups()[0]
	}
	h.mu.Lock()
	h.calls = append(h.calls, call)
	h.mu.Unlock()
	if h.refuse != nil {
		if err := h.refuse(call); err != nil {
			return err
		}
	}
	if h.fail != nil {
		return h.fail(verb, gvk.Kind)
	}
	return nil
}

func aFleetHub(t *testing.T, objs ...client.Object) *fleetHub {
	t.Helper()
	require.NoError(t, features.APIServerMutableFeatureGate.Set("EnableImpersonation=true"))
	h := &fleetHub{}
	h.cli = fake.NewClientBuilder().WithScheme(common2.Scheme).WithObjects(objs...).WithInterceptorFuncs(interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
			if err := h.see(ctx, "get", o); err != nil {
				return err
			}
			return c.Get(ctx, key, o, opts...)
		},
		List: func(ctx context.Context, c client.WithWatch, l client.ObjectList, opts ...client.ListOption) error {
			if err := h.see(ctx, "list", l); err != nil {
				return err
			}
			return c.List(ctx, l, opts...)
		},
		Patch: func(ctx context.Context, c client.WithWatch, o client.Object, p client.Patch, opts ...client.PatchOption) error {
			if err := h.see(ctx, "patch", o); err != nil {
				return err
			}
			return c.Patch(ctx, o, p, opts...)
		},
		Update: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.UpdateOption) error {
			if err := h.see(ctx, "update", o); err != nil {
				return err
			}
			return c.Update(ctx, o, opts...)
		},
		Create: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.CreateOption) error {
			if err := h.see(ctx, "create", o); err != nil {
				return err
			}
			return c.Create(ctx, o, opts...)
		},
		Delete: func(ctx context.Context, c client.WithWatch, o client.Object, opts ...client.DeleteOption) error {
			if err := h.see(ctx, "delete", o); err != nil {
				return err
			}
			return c.Delete(ctx, o, opts...)
		},
		SubResourcePatch: func(ctx context.Context, c client.Client, sub string, o client.Object, p client.Patch, opts ...client.SubResourcePatchOption) error {
			if err := h.see(ctx, "patch "+sub, o); err != nil {
				return err
			}
			return c.SubResource(sub).Patch(ctx, o, p, opts...)
		},
		SubResourceUpdate: func(ctx context.Context, c client.Client, sub string, o client.Object, opts ...client.SubResourceUpdateOption) error {
			if err := h.see(ctx, "update "+sub, o); err != nil {
				return err
			}
			return c.SubResource(sub).Update(ctx, o, opts...)
		},
	}).WithStatusSubresource(&v1beta1.ClusterRollout{}, &v1beta1.SpokeCluster{}, &v1beta1.SharedInfrastructure{}).Build()
	plain := fake.NewClientBuilder().WithScheme(common2.Scheme).Build()
	store, err := kubeapi.New(context.Background(), datastore.Config{Database: "kubevela"}, plain)
	require.NoError(t, err)
	require.NoError(t, store.Add(context.Background(), &model.Cluster{Name: "llm-eu", Alias: "Models, Europe"}))
	h.svc = &clusterInfraServiceImpl{RBACService: updaters{}, KubeClient: utils.NewAuthClient(h.cli), Store: store}
	return h
}

func clusterNames(clusters []*apisv1.FleetCluster) []string {
	out := []string{}
	for _, c := range clusters {
		out = append(out, c.Metadata.Name)
	}
	return out
}

func TestTheFleetIsManagedClustersAndTheRestJoined(t *testing.T) {
	objs := aFleet()
	for _, o := range objs {
		if b, ok := o.(*v1beta1.ClusterBlueprint); ok && b.Name == "llm" {
			b.Status.LatestRevision = "llm-v1.10.0"
		}
	}
	h := aFleetHub(t, objs...)
	got, err := h.svc.ListClusters(visiting("niamh"))
	require.NoError(t, err)
	assert.Equal(t, []string{"local", "apps-eu", "bare", "data-eu", "llm-eu", "legacy-dc"}, clusterNames(got.Clusters))
	by := map[string]*apisv1.FleetCluster{}
	for _, c := range got.Clusters {
		by[c.Metadata.Name] = c
		assert.Equal(t, c.Metadata.Name == "local" || c.Metadata.Name == "legacy-dc", c.Unmanaged, c.Metadata.Name)
	}
	assert.Equal(t, &apisv1.FleetPool{Name: "stores", Namespace: fleetNamespace}, by["data-eu"].Pool)
	assert.Nil(t, by["llm-eu"].Pool, "a label is not enough to be a pool's")

	llm := by["llm-eu"]
	assert.Equal(t, "Models, Europe", llm.Alias)
	assert.Equal(t, "llm-v1.10.0", llm.Newest)
	assert.Equal(t, "serve-v1.0.0", llm.Blueprint.Planes[0].Ref.Revision, "the revision it is on, not the one it is going to")
	assert.Len(t, llm.Status.Requirements, 2)
	assert.Nil(t, by["bare"].Blueprint)
}

func TestARolloutIsRollingUntilItIsOver(t *testing.T) {
	for name, tc := range map[string]struct {
		phase v1beta1.ClusterRolloutPhase
		uid   types.UID
		want  bool
	}{
		"going":                    {v1beta1.RolloutProgressing, "llm-v1-4-0", true},
		"not started":              {"", "llm-v1-4-0", true},
		"over":                     {v1beta1.RolloutSucceeded, "llm-v1-4-0", false},
		"another of the same name": {v1beta1.RolloutProgressing, "newer", false},
	} {
		t.Run(name, func(t *testing.T) {
			objs := aFleet()
			for _, o := range objs {
				if r, ok := o.(*v1beta1.ClusterRollout); ok {
					r.UID, r.Status.Phase = tc.uid, tc.phase
				}
			}
			got, err := aFleetHub(t, objs...).svc.DetailCluster(visiting("niamh"), "llm-eu")
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.Rolling)
		})
	}
}

func TestAClusterThatIsNotManagedOrNotThere(t *testing.T) {
	other := spokeOn("twice", "", "")
	other.Namespace = "elsewhere"
	h := aFleetHub(t, append(aFleet(), spokeOn("twice", "", ""), other)...)
	ctx := visiting("niamh")
	for _, name := range []string{"legacy-dc", "local", "gone"} {
		_, err := h.svc.DetailCluster(ctx, name)
		assert.ErrorIs(t, err, bcode.ErrSpokeClusterNotExist, name)
		_, err = h.svc.Graph(ctx, name)
		assert.ErrorIs(t, err, bcode.ErrSpokeClusterNotExist, name)
		_, err = h.svc.ListClusterResources(ctx, name)
		assert.ErrorIs(t, err, bcode.ErrSpokeClusterNotExist, name)
		assert.ErrorIs(t, h.svc.SetBlueprint(ctx, name, nil), bcode.ErrSpokeClusterNotExist, name)
	}
	assert.Error(t, h.svc.SetBlueprint(ctx, "twice", nil), "which of two is not guessed")
	assert.NotContains(t, h.calls, fleetCall{"patch", "SpokeCluster", "niamh", utils.UXReaderGroup})
}

func fired(at string, result v1beta1.SpokeTriggerResult, operation string) v1beta1.SpokeClusterTriggerFiring {
	when, _ := time.Parse(time.RFC3339, at)
	return v1beta1.SpokeClusterTriggerFiring{Time: metav1.NewTime(when), Result: result, Operation: operation}
}

func startedFor(label, on, name string, phase v2alpha1.OperationPhase) *v2alpha1.Operation {
	op := &v2alpha1.Operation{ObjectMeta: fleetMeta(name), Status: v2alpha1.OperationStatus{Phase: phase}}
	op.Labels = map[string]string{label: on}
	return op
}

func TestTheOperationsThatTriggersStarted(t *testing.T) {
	backup := v1beta1.SpokeClusterTrigger{Plane: "postgres", Name: "nightly", Schedule: "0 2 * * *", Template: "backup", History: []v1beta1.SpokeClusterTriggerFiring{
		fired("2026-12-25T02:00:00Z", v1beta1.SpokeTriggerStarted, "nightly-2"), fired("2026-12-24T02:00:00Z", v1beta1.SpokeTriggerStarted, "nightly-1")}}
	c := spokeOn("backed-up", "", "")
	c.Status.Triggers = []v1beta1.SpokeClusterTrigger{backup}
	quiet := spokeOn("quiet", "", "")
	quiet.Status.Triggers = []v1beta1.SpokeClusterTrigger{{Plane: "postgres", Name: "nightly", Template: "backup"}}
	shared := &v1beta1.SharedInfrastructure{ObjectMeta: fleetMeta("backed-up")}
	shared.Status.Triggers = []v1beta1.SpokeClusterTrigger{backup}
	elsewhere := startedFor(labelTriggerCluster, "backed-up", "other", v2alpha1.OperationPhaseFailed)
	elsewhere.Namespace = "elsewhere"
	h := aFleetHub(t, c, quiet, shared, elsewhere, startedFor(labelTriggerCluster, "backed-up", "nightly-2", ""), startedFor(labelTriggerCluster, "backed-up", "nightly-1", v2alpha1.OperationPhaseSucceeded),
		startedFor(labelTriggerInfrastructure, "backed-up", "shared-1", v2alpha1.OperationPhaseRunning))
	ctx := visiting("niamh")

	got, err := h.svc.DetailCluster(ctx, "backed-up")
	require.NoError(t, err)
	require.Len(t, got.Status.Triggers, 1)
	assert.Equal(t, "nightly-2", got.Status.Triggers[0].History[0].Operation)
	assert.Equal(t, map[string]v2alpha1.OperationPhase{"nightly-2": v2alpha1.OperationPhasePending, "nightly-1": v2alpha1.OperationPhaseSucceeded}, got.Status.Operations)
	assert.Contains(t, h.calls, fleetCall{"list", "OperationList", "niamh", utils.UXReaderGroup})

	got, err = h.svc.DetailSharedInfrastructure(ctx, fleetNamespace, "backed-up")
	require.NoError(t, err)
	require.Len(t, got.Status.Triggers, 1)
	assert.Equal(t, map[string]v2alpha1.OperationPhase{"shared-1": v2alpha1.OperationPhaseRunning}, got.Status.Operations)

	h.calls = nil
	_, err = h.svc.DetailCluster(ctx, "quiet")
	require.NoError(t, err)
	assert.False(t, slices.ContainsFunc(h.calls, func(c fleetCall) bool { return c.kind == "OperationList" }), "nothing fired yet")

	h.fail = func(verb, kind string) error {
		if kind == "OperationList" {
			return apierrors.NewForbidden(v2alpha1.SchemeGroupVersion.WithResource("operations").GroupResource(), "", errors.New("no"))
		}
		return nil
	}
	got, err = h.svc.DetailCluster(ctx, "backed-up")
	require.NoError(t, err, "a cluster is shown to who may not see Operations")
	assert.Len(t, got.Status.Triggers, 1)
	assert.Nil(t, got.Status.Operations)
}

func TestTheClusterGraph(t *testing.T) {
	inData := apisv1.PlaneFlow{From: apisv1.PlaneFlowEnd{Of: "data-eu", Plane: "networking"}, To: apisv1.PlaneFlowEnd{Of: "data-eu", Plane: "postgres"},
		Items: []apisv1.PlaneFlowItem{{Read: "context.planes.networking.podCIDR", Property: "db.allowed.0", Value: "10.42.0.0/16"}}}
	toLLM := apisv1.PlaneFlow{From: apisv1.PlaneFlowEnd{Of: "data-eu", Plane: "postgres"}, To: apisv1.PlaneFlowEnd{Of: "llm-eu", Plane: "serve"},
		Items: []apisv1.PlaneFlowItem{{Read: "db.planes.postgres.host", Property: "api.env.0.value", Value: "pg.eu"}, {Read: "db.planes.postgres.port", Property: "api.env.0.value"}}}
	toApps := apisv1.PlaneFlow{From: apisv1.PlaneFlowEnd{Of: "llm-eu", Plane: "serve"}, To: apisv1.PlaneFlowEnd{Of: "apps-eu", Plane: "run"},
		Items: []apisv1.PlaneFlowItem{{Read: "models[*].planes.serve.model", Property: "config.models", Value: "small"}, {Read: "models[*].planes.serve.url", Property: "config.models", Value: "https://m"}}}
	for name, tc := range map[string]struct {
		clusters []string
		flows    []apisv1.PlaneFlow
	}{
		"":        {[]string{"local", "apps-eu", "bare", "data-eu", "llm-eu", "legacy-dc"}, []apisv1.PlaneFlow{toApps, inData, toLLM}},
		"llm-eu":  {[]string{"apps-eu", "data-eu", "llm-eu"}, []apisv1.PlaneFlow{toApps, inData, toLLM}},
		"data-eu": {[]string{"data-eu", "llm-eu"}, []apisv1.PlaneFlow{inData, toLLM}},
		"bare":    {[]string{"bare"}, []apisv1.PlaneFlow{}},
	} {
		t.Run("of "+name, func(t *testing.T) {
			got, err := aFleetHub(t, aFleet()...).svc.Graph(visiting("niamh"), name)
			require.NoError(t, err)
			assert.Equal(t, tc.clusters, clusterNames(got.Clusters))
			assert.Equal(t, tc.flows, got.Flows)
		})
	}
}

// madeInLLM is what the planes made in llm-eu: a Deployment with a pod, a ConfigMap that has gone, and a Secret.
func madeInLLM(t *testing.T) []client.Object {
	at := func(name string) metav1.ObjectMeta { return metav1.ObjectMeta{Namespace: "llm", Name: name} }
	deploy := &appsv1.Deployment{ObjectMeta: at("api"), Spec: appsv1.DeploymentSpec{Replicas: ptr.To(int32(1))}}
	secret := &corev1.Secret{ObjectMeta: at("keys"), Data: map[string][]byte{"token": []byte(neverShown)}}
	deploy.UID = "deploy"
	set := &appsv1.ReplicaSet{ObjectMeta: at("api-1")}
	set.UID = "set"
	set.OwnerReferences = []metav1.OwnerReference{{APIVersion: "apps/v1", Kind: "Deployment", Name: "api", UID: "deploy"}}
	return []client.Object{trackerOf(t, "llm-eu", "serve", "llm-eu", deploy, secret), trackerOf(t, "llm-eu", "base", "llm-eu", &corev1.ConfigMap{ObjectMeta: at("gone")}),
		// What is no plane's, beside those that are.
		trackerOf(t, "llm-eu", "other", "llm-eu", &corev1.ConfigMap{ObjectMeta: at("not-a-planes")}), deploy, secret, set}
}

func TestWhatThePlanesMade(t *testing.T) {
	h := aFleetHub(t, append(aFleet(), madeInLLM(t)...)...)
	var mu sync.Mutex
	var at []string
	h.svc.KubeClient = utils.NewAuthClient(interceptor.NewClient(h.cli.(client.WithWatch), interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
			mu.Lock()
			defer mu.Unlock()
			at = append(at, multicluster.ClusterNameInContext(ctx))
			return c.Get(ctx, key, o, opts...)
		},
	}))
	got, err := h.svc.ListClusterResources(visiting("niamh"), "llm-eu")
	require.NoError(t, err)
	require.Len(t, got.Resources, 3)
	gone, deploy, secret := got.Resources[0], got.Resources[1], got.Resources[2]
	assert.Equal(t, []string{"base", "ConfigMap", "gone", "llm-eu"}, []string{gone.Plane, gone.Kind, gone.Name, gone.Cluster})
	assert.True(t, gone.Missing)
	assert.Equal(t, []string{"serve", "Deployment", "api", "made"}, []string{deploy.Plane, deploy.Kind, deploy.Name, deploy.Component})
	require.Len(t, deploy.ResourceTree.LeafNodes, 1)
	assert.Equal(t, "ReplicaSet", deploy.ResourceTree.LeafNodes[0].Kind)
	assert.Equal(t, []string{"serve", "Secret", "keys"}, []string{secret.Plane, secret.Kind, secret.Name})
	assert.False(t, secret.Missing || secret.Unread)
	assert.Empty(t, secret.ResourceTree.HealthStatus)
	require.NotEmpty(t, at)
	for _, cluster := range at {
		assert.Equal(t, "llm-eu", cluster, "read in the cluster, not on the hub")
	}
	for _, c := range h.calls {
		assert.NotEqual(t, "Secret", c.kind, "no Secret is read")
	}

	none, err := h.svc.ListClusterResources(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	assert.Equal(t, []apisv1.PlaneResource{}, none.Resources)
}

// Until an older version's objects are cleaned up there are several records, and the newest says what is kept.
func TestWhatAPlaneMadeIsReadOfEachOfItsRecords(t *testing.T) {
	config := func(name string) client.Object {
		return &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "llm", Name: name}}
	}
	old, now := trackerOf(t, "llm-eu", "serve", "llm-eu", config("kept"), config("dropped"), config("old")), trackerOf(t, "llm-eu", "serve", "llm-eu", config("kept"), config("dropped"))
	now.Name, now.Spec.ApplicationGeneration = "newer", 2
	now.Spec.ManagedResources[1].Deleted = true
	revisions := trackerOf(t, "llm-eu", "serve", "llm-eu", config("a-revision"))
	revisions.Name, revisions.Spec.Type = "revisions", v1beta1.ResourceTrackerTypeComponentRevision
	before := trackerOf(t, "llm-eu", "serve", "llm-eu", config("before"))
	before.Name, before.Labels[oam.LabelAppUID] = "before", "an-earlier-one"
	theirs := trackerOf(t, "llm-eu", "serve", "llm-eu", config("theirs"))
	theirs.Name, theirs.Labels[oam.LabelAppNamespace] = "theirs", "elsewhere"
	h := aFleetHub(t, append(aFleet(), old, now, revisions, before, theirs)...)
	got, err := h.svc.ListClusterResources(visiting("niamh"), "llm-eu")
	require.NoError(t, err)
	var names []string
	for _, r := range got.Resources {
		names = append(names, r.Name)
	}
	assert.Equal(t, []string{"kept", "old"}, names)
}

func TestAFluxReleaseIsShownWithoutItsSecrets(t *testing.T) {
	at := func(name string) metav1.ObjectMeta {
		return metav1.ObjectMeta{Namespace: "llm", Name: name, Labels: map[string]string{"helm.toolkit.fluxcd.io/name": "chart", "helm.toolkit.fluxcd.io/namespace": "llm"}}
	}
	release := &unstructured.Unstructured{}
	release.SetAPIVersion("helm.toolkit.fluxcd.io/v2beta1")
	release.SetKind("HelmRelease")
	release.SetNamespace("llm")
	release.SetName("chart")
	h := aFleetHub(t, append(aFleet(), trackerOf(t, "llm-eu", "serve", "llm-eu", release), release,
		&corev1.ConfigMap{ObjectMeta: at("settings")}, &corev1.Secret{ObjectMeta: at("password"), Data: map[string][]byte{"token": []byte(neverShown)}})...)
	got, err := h.svc.ListClusterResources(visiting("niamh"), "llm-eu")
	require.NoError(t, err)
	require.Len(t, got.Resources, 1)
	require.False(t, got.Resources[0].Unread)
	var kinds []string
	for _, l := range got.Resources[0].ResourceTree.LeafNodes {
		kinds = append(kinds, l.Kind)
	}
	assert.Equal(t, []string{"ConfigMap"}, kinds)
	for _, c := range h.calls {
		assert.NotEqual(t, "Secret", c.kind)
	}
}

func TestSecretsMadeForAnObjectAreNotReadEither(t *testing.T) {
	h := aFleetHub(t, gatewaySecret("one"))
	cli := withoutSecrets{h.svc.KubeClient}
	loose := &unstructured.Unstructured{}
	loose.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("Secret"))
	looseList := &unstructured.UnstructuredList{}
	looseList.SetGroupVersionKind(corev1.SchemeGroupVersion.WithKind("SecretList"))
	key := client.ObjectKey{Namespace: "vela-system", Name: "one"}
	for _, o := range []client.Object{&corev1.Secret{}, loose} {
		assert.True(t, apierrors.IsForbidden(cli.Get(context.Background(), key, o)))
	}
	for _, l := range []client.ObjectList{&corev1.SecretList{}, looseList} {
		assert.True(t, apierrors.IsForbidden(cli.List(context.Background(), l)))
	}
	assert.Empty(t, h.calls)
	assert.NoError(t, cli.List(context.Background(), &corev1.ConfigMapList{}))
}

func TestAClusterOutOfReachIsNotAskedForItsResources(t *testing.T) {
	objs := append(aFleet(), madeInLLM(t)...)
	for _, o := range objs {
		if sc, ok := o.(*v1beta1.SpokeCluster); ok {
			sc.Status.Connection = v1beta1.ConnectionStateDisconnected
		}
	}
	h := aFleetHub(t, objs...)
	got, err := h.svc.ListClusterResources(visiting("niamh"), "llm-eu")
	require.NoError(t, err)
	require.Len(t, got.Resources, 3)
	assert.True(t, got.Resources[1].Unread)
	assert.False(t, got.Resources[1].Missing)
	for _, c := range h.calls {
		assert.NotEqual(t, "Deployment", c.kind)
	}
}

func TestNoCredentialLeavesTheHub(t *testing.T) {
	h := aFleetHub(t, append(aFleet(), madeInLLM(t)...)...)
	ctx := visiting("niamh", model.RoleAdmin)
	for name, read := range map[string]func() (interface{}, error){
		"the list":      func() (interface{}, error) { return h.svc.ListClusters(ctx) },
		"a cluster":     func() (interface{}, error) { return h.svc.DetailCluster(ctx, "llm-eu") },
		"the graph":     func() (interface{}, error) { return h.svc.Graph(ctx, "") },
		"its graph":     func() (interface{}, error) { return h.svc.Graph(ctx, "data-eu") },
		"its resources": func() (interface{}, error) { return h.svc.ListClusterResources(ctx, "llm-eu") },
		"the choices":   func() (interface{}, error) { return h.svc.ListBlueprintChoices(ctx, "llm-eu") },
	} {
		t.Run(name, func(t *testing.T) {
			got, err := read()
			require.NoError(t, err)
			raw, err := json.Marshal(got)
			require.NoError(t, err)
			assert.NotContains(t, string(raw), neverShown)
			assert.NotContains(t, string(raw), "aHVudGVyMg", "nor in base64")
			assert.NotContains(t, string(raw), "credential")
		})
	}
}

func TestTheFleetIsReadAndChangedAsThePerson(t *testing.T) {
	admin := visiting("cormac", model.RoleAdmin)
	for name, tc := range map[string]struct {
		ctx    context.Context
		person fleetCall
	}{
		"a viewer": {visiting("niamh"), fleetCall{by: "niamh", group: utils.UXReaderGroup}},
		"an admin": {admin, fleetCall{by: "cormac", group: utils.UXAdminGroup}},
	} {
		t.Run(name, func(t *testing.T) {
			h := aFleetHub(t, append(aFleet(), madeInLLM(t)...)...)
			_, err := h.svc.ListClusters(tc.ctx)
			require.NoError(t, err)
			_, err = h.svc.Graph(tc.ctx, "llm-eu")
			require.NoError(t, err)
			_, err = h.svc.ListClusterResources(tc.ctx, "llm-eu")
			require.NoError(t, err)
			_, err = h.svc.ListBlueprintChoices(tc.ctx, "llm-eu")
			require.NoError(t, err)
			require.NoError(t, h.svc.SetBlueprint(tc.ctx, "llm-eu", &v1beta1.BlueprintReference{Name: "llm", Revision: "llm-v1.3.0"}))
			seen := map[string]bool{}
			for _, c := range h.calls {
				seen[c.verb+" "+c.kind] = true
				if c.kind == "SecretList" || c.kind == "ManagedClusterList" {
					assert.Equal(t, []string{utils.UXServerUser, utils.UXAdminGroup}, []string{c.by, c.group}, "which clusters are joined is VelaUX's to list")
					continue
				}
				if c.kind == "OperationTemplateList" {
					assert.Equal(t, []string{utils.UXServerUser, utils.UXAdminGroup}, []string{c.by, c.group}, "whoever may move a cluster is told what runs first")
					continue
				}
				assert.Equal(t, []string{tc.person.by, tc.person.group}, []string{c.by, c.group}, "%s %s", c.verb, c.kind)
			}
			for _, call := range []string{"list SpokeClusterList", "list ResourceTrackerList", "get Deployment", "patch SpokeCluster", "list SecretList"} {
				assert.True(t, seen[call], call)
			}
		})
	}
}

func TestSetClusterBlueprint(t *testing.T) {
	refused := func(why string) func(string, string) error {
		return func(verb, kind string) error {
			if verb == "patch" {
				return &apierrors.StatusError{ErrStatus: metav1.Status{Status: metav1.StatusFailure, Code: 403, Reason: metav1.StatusReasonForbidden,
					Message: `admission webhook "validating.core.oam.dev.v1beta1.spokeclusters" denied the request: ` + why}}
			}
			return nil
		}
	}
	breaks := "detaching its blueprint from SpokeCluster data-eu would break what others require: llm-eu requires persistence >=2.0.0"
	patchFails := func(err error) func(string, string) error {
		return func(verb, _ string) error {
			if verb == "patch" {
				return err
			}
			return nil
		}
	}
	spokes := schema.GroupResource{Group: "core.oam.dev", Resource: "spokeclusters"}
	for name, tc := range map[string]struct {
		cluster string
		ref     *v1beta1.BlueprintReference
		fail    func(verb, kind string) error
		status  int32
		says    string
		want    *v1beta1.BlueprintReference
	}{
		"another blueprint":                 {cluster: "data-eu", ref: &v1beta1.BlueprintReference{Name: "llm"}, want: &v1beta1.BlueprintReference{Name: "llm"}},
		"a pinned version":                  {cluster: "data-eu", ref: &v1beta1.BlueprintReference{Name: "llm", Revision: "llm-v1.4.0"}, want: &v1beta1.BlueprintReference{Name: "llm", Revision: "llm-v1.4.0"}},
		"no longer pinned":                  {cluster: "pinned", ref: &v1beta1.BlueprintReference{Name: "llm"}, want: &v1beta1.BlueprintReference{Name: "llm"}},
		"detached":                          {cluster: "pinned"},
		"a blueprint that is not there":     {cluster: "data-eu", ref: &v1beta1.BlueprintReference{Name: "nope"}, status: 400, says: "there is no blueprint nope in namespace platform"},
		"a version that is not there":       {cluster: "data-eu", ref: &v1beta1.BlueprintReference{Name: "llm", Revision: "llm-v9.0.0"}, status: 400, says: "blueprint llm has no version llm-v9.0.0"},
		"a version of another blueprint":    {cluster: "data-eu", ref: &v1beta1.BlueprintReference{Name: "llm", Revision: "persistence-v2.1.0"}, status: 400, says: "blueprint llm has no version persistence-v2.1.0"},
		"what others rely on":               {cluster: "data-eu", fail: refused(breaks), status: 400, says: breaks},
		"somebody Kubernetes does not let":  {cluster: "data-eu", fail: patchFails(apierrors.NewForbidden(spokes, "data-eu", errors.New("no"))), status: 403, says: "you don't have permission to do this on the hub"},
		"one changed at the same time":      {cluster: "data-eu", fail: patchFails(apierrors.NewConflict(spokes, "data-eu", errors.New("no"))), status: 409, says: "changed at the same time"},
		"a value the API server won't take": {cluster: "data-eu", fail: patchFails(apierrors.NewInvalid(v1beta1.SpokeClusterGroupVersionKind.GroupKind(), "data-eu", nil)), status: 400, says: "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			pinned := spokeOn("pinned", "llm", "llm-v1.3.0")
			pinned.Spec.BlueprintRef.Revision = "llm-v1.3.0"
			h := aFleetHub(t, append(aFleet(), pinned)...)
			key := client.ObjectKey{Namespace: fleetNamespace, Name: tc.cluster}
			was, now := &v1beta1.SpokeCluster{}, &v1beta1.SpokeCluster{}
			require.NoError(t, h.cli.Get(context.Background(), key, was))
			h.fail = tc.fail
			err := h.svc.SetBlueprint(visiting("niamh"), tc.cluster, tc.ref)
			h.fail = nil
			require.NoError(t, h.cli.Get(context.Background(), key, now))
			if tc.status != 0 {
				var why *bcode.Bcode
				require.ErrorAs(t, err, &why)
				assert.Equal(t, tc.status, why.HTTPCode)
				assert.Contains(t, why.Message, tc.says)
				assert.NotContains(t, why.Message, "admission webhook")
				assert.Equal(t, was, now, "nothing changed")
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, now.Spec.BlueprintRef)
			assert.Equal(t, was.Spec.Credential, now.Spec.Credential)
			assert.Equal(t, was.Annotations, now.Annotations, "what others require is never broken from here")
		})
	}
}

func TestBlueprintChoices(t *testing.T) {
	elsewhere := &v1beta1.ClusterBlueprint{ObjectMeta: metav1.ObjectMeta{Namespace: "elsewhere", Name: "theirs"}}
	got, err := aFleetHub(t, append(aFleet(), elsewhere)...).svc.ListBlueprintChoices(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	require.Len(t, got.Blueprints, 3)
	assert.Equal(t, apisv1.BlueprintChoice{Name: "llm", Revisions: []apisv1.BlueprintRevisionChoice{{Name: "llm-v1.10.0", Version: "1.10.0"}, {Name: "llm-v1.4.0", Version: "1.4.0"}, {Name: "llm-v1.3.0", Version: "1.3.0"}}}, got.Blueprints[0])
	assert.Empty(t, got.Blueprints[1].Revisions, "llm-v1.0.0 is a blueprint, not a version of llm")
}

func TestWhatKeepsTheFleetFromBeingRead(t *testing.T) {
	for name, tc := range map[string]struct {
		err  error
		want *bcode.Bcode
	}{
		"a KubeVela without the kinds":        {&meta.NoKindMatchError{GroupKind: v1beta1.SpokeClusterGroupVersionKind.GroupKind()}, bcode.ErrClusterInfraNotServed},
		"access rules that do not allow them": {apierrors.NewForbidden(schema.GroupResource{Resource: "spokeclusters"}, "", errors.New("no")), bcode.ErrClusterInfraForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			h := aFleetHub(t, aFleet()...)
			h.fail = func(verb, kind string) error {
				if verb == "list" && kind == "SpokeClusterList" {
					return tc.err
				}
				return nil
			}
			_, err := h.svc.ListClusters(visiting("niamh"))
			var why *bcode.Bcode
			require.ErrorAs(t, err, &why)
			assert.Equal(t, tc.want.BusinessCode, why.BusinessCode)
		})
	}
}

// What the pages read, the group a viewer acts in may read: nothing falls back to VelaUX's own account.
func TestAViewerMayReadWhatTheClusterPagesAskFor(t *testing.T) {
	for _, resource := range []string{"spokeclusters", "sharedinfrastructures", "clusterblueprints", "clusterblueprintrevisions", "clusterplanes", "clusterplanerevisions", "clusterpools", "clusterrollouts", "clusterrolloutstrategies", "resourcetrackers", "operations"} {
		for _, verb := range []string{"get", "list"} {
			assert.True(t, slices.ContainsFunc(uxReaderRules, func(r rbacv1.PolicyRule) bool {
				return slices.Contains(r.APIGroups, v1beta1.Group) && slices.Contains(r.Resources, resource) && slices.Contains(r.Verbs, verb)
			}), "%s %s", verb, resource)
		}
	}
}
