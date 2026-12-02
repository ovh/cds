package hatchery

import (
	"context"
	"time"

	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/sdk"
)

const (
	capacityKeyPrefix = "hatchery:capacity"
	capacityTTL       = 2 * time.Minute
)

type Capacity struct {
	HatcheryID string               `json:"hatchery_id"`
	Capacity   sdk.HatcheryCapacity `json:"capacity"`
	Updated    time.Time            `json:"updated"`
}

func StoreCapacity(store cache.Store, hatcheryID string, c sdk.HatcheryCapacity) error {
	return sdk.WithStack(store.SetWithDuration(cache.Key(capacityKeyPrefix, hatcheryID), Capacity{
		HatcheryID: hatcheryID,
		Capacity:   c,
		Updated:    time.Now(),
	}, capacityTTL))
}

// LoadCapacities reads each key directly: a pattern lookup would scan the whole store.
func LoadCapacities(ctx context.Context, store cache.Store, hatcheryIDs []string) (map[string]Capacity, error) {
	res := make(map[string]Capacity, len(hatcheryIDs))
	for _, id := range hatcheryIDs {
		var c Capacity
		found, err := store.Get(cache.Key(capacityKeyPrefix, id), &c)
		if err != nil {
			return nil, sdk.WithStack(err)
		}
		if found {
			res[c.HatcheryID] = c
		}
	}
	return res, nil
}
