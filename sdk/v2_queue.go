package sdk

type V2QueueStats struct {
	ByStatus   []V2QueueCount `json:"by_status"`
	ByProject  []V2QueueCount `json:"by_project"`
	ByHatchery []V2QueueCount `json:"by_hatchery"`
	ByRegion   []V2QueueCount `json:"by_region"`
}

type V2QueueCount struct {
	Value string `json:"value"`
	Count int64  `json:"count"`
}

// V2WorkflowRunJobQueuedStatuses lists the statuses that are not terminated.
var V2WorkflowRunJobQueuedStatuses = []string{
	string(V2WorkflowRunJobStatusBlocked),
	string(V2WorkflowRunJobStatusWaiting),
	string(V2WorkflowRunJobStatusScheduling),
	string(V2WorkflowRunJobStatusBuilding),
	string(V2WorkflowRunJobStatusRetrying),
}
