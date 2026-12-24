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
	// Env is the environment whose namespace it is in.
	Env string `json:"env"`
	// SharedNamespace is whether other environments have that namespace too, with nothing to say which it is for.
	SharedNamespace bool `json:"sharedNamespace,omitempty"`
	// AppName is VelaUX's name for the application it runs against, where that is one of VelaUX's.
	AppName string `json:"appName,omitempty"`
	Project string `json:"project"`
	// May are the actions the person may ask for now.
	May []v2alpha1.OperationAction `json:"may"`
	// ApprovalRefused is why the person may not give the approval it waits for.
	ApprovalRefused string `json:"approvalRefused,omitempty"`
	// You is the person's name as KubeVela records it.
	You string `json:"you"`
	// Loops are its forEach steps by cluster, then by step.
	Loops map[string]map[string]PipelineRunLoop `json:"loops,omitempty"`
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
	// NotAlone is whether it is refused only because the step can't run without those after it.
	NotAlone bool `json:"notAlone,omitempty"`
	// NeedsForce is whether it goes ahead only when forced.
	NeedsForce bool `json:"needsForce,omitempty"`
	// Reasons are why it needs force, or can't run alone, in KubeVela's words.
	Reasons []string `json:"reasons,omitempty"`
}
