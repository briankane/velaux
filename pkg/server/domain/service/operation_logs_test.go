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
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"

	workflowv1alpha1 "github.com/kubevela/workflow/api/v1alpha1"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	"github.com/oam-dev/kubevela/pkg/auth"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

func TestOperationStepLogs(t *testing.T) {
	ran := func(name string) workflowv1alpha1.StepStatus {
		return workflowv1alpha1.StepStatus{Name: name, ID: name + "-id"}
	}
	op := anOperation("shop", "op", nil, v2alpha1.OperationPhaseRunning)
	op.Status.Workflows = []v2alpha1.OperationWorkflowStatus{{
		Cluster: "local", ContextBackend: &corev1.ObjectReference{Name: "kept"},
		Steps: []v2alpha1.OperationWorkflowStepStatus{
			{WorkflowStepStatus: workflowv1alpha1.WorkflowStepStatus{StepStatus: ran("copy"), SubStepsStatus: []workflowv1alpha1.StepStatus{ran("copy-0")}}},
			{WorkflowStepStatus: workflowv1alpha1.WorkflowStepStatus{StepStatus: ran("tell")}},
			{WorkflowStepStatus: workflowv1alpha1.WorkflowStepStatus{StepStatus: ran("away")}},
			{WorkflowStepStatus: workflowv1alpha1.WorkflowStepStatus{StepStatus: ran("secret")}},
			{WorkflowStepStatus: workflowv1alpha1.WorkflowStepStatus{StepStatus: ran("quiet")}},
		},
	}, {Cluster: "eu"}}
	kept := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "kept"}, Data: map[string]string{"logConfig": `{
		"copy-0": {"source": {"resources": [{"namespace": "shop", "labelSelector": {"job": "copy"}}, {"name": "gone", "namespace": "shop"}, {"name": "far", "namespace": "shop", "cluster": "eu"}]}},
		"tell": {"data": true},
		"away": {"source": {"url": "https://logs.example.com/away"}},
		"secret": {"source": {"resources": [{"name": "vela-core-0", "namespace": "vela-system"}]}},
		"unborn": {"data": true}}`}}
	pod := func(ns, name string, labels map[string]string, containers ...string) *corev1.Pod {
		p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Namespace: ns, Name: name, Labels: labels}}
		for _, c := range containers {
			p.Spec.Containers = append(p.Spec.Containers, corev1.Container{Name: c})
		}
		return p
	}
	var asked []string
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		who := r.Header.Get("Impersonate-User")
		asked = append(asked, who+" "+r.URL.Path)
		if strings.Contains(r.URL.Path, "/vela-system/") {
			if who != "kubevela:ux:server" {
				w.WriteHeader(http.StatusForbidden)
				_, _ = fmt.Fprint(w, `{"kind":"Status","apiVersion":"v1","status":"Failure","code":403,"reason":"Forbidden","message":"niamh may not read it"}`)
				return
			}
			_, _ = fmt.Fprint(w, `I1227 log.go:1] "told \"ops\"" stepName="tell" stepSessionID="tell-id"`+"\n"+`I1227 log.go:1] "another's" stepSessionID="other-id"`+"\n")
			return
		}
		_, _ = fmt.Fprintf(w, "from %s\n\nof %s", r.URL.Path[strings.Index(r.URL.Path, "/namespaces/"):], r.URL.Query().Get("container"))
	}))
	t.Cleanup(api.Close)
	h := operationsHub(t, personMay{}, []string{"shop"}, op, kept,
		pod("shop", "copy-a", map[string]string{"job": "copy"}, "main", "side"), pod("other", "copy-b", map[string]string{"job": "copy"}, "main"),
		pod("shop", "far", nil, "main"), pod("vela-system", "vela-core-0", map[string]string{"app.kubernetes.io/name": "vela-core"}, "kubevela"))
	h.svc.KubeConfig = &rest.Config{Host: api.URL}
	h.svc.KubeConfig.Wrap(auth.NewImpersonatingRoundTripper)
	read := func(cluster, step string) (*apisv1.OperationStepLogs, error) {
		asked = nil
		return h.svc.GetOperationStepLogs(signedInAs("niamh", "shop"), "", "prod", "op", cluster, step)
	}

	detail, err := h.svc.DetailOperation(signedInAs("niamh", "shop"), "", "prod", "op")
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{"local": {"away", "copy-0", "secret", "tell", "unborn"}}, detail.Logged)

	t.Run("its pods, wherever they are, as the person", func(t *testing.T) {
		got, err := read("local", "copy-0")
		require.NoError(t, err)
		require.Len(t, got.Containers, 4)
		assert.Equal(t, apisv1.OperationContainerLogs{Pod: "copy-a", Container: "main", Lines: []string{"from /namespaces/shop/pods/copy-a/log", "", "of main"}}, got.Containers[0])
		assert.Equal(t, "side", got.Containers[1].Container)
		assert.Equal(t, "gone", got.Containers[2].Pod)
		assert.Contains(t, got.Containers[2].Unread, "not found")
		assert.Empty(t, got.Containers[2].Lines)
		assert.Equal(t, "eu", got.Containers[3].Cluster)
		require.Len(t, asked, 3)
		assert.Contains(t, asked[2], "/clustergateways/eu/proxy/")
		for _, a := range asked {
			assert.Contains(t, a, "niamh ")
		}
	})
	t.Run("only its own lines of KubeVela's log", func(t *testing.T) {
		got, err := read("local", "tell")
		require.NoError(t, err)
		assert.Equal(t, []apisv1.OperationContainerLogs{{Lines: []string{`told "ops"`}}}, got.Containers)
	})
	t.Run("a URL is given and not read", func(t *testing.T) {
		got, err := read("local", "away")
		require.NoError(t, err)
		assert.Equal(t, &apisv1.OperationStepLogs{URL: "https://logs.example.com/away", Containers: []apisv1.OperationContainerLogs{}}, got)
		assert.Empty(t, asked)
	})
	t.Run("a pod that the template names and the person may not read", func(t *testing.T) {
		got, err := read("local", "secret")
		require.NoError(t, err)
		require.Len(t, got.Containers, 1)
		assert.Empty(t, got.Containers[0].Lines)
		assert.Contains(t, got.Containers[0].Unread, "niamh may not read it")
	})
	for _, at := range [][2]string{{"local", "quiet"}, {"local", "copy"}, {"local", "unborn"}, {"eu", "tell"}, {"mars", "tell"}} {
		_, err := read(at[0], at[1])
		assert.ErrorIs(t, err, bcode.ErrOperationStepNoLogs, at)
	}
	_, err = h.svc.GetOperationStepLogs(signedInAs("niamh", "tills"), "", "blue", "op", "local", "tell")
	assert.ErrorIs(t, err, bcode.ErrOperationNotExist)
}

func TestOnlyTheLastLinesOfALogAreKept(t *testing.T) {
	raw := strings.Builder{}
	for i := range 2*operationLogLines + 5 {
		_, _ = fmt.Fprintf(&raw, "line %d\n", i)
	}
	got, err := lastLines(strings.NewReader(raw.String()), nil)
	require.NoError(t, err)
	require.Len(t, got, operationLogLines)
	assert.Equal(t, []string{fmt.Sprintf("line %d", operationLogLines+5), fmt.Sprintf("line %d", 2*operationLogLines+4)}, []string{got[0], got[operationLogLines-1]})
}
