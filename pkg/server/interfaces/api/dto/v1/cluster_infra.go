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
	"time"

	"encoding/json"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	wfTypesv1alpha1 "github.com/kubevela/pkg/apis/oam/v1alpha1"
	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	kvfleet "github.com/oam-dev/kubevela/pkg/oam/fleet"
	"github.com/oam-dev/kubevela/pkg/utils/schema"
	querytypes "github.com/oam-dev/kubevela/pkg/utils/types"
)

// FleetMeta is what is shown of an object's metadata. Annotations are left out: kubectl keeps the whole spec in one.
type FleetMeta struct {
	Name              string            `json:"name"`
	Namespace         string            `json:"namespace,omitempty"`
	CreationTimestamp *metav1.Time      `json:"creationTimestamp,omitempty"`
	Labels            map[string]string `json:"labels,omitempty"`
	// Deleting is whether it was deleted and is not gone yet.
	Deleting bool `json:"deleting,omitempty"`
}

// FleetCluster is a cluster joined to the hub. It never says how the hub signs in to it.
type FleetCluster struct {
	// Kind is SharedInfrastructure where it is that, which the graphs and pages show as they do a cluster, and not set for one.
	Kind     string             `json:"kind,omitempty"`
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
	// Shared is what only shared infrastructure has.
	Shared *SharedInfrastructure `json:"shared,omitempty"`
	// Removal is how its removal stands, once somebody has deleted it, and RemovalHook what would run before one. A list leaves
	// RemovalHook out.
	Removal     *Removal     `json:"removal,omitempty"`
	RemovalHook *RemovalHook `json:"removalHook,omitempty"`
	// Upgrade is the move to another version of its blueprint that it waits in.
	Upgrade *ClusterUpgrade `json:"upgrade,omitempty"`
}

// ClusterUpgrade is a cluster's move to a later version of its blueprint that waits for an Operation. Until that lets it go the
// cluster stays at From.
type ClusterUpgrade struct {
	// State is Waiting, Running or Failed.
	State   string    `json:"state"`
	From    string    `json:"from"`
	To      string    `json:"to"`
	Started time.Time `json:"started"`
	// Reason is what it waits for, where that is no Operation of its own.
	Reason string `json:"reason,omitempty"`
	// Operation is the one it waits for, by name.
	Operation string `json:"operation,omitempty"`
}

// SharedInfrastructure is what is shown of a SharedInfrastructure beyond what it has in common with a cluster.
type SharedInfrastructure struct {
	DeletionPolicy v1beta1.SharedDeletionPolicy `json:"deletionPolicy"`
	// Plane is what it is made of. Its name, where a cluster's planes have theirs, is v1beta1.SharedInfrastructurePlane.
	Plane ClusterPlaneSpec `json:"plane"`
	// UsedBy are the clusters, pools and other shared infrastructure that keep it from being deleted.
	UsedBy []SharedInfrastructureUser `json:"usedBy"`
}

// SharedInfrastructureUser is what uses shared infrastructure.
type SharedInfrastructureUser struct {
	Name string `json:"name"`
	// Kind is ClusterPool or SharedInfrastructure where it is that, and not set for a cluster.
	Kind string `json:"kind,omitempty"`
}

// ListSharedInfrastructureResponse is every SharedInfrastructure.
type ListSharedInfrastructureResponse struct {
	SharedInfrastructure []*FleetCluster `json:"sharedInfrastructure"`
}

// FleetClusterSpec is what is shown of a SpokeCluster's spec.
type FleetClusterSpec struct {
	Mode         v1beta1.SpokeClusterMode    `json:"mode,omitempty"`
	BlueprintRef *v1beta1.BlueprintReference `json:"blueprintRef,omitempty"`
	// Shared names the shared infrastructure it uses, by the name its planes read each by.
	Shared map[string]v1beta1.SharedInfrastructureReference `json:"shared,omitempty"`
	// Properties names the parameters that it sets on each plane, by the plane's name. A value can be a password, so none is here.
	Properties map[string][]string `json:"properties,omitempty"`
	// DeletionPolicy is what becomes of a cluster that its blueprint made once its SpokeCluster is deleted.
	DeletionPolicy v1beta1.ProvisionDeletionPolicy `json:"deletionPolicy,omitempty"`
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
	Triggers           []v1beta1.SpokeClusterTrigger     `json:"triggers,omitempty"`
	Shared             []v1beta1.SharedInfrastructureUse `json:"shared,omitempty"`
	// NeedsReplacement is why it takes a new cluster to have what it is set to.
	NeedsReplacement string `json:"needsReplacement,omitempty"`
	// PoolOperations are what its pool ran on it, for the last change of each kind.
	PoolOperations []kvfleet.PoolRun `json:"poolOperations,omitempty"`
	// Operations are the phases of the Operations that the triggers started, by name, of those that are still kept. A list
	// leaves them out.
	Operations map[string]v2alpha1.OperationPhase `json:"operations,omitempty"`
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
	// Kubernetes is the lowest version of it that will do for the blueprint and its Deploy planes.
	Kubernetes string `json:"kubernetes,omitempty"`
}

// FleetBlueprintPlane is a plane of a published ClusterBlueprint.
type FleetBlueprintPlane struct {
	Name      string                     `json:"name"`
	Ref       v1beta1.BlueprintReference `json:"ref"`
	DependsOn []string                   `json:"dependsOn,omitempty"`
	// Stage is left out where the plane is not there to say.
	Stage v1beta1.ClusterPlaneStage `json:"stage,omitempty"`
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

// ClusterApplicationHealth is how what an application has on one cluster is.
type ClusterApplicationHealth string

// The healths of an application on a cluster. Unknown is one with objects there and no component that says how it is.
const (
	ClusterApplicationHealthy     ClusterApplicationHealth = "Healthy"
	ClusterApplicationUnhealthy   ClusterApplicationHealth = "Unhealthy"
	ClusterApplicationProgressing ClusterApplicationHealth = "Progressing"
	ClusterApplicationUnknown     ClusterApplicationHealth = "Unknown"
)

// ClusterApplication is an application in one environment, by what it has on a cluster.
type ClusterApplication struct {
	Name       string                        `json:"name"`
	Alias      string                        `json:"alias,omitempty"`
	Project    string                        `json:"project"`
	Env        string                        `json:"env"`
	Health     ClusterApplicationHealth      `json:"health"`
	Components []ClusterApplicationComponent `json:"components"`
	// AlsoOn are the other clusters it is on.
	AlsoOn []string `json:"alsoOn"`
	// DeployedAt is when its last workflow started.
	DeployedAt *metav1.Time `json:"deployedAt,omitempty"`
}

// ClusterApplicationComponent is a component on the cluster. Message is what one that is not healthy says.
type ClusterApplicationComponent struct {
	Name    string `json:"name"`
	Message string `json:"message,omitempty"`
}

// ListClusterApplicationsResponse is the applications on a cluster, without those that planes are set up by.
type ListClusterApplicationsResponse struct {
	Applications []ClusterApplication `json:"applications"`
	// Hidden is how many more there are that the person may not see.
	Hidden int `json:"hidden"`
}

// PlaneDetail is a plane on one cluster, or in shared infrastructure, and how it is deployed there.
type PlaneDetail struct {
	Name     string                  `json:"name"`
	Revision string                  `json:"revision,omitempty"`
	Phase    v1beta1.SpokePlanePhase `json:"phase"`
	Message  string                  `json:"message,omitempty"`
	// Namespace is the one its cluster is in, on the hub.
	Namespace  string                 `json:"namespace"`
	Components []PlaneDetailComponent `json:"components"`
	Policies   []PlanePolicy          `json:"policies,omitempty"`
	// Workflow is left out until the plane is first sent.
	Workflow *PlaneWorkflow `json:"workflow,omitempty"`
	// Reads are what its components read of each other, of its sources and of other planes, and what other planes read of them.
	Reads []PlaneRead `json:"reads,omitempty"`
}

// PlaneDetailComponent is a component of a plane, and how it is.
type PlaneDetailComponent struct {
	PlaneComponent

	Phase   v1beta1.SpokePlanePhase `json:"phase,omitempty"`
	Message string                  `json:"message,omitempty"`
	// Traits are those that KubeVela has said something of.
	Traits []PlaneTrait `json:"traits,omitempty"`
}

// PlaneTrait is how a trait of a component is.
type PlaneTrait struct {
	Type    string `json:"type"`
	Healthy bool   `json:"healthy"`
	Message string `json:"message,omitempty"`
}

// PlanePolicy names a policy of the Application.
type PlanePolicy struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

// PlaneWorkflow is the steps that set a plane up, and how far they are.
type PlaneWorkflow struct {
	// Mode is DAG or StepByStep.
	Mode string `json:"mode"`
	// Phase is initializing until the first step starts.
	Phase     workflowv1alpha1.WorkflowRunPhase `json:"phase"`
	Message   string                            `json:"message,omitempty"`
	Suspend   bool                              `json:"suspend"`
	StartTime *metav1.Time                      `json:"startTime,omitempty"`
	EndTime   *metav1.Time                      `json:"endTime,omitempty"`
	// Requested is what somebody asked of it that KubeVela has not done yet.
	Requested PlaneWorkflowAct `json:"requested,omitempty"`
	// Steps are those of the last run, with each that has not started as pending.
	Steps []workflowv1alpha1.WorkflowStepStatus `json:"steps"`
	Spec  []PlaneWorkflowStep                   `json:"spec"`
}

// PlaneWorkflowStepBase is a step without what it is given. If is as the plane was published, before a blueprint's values,
// which can be passwords, are in it. DependsOn has what a run adds for the component that a step applies.
type PlaneWorkflowStepBase struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	DependsOn []string `json:"dependsOn,omitempty"`
	If        string   `json:"if,omitempty"`
}

// PlaneWorkflowStep is a step, or a group of them.
type PlaneWorkflowStep struct {
	PlaneWorkflowStepBase

	SubSteps []PlaneWorkflowStepBase `json:"subSteps,omitempty"`
}

// PlaneRead is what one component reads of another, of a source, or of another plane, or that plane of it.
type PlaneRead struct {
	From PlaneReadEnd `json:"from"`
	To   PlaneReadEnd `json:"to"`
	// Items have the value of a plane's output alone, and never that of a source.
	Items []DataFlowItem `json:"items"`
}

// PlaneReadEnd has one of its fields set.
type PlaneReadEnd struct {
	Component string `json:"component,omitempty"`
	Plane     string `json:"plane,omitempty"`
	Source    string `json:"source,omitempty"`
}

// PlaneWorkflowAct is something a person does to the workflow of a plane.
type PlaneWorkflowAct string

const (
	// PlaneWorkflowResume lets a workflow that waits for somebody go on.
	PlaneWorkflowResume PlaneWorkflowAct = "resume"
	// PlaneWorkflowRestart runs it again from its first step.
	PlaneWorkflowRestart PlaneWorkflowAct = "restart"
	// PlaneWorkflowTerminate ends it, and leaves what it has applied.
	PlaneWorkflowTerminate PlaneWorkflowAct = "terminate"
)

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

// PlaneResourceRef names an object in a cluster.
type PlaneResourceRef struct {
	APIVersion string
	Kind       string
	Namespace  string
	Name       string
}

// PlaneResourceDetail is an object a plane made, as it is where it was made.
type PlaneResourceDetail struct {
	Resource map[string]interface{} `json:"resource"`
}

// ClusterInfraYAML is an object as the hub has it. Hidden is set where settings were taken out of it.
type ClusterInfraYAML struct {
	YAML   string `json:"yaml"`
	Hidden bool   `json:"hidden,omitempty"`
}

// ClusterHistory is what rollouts did to a cluster.
type ClusterHistory struct {
	// Entries are the newest first.
	Entries []ClusterHistoryEntry `json:"entries"`
	// Revisions are the blueprint versions that the entries name, of those that are still there.
	Revisions map[string]ClusterBlueprintSpec `json:"revisions"`
}

// ClusterHistoryEntry is what one rollout did to it.
type ClusterHistoryEntry struct {
	v1beta1.ClusterRolloutCluster `json:",inline"`
	Rollout                       ClusterHistoryRollout `json:"rollout"`
}

// ClusterHistoryRollout is a rollout in the history of a cluster.
type ClusterHistoryRollout struct {
	Name      string                      `json:"name"`
	Phase     v1beta1.ClusterRolloutPhase `json:"phase,omitempty"`
	StartTime *metav1.Time                `json:"startTime,omitempty"`
	// By is who started it.
	By string `json:"by,omitempty"`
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
	// UpgradeHook is what runs before the cluster moves to it.
	UpgradeHook *UpgradeHook `json:"upgradeHook,omitempty"`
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

// ClusterBlueprint is a blueprint with every version of it that was published.
type ClusterBlueprint struct {
	Metadata FleetMeta `json:"metadata"`
	// Latest is its newest revision.
	Latest string `json:"latest,omitempty"`
	// Revisions are the newest first.
	Revisions []ClusterBlueprintRevision `json:"revisions"`
	// Clusters are those that follow it.
	Clusters []BlueprintCluster `json:"clusters"`
	// Rollout is the one that is moving its clusters.
	Rollout string `json:"rollout,omitempty"`
	// RequiredBy is what the newest version of each blueprint requires of this one.
	RequiredBy []BlueprintRequiredBy `json:"requiredBy,omitempty"`
	// Unpublished is the blueprint as it is written now.
	Unpublished UnpublishedClusterBlueprint `json:"unpublished"`
}

// ClusterBlueprintRevision is a published version of a ClusterBlueprint.
type ClusterBlueprintRevision struct {
	Name string `json:"name"`
	// Version is as KubeVela has it, without a v.
	Version string               `json:"version"`
	Created metav1.Time          `json:"created"`
	Spec    ClusterBlueprintSpec `json:"spec"`
	// Flows are what its planes read of the blueprints it requires, and what those that require it read of it. Each end is of
	// a blueprint. A list of blueprints leaves them out.
	Flows []PlaneFlow `json:"flows,omitempty"`
	// Breaks are the clusters that would lose what they require if those that follow the blueprint moved to this version.
	Breaks []BlueprintBreak `json:"breaks,omitempty"`
}

// ClusterBlueprintSpec is a ClusterBlueprint as it was published, without the values it sets on its planes.
type ClusterBlueprintSpec struct {
	Description string                                `json:"description,omitempty"`
	Requires    []v1beta1.ClusterBlueprintRequirement `json:"requires,omitempty"`
	Planes      []ClusterBlueprintPlane               `json:"planes"`
	// Kubernetes is the lowest version of it that will do for the blueprint and its Deploy planes.
	Kubernetes string `json:"kubernetes,omitempty"`
}

// ClusterBlueprintPlane is a plane of a published ClusterBlueprint. Settings names the values that the blueprint sets on it. A
// value can be a password, so in its place is a number, which two versions share where they set the same.
type ClusterBlueprintPlane struct {
	FleetBlueprintPlane

	Settings map[string]int `json:"settings,omitempty"`
}

// BlueprintCluster is a cluster that follows a blueprint.
type BlueprintCluster struct {
	Name string `json:"name"`
	// Revision is the one it is on. It is left out for a cluster that is on none of this blueprint yet.
	Revision string `json:"revision,omitempty"`
	// Pinned is a cluster that names its revision, which rollouts pass over.
	Pinned bool `json:"pinned,omitempty"`
	// Health is that of its planes, or Disconnected.
	Health string `json:"health,omitempty"`
}

// BlueprintRequiredBy is a blueprint that requires another, at which versions, and how many clusters it was matched for.
type BlueprintRequiredBy struct {
	Blueprint string `json:"blueprint"`
	Version   string `json:"version"`
	Clusters  int    `json:"clusters"`
}

// BlueprintBreak is a cluster that would lose what it requires: another at Version of the blueprint. Blueprint is the one it
// follows itself.
type BlueprintBreak struct {
	Cluster string `json:"cluster"`
	// Kind is ClusterPool where it is that, and not set for a cluster.
	Kind      string `json:"kind,omitempty"`
	Blueprint string `json:"blueprint"`
	Version   string `json:"version"`
}

// ListClusterBlueprintsResponse is every ClusterBlueprint.
type ListClusterBlueprintsResponse struct {
	Blueprints []*ClusterBlueprint `json:"blueprints"`
}

// ClusterPlane is a plane with every version of it that was published.
type ClusterPlane struct {
	Metadata FleetMeta `json:"metadata"`
	Latest   string    `json:"latest,omitempty"`
	// Revisions are the newest first.
	Revisions []ClusterPlaneRevision `json:"revisions"`
	// UsedBy is every published blueprint version that has the plane, by blueprint and then the newest first.
	UsedBy []PlaneUse `json:"usedBy"`
	// Clusters are those that have the plane.
	Clusters []PlaneCluster `json:"clusters"`
	// Unpublished is the plane as it is written now.
	Unpublished UnpublishedClusterPlane `json:"unpublished"`
}

// ClusterPlaneRevision is a published version of a ClusterPlane.
type ClusterPlaneRevision struct {
	Name    string           `json:"name"`
	Version string           `json:"version"`
	Created metav1.Time      `json:"created"`
	Spec    ClusterPlaneSpec `json:"spec"`
}

// ClusterPlaneSpec is what is shown of a published ClusterPlane: what it sets up by name, and not what with.
type ClusterPlaneSpec struct {
	Description string                    `json:"description,omitempty"`
	Stage       v1beta1.ClusterPlaneStage `json:"stage"`
	// InPlace is which changes to a Provision plane a cluster can take without being replaced.
	InPlace *v1beta1.ClusterPlaneInPlace `json:"inPlace,omitempty"`
	// Kubernetes is the lowest version of it that will do, of the hub for a Provision plane.
	Kubernetes string                  `json:"kubernetes,omitempty"`
	Namespace  string                  `json:"namespace,omitempty"`
	Components []ClusterPlaneComponent `json:"components"`
	Policies   []PlanePolicy           `json:"policies,omitempty"`
	// Workflow is its own, or the one it is set up by without one.
	Workflow *ClusterPlaneWorkflow `json:"workflow,omitempty"`
	// Reads are what its components read of each other, of its sources and of other planes.
	Reads      []PlaneRead             `json:"reads,omitempty"`
	Outputs    []ClusterPlaneOutput    `json:"outputs,omitempty"`
	Parameters []ClusterPlaneParameter `json:"parameters,omitempty"`
	Sources    []PlaneSource           `json:"sources,omitempty"`
	Triggers   []PlaneTrigger          `json:"triggers,omitempty"`
}

// ClusterPlaneComponent names a component of a published plane and the types of its traits.
type ClusterPlaneComponent struct {
	PlaneComponent

	Traits []string `json:"traits,omitempty"`
}

// ClusterPlaneWorkflow is the steps of a published plane.
type ClusterPlaneWorkflow struct {
	// Mode is DAG or StepByStep.
	Mode  string              `json:"mode"`
	Steps []PlaneWorkflowStep `json:"steps"`
}

// PlaneComponent names a component of a plane.
type PlaneComponent struct {
	Name      string   `json:"name"`
	Type      string   `json:"type"`
	DependsOn []string `json:"dependsOn,omitempty"`
}

// ClusterPlaneOutput names an output of a plane.
type ClusterPlaneOutput struct {
	Name string `json:"name"`
	// Component is the one it is read from.
	Component string `json:"component,omitempty"`
}

// ClusterPlaneParameter is something a blueprint can set on a plane. It says that there is a default, and not what it is.
type ClusterPlaneParameter struct {
	Name string `json:"name"`
	// Type is string, int, number or bool, or empty for anything else.
	Type        string `json:"type,omitempty"`
	Required    bool   `json:"required,omitempty"`
	Description string `json:"description,omitempty"`
}

// PlaneSource names something outside a plane that it reads.
type PlaneSource struct {
	Name string `json:"name"`
	Type string `json:"type"`
	// AutoUpdate is that a changed value is applied at once, and not with the next blueprint version.
	AutoUpdate bool `json:"autoUpdate,omitempty"`
}

// PlaneTrigger names an Operation that a plane has started on each of its clusters.
type PlaneTrigger struct {
	Name string `json:"name"`
	// Type is cronjob or resource-watcher.
	Type     string `json:"type"`
	Template string `json:"template"`
	// ServiceAccount is who starts it.
	ServiceAccount string `json:"serviceAccount"`
}

// PlaneUse is a blueprint version that has a plane, and the plane's revision in it.
type PlaneUse struct {
	Blueprint string `json:"blueprint"`
	Revision  string `json:"revision"`
	Newest    bool   `json:"newest,omitempty"`
	Plane     string `json:"plane"`
}

// PlaneCluster is a cluster that has a plane, and which revision.
type PlaneCluster struct {
	Name     string `json:"name"`
	Revision string `json:"revision"`
}

// ListClusterPlanesResponse is every ClusterPlane.
type ListClusterPlanesResponse struct {
	Planes []*ClusterPlane `json:"planes"`
}

// ClusterPool is a pool of clusters. Of the template that they are made from it leaves out what a value can be a password in.
type ClusterPool struct {
	Metadata FleetMeta         `json:"metadata"`
	Spec     ClusterPoolSpec   `json:"spec"`
	Status   ClusterPoolStatus `json:"status"`
	// Blueprint is the version that a new cluster starts on, and Revision its name.
	Blueprint *FleetBlueprint `json:"blueprint,omitempty"`
	Revision  string          `json:"revision,omitempty"`
	// Shared is what the shared infrastructure that its template names has now.
	Shared []v1beta1.SharedInfrastructureUse `json:"shared,omitempty"`
}

// ClusterPoolSpec is how many clusters a pool has: Replicas, or what Autoscaling keeps it within.
type ClusterPoolSpec struct {
	Replicas    *int32                  `json:"replicas,omitempty"`
	Autoscaling *ClusterPoolAutoscaling `json:"autoscaling,omitempty"`
	// UpdateStrategy is how clusters made from another template are replaced.
	UpdateStrategy *v1beta1.ClusterPoolUpdateStrategy `json:"updateStrategy,omitempty"`
	// DeleteData is that clusters are deleted though there is data on them. Those with data stay otherwise.
	DeleteData bool `json:"deleteData,omitempty"`
	// MaxHeldReplicas is how many clusters are kept at most for the least that applications need. There is no limit without it.
	MaxHeldReplicas *int32 `json:"maxHeldReplicas,omitempty"`
	// Operations run on each cluster at points in its life, which waits for them. They have no parameter's value.
	Operations []kvfleet.PoolOperation `json:"operations,omitempty"`
	Template   ClusterPoolTemplate     `json:"template"`
}

// ClusterData is what is on a cluster that would be deleted with it.
type ClusterData struct {
	Cluster string `json:"cluster"`
	// Claims are the volume claims, as <namespace>/<name>.
	Claims []string `json:"claims,omitempty"`
	// Unknown is why nobody can tell, which counts as there being data.
	Unknown string `json:"unknown,omitempty"`
}

// ClusterDataResponse is what would be deleted with a cluster, or with those of a pool.
type ClusterDataResponse struct {
	Data []ClusterData `json:"data"`
}

// ClusterPoolAutoscaling is the fewest and most clusters of a pool that is sized by use.
type ClusterPoolAutoscaling struct {
	MinReplicas    int32            `json:"minReplicas"`
	MaxReplicas    int32            `json:"maxReplicas"`
	ScaleDownAfter *metav1.Duration `json:"scaleDownAfter,omitempty"`
}

// ClusterPoolTemplate is what is shown of the template of a pool's clusters.
type ClusterPoolTemplate struct {
	Spec FleetClusterSpec `json:"spec"`
}

// ClusterPoolStatus is how a pool stands.
type ClusterPoolStatus struct {
	Replicas        int32 `json:"replicas"`
	ReadyReplicas   int32 `json:"readyReplicas"`
	DesiredReplicas int32 `json:"desiredReplicas"`
	// OutdatedReplicas is how many clusters were made from another template than the pool has now.
	OutdatedReplicas int32                             `json:"outdatedReplicas,omitempty"`
	Metrics          []v1beta1.ClusterPoolMetricStatus `json:"metrics,omitempty"`
	LastScaleTime    *metav1.Time                      `json:"lastScaleTime,omitempty"`
	Message          string                            `json:"message,omitempty"`
	Members          []ClusterPoolMember               `json:"members,omitempty"`
	// Requirements are what its clusters' blueprint requires. No cluster is made until all are met.
	Requirements []v1beta1.SpokeClusterRequirement `json:"requirements,omitempty"`
}

// ClusterPoolMember is a cluster of a pool, and the blueprint revision that it is on.
type ClusterPoolMember struct {
	v1beta1.ClusterPoolMember

	Revision string `json:"revision,omitempty"`
	// Operations are what the pool ran on it, for the last change of each kind.
	Operations []kvfleet.PoolRun `json:"operations,omitempty"`
}

// ListClusterPoolsResponse is every ClusterPool.
type ListClusterPoolsResponse struct {
	Pools []*ClusterPool `json:"pools"`
}

// ClusterRollout is a rollout as the screens have it.
type ClusterRollout struct {
	Metadata FleetMeta            `json:"metadata"`
	Spec     ClusterRolloutSpec   `json:"spec"`
	Status   ClusterRolloutStatus `json:"status"`
	// ChildRollouts are those that it started, with their steps and clusters. A list leaves them out.
	ChildRollouts []*ClusterRollout `json:"childRollouts,omitempty"`
	// May is what the person asking may do to it now. A list leaves it out.
	May []ClusterRolloutAct `json:"may,omitempty"`
}

// ClusterRolloutSpec is what is shown of a ClusterRollout's spec.
type ClusterRolloutSpec struct {
	TargetBlueprint  *v1beta1.ClusterRolloutTarget            `json:"targetBlueprint,omitempty"`
	TargetBlueprints []v1beta1.ClusterRolloutTarget           `json:"targetBlueprints,omitempty"`
	StrategyRef      *v1beta1.ClusterRolloutStrategyReference `json:"strategyRef,omitempty"`
	// Workflow is set where the steps are the rollout's own. A list leaves the steps out of it.
	Workflow          *ClusterRolloutWorkflow `json:"workflow,omitempty"`
	Paused            bool                    `json:"paused,omitempty"`
	BreakRequirements bool                    `json:"breakRequirements,omitempty"`
	Invoker           *ClusterRolloutInvoker  `json:"invoker,omitempty"`
}

// ClusterRolloutInvoker is who started a rollout, without the groups they are in.
type ClusterRolloutInvoker struct {
	User string `json:"user"`
	// Person is who was in the role that User is.
	Person string `json:"person,omitempty"`
}

// ClusterRolloutWorkflow is the steps of a rollout.
type ClusterRolloutWorkflow struct {
	Steps []ClusterRolloutStep `json:"steps"`
}

// ClusterRolloutStatus is what is shown of a ClusterRollout's status. A list leaves out the steps and the clusters.
type ClusterRolloutStatus struct {
	Phase            v1beta1.ClusterRolloutPhase     `json:"phase,omitempty"`
	Message          string                          `json:"message,omitempty"`
	TargetRevision   string                          `json:"targetRevision,omitempty"`
	TargetBlueprints []v1beta1.ClusterRolloutTarget  `json:"targetBlueprints,omitempty"`
	Steps            []ClusterRolloutStep            `json:"steps,omitempty"`
	Workflow         *ClusterRolloutProgress         `json:"workflow,omitempty"`
	Counts           *v1beta1.ClusterRolloutCounts   `json:"counts,omitempty"`
	Clusters         []v1beta1.ClusterRolloutCluster `json:"clusters,omitempty"`
	Children         []v1beta1.ClusterRolloutChild   `json:"children,omitempty"`
	Parent           *v1beta1.ClusterRolloutParent   `json:"parent,omitempty"`
	Requests         []v1beta1.ClusterRolloutRequest `json:"requests,omitempty"`
	StartTime        *metav1.Time                    `json:"startTime,omitempty"`
	CompletionTime   *metav1.Time                    `json:"completionTime,omitempty"`
}

// ClusterRolloutProgress is how far the steps of a rollout are.
type ClusterRolloutProgress struct {
	Suspend bool                                  `json:"suspend,omitempty"`
	Steps   []workflowv1alpha1.WorkflowStepStatus `json:"steps,omitempty"`
}

// ClusterRolloutStepBase is a step of a rollout, without what it is given: its properties, its condition and the items of a
// loop can each hold a password.
type ClusterRolloutStepBase struct {
	Name      string                            `json:"name"`
	Type      string                            `json:"type"`
	Alias     string                            `json:"alias,omitempty"`
	Meta      *wfTypesv1alpha1.WorkflowStepMeta `json:"meta,omitempty"`
	DependsOn []string                          `json:"dependsOn,omitempty"`
}

// ClusterRolloutStep is a step, or a group of them.
type ClusterRolloutStep struct {
	ClusterRolloutStepBase

	Mode     string                   `json:"mode,omitempty"`
	SubSteps []ClusterRolloutStepBase `json:"subSteps,omitempty"`
	// ForEach is set for a step that repeats.
	ForEach *ClusterRolloutLoop `json:"forEach,omitempty"`
}

// ClusterRolloutLoop is whether a step repeats for one item after another or for all at once.
type ClusterRolloutLoop struct {
	Mode string `json:"mode,omitempty"`
}

// ClusterRolloutAct is something a person does to a rollout.
type ClusterRolloutAct string

const (
	// RolloutActPause keeps it from doing more.
	RolloutActPause ClusterRolloutAct = "pause"
	// RolloutActUnpause lets it go on.
	RolloutActUnpause ClusterRolloutAct = "unpause"
	// RolloutActResume lets a step that waits for somebody go on.
	RolloutActResume ClusterRolloutAct = "resume"
	// RolloutActTerminate ends it, and leaves each cluster on the version it is on.
	RolloutActTerminate ClusterRolloutAct = "terminate"
)

// ListClusterRolloutsResponse is every ClusterRollout, the newest first.
type ListClusterRolloutsResponse struct {
	Rollouts []*ClusterRollout `json:"rollouts"`
}

// StartClusterRolloutRequest is a rollout to start: of one blueprint, whose clusters it moves, or of several that its steps
// start rollouts of. It goes by a strategy, by steps of its own or, with neither, moves every cluster at once.
type StartClusterRolloutRequest struct {
	Namespace         string                         `json:"namespace,omitempty" optional:"true"`
	TargetBlueprint   *v1beta1.ClusterRolloutTarget  `json:"targetBlueprint,omitempty" optional:"true"`
	TargetBlueprints  []v1beta1.ClusterRolloutTarget `json:"targetBlueprints,omitempty" optional:"true"`
	Strategy          string                         `json:"strategy,omitempty" optional:"true"`
	Steps             []WorkflowStep                 `json:"steps,omitempty" optional:"true"`
	BreakRequirements bool                           `json:"breakRequirements,omitempty" optional:"true"`
}

// PreviewClusterRolloutRequest is what a rollout would move clusters to.
type PreviewClusterRolloutRequest struct {
	Namespace string `json:"namespace,omitempty" optional:"true"`
	// Targets are blueprints. One with no revision is its newest.
	Targets []v1beta1.ClusterRolloutTarget `json:"targets"`
}

// ClusterRolloutPreview is what a rollout started now would do.
type ClusterRolloutPreview struct {
	Changes []ClusterRolloutPreviewChange `json:"changes"`
	// Breaks are the clusters that would lose what they require. KubeVela refuses the rollout for them, and for Losses, unless it
	// is to break requirements.
	Breaks []ClusterRolloutPreviewBreak `json:"breaks,omitempty"`
	// Losses are the Applications that need a plane the clusters would no longer have.
	Losses []ClusterRolloutPreviewLoss `json:"losses,omitempty"`
	// HiddenLosses is how many more there are that the person may not see.
	HiddenLosses int `json:"hiddenLosses,omitempty"`
	// LossesUnknown is that what Applications have on the clusters could not be read. KubeVela reads it as the rollout starts.
	LossesUnknown bool `json:"lossesUnknown,omitempty"`
	// Data is what is on the clusters that would be replaced and that stay until it is moved or deleted.
	Data []ClusterData `json:"data,omitempty"`
	// WaitsFor are the rollouts that have to finish before this one starts.
	WaitsFor []ClusterRolloutPreviewAhead `json:"waitsFor,omitempty"`
}

// ClusterRolloutPreviewAhead is a rollout that another has to wait for.
type ClusterRolloutPreviewAhead struct {
	Name  string                      `json:"name"`
	Phase v1beta1.ClusterRolloutPhase `json:"phase"`
	// Clusters are those it has that the other is for. One that waits itself has none yet.
	Clusters []string `json:"clusters,omitempty"`
}

// ClusterRolloutPreviewBreak is a cluster that would lose what it requires: another at Version of the blueprint Requires.
type ClusterRolloutPreviewBreak struct {
	Cluster string `json:"cluster"`
	// Kind is ClusterPool where it is that, and not set for a cluster.
	Kind string `json:"kind,omitempty"`
	// Blueprint is the one it follows itself, where that is known.
	Blueprint string `json:"blueprint"`
	Requires  string `json:"requires"`
	Version   string `json:"version"`
}

// ClusterRolloutPreviewLoss is an application that would lose planes it needs.
type ClusterRolloutPreviewLoss struct {
	Name     string   `json:"name"`
	Alias    string   `json:"alias,omitempty"`
	Env      string   `json:"env,omitempty"`
	Planes   []string `json:"planes"`
	Clusters []string `json:"clusters"`
}

// ClusterRolloutPreviewChange is what becomes of a cluster, or of those of a pool that the same becomes of.
type ClusterRolloutPreviewChange struct {
	Name string `json:"name"`
	// Kind is ClusterPool where it is that, and not set for a cluster.
	Kind      string `json:"kind,omitempty"`
	Blueprint string `json:"blueprint"`
	Clusters  int    `json:"clusters"`
	// From is the version that they are on.
	From string                      `json:"from,omitempty"`
	What ClusterRolloutPreviewAction `json:"what"`
	// Why says more of it, where there is more to say.
	Why string `json:"why,omitempty"`
	// RunsFirst is the OperationTemplate that runs on it before it is updated.
	RunsFirst string `json:"runsFirst,omitempty"`
	// DeletesData is that replaced clusters are deleted though there is data on them.
	DeletesData bool `json:"deletesData,omitempty"`
}

// ClusterRolloutPreviewAction is what a rollout does with a cluster.
type ClusterRolloutPreviewAction string

const (
	// RolloutReplaces has the pool make a new cluster and delete this one.
	RolloutReplaces ClusterRolloutPreviewAction = "replaced"
	// RolloutUpdates changes the cluster as it is.
	RolloutUpdates ClusterRolloutPreviewAction = "updated"
	// RolloutSkips leaves the cluster as it is.
	RolloutSkips ClusterRolloutPreviewAction = "skipped"
	// RolloutWaits holds the cluster until what it needs is there.
	RolloutWaits ClusterRolloutPreviewAction = "waiting"
	// RolloutFails can't move the cluster, and counts it as failed.
	RolloutFails ClusterRolloutPreviewAction = "failed"
)

// ActOnClusterRolloutRequest names the step to resume. Left out, it is every one that waits.
type ActOnClusterRolloutRequest struct {
	Step string `json:"step,omitempty" optional:"true"`
}

// ClusterInfraRef names what a call made.
type ClusterInfraRef struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
}

// ClusterRolloutStrategy is a strategy and the rollouts that went by it.
type ClusterRolloutStrategy struct {
	Metadata    FleetMeta            `json:"metadata"`
	Description string               `json:"description,omitempty"`
	Steps       []ClusterRolloutStep `json:"steps"`
	// Rollouts is how many went by it, of those that are kept, and LastUsed when the last of them was created.
	Rollouts int          `json:"rollouts,omitempty"`
	LastUsed *metav1.Time `json:"lastUsed,omitempty"`
	// Running have started, so they have its steps as they were then.
	Running []string `json:"running,omitempty"`
	// Waiting have not started, and take its steps when they do.
	Waiting []string `json:"waiting,omitempty"`
	// Editable is whether the person asking may change it. A list leaves it out.
	Editable bool `json:"editable,omitempty"`
}

// ListClusterRolloutStrategiesResponse is every ClusterRolloutStrategy.
type ListClusterRolloutStrategiesResponse struct {
	Strategies []*ClusterRolloutStrategy `json:"strategies"`
}

// ClusterRolloutStrategySteps is the steps of a strategy with what each is given, for whoever may change them.
type ClusterRolloutStrategySteps struct {
	Steps []WorkflowStep `json:"steps"`
	// Version is the strategy's as it was read, which a change to it is refused without.
	Version string `json:"version"`
}

// CreateClusterRolloutStrategyRequest is a strategy to create, with Steps or a copy of those that Rollout runs.
type CreateClusterRolloutStrategyRequest struct {
	Namespace   string         `json:"namespace,omitempty" optional:"true"`
	Name        string         `json:"name"`
	Description string         `json:"description,omitempty" optional:"true"`
	Steps       []WorkflowStep `json:"steps,omitempty" optional:"true"`
	Rollout     string         `json:"rollout,omitempty" optional:"true"`
}

// UpdateClusterRolloutStrategyRequest is what a strategy is to be. Version is the one that ClusterRolloutStrategySteps gave.
type UpdateClusterRolloutStrategyRequest struct {
	Description string         `json:"description,omitempty" optional:"true"`
	Steps       []WorkflowStep `json:"steps"`
	Version     string         `json:"version"`
}

// CheckStepsRequest is the steps of a rollout, or of a plane, as they are being written. Of a step's properties only the name
// and component are looked at.
type CheckStepsRequest struct {
	Plane bool                           `json:"plane,omitempty" optional:"true"`
	Mode  wfTypesv1alpha1.WorkflowMode   `json:"mode,omitempty" optional:"true"`
	Steps []wfTypesv1alpha1.WorkflowStep `json:"steps"`
}

// CheckStepsResponse has the steps that KubeVela would refuse.
type CheckStepsResponse struct {
	Problems []StepProblem `json:"problems"`
}

// StepProblem is what is wrong with the if of a step.
type StepProblem struct {
	Step    string `json:"step"`
	Message string `json:"message"`
}

// ClusterRolloutStrategyVersion is a strategy's as it was left by a change, which the next change to it names.
type ClusterRolloutStrategyVersion struct {
	Version string `json:"version"`
}

// ClusterSpecPublication is where a plane or a blueprint stands between what is written and its newest version.
type ClusterSpecPublication struct {
	// Changed is that what is written differs from the newest version, or that there is no version.
	Changed bool `json:"changed,omitempty"`
	// Changes are since the newest version. What a value was and is now is left out where it can be a password.
	Changes []ClusterSpecChange `json:"changes,omitempty"`
	// Publishing is a version that was asked for and is not there yet, and Problem why KubeVela does not publish it.
	Publishing string `json:"publishing,omitempty"`
	Problem    string `json:"problem,omitempty"`
	// Editable and Publishable are what the person asking may do. A list leaves them out.
	Editable    bool `json:"editable,omitempty"`
	Publishable bool `json:"publishable,omitempty"`
}

// UnpublishedClusterPlane is a plane as it is written now.
type UnpublishedClusterPlane struct {
	ClusterSpecPublication

	Spec ClusterPlaneSpec `json:"spec"`
}

// UnpublishedClusterBlueprint is a blueprint as it is written now.
type UnpublishedClusterBlueprint struct {
	ClusterSpecPublication

	Spec ClusterBlueprintSpec `json:"spec"`
}

// ClusterSpecChange is a component, a source or another part that was added, removed or changed.
type ClusterSpecChange struct {
	// Section is the field of the spec that it is in, or details for what is about the whole.
	Section string `json:"section"`
	Name    string `json:"name,omitempty"`
	// Kind is added, removed, changed or, for steps in another order, moved.
	Kind string `json:"kind"`
	// Fields are what differs in one that is changed.
	Fields []ClusterSpecFieldChange `json:"fields,omitempty"`
}

// ClusterSpecFieldChange is a field that differs. From and To are left out where they are not a short value, or may not be
// shown.
type ClusterSpecFieldChange struct {
	Path string      `json:"path"`
	Kind string      `json:"kind"`
	From interface{} `json:"from,omitempty"`
	To   interface{} `json:"to,omitempty"`
}

// ClusterSpecToEdit is a plane or a blueprint with every value, for whoever may change it.
type ClusterSpecToEdit struct {
	Spec json.RawMessage `json:"spec"`
	// Published is the newest version as it was written, where there is one.
	Published json.RawMessage `json:"published,omitempty"`
	// Steps are the workflow's, as the workflow editor has them.
	Steps []WorkflowStep `json:"steps,omitempty"`
	// Parameters are a plane's with their defaults, and nil where its parameter is more than a list of plain values.
	Parameters []ClusterPlaneParameterToEdit `json:"parameters"`
	// Definitions are what a plane uses, at the version that publishing it now would keep.
	Definitions []ClusterPlaneDefinition `json:"definitions,omitempty"`
	Changes     []ClusterSpecChange      `json:"changes,omitempty"`
	// Version is the object's as it was read, which a change to it is refused without.
	Version string `json:"version"`
}

// ClusterPlaneParameterToEdit is a parameter with its default.
type ClusterPlaneParameterToEdit struct {
	ClusterPlaneParameter

	Default interface{} `json:"default,omitempty"`
}

// ClusterPlaneDefinition is a definition that a plane uses.
type ClusterPlaneDefinition struct {
	Name string `json:"name"`
	// Kind is component, trait, source, policy or workflowstep.
	Kind   string   `json:"kind"`
	UsedBy []string `json:"usedBy"`
	// Version is the version or the API line that is kept. Latest is that there is neither.
	Version string `json:"version,omitempty"`
	Latest  bool   `json:"latest,omitempty"`
}

// EditClusterSpecRequest is what a plane or a blueprint is to be. Version is the one that ClusterSpecToEdit gave.
type EditClusterSpecRequest struct {
	Spec json.RawMessage `json:"spec"`
	// Steps, where it is set, is the workflow's in place of those in Spec.
	Steps *[]WorkflowStep `json:"steps,omitempty" optional:"true"`
	// Parameters, where it is set, is what a plane's parameter lists in place of the one in Spec.
	Parameters *[]ClusterPlaneParameterToEdit `json:"parameters,omitempty" optional:"true"`
	Version    string                         `json:"version"`
}

// CreateClusterSpecRequest is a plane or a blueprint to make. It is not published.
type CreateClusterSpecRequest struct {
	Namespace string          `json:"namespace,omitempty" optional:"true"`
	Name      string          `json:"name"`
	Spec      json.RawMessage `json:"spec"`
}

// PublishClusterSpecRequest publishes what was read at Version as Publish, such as 1.4.0.
type PublishClusterSpecRequest struct {
	Publish string `json:"publish"`
	Version string `json:"version"`
}

// ClusterSpecVersion is an object's version as a change left it, which the next change to it names.
type ClusterSpecVersion struct {
	Version string `json:"version"`
}

// ClusterSetupToEdit is a pool or shared infrastructure with every value, for whoever may change it.
type ClusterSetupToEdit struct {
	Spec   json.RawMessage   `json:"spec"`
	Labels map[string]string `json:"labels,omitempty"`
	// ReadBy is, of shared infrastructure, the pools that make their clusters with outputs of it.
	ReadBy []SharedInfrastructureReader `json:"readBy,omitempty"`
	// Version is the object's as it was read, which a change to it is refused without.
	Version string `json:"version"`
}

// SharedInfrastructureReader is a pool whose Provision planes read outputs of shared infrastructure. Its clusters
// can be replaced as they change, unless Waits.
type SharedInfrastructureReader struct {
	Pool  string   `json:"pool"`
	Reads []string `json:"reads"`
	Waits bool     `json:"waits,omitempty"`
}

// CreateClusterSetupRequest is a pool or shared infrastructure to make.
type CreateClusterSetupRequest struct {
	Namespace string            `json:"namespace,omitempty" optional:"true"`
	Name      string            `json:"name"`
	Labels    map[string]string `json:"labels,omitempty" optional:"true"`
	Spec      json.RawMessage   `json:"spec"`
}

// EditClusterSetupRequest is what a pool or shared infrastructure is to be. Version is the one that ClusterSetupToEdit gave.
type EditClusterSetupRequest struct {
	Spec json.RawMessage `json:"spec"`
	// Labels, where it is set, is all the labels it is to have.
	Labels  *map[string]string `json:"labels,omitempty" optional:"true"`
	Version string             `json:"version"`
}

// ListClusterCredentialProvidersResponse is the credential providers that are registered on the hub.
type ListClusterCredentialProvidersResponse struct {
	Providers []ClusterCredentialProvider `json:"providers"`
}

// ClusterCredentialProvider gives KubeVela access to clusters. Settings is the form for what it takes, from the OpenAPI schema
// that it registered with, and null where a form cannot hold all of it.
type ClusterCredentialProvider struct {
	Name     string                `json:"name"`
	Settings []*schema.UIParameter `json:"settings"`
}
