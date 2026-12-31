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
	"fmt"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	kerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	velatypes "github.com/oam-dev/kubevela/apis/types"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	velautils "github.com/oam-dev/kubevela/pkg/utils"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/utils"
)

// uxReaderRules is what a non-admin outside a project may read on any cluster: only through
// VelaUX, which alone may act in kubevela:ux:reader, and never Secrets.
var uxReaderRules = []rbacv1.PolicyRule{
	{APIGroups: []string{""}, Resources: []string{"configmaps"}, ResourceNames: []string{"vela-addon-registry"}, Verbs: []string{"get"}},
	{APIGroups: []string{"core.oam.dev"}, Resources: []string{"applications", "resourcetrackers", "componentdefinitions", "traitdefinitions", "policydefinitions",
		"workflowstepdefinitions", "sourcedefinitions", "definitionrevisions",
		"spokeclusters", "sharedinfrastructures", "clusterblueprints", "clusterblueprintrevisions", "clusterplanes", "clusterplanerevisions", "clusterpools", "clusterrollouts", "clusterrolloutstrategies", "operations"}, Verbs: []string{"get", "list", "watch"}},
	{APIGroups: []string{"config.oam.dev"}, Resources: []string{"configs", "configtemplates"}, Verbs: []string{"get", "list", "watch"}},
	{APIGroups: []string{"cue.oam.dev"}, Resources: []string{"packages"}, Verbs: []string{"get", "list", "watch"}},
}

// uxClusterRules are what a platform admin reads on a joined cluster beside Kubernetes' own view role, never Secrets.
var uxClusterRules = append([]rbacv1.PolicyRule{
	{APIGroups: []string{""}, Resources: []string{"nodes", "persistentvolumes"}, Verbs: []string{"get", "list", "watch"}},
	{APIGroups: []string{"storage.k8s.io"}, Resources: []string{"storageclasses"}, Verbs: []string{"get", "list", "watch"}},
	{APIGroups: []string{"apiextensions.k8s.io"}, Resources: []string{"customresourcedefinitions"}, Verbs: []string{"get", "list", "watch"}},
	{APIGroups: []string{"metrics.k8s.io"}, Resources: []string{"nodes", "pods"}, Verbs: []string{"get", "list"}},
}, uxReaderRules...)

const (
	// clusterAccessConfig is KubeVela's Config, and its template, of what people hold on joined clusters.
	clusterAccessConfig = "cluster-access"
	uxClusterRole       = utils.UXAdminGroup + ":cluster"
)

// hubKeepsClusterAccess reports whether KubeVela says what people hold on joined clusters, so that VelaUX must not give its
// admins more. KubeVela installs the template with what does so.
func (c *clusterServiceImpl) hubKeepsClusterAccess(ctx context.Context) (bool, error) {
	err := c.K8sClient.Get(multicluster.ContextInLocalCluster(utils.AsVelaUXAdmin(ctx)), client.ObjectKey{Namespace: velatypes.DefaultKubeVelaNS, Name: clusterAccessConfig}, &configv1alpha1.ConfigTemplate{})
	if err == nil {
		return true, nil
	}
	if kerrors.IsNotFound(err) || meta.IsNoMatchError(err) {
		return false, nil
	}
	return false, err
}

// grantUXOnCluster gives VelaUX's groups their rights on a cluster: kubevela:ux:reader is bound to a ClusterRole of
// uxReaderRules, and kubevela:ux:admin to cluster-admin. With kept, KubeVela keeps what people hold there: admins only read,
// and change things in a session or as KubeVela lets them, and VelaUX itself has cluster-admin for its own work. A
// kubevela:ux binding is left as it is. cli must act as VelaUX: the requesting user has no rights on the cluster until these
// exist.
func grantUXOnCluster(ctx context.Context, cli client.Client, cluster string, kept bool) error {
	ctx = multicluster.ContextWithClusterName(ctx, cluster)
	if err := writeRole(ctx, cli, utils.UXReaderGroup, uxReaderRules); err != nil {
		return err
	}
	if err := bindGroup(ctx, cli, utils.UXReaderGroup, utils.UXReaderGroup); err != nil {
		return err
	}
	if !kept {
		return bindGroup(ctx, cli, utils.UXAdminGroup, "cluster-admin")
	}
	if err := bind(ctx, cli, utils.UXServerUser, "cluster-admin", rbacv1.UserKind, utils.UXServerUser); err != nil {
		return err
	}
	if err := writeRole(ctx, cli, uxClusterRole, uxClusterRules); err != nil {
		return err
	}
	if err := bind(ctx, cli, uxClusterRole, uxClusterRole, rbacv1.GroupKind, utils.UXAdminGroup); err != nil {
		return err
	}
	return bindGroup(ctx, cli, utils.UXAdminGroup, "view")
}

func writeRole(ctx context.Context, cli client.Client, name string, rules []rbacv1.PolicyRule) error {
	existing := &rbacv1.ClusterRole{}
	switch err := cli.Get(ctx, client.ObjectKey{Name: name}, existing); {
	case kerrors.IsNotFound(err):
		return cli.Create(ctx, &rbacv1.ClusterRole{ObjectMeta: metav1.ObjectMeta{Name: name}, Rules: rules})
	case err != nil:
		return err
	}
	existing.Rules = rules
	return cli.Update(ctx, existing)
}

// bindGroup binds group to the ClusterRole role, in a ClusterRoleBinding named after the group.
func bindGroup(ctx context.Context, cli client.Client, group, role string) error {
	return bind(ctx, cli, group, role, rbacv1.GroupKind, group)
}

// bind binds a user or group to the ClusterRole role, in a ClusterRoleBinding called name.
func bind(ctx context.Context, cli client.Client, name, role, kind, who string) error {
	want := rbacv1.ClusterRoleBinding{
		ObjectMeta: metav1.ObjectMeta{Name: name},
		RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "ClusterRole", Name: role},
		Subjects:   []rbacv1.Subject{{Kind: kind, APIGroup: rbacv1.GroupName, Name: who}},
	}
	existing := &rbacv1.ClusterRoleBinding{}
	err := cli.Get(ctx, client.ObjectKey{Name: name}, existing)
	if kerrors.IsNotFound(err) {
		return cli.Create(ctx, &want)
	}
	if err != nil {
		return err
	}
	if existing.RoleRef != want.RoleRef {
		// roleRef is immutable.
		if err := cli.Delete(ctx, existing); err != nil {
			return err
		}
		return cli.Create(ctx, &want)
	}
	existing.Subjects = want.Subjects
	return cli.Update(ctx, existing)
}

// grantUXOnJoined gives VelaUX's groups their rights on a cluster just joined.
func (c *clusterServiceImpl) grantUXOnJoined(ctx context.Context, cluster string) error {
	kept, err := c.hubKeepsClusterAccess(ctx)
	if err != nil {
		return err
	}
	return c.grantUXWhere(ctx, cluster, kept)
}

// grantUXWhere is grantUXOnCluster for a joined cluster, except where that is the hub itself, whose admins are the hub's.
func (c *clusterServiceImpl) grantUXWhere(ctx context.Context, cluster string, kept bool) error {
	if kept {
		hub, there := &corev1.Namespace{}, &corev1.Namespace{}
		if err := c.K8sClient.Get(multicluster.ContextInLocalCluster(utils.AsVelaUXAdmin(ctx)), client.ObjectKey{Name: metav1.NamespaceSystem}, hub); err != nil {
			return err
		}
		if err := c.ServerKubeClient.Get(multicluster.ContextWithClusterName(ctx, cluster), client.ObjectKey{Name: metav1.NamespaceSystem}, there); err != nil {
			return err
		}
		if hub.UID == there.UID {
			return nil
		}
	}
	return grantUXOnCluster(ctx, c.ServerKubeClient, cluster, kept)
}

// grantUXOnEveryCluster gives VelaUX's groups their rights on the hub and on each joined cluster,
// so clusters joined before a group existed have it too. The hub is written as VelaUX's admin, or,
// on an install that has bound only kubevela:ux, in that group; a cluster that can't be reached is
// left for its next join or start.
func (c *clusterServiceImpl) grantUXOnEveryCluster(ctx context.Context) error {
	err := grantUXOnCluster(utils.AsVelaUXAdmin(ctx), c.K8sClient, multicluster.ClusterLocalName, false)
	if kerrors.IsForbidden(err) {
		err = grantUXOnCluster(utils.AsUXDefaultGroup(ctx), c.K8sClient, multicluster.ClusterLocalName, false)
	}
	if err != nil {
		return fmt.Errorf("VelaUX could not give its groups their rights on this cluster: bind the group %s to cluster-admin, "+
			"or start VelaUX with --feature-gates=EnableImpersonation=false: %w", utils.UXAdminGroup, err)
	}
	kept, err := c.hubKeepsClusterAccess(ctx)
	if err != nil {
		klog.Warningf("could not tell who says what people hold on joined clusters, so VelaUX's rights there stay as they are: %v", err)
		return nil
	}
	clusters, err := c.Store.List(ctx, &model.Cluster{}, nil)
	if err != nil {
		return err
	}
	for _, entity := range clusters {
		cluster, ok := entity.(*model.Cluster)
		if !ok || cluster.Name == multicluster.ClusterLocalName {
			continue
		}
		if err := c.grantUXWhere(ctx, cluster.Name, kept); err != nil {
			klog.Warningf("could not give VelaUX's groups their rights on cluster %s: %v", velautils.Sanitize(cluster.Name), err)
		}
	}
	return nil
}
