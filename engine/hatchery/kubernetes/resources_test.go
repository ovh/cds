package kubernetes

import (
	"context"
	"net/http"
	"testing"

	"github.com/stretchr/testify/require"
	"gopkg.in/h2non/gock.v1"
	apiv1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/ovh/cds/sdk/hatchery"
)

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
