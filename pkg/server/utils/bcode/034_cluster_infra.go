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
	// ErrSpokeClusterNotExist is a cluster that KubeVela does not manage here, or that the person may not see
	ErrSpokeClusterNotExist = NewBcode(404, 34001, "there is no such managed cluster, or you may not see it")
	// ErrClusterInfraNotServed is a hub whose KubeVela sets no clusters up
	ErrClusterInfraNotServed = NewBcode(404, 34002, "cluster blueprints are not enabled on this hub")
	// ErrClusterInfraForbidden is something of the clusters that Kubernetes does not let the person do
	ErrClusterInfraForbidden = NewBcode(403, 34003, "you don't have permission to do this on the hub")
	// ErrSpokeClusterRefused is a change KubeVela would not make to a cluster, with its reason
	ErrSpokeClusterRefused = NewBcode(400, 34004, "KubeVela refused this")
	// ErrClusterBlueprintNotExist is a blueprint, or a version of one, that a cluster cannot follow
	ErrClusterBlueprintNotExist = NewBcode(400, 34005, "there is no such blueprint for this cluster")
	// ErrSpokeClusterChanged is a cluster somebody else changed at the same moment
	ErrSpokeClusterChanged = NewBcode(409, 34006, "the cluster was changed at the same time. Try again")
	// ErrBlueprintRefNeeded is a request that does not say which blueprint a cluster is to follow, nor that it is to follow none
	ErrBlueprintRefNeeded = NewBcode(400, 34007, "ref is required: a blueprint, or null for none")
	// ErrNoSuchClusterBlueprint is a blueprint that is not there, or that the person may not see
	ErrNoSuchClusterBlueprint = NewBcode(404, 34008, "there is no such blueprint, or you may not see it")
	// ErrNoSuchClusterPlane is a plane that is not there, or that the person may not see
	ErrNoSuchClusterPlane = NewBcode(404, 34009, "there is no such plane, or you may not see it")
	// ErrNoSuchClusterPool is a pool that is not there, or that the person may not see
	ErrNoSuchClusterPool = NewBcode(404, 34010, "there is no such pool, or you may not see it")
	// ErrClusterPoolChanged is a pool somebody else changed at the same moment
	ErrClusterPoolChanged = NewBcode(409, 34012, "the pool was changed at the same time. Try again")
	// ErrNoSuchClusterRollout is a rollout that is not there, or that the person may not see
	ErrNoSuchClusterRollout = NewBcode(404, 34013, "there is no such rollout, or you may not see it")
	// ErrClusterRolloutChanged is a rollout somebody else changed at the same moment
	ErrClusterRolloutChanged = NewBcode(409, 34014, "the rollout was changed at the same time. Try again")
	// ErrClusterRolloutRequest is a rollout, or a strategy, that is not written as one
	ErrClusterRolloutRequest = NewBcode(400, 34015, "invalid request. Check the names and the steps")
	// ErrNoSuchClusterRolloutStrategy is a strategy that is not there, or that the person may not see
	ErrNoSuchClusterRolloutStrategy = NewBcode(404, 34016, "there is no such strategy, or you may not see it")
	// ErrClusterRolloutStrategyChanged is a strategy somebody else changed since it was read
	ErrClusterRolloutStrategyChanged = NewBcode(409, 34017, "somebody else changed the strategy. Open it again")
	// ErrClusterRolloutStrategyExists is a name that another strategy has
	ErrClusterRolloutStrategyExists = NewBcode(409, 34018, "there is a strategy of this name already")
	// ErrClusterRolloutStrategyInUse is a strategy that rollouts have still to take their steps from
	ErrClusterRolloutStrategyInUse = NewBcode(409, 34019, "rollouts that have not started use this strategy")
	// ErrClusterRolloutNoSteps is a rollout whose steps are asked for before it has any
	ErrClusterRolloutNoSteps = NewBcode(400, 34020, "the rollout has no steps yet")
	// ErrClusterPoolDeletes is a change that deletes clusters, from somebody who may not delete them
	ErrClusterPoolDeletes = NewBcode(403, 34021, "this change can delete clusters, which you don't have permission to do")
	// ErrNoSuchSharedInfrastructure is shared infrastructure that is not there, or that the person may not see
	ErrNoSuchSharedInfrastructure = NewBcode(404, 34022, "there is no such shared infrastructure, or you may not see it")
	// ErrNoSuchPlaneResource is an object that has gone, or that no plane of the cluster made
	ErrNoSuchPlaneResource = NewBcode(404, 34023, "no plane made this, or it is no longer there")
	// ErrPlaneResourceSecret is a Secret, whoever made it
	ErrPlaneResourceSecret = NewBcode(403, 34024, "Secrets are not shown")
	// ErrPlaneResourceOutOfReach is an object in a cluster that is not connected
	ErrPlaneResourceOutOfReach = NewBcode(400, 34025, "the cluster is not connected")
	// ErrPlaneNotOnCluster is a plane that the cluster's blueprint does not have
	ErrPlaneNotOnCluster = NewBcode(404, 34026, "this plane is not on the cluster")
	// ErrPlaneWorkflowNotStarted is a plane whose workflow has not run for its current version
	ErrPlaneWorkflowNotStarted = NewBcode(400, 34027, "the plane's workflow has not started yet")
	// ErrPlaneWorkflowNotWaiting is a workflow that is asked to go on and is not suspended
	ErrPlaneWorkflowNotWaiting = NewBcode(400, 34028, "the plane's workflow is not suspended")
	// ErrClusterSpecRequest is a plane or a blueprint that is not written as one
	ErrClusterSpecRequest = NewBcode(400, 34029, "invalid request. Check the name and what it is set to")
	// ErrClusterSpecChanged is a plane or a blueprint somebody else changed since it was read
	ErrClusterSpecChanged = NewBcode(409, 34030, "somebody else changed this. Reload the page and try again")
	// ErrClusterSpecExists is a name that another plane or blueprint has
	ErrClusterSpecExists = NewBcode(409, 34031, "this name is already in use")
	// ErrClusterSpecVersion is a version to publish that is not a semantic one
	ErrClusterSpecVersion = NewBcode(400, 34032, "a version is three numbers, such as 1.4.0")
	// ErrClusterSpecVersionTaken is a version that is published already
	ErrClusterSpecVersionTaken = NewBcode(409, 34033, "this version is already published")
	// ErrClusterSpecNeverPublished is changes to discard with no version to go back to
	ErrClusterSpecNeverPublished = NewBcode(400, 34034, "there is no published version to go back to")
	// ErrSharedInfrastructureInUse is shared infrastructure to delete that clusters or pools still require
	ErrSharedInfrastructureInUse = NewBcode(409, 34035, "this shared infrastructure is still in use")
	// ErrSpokeClusterNotDeletable is a cluster that its pool made, or that KubeVela did not make
	ErrSpokeClusterNotDeletable = NewBcode(400, 34036, "only a provisioned cluster outside a pool can be deleted here")
	// ErrSpokeClusterOccupied is a cluster to delete with Applications still on it
	ErrSpokeClusterOccupied = NewBcode(409, 34037, "applications are still on this cluster. Remove them first")
	// ErrClusterRolloutBreaks is a rollout that starts only if it may take away what clusters or applications require
	ErrClusterRolloutBreaks = NewBcode(409, 34038, "clusters or applications require the current version")
	// ErrClusterHasData is a cluster, or a pool, whose data would be lost with it, which was not agreed to
	ErrClusterHasData = NewBcode(409, 34039, "there is data here that would be deleted")
)
