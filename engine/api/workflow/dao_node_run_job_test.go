package workflow

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/ovh/cds/engine/api/database/gorpmapping"
	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/engine/test"
	"github.com/ovh/cds/sdk"
)

type bookingStore struct {
	cache.Store
	batches [][]string
}

func (s *bookingStore) MGet(ctx context.Context, keys ...string) ([]json.RawMessage, error) {
	s.batches = append(s.batches, keys)
	return s.Store.MGet(ctx, keys...)
}

func TestLoadNodeJobRunQueueBookings(t *testing.T) {
	ctx := context.Background()
	db, _, store, cancel := test.SetupPGToCancel(t, gorpmapping.Mapper, sdk.TypeAPI)
	defer cancel()
	bookings := &bookingStore{Store: store}

	empty := gorpmapping.NewQuery("SELECT 1 AS id WHERE false")
	jobs, err := loadNodeJobRunQueue(ctx, db, bookings, empty, nil, false)
	require.NoError(t, err)
	require.Empty(t, jobs)
	require.Empty(t, bookings.batches)

	// Use negative IDs to avoid collisions with real jobs in the test database.
	q := gorpmapping.NewQuery("SELECT id FROM (VALUES (-4), (-3), (-2), (-1)) AS jobs(id) ORDER BY id")
	for id := int64(-4); id <= -1; id++ {
		key := keyBookJob(id)
		require.NoError(t, store.Delete(key))
		defer store.Delete(key)
	}
	h := sdk.Service{CanonicalService: sdk.CanonicalService{ID: 42, Name: "hatchery"}}
	require.NoError(t, store.Set(keyBookJob(-4), h))
	// An invalid booking must not hide this job or shift the following bookings.
	require.NoError(t, store.Set(keyBookJob(-2), map[string]interface{}{"id": 9, "name": false}))
	require.NoError(t, store.Set(keyBookJob(-1), h))

	jobs, err = loadNodeJobRunQueue(ctx, db, bookings, q, nil, false)
	require.NoError(t, err)
	require.Equal(t, [][]string{{"book:job:-4", "book:job:-3", "book:job:-2", "book:job:-1"}}, bookings.batches)
	require.Len(t, jobs, 4)
	require.Equal(t, sdk.BookedBy{ID: h.ID, Name: h.Name}, jobs[0].BookedBy)
	require.Zero(t, jobs[1].BookedBy)
	require.Zero(t, jobs[2].BookedBy)
	require.Equal(t, jobs[0].BookedBy, jobs[3].BookedBy)

	jobs, err = loadNodeJobRunQueue(ctx, db, bookings, q, nil, true)
	require.NoError(t, err)
	require.Len(t, bookings.batches, 2)
	require.Len(t, jobs, 2)
	require.Equal(t, int64(-3), jobs[0].ID)
	require.Equal(t, int64(-2), jobs[1].ID)

	// Cache errors must not prevent the queue from being returned.
	jobs, err = loadNodeJobRunQueue(ctx, db, &cache.RedisStore{}, q, nil, true)
	require.NoError(t, err)
	require.Len(t, jobs, 4)
}
