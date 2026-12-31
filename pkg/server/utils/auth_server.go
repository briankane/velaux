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

package utils

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apiserver/pkg/endpoints/request"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// NewServerClient returns a client that acts as VelaUX itself, whatever user the request carries:
// for VelaUX's own records and the system reads it makes on a user's behalf.
func NewServerClient(cli client.Client) client.Client {
	return &fixedClient{Client: cli, as: asServer}
}

// NewAdminClient returns a client that acts in UXAdminGroup as VelaUX itself, whatever user the request carries: for
// setting VelaUX up on the hub, and for reads its own ServiceAccount is not given, such as of clusters' credentials.
func NewAdminClient(cli client.Client) client.Client {
	return &fixedClient{Client: cli, as: func(ctx context.Context) context.Context { return ContextWithUserInfo(AsVelaUXAdmin(ctx)) }}
}

// asServer drops the user to impersonate.
func asServer(ctx context.Context) context.Context {
	return request.WithUser(ctx, nil)
}

// fixedClient makes every call as the one identity as puts on the context.
type fixedClient struct {
	client.Client
	as func(context.Context) context.Context
}

// Get .
func (c *fixedClient) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	return c.Client.Get(c.as(ctx), key, obj, opts...)
}

// List .
func (c *fixedClient) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	return c.Client.List(c.as(ctx), list, opts...)
}

// Create .
func (c *fixedClient) Create(ctx context.Context, obj client.Object, opts ...client.CreateOption) error {
	return c.Client.Create(c.as(ctx), obj, opts...)
}

// Delete .
func (c *fixedClient) Delete(ctx context.Context, obj client.Object, opts ...client.DeleteOption) error {
	return c.Client.Delete(c.as(ctx), obj, opts...)
}

// Update .
func (c *fixedClient) Update(ctx context.Context, obj client.Object, opts ...client.UpdateOption) error {
	return c.Client.Update(c.as(ctx), obj, opts...)
}

// Patch .
func (c *fixedClient) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.PatchOption) error {
	return c.Client.Patch(c.as(ctx), obj, patch, opts...)
}

// Apply .
func (c *fixedClient) Apply(ctx context.Context, obj runtime.ApplyConfiguration, opts ...client.ApplyOption) error {
	return c.Client.Apply(c.as(ctx), obj, opts...)
}

// DeleteAllOf .
func (c *fixedClient) DeleteAllOf(ctx context.Context, obj client.Object, opts ...client.DeleteAllOfOption) error {
	return c.Client.DeleteAllOf(c.as(ctx), obj, opts...)
}

// Status .
func (c *fixedClient) Status() client.SubResourceWriter {
	return &fixedSubResourceClient{SubResourceClient: c.Client.SubResource("status"), as: c.as}
}

// SubResource .
func (c *fixedClient) SubResource(subResource string) client.SubResourceClient {
	return &fixedSubResourceClient{SubResourceClient: c.Client.SubResource(subResource), as: c.as}
}

type fixedSubResourceClient struct {
	client.SubResourceClient
	as func(context.Context) context.Context
}

// Get .
func (c *fixedSubResourceClient) Get(ctx context.Context, obj, subResource client.Object, opts ...client.SubResourceGetOption) error {
	return c.SubResourceClient.Get(c.as(ctx), obj, subResource, opts...)
}

// Create .
func (c *fixedSubResourceClient) Create(ctx context.Context, obj, subResource client.Object, opts ...client.SubResourceCreateOption) error {
	return c.SubResourceClient.Create(c.as(ctx), obj, subResource, opts...)
}

// Update .
func (c *fixedSubResourceClient) Update(ctx context.Context, obj client.Object, opts ...client.SubResourceUpdateOption) error {
	return c.SubResourceClient.Update(c.as(ctx), obj, opts...)
}

// Patch .
func (c *fixedSubResourceClient) Patch(ctx context.Context, obj client.Object, patch client.Patch, opts ...client.SubResourcePatchOption) error {
	return c.SubResourceClient.Patch(c.as(ctx), obj, patch, opts...)
}

// Apply .
func (c *fixedSubResourceClient) Apply(ctx context.Context, obj runtime.ApplyConfiguration, opts ...client.SubResourceApplyOption) error {
	return c.SubResourceClient.Apply(c.as(ctx), obj, opts...)
}
