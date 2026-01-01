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
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	uischema "github.com/oam-dev/kubevela/pkg/utils/schema"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// settingUp is a hub where niamh may change and delete clusters by VelaUX's roles, and oisin may only change them.
func settingUp(t *testing.T, objs ...client.Object) *fleetHub {
	h := aFleetHub(t, objs...)
	h.svc.RBACService = updaters{who: map[string]bool{"niamh": true, "oisin": true}, deletes: map[string]bool{"niamh": true}}
	return h
}

func poolNow(t *testing.T, h *fleetHub, name string) *v1beta1.ClusterPool {
	t.Helper()
	p := &v1beta1.ClusterPool{}
	require.NoError(t, h.cli.Get(context.Background(), client.ObjectKey{Namespace: fleetNamespace, Name: name}, p))
	return p
}

func editPool(t *testing.T, h *fleetHub, who, name string, change func(*v1beta1.ClusterPoolSpec)) error {
	t.Helper()
	got, err := h.svc.ClusterSetup(visiting(who), ClusterSetupPool, fleetNamespace, name)
	require.NoError(t, err)
	var spec v1beta1.ClusterPoolSpec
	require.NoError(t, json.Unmarshal(got.Spec, &spec))
	change(&spec)
	raw, err := json.Marshal(spec)
	require.NoError(t, err)
	left, err := h.svc.EditClusterSetup(visiting(who), ClusterSetupPool, fleetNamespace, name, apisv1.EditClusterSetupRequest{Spec: raw, Version: got.Version})
	if err == nil {
		again, err := h.svc.ClusterSetup(visiting(who), ClusterSetupPool, fleetNamespace, name)
		require.NoError(t, err)
		assert.Equal(t, again.Version, left.Version, "the next change goes by the version this one left")
	}
	return err
}

// making is published with web making its clusters by the plane vcluster, whose size can be changed in place, and which reads the
// zone of what is shared as net.
func making() []client.Object {
	objs := published()
	for _, o := range objs {
		switch o := o.(type) {
		case *v1beta1.ClusterBlueprintRevision:
			if o.Name == "llm-v1.10.0" {
				o.Spec.Blueprint.Planes = append(o.Spec.Blueprint.Planes, setTo(planeAt("vcluster", "1.0.0"), `{"zone":"$(context.shared.net.zone)","tier":"a"}`))
			}
		case *v1beta1.ClusterPool:
			o.Spec.Template.Spec.Shared = map[string]v1beta1.SharedInfrastructureReference{"net": {Name: "vpc-eu"}, "dns": {Name: "zone-eu"}}
			o.Spec.Template.Spec.Properties = raw(`{"vcluster":{"cpu":{"a":1,"b":2},"size":2},"serve":{"replicas":1,"domain":"$(context.shared.dns.name)"}}`)
		}
	}
	vcluster := planeRevision("vcluster", "1.0.0", fleetComponent("cluster", "vcluster", `{"cpu":"$(parameter.cpu)"}`))
	vcluster.Spec.Plane.Stage, vcluster.Spec.Plane.InPlace = v1beta1.ClusterPlaneProvision, &v1beta1.ClusterPlaneInPlace{Parameters: []string{"size"}}
	return append(objs, vcluster)
}

func TestWhichChangesToAPoolTakeDelete(t *testing.T) {
	auto := func(least, most int32) func(*v1beta1.ClusterPoolSpec) {
		return func(s *v1beta1.ClusterPoolSpec) {
			s.Replicas = nil
			s.Autoscaling = &v1beta1.ClusterPoolAutoscaling{MinReplicas: least, MaxReplicas: most, Metrics: []v1beta1.ClusterPoolMetric{{Type: "Utilization", Resource: "cpu", Target: 60}}}
		}
	}
	fixed := func(n int32) func(*v1beta1.ClusterPoolSpec) {
		return func(s *v1beta1.ClusterPoolSpec) { s.Autoscaling, s.Replicas = nil, ptr.To(n) }
	}
	properties := func(v string) func(*v1beta1.ClusterPoolSpec) {
		return func(s *v1beta1.ClusterPoolSpec) { s.Template.Spec.Properties = raw(v) }
	}
	shared := func(net, dns string) func(*v1beta1.ClusterPoolSpec) {
		return func(s *v1beta1.ClusterPoolSpec) {
			s.Template.Spec.Shared = map[string]v1beta1.SharedInfrastructureReference{"net": {Name: net}, "dns": {Name: dns}}
		}
	}
	for name, tc := range map[string]struct {
		pool   string
		was    func(*v1beta1.ClusterPool)
		change func(*v1beta1.ClusterPoolSpec)
		takes  bool
	}{
		"nothing":                          {pool: "web", change: func(*v1beta1.ClusterPoolSpec) {}},
		"more":                             {pool: "web", change: fixed(3)},
		"fewer":                            {pool: "web", change: fixed(1), takes: true},
		"higher bounds":                    {pool: "stores", change: auto(2, 5)},
		"a lower most":                     {pool: "stores", change: auto(1, 2), takes: true},
		"a lower fewest":                   {pool: "stores", was: func(p *v1beta1.ClusterPool) { p.Spec.Autoscaling.MinReplicas = 2 }, change: auto(1, 5), takes: true},
		"by use from as many":              {pool: "web", change: auto(2, 5)},
		"by use from fewer":                {pool: "web", change: auto(1, 5), takes: true},
		"fixed at what there should be":    {pool: "stores", change: fixed(2)},
		"fixed at less":                    {pool: "stores", change: fixed(1), takes: true},
		"a name prefix, for new ones only": {pool: "web", change: func(s *v1beta1.ClusterPoolSpec) { s.Template.NamePrefix = "eu" }},
		"a label":                          {pool: "web", change: func(s *v1beta1.ClusterPoolSpec) { s.Template.Labels = map[string]string{"region": "eu"} }, takes: true},
		"what a Provision plane is given":  {pool: "web", change: properties(`{"vcluster":{"cpu":{"a":1,"b":3},"size":2},"serve":{"replicas":1}}`), takes: true},
		"what the blueprint gives a Provision plane": {pool: "web", change: properties(`{"vcluster":{"cpu":{"a":1,"b":2},"size":2,"tier":"b"},"serve":{"replicas":1}}`), takes: true},
		"what it can change in place":                {pool: "web", change: properties(`{"vcluster":{"cpu":{"a":1,"b":2},"size":4},"serve":{"replicas":1}}`)},
		"what a Deploy plane is given":               {pool: "web", change: properties(`{"vcluster":{"cpu":{"a":1,"b":2},"size":2},"serve":{"replicas":5}}`)},
		"the same properties the other way round":    {pool: "web", change: properties(`{"serve":{"replicas":1},"vcluster":{"size":2,"cpu":{"b":2,"a":1}}}`)},
		"what a Provision plane reads of others":     {pool: "web", change: shared("vpc-us", "zone-eu"), takes: true},
		"what a Deploy plane reads of others":        {pool: "web", change: shared("vpc-eu", "zone-us")},
		"another blueprint":                          {pool: "web", change: func(s *v1beta1.ClusterPoolSpec) { s.Template.Spec.BlueprintRef.Name = "persistence" }, takes: true},
		"to no longer waiting, with old clusters": {pool: "stores", was: func(p *v1beta1.ClusterPool) { p.Spec.UpdateStrategy.Type = v1beta1.PoolOnDelete },
			change: func(s *v1beta1.ClusterPoolSpec) { s.UpdateStrategy.Type = v1beta1.PoolRollingUpdate }, takes: true},
		"to no longer waiting, with none": {pool: "web", was: func(p *v1beta1.ClusterPool) { p.Spec.UpdateStrategy.Type = v1beta1.PoolOnDelete },
			change: func(s *v1beta1.ClusterPoolSpec) { s.UpdateStrategy = nil }},
		"to no longer waiting, before KubeVela counted them": {pool: "web", was: func(p *v1beta1.ClusterPool) { p.Spec.UpdateStrategy.Type, p.Generation = v1beta1.PoolOnDelete, 4 },
			change: func(s *v1beta1.ClusterPoolSpec) { s.UpdateStrategy = nil }, takes: true},
	} {
		t.Run(name, func(t *testing.T) {
			for _, who := range []string{"niamh", "oisin"} {
				h := settingUp(t, making()...)
				if tc.was != nil {
					p := poolNow(t, h, tc.pool)
					tc.was(p)
					require.NoError(t, h.cli.Update(context.Background(), p))
				}
				before := poolNow(t, h, tc.pool)
				err := editPool(t, h, who, tc.pool, tc.change)
				if who == "oisin" && tc.takes {
					require.ErrorIs(t, err, bcode.ErrClusterPoolDeletes)
					assert.Equal(t, before, poolNow(t, h, tc.pool))
					continue
				}
				require.NoError(t, err)
				want := before.DeepCopy()
				tc.change(&want.Spec)
				raw, err := json.Marshal(want.Spec)
				require.NoError(t, err)
				now, err := json.Marshal(poolNow(t, h, tc.pool).Spec)
				require.NoError(t, err)
				assert.JSONEq(t, string(raw), string(now))
			}
		})
	}
}

func TestAnEditGoesByWhatWasRead(t *testing.T) {
	h := settingUp(t, published()...)
	got, err := h.svc.ClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web")
	require.NoError(t, err)
	edit := func(version, spec string) error {
		_, err := h.svc.EditClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web", apisv1.EditClusterSetupRequest{Version: version, Spec: json.RawMessage(spec)})
		return err
	}
	pool := poolNow(t, h, "web")
	pool.Status.Message = "waiting"
	require.NoError(t, h.cli.Update(context.Background(), pool))
	require.NoError(t, edit(got.Version, string(got.Spec)), "what KubeVela says of it is no change to it")
	isCode(t, bcode.ErrClusterSpecRequest, edit("", string(got.Spec)), "no version")
	isCode(t, bcode.ErrClusterSpecRequest, edit(got.Version, `{"size":3}`), "a field that is not there")
	pool = poolNow(t, h, "web")
	pool.Spec.Replicas = ptr.To(int32(6))
	require.NoError(t, h.cli.Update(context.Background(), pool))
	isCode(t, bcode.ErrClusterSpecChanged, edit(got.Version, string(got.Spec)), "it was changed since")
	assert.Equal(t, int32(6), *poolNow(t, h, "web").Spec.Replicas)
}

func TestWhatTheHubRefusesOfASetup(t *testing.T) {
	refusal := &apierrors.StatusError{ErrStatus: metav1.Status{Status: metav1.StatusFailure, Code: 403, Reason: metav1.StatusReasonForbidden,
		Message: `admission webhook "pools.example.com" denied the request: at most 5 clusters in platform`}}
	pools := schema.GroupResource{Group: "core.oam.dev", Resource: "clusterpools"}
	for name, tc := range map[string]struct {
		fail   error
		status int32
		says   string
	}{
		"a webhook":        {refusal, 400, "at most 5 clusters in platform"},
		"not allowed":      {apierrors.NewForbidden(pools, "web", errors.New("no")), 403, "you don't have permission"},
		"not a valid pool": {apierrors.NewInvalid(schema.GroupKind{Kind: "ClusterPool"}, "web", nil), 400, "invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			h := settingUp(t, published()...)
			h.fail = func(verb, _ string) error {
				if verb == "update" {
					return tc.fail
				}
				return nil
			}
			var why *bcode.Bcode
			require.ErrorAs(t, editPool(t, h, "niamh", "web", func(s *v1beta1.ClusterPoolSpec) { s.Replicas = ptr.To(int32(9)) }), &why)
			assert.Equal(t, tc.status, why.HTTPCode)
			assert.Contains(t, why.Message, tc.says)
			assert.NotContains(t, why.Message, "admission webhook")
		})
	}
}

func TestASetupIsReadByWhoTheHubLetsChangeIt(t *testing.T) {
	h := settingUp(t, sharing(t)...)
	h.fail = func(verb, kind string) error {
		if verb == "patch" {
			return apierrors.NewForbidden(schema.GroupResource{Resource: kind}, "x", errors.New("no"))
		}
		return nil
	}
	for of, name := range map[ClusterSetupKind]string{ClusterSetupPool: "web", ClusterSetupShared: "vpc-eu"} {
		_, err := h.svc.ClusterSetup(visiting("oisin"), of, fleetNamespace, name)
		isCode(t, bcode.ErrClusterInfraForbidden, err, string(of))
	}
	h.fail = nil
	_, err := h.svc.ClusterSetup(visiting("oisin"), ClusterSetupPool, fleetNamespace, "gone")
	isCode(t, bcode.ErrNoSuchClusterPool, err, "a pool")
	_, err = h.svc.ClusterSetup(visiting("oisin"), ClusterSetupShared, fleetNamespace, "gone")
	isCode(t, bcode.ErrNoSuchSharedInfrastructure, err, "shared infrastructure")
}

func TestCreateASetup(t *testing.T) {
	h := settingUp(t, sharing(t)...)
	made, err := h.svc.CreateClusterSetup(visiting("niamh"), ClusterSetupShared, apisv1.CreateClusterSetupRequest{Name: "vpc-us", Labels: map[string]string{"region": "us"},
		Spec: json.RawMessage(`{"plane":{"components":[{"name":"vpc","type":"k8s-objects","properties":{"cidr":"10.2.0.0/16"}}]}}`)})
	require.NoError(t, err)
	assert.Equal(t, &apisv1.ClusterInfraRef{Name: "vpc-us", Namespace: "vela-system"}, made)
	si := &v1beta1.SharedInfrastructure{}
	require.NoError(t, h.cli.Get(context.Background(), client.ObjectKey{Namespace: "vela-system", Name: "vpc-us"}, si))
	assert.Equal(t, map[string]string{"region": "us"}, si.Labels)
	assert.Contains(t, h.calls, fleetCall{"create", "SharedInfrastructure", "niamh", "kubevela:ux:reader"})

	from, err := h.svc.ClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web")
	require.NoError(t, err)
	for name, code := range map[string]*bcode.Bcode{"web-2": nil, "web": bcode.ErrClusterSpecExists} {
		_, err = h.svc.CreateClusterSetup(visiting("niamh"), ClusterSetupPool, apisv1.CreateClusterSetupRequest{Namespace: fleetNamespace, Name: name, Spec: from.Spec})
		if code == nil {
			require.NoError(t, err)
			assert.Equal(t, poolNow(t, h, "web").Spec, poolNow(t, h, name).Spec)
			continue
		}
		isCode(t, code, err, name)
	}
}

func TestEditSharedInfrastructure(t *testing.T) {
	h := settingUp(t, append(making(), &v1beta1.SharedInfrastructure{ObjectMeta: fleetMeta("vpc-eu"), Spec: v1beta1.SharedInfrastructureSpec{
		Plane: v1beta1.SharedPlaneSpec{Components: []common.ApplicationComponent{fleetComponent("vpc", "k8s-objects", `{"cidr":"10.0.0.0/16","password":"`+neverShown+`"}`)}}}})...)
	read := func() *apisv1.ClusterSetupToEdit {
		got, err := h.svc.ClusterSetup(visiting("oisin"), ClusterSetupShared, fleetNamespace, "vpc-eu")
		require.NoError(t, err)
		return got
	}
	got := read()
	readers := []apisv1.SharedInfrastructureReader{{Pool: "stores", Reads: []string{"zone"}}, {Pool: "web", Reads: []string{"zone"}}}
	assert.Equal(t, readers, got.ReadBy)
	assert.Contains(t, string(got.Spec), neverShown, "whoever may change it has every value")

	pool := poolNow(t, h, "web")
	pool.Spec.UpdateStrategy.Type = v1beta1.PoolOnDelete
	pool.Spec.Template.Spec.Properties = raw(`{"vcluster":{"id":"$(context.shared.net.id)"}}`)
	require.NoError(t, h.cli.Update(context.Background(), pool))
	readers[1] = apisv1.SharedInfrastructureReader{Pool: "web", Reads: []string{"id", "zone"}, Waits: true}
	assert.Equal(t, readers, read().ReadBy, "by the pool's properties too, one that waits")

	_, err := h.svc.EditClusterSetup(visiting("oisin"), ClusterSetupShared, fleetNamespace, "vpc-eu", apisv1.EditClusterSetupRequest{Version: got.Version,
		Labels: &map[string]string{"region": "eu"}, Spec: json.RawMessage(strings.Replace(string(got.Spec), "10.0.0.0", "10.9.0.0", 1))})
	require.NoError(t, err)
	now := read()
	assert.Contains(t, string(now.Spec), "10.9.0.0")
	assert.Equal(t, map[string]string{"region": "eu"}, now.Labels)
	_, err = h.svc.EditClusterSetup(visiting("oisin"), ClusterSetupShared, fleetNamespace, "vpc-eu", apisv1.EditClusterSetupRequest{Version: got.Version, Spec: got.Spec})
	isCode(t, bcode.ErrClusterSpecChanged, err, "it was changed since")
}

func TestDeleteASetup(t *testing.T) {
	h := settingUp(t, sharing(t)...)
	var why *bcode.Bcode
	require.ErrorAs(t, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupShared, fleetNamespace, "vpc-eu", false), &why)
	assert.Equal(t, bcode.ErrSharedInfrastructureInUse.BusinessCode, why.BusinessCode)
	assert.Contains(t, why.Message, "data-eu")
	assert.Contains(t, why.Message, "web")
	require.NoError(t, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupShared, "elsewhere", "vpc-eu", false), "nothing uses this one")
	isCode(t, bcode.ErrNoSuchSharedInfrastructure, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupShared, "elsewhere", "vpc-eu", false), "again")
	require.NoError(t, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web", false))
	isCode(t, bcode.ErrNoSuchClusterPool, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web", false), "again")
}

func boundClaim(name string) *corev1.PersistentVolumeClaim {
	return &corev1.PersistentVolumeClaim{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: name}, Status: corev1.PersistentVolumeClaimStatus{Phase: corev1.ClaimBound}}
}

// claimsRefused is a cluster that a blueprint made: it lets only the hub's credential read what is on it.
func claimsRefused(call fleetCall) error {
	if (call.kind == "PersistentVolumeClaimList" || call.kind == "NamespaceList") && call.group != utils.UXDefaultGroup {
		return apierrors.NewForbidden(schema.GroupResource{Resource: "persistentvolumeclaims"}, "", errors.New("no"))
	}
	return nil
}

// webWithData is sharing, with a claim on a member of the pool web.
func webWithData(t *testing.T) []client.Object {
	objs := sharing(t)
	member := spokeOn("web-a", "gpu", "gpu-v1.0.0")
	member.Annotations = map[string]string{v1beta1.AnnotationPoolMemberPlaced: "2026-12-27T00:00:00Z"}
	for _, o := range objs {
		if p, ok := o.(*v1beta1.ClusterPool); ok && p.Name == "web" {
			member.OwnerReferences = []metav1.OwnerReference{{APIVersion: "core.oam.dev/v1beta1", Kind: "ClusterPool", Name: p.Name, UID: p.UID, Controller: ptr.To(true)}}
		}
	}
	return append(objs, member, boundClaim("pg-1"))
}

func TestDataOnAClusterThatKnowsNobody(t *testing.T) {
	h := settingUp(t, webWithData(t)...)
	h.refuse = claimsRefused
	on, err := h.svc.ClusterPoolData(visiting("niamh"), fleetNamespace, "web")
	require.NoError(t, err)
	assert.Equal(t, []apisv1.ClusterData{{Cluster: "web-a", Claims: []string{"shop/pg-1"}}}, on.Data)
	for _, call := range h.calls {
		assert.True(t, call.group != utils.UXDefaultGroup || call.verb == "list" && (call.kind == "PersistentVolumeClaimList" || call.kind == "NamespaceList"), "%v is the person's to ask", call)
	}
	_, err = h.svc.ClusterData(visiting("niamh"), "web-a")
	isCode(t, bcode.ErrSpokeClusterNotDeletable, err, "its pool settles when it goes")
}

func TestWhoseClaimsAPreviewReads(t *testing.T) {
	objs := webWithData(t)
	for _, o := range objs {
		switch o := o.(type) {
		case *v1beta1.ClusterPool:
			o.Spec.UpdateStrategy = &v1beta1.ClusterPoolUpdateStrategy{Type: v1beta1.PoolRollingUpdate}
		case *v1beta1.SpokeCluster:
			if o.Name == "web-a" {
				o.Spec.Mode = v1beta1.SpokeClusterModeProvision
				o.Status.Planes = []v1beta1.SpokeClusterPlane{{Name: "nodes", Stage: v1beta1.ClusterPlaneProvision, Revision: "nodes-v1.0.0", Phase: v1beta1.SpokePlaneHealthy}}
			}
		}
	}
	made := v1beta1.ClusterPlaneProvision
	old, next := planeRevision("nodes", "1.0.0"), planeRevision("nodes", "2.0.0")
	old.Spec.Plane.Stage, next.Spec.Plane.Stage = made, made
	h := settingUp(t, append(objs, old, next, blueprintRevision("gpu", "7.0.0", nil, planeAt("nodes", "2.0.0")))...)
	h.refuse = claimsRefused
	for who, want := range map[string][]apisv1.ClusterData{
		"oisin": {{Cluster: "web-a", Claims: []string{"shop/pg-1"}}},
		"aoife": {{Cluster: "web-a", Unknown: "persistentvolumeclaims is forbidden: no"}},
	} {
		got, err := h.svc.PreviewClusterRollout(visiting(who), apisv1.PreviewClusterRolloutRequest{Namespace: fleetNamespace, Targets: []v1beta1.ClusterRolloutTarget{{Name: "gpu", Revision: "gpu-v7.0.0"}}})
		require.NoError(t, err)
		assert.Equal(t, want, got.Data, who)
	}
}

func TestDataHoldsAPool(t *testing.T) {
	h := settingUp(t, webWithData(t)...)
	on, err := h.svc.ClusterPoolData(visiting("niamh"), fleetNamespace, "web")
	require.NoError(t, err)
	require.NotEmpty(t, on.Data)
	assert.Equal(t, []string{"shop/pg-1"}, on.Data[0].Claims)
	var why *bcode.Bcode
	require.ErrorAs(t, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web", false), &why)
	assert.Equal(t, bcode.ErrClusterHasData.BusinessCode, why.BusinessCode)
	assert.Contains(t, why.Message, on.Data[0].Cluster)
	assert.False(t, poolNow(t, h, "web").Spec.DeleteData)
	require.NoError(t, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web", true))
	_, err = h.svc.ClusterPoolData(visiting("niamh"), fleetNamespace, "web")
	isCode(t, bcode.ErrNoSuchClusterPool, err)
	isCode(t, bcode.ErrNoSuchClusterPool, h.svc.DeleteClusterSetup(visiting("niamh"), ClusterSetupPool, fleetNamespace, "web", true), "again")
}

func TestDeletingDataTakesTheRightToDelete(t *testing.T) {
	h := settingUp(t, sharing(t)...)
	agree := func(s *v1beta1.ClusterPoolSpec) { s.DeleteData = true }
	isCode(t, bcode.ErrClusterPoolDeletes, editPool(t, h, "oisin", "web", agree))
	require.NoError(t, editPool(t, h, "niamh", "web", agree))
	pool, err := h.svc.DetailClusterPool(visiting("oisin"), fleetNamespace, "web")
	require.NoError(t, err)
	assert.True(t, pool.Spec.DeleteData)
	require.NoError(t, editPool(t, h, "oisin", "web", func(s *v1beta1.ClusterPoolSpec) { s.DeleteData, s.MaxHeldReplicas = false, ptr.To(int32(4)) }))
	pool, err = h.svc.DetailClusterPool(visiting("oisin"), fleetNamespace, "web")
	require.NoError(t, err)
	assert.False(t, pool.Spec.DeleteData)
	assert.Equal(t, ptr.To(int32(4)), pool.Spec.MaxHeldReplicas)
}

func TestTheCredentialProvidersOfTheHub(t *testing.T) {
	registration := func(name, schema string) *corev1.Secret {
		return &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "cluster-credential-provider-" + name, Labels: map[string]string{"cluster.core.oam.dev/cluster-credential-provider": name}},
			Data: map[string][]byte{"schema.json": []byte(schema), "ca.crt": []byte(neverShown)}}
	}
	h := settingUp(t, gatewaySecret("other"),
		registration("aws", `{"type":"object","additionalProperties":false,"required":["roleArn","clusterName","tags"],"properties":{
			"identity":{"type":"string","enum":["podIdentity","irsa"],"default":"podIdentity"},
			"clusterName":{"type":"string","minLength":1,"description":"Its name"},
			"roleArn":{"type":"string","pattern":"^arn:"},
			"timeout":{"type":"integer","minimum":1,"maximum":60},
			"private":{"type":"boolean"},
			"audiences":{"type":"array","items":{"type":"string"}},
			"tags":{"type":"object","additionalProperties":{"type":"string"}},
			"proxy":{"type":"object","required":["url"],"properties":{"url":{"type":"string"},"port":{"type":"integer"}}}}}`),
		registration("broken", `not a schema`),
		registration("open", `{"type":"object","properties":{"anything":{"x-kubernetes-preserve-unknown-fields":true}}}`),
		registration("nested", `{"type":"object","properties":{"rows":{"type":"array","items":{"type":"array","items":{"type":"string"}}}}}`),
		registration("untold", `{"type":"object"}`),
		registration("plain", `{"type":"object","additionalProperties":false}`),
	)
	got, err := h.svc.ListClusterCredentialProviders(visiting("niamh"))
	require.NoError(t, err)
	assert.NotContains(t, shownAs(t, got), neverShown)
	forms := map[string][]*uischema.UIParameter{}
	for _, p := range got.Providers {
		forms[p.Name] = p.Settings
	}
	require.Len(t, forms, 6)
	for _, name := range []string{"broken", "open", "nested", "untold"} {
		assert.Nil(t, forms[name], "%s has no form", name)
	}
	assert.Equal(t, []*uischema.UIParameter{}, forms["plain"], "it takes no settings")

	aws := map[string]*uischema.UIParameter{}
	var required, types []string
	for _, s := range forms["aws"] {
		aws[s.JSONKey] = s
		types = append(types, s.JSONKey+"="+s.UIType)
		if s.Validate.Required {
			required = append(required, s.JSONKey)
		}
	}
	assert.Equal(t, []string{"clusterName", "roleArn", "tags"}, required)
	assert.ElementsMatch(t, []string{"clusterName=Input", "roleArn=Input", "tags=KV", "identity=Select", "timeout=Number", "private=Switch", "audiences=Strings", "proxy=Group"}, types)
	assert.Equal(t, "Its name", aws["clusterName"].Description)
	assert.Equal(t, uint64(1), aws["clusterName"].Validate.MinLength)
	assert.Equal(t, "^arn:", aws["roleArn"].Validate.Pattern)
	assert.Equal(t, "podIdentity", aws["identity"].Validate.DefaultValue)
	assert.Len(t, aws["identity"].Validate.Options, 2)
	assert.Equal(t, 60.0, *aws["timeout"].Validate.Max)
	require.Len(t, aws["proxy"].SubParameters, 2)
	assert.Equal(t, "url", aws["proxy"].SubParameters[0].JSONKey)
	assert.True(t, aws["proxy"].SubParameters[0].Validate.Required)

	h.fail = func(string, string) error {
		return apierrors.NewForbidden(schema.GroupResource{Resource: "secrets"}, "", errors.New("no"))
	}
	got, err = h.svc.ListClusterCredentialProviders(visiting("oisin"))
	require.NoError(t, err)
	assert.Empty(t, got.Providers)
}
