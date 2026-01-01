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
	"maps"
	"slices"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// clustersMay is what VelaUX's roles let the person do to clusters: actions by cluster, with "" for every cluster.
type clustersMay struct {
	RBACService
	may map[string][]string
}

func (c clustersMay) Allows(_ context.Context, resource string, path func(string) string, actions ...string) (bool, error) {
	if resource != "cluster" {
		return false, nil
	}
	return slices.Contains(c.may[""], actions[0]) || slices.Contains(c.may[path("clusterName")], actions[0]), nil
}

var everyCluster = map[string][]string{"": {"list", "detail", "operate"}}

func labelled(name string, labels map[string]string) client.Object {
	s := gatewaySecret(name)
	set := maps.Clone(s.Labels)
	if set == nil {
		set = map[string]string{}
	}
	maps.Copy(set, labels)
	s.Labels = set
	return s
}

func onClustersOp(name string, labels map[string]string, clusters ...string) *v2alpha1.Operation {
	return &v2alpha1.Operation{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name, Labels: labels},
		Spec: v2alpha1.OperationSpec{Template: "check", Clusters: clusters}}
}

func poolOf(name string, members ...string) *v1beta1.ClusterPool {
	p := &v1beta1.ClusterPool{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}}
	for _, m := range members {
		p.Status.Members = append(p.Status.Members, v1beta1.ClusterPoolMember{Name: m})
	}
	return p
}

func spokeCalled(name string) *v1beta1.SpokeCluster {
	return &v1beta1.SpokeCluster{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: name}}
}

func clustersHub(t *testing.T, may map[string][]string, objs ...client.Object) *runHub {
	onApp := onClustersOp("rotate-db", nil, "web-1")
	onApp.Spec.Target = &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetComponent, Name: "db", Application: "payments"}
	h := runnableHub(t, append([]client.Object{
		spokeCalled("eu"), spokeCalled("web-1"), spokeCalled("web-2"), poolOf("web", "web-1", "web-2"), poolOf("empty"),
		&v1beta1.SharedInfrastructure{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "vpc"}},
		labelled("eu", map[string]string{"region": "eu", "cluster.core.oam.dev/cluster-endpoint-type": "x"}),
		labelled("web-1", map[string]string{"region": "eu", "pool": "web"}), labelled("web-2", map[string]string{"region": "us", "pool": "web"}),
		onApp,
		onClustersOp("by-hand", nil, "eu"),
		onClustersOp("by-trigger", map[string]string{"cluster.oam.dev/cluster": "eu", "cluster.oam.dev/trigger": "nightly"}, "eu"),
		onClustersOp("both-web", map[string]string{"cluster.oam.dev/pool": "web"}, "web-1", "web-2"),
		onClustersOp("web-before", map[string]string{"cluster.oam.dev/pool": "web"}, "web-0"),
		onClustersOp("one-web", nil, "web-2"),
		onClustersOp("vpc-check", map[string]string{"cluster.oam.dev/infrastructure": "vpc"}, "local"),
		onClustersOp("hub", nil, "local"),
	}, objs...)...)
	h.svc.RBACService = clustersMay{may: may}
	in := func(name string, set map[string]string) views.OperationTemplate {
		return offeredTemplate(t, name, v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeNone, ClusterSelector: &metav1.LabelSelector{MatchLabels: set}})
	}
	one := v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeCluster, ClusterSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"region": "eu"}}}
	goes := v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeCluster, Hook: &v2alpha1.OperationHook{Remove: &v2alpha1.OperationRemoval{}}}
	require.NoError(t, h.cli.Create(context.Background(), &v2alpha1.OperationTemplate{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "rotate-certs"}, Spec: v2alpha1.OperationTemplateSpec{Attach: one}}))
	hook := offeredTemplate(t, "hooked", v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeNone, ClusterSelector: &metav1.LabelSelector{}, Hook: &v2alpha1.OperationHook{}})
	h.templates["vela-system"] = []views.OperationTemplate{
		in("diagnose", nil), in("eu-only", map[string]string{"region": "eu"}), in("nowhere", map[string]string{"region": "ap"}), hook,
		offeredTemplate(t, "rotate-certs", one), offeredTemplate(t, "keep-data", goes),
		offeredTemplate(t, "blueprint-rollout", v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeNone}),
		offeredTemplate(t, "failover", v2alpha1.OperationAttach{Scope: v2alpha1.OperationAttachScopeApplication, ClusterSelector: &metav1.LabelSelector{}}),
	}
	return h
}

func atPlace(kind, name string) context.Context {
	place := ClusterPlace{Kind: kind, Name: name}
	if kind != ClusterPlaceCluster {
		place.Namespace = "vela-system"
	}
	return AtClusterPlace(utils.WithUserInProject(signedInAs("niamh", ""), "niamh", "", nil), place)
}

func TestOperationsOnClusters(t *testing.T) {
	h := clustersHub(t, everyCluster)
	for name, tc := range map[string]struct {
		ctx  context.Context
		want []string
	}{
		"a cluster's, by people and triggers and not on applications": {atPlace(ClusterPlaceCluster, "eu"), []string{"by-hand", "by-trigger"}},
		"a cluster of a pool has the pool's too":                      {atPlace(ClusterPlaceCluster, "web-1"), []string{"both-web"}},
		"a pool's, on clusters it had before too":                     {atPlace(ClusterPlacePool, "web"), []string{"both-web", "one-web", "web-before"}},
		"a pool with no clusters":                                     {atPlace(ClusterPlacePool, "empty"), []string{}},
		"shared infrastructure's, which run on the hub":               {atPlace(ClusterPlaceShared, "vpc"), []string{"vpc-check"}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := h.svc.ListClusterOperations(tc.ctx)
			require.NoError(t, err)
			names := []string{}
			for _, op := range got.Operations {
				names = append(names, op.Name)
				_, err := h.svc.DetailOperation(tc.ctx, "", "", op.Name)
				assert.NoError(t, err)
			}
			assert.Equal(t, tc.want, names)
			assert.Empty(t, got.Unreadable)
		})
	}
	for _, name := range []string{"rotate-db", "one-web", "hub", "gone"} {
		_, err := h.svc.DetailOperation(atPlace(ClusterPlaceCluster, "eu"), "", "", name)
		assert.ErrorIs(t, err, bcode.ErrOperationNotExist, name)
	}
	_, err := h.svc.ListClusterOperations(atPlace(ClusterPlacePool, "nope"))
	assert.ErrorIs(t, err, bcode.ErrNoSuchClusterPool)
}

func TestAnOperationIsNotShownToWhoMayNotSeeAllItsClusters(t *testing.T) {
	h := clustersHub(t, map[string][]string{"web-2": {"detail", "operate"}})
	got, err := h.svc.ListClusterOperations(atPlace(ClusterPlaceCluster, "web-2"))
	require.NoError(t, err)
	require.Len(t, got.Operations, 1)
	assert.Equal(t, "one-web", got.Operations[0].Name)
	_, err = h.svc.DetailOperation(atPlace(ClusterPlaceCluster, "web-2"), "", "", "both-web")
	assert.ErrorIs(t, err, bcode.ErrOperationNotExist)
}

func TestActingOnAnOperationOnClustersTakesOperateOnEach(t *testing.T) {
	running := onClustersOp("running", nil, "web-1", "web-2")
	running.Status.Phase = v2alpha1.OperationPhaseRunning
	for name, tc := range map[string]struct {
		may  map[string][]string
		want bool
	}{
		"on each":     {everyCluster, true},
		"on one":      {map[string][]string{"": {"list", "detail"}, "web-1": {"operate"}}, false},
		"only viewed": {map[string][]string{"": {"list", "detail"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			h := clustersHub(t, tc.may, running.DeepCopy())
			got, err := h.svc.DetailOperation(atPlace(ClusterPlacePool, "web"), "", "", "running")
			require.NoError(t, err)
			assert.Equal(t, tc.want, slices.Contains(got.May, v2alpha1.OperationActionTerminate))
		})
	}
}

func TestAPoolsOperationIsSkippedOnlyWhileItsClusterWaits(t *testing.T) {
	waits := func(op, going string) *v1beta1.SpokeCluster {
		sc := spokeCalled("web-3")
		sc.Annotations = map[string]string{v1beta1.AnnotationPoolMemberPlaced: "t0", v1beta1.AnnotationPoolMemberGoing: going}
		sc.Status.PoolOperations = []v1beta1.SpokeClusterPoolOperation{{Operation: op, When: v1beta1.PoolBeforeRemove, For: "t1", Result: v1beta1.PoolOperationFailed}}
		return sc
	}
	for name, tc := range map[string]struct {
		cluster *v1beta1.SpokeCluster
		phase   v2alpha1.OperationPhase
		dropped bool
	}{
		"its cluster waits for it":          {waits("drain", "t1"), v2alpha1.OperationPhaseFailed, false},
		"and for one that was ended":        {waits("drain", "t1"), v2alpha1.OperationPhaseCancelled, false},
		"its cluster waits for another":     {waits("drain-2", "t1"), v2alpha1.OperationPhaseFailed, true},
		"its cluster is to stay after all":  {waits("drain", ""), v2alpha1.OperationPhaseFailed, true},
		"its cluster is gone":               {nil, v2alpha1.OperationPhaseFailed, true},
		"it is still going, whatever waits": {waits("drain-2", "t1"), v2alpha1.OperationPhaseRunning, false},
	} {
		t.Run(name, func(t *testing.T) {
			op := onClustersOp("drain", map[string]string{"cluster.oam.dev/pool": "web"}, "web-3")
			op.Spec.Pool = &v2alpha1.OperationPool{Name: "web", Cluster: "web-3", When: string(v1beta1.PoolBeforeRemove)}
			op.Status.Phase = tc.phase
			objs := []client.Object{op}
			if tc.cluster != nil {
				objs = append(objs, tc.cluster)
			}
			h := clustersHub(t, everyCluster, objs...)
			got, err := h.svc.DetailOperation(atPlace(ClusterPlacePool, "web"), "", "", "drain")
			require.NoError(t, err)
			assert.Equal(t, tc.dropped, got.Dropped)
			assert.Equal(t, !tc.dropped, slices.Contains(got.May, v2alpha1.OperationActionSkip))
		})
	}
}

func TestTheOperationsOfferedOnClusters(t *testing.T) {
	h := clustersHub(t, everyCluster)
	for name, tc := range map[string]struct {
		ctx  context.Context
		want []string
	}{
		"a cluster":               {atPlace(ClusterPlaceCluster, "eu"), []string{"diagnose", "eu-only", "rotate-certs"}},
		"one it does not match":   {atPlace(ClusterPlaceCluster, "web-2"), []string{"diagnose"}},
		"a pool, for any of it":   {atPlace(ClusterPlacePool, "web"), []string{"diagnose", "eu-only"}},
		"a pool with no clusters": {atPlace(ClusterPlacePool, "empty"), []string{}},
		"shared infrastructure":   {atPlace(ClusterPlaceShared, "vpc"), []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := h.svc.ListClusterOperationTemplates(tc.ctx)
			require.NoError(t, err)
			names := []string{}
			for _, o := range got.Templates {
				names = append(names, o.Name)
				assert.Equal(t, []apisv1.OperationTemplateTarget{{}}, o.Targets)
			}
			assert.Equal(t, tc.want, names)
		})
	}

	detail, err := h.svc.DetailClusterOperationTemplate(atPlace(ClusterPlacePool, "web"), "vela-system.eu-only")
	require.NoError(t, err)
	require.Len(t, detail.Clusters, 1, "only the clusters it fits")
	assert.Equal(t, "web-1", detail.Clusters[0].Name)

	detail, err = h.svc.DetailClusterOperationTemplate(atPlace(ClusterPlacePool, "web"), "vela-system.diagnose")
	require.NoError(t, err)
	assert.False(t, detail.Clusters[0].Disconnected)
	down := &v1beta1.SpokeCluster{}
	require.NoError(t, h.svc.KubeClient.Get(context.Background(), client.ObjectKey{Namespace: "vela-system", Name: "web-2"}, down))
	down.Status.Connection = v1beta1.ConnectionStateDisconnected
	require.NoError(t, h.svc.KubeClient.Update(context.Background(), down))
	detail, err = h.svc.DetailClusterOperationTemplate(atPlace(ClusterPlacePool, "web"), "vela-system.diagnose")
	require.NoError(t, err)
	assert.False(t, detail.Clusters[0].Disconnected)
	assert.True(t, detail.Clusters[1].Disconnected, "web-2 is known to be down")

	detail, err = h.svc.DetailClusterOperationTemplate(atPlace(ClusterPlaceCluster, "eu"), "vela-system.diagnose")
	require.NoError(t, err)
	assert.Equal(t, "eu", detail.Clusters[0].Labels["region"])
	assert.NotContains(t, detail.Clusters[0].Labels, "cluster.core.oam.dev/cluster-endpoint-type")
	detail, err = h.svc.DetailClusterOperationTemplate(atPlace(ClusterPlaceCluster, "web-1"), "vela-system.rotate-certs")
	require.NoError(t, err)
	assert.Len(t, detail.Clusters, 1)
	_, err = h.svc.DetailClusterOperationTemplate(atPlace(ClusterPlacePool, "web"), "vela-system.rotate-certs")
	assert.ErrorIs(t, err, bcode.ErrOperationTemplateNotExist, "it runs against one cluster")
	for _, id := range []string{"blueprint-rollout", "nowhere", "hooked", "failover", "keep-data", "gone"} {
		_, err := h.svc.DetailClusterOperationTemplate(atPlace(ClusterPlaceCluster, "eu"), "vela-system."+id)
		assert.ErrorIs(t, err, bcode.ErrOperationTemplateNotExist, id)
	}
}

func TestRunOnClusters(t *testing.T) {
	h := clustersHub(t, everyCluster)
	got, err := h.svc.RunClusterOperation(atPlace(ClusterPlacePool, "web"), apisv1.RunOperationRequest{Template: "diagnose", Clusters: []string{"web-2"}, Parameters: map[string]interface{}{"since": "1h"}})
	require.NoError(t, err)
	assert.Regexp(t, `^diagnose-web-\d{8}-[0-9a-f]{4}$`, got.Name)
	require.Len(t, h.created, 1)
	op := h.created[0]
	assert.Equal(t, "vela-system", op.Namespace)
	assert.Nil(t, op.Spec.Target)
	assert.Equal(t, []string{"web-2"}, op.Spec.Clusters)
	assert.Equal(t, map[string]string{"cluster.oam.dev/pool": "web"}, op.Labels)
	assert.JSONEq(t, `{"since":"1h"}`, string(op.Spec.Parameters.Raw))
	assert.Contains(t, h.askedBy, "niamh")

	_, err = h.svc.RunClusterOperation(atPlace(ClusterPlaceCluster, "eu"), apisv1.RunOperationRequest{Template: "diagnose", Clusters: []string{"eu"}})
	require.NoError(t, err)
	assert.Empty(t, h.created[1].Labels)

	_, err = h.svc.RunClusterOperation(atPlace(ClusterPlaceCluster, "eu"), apisv1.RunOperationRequest{Template: "rotate-certs", Clusters: []string{"eu"}})
	require.NoError(t, err)
	assert.Equal(t, &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetCluster, Name: "eu"}, h.created[2].Spec.Target)
	_, err = h.svc.RunClusterOperation(atPlace(ClusterPlacePool, "web"), apisv1.RunOperationRequest{Template: "rotate-certs", Clusters: []string{"web-1", "web-2"}})
	assert.ErrorContains(t, err, "one cluster at a time")

	// KubeVela would run one that names no cluster on the hub.
	for name, clusters := range map[string][]string{"none": nil, "the hub": {"local"}, "another's": {"web-1", "eu"}} {
		for _, place := range []context.Context{atPlace(ClusterPlacePool, "web"), atPlace(ClusterPlaceShared, "vpc")} {
			request := apisv1.RunOperationRequest{Template: "diagnose", Clusters: clusters}
			_, err := h.svc.RunClusterOperation(place, request)
			assert.ErrorContains(t, err, "cluster", name)
			_, err = h.svc.CheckClusterOperation(place, request)
			assert.ErrorContains(t, err, "cluster", name)
		}
	}
	require.Len(t, h.created, 3)

	h.refusal = denied("spec.clusters[0]: Forbidden: niamh may not operate on eu")
	check, err := h.svc.CheckClusterOperation(atPlace(ClusterPlaceCluster, "eu"), apisv1.RunOperationRequest{Template: "diagnose", Clusters: []string{"eu"}})
	require.NoError(t, err)
	assert.Equal(t, "niamh may not operate on eu", check.Refused)
}

func TestARemovalIsActedOnFromItsClusterByWhoMayOperateOnIt(t *testing.T) {
	gone := onClustersOp("remove-eu", nil, "eu")
	gone.Spec.Target = &v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetCluster, Name: "eu"}
	gone.Spec.Removal = &v2alpha1.OperationRemoved{UID: "eu", Namespace: "vela-system"}
	gone.Status.Phase = v2alpha1.OperationPhaseRunning
	for name, tc := range map[string]struct {
		may  map[string][]string
		want bool
	}{
		"may operate":  {everyCluster, true},
		"may only see": {map[string][]string{"": {"list", "detail"}}, false},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := clustersHub(t, tc.may, gone.DeepCopy()).svc.DetailOperation(atPlace(ClusterPlaceCluster, "eu"), "", "", "remove-eu")
			require.NoError(t, err)
			assert.Equal(t, tc.want, slices.Contains(got.May, v2alpha1.OperationActionTerminate))
		})
	}
}

func TestAClustersUpgradeIsDroppedOnceItGoesElsewhere(t *testing.T) {
	sc := spokeCalled("moving")
	sc.UID, sc.Spec.BlueprintRef = "moving", &v1beta1.BlueprintReference{Name: "std", Revision: "std-v2.0.0"}
	sc.Status.DispatchedRevision = "std-v1.0.0"
	up := v2alpha1.OperationUpgraded{UID: "moving", Namespace: "vela-system", From: "1.0.0", To: "2.0.0", Revision: "std-v1.0.0", Clusters: []string{"moving"}, Cluster: &v2alpha1.OperationUpgradedCluster{Blueprint: "std"}}
	op := oamoperation.NewUpgrade("drain", sc, v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetCluster, Name: "moving"}, up, nil)
	op.Status.Phase = v2alpha1.OperationPhaseFailed
	for name, tc := range map[string]struct {
		change func(*v1beta1.SpokeCluster)
		want   bool
	}{
		"it still goes there": {func(*v1beta1.SpokeCluster) {}, false},
		"it stays":            {func(sc *v1beta1.SpokeCluster) { sc.Spec.BlueprintRef.Revision = "std-v1.0.0" }, true},
		"it goes further":     {func(sc *v1beta1.SpokeCluster) { sc.Spec.BlueprintRef.Revision = "std-v3.0.0" }, true},
		"another of its name": {func(sc *v1beta1.SpokeCluster) { sc.UID = "another" }, true},
	} {
		t.Run(name, func(t *testing.T) {
			is := sc.DeepCopy()
			tc.change(is)
			got, err := clustersHub(t, everyCluster, is, op.DeepCopy()).svc.DetailOperation(atPlace(ClusterPlaceCluster, "moving"), "", "", op.Name)
			require.NoError(t, err)
			assert.Equal(t, tc.want, got.Dropped)
			assert.Equal(t, !tc.want, slices.Contains(got.May, v2alpha1.OperationActionRestart))
		})
	}
}
