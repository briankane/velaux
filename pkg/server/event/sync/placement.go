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

package sync

import (
	"context"
	"errors"
	"fmt"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/dynamic"
	"k8s.io/client-go/dynamic/dynamicinformer"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/cache"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/oam-dev/kubevela/apis/core.oam.dev/v1alpha1"

	"github.com/kubevela/velaux/pkg/server/domain/model"
	"github.com/kubevela/velaux/pkg/server/domain/repository"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore"
	"github.com/kubevela/velaux/pkg/server/infrastructure/datastore/tenancy"
)

var (
	// placementSettles is how long changes to Projects are gathered for before apps are looked at.
	placementSettles = time.Second
	// placementRetry is how soon apps that could not be brought in line are tried again.
	placementRetry = time.Minute
)

// PlacementSync keeps apps deploying to the clusters of their environments, with tenancy on. A Project's clusters change
// by labels, the CLI or kubectl, which VelaUX is told of by the Project alone.
type PlacementSync struct {
	KubeClient client.Client       `inject:"kubeClient"`
	KubeConfig *rest.Config        `inject:"kubeConfig"`
	Store      datastore.DataStore `inject:"datastore"`
}

// Start watches Projects until ctx is done. Without tenancy it does nothing.
func (p *PlacementSync) Start(ctx context.Context, errChan chan error) {
	if _, ok := p.Store.(*tenancy.Store); !ok {
		return
	}
	dynamicClient, err := dynamic.NewForConfig(p.KubeConfig)
	if err != nil {
		errChan <- err
		return
	}
	changed := make(chan struct{}, 1)
	changed <- struct{}{} // whatever changed while VelaUX was not running
	tell := func() {
		select {
		case changed <- struct{}{}:
		default:
		}
	}
	informer := dynamicinformer.NewFilteredDynamicSharedInformerFactory(dynamicClient, 0, metav1.NamespaceAll, nil).
		ForResource(v1alpha1.SchemeGroupVersion.WithResource("projects")).Informer()
	if _, err := informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc:    func(interface{}) { tell() },
		UpdateFunc: func(interface{}, interface{}) { tell() },
	}); err != nil {
		errChan <- err
		return
	}
	go informer.Run(ctx.Done())
	p.run(ctx, changed)
}

func (p *PlacementSync) run(ctx context.Context, changed <-chan struct{}) {
	var again <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-again:
		case <-changed:
			select {
			case <-ctx.Done():
				return
			case <-time.After(placementSettles):
			}
		}
		again = nil
		if err := p.place(ctx); err != nil {
			klog.ErrorS(err, "Bringing apps in line with their environments' clusters")
			again = time.After(placementRetry)
		}
	}
}

func (p *PlacementSync) place(ctx context.Context) error {
	envs, err := p.Store.List(ctx, &model.Env{}, nil)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range envs {
		env := e.(*model.Env)
		if err := repository.PlaceEnvApps(ctx, p.KubeClient, p.Store, env); err != nil {
			errs = append(errs, fmt.Errorf("environment %s: %w", env.Name, err))
		}
	}
	return errors.Join(errs...)
}
