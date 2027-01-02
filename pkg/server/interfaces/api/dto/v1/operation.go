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

package v1

import (
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	views "github.com/oam-dev/kubevela/pkg/apiserver/apis/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/utils/schema"
)

// ListOperationOptions narrows the Operations listed. An empty field leaves none out.
type ListOperationOptions struct {
	Project string
	Env     string
	Status  string
}

// ListOperationsResponse is the Operations a person may see.
type ListOperationsResponse struct {
	Operations []*OperationBase `json:"operations"`
	// Unreadable are the environments whose Operations could not be read.
	Unreadable []string `json:"unreadable,omitempty"`
}

// OperationBase is an Operation as KubeVela has it, with where it is in VelaUX and what the person asking may do to it.
type OperationBase struct {
	v2alpha1.Operation `json:",inline"`
	// Env is the environment whose namespace it is in, or empty for one that removes a Tenant, a Project or an addon, or that
	// upgrades an addon.
	Env string `json:"env"`
	// SharedNamespace is whether other environments have that namespace too, with nothing to say which it is for.
	SharedNamespace bool `json:"sharedNamespace,omitempty"`
	// AppName is VelaUX's name for the application it runs against, where that is one of VelaUX's.
	AppName string `json:"appName,omitempty"`
	Project string `json:"project"`
	// TargetAlias is what people call the Tenant it removes, while that is there.
	TargetAlias string `json:"targetAlias,omitempty"`
	// May are the actions the person may ask for now.
	May []v2alpha1.OperationAction `json:"may"`
	// ApprovalRefused is why the person may not give the approval it waits for.
	ApprovalRefused string `json:"approvalRefused,omitempty"`
	// Dropped is whether its application has moved on from the migration it did not finish, by going back to the old type or
	// changing it again, its addon no longer waits for the upgrade, or the cluster of a pool has moved on from the change that
	// waited for it.
	Dropped bool `json:"dropped,omitempty"`
	// You is the person's name as KubeVela records it.
	You string `json:"you"`
	// Loops are its forEach steps by cluster, then by step.
	Loops map[string]map[string]PipelineRunLoop `json:"loops,omitempty"`
	// Logged are the names of the steps with logs, by cluster.
	Logged map[string][]string `json:"logged,omitempty"`
}

// OperationStepLogs is what a step logged.
type OperationStepLogs struct {
	Containers []OperationContainerLogs `json:"containers"`
	// URL is where its logs are, where the step says they are at one.
	URL string `json:"url,omitempty"`
}

// OperationContainerLogs are the last lines a container logged. One with no pod is what KubeVela itself logged for the step.
type OperationContainerLogs struct {
	Cluster   string   `json:"cluster,omitempty"`
	Pod       string   `json:"pod,omitempty"`
	Container string   `json:"container,omitempty"`
	Lines     []string `json:"lines"`
	// Unread is why they could not be read, or not all of them.
	Unread string `json:"unread,omitempty"`
}

// OperationActionRequest is how far an action on an Operation goes. All but a resume or suspend of one step is for restarts.
type OperationActionRequest struct {
	// Cluster is the only one to restart, or empty for each.
	Cluster string `json:"cluster,omitempty"`
	// Step is where to restart from, or empty for the start. A loop's item is named as its pass is in the status.
	Step string `json:"step,omitempty"`
	// Only runs that step and none after it.
	Only bool `json:"only,omitempty"`
	// FailedOnly runs again the Operations it started that failed.
	FailedOnly bool `json:"failedOnly,omitempty"`
	// RefreshInputs reads the template's sources again.
	RefreshInputs bool `json:"refreshInputs,omitempty"`
	// Force runs again what KubeVela otherwise would not.
	Force bool `json:"force,omitempty"`
}

// RestartCheck is what KubeVela would say to a restart. An empty one goes ahead.
type RestartCheck struct {
	// Refused is why it can't be done, whether forced or not.
	Refused string `json:"refused,omitempty"`
	// NeedsForce is whether it goes ahead only when forced.
	NeedsForce bool `json:"needsForce,omitempty"`
	// Reason is why it needs force, in KubeVela's words.
	Reason string `json:"reason,omitempty"`
	// Causes are what is in the way, one at a time, where KubeVela says.
	Causes []OperationCause `json:"causes,omitempty"`
}

// OperationCause is one thing in the way of what somebody asked of an Operation.
type OperationCause struct {
	// Type is one of KubeVela's, such as OperationStepNotRepeatable.
	Type    string `json:"type"`
	Cluster string `json:"cluster,omitempty"`
	Step    string `json:"step,omitempty"`
	Message string `json:"message,omitempty"`
}

// ListOperationTemplatesResponse is what a person may run on an application.
type ListOperationTemplatesResponse struct {
	Templates []*OperationTemplateBase `json:"templates"`
	// Unreadable are the environments whose templates could not be read.
	Unreadable []string `json:"unreadable,omitempty"`
}

// OperationTemplateBase is an OperationTemplate the person may run on the application in one of its environments.
type OperationTemplateBase struct {
	// ID is the template's name with the namespace it is in: <home>.<name>.
	ID string `json:"id"`
	// Env is the environment it may be run in.
	Env string `json:"env"`
	// Name is what an Operation there calls it.
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	// Impact is the highest among its steps: safe, disruptive or irreversible.
	Impact string `json:"impact,omitempty"`
	// Approval is who a run waits for, if anybody.
	Approval *v2alpha1.OperationApproval `json:"approval,omitempty"`
	// StartSuspended is whether a run waits for somebody to start it.
	StartSuspended bool `json:"startSuspended,omitempty"`
	// StartDelay is how long a run waits before its first step, such as 30s.
	StartDelay string `json:"startDelay,omitempty"`
	// SuspendTargetReconciliation is whether KubeVela leaves the target as the steps make it until a run is over.
	SuspendTargetReconciliation bool `json:"suspendTargetReconciliation,omitempty"`
	// RunOnce is whether it runs once, on the hub, whichever clusters the application is in.
	RunOnce bool `json:"runOnce,omitempty"`
	// Targets are what of the application it may be run on.
	Targets []OperationTemplateTarget `json:"targets"`
}

// OperationTemplateTarget is one component a template may be run on, or the whole application where it names none.
type OperationTemplateTarget struct {
	Component string `json:"component,omitempty"`
	Type      string `json:"type,omitempty"`
}

// OperationTemplateDetail is what running a template takes.
type OperationTemplateDetail struct {
	OperationTemplateBase `json:",inline"`
	// UISchema is the form of its parameters.
	UISchema schema.UISchema `json:"uiSchema,omitempty"`
	// Parallel is whether the steps run at the same time, but for those that wait for others.
	Parallel bool `json:"parallel,omitempty"`
	// Steps are what a run does.
	Steps []views.OperationTemplateStep `json:"steps"`
	// Clusters are those the target is in.
	Clusters []OperationCluster `json:"clusters"`
	// Account is the template's own ServiceAccount, as <namespace>/<name>, or empty where its steps run as the project or as
	// whoever starts it.
	Account string `json:"account,omitempty"`
}

// OperationAccessState is how far access that was granted has got.
type OperationAccessState string

const (
	// OperationAccessApplying is access KubeVela has yet to give
	OperationAccessApplying OperationAccessState = "Applying"
	// OperationAccessReady is access KubeVela has given
	OperationAccessReady OperationAccessState = "Ready"
	// OperationAccessFailed is access KubeVela couldn't give
	OperationAccessFailed OperationAccessState = "Failed"
)

// OperationAccess is what gives a template's account its access in an environment's namespace.
type OperationAccess struct {
	// Account is the ServiceAccount, as <namespace>/<name>.
	Account   string `json:"account"`
	Namespace string `json:"namespace"`
	// Application is the one that gives the access, as <namespace>/<name>.
	Application string `json:"application"`
	// Rules are all the account may do in Namespace afterwards.
	Rules []v2alpha1.OperationAccess `json:"rules"`
	// Added are those of Rules the Application doesn't have yet. It gives AlsoIn the same rules, so they get these too.
	Added  []v2alpha1.OperationAccess `json:"added,omitempty"`
	AlsoIn []string                   `json:"alsoIn,omitempty"`
	// MayGrant is whether the person may have VelaUX do it. Otherwise YAML is for somebody who may, and Why is why not.
	MayGrant bool   `json:"mayGrant"`
	Why      string `json:"why,omitempty"`
	YAML     string `json:"yaml"`
	// Revision stands for all of the above, for a grant to be of what the person saw.
	Revision string `json:"revision"`
	// State is empty until the Application gives all of Rules in Namespace.
	State   OperationAccessState `json:"state,omitempty"`
	Message string               `json:"message,omitempty"`
}

// GrantOperationAccessRequest asks for the access the person was shown.
type GrantOperationAccessRequest struct {
	Revision string `json:"revision" validate:"required"`
}

// OperationCluster is a cluster an Operation may run in.
type OperationCluster struct {
	Name  string `json:"name"`
	Alias string `json:"alias,omitempty"`
	// Labels are only those the platform shows to projects.
	Labels map[string]string `json:"labels,omitempty"`
	// Disconnected is set where KubeVela knows the cluster is down, so a run on several clusters fails there at once.
	Disconnected bool `json:"disconnected,omitempty"`
}

// RunOperationRequest asks for an Operation on an application.
type RunOperationRequest struct {
	// Env is empty for one on clusters.
	Env      string `json:"env,omitempty"`
	Template string `json:"template" validate:"required"`
	// Component is the one to run it on, or empty for the whole application.
	Component string `json:"component,omitempty"`
	// Clusters are those to run it in, or empty for each the target is in that the template allows.
	Clusters   []string               `json:"clusters,omitempty"`
	Parameters map[string]interface{} `json:"parameters,omitempty"`
	// TTLSeconds is how long to keep its record once it is over: 0 for always, or nothing for the hub's default.
	TTLSeconds *int32 `json:"ttlSeconds,omitempty" validate:"omitempty,min=0"`
	// DeleteFailed is whether a record is deleted on time where the run failed too.
	DeleteFailed bool `json:"deleteFailed,omitempty"`
}

// OperationCheck is what KubeVela would say to an Operation. One with no Refused goes ahead.
type OperationCheck struct {
	// Refused is why it can't be run.
	Refused string `json:"refused,omitempty"`
	// OnlyParameters is whether nothing but its parameters is wrong.
	OnlyParameters bool `json:"onlyParameters,omitempty"`
	// Lacks is set where it can't be run because of what its account may not do.
	Lacks *OperationLacks `json:"lacks,omitempty"`
	// Warnings are what KubeVela says of one that goes ahead.
	Warnings []string `json:"warnings,omitempty"`
	// Clusters are where it would run.
	Clusters []string `json:"clusters,omitempty"`
}

// OperationLacks is what the account an Operation's steps run as may not do.
type OperationLacks struct {
	// RunsAs and Namespace are empty where KubeVela names neither.
	RunsAs    string   `json:"runsAs,omitempty"`
	Namespace string   `json:"namespace,omitempty"`
	Access    []string `json:"access"`
}
