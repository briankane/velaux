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
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"regexp"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/klog/v2"
	"sigs.k8s.io/controller-runtime/pkg/client"

	pkgmulticluster "github.com/kubevela/pkg/multicluster"
	wfTypes "github.com/kubevela/workflow/pkg/types"
	"github.com/oam-dev/kubevela/apis/core.oam.dev/v2alpha1"
	velatypes "github.com/oam-dev/kubevela/apis/types"

	apisv1 "github.com/kubevela/velaux/pkg/server/interfaces/api/dto/v1"
	"github.com/kubevela/velaux/pkg/server/utils"
	"github.com/kubevela/velaux/pkg/server/utils/bcode"
)

const (
	// operationLogLines is how many of the latest lines of a container are shown.
	operationLogLines = 1000
	// operationLogBytes is how much of a container's log is read.
	operationLogBytes = 1 << 20
	// controllerLogBytes is the same for KubeVela's own, of which a step's lines are a small part.
	controllerLogBytes  = 64 << 20
	operationLogTimeout = 10 * time.Second
	// operationLogPods is how many pods of a step are read.
	operationLogPods = 20
)

// GetOperationStepLogs is what a step logged: its pods' logs, read as the person, or its lines in KubeVela's own log.
func (o *operationServiceImpl) GetOperationStepLogs(ctx context.Context, appName, envName, name, cluster, step string) (*apisv1.OperationStepLogs, error) {
	ctx, base, err := o.find(ctx, appName, envName, name)
	if err != nil {
		return nil, err
	}
	for i := range base.Status.Workflows {
		w := &base.Status.Workflows[i]
		if w.Cluster != cluster {
			continue
		}
		where := logsOf(o.workflowContext(ctx, &base.Operation, w.ContextBackend))[step]
		id, since := stepRun(w, step)
		if where == nil || id == "" {
			break
		}
		ctx, cancel := context.WithTimeout(ctx, operationLogTimeout)
		defer cancel()
		return o.readStepLogs(ctx, where, id, since)
	}
	return nil, bcode.ErrOperationStepNoLogs
}

// logsOf are where the logs of each step are, as the workflow keeps it, for the steps with any.
func logsOf(kept map[string]string) map[string]*wfTypes.LogConfig {
	out := map[string]*wfTypes.LogConfig{}
	if raw := kept[wfTypes.ContextKeyLogConfig]; raw != "" {
		if err := json.Unmarshal([]byte(raw), &out); err != nil {
			klog.Warningf("failed to read where an operation's logs are: %s", err.Error())
			return nil
		}
	}
	return out
}

// stepRun is the ID of the latest run of a step, or of a step of a group or a pass of a loop, and when it began.
func stepRun(w *v2alpha1.OperationWorkflowStatus, name string) (string, metav1.Time) {
	for _, s := range w.Steps {
		if s.Name == name {
			return s.ID, s.FirstExecuteTime
		}
		for _, sub := range s.SubStepsStatus {
			if sub.Name == name {
				return sub.ID, sub.FirstExecuteTime
			}
		}
	}
	return "", metav1.Time{}
}

func (o *operationServiceImpl) readStepLogs(ctx context.Context, where *wfTypes.LogConfig, id string, since metav1.Time) (*apisv1.OperationStepLogs, error) {
	out := &apisv1.OperationStepLogs{Containers: []apisv1.OperationContainerLogs{}}
	if where.Data {
		// Nobody but the hub's admins may read KubeVela's own log, of which only this step's lines are passed on.
		lines, err := o.controllerLines(utils.AsVelaUXAdmin(ctx), id, since)
		out.Containers = append(out.Containers, containerLogs(apisv1.OperationContainerLogs{}, lines, err))
		return out, nil
	}
	if where.Source == nil {
		return out, nil
	}
	// The template says what the URL is, so it is for the person's browser to open and not for VelaUX's server.
	out.URL = where.Source.URL
	for _, r := range where.Source.Resources {
		in := pkgmulticluster.WithCluster(ctx, r.Cluster)
		pods, err := o.podsAt(in, r)
		if err != nil {
			out.Containers = append(out.Containers, containerLogs(apisv1.OperationContainerLogs{Cluster: r.Cluster, Pod: r.Name}, nil, err))
			continue
		}
		for _, pod := range pods {
			for _, c := range pod.Spec.Containers {
				tail, limit := int64(operationLogLines), int64(operationLogBytes)
				lines, err := o.podLines(in, pod.Namespace, pod.Name, &corev1.PodLogOptions{Container: c.Name, TailLines: &tail, LimitBytes: &limit}, nil)
				out.Containers = append(out.Containers, containerLogs(apisv1.OperationContainerLogs{Cluster: r.Cluster, Pod: pod.Name, Container: c.Name}, lines, err))
			}
		}
	}
	return out, nil
}

func containerLogs(c apisv1.OperationContainerLogs, lines []string, err error) apisv1.OperationContainerLogs {
	c.Lines = append([]string{}, lines...)
	if err != nil {
		c.Unread = err.Error()
	}
	return c
}

// podsAt are the pods r names, the latest first and no more than operationLogPods.
func (o *operationServiceImpl) podsAt(ctx context.Context, r wfTypes.Resource) ([]corev1.Pod, error) {
	if len(r.LabelSelector) == 0 {
		if r.Namespace == "" {
			r.Namespace = metav1.NamespaceDefault
		}
		pod := corev1.Pod{}
		if err := o.KubeClient.Get(ctx, client.ObjectKey{Namespace: r.Namespace, Name: r.Name}, &pod); err != nil {
			return nil, err
		}
		return []corev1.Pod{pod}, nil
	}
	pods := &corev1.PodList{}
	if err := o.KubeClient.List(ctx, pods, client.InNamespace(r.Namespace), client.MatchingLabels(r.LabelSelector)); err != nil {
		return nil, err
	}
	sort.SliceStable(pods.Items, func(i, j int) bool {
		return pods.Items[j].CreationTimestamp.Before(&pods.Items[i].CreationTimestamp)
	})
	return pods.Items[:min(len(pods.Items), operationLogPods)], nil
}

// podLines are the last lines of a container that keep has, or all of them without keep.
func (o *operationServiceImpl) podLines(ctx context.Context, namespace, name string, opts *corev1.PodLogOptions, keep func(string) (string, bool)) ([]string, error) {
	config := rest.CopyConfig(o.KubeConfig)
	config.Wrap(pkgmulticluster.NewTransportWrapper())
	clientSet, err := kubernetes.NewForConfig(config)
	if err != nil {
		return nil, err
	}
	stream, err := clientSet.CoreV1().Pods(namespace).GetLogs(name, opts).Stream(utils.ContextWithUserInfo(ctx))
	if err != nil {
		return nil, err
	}
	defer func() { _ = stream.Close() }()
	return lastLines(stream, keep)
}

// lastLines are the last operationLogLines lines of r that keep has.
func lastLines(r io.Reader, keep func(string) (string, bool)) ([]string, error) {
	var lines []string
	in := bufio.NewReader(r)
	for {
		raw, err := in.ReadBytes('\n')
		if raw = bytes.TrimRight(raw, "\r\n"); len(raw) > 0 || err == nil {
			line, wanted := string(raw), true
			if keep != nil {
				line, wanted = keep(line)
			}
			if wanted {
				if lines = append(lines, line); len(lines) > 2*operationLogLines {
					lines = append([]string{}, lines[len(lines)-operationLogLines:]...)
				}
			}
		}
		if err != nil {
			if err == io.EOF {
				err = nil
			}
			return lines[max(0, len(lines)-operationLogLines):], err
		}
	}
}

// quoted is the message of a line of KubeVela's log, the first thing it quotes.
var quoted = regexp.MustCompile(`"(?:[^"\\]|\\.)*"`)

// controllerLines are what the run of a step with the given ID logged in KubeVela's own log.
func (o *operationServiceImpl) controllerLines(ctx context.Context, id string, since metav1.Time) ([]string, error) {
	pods, err := o.podsAt(ctx, wfTypes.Resource{Namespace: velatypes.DefaultKubeVelaNS, LabelSelector: map[string]string{"app.kubernetes.io/name": "vela-core"}})
	if err != nil {
		return nil, err
	}
	run, limit := `stepSessionID="`+id+`"`, int64(controllerLogBytes)
	var lines []string
	for _, pod := range pods {
		opts := &corev1.PodLogOptions{LimitBytes: &limit}
		if !since.IsZero() {
			opts.SinceTime = &since
		}
		if len(pod.Spec.Containers) > 0 {
			opts.Container = pod.Spec.Containers[0].Name
		}
		found, err := o.podLines(ctx, pod.Namespace, pod.Name, opts, func(line string) (string, bool) {
			if !strings.Contains(line, run) {
				return "", false
			}
			var message string
			if json.Unmarshal([]byte(quoted.FindString(line)), &message) != nil {
				return line, true
			}
			return message, true
		})
		if err != nil {
			return nil, err
		}
		lines = append(lines, found...)
	}
	return lines, nil
}
