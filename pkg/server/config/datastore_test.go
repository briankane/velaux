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

package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestTheDatastoreURLComesFromTheEnvironmentWhenNoFlagGivesIt(t *testing.T) {
	env := map[string]string{DatastoreURLEnv: "mongodb://velaux:s3cret@db:27017"}
	c := NewConfig()
	c.ReadEnv(func(k string) string { return env[k] })
	assert.Equal(t, "mongodb://velaux:s3cret@db:27017", c.Datastore.URL, "a Secret fed in by secretKeyRef stays off the command line")
}

func TestTheDatastoreURLFlagWinsOverTheEnvironment(t *testing.T) {
	env := map[string]string{DatastoreURLEnv: "mongodb://from-env"}
	c := NewConfig()
	c.Datastore.URL = "mongodb://from-flag"
	c.ReadEnv(func(k string) string { return env[k] })
	assert.Equal(t, "mongodb://from-flag", c.Datastore.URL)
}

func TestNoEnvironmentLeavesTheDatastoreURLUnset(t *testing.T) {
	c := NewConfig()
	c.ReadEnv(func(string) string { return "" })
	assert.Empty(t, c.Datastore.URL)
}
