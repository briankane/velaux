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
	"cmp"
	"context"
	"slices"
	"strings"

	"k8s.io/apimachinery/pkg/types"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/common"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1beta1"
	"github.com/oam-dev/kubevela/pkg/multicluster"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
)

func (s *clusterInfraServiceImpl) ListClusterApplications(ctx context.Context, name string) (*apisv1.ListClusterApplicationsResponse, error) {
	if _, err := s.spoke(ctx, name); err != nil {
		return nil, err
	}
	var all v1beta1.ApplicationList
	if err := s.KubeClient.List(ctx, &all); err != nil {
		return nil, clusterInfraError(err)
	}
	out := &apisv1.ListClusterApplicationsResponse{Applications: []apisv1.ClusterApplication{}}
	known, err := s.applicationsSeen(ctx)
	if err != nil {
		return nil, err
	}
	for i := range all.Items {
		app := &all.Items[i]
		if app.Labels[labelMadeByPlane] != "" {
			continue
		}
		shown := onCluster(app, name)
		if shown == nil {
			continue
		}
		is, ok := known[client.ObjectKeyFromObject(app)]
		if !ok {
			out.Hidden++
			continue
		}
		shown.Name, shown.Alias, shown.Project, shown.Env = is.Name, is.Alias, is.Project, is.Env
		out.Applications = append(out.Applications, *shown)
	}
	slices.SortFunc(out.Applications, func(a, b apisv1.ClusterApplication) int {
		return cmp.Or(strings.Compare(a.Name, b.Name), strings.Compare(a.Env, b.Env))
	})
	return out, nil
}

// applicationsSeen is which application, and in which environment, each Application of the projects whose applications the
// person may list is.
func (s *clusterInfraServiceImpl) applicationsSeen(ctx context.Context) (map[types.NamespacedName]apisv1.ClusterApplication, error) {
	user, _ := ctx.Value(&apisv1.CtxKeyUser).(string)
	projects, err := s.ProjectService.ListUserProjects(ctx, user)
	if err != nil {
		return nil, err
	}
	may := map[string]bool{}
	for _, p := range projects {
		if _, may[p.Name], err = s.RBACService.ActIn(ctx, p.Name, "application", "list"); err != nil {
			return nil, err
		}
	}
	envs, err := s.Store.List(ctx, &model.Env{}, nil)
	if err != nil {
		return nil, err
	}
	in := map[string]*model.Env{}
	for _, e := range envs {
		if env := e.(*model.Env); may[env.Project] {
			in[env.Name] = env
		}
	}
	apps, err := s.Store.List(ctx, &model.Application{}, nil)
	if err != nil {
		return nil, err
	}
	aliases := map[string]string{}
	for _, e := range apps {
		app := e.(*model.Application)
		aliases[app.PrimaryKey()] = app.Alias
	}
	bindings, err := s.Store.List(ctx, &model.EnvBinding{}, nil)
	if err != nil {
		return nil, err
	}
	out := map[types.NamespacedName]apisv1.ClusterApplication{}
	for _, e := range bindings {
		b := e.(*model.EnvBinding)
		if env := in[b.Name]; env != nil {
			out[types.NamespacedName{Namespace: env.Namespace, Name: cmp.Or(b.AppDeployName, b.AppPrimaryKey)}] =
				apisv1.ClusterApplication{Name: b.AppPrimaryKey, Alias: aliases[b.AppPrimaryKey], Project: env.Project, Env: env.Name}
		}
	}
	return out, nil
}

// onCluster is what app has on cluster, or nil where that is nothing. Its health is that of its components there alone.
func onCluster(app *v1beta1.Application, cluster string) *apisv1.ClusterApplication {
	out := &apisv1.ClusterApplication{Health: apisv1.ClusterApplicationUnknown, Components: []apisv1.ClusterApplicationComponent{}, AlsoOn: []string{}}
	here, healthy := false, true
	at := func(name string) bool {
		name = cmp.Or(name, multicluster.ClusterLocalName)
		if name == cluster {
			here = true
			return true
		}
		if !slices.Contains(out.AlsoOn, name) {
			out.AlsoOn = append(out.AlsoOn, name)
		}
		return false
	}
	for _, r := range app.Status.AppliedResources {
		at(r.Cluster)
	}
	for _, c := range app.Status.Services {
		if !at(c.Cluster) {
			continue
		}
		shown := apisv1.ClusterApplicationComponent{Name: c.Name}
		if !c.Healthy {
			healthy = false
			shown.Message = cmp.Or(c.Message, traitMessage(c.Traits))
		}
		out.Components = append(out.Components, shown)
	}
	if !here {
		return nil
	}
	slices.Sort(out.AlsoOn)
	switch {
	case len(out.Components) > 0 && healthy:
		out.Health = apisv1.ClusterApplicationHealthy
	case beingDeployed(app.Status.Phase):
		out.Health = apisv1.ClusterApplicationProgressing
	case !healthy:
		out.Health = apisv1.ClusterApplicationUnhealthy
	}
	out.DeployedAt = app.CreationTimestamp.DeepCopy()
	if w := app.Status.Workflow; w != nil && !w.StartTime.IsZero() {
		out.DeployedAt = w.StartTime.DeepCopy()
	}
	return out
}

// traitMessage is what the first trait that is not healthy says.
func traitMessage(traits []common.ApplicationTraitStatus) string {
	for _, t := range traits {
		if !t.Healthy {
			return strings.TrimSuffix(t.Type+": "+t.Message, ": ")
		}
	}
	return ""
}

func beingDeployed(phase common.ApplicationPhase) bool {
	switch phase { //nolint:exhaustive // the rest have stopped, or wait for somebody
	case "", common.ApplicationStarting, common.ApplicationRendering, common.ApplicationPolicyGenerating, common.ApplicationRunningWorkflow:
		return true
	}
	return false
}
