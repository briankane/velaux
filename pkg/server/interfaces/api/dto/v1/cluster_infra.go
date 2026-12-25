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
	"encoding/json"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	querytypes "github.com/oam-dev/kubevela/pkg/utils/types"
)

// FleetMeta is what is shown of an object's metadata. Annotations are left out: kubectl keeps the whole spec in one.
type FleetMeta struct {
	Name              string            `json:"name"`
	Namespace         string            `json:"namespace,omitempty"`
	CreationTimestamp *metav1.Time      `json:"creationTimestamp,omitempty"`
	Labels            map[string]string `json:"labels,omitempty"`
}

// FleetCluster is a cluster joined to the hub. It never says how the hub signs in to it.
type FleetCluster struct {
	Metadata FleetMeta          `json:"metadata"`
	Spec     FleetClusterSpec   `json:"spec"`
	Status   FleetClusterStatus `json:"status"`

	Alias string `json:"alias,omitempty"`
	// Unmanaged is a cluster joined without a SpokeCluster: nothing is known of it but that it is joined.
	Unmanaged bool `json:"unmanaged,omitempty"`
	// Pool is the ClusterPool that made it.
	Pool *FleetPool `json:"pool,omitempty"`
	// Blueprint is the revision it is on, as it was published.
	Blueprint *FleetBlueprint `json:"blueprint,omitempty"`
	// Newest is the newest revision of the blueprint it follows.
	Newest string `json:"newest,omitempty"`
	// Rolling is whether status.rollout, the last that had the cluster, is still going.
	Rolling bool `json:"rolling,omitempty"`
}

// FleetClusterSpec is what is shown of a SpokeCluster's spec.
type FleetClusterSpec struct {
	BlueprintRef *v1beta1.BlueprintReference `json:"blueprintRef,omitempty"`
}

// FleetClusterStatus is what is shown of a SpokeCluster's status.
type FleetClusterStatus struct {
	Connection         v1beta1.ConnectionState           `json:"connection,omitempty"`
	Conditions         []metav1.Condition                `json:"conditions,omitempty"`
	ClusterInfo        *FleetClusterInfo                 `json:"clusterInfo,omitempty"`
	LastProbeTime      *metav1.Time                      `json:"lastProbeTime,omitempty"`
	Cloud              *v1beta1.SpokeClusterCloudStatus  `json:"cloud,omitempty"`
	AssignedBlueprint  *v1beta1.BlueprintReference       `json:"assignedBlueprint,omitempty"`
	DispatchedRevision string                            `json:"dispatchedRevision,omitempty"`
	Health             *v1beta1.SpokeClusterHealth       `json:"health,omitempty"`
	Planes             []v1beta1.SpokeClusterPlane       `json:"planes,omitempty"`
	Rollout            *v1beta1.SpokeClusterRollout      `json:"rollout,omitempty"`
	Requirements       []v1beta1.SpokeClusterRequirement `json:"requirements,omitempty"`
}

// FleetClusterInfo is what the hub found a cluster to be, without where its API server is.
type FleetClusterInfo struct {
	KubernetesVersion string                  `json:"kubernetesVersion,omitempty"`
	Platform          string                  `json:"platform,omitempty"`
	Region            string                  `json:"region,omitempty"`
	Nodes             *v1beta1.SpokeNodesInfo `json:"nodes,omitempty"`
}

// FleetPool names a ClusterPool.
type FleetPool struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

// FleetBlueprint is a published ClusterBlueprint, without the values it sets on its planes.
type FleetBlueprint struct {
	Description string                                `json:"description,omitempty"`
	Requires    []v1beta1.ClusterBlueprintRequirement `json:"requires,omitempty"`
	Planes      []FleetBlueprintPlane                 `json:"planes"`
}

// FleetBlueprintPlane is a plane of a published ClusterBlueprint.
type FleetBlueprintPlane struct {
	Name      string                     `json:"name"`
	Ref       v1beta1.BlueprintReference `json:"ref"`
	DependsOn []string                   `json:"dependsOn,omitempty"`
}

// ListFleetClustersResponse is every cluster joined to the hub.
type ListFleetClustersResponse struct {
	Clusters []*FleetCluster `json:"clusters"`
}

// PlaneFlowEnd is a plane of a cluster.
type PlaneFlowEnd struct {
	Of    string `json:"of"`
	Plane string `json:"plane"`
}

// PlaneFlowItem is an output of one plane that another reads. Value is left out until it is known.
type PlaneFlowItem struct {
	Read     string `json:"read"`
	Property string `json:"property"`
	Value    string `json:"value,omitempty"`
}

// PlaneFlow is what one plane reads of another, in its own cluster or one that it requires.
type PlaneFlow struct {
	From  PlaneFlowEnd    `json:"from"`
	To    PlaneFlowEnd    `json:"to"`
	Items []PlaneFlowItem `json:"items"`
}

// FleetGraph is clusters and what passes between their planes.
type FleetGraph struct {
	Clusters []*FleetCluster `json:"clusters"`
	Flows    []PlaneFlow     `json:"flows"`
}

// PlaneResource is an object a plane made in a cluster, with what was made for it below. A Secret is named and never read.
type PlaneResource struct {
	Plane      string `json:"plane"`
	Component  string `json:"component"`
	Cluster    string `json:"cluster"`
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
	// Missing is set for one that is recorded and not there, and Unread for one that could not be read.
	Missing      bool                         `json:"missing,omitempty"`
	Unread       bool                         `json:"unread,omitempty"`
	ResourceTree *querytypes.ResourceTreeNode `json:"resourceTree"`
}

// ListPlaneResourcesResponse is what the planes made in a cluster.
type ListPlaneResourcesResponse struct {
	Resources []PlaneResource `json:"resources"`
}

// BlueprintChoice is a ClusterBlueprint a cluster can follow, with its published revisions, the newest first.
type BlueprintChoice struct {
	Name      string                    `json:"name"`
	Latest    string                    `json:"latest,omitempty"`
	Revisions []BlueprintRevisionChoice `json:"revisions"`
}

// BlueprintRevisionChoice is a published revision of a ClusterBlueprint.
type BlueprintRevisionChoice struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

// ListBlueprintChoicesResponse is every ClusterBlueprint a cluster can follow.
type ListBlueprintChoicesResponse struct {
	Blueprints []BlueprintChoice `json:"blueprints"`
}

// SetClusterBlueprintRequest is the blueprint a cluster is to follow: a BlueprintReference, or null for none. Following none
// takes everything its blueprint set up out of the cluster, so leaving ref out is refused rather than read as that.
type SetClusterBlueprintRequest struct {
	Ref json.RawMessage `json:"ref"`
}
