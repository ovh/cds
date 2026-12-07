package kubernetes

import (
	"context"
	"net/http"
	"testing"

	"github.com/rockbears/log"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"gopkg.in/h2non/gock.v1"
	apiv1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/cdsclient/mock_cdsclient"
	"github.com/ovh/cds/sdk/hatchery"
)

func oomPod(name, runJobID string, oomContainers ...string) apiv1.Pod {
	pod := apiv1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      name,
			Namespace: "cds-workers",
			Labels: map[string]string{
				LABEL_HATCHERY_NAME: "my-hatchery",
				LABEL_WORKER_NAME:   name,
			},
		},
	}
	if runJobID != "" {
		pod.Labels[hatchery.LabelServiceRunJobID] = runJobID
	}
	for _, c := range oomContainers {
		pod.Status.ContainerStatuses = append(pod.Status.ContainerStatuses, apiv1.ContainerStatus{
			Name:  c,
			State: apiv1.ContainerState{Terminated: &apiv1.ContainerStateTerminated{Reason: reasonOOMKilled}},
		})
	}
	return pod
}

func TestPodEndReason(t *testing.T) {
	runJobID := sdk.UUID()

	id, reason := podEndReason(oomPod("worker-1", runJobID, "worker-1"))
	require.Equal(t, runJobID, id)
	require.Equal(t, sdk.V2JobResourceEndReasonOOMKilled, reason)

	_, reason = podEndReason(oomPod("worker-1", runJobID, "service-0-pg"))
	require.Equal(t, sdk.V2JobResourceEndReasonServiceOOMKilled, reason)

	// The worker container wins over its services
	_, reason = podEndReason(oomPod("worker-1", runJobID, "service-0-pg", "worker-1"))
	require.Equal(t, sdk.V2JobResourceEndReasonOOMKilled, reason)

	pod := oomPod("worker-1", runJobID)
	pod.Status.ContainerStatuses = []apiv1.ContainerStatus{{
		Name:  "worker-1",
		State: apiv1.ContainerState{Terminated: &apiv1.ContainerStateTerminated{Reason: "Error"}},
	}}
	_, reason = podEndReason(pod)
	require.Empty(t, reason)

	// v1 jobs have no run job
	_, reason = podEndReason(oomPod("worker-1", "", "worker-1"))
	require.Empty(t, reason)
}

func TestContainerAllocation(t *testing.T) {
	c := apiv1.Container{Resources: apiv1.ResourceRequirements{
		Requests: apiv1.ResourceList{
			apiv1.ResourceCPU:    resource.MustParse("500m"),
			apiv1.ResourceMemory: *resource.NewScaledQuantity(1024, resource.Mega),
		},
		Limits: apiv1.ResourceList{
			apiv1.ResourceCPU:              resource.MustParse("2"),
			apiv1.ResourceMemory:           *resource.NewScaledQuantity(2048, resource.Mega),
			apiv1.ResourceEphemeralStorage: resource.MustParse("1Gi"),
		},
	}}
	require.Equal(t, sdk.V2JobResourceAllocation{VCPU: 2, Memory: 2048 * 1000 * 1000, Disk: 1 << 30}, containerAllocation(c))

	// Without a CPU limit, the request is reported
	delete(c.Resources.Limits, apiv1.ResourceCPU)
	require.Equal(t, 0.5, containerAllocation(c).VCPU)
}

func TestHatcheryKubernetes_ResourceCapacity(t *testing.T) {
	defer gock.Off()
	h := NewHatcheryKubernetesTest(t)

	container := func(cpu, memory string) apiv1.Container {
		return apiv1.Container{Resources: apiv1.ResourceRequirements{Limits: apiv1.ResourceList{
			apiv1.ResourceCPU:    resource.MustParse(cpu),
			apiv1.ResourceMemory: resource.MustParse(memory),
		}}}
	}
	pods := apiv1.PodList{Items: []apiv1.Pod{
		{ObjectMeta: metav1.ObjectMeta{Name: "worker-1"}, Spec: apiv1.PodSpec{Containers: []apiv1.Container{container("1", "1Gi"), container("250m", "512Mi")}}},
		{ObjectMeta: metav1.ObjectMeta{Name: "worker-2"}, Spec: apiv1.PodSpec{Containers: []apiv1.Container{container("500m", "1Gi")}}},
	}}
	gock.New("http://lolcat.kube").Get("/api/v1/namespaces/cds-workers/pods").Reply(http.StatusOK).JSON(pods)

	c, err := h.ResourceCapacity(context.TODO())
	require.NoError(t, err)
	require.Equal(t, hatchery.ResourceCapacity{VCPU: 2, Memory: 2560 << 20}, c)
	require.True(t, gock.IsDone())
}

func TestHatcheryKubernetes_KillAwolWorkersOOMKilled(t *testing.T) {
	defer gock.Off()
	log.Factory = log.NewTestingWrapper(t)
	h := NewHatcheryKubernetesTest(t)
	ctrl := gomock.NewController(t)
	client := mock_cdsclient.NewMockHatcheryServiceClient(ctrl)
	h.Clientv2 = client
	h.Common.Common.Region = "region-a"

	runJobID := sdk.UUID()
	pods := apiv1.PodList{Items: []apiv1.Pod{oomPod("worker-1", runJobID, "worker-1")}}
	gock.New("http://lolcat.kube").Get("/api/v1/namespaces/cds-workers/pods").Reply(http.StatusOK).JSON(pods)
	gock.New("http://lolcat.kube").Delete("/api/v1/namespaces/cds-workers/pods/worker-1").Reply(http.StatusOK).JSON(nil)
	gock.New("http://lolcat.api").Get("/worker").Reply(http.StatusOK).JSON([]sdk.Worker{})

	client.EXPECT().V2WorkerList(gomock.Any()).Return(nil, nil)
	client.EXPECT().V2HatcheryJobResources(gomock.Any(), "region-a", runJobID, sdk.V2JobResourceHatcheryReport{EndReason: sdk.V2JobResourceEndReasonOOMKilled}).Return(nil)

	require.NoError(t, h.killAwolWorkers(context.TODO()))
	require.True(t, gock.IsDone())
}
