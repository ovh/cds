package sdk

import (
	"time"
)

const (
	HatcheryLimitWorkers  = "workers"
	HatcheryLimitVCPU     = "vcpu"
	HatcheryLimitMemory   = "memory"
	HatcheryLimitProvider = "provider"
)

// HatcheryCapacity: a zero maximum means no such limit; LimitReached covers the time since the previous report.
type HatcheryCapacity struct {
	Region       string   `json:"region"`
	ModelType    string   `json:"model_type"`
	Workers      int64    `json:"workers"`
	MaxWorkers   int64    `json:"max_workers"`
	VCPU         int64    `json:"vcpu"`
	MaxVCPU      int64    `json:"max_vcpu"`
	Memory       int64    `json:"memory"`
	MaxMemory    int64    `json:"max_memory"`
	LimitReached []string `json:"limit_reached,omitempty"`
}

type HatcheryCapacityView struct {
	HatcheryID   string            `json:"hatchery_id"`
	HatcheryName string            `json:"hatchery_name"`
	Capacity     *HatcheryCapacity `json:"capacity,omitempty"`
	Updated      *time.Time        `json:"updated,omitempty"`
}
