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
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// An Operation on clusters has one of them for its target, or none: its spec.clusters say where it runs, and it is in the
// namespace the clusters are managed from. VelaUX asks its roles for the permissions of a cluster, and KubeVela whether the person may operate on each.

const (
	// resourceCluster is VelaUX's resource for clusters, and actionOperate its action for running Operations on them.
	resourceCluster = "cluster"
	actionOperate   = "operate"
)

func init() {
	registerResourceAction(resourceCluster, actionOperate)
}

// The kinds of ClusterPlace.
const (
	ClusterPlaceCluster = "cluster"
	ClusterPlacePool    = "pool"
	ClusterPlaceShared  = "shared"
)

// ClusterPlace is a cluster, a pool of them, or shared infrastructure, whose Operations are asked for.
type ClusterPlace struct {
	Kind string
	// Namespace is empty for a cluster, whose name is the hub's only one.
	Namespace, Name string
}

type clusterPlaceKey struct{}

// AtClusterPlace is ctx for the Operations of place, instead of an application's or an environment's.
func AtClusterPlace(ctx context.Context, place ClusterPlace) context.Context {
	return context.WithValue(ctx, clusterPlaceKey{}, place)
}

func clusterPlaceFrom(ctx context.Context) (ClusterPlace, bool) {
	place, ok := ctx.Value(clusterPlaceKey{}).(ClusterPlace)
	return place, ok
}

// clusterPlace reads the place ctx is at as the person.
func (o *operationServiceImpl) clusterPlace(ctx context.Context) (*kvfleet.Place, error) {
	at, ok := clusterPlaceFrom(ctx)
	if !ok {
		return nil, bcode.ErrOperationNotExist
	}
	kind := kvfleet.KindCluster
	switch at.Kind {
	case ClusterPlacePool:
		kind = kvfleet.KindPool
	case ClusterPlaceShared:
		kind = kvfleet.KindShared
	}
	place, err := kvfleet.FindPlace(ctx, o.KubeClient, kind, at.Namespace, at.Name)
	var both *kvfleet.AmbiguousError
	var gone *kvfleet.NotFoundError
	switch {
	case err == nil:
		return place, nil
	case errors.As(err, &both):
		return nil, bcode.ErrSpokeClusterRefused.SetMessage(both.Error())
	case kind == kvfleet.KindPool:
		return nil, clusterPoolError(err)
	case errors.As(err, &gone):
		return nil, bcode.ErrSpokeClusterNotExist
	}
	return nil, clusterInfraError(err)
}

// onEach is whether VelaUX's roles let the person take action on each cluster of op.
func (o *operationServiceImpl) onEach(ctx context.Context, op *v2alpha1.Operation, action string) bool {
	for _, cluster := range op.Spec.Clusters {
		ok, err := o.RBACService.Allows(ctx, resourceCluster, func(name string) string {
			if name == ResourceMaps[resourceCluster].pathName {
				return cluster
			}
			return ""
		}, action)
		if err != nil {
			klog.Warningf("failed to check whether somebody may %s the clusters of the operation %s: %s", action, op.Name, err.Error())
		}
		if err != nil || !ok {
			return false
		}
	}
	return true
}

// seesAll is whether the person may see every cluster, so that no Operation names one they may not.
func (o *operationServiceImpl) seesAll(ctx context.Context) bool {
	ok, err := o.RBACService.Allows(ctx, resourceCluster, func(string) string { return "" }, actionList)
	return ok && err == nil
}

func clusterOperation(op *v2alpha1.Operation) *apisv1.OperationBase {
	return &apisv1.OperationBase{Operation: *op, May: []v2alpha1.OperationAction{}}
}

// ListClusterOperations lists those of the place ctx is at.
func (o *operationServiceImpl) ListClusterOperations(ctx context.Context) (*apisv1.ListOperationsResponse, error) {
	place, err := o.clusterPlace(ctx)
	if err != nil {
		return nil, err
	}
	found := &operationsFound{listed: map[types.NamespacedName]bool{}}
	ops := &v2alpha1.OperationList{}
	switch err := o.KubeClient.List(ctx, ops, client.InNamespace(place.Namespace)); {
	case meta.IsNoMatchError(err):
		return nil, bcode.ErrOperationsNotServed
	case err != nil:
		klog.Warningf("failed to list the operations of clusters in %s: %s", place.Namespace, err.Error())
		found.unreadable = []string{place.Namespace}
		return found.response(), nil
	}
	all := o.seesAll(ctx)
	for i := range ops.Items {
		if op := &ops.Items[i]; place.Has(op) && (all || o.onEach(ctx, op, actionDetail)) {
			found.add(clusterOperation(op))
		}
	}
	if err := o.fillListed(ctx, found.operations); err != nil {
		return nil, err
	}
	return found.response(), nil
}

// findOnClusters is the Operation called name of the place ctx is at.
func (o *operationServiceImpl) findOnClusters(ctx context.Context, name string) (*apisv1.OperationBase, error) {
	place, err := o.clusterPlace(ctx)
	if err != nil {
		return nil, err
	}
	op := &v2alpha1.Operation{}
	switch err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: place.Namespace, Name: name}, op); {
	case meta.IsNoMatchError(err):
		return nil, bcode.ErrOperationsNotServed
	case apierrors.IsNotFound(err), apierrors.IsForbidden(err):
		return nil, bcode.ErrOperationNotExist
	case err != nil:
		return nil, err
	}
	if !place.Has(op) || !o.seesAll(ctx) && !o.onEach(ctx, op, actionDetail) {
		return nil, bcode.ErrOperationNotExist
	}
	return clusterOperation(op), nil
}

// labelsOf are the labels of the place's clusters, which a template's clusterSelector is matched against. A cluster that has
// left the hub has none here. They are on Secrets, which the person need not be able to read, so VelaUX reads them.
func (o *operationServiceImpl) labelsOf(ctx context.Context, place *kvfleet.Place) (map[string]labels.Set, error) {
	as := utils.AsVelaUXAdmin(ctx)
	var mu sync.Mutex
	out := map[string]labels.Set{}
	calls := &errgroup.Group{}
	calls.SetLimit(operationCalls)
	for _, name := range place.Clusters {
		calls.Go(func() error {
			vc, err := multicluster.GetVirtualCluster(as, o.KubeClient, name)
			if errors.Is(err, multicluster.ErrClusterNotExists) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("reading the labels of the cluster %s: %w", name, err)
			}
			mu.Lock()
			defer mu.Unlock()
			out[name] = vc.Labels
			return nil
		})
	}
	return out, calls.Wait()
}

// onClusters is a template as it may be run on the clusters of place, and which of them it fits. One of scope None with no
// clusterSelector says nothing of the clusters it is for, and may be meant for the hub, so it fits none. One that has a cluster
// for its target runs on that alone, so it is offered on a cluster and not on a pool.
func onClusters(place *kvfleet.Place, view *views.OperationTemplate, attach *v2alpha1.OperationAttach, clusters map[string]labels.Set) (*apisv1.OperationTemplateBase, []string) {
	if place.Kind != kvfleet.KindCluster && kvfleet.OfCluster(attach) {
		return nil, nil
	}
	fits, err := kvfleet.FitsClusters(attach, clusters)
	if err != nil {
		klog.Warningf("ignoring the operation template %s: %s", view.Name, err.Error())
	}
	if len(fits) == 0 {
		return nil, nil
	}
	base := templateBase(view, attach, "", nil)
	base.Targets = []apisv1.OperationTemplateTarget{{}}
	return base, fits
}

// ListClusterOperationTemplates lists what the person may run on clusters of the place ctx is at.
func (o *operationServiceImpl) ListClusterOperationTemplates(ctx context.Context) (*apisv1.ListOperationTemplatesResponse, error) {
	place, err := o.clusterPlace(ctx)
	if err != nil {
		return nil, err
	}
	out := &apisv1.ListOperationTemplatesResponse{Templates: []*apisv1.OperationTemplateBase{}}
	if len(place.Clusters) == 0 {
		return out, nil
	}
	clusters, err := o.labelsOf(ctx, place)
	if err != nil {
		return nil, err
	}
	err = o.eachTemplate(ctx, place.Namespace, func(view *views.OperationTemplate, attach *v2alpha1.OperationAttach) {
		if base, _ := onClusters(place, view, attach, clusters); base != nil {
			out.Templates = append(out.Templates, base)
		}
	})
	if err != nil {
		klog.Warningf("failed to list the operation templates of clusters in %s: %s", place.Namespace, err.Error())
		out.Unreadable = []string{place.Namespace}
	}
	slices.SortFunc(out.Templates, func(a, b *apisv1.OperationTemplateBase) int { return strings.Compare(a.Name, b.Name) })
	return out, nil
}

// DetailClusterOperationTemplate is what running a template on the place ctx is at takes.
func (o *operationServiceImpl) DetailClusterOperationTemplate(ctx context.Context, id string) (*apisv1.OperationTemplateDetail, error) {
	place, err := o.clusterPlace(ctx)
	if err != nil {
		return nil, err
	}
	item := unstructured.Unstructured{}
	item.SetGroupVersionKind(views.SchemeGroupVersion.WithKind("OperationTemplate"))
	if err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: place.Namespace, Name: id}, &item); err != nil {
		return nil, templateNotFound(err)
	}
	view, attach, err := operationTemplateOf(item)
	if err != nil {
		return nil, err
	}
	clusters, err := o.labelsOf(ctx, place)
	if err != nil {
		return nil, err
	}
	base, fits := onClusters(place, view, attach, clusters)
	if base == nil {
		return nil, bcode.ErrOperationTemplateNotExist
	}
	out, err := templateDetail(view, base)
	if err != nil {
		return nil, err
	}
	down := o.disconnected(ctx)
	for _, name := range fits {
		out.Clusters = append(out.Clusters, apisv1.OperationCluster{Name: name, Labels: ownLabels(clusters[name]), Disconnected: down[name]})
	}
	return out, nil
}

// disconnected are the clusters KubeVela knows to be down. A run can be asked for without knowing, so failing to find out
// stops nothing.
func (o *operationServiceImpl) disconnected(ctx context.Context) map[string]bool {
	var spokes v1beta1.SpokeClusterList
	if err := o.KubeClient.List(utils.AsVelaUXAdmin(ctx), &spokes); err != nil {
		klog.Warningf("failed to look for disconnected clusters: %s", err.Error())
		return nil
	}
	down := map[string]bool{}
	for i := range spokes.Items {
		down[spokes.Items[i].Name] = spokes.Items[i].Status.Connection == v1beta1.ConnectionStateDisconnected
	}
	return down
}

// ownLabels are set without those KubeVela keeps for itself.
func ownLabels(set labels.Set) map[string]string {
	out := map[string]string{}
	for k, v := range set {
		if domain, _, ok := strings.Cut(k, "/"); !ok || domain != "oam.dev" && !strings.HasSuffix(domain, ".oam.dev") {
			out[k] = v
		}
	}
	return out
}

// RunClusterOperation creates an Operation on clusters of the place ctx is at as the person, so KubeVela's webhook decides
// whether they may.
func (o *operationServiceImpl) RunClusterOperation(ctx context.Context, request apisv1.RunOperationRequest) (*apisv1.OperationBase, error) {
	op, err := o.clusterOperationFor(ctx, request)
	if err != nil {
		return nil, err
	}
	if err := o.create(ctx, op); err != nil {
		return nil, err
	}
	return clusterOperation(op), nil
}

// CheckClusterOperation is what KubeVela would say to an Operation, which is not created.
func (o *operationServiceImpl) CheckClusterOperation(ctx context.Context, request apisv1.RunOperationRequest) (*apisv1.OperationCheck, error) {
	op, err := o.clusterOperationFor(ctx, request)
	if err != nil {
		return nil, err
	}
	return o.check(ctx, op)
}

// clusterOperationFor is the Operation request asks for. It always says where it runs: left out, KubeVela would run it on
// the hub.
func (o *operationServiceImpl) clusterOperationFor(ctx context.Context, request apisv1.RunOperationRequest) (*v2alpha1.Operation, error) {
	place, err := o.clusterPlace(ctx)
	if err != nil {
		return nil, err
	}
	if len(request.Clusters) == 0 {
		return nil, bcode.ErrOperationRefused.SetMessage("choose at least one cluster to run it on")
	}
	for _, c := range request.Clusters {
		if !slices.Contains(place.Clusters, c) {
			return nil, bcode.ErrOperationRefused.SetMessage(fmt.Sprintf("%s has no cluster %s", place.Name, c))
		}
	}
	// Whoever may run a template need not be able to read it.
	target, err := kvfleet.TargetIn(utils.AsVelaUXAdmin(ctx), o.KubeClient, place.Namespace, request.Template, request.Clusters[0])
	if err != nil {
		return nil, err
	}
	if target != nil && len(request.Clusters) > 1 {
		return nil, bcode.ErrOperationRefused.SetMessage("it runs against one cluster at a time")
	}
	op, err := operationOf(request, place.Namespace, place.Name, target)
	if err != nil {
		return nil, err
	}
	op.Labels = place.OperationLabels()
	return op, nil
}
