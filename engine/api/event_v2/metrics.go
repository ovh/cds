package event_v2

import (
	"context"

	"github.com/rockbears/log"
	"go.opencensus.io/stats"
	"go.opencensus.io/stats/view"
	"go.opencensus.io/tag"

	"github.com/ovh/cds/engine/cache"
	"github.com/ovh/cds/sdk/telemetry"
)

const (
	tagConsumer  = "consumer"
	tagEventType = "event_type"
	tagResult    = "result"
)

// Nil until InitMetrics: telemetry.Record ignores a nil measure.
var (
	metricQueueSize        *stats.Int64Measure
	metricEventAge         *stats.Float64Measure
	metricConsumerDuration *stats.Float64Measure
	metricBuildStatuses    *stats.Int64Measure
)

func InitMetrics(ctx context.Context) error {
	metricQueueSize = stats.Int64("cds/events_v2/queue_size", "events waiting in the events_v2 queue", stats.UnitDimensionless)
	metricEventAge = stats.Float64("cds/events_v2/event_age_seconds", "time between an event being published and being taken from the queue", stats.UnitSeconds)
	metricConsumerDuration = stats.Float64("cds/events_v2/consumer_duration_seconds", "time a consumer took on an event", stats.UnitSeconds)
	metricBuildStatuses = stats.Int64("cds/events_v2/build_statuses", "build statuses sent to the VCS service", stats.UnitDimensionless)

	return telemetry.RegisterView(ctx,
		telemetry.NewViewLast("cds/events_v2/queue_size", metricQueueSize, nil),
		&view.View{
			Name:        "cds/events_v2/event_age_seconds",
			Description: "Time between an event being published and being taken from the queue",
			Measure:     metricEventAge,
			Aggregation: view.Distribution(0.1, 0.5, 1, 2, 5, 10, 30, 60, 300, 900, 3600, 10800),
		},
		&view.View{
			Name:        "cds/events_v2/consumer_duration_seconds",
			Description: "Time a consumer took on an event; the loop takes the next event once every consumer is done",
			Measure:     metricConsumerDuration,
			TagKeys:     []tag.Key{telemetry.MustNewKey(tagConsumer)},
			Aggregation: view.Distribution(0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60),
		},
		telemetry.NewViewCount("cds/events_v2/build_statuses", metricBuildStatuses,
			[]tag.Key{telemetry.MustNewKey(tagEventType), telemetry.MustNewKey(tagResult)}),
	)
}

// RecordQueueSize is sampled apart from the loop, which stops taking events, and recording, when a consumer holds it.
func RecordQueueSize(ctx context.Context, store cache.Store) {
	n, err := store.QueueLen(eventQueue)
	if err != nil {
		log.Error(ctx, "EventV2.RecordQueueSize: %v", err)
		return
	}
	telemetry.Record(ctx, metricQueueSize, int64(n))
}
