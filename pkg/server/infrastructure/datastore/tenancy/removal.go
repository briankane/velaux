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

package tenancy

import (
	"context"
	"time"

	authorizationv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"

	"github.com/kubevela/velaux/pkg/server/utils"
)

// RemovalState is how the removal of a Tenant or a Project stands.
type RemovalState string

const (
	// RemovalGoing is one that nothing holds, or that KubeVela has yet to look at.
	RemovalGoing RemovalState = "Going"
	// RemovalWaiting is one held until something else has gone, or until KubeVela can start its Operation.
	RemovalWaiting RemovalState = "Waiting"
	// RemovalRunning is one whose Operation has yet to let it go.
	RemovalRunning RemovalState = "Running"
	// RemovalFailed is one whose Operation is over without letting it go.
	RemovalFailed RemovalState = "Failed"
)

// Removal is how the removal of a Tenant or a Project stands. Until it is Going all of it is as it was.
type Removal struct {
	State   RemovalState
	Deleted time.Time
	// Reason is what it waits for, where that is no Operation.
	Reason string
	// Operation is the one it waits for, by name. It is in vela-system.
	Operation string
	// CanOpen is whether the person may read the Operation, and CanRestart whether they may have a failed one run again.
	CanOpen, CanRestart bool
	// RestartRefused is that KubeVela could not run the failed one again when somebody last asked.
	RestartRefused bool
}

// RemovalHook is an OperationTemplate that runs before a Tenant or a Project is removed.
type RemovalHook struct {
	Template string
	// Step is the title of the step in which the target goes.
	Step string
}

// removal is how the removal of target, which is o, stands for the person c acts as, or nil if nobody has deleted it.
func (s *Store) removal(ctx context.Context, c client.Client, o client.Object, target v2alpha1.OperationTarget) *Removal {
	deleted := o.GetDeletionTimestamp()
	if deleted == nil {
		return nil
	}
	r := &Removal{State: RemovalGoing, Deleted: deleted.Time}
	held := meta.FindStatusCondition(*kvtenancy.RemovalConditions(o), kvtenancy.ConditionRemovalHeld)
	if held == nil || held.Status != metav1.ConditionTrue {
		return r
	}
	switch held.Reason {
	case kvtenancy.RemovalWaitingForOperation:
		r.State = RemovalRunning
	case kvtenancy.RemovalOperationFailed:
		r.State = RemovalFailed
	case kvtenancy.RemovalRestartRefused:
		r.State, r.RestartRefused = RemovalFailed, true
	default:
		r.State, r.Reason = RemovalWaiting, held.Message
		return r
	}
	if o.GetAnnotations()[kvtenancy.AnnotationRestartRemoval] != "" {
		// Somebody has asked for it to run again, and KubeVela has yet to take that up.
		r.State, r.RestartRefused = RemovalRunning, false
	}
	op := oamoperation.NewRemoval("", target, v2alpha1.OperationRemoved{UID: o.GetUID()})
	r.Operation = op.Name
	r.CanOpen = s.may(ctx, c, "get", "operations", op.Namespace, op.Name)
	if r.State == RemovalFailed && !r.RestartRefused {
		key, resource := oamoperation.TargetKey(&target), "tenants"
		if target.Kind == v2alpha1.OperationTargetProject {
			resource = "projects"
		}
		r.CanRestart = s.may(ctx, c, "delete", resource, key.Namespace, key.Name) && s.may(ctx, c, "patch", resource, key.Namespace, key.Name)
	}
	return r
}

func tenantTarget(name string) v2alpha1.OperationTarget {
	return v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetTenant, Name: name}
}

func projectTarget(p *v1alpha1.Project) v2alpha1.OperationTarget {
	return v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetProject, Tenant: kvtenancy.ProjectTenant(p), Name: p.Name}
}

// may asks the hub whether the person may do verb to one of KubeVela's objects.
func (s *Store) may(ctx context.Context, c client.Client, verb, resource, namespace, name string) bool {
	if s.Allowed != nil {
		return s.Allowed(verb, resource, name)
	}
	r := &authorizationv1.SelfSubjectAccessReview{Spec: authorizationv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authorizationv1.ResourceAttributes{
		Verb: verb, Group: v1alpha1.Group, Resource: resource, Namespace: namespace, Name: name}}}
	return c.Create(ctx, r) == nil && r.Status.Allowed
}

// removalHook is what runs before one of scope is removed, or nil. It is read as VelaUX: whoever may delete one is told what
// that sets off, and need not be able to read the platform's templates.
func (s *Store) removalHook(ctx context.Context, scope v2alpha1.OperationAttachScope) *RemovalHook {
	tmpl, err := oamoperation.FindRemoval(utils.AsVelaUXAdmin(ctx), s.Client, scope)
	if err != nil {
		if !meta.IsNoMatchError(err) {
			klog.Warningf("failed to find what runs before a %s is removed: %s", scope, err.Error())
		}
		return nil
	}
	if tmpl == nil {
		return nil
	}
	hook := &RemovalHook{Template: tmpl.Name}
	for _, step := range tmpl.Spec.Workflow.Steps {
		if step.Type != oamoperation.RemoveStepType {
			continue
		}
		if hook.Step = step.Name; step.Meta != nil && step.Meta.Alias != "" {
			hook.Step = step.Meta.Alias
		}
	}
	return hook
}
