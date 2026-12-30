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
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/apis/types"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
	"github.com/oam-dev/kubevela/pkg/workflow/providers/multicluster"

	"github.com/kubevela/velaux/pkg/server/utils"
)

// RemovalState is how the removal of a Tenant, a Project, an addon or an Application stands.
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

// Removal is how the removal of a Tenant, a Project, an addon or an Application stands. Until it is Going all of it is as it was.
type Removal struct {
	State   RemovalState
	Deleted time.Time
	// Reason is what it waits for, where that is no Operation.
	Reason string
	// Operation is the one it waits for, by name. An Application's is in its own namespace, and any other in vela-system.
	Operation string
	// CanOpen is whether the person may read the Operation, and CanRestart whether they may have a failed one run again.
	CanOpen, CanRestart bool
	// RestartRefused is that KubeVela could not run the failed one again when somebody last asked.
	RestartRefused bool
}

// RemovalHook is an OperationTemplate that runs before a Tenant, a Project, an addon or an Application is removed.
type RemovalHook struct {
	Template string
	// Step is the title of the step in which the target goes.
	Step string
}

// LeavingComponent is a component that leaves a cluster, and Namespace the one it leaves where it stays in another there.
type LeavingComponent struct {
	Component, Type, Cluster, Namespace string
	// RemovalHook is what runs before it goes, or empty.
	RemovalHook
	// Refused is why KubeVela can't tell which template to run, which has the component wait where it is.
	Refused string
}

// removal is how the removal of target, which is o, stands for the person c acts as, or nil if nobody has deleted it.
func (s *Store) removal(ctx context.Context, c client.Client, o client.Object, target v2alpha1.OperationTarget) *Removal {
	deleted := o.GetDeletionTimestamp()
	if deleted == nil {
		return nil
	}
	var reason, message string
	if held := meta.FindStatusCondition(*kvtenancy.RemovalConditions(o), kvtenancy.ConditionRemovalHeld); held != nil && held.Status == metav1.ConditionTrue {
		reason, message = held.Reason, held.Message
	}
	r := standing(o, target, reason, message)
	if r.Operation == "" {
		return r
	}
	r.CanOpen = s.may(ctx, c, "get", "operations", types.DefaultKubeVelaNS, r.Operation)
	if r.State == RemovalFailed && !r.RestartRefused {
		key, resource := oamoperation.TargetKey("", &target), "tenants"
		if target.Kind == v2alpha1.OperationTargetProject {
			resource = "projects"
		}
		r.CanRestart = s.may(ctx, c, "delete", resource, key.Namespace, key.Name) && s.may(ctx, c, "patch", resource, key.Namespace, key.Name)
	}
	return r
}

// AddonRemoval is how the removal of the addon called name, which app is, stands, or nil if nobody has disabled it. What the
// person may do about it is not said.
func AddonRemoval(app *v1beta1.Application, name string) *Removal {
	return removalOf(app, addonTarget(name))
}

// ApplicationRemoval is how the removal of app stands, or nil if nobody has deleted it. Its Operation is in its environment,
// for whoever may read those there, but for an addon's.
func ApplicationRemoval(app *v1beta1.Application) *Removal {
	if addon := oamoperation.AddonTarget(app); addon != nil {
		return removalOf(app, *addon)
	}
	r := removalOf(app, v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetApplication, Name: app.Name})
	if r != nil {
		r.CanOpen = r.Operation != ""
	}
	return r
}

func removalOf(app *v1beta1.Application, target v2alpha1.OperationTarget) *Removal {
	if app.DeletionTimestamp == nil {
		return nil
	}
	var reason, message string
	if held := app.Status.GetCondition(kvtenancy.ConditionRemovalHeld); held.Status == corev1.ConditionTrue {
		reason, message = string(held.Reason), held.Message
	}
	return standing(app, target, reason, message)
}

// standing is how the removal of o, which is target, stands where KubeVela holds it for reason, or for none.
func standing(o client.Object, target v2alpha1.OperationTarget, reason, message string) *Removal {
	r := &Removal{State: stateOf(reason), Deleted: o.GetDeletionTimestamp().Time, RestartRefused: reason == kvtenancy.RemovalRestartRefused}
	switch r.State { //nolint:exhaustive // the rest wait for an Operation
	case RemovalGoing:
		return r
	case RemovalWaiting:
		r.Reason = message
		return r
	}
	if o.GetAnnotations()[kvtenancy.AnnotationRestartRemoval] != "" {
		// Somebody has asked for it to run again, and KubeVela has yet to take that up.
		r.State, r.RestartRefused = RemovalRunning, false
	}
	r.Operation = oamoperation.NewRemoval("", target, v2alpha1.OperationRemoved{UID: o.GetUID()}).Name
	return r
}

// stateOf is how what KubeVela holds for reason stands, or for none.
func stateOf(reason string) RemovalState {
	switch reason {
	case "":
		return RemovalGoing
	case kvtenancy.RemovalWaitingForOperation:
		return RemovalRunning
	case kvtenancy.RemovalOperationFailed, kvtenancy.RemovalRestartRefused:
		return RemovalFailed
	}
	return RemovalWaiting
}

func addonTarget(name string) v2alpha1.OperationTarget {
	return v2alpha1.OperationTarget{Kind: v2alpha1.OperationTargetAddon, Name: name}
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

// AddonRemovalHook is what runs before the addon called name is removed, or nil.
func AddonRemovalHook(ctx context.Context, cli client.Client, name string) *RemovalHook {
	return removalHook(ctx, cli, addonTarget(name))
}

// removalHook is what runs before target is removed, or nil. It is read as VelaUX: whoever may delete one is told what that
// sets off, and need not be able to read the platform's templates.
func removalHook(ctx context.Context, cli client.Client, target v2alpha1.OperationTarget) *RemovalHook {
	tmpl, err := oamoperation.FindRemoval(utils.AsVelaUXAdmin(ctx), cli, &target)
	return hookOf(tmpl, err, target.Kind, target.Name)
}

// ApplicationRemovalHook is what runs before app is removed, or nil. It is read as VelaUX, as removalHook is.
func ApplicationRemovalHook(ctx context.Context, cli client.Client, app *v1beta1.Application) *RemovalHook {
	tmpl, err := oamoperation.FindApplicationRemoval(utils.AsVelaUXAdmin(ctx), cli, app)
	return hookOf(tmpl, err, v2alpha1.OperationTargetApplication, app.Namespace+"/"+app.Name)
}

// Leaving are the components of was that leave a cluster once it is now, or once it is deleted where now is nil, with what runs
// first. It is read as VelaUX, as removalHook is.
func Leaving(ctx context.Context, cli client.Client, was, now *v1beta1.Application) ([]LeavingComponent, error) {
	leavers, err := multicluster.Leavers(utils.AsVelaUXAdmin(ctx), cli, was, now)
	if err != nil {
		return nil, err
	}
	out := make([]LeavingComponent, 0, len(leavers))
	for _, l := range leavers {
		c := LeavingComponent{Component: l.Component, Type: l.Type, Cluster: l.Cluster, Namespace: l.Namespace}
		// KubeVela runs nothing before a component of its own Applications goes.
		if was.Namespace != types.DefaultKubeVelaNS {
			c.Refused = l.Refused
			if l.Template != nil {
				c.RemovalHook = RemovalHook{Template: l.Template.Name, Step: stepTitle(l.Template, oamoperation.RemoveStepType)}
			}
		}
		out = append(out, c)
	}
	return out, nil
}

func hookOf(tmpl *v2alpha1.OperationTemplate, err error, kind v2alpha1.OperationTargetKind, name string) *RemovalHook {
	if err != nil {
		if !meta.IsNoMatchError(err) {
			klog.Warningf("failed to find what runs before %s %s is removed: %s", kind, name, err.Error())
		}
		return nil
	}
	if tmpl == nil {
		return nil
	}
	return &RemovalHook{Template: tmpl.Name, Step: stepTitle(tmpl, oamoperation.RemoveStepType)}
}

// stepTitle is what people call the last step of tmpl that is of kind.
func stepTitle(tmpl *v2alpha1.OperationTemplate, kind string) string {
	title := ""
	for _, step := range tmpl.Spec.Workflow.Steps {
		if step.Type != kind {
			continue
		}
		if title = step.Name; step.Meta != nil && step.Meta.Alias != "" {
			title = step.Meta.Alias
		}
	}
	return title
}
