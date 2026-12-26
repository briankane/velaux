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
	"testing"
	"time"

	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"

	clusterv1alpha1 "github.com/oam-dev/cluster-gateway/pkg/apis/cluster/v1alpha1"
	clustercommon "github.com/oam-dev/cluster-gateway/pkg/common"
	configv1alpha1 "github.com/oam-dev/kubevela/apis/config.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"
	"github.com/oam-dev/kubevela/pkg/multicluster"
	kvtenancy "github.com/oam-dev/kubevela/pkg/tenancy"
)

func TestTenantSettingsShowOnlyWhatThePersonReachesAndMayChange(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	// cat may update retail (its own admin, say) but not acme above it.
	s.Allowed = func(verb, resource, name string) bool {
		return (verb == "update" && resource == "tenants" && name == "retail") || (verb == "create" && resource == "projects" && name == "vela-tenant-retail")
	}

	got, err := s.TenantSettings(ctx, "cat", nil, false, "retail")
	require.NoError(t, err)
	require.Equal(t, []string{"Acme", "Retail"}, got.Path)
	require.Equal(t, []Child{{Name: "shop", Alias: "Shop", Projects: 2, HubOnly: true}}, got.Children)
	require.Equal(t, []string{"store"}, got.Projects)
	require.Equal(t, Can{People: true, Children: true, Projects: true, Policies: false}, got.Can,
		"a Tenant's admins run its people and what is below it; what it may reach is acme's")

	_, err = s.TenantSettings(ctx, "cat", nil, false, "blog")
	require.ErrorIs(t, err, ErrNotReached, "cat is in no part of blog")
	_, err = s.TenantSettings(ctx, "eve", nil, true, "blog")
	require.NoError(t, err, "a platform admin reaches every Tenant")
}

func TestDestinationsOfferOnlyTheClustersTheLevelAboveAllows(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	for name, team := range map[string]string{"prod-eu": "retail", "prod-us": "retail", "lab": "games"} {
		require.NoError(t, s.Client.Create(ctx, &corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: multicluster.ClusterGatewaySecretNamespace,
			Labels:      map[string]string{clustercommon.LabelKeyClusterCredentialType: "X509Certificate", "team": team},
			Annotations: map[string]string{clusterv1alpha1.AnnotationClusterAlias: map[string]string{"prod-eu": "Europe"}[name]}}}))
	}
	clusters := func(tenant string, may bool) []Cluster {
		s.Allowed = func(string, string, string) bool { return may }
		got, err := s.TenantSettings(ctx, "eve", nil, true, tenant)
		require.NoError(t, err)
		return got.Clusters
	}
	all := []Cluster{{Name: "local"}, {Name: "lab", Labels: map[string]string{"team": "games"}},
		{Name: "prod-eu", Alias: "Europe", Labels: map[string]string{"team": "retail"}}, {Name: "prod-us", Labels: map[string]string{"team": "retail"}}}
	require.Equal(t, all, clusters("acme", true), "nothing is above it but the Platform")
	require.Equal(t, all[:1], clusters("retail", true), "acme was allowed nothing to pass on")

	retail := &v1alpha1.Tenant{}
	require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: "retail"}, retail))
	retail.Spec.AllowedDestinations = []v1alpha1.DestinationSelector{{ClusterSelector: &metav1.LabelSelector{MatchLabels: map[string]string{"team": "retail"}}, Envs: []string{"*"}}}
	require.NoError(t, s.Client.Update(ctx, retail))
	require.Equal(t, all[2:], clusters("shop", true), "retail's limit holds the Tenant below it")
	got, err := s.TenantSettings(ctx, "eve", nil, true, "retail")
	require.NoError(t, err)
	require.False(t, got.HubOnly)
	require.False(t, got.Children[0].HubOnly, "shop has what retail was allowed")
	require.Equal(t, all[:1], clusters("retail", true), "its own does not hold what the level above may choose")
	require.Empty(t, clusters("shop", false), "someone who may not choose is not shown them")
}

func TestTenantWritesKeepWhatTheyDoNotChange(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	shop := func() *v1alpha1.Tenant {
		tn := &v1alpha1.Tenant{}
		require.NoError(t, s.Client.Get(ctx, client.ObjectKey{Name: "shop"}, tn))
		return tn
	}
	tn := shop()
	tn.Spec.ProjectRoles = map[v1alpha1.ProjectRole]v1alpha1.ProjectRoleSettings{
		v1alpha1.ProjectRoleAdmin: {OperationImpact: []v1alpha1.OperationImpact{"Disruptive"}}}
	require.NoError(t, s.Client.Update(ctx, tn))

	admins := []v1alpha1.TenantAdmin{{Subject: rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "ann"}}}
	require.NoError(t, s.SetPeople(ctx, "ann", nil, "shop", admins, []v1alpha1.Member{user("cat"), user("dan")}))
	require.Equal(t, admins, shop().Spec.Admins)
	require.Len(t, shop().Spec.Members, 2)

	dev := &v1alpha1.SessionLimits{MaxDuration: metav1.Duration{Duration: 15 * time.Minute}, RequireReason: true}
	require.NoError(t, s.SetPolicies(ctx, "ada", nil, "shop", Policies{
		Sessions:   map[v1alpha1.ProjectRole]*v1alpha1.SessionLimits{v1alpha1.ProjectRoleDeveloper: dev},
		Attributes: map[string]string{"costCentre": "retail-42"}}))
	got := shop()
	require.Equal(t, dev, got.Spec.ProjectRoles[v1alpha1.ProjectRoleDeveloper].Sessions)
	require.Equal(t, []v1alpha1.OperationImpact{"Disruptive"}, got.Spec.ProjectRoles[v1alpha1.ProjectRoleAdmin].OperationImpact,
		"a role's other settings stay")
	require.Equal(t, "retail-42", got.Spec.Attributes["costCentre"])
	require.Len(t, got.Spec.Members, 2, "policies leave the people alone")

	require.ErrorIs(t, s.Remove(ctx, "ann", nil, "retail", &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "games"}}), ErrNotReached,
		"only a Tenant's own children are removed through it")
	require.NoError(t, s.AddChild(ctx, "ann", nil, "retail", "outlet", "Outlet"))
	require.NoError(t, s.Remove(ctx, "ann", nil, "retail", &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: "outlet"}}))
}

func TestOnlyHubAdminsChooseThePlatformsPeople(t *testing.T) {
	ctx, s := acme(t)
	platform, project := kvtenancy.PlatformObjects()
	platform.Spec.Admins = []v1alpha1.TenantAdmin{{Subject: rbacv1.Subject{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "ann"}}}
	require.NoError(t, s.Client.Create(ctx, platform))
	require.NoError(t, s.Client.Create(ctx, project))
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	// ann may update the Platform by name and create Projects, as its admin; only a hub admin updates every Tenant.
	s.Allowed = func(verb, resource, name string) bool {
		return (verb == "update" && name == platform.Name) || (verb == "create" && resource == "projects")
	}

	tenants, err := s.Tenants(ctx, "eve", nil, true)
	require.NoError(t, err)
	for _, tn := range tenants {
		require.Equal(t, tn.Name == platform.Name, tn.Platform, "only the Platform is marked: %s", tn.Name)
	}

	got, err := s.TenantSettings(ctx, "ann", nil, false, platform.Name)
	require.NoError(t, err)
	require.True(t, got.Platform)
	require.Equal(t, Can{}, got.Can, "the Platform's people are a hub admin's, and nothing goes under it")
}

func TestTenantSettingsShowSharingAndItsConnections(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	s.Allowed = func(string, string, string) bool { return true }
	require.NoError(t, s.Client.Create(ctx, &configv1alpha1.Config{ObjectMeta: metav1.ObjectMeta{Namespace: "vela-system", Name: "connections"},
		Spec: configv1alpha1.ConfigSpec{TemplateRef: &configv1alpha1.ConfigTemplateReference{Name: "namespace-access"},
			Properties: &runtime.RawExtension{Raw: []byte(`{"connections":[
				{"name":"retail-to-studio","from":"retail","to":"studio","configs":true},
				{"name":"blog-to-studio","from":"blog","to":"studio","secrets":true}]}`)}}}))

	toGames := v1alpha1.SharingRule{With: v1alpha1.SharingTargets{Tenants: []string{"games"}}, Configs: []string{"rates"}, Secrets: []string{"key"}}
	toBlog := v1alpha1.SharingRule{With: v1alpha1.SharingTargets{Projects: []string{"blog/live"}}, Configs: []string{"*"}}
	require.NoError(t, s.SetSharing(ctx, "cat", nil, "shop", "", []v1alpha1.SharingRule{toGames}))
	require.NoError(t, s.SetSharing(ctx, "cat", nil, "shop", "dev", []v1alpha1.SharingRule{toBlog}))
	require.Error(t, s.SetSharing(ctx, "cat", nil, "shop", "gone", nil))

	got, err := s.TenantSettings(ctx, "cat", nil, false, "shop")
	require.NoError(t, err)
	require.Equal(t, []Sharing{
		{Rule: toGames, Closed: []string{"connection retail-to-studio does not open Secrets"}},
		{Project: "dev", Rule: toBlog, Closed: []string{"no connection to blog"}},
	}, got.Sharing)
	require.Len(t, got.Connections, 1, "blog's connection is none of shop's")
	require.Equal(t, "retail-to-studio", got.Connections[0].Name)

	got, err = s.TenantSettings(ctx, "cat", nil, true, "games")
	require.NoError(t, err)
	require.Len(t, got.Connections, 2, "both reach games through studio")
}

func TestRemoveTakesWhatIsTheTenants(t *testing.T) {
	ctx, s := acme(t)
	s.As = func(string, []string) (client.Client, error) { return s.Client, nil }
	project := func(name string) *v1alpha1.Project {
		return &v1alpha1.Project{ObjectMeta: metav1.ObjectMeta{Name: name}}
	}
	tenant := func(name string) *v1alpha1.Tenant { return &v1alpha1.Tenant{ObjectMeta: metav1.ObjectMeta{Name: name}} }

	require.NoError(t, s.Remove(ctx, "cat", nil, "shop", project("web")))
	h, err := s.read(ctx)
	require.NoError(t, err)
	require.Equal(t, []string{"dev"}, h.projectsUnder("shop"))
	require.True(t, apierrors.IsNotFound(s.Remove(ctx, "cat", nil, "shop", project("store"))), "it is another Tenant's")
	require.ErrorIs(t, s.Remove(ctx, "cat", nil, "acme", tenant("shop")), ErrNotReached, "it is below another")
	require.NoError(t, s.Remove(ctx, "cat", nil, "acme", tenant("blog")))
}
