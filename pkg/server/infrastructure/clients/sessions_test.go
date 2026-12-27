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

package clients

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
	"k8s.io/apiserver/pkg/authentication/user"
	"k8s.io/apiserver/pkg/endpoints/request"
	"k8s.io/client-go/rest"
)

func TestNamespaceOf(t *testing.T) {
	for path, want := range map[string]string{
		"/api/v1/namespaces/shop/configmaps":                            "shop",
		"/apis/core.oam.dev/v1beta1/namespaces/shop-dev/applications/x": "shop-dev",
		"/api/v1/namespaces/shop":                                       "",
		"/apis/core.oam.dev/v1alpha1/tenants/shop":                      "",
		"/api/v1/pods": "",
	} {
		require.Equal(t, want, namespaceOf(path), path)
	}
}

func TestAPersonsCallIntoTheirSessionsNamespaceCarriesItsToken(t *testing.T) {
	var auth, imp string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, imp = r.Header.Get("Authorization"), r.Header.Get("Impersonate-User")
	}))
	defer srv.Close()
	prev := SessionToken
	t.Cleanup(func() { SessionToken = prev })
	SessionToken = func(u, ns string) (string, bool) { return "tok-" + u, u == "ann" && ns == "shop-dev" }
	next := http.RoundTripper(roundTripFunc(func(r *http.Request) (*http.Response, error) {
		r.Header.Set("Impersonate-User", "ann")
		return http.DefaultTransport.RoundTrip(r)
	}))
	rt := withSessions(&rest.Config{Host: srv.URL})(next)
	call := func(u, path string) {
		ctx := context.Background()
		if u != "" {
			ctx = request.WithUser(ctx, &user.DefaultInfo{Name: u})
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+path, nil)
		res, err := rt.RoundTrip(req)
		require.NoError(t, err)
		res.Body.Close()
	}
	call("ann", "/apis/core.oam.dev/v1beta1/namespaces/shop-dev/applications")
	require.Equal(t, "Bearer tok-ann", auth)
	require.Empty(t, imp, "a session call is the role's, not an impersonation")
	call("ann", "/apis/core.oam.dev/v1beta1/namespaces/shop-prod/applications")
	require.Equal(t, "ann", imp, "outside the session, as before")
	call("", "/apis/core.oam.dev/v1beta1/namespaces/shop-dev/applications")
	require.Empty(t, auth)
}

// A role over the hub is for clusters and what runs on them; everything else stays the person's own.
func TestASessionOverTheHubIsForClusters(t *testing.T) {
	prev, prevHub := SessionToken, HubSessionToken
	t.Cleanup(func() { SessionToken, HubSessionToken = prev, prevHub })
	SessionToken = func(_, ns string) (string, bool) { return "project", ns == "shop" }
	HubSessionToken = func(u string) (string, bool) { return "hub", u == "sam" }
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { auth = r.Header.Get("Authorization") }))
	defer srv.Close()
	rt := withSessions(&rest.Config{Host: srv.URL})(http.DefaultTransport)
	for path, want := range map[string]string{
		"/apis/cluster.core.oam.dev/v1alpha1/clustergateways/eu/proxy/api/v1/namespaces/kube-system/pods": "Bearer hub",
		"/apis/cluster.core.oam.dev/v1alpha1/clustergateways/eu":                                          "",
		"/apis/core.oam.dev/v2alpha1/namespaces/vela-system/operations":                                   "Bearer hub",
		"/apis/core.oam.dev/v2alpha1/namespaces/vela-system/operations/restart/status":                    "Bearer hub",
		"/apis/core.oam.dev/v2alpha1/operations":                                                          "Bearer hub",
		"/apis/core.oam.dev/v1beta1/namespaces/vela-system/spokeclusters/eu":                              "Bearer hub",
		"/apis/core.oam.dev/v2alpha1/namespaces/shop/operations":                                          "Bearer project",
		"/apis/core.oam.dev/v1beta1/namespaces/vela-system/applications":                                  "",
		"/api/v1/namespaces/vela-system/configmaps":                                                       "",
		"/apis/core.oam.dev/v1alpha1/tenants":                                                             "",
	} {
		auth = ""
		req, _ := http.NewRequestWithContext(request.WithUser(context.Background(), &user.DefaultInfo{Name: "sam"}), http.MethodGet, srv.URL+path, nil)
		res, err := rt.RoundTrip(req)
		require.NoError(t, err)
		res.Body.Close()
		require.Equal(t, want, auth, path)
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
