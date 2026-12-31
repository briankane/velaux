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

package bcode

var (
	// ErrOperationNotExist is an Operation that is not there, or that the person may not see
	ErrOperationNotExist = NewBcode(404, 33001, "there is no such Operation, or you may not see it")
	// ErrOperationsNotServed is a hub whose KubeVela has no Operations
	ErrOperationsNotServed = NewBcode(404, 33002, "this hub doesn't run Operations")
	// ErrOperationRefused is something KubeVela would not do to an Operation, with its reason
	ErrOperationRefused = NewBcode(400, 33003, "KubeVela refused this")
	// ErrOperationTemplateNotExist is a template that is not there, that the person may not run, or that does not fit
	ErrOperationTemplateNotExist = NewBcode(404, 33004, "there is no such Operation to run here, or you may not run it")
	// ErrOperationAccessRefused is access for a template's account that the person may not grant
	ErrOperationAccessRefused = NewBcode(403, 33005, "you may not set up this access")
	// ErrOperationAccessChanged is access that is no longer what the person was shown
	ErrOperationAccessChanged = NewBcode(409, 33006, "this has changed since you looked. Look at it again")
	// ErrOperationNoAccount is a template with no account of its own to give access to
	ErrOperationNoAccount = NewBcode(404, 33007, "this Operation has no account of its own")
	// ErrRemovalNotRestarted is a removal whose Operation can't be restarted by somebody who may not see why
	ErrRemovalNotRestarted = NewBcode(400, 33008, "it can't be restarted from here. Ask a hub admin to look at its Operation")
	// ErrRemovalNotYours is a removal that is not the person's to restart
	ErrRemovalNotYours = NewBcode(403, 33009, "only somebody who may delete it can restart its removal")
	// ErrOperationStepNoLogs is a step that has no logs, or has not started
	ErrOperationStepNoLogs = NewBcode(404, 33010, "this step has no logs")
	// ErrUpgradeNotYours is an upgrade that is not the person's to restart
	ErrUpgradeNotYours = NewBcode(403, 33011, "only somebody who may change the Tenant can restart its upgrade")
)
