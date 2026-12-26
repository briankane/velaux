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

	accessv1alpha1 "github.com/oam-dev/kubevela/apis/access.oam.dev/v1alpha1"
)

func TestASessionsTokenIsKeptUntilItEnds(t *testing.T) {
	s := &Sessions{}
	s.keep("ann", Session{Namespace: "shop-dev", Role: "developer", Name: "developer-x", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(time.Minute), token: "t1"})
	s.keep("ann", Session{Namespace: "shop-prod", Role: "developer", Name: "developer-y", Phase: accessv1alpha1.SessionOpen, ExpiresAt: time.Now().Add(-time.Second), token: "t2"})
	s.keep("cat", Session{Namespace: "shop-dev", Role: "developer", Name: "developer-z", Phase: accessv1alpha1.SessionPending})

	tok, ok := s.Token("ann", "shop-dev")
	require.True(t, ok)
	require.Equal(t, "t1", tok)
	_, ok = s.Token("ann", "shop-prod")
	require.False(t, ok, "an expired session's token is never used")
	_, ok = s.Token("bob", "shop-dev")
	require.False(t, ok, "a session is its own person's")
	_, ok = s.Token("cat", "shop-dev")
	require.False(t, ok, "a session waiting for approval has no token yet")
	_, ok = s.session("cat", "shop-dev")
	require.True(t, ok, "but is kept until it is answered")
}

func TestForgetDropsOnlyThatPersonsAnswers(t *testing.T) {
	a := &Asker{cache: map[string]answer{"ann|g|shop": {role: "admin"}, "anna|g|shop": {role: "viewer"}}}
	a.Forget("ann")
	require.Equal(t, map[string]answer{"anna|g|shop": {role: "viewer"}}, a.cache)
}
