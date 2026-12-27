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
	"net/http"
	"slices"
	"strings"
	"sync"

	"k8s.io/apiserver/pkg/endpoints/request"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
)

// SessionToken is the person's open KEP-2.37 session token in a namespace, set where VelaUX keeps sessions.
var SessionToken func(user, namespace string) (string, bool)

// HubSessionToken is the person's open session token over the whole hub, for clusters and the operations on them.
var HubSessionToken func(user string) (string, bool)

// sessionRoundTripper sends a person's request into a namespace they hold a session in, or to a cluster or what clusters
// are run by while they hold one over the hub, with the session's token,
// on a connection that carries no client certificate, so the API server sees the role and not VelaUX. Every other
// request goes on as before.
type sessionRoundTripper struct {
	next   http.RoundTripper
	base   *rest.Config
	once   sync.Once
	direct http.RoundTripper
	err    error
}

func withSessions(base *rest.Config) func(http.RoundTripper) http.RoundTripper {
	return func(next http.RoundTripper) http.RoundTripper {
		return &sessionRoundTripper{next: next, base: base}
	}
}

func (rt *sessionRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	u, ok := request.UserFrom(req.Context())
	if !ok || u == nil {
		return rt.next.RoundTrip(req)
	}
	token, ok := "", false
	if ns := namespaceOf(req.URL.Path); ns != "" && SessionToken != nil {
		token, ok = SessionToken(u.GetName(), ns)
	}
	if !ok && HubSessionToken != nil && ofClusters(req.URL.Path) {
		token, ok = HubSessionToken(u.GetName())
	}
	if !ok {
		return rt.next.RoundTrip(req)
	}
	rt.once.Do(func() {
		cfg := &rest.Config{Host: rt.base.Host, TLSClientConfig: rest.TLSClientConfig{Insecure: rt.base.Insecure,
			ServerName: rt.base.ServerName, CAFile: rt.base.CAFile, CAData: rt.base.CAData}}
		rt.direct, rt.err = rest.TransportFor(cfg)
	})
	if rt.err != nil {
		klog.Errorf("cannot make the session transport: %v", rt.err)
		return rt.next.RoundTrip(req)
	}
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+token)
	return rt.direct.RoundTrip(req)
}

// namespaceOf is the namespace a request reads or writes objects in: /api/v1/namespaces/<ns>/<resource>... or
// /apis/<group>/<version>/namespaces/<ns>/<resource>.... The Namespace object itself is not in one.
func namespaceOf(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	for i := 0; i+2 < len(parts); i++ {
		if parts[i] == "namespaces" && (i == 2 && parts[0] == "api" || i == 3 && parts[0] == "apis") {
			return parts[i+1]
		}
	}
	return ""
}

// clusterResources are what clusters are made of and run by, which the roles over the hub are for.
var clusterResources = []string{"operations", "operationtemplates", "spokeclusters", "clusterplanes", "clusterplanerevisions", "clusterblueprints",
	"clusterblueprintrevisions", "clusterpools", "clusterrollouts", "clusterrolloutstrategies", "sharedinfrastructures"}

// ofClusters reports whether a request goes to a joined cluster, or is about clusterResources on the hub.
func ofClusters(path string) bool {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) < 4 || parts[0] != "apis" {
		return false
	}
	switch parts[1] {
	case "cluster.core.oam.dev":
		return parts[3] == "clustergateways" && len(parts) > 5 && parts[5] == "proxy"
	case "core.oam.dev":
		resource := parts[3]
		if resource == "namespaces" && len(parts) > 5 {
			resource = parts[5]
		}
		return slices.Contains(clusterResources, resource)
	}
	return false
}
