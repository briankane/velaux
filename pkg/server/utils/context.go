/*
Copyright 2022 The KubeVela Authors.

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
)

type contextKey int

const (
	projectKey contextKey = iota
	usernameKey
	permissionKey
	asVelaUXAdminKey
	asUXDefaultGroupKey
	ownGroupsKey
	asThemselvesKey
	hubNameKey
)

// WithOwnGroups marks ctx to act in a project as the user and their own groups, as KubeVela's Tenants grant them,
// rather than in VelaUX's group for the project.
func WithOwnGroups(parent context.Context, groups []string) context.Context {
	return context.WithValue(parent, ownGroupsKey, append([]string{}, groups...))
}

// WithHubName marks ctx to act on the hub as name, what its API server calls the signed-in user.
func WithHubName(parent context.Context, name string) context.Context {
	return context.WithValue(parent, hubNameKey, name)
}

// HubNameFrom is the username ctx acts on the hub as: the one its API server knows the user by, or else VelaUX's own.
func HubNameFrom(ctx context.Context) (string, bool) {
	if name, _ := ctx.Value(hubNameKey).(string); name != "" {
		return name, true
	}
	return UsernameFrom(ctx)
}

// OwnGroupsFrom are the user's own groups, if ctx acts as them.
func OwnGroupsFrom(ctx context.Context) ([]string, bool) {
	groups, ok := ctx.Value(ownGroupsKey).([]string)
	return groups, ok
}

// AsThemselves is ctx acting on the hub outside any project as username and their own groups, holding none of VelaUX's.
func AsThemselves(parent context.Context, username string, groups []string) context.Context {
	return ContextWithUserInfo(context.WithValue(WithUsername(parent, username), asThemselvesKey, append([]string{}, groups...)))
}

// WithProject carries project in context
func WithProject(parent context.Context, project string) context.Context {
	return context.WithValue(parent, projectKey, project)
}

// ProjectFrom extract project from context
func ProjectFrom(ctx context.Context) (string, bool) {
	project, ok := ctx.Value(projectKey).(string)
	return project, ok
}

// WithUsername carries username in context
func WithUsername(parent context.Context, username string) context.Context {
	return context.WithValue(parent, usernameKey, username)
}

// UsernameFrom extract username from context
func UsernameFrom(ctx context.Context) (string, bool) {
	username, ok := ctx.Value(usernameKey).(string)
	return username, ok
}

// WithUserRole carries user role in context
func WithUserRole(parent context.Context, roles []string) context.Context {
	return context.WithValue(parent, permissionKey, roles)
}

// UserRoleFrom extract user role from context
func UserRoleFrom(ctx context.Context) ([]string, bool) {
	roles, ok := ctx.Value(permissionKey).([]string)
	return roles, ok
}
