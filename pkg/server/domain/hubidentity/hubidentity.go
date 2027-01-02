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

// Package hubidentity says what the hub's API server calls a person signed in to VelaUX, so that VelaUX acts as the
// same user their kubeconfig does (KEP-2.37, VelaUX acts under the name the hub knows).
package hubidentity

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/kubevela/velaux/pkg/server/domain/model"
)

// Connector is how the API server names the people of one sign-in connector, as its own --oidc flags say it.
type Connector struct {
	// UsernameClaim is email, preferred_username or sub, the user's ID at the connector.
	UsernameClaim  string `json:"usernameClaim"`
	UsernamePrefix string `json:"usernamePrefix,omitempty"`
	GroupsPrefix   string `json:"groupsPrefix,omitempty"`
}

// Claims are what a sign-in's token says of the person.
type Claims struct {
	Email             string
	EmailVerified     bool
	PreferredUsername string
	// UserID is the user's ID at the connector.
	UserID string
}

// ErrReserved is a sign-in that would give a name Kubernetes or KubeVela keeps for its own.
var ErrReserved = errors.New("the name is one the hub keeps for its own")

// reserved starts the names and groups no sign-in may give, or an identity provider could name somebody the hub itself.
var reserved = []string{"system:", "kubevela:", "vela:"}

// Connectors are the connectors whose people the API server knows, by ID; set once, at start.
var Connectors map[string]Connector

// RecordOnly keeps the names at sign-in and acts under none of them, so that grants can be moved to them first.
var RecordOnly bool

// Active reports whether VelaUX acts under the hub's names.
func Active() bool { return len(Connectors) > 0 && !RecordOnly }

// Settings is the --hub-identity flag: {"recordOnly": false, "connectors": {"<id>": {"usernameClaim": "email", ...}}}.
type Settings struct {
	RecordOnly bool                 `json:"recordOnly,omitempty"`
	Connectors map[string]Connector `json:"connectors"`
}

// Parse reads the --hub-identity flag.
func Parse(raw string) (Settings, error) {
	var in Settings
	if strings.TrimSpace(raw) == "" {
		return in, nil
	}
	d := json.NewDecoder(strings.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(&in); err != nil {
		return in, err
	}
	for id, c := range in.Connectors {
		switch c.UsernameClaim {
		case "email", "preferred_username", "sub":
		default:
			return in, fmt.Errorf("connector %s: usernameClaim is email, preferred_username or sub, not %q", id, c.UsernameClaim)
		}
		if id == "local" {
			return in, errors.New("connector local is Dex's own passwords, which the API server does not know")
		}
	}
	return in, nil
}

// Name is what the API server calls whoever signed in through connector, or "" where it knows nobody of theirs: the
// connector is not listed, or the token does not say.
func Name(connector string, claims Claims) (string, error) {
	c, ok := Connectors[connector]
	if !ok {
		return "", nil
	}
	claim := ""
	switch c.UsernameClaim {
	case "email":
		if claims.EmailVerified {
			claim = claims.Email
		}
	case "preferred_username":
		claim = claims.PreferredUsername
	case "sub":
		claim = claims.UserID
	}
	if claim == "" {
		return "", nil
	}
	name := c.UsernamePrefix + claim
	if keptByHub(name) {
		return "", fmt.Errorf("%s: %w", name, ErrReserved)
	}
	return name, nil
}

// Of is the username and groups the hub knows u by, for a session signed in through connector. A session signed in
// another way, "" for a password, is VelaUX's own user: it proves nothing to the identity provider the API server trusts.
// Neither is ever given a group Kubernetes or KubeVela keeps for its own, whoever says u is in it.
func Of(u *model.User, connector string) (string, []string) {
	name, prefix := u.Name, ""
	if c, listed := Connectors[connector]; listed && !RecordOnly && u.HubName != "" && u.HubNameVia == connector {
		name, prefix = u.HubName, c.GroupsPrefix
	}
	groups := make([]string, 0, len(u.Groups))
	for _, g := range u.Groups {
		if g = prefix + g; !keptByHub(g) {
			groups = append(groups, g)
		}
	}
	return name, groups
}

func keptByHub(name string) bool {
	return slices.ContainsFunc(reserved, func(r string) bool { return strings.HasPrefix(name, r) })
}
