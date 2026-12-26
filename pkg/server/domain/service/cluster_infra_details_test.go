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
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
	"sigs.k8s.io/yaml"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/multicluster"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func minutesAgo(n int) *metav1.Time {
	return &metav1.Time{Time: time.Now().Add(-time.Duration(n) * time.Minute).Truncate(time.Second)}
}

// rolledOut is a rollout by niamh, with what it did to clusters.
func rolledOut(namespace, name string, started int, clusters ...v1beta1.ClusterRolloutCluster) *v1beta1.ClusterRollout {
	return &v1beta1.ClusterRollout{ObjectMeta: metav1.ObjectMeta{Namespace: namespace, Name: name, UID: types.UID(namespace + name), CreationTimestamp: *minutesAgo(started)},
		Spec:   v1beta1.ClusterRolloutSpec{Invoker: &v1beta1.ClusterRolloutInvoker{User: "niamh", Groups: []string{neverShown}}},
		Status: v1beta1.ClusterRolloutStatus{Phase: v1beta1.RolloutSucceeded, StartTime: minutesAgo(started), Clusters: clusters}}
}

func historyNames(h *apisv1.ClusterHistory) []string {
	out := []string{}
	for _, e := range h.Entries {
		out = append(out, e.Rollout.Name)
	}
	return out
}

func histories(t *testing.T) []client.Object {
	data := func(from, to string, moved *metav1.Time) v1beta1.ClusterRolloutCluster {
		return v1beta1.ClusterRolloutCluster{Name: "data-eu", UID: "data-eu", From: from, To: to, MovedAt: moved, Status: v1beta1.RolloutClusterMoved}
	}
	undone := data("persistence-v1.9.0", "persistence-v2.0.0", minutesAgo(50))
	undone.PutBack, undone.Message, undone.Status = true, "postgres: crash looping", v1beta1.RolloutClusterFailed
	before := data("persistence-v1.9.0", "persistence-v2.0.0", nil)
	before.UID = "an-earlier-data-eu"
	return append(sharing(t),
		rolledOut(fleetNamespace, "undone", 60, undone),
		// It started first and moved the cluster last.
		rolledOut(fleetNamespace, "slow", 90, v1beta1.ClusterRolloutCluster{Name: "llm-eu", UID: "llm-eu", To: "llm-v1.4.0"}, data("persistence-v2.0.0", "persistence-v2.1.0", minutesAgo(5))),
		rolledOut(fleetNamespace, "waiting", 20, data("persistence-v2.1.0", "persistence-v9.0.0", nil)),
		rolledOut(fleetNamespace, "before-it-rejoined", 10, before),
		rolledOut("elsewhere", "theirs", 1, v1beta1.ClusterRolloutCluster{Name: "vpc-eu", Kind: v1beta1.SharedInfrastructureKind, UID: "other", To: "network-v1.0.0"}),
		rolledOut(fleetNamespace, "of-the-vpc", 1, v1beta1.ClusterRolloutCluster{Name: "vpc-eu", Kind: v1beta1.SharedInfrastructureKind, UID: "vpc-eu", From: "network-v1.0.0", To: "network-v2.0.0"},
			// A cluster of the same name, from before KubeVela refused one.
			v1beta1.ClusterRolloutCluster{Name: "vpc-eu", UID: "a-cluster", To: "llm-v1.3.0"}))
}

func TestTheHistoryOfACluster(t *testing.T) {
	h := aFleetHub(t, histories(t)...)
	got, err := h.svc.ClusterHistory(visiting("niamh"), "data-eu")
	require.NoError(t, err)
	assert.Equal(t, []string{"slow", "waiting", "undone"}, historyNames(got), "the last to move it first, and nothing of an earlier cluster of its name")
	undone := got.Entries[2]
	assert.True(t, undone.PutBack)
	assert.Equal(t, "postgres: crash looping", undone.Message)
	assert.Equal(t, "niamh", undone.Rollout.By)
	assert.Equal(t, v1beta1.RolloutSucceeded, undone.Rollout.Phase)
	assert.NotNil(t, undone.Rollout.StartTime)

	var names []string
	for name := range got.Revisions {
		names = append(names, name)
	}
	assert.ElementsMatch(t, []string{"persistence-v1.9.0", "persistence-v2.0.0", "persistence-v2.1.0"}, names, "those it names that are still there")
	assert.Equal(t, map[string]int{"password": 1, "size": 1}, got.Revisions["persistence-v1.9.0"].Planes[0].Settings)
	assert.Equal(t, map[string]int{"password": 2, "size": 1}, got.Revisions["persistence-v2.0.0"].Planes[0].Settings, "a setting that changed has another number")

	raw, err := json.Marshal(got)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), neverShown)

	none, err := h.svc.ClusterHistory(visiting("niamh"), "bare")
	require.NoError(t, err)
	raw, err = json.Marshal(none)
	require.NoError(t, err)
	assert.JSONEq(t, `{"entries":[],"revisions":{}}`, string(raw))
}

func TestTheHistoryOfSharedInfrastructureIsItsOwn(t *testing.T) {
	cluster := spokeOn("vpc-eu", "llm", "llm-v1.3.0")
	cluster.UID = "a-cluster"
	objs := histories(t)
	h := aFleetHub(t, objs...)
	ctx := visiting("niamh")
	got, err := h.svc.SharedInfrastructureHistory(ctx, fleetNamespace, "vpc-eu")
	require.NoError(t, err)
	require.Equal(t, []string{"of-the-vpc"}, historyNames(got))
	assert.Equal(t, "network-v2.0.0", got.Entries[0].To)
	theirs, err := h.svc.SharedInfrastructureHistory(ctx, "elsewhere", "vpc-eu")
	require.NoError(t, err)
	assert.Equal(t, []string{"theirs"}, historyNames(theirs))

	got, err = aFleetHub(t, append(histories(t), cluster)...).svc.ClusterHistory(ctx, "vpc-eu")
	require.NoError(t, err)
	require.Len(t, got.Entries, 1)
	assert.Equal(t, "llm-v1.3.0", got.Entries[0].To)
}

// yamlOf reads what a call gave back as an object.
func yamlOf(t *testing.T, got *apisv1.ClusterInfraYAML, err error) map[string]interface{} {
	t.Helper()
	require.NoError(t, err)
	assert.NotContains(t, got.YAML, neverShown)
	assert.NotContains(t, got.YAML, "managedFields")
	assert.NotContains(t, got.YAML, "last-applied")
	out := map[string]interface{}{}
	require.NoError(t, yaml.Unmarshal([]byte(got.YAML), &out))
	assert.Equal(t, "core.oam.dev/v1beta1", out["apiVersion"])
	return out
}

func at(t *testing.T, v interface{}, path ...interface{}) interface{} {
	t.Helper()
	for _, p := range path {
		switch p := p.(type) {
		case string:
			m, ok := v.(map[string]interface{})
			require.True(t, ok, "%v of %v", p, v)
			v = m[p]
		case int:
			l, ok := v.([]interface{})
			require.True(t, ok && len(l) > p, "%v of %v", p, v)
			v = l[p]
		}
	}
	return v
}

func TestTheYAMLOfACluster(t *testing.T) {
	objs := sharing(t)
	for _, o := range objs {
		if sc, ok := o.(*v1beta1.SpokeCluster); ok && sc.Name == "data-eu" {
			sc.Annotations["team"] = "stores"
			sc.Status.Planes = planeDeployed(sc.Status.Planes, "data-eu", "postgres", "p1", common.AppStatus{Workflow: &common.WorkflowStatus{Message: neverShown}})
		}
	}
	h := aFleetHub(t, objs...)
	got, err := h.svc.ClusterYAML(visiting("niamh"), "data-eu")
	y := yamlOf(t, got, err)
	assert.True(t, got.Hidden)
	assert.Equal(t, "SpokeCluster", y["kind"])
	assert.Equal(t, "stores", at(t, y, "metadata", "annotations", "team"))
	assert.Equal(t, "persistence", at(t, y, "spec", "blueprintRef", "name"))
	assert.Equal(t, "aws", at(t, y, "spec", "credential", "credentialProvider", "name"))
	assert.Equal(t, hiddenValue, at(t, y, "spec", "credential", "credentialProvider", "config"))
	assert.Equal(t, hiddenValue, at(t, y, "status", "clusterInfo", "apiServerEndpoint"))
	assert.Equal(t, hiddenValue, at(t, y, "status", "planes", 1, "outputs", "host"), "what a plane gave keeps its name")
	assert.Equal(t, hiddenValue, at(t, y, "status", "planes", 1, "run"))
	assert.Equal(t, hiddenValue, at(t, y, "status", "requirements", 0, "clusters", 0, "planes", 0, "outputs", "id"))

	plain := &v1beta1.SpokeCluster{ObjectMeta: fleetMeta("plain")}
	plain.Annotations = map[string]string{"kubectl.kubernetes.io/last-applied-configuration": "{}"}
	got, err = aFleetHub(t, plain).svc.ClusterYAML(visiting("niamh"), "plain")
	yamlOf(t, got, err)
	assert.False(t, got.Hidden, "it has no settings")
}

func TestTheYAMLOfSharedInfrastructureAndPools(t *testing.T) {
	objs := sharing(t)
	for _, o := range objs {
		if p, ok := o.(*v1beta1.ClusterPool); ok && p.Name == "web" {
			p.Spec.Template.Components[0].Traits = append(p.Spec.Template.Components[0].Traits, common.ApplicationTrait{Type: "labels", Properties: &runtime.RawExtension{Raw: []byte(`{"token":"` + neverShown + `"}`)}})
		}
	}
	h := aFleetHub(t, objs...)
	ctx := visiting("niamh")
	got, err := h.svc.SharedInfrastructureYAML(ctx, fleetNamespace, "vpc-eu")
	y := yamlOf(t, got, err)
	assert.True(t, got.Hidden)
	assert.Equal(t, "SharedInfrastructure", y["kind"])
	assert.Equal(t, map[string]interface{}{"cidr": hiddenValue, "password": hiddenValue}, at(t, y, "spec", "properties", "vpc"))
	assert.Equal(t, hiddenValue, at(t, y, "status", "planes", 0, "outputs", "id"))

	got, err = h.svc.ClusterPoolYAML(ctx, fleetNamespace, "web")
	y = yamlOf(t, got, err)
	assert.True(t, got.Hidden)
	assert.Equal(t, "ClusterPool", y["kind"])
	assert.Equal(t, "vcluster", at(t, y, "spec", "template", "components", 0, "type"))
	assert.Equal(t, hiddenValue, at(t, y, "spec", "template", "components", 0, "properties"))
	assert.Equal(t, hiddenValue, at(t, y, "spec", "template", "components", 0, "traits", 0, "properties"))
	assert.Equal(t, hiddenValue, at(t, y, "spec", "template", "spec", "credential", "credentialProvider", "config"))
	assert.Equal(t, hiddenValue, at(t, y, "status", "requirements", 0, "clusters", 0, "planes", 0, "outputs", "id"))
}

func TestOnePool(t *testing.T) {
	objs := sharing(t)
	for _, o := range objs {
		if sc, ok := o.(*v1beta1.SpokeCluster); ok && sc.Name == "llm-eu" {
			// Its label is a pool's and its owner is not.
			sc.Labels = map[string]string{"clusterpool.core.oam.dev/name": "stores"}
		}
	}
	h := aFleetHub(t, objs...)
	ctx := visiting("niamh")
	pool, err := h.svc.DetailClusterPool(ctx, fleetNamespace, "stores")
	require.NoError(t, err)
	assert.Equal(t, "stores", pool.Metadata.Name)
	assert.Equal(t, "data-eu", pool.Status.Members[0].Name)
	raw, err := json.Marshal(pool)
	require.NoError(t, err)
	assert.NotContains(t, string(raw), neverShown)

	graph, err := h.svc.ClusterPoolGraph(ctx, fleetNamespace, "stores")
	require.NoError(t, err)
	assert.Equal(t, []string{"data-eu", "vpc-eu"}, clusterNames(graph.Clusters), "its members and what they require, not what requires them")
	assert.Contains(t, graph.Flows, apisv1.PlaneFlow{From: apisv1.PlaneFlowEnd{Of: "vpc-eu", Plane: "vpc"}, To: apisv1.PlaneFlowEnd{Of: "data-eu", Plane: "networking"},
		Items: []apisv1.PlaneFlowItem{{Read: "net.planes.vpc.id", Property: "cni.vpc", Value: "vpc-1"}}})
	empty, err := h.svc.ClusterPoolGraph(ctx, fleetNamespace, "web")
	require.NoError(t, err)
	assert.Empty(t, empty.Clusters)
}

func TestReadAResourceAPlaneMade(t *testing.T) {
	h := aFleetHub(t, append(append(aFleet(), madeInLLM(t)...), &appsv1.Deployment{ObjectMeta: metav1.ObjectMeta{Namespace: "llm", Name: "theirs",
		Labels: map[string]string{labelMadeByPlane: "serve"}}})...)
	var reading sync.Mutex
	var read []string
	h.svc.KubeClient = utils.NewAuthClient(interceptor.NewClient(h.cli.(client.WithWatch), interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
			reading.Lock()
			read = append(read, multicluster.ClusterNameInContext(ctx))
			reading.Unlock()
			return c.Get(ctx, key, o, opts...)
		},
	}))
	ctx := visiting("niamh")
	deploy := apisv1.PlaneResourceRef{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "llm", Name: "api"}
	got, err := h.svc.ClusterResource(ctx, "llm-eu", deploy)
	require.NoError(t, err)
	assert.Equal(t, "Deployment", got.Resource["kind"])
	assert.Equal(t, "api", at(t, got.Resource, "metadata", "name"))
	assert.Equal(t, []string{"llm-eu"}, read, "read once, in the cluster")
	assert.Contains(t, h.calls, fleetCall{"get", "Deployment", "niamh", utils.UXReaderGroup})

	set, err := h.svc.ClusterResource(ctx, "llm-eu", apisv1.PlaneResourceRef{APIVersion: "apps/v1", Kind: "ReplicaSet", Namespace: "llm", Name: "api-1"})
	require.NoError(t, err)
	assert.Equal(t, "ReplicaSet", set.Resource["kind"], "what was made for what a plane made is on the graph too")

	h.calls = nil
	for name, tc := range map[string]struct {
		cluster string
		ref     apisv1.PlaneResourceRef
		want    *bcode.Bcode
	}{
		"a Secret that a plane made":      {"llm-eu", apisv1.PlaneResourceRef{APIVersion: "v1", Kind: "Secret", Namespace: "llm", Name: "keys"}, bcode.ErrPlaneResourceSecret},
		"any other Secret":                {"llm-eu", apisv1.PlaneResourceRef{APIVersion: "v1", Kind: "Secret", Namespace: "vela-system", Name: "llm-eu"}, bcode.ErrPlaneResourceSecret},
		"one with the label of a plane":   {"llm-eu", apisv1.PlaneResourceRef{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "llm", Name: "theirs"}, bcode.ErrNoSuchPlaneResource},
		"one recorded with no plane":      {"llm-eu", apisv1.PlaneResourceRef{APIVersion: "v1", Kind: "ConfigMap", Namespace: "llm", Name: "not-a-planes"}, bcode.ErrNoSuchPlaneResource},
		"one that another cluster has":    {"data-eu", deploy, bcode.ErrNoSuchPlaneResource},
		"the same name in another group":  {"llm-eu", apisv1.PlaneResourceRef{APIVersion: "v1", Kind: "Deployment", Namespace: "llm", Name: "api"}, bcode.ErrNoSuchPlaneResource},
		"one recorded that has gone":      {"llm-eu", apisv1.PlaneResourceRef{APIVersion: "v1", Kind: "ConfigMap", Namespace: "llm", Name: "gone"}, bcode.ErrNoSuchPlaneResource},
		"nothing named":                   {"llm-eu", apisv1.PlaneResourceRef{}, bcode.ErrNoSuchPlaneResource},
		"a cluster KubeVela doesn't have": {"legacy-dc", deploy, bcode.ErrSpokeClusterNotExist},
	} {
		_, err := h.svc.ClusterResource(ctx, tc.cluster, tc.ref)
		assert.ErrorIs(t, err, tc.want, name)
	}
	for _, c := range h.calls {
		assert.NotEqual(t, "Secret", c.kind)
	}
}

// The person's rights in the cluster are what count, so that is where the refusal says they lack one.
func TestARefusalNamesTheClusterThatMadeIt(t *testing.T) {
	h := aFleetHub(t, append(aFleet(), madeInLLM(t)...)...)
	h.svc.KubeClient = utils.NewAuthClient(interceptor.NewClient(h.cli.(client.WithWatch), interceptor.Funcs{
		Get: func(ctx context.Context, c client.WithWatch, key client.ObjectKey, o client.Object, opts ...client.GetOption) error {
			if multicluster.ClusterNameInContext(ctx) == "llm-eu" {
				return apierrors.NewForbidden(schema.GroupResource{Group: "apps", Resource: "deployments"}, key.Name, errors.New("no"))
			}
			return c.Get(ctx, key, o, opts...)
		},
	}))
	_, err := h.svc.ClusterResource(visiting("niamh"), "llm-eu", apisv1.PlaneResourceRef{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "llm", Name: "api"})
	var refused *bcode.Bcode
	require.ErrorAs(t, err, &refused)
	assert.Equal(t, bcode.ErrClusterInfraForbidden.BusinessCode, refused.BusinessCode)
	assert.ErrorContains(t, err, "you don't have permission to do this in llm-eu: ")
}

func TestReadAResourceOnTheHub(t *testing.T) {
	h := aFleetHub(t, append(sharing(t), spokeOn("vpc-eu", "", ""))...)
	made := apisv1.PlaneResourceRef{APIVersion: "v1", Kind: "ConfigMap", Namespace: "networks", Name: "vpc-eu"}
	got, err := h.svc.SharedInfrastructureResource(visiting("niamh"), fleetNamespace, "vpc-eu", made)
	require.NoError(t, err)
	assert.Equal(t, "ConfigMap", got.Resource["kind"])
	_, err = h.svc.SharedInfrastructureResource(visiting("niamh"), "elsewhere", "vpc-eu", made)
	assert.ErrorIs(t, err, bcode.ErrNoSuchPlaneResource)
	_, err = h.svc.ClusterResource(visiting("niamh"), "vpc-eu", made)
	assert.ErrorIs(t, err, bcode.ErrNoSuchPlaneResource, "it is not the cluster of that name that made it")
}

func TestAClusterOutOfReachIsNotAskedForAResource(t *testing.T) {
	objs := append(aFleet(), madeInLLM(t)...)
	for _, o := range objs {
		if sc, ok := o.(*v1beta1.SpokeCluster); ok {
			sc.Status.Connection = v1beta1.ConnectionStateDisconnected
		}
	}
	h := aFleetHub(t, objs...)
	_, err := h.svc.ClusterResource(visiting("niamh"), "llm-eu", apisv1.PlaneResourceRef{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "llm", Name: "api"})
	assert.ErrorIs(t, err, bcode.ErrPlaneResourceOutOfReach)
	for _, c := range h.calls {
		assert.NotEqual(t, "Deployment", c.kind)
	}
}

// Whatever Kubernetes does not let the person read is refused, and never read as VelaUX.
func TestWhatThePersonMayNotReadIsRefused(t *testing.T) {
	ctx := visiting("niamh")
	deploy := apisv1.PlaneResourceRef{APIVersion: "apps/v1", Kind: "Deployment", Namespace: "llm", Name: "api"}
	for name, tc := range map[string]struct {
		kind string
		read func(s *clusterInfraServiceImpl) error
	}{
		"a pool": {"ClusterPool", func(s *clusterInfraServiceImpl) error {
			_, err := s.DetailClusterPool(ctx, fleetNamespace, "web")
			return err
		}},
		"the graph of a pool": {"ClusterPoolList", func(s *clusterInfraServiceImpl) error {
			_, err := s.ClusterPoolGraph(ctx, fleetNamespace, "web")
			return err
		}},
		"the YAML of a pool": {"ClusterPool", func(s *clusterInfraServiceImpl) error {
			_, err := s.ClusterPoolYAML(ctx, fleetNamespace, "web")
			return err
		}},
		"the YAML of a cluster": {"SpokeClusterList", func(s *clusterInfraServiceImpl) error { _, err := s.ClusterYAML(ctx, "llm-eu"); return err }},
		"the YAML of a VPC": {"SharedInfrastructure", func(s *clusterInfraServiceImpl) error {
			_, err := s.SharedInfrastructureYAML(ctx, fleetNamespace, "vpc-eu")
			return err
		}},
		"rollouts": {"ClusterRolloutList", func(s *clusterInfraServiceImpl) error { _, err := s.ClusterHistory(ctx, "llm-eu"); return err }},
		"rollouts of a VPC": {"ClusterRolloutList", func(s *clusterInfraServiceImpl) error {
			_, err := s.SharedInfrastructureHistory(ctx, fleetNamespace, "vpc-eu")
			return err
		}},
		"what the planes made":   {"ResourceTrackerList", func(s *clusterInfraServiceImpl) error { _, err := s.ClusterResource(ctx, "llm-eu", deploy); return err }},
		"an object a plane made": {"Deployment", func(s *clusterInfraServiceImpl) error { _, err := s.ClusterResource(ctx, "llm-eu", deploy); return err }},
	} {
		t.Run(name, func(t *testing.T) {
			h := aFleetHub(t, append(sharing(t), madeInLLM(t)...)...)
			h.fail = func(_, kind string) error {
				if kind == tc.kind {
					return apierrors.NewForbidden(schema.GroupResource{Resource: kind}, "", errors.New("no"))
				}
				return nil
			}
			var why *bcode.Bcode
			require.ErrorAs(t, tc.read(h.svc), &why)
			assert.Equal(t, bcode.ErrClusterInfraForbidden.BusinessCode, why.BusinessCode)
			assert.Equal(t, 1, countOf(h.calls, tc.kind), "it is not tried again as anybody else")
			for _, c := range h.calls {
				if c.kind == tc.kind {
					assert.Equal(t, "niamh", c.by)
				}
			}
		})
	}
}

func countOf(calls []fleetCall, kind string) int {
	n := 0
	for _, c := range calls {
		if c.kind == kind {
			n++
		}
	}
	return n
}

func TestDetailsOfWhatIsNotThere(t *testing.T) {
	h := aFleetHub(t, sharing(t)...)
	ctx := visiting("niamh")
	for name, tc := range map[string]struct {
		want *bcode.Bcode
		read func() error
	}{
		"a pool":                   {bcode.ErrNoSuchClusterPool, func() error { _, err := h.svc.DetailClusterPool(ctx, "elsewhere", "web"); return err }},
		"the graph of a pool":      {bcode.ErrNoSuchClusterPool, func() error { _, err := h.svc.ClusterPoolGraph(ctx, "elsewhere", "web"); return err }},
		"the YAML of a pool":       {bcode.ErrNoSuchClusterPool, func() error { _, err := h.svc.ClusterPoolYAML(ctx, "elsewhere", "web"); return err }},
		"the YAML of a cluster":    {bcode.ErrSpokeClusterNotExist, func() error { _, err := h.svc.ClusterYAML(ctx, "vpc-eu"); return err }},
		"the history of a cluster": {bcode.ErrSpokeClusterNotExist, func() error { _, err := h.svc.ClusterHistory(ctx, "vpc-eu"); return err }},
		"the YAML of shared":       {bcode.ErrNoSuchSharedInfrastructure, func() error { _, err := h.svc.SharedInfrastructureYAML(ctx, fleetNamespace, "data-eu"); return err }},
		"the history of shared":    {bcode.ErrNoSuchSharedInfrastructure, func() error { _, err := h.svc.SharedInfrastructureHistory(ctx, fleetNamespace, "data-eu"); return err }},
		"a resource of shared": {bcode.ErrNoSuchSharedInfrastructure, func() error {
			_, err := h.svc.SharedInfrastructureResource(ctx, fleetNamespace, "data-eu", apisv1.PlaneResourceRef{APIVersion: "v1", Kind: "ConfigMap", Name: "x"})
			return err
		}},
	} {
		assert.ErrorIs(t, tc.read(), tc.want, name)
	}
}

func TestHide(t *testing.T) {
	for name, tc := range map[string]struct {
		in, want string
		path     []string
		hidden   bool
	}{
		"each of a map":                {`{"a":{"x":1,"y":{"z":2}}}`, `{"a":{"x":"(hidden)","y":"(hidden)"}}`, []string{"a", "*"}, true},
		"each of a list":               {`{"a":[{"p":1,"n":"x"},{"n":"y"}]}`, `{"a":[{"p":"(hidden)","n":"x"},{"n":"y"}]}`, []string{"a", "*", "p"}, true},
		"nothing there":                {`{"b":1}`, `{"b":1}`, []string{"a", "*"}, false},
		"nothing set":                  {`{"a":{}}`, `{"a":{}}`, []string{"a", "*"}, false},
		"null":                         {`{"a":null}`, `{"a":null}`, []string{"a"}, false},
		"a value where a map is meant": {`{"a":"pw"}`, `{"a":"(hidden)"}`, []string{"a", "*", "*"}, true},
	} {
		t.Run(name, func(t *testing.T) {
			var in interface{}
			require.NoError(t, json.Unmarshal([]byte(tc.in), &in))
			got, hidden := hide(in, tc.path...)
			raw, err := json.Marshal(got)
			require.NoError(t, err)
			assert.JSONEq(t, tc.want, string(raw))
			assert.Equal(t, tc.hidden, hidden)
		})
	}
}

func TestWhatAnObjectIsShownWithout(t *testing.T) {
	keeps := map[string]interface{}{"annotations": map[string]interface{}{"kubectl.kubernetes.io/last-applied-configuration": "{}", "team": "stores"}, "managedFields": []interface{}{}, "name": "a"}
	withoutUpkeep(map[string]interface{}{"metadata": keeps})
	assert.Equal(t, map[string]interface{}{"annotations": map[string]interface{}{"team": "stores"}, "name": "a"}, keeps)
	bare := map[string]interface{}{"annotations": map[string]interface{}{"objectset.rio.cattle.io/applied": "H4sI"}}
	withoutUpkeep(map[string]interface{}{"metadata": bare})
	assert.Empty(t, bare)
	withoutUpkeep(map[string]interface{}{})
}
