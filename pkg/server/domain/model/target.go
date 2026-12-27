/*
Copyright 2021 The KubeVela Authors.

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

package model

func init() {
	RegisterModel(&Target{})
}

// Target defines the delivery target information for the application
// It includes kubernetes clusters or cloud service providers
type Target struct {
	BaseModel
	Name        string                 `json:"name" gorm:"primaryKey"`
	Alias       string                 `json:"alias,omitempty"`
	Project     string                 `json:"project"`
	Description string                 `json:"description,omitempty"`
	Cluster     *ClusterTarget         `json:"cluster,omitempty" gorm:"serializer:json"`
	Variable    map[string]interface{} `json:"variable,omitempty" gorm:"serializer:json"`

	// Environment is, with tenancy on, the env the target is of. A new one takes in Clusters of it, or all of them.
	Environment string   `json:"environment,omitempty" gorm:"-"`
	Clusters    []string `json:"clusters,omitempty" gorm:"-"`
	// Fixed is set for one that comes from the env itself or from the project's Tenant.
	Fixed bool `json:"fixed,omitempty" gorm:"-"`
	// Given is set for one nobody made, that an env deploys to a cluster through.
	Given bool `json:"given,omitempty" gorm:"-"`
}

// TableName return custom table name
func (d *Target) TableName() string {
	return tableNamePrefix + "target"
}

// ShortTableName is the compressed version of table name for kubeapi storage and others
func (d *Target) ShortTableName() string {
	return "tg"
}

// PrimaryKey return custom primary key
func (d *Target) PrimaryKey() string {
	return d.Name
}

// Index return custom index
func (d *Target) Index() map[string]interface{} {
	index := make(map[string]interface{})
	if d.Name != "" {
		index["name"] = d.Name
	}
	if d.Given {
		index["given"] = d.Given
	}
	if d.Project != "" {
		index["project"] = d.Project
	}
	return index
}

// ClusterTarget one kubernetes cluster delivery target
type ClusterTarget struct {
	ClusterName string `json:"clusterName" validate:"checkname"`
	Namespace   string `json:"namespace" optional:"true"`
}
