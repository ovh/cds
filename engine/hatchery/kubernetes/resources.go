package kubernetes

import (
	"context"
	"fmt"

	apiv1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/hatchery"
)

// containerResource is the limit of a container, or its request when it has no limit.
func containerResource(c apiv1.Container, name apiv1.ResourceName) *resource.Quantity {
	if q, ok := c.Resources.Limits[name]; ok {
		return &q
	}
	if q, ok := c.Resources.Requests[name]; ok {
		return &q
	}
	return nil
}

// The namespace quota is not read, so no maximum is reported.
func (h *HatcheryKubernetes) ResourceCapacity(ctx context.Context) (hatchery.ResourceCapacity, error) {
	var c hatchery.ResourceCapacity
	pods, err := h.kubeClient.PodList(ctx, h.Config.Namespace, metav1.ListOptions{
		LabelSelector: fmt.Sprintf("%s=%s,%s", LABEL_HATCHERY_NAME, h.Config.Name, LABEL_WORKER_NAME),
	})
	if err != nil {
		return c, sdk.WrapError(err, "unable to list pods on namespace %s", h.Config.Namespace)
	}
	var milliCPU int64
	for _, pod := range pods.Items {
		for _, container := range pod.Spec.Containers {
			if q := containerResource(container, apiv1.ResourceCPU); q != nil {
				milliCPU += q.MilliValue()
			}
			if q := containerResource(container, apiv1.ResourceMemory); q != nil {
				c.Memory += q.Value()
			}
		}
	}
	c.VCPU = (milliCPU + 999) / 1000
	return c, nil
}
