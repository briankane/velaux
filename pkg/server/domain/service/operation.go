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
	"maps"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"
	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/oam/clusterpool"
	oamoperation "github.com/oam-dev/kubevela/pkg/oam/operation"
	workflowoperation "github.com/oam-dev/kubevela/pkg/workflow/operation"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

// operationCalls is how many calls to KubeVela one request makes at a time.
const operationCalls = 8

// OperationActions are what a person may do to an Operation. Restarts are asked about with force, which the restart
// itself settles.
var OperationActions = []v2alpha1.OperationAction{
	v2alpha1.OperationActionApprove, v2alpha1.OperationActionResume, v2alpha1.OperationActionSuspend,
	v2alpha1.OperationActionTerminate, v2alpha1.OperationActionRestart, v2alpha1.OperationActionSkip,
}

func init() {
	for _, action := range OperationActions {
		registerResourceAction(resourceOperation, string(action))
	}
	registerResourceAction(resourceOperation, "create")
}

// OperationService is KubeVela's Operations, read and acted on as the person asking. One that removes a Tenant, a Project or
// an addon, or upgrades an addon, is in no environment, so it is asked for with none.
type OperationService interface {
	ListOperations(ctx context.Context, opts apisv1.ListOperationOptions) (*apisv1.ListOperationsResponse, error)
	ListApplicationOperations(ctx context.Context, app *model.Application, env string) (*apisv1.ListOperationsResponse, error)
	DetailOperation(ctx context.Context, appName, envName, name string) (*apisv1.OperationBase, error)
	GetOperationStepLogs(ctx context.Context, appName, envName, name, cluster, step string) (*apisv1.OperationStepLogs, error)
	ActOnOperation(ctx context.Context, appName, envName, name string, request v2alpha1.OperationRequest) (*apisv1.OperationBase, error)
	CheckRestart(ctx context.Context, appName, envName, name string, request v2alpha1.OperationRequest) (*apisv1.RestartCheck, error)
	RestartRemoval(ctx context.Context, target v2alpha1.OperationTarget) error
	RestartUpgrade(ctx context.Context, tenant string) error
	MayOpenAddonOperation(ctx context.Context, name string) bool
	ListOperationTemplates(ctx context.Context, app *model.Application) (*apisv1.ListOperationTemplatesResponse, error)
	DetailOperationTemplate(ctx context.Context, app *model.Application, envName, id, component string) (*apisv1.OperationTemplateDetail, error)
	RunOperation(ctx context.Context, app *model.Application, request apisv1.RunOperationRequest) (*apisv1.OperationBase, error)
	CheckOperation(ctx context.Context, app *model.Application, request apisv1.RunOperationRequest) (*apisv1.OperationCheck, error)
	DetailOperationAccess(ctx context.Context, app *model.Application, envName, id, component string) (*apisv1.OperationAccess, error)
	GrantOperationAccess(ctx context.Context, app *model.Application, envName, id, component, revision string) (*apisv1.OperationAccess, error)

	// These are for the place ctx is at (AtClusterPlace), as the calls above on one Operation are there too.
	ListClusterOperations(ctx context.Context) (*apisv1.ListOperationsResponse, error)
	ListClusterOperationTemplates(ctx context.Context) (*apisv1.ListOperationTemplatesResponse, error)
	DetailClusterOperationTemplate(ctx context.Context, id string) (*apisv1.OperationTemplateDetail, error)
	RunClusterOperation(ctx context.Context, request apisv1.RunOperationRequest) (*apisv1.OperationBase, error)
	CheckClusterOperation(ctx context.Context, request apisv1.RunOperationRequest) (*apisv1.OperationCheck, error)
}

type operationServiceImpl struct {
	Store          datastore.DataStore `inject:"datastore"`
	KubeClient     client.Client       `inject:"kubeClient"`
	KubeConfig     *rest.Config        `inject:"kubeConfig"`
	RBACService    RBACService         `inject:""`
	ProjectService ProjectService      `inject:""`
}

// NewOperationService is the Operations.
func NewOperationService() OperationService {
	return &operationServiceImpl{}
}

// ListOperations lists those of a project's environments, or of every project the person is in.
func (o *operationServiceImpl) ListOperations(ctx context.Context, opts apisv1.ListOperationOptions) (*apisv1.ListOperationsResponse, error) {
	user, _ := ctx.Value(&apisv1.CtxKeyUser).(string)
	projects, err := o.ProjectService.ListUserProjects(ctx, user)
	if err != nil {
		return nil, err
	}
	where, err := o.places(ctx)
	if err != nil {
		return nil, err
	}
	found := &operationsFound{listed: map[types.NamespacedName]bool{}}
	known := false
	for _, project := range projects {
		if opts.Project != "" && project.Name != opts.Project {
			continue
		}
		in, allowed, err := o.RBACService.ActIn(ctx, project.Name, resourceOperation, "list")
		if err != nil {
			return nil, err
		}
		if !allowed {
			continue
		}
		known = true
		if err := o.list(in, where, project.Name, opts, found); err != nil {
			return nil, err
		}
	}
	if opts.Project != "" && !known {
		return nil, bcode.ErrForbidden
	}
	if opts.Project == "" && opts.Env == "" {
		if err := o.listRemovals(ctx, opts, found); err != nil {
			return nil, err
		}
	}
	return found.response(), nil
}

// ListApplicationOperations lists those that run against app, in env or in each of its environments.
func (o *operationServiceImpl) ListApplicationOperations(ctx context.Context, app *model.Application, env string) (*apisv1.ListOperationsResponse, error) {
	where, err := o.places(ctx)
	if err != nil {
		return nil, err
	}
	found := &operationsFound{app: app.PrimaryKey(), listed: map[types.NamespacedName]bool{}}
	if err := o.list(ctx, where, app.Project, apisv1.ListOperationOptions{Env: env}, found); err != nil {
		return nil, err
	}
	return found.response(), nil
}

// DetailOperation is one Operation in full. One that is not there, that the person may not see, or that belongs to
// another application or project, does not exist to them.
func (o *operationServiceImpl) DetailOperation(ctx context.Context, appName, envName, name string) (*apisv1.OperationBase, error) {
	ctx, base, err := o.find(ctx, appName, envName, name)
	if err != nil {
		return nil, err
	}
	base.Dropped = o.dropped(ctx, &base.Operation)
	o.fillMay(ctx, base)
	base.Loops, base.Logged = o.kept(ctx, &base.Operation)
	base.TargetAlias = o.tenantAlias(ctx, &base.Operation)
	base.ManagedFields, base.Status.Definitions = nil, nil
	return base, nil
}

// dropped is whether op stopped short and nothing waits for it any more: a migration that its Application has moved on from, or
// what a pool's cluster waited for, either of which names the Operation in its status until then, or the upgrade of an addon, a
// Tenant or a cluster that is no longer to move, or has another.
func (o *operationServiceImpl) dropped(ctx context.Context, op *v2alpha1.Operation) bool {
	stopped := op.Status.Phase == v2alpha1.OperationPhaseFailed || op.Status.Phase == v2alpha1.OperationPhaseCancelled
	if op.Spec.Upgrade != nil && op.Spec.Target != nil && stopped {
		return !targetWent(op) && o.upgradeDropped(ctx, op)
	}
	if stopped && op.Spec.Pool != nil {
		return o.droppedByPool(ctx, op)
	}
	if op.Spec.Migration == nil || op.Spec.Target == nil || !stopped {
		return false
	}
	app := &v1beta1.Application{}
	if err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: op.Namespace, Name: op.Spec.Target.ApplicationName()}, app); err != nil {
		if !apierrors.IsNotFound(err) {
			klog.Warningf("failed to read the application that the operation %s migrates: %s", op.Name, err.Error())
		}
		return apierrors.IsNotFound(err)
	}
	for _, s := range app.Status.Services {
		if s.Migration != nil && s.Migration.Operation == op.Name {
			return false
		}
	}
	return true
}

// droppedByPool is whether the cluster of a pool that waited for op is gone, or waits for it no more.
func (o *operationServiceImpl) droppedByPool(ctx context.Context, op *v2alpha1.Operation) bool {
	sc := &v1beta1.SpokeCluster{}
	if err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: op.Namespace, Name: op.Spec.Pool.Cluster}, sc); err != nil {
		if !apierrors.IsNotFound(err) {
			klog.Warningf("failed to read the cluster that waits for the operation %s: %s", op.Name, err.Error())
		}
		return apierrors.IsNotFound(err)
	}
	waits := clusterpool.WaitsFor(sc)
	return waits == nil || waits.Operation != op.Name
}

// ActOnOperation asks KubeVela, as the person, to do what request says, and is the Operation as it then stands. KubeVela may
// not have done it yet.
func (o *operationServiceImpl) ActOnOperation(ctx context.Context, appName, envName, name string, request v2alpha1.OperationRequest) (*apisv1.OperationBase, error) {
	acting, base, err := o.find(ctx, appName, envName, name)
	if err != nil {
		return nil, err
	}
	if err := o.ask(acting, &base.Operation, request); err != nil {
		return nil, asRefusal(err)
	}
	return o.DetailOperation(ctx, appName, envName, name)
}

// CheckRestart is what KubeVela would say to a restart, which nothing comes of.
func (o *operationServiceImpl) CheckRestart(ctx context.Context, appName, envName, name string, request v2alpha1.OperationRequest) (*apisv1.RestartCheck, error) {
	ctx, base, err := o.find(ctx, appName, envName, name)
	if err != nil {
		return nil, err
	}
	request.Action, request.Force = v2alpha1.OperationActionRestart, false
	said, answered, err := o.review(ctx, &base.Operation, &request)
	switch answer := said[request.Action]; {
	case err != nil:
		return nil, asRefusal(err)
	case answered && !answer.Allowed:
		return &apisv1.RestartCheck{Refused: answer.Reason, Causes: answer.causes()}, nil
	case answered:
		return &apisv1.RestartCheck{NeedsForce: answer.NeedsForce, Reason: answer.Reason, Causes: answer.causes()}, nil
	}
	unforced := o.ask(ctx, &base.Operation, request, client.DryRunAll)
	if unforced == nil {
		return &apisv1.RestartCheck{}, nil
	}
	if !isRefusal(unforced) {
		return nil, asRefusal(unforced)
	}
	request.Force = true
	forced := o.ask(ctx, &base.Operation, request, client.DryRunAll)
	if forced == nil {
		return &apisv1.RestartCheck{NeedsForce: true, Reason: refusalOf(unforced), Causes: causesOf(unforced)}, nil
	}
	if !isRefusal(forced) {
		return nil, asRefusal(forced)
	}
	return &apisv1.RestartCheck{Refused: refusalOf(forced), Causes: causesOf(forced)}, nil
}

// reviewed is the hub's answer on one action.
type reviewed struct{ views.OperationReviewAction }

func (r reviewed) causes() []apisv1.OperationCause {
	var out []apisv1.OperationCause
	for _, c := range r.Causes {
		out = append(out, apisv1.OperationCause{Type: c.Type, Message: c.Message, Cluster: c.Cluster, Step: c.Step})
	}
	return out
}

// review is what the hub says whoever ctx acts as may ask of op: everything, or only request. answered is false where it
// doesn't say, and then only a dry run tells.
func (o *operationServiceImpl) review(ctx context.Context, op *v2alpha1.Operation, request *v2alpha1.OperationRequest) (said map[v2alpha1.OperationAction]reviewed, answered bool, err error) {
	if by, ok := ctx.Value(lentKey{}).(removalAccess); ok {
		return o.reviewLent(by, op, request)
	}
	actions, answered, err := workflowoperation.Review(ctx, o.KubeClient, op, request)
	if err != nil || !answered {
		return nil, false, err
	}
	said = map[v2alpha1.OperationAction]reviewed{}
	for _, a := range actions {
		said[v2alpha1.OperationAction(a.Action)] = reviewed{a}
	}
	return said, true, nil
}

// causesOf are what KubeVela says is in the way of what it refused, one at a time, or nothing where it doesn't say.
func causesOf(err error) []apisv1.OperationCause {
	var status apierrors.APIStatus
	if !errors.As(err, &status) || status.Status().Details == nil {
		return nil
	}
	var out []apisv1.OperationCause
	for _, c := range status.Status().Details.Causes {
		cause := apisv1.OperationCause{Type: string(c.Type), Message: c.Message}
		if ref, ok := oamoperation.StepOf(c); ok {
			cause.Cluster, cause.Step = ref.Cluster, ref.Step
		} else if cluster, ok := strings.CutPrefix(c.Field, "status.workflows["); ok {
			cause.Cluster = strings.TrimSuffix(cluster, "]")
		}
		out = append(out, cause)
	}
	return out
}

// isRefusal is whether KubeVela or the API server turned a request down, rather than failing to answer it.
func isRefusal(err error) bool {
	return apierrors.IsForbidden(err) || apierrors.IsInvalid(err) || apierrors.IsBadRequest(err)
}

// asRefusal is err as the person is told of it.
func asRefusal(err error) error {
	switch {
	case isRefusal(err):
		return bcode.ErrOperationRefused.SetMessage(refusalOf(err))
	case apierrors.IsNotFound(err):
		return bcode.ErrOperationNotExist
	}
	return err
}

// find is one Operation, with ctx acting on it as the person: at its cluster place, in its project, or on one with no
// environment as removalAccess has it.
func (o *operationServiceImpl) find(ctx context.Context, appName, envName, name string) (context.Context, *apisv1.OperationBase, error) {
	if _, ok := clusterPlaceFrom(ctx); ok {
		base, err := o.findOnClusters(ctx, name)
		return ctx, base, err
	}
	if envName == "" {
		return o.findRemoval(ctx, name)
	}
	base, err := o.findIn(ctx, appName, envName, name)
	return ctx, base, err
}

func (o *operationServiceImpl) findIn(ctx context.Context, appName, envName, name string) (*apisv1.OperationBase, error) {
	where, err := o.places(ctx)
	if err != nil {
		return nil, err
	}
	env := where.env(envName)
	if env == nil {
		return nil, bcode.ErrOperationNotExist
	}
	if err := requireAuthorizedProject(ctx, env.Project); err != nil {
		return nil, err
	}
	op := &v2alpha1.Operation{}
	if err := o.KubeClient.Get(ctx, types.NamespacedName{Namespace: env.Namespace, Name: name}, op); err != nil {
		switch {
		case meta.IsNoMatchError(err):
			return nil, bcode.ErrOperationsNotServed
		case apierrors.IsNotFound(err), apierrors.IsForbidden(err):
			return nil, bcode.ErrOperationNotExist
		}
		return nil, err
	}
	base := where.place(op, env.Project, envName)
	if base == nil || (appName != "" && base.AppName != appName) {
		return nil, bcode.ErrOperationNotExist
	}
	return base, nil
}

// operationsFound gathers Operations from several environments at once.
type operationsFound struct {
	mu         sync.Mutex
	app        string
	listed     map[types.NamespacedName]bool
	operations []*apisv1.OperationBase
	unreadable []string
}

func (f *operationsFound) add(base *apisv1.OperationBase) {
	key := client.ObjectKeyFromObject(&base.Operation)
	if f.listed[key] || (f.app != "" && base.AppName != f.app) {
		return
	}
	f.listed[key] = true
	f.operations = append(f.operations, base)
}

// response has the newest first.
func (f *operationsFound) response() *apisv1.ListOperationsResponse {
	slices.SortFunc(f.operations, func(a, b *apisv1.OperationBase) int {
		if c := b.CreationTimestamp.Compare(a.CreationTimestamp.Time); c != 0 {
			return c
		}
		return strings.Compare(a.Namespace+"/"+a.Name, b.Namespace+"/"+b.Name)
	})
	slices.Sort(f.unreadable)
	out := &apisv1.ListOperationsResponse{Operations: f.operations, Unreadable: slices.Compact(f.unreadable)}
	if out.Operations == nil {
		out.Operations = []*apisv1.OperationBase{}
	}
	return out
}

// list adds to found what the environments of project hold, reading as whoever ctx acts as.
func (o *operationServiceImpl) list(ctx context.Context, where *operationPlaces, project string, opts apisv1.ListOperationOptions, found *operationsFound) error {
	namespaces := map[string]string{}
	for _, env := range where.envs {
		if env.Project == project && (opts.Env == "" || env.Name == opts.Env) && namespaces[env.Namespace] == "" {
			namespaces[env.Namespace] = env.Name
		}
	}
	var added []*apisv1.OperationBase
	calls := &errgroup.Group{}
	calls.SetLimit(operationCalls)
	for ns, envName := range namespaces {
		calls.Go(func() error {
			ops := &v2alpha1.OperationList{}
			err := o.KubeClient.List(ctx, ops, client.InNamespace(ns))
			if meta.IsNoMatchError(err) {
				return bcode.ErrOperationsNotServed
			}
			found.mu.Lock()
			defer found.mu.Unlock()
			if err != nil {
				klog.Warningf("failed to list the operations of the environment %s: %s", envName, err.Error())
				found.unreadable = append(found.unreadable, envName)
				return nil
			}
			for i := range ops.Items {
				op := &ops.Items[i]
				if opts.Status != "" && string(op.Status.Phase) != opts.Status {
					continue
				}
				if base := where.place(op, project, opts.Env); base != nil {
					before := len(found.operations)
					found.add(base)
					added = append(added, found.operations[before:]...)
				}
			}
			return nil
		})
	}
	if err := calls.Wait(); err != nil {
		return err
	}
	return o.fillListed(ctx, added)
}

// fillListed readies listed for a list, which says less of each than its own page.
func (o *operationServiceImpl) fillListed(ctx context.Context, listed []*apisv1.OperationBase) error {
	asks := &errgroup.Group{}
	asks.SetLimit(operationCalls)
	for _, base := range listed {
		asks.Go(func() error {
			// Only those that wait for somebody are asked about: each takes calls to KubeVela.
			if base.Status.Phase == v2alpha1.OperationPhaseSuspended {
				o.fillMay(ctx, base)
			}
			summarise(&base.Operation)
			return nil
		})
	}
	return asks.Wait()
}

// summarise leaves out of op what only its own page shows.
func summarise(op *v2alpha1.Operation) {
	op.ManagedFields = nil
	op.Status.Template, op.Status.ChildTemplates, op.Status.Definitions = nil, nil, nil
	op.Status.Resolved, op.Status.Attempts = nil, nil
	for i := range op.Status.Workflows {
		w := &op.Status.Workflows[i]
		w.Sources, w.Children, w.StepAttempts = nil, nil, nil
		for j := range w.Steps {
			w.Steps[j].Attempts, w.Steps[j].SubStepsStatus = nil, nil
		}
	}
}

// operationPlaces are VelaUX's environments and applications, by which an Operation's namespace and target are known.
type operationPlaces struct {
	envs []*model.Env
	// apps are the applications bound to an environment, by their name in the cluster.
	apps map[string]map[string]string
}

func (o *operationServiceImpl) places(ctx context.Context) (*operationPlaces, error) {
	envs, err := o.Store.List(ctx, &model.Env{}, nil)
	if err != nil {
		return nil, err
	}
	bindings, err := o.Store.List(ctx, &model.EnvBinding{}, nil)
	if err != nil {
		return nil, err
	}
	p := &operationPlaces{apps: map[string]map[string]string{}}
	for _, e := range envs {
		p.envs = append(p.envs, e.(*model.Env))
	}
	slices.SortFunc(p.envs, func(a, b *model.Env) int { return strings.Compare(a.Name, b.Name) })
	for _, e := range bindings {
		b := e.(*model.EnvBinding)
		if p.apps[b.Name] == nil {
			p.apps[b.Name] = map[string]string{}
		}
		p.apps[b.Name][b.AppDeployName] = b.AppPrimaryKey
	}
	return p, nil
}

func (p *operationPlaces) env(name string) *model.Env {
	for _, e := range p.envs {
		if e.Name == name {
			return e
		}
	}
	return nil
}

// place is op with where it is, as project sees it, or nil where it is another project's, or for another environment than
// envName. Its application says which environment a shared namespace's Operation is for; with none that VelaUX knows, it
// is shown to each environment there. A removal, or the upgrade of an addon, is for none, whichever holds its namespace.
func (p *operationPlaces) place(op *v2alpha1.Operation, project, envName string) *apisv1.OperationBase {
	if inNoEnvironment(op) {
		return nil
	}
	base := &apisv1.OperationBase{Operation: *op, Project: project, Env: envName, May: []v2alpha1.OperationAction{}}
	sharing := 0
	for _, env := range p.envs {
		if env.Namespace != op.Namespace {
			continue
		}
		sharing++
		if op.Spec.Target != nil {
			if app := p.apps[env.Name][op.Spec.Target.ApplicationName()]; app != "" {
				if env.Project != project || (envName != "" && envName != env.Name) {
					return nil
				}
				base.Env, base.AppName, base.SharedNamespace = env.Name, app, false
				return base
			}
		}
		if base.Env == "" && env.Project == project {
			base.Env = env.Name
		}
	}
	base.SharedNamespace = sharing > 1
	return base
}

// fillMay sets what the person may ask of base now: what KubeVela's rules allow as it stands, less what VelaUX's roles leave
// out, less what the hub says it would refuse them.
func (o *operationServiceImpl) fillMay(ctx context.Context, base *apisv1.OperationBase) {
	op := &base.Operation
	base.You, _ = ctx.Value(&apisv1.CtxKeyUser).(string)
	var may []v2alpha1.OperationAction
	for _, action := range OperationActions {
		request := v2alpha1.OperationRequest{Action: action, By: base.You, Force: action == v2alpha1.OperationActionRestart}
		if op.Status.Request != nil && action != v2alpha1.OperationActionTerminate {
			continue
		}
		if action == v2alpha1.OperationActionSkip && (base.Dropped || targetWent(op)) {
			// Nothing waits for it any more.
			continue
		}
		if action == v2alpha1.OperationActionRestart && base.Dropped && op.Spec.Upgrade != nil {
			// It would do what comes before the upgrade, and fail there.
			continue
		}
		if err := workflowoperation.Check(op, &request, nil); err != nil {
			if action == v2alpha1.OperationActionApprove && op.AwaitsApproval() {
				base.ApprovalRefused = err.Error()
			}
			continue
		}
		if o.allows(ctx, base, string(action)) {
			may = append(may, action)
		}
	}
	if len(may) == 0 {
		return
	}
	said, answered, err := o.review(ctx, op, nil)
	if err != nil {
		klog.Warningf("failed to find what %s may ask of the operation %s: %s", base.You, op.Name, err.Error())
		return
	}
	if !answered {
		o.tryEach(ctx, base, may)
		return
	}
	for _, action := range may {
		switch answer := said[action]; {
		case answer.Allowed:
			base.May = append(base.May, action)
		case action == v2alpha1.OperationActionApprove:
			base.ApprovalRefused = answer.Reason
		}
	}
}

// tryEach sets which of may a dry run as the person allows, for a hub that doesn't say. Each that it refuses is in the hub's
// audit log as a refusal.
func (o *operationServiceImpl) tryEach(ctx context.Context, base *apisv1.OperationBase, may []v2alpha1.OperationAction) {
	op := &base.Operation
	// KubeVela decides an approval and a skip each apart from the other actions, which go together, save that an Administrator
	// may restart the Operation of an addon, whatever else they may do.
	var refused, asked bool
	for _, action := range may {
		request := v2alpha1.OperationRequest{Action: action, Force: action == v2alpha1.OperationActionRestart}
		switch action { //nolint:exhaustive // the rest go together
		case v2alpha1.OperationActionApprove:
			if err := o.ask(ctx, op, request, client.DryRunAll); err != nil {
				base.ApprovalRefused = refusalOf(err)
				continue
			}
		case v2alpha1.OperationActionSkip, v2alpha1.OperationActionRestart:
			if o.ask(ctx, op, request, client.DryRunAll) != nil {
				continue
			}
		default:
			if !asked {
				refused, asked = o.ask(ctx, op, request, client.DryRunAll) != nil, true
			}
			if refused {
				continue
			}
		}
		base.May = append(base.May, action)
	}
}

// allows is whether VelaUX's own roles let the person take action on base. They say nothing of one that is in no
// project: the hub decides that, by whoever it is asked as. On clusters, they say who may operate on each.
func (o *operationServiceImpl) allows(ctx context.Context, base *apisv1.OperationBase, action string) bool {
	if _, ok := clusterPlaceFrom(ctx); ok {
		return o.onEach(ctx, &base.Operation, actionOperate)
	}
	if inNoEnvironment(&base.Operation) {
		return true
	}
	ok, err := o.RBACService.Allows(ctx, resourceOperation, func(name string) string {
		switch name {
		case ResourceMaps["project"].pathName:
			return base.Project
		case "appName":
			return base.AppName
		case "operationName":
			return base.Name
		}
		return ""
	}, action)
	if err != nil {
		klog.Warningf("failed to check whether %s may %s the operation %s: %s", base.You, action, base.Name, err.Error())
	}
	return ok && err == nil
}

// ask puts request to KubeVela as whoever ctx acts as. KubeVela's webhook writes who asked, and when.
func (o *operationServiceImpl) ask(ctx context.Context, op *v2alpha1.Operation, request v2alpha1.OperationRequest, opts ...client.SubResourcePatchOption) error {
	if by, ok := ctx.Value(lentKey{}).(removalAccess); ok {
		return o.askLent(by, op, request, opts...)
	}
	return workflowoperation.Ask(ctx, o.KubeClient, op.DeepCopy(), request, opts...)
}

// refusalOf is why KubeVela refused something, in its own words, without what the API server puts around them.
func refusalOf(err error) string {
	message := err.Error()
	var status apierrors.APIStatus
	if errors.As(err, &status) {
		message = status.Status().Message
	}
	if _, after, ok := strings.Cut(message, "denied the request: "); ok {
		message = after
	}
	if _, after, ok := strings.Cut(message, "status.request: Forbidden: "); ok {
		message = after
	}
	return message
}

// kept is what is shown of the workflows' contexts by cluster: the forEach steps of op's template, each with its items and
// the item each of its passes ran for, and the names of the steps with logs.
func (o *operationServiceImpl) kept(ctx context.Context, op *v2alpha1.Operation) (map[string]map[string]apisv1.PipelineRunLoop, map[string][]string) {
	if op.Status.Template == nil {
		return nil, nil
	}
	steps := op.Status.Template.Spec.Workflow.Steps
	loops, logged := map[string]map[string]apisv1.PipelineRunLoop{}, map[string][]string{}
	for _, w := range op.Status.Workflows {
		status := make([]workflowv1alpha1.WorkflowStepStatus, 0, len(w.Steps))
		for _, s := range w.Steps {
			status = append(status, s.WorkflowStepStatus)
		}
		kept := o.workflowContext(ctx, op, w.ContextBackend)
		if of := stepLoops(steps, status, func() map[string]string { return kept }); len(of) > 0 {
			loops[w.Cluster] = of
		}
		if with := slices.Sorted(maps.Keys(logsOf(kept))); len(with) > 0 {
			logged[w.Cluster] = with
		}
	}
	if len(loops) == 0 {
		loops = nil
	}
	if len(logged) == 0 {
		logged = nil
	}
	return loops, logged
}

// workflowContext is what a workflow of op keeps, or nothing once that is gone. It is read as VelaUX, since members may not
// read it, and only its loops' items and labels, and which steps have logs, are passed on. It is always beside the Operation.
func (o *operationServiceImpl) workflowContext(ctx context.Context, op *v2alpha1.Operation, backend *corev1.ObjectReference) map[string]string {
	if backend == nil || backend.Name == "" {
		return nil
	}
	cm := &corev1.ConfigMap{}
	if err := o.KubeClient.Get(utils.AsVelaUXAdmin(ctx), types.NamespacedName{Namespace: op.Namespace, Name: backend.Name}, cm); err != nil {
		if !apierrors.IsNotFound(err) {
			klog.Warningf("failed to read the workflow context of the operation %s: %s", op.Name, err.Error())
		}
		return nil
	}
	return cm.Data
}
