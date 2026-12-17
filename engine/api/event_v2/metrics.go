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

	// The consumer tag of the queue events are published to, before being dispatched.
	consumerDispatch = "dispatch"
)

// Nil until InitMetrics: telemetry.Record ignores a nil measure.
var (
	metricQueueSize        *stats.Int64Measure
	metricEventAge         *stats.Float64Measure
	metricConsumerDuration *stats.Float64Measure
	metricBuildStatuses    *stats.Int64Measure
	metricDropped          *stats.Int64Measure
)

func InitMetrics(ctx context.Context) error {
	metricQueueSize = stats.Int64("cds/events_v2/queue_size", "events waiting in an events_v2 queue", stats.UnitDimensionless)
	metricEventAge = stats.Float64("cds/events_v2/event_age_seconds", "time between an event being published and being taken by a consumer", stats.UnitSeconds)
	metricConsumerDuration = stats.Float64("cds/events_v2/consumer_duration_seconds", "time a consumer took on an event", stats.UnitSeconds)
	metricBuildStatuses = stats.Int64("cds/events_v2/build_statuses", "build statuses sent to the VCS service", stats.UnitDimensionless)
	metricDropped = stats.Int64("cds/events_v2/dropped", "events not handed to a consumer whose queue is full", stats.UnitDimensionless)

	consumer := []tag.Key{telemetry.MustNewKey(tagConsumer)}
	return telemetry.RegisterView(ctx,
		telemetry.NewViewLast("cds/events_v2/queue_size", metricQueueSize, consumer),
		&view.View{
			Name:        "cds/events_v2/event_age_seconds",
			Description: "Time between an event being published and being taken by a consumer",
			Measure:     metricEventAge,
			TagKeys:     consumer,
			Aggregation: view.Distribution(0.1, 0.5, 1, 2, 5, 10, 30, 60, 300, 900, 3600, 10800),
		},
		&view.View{
			Name:        "cds/events_v2/consumer_duration_seconds",
			Description: "Time a consumer took on an event",
			Measure:     metricConsumerDuration,
			TagKeys:     consumer,
			Aggregation: view.Distribution(0.01, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10, 30, 60),
		},
		telemetry.NewViewCount("cds/events_v2/build_statuses", metricBuildStatuses,
			[]tag.Key{telemetry.MustNewKey(tagEventType), telemetry.MustNewKey(tagResult)}),
		telemetry.NewViewCount("cds/events_v2/dropped", metricDropped, consumer),
	)
}

// RecordQueueSize is sampled apart from the consumers, which stop recording while a slow call holds them.
func RecordQueueSize(ctx context.Context, store cache.Store) {
	queues := map[string]string{consumerDispatch: eventQueue}
	for _, c := range Consumers {
		queues[c] = eventQueue + ":" + c
	}
	for consumer, queue := range queues {
		n, err := store.QueueLen(queue)
		if err != nil {
			log.Error(ctx, "EventV2.RecordQueueSize: %s: %v", queue, err)
			continue
		}
		telemetry.Record(telemetry.ContextWithTag(ctx, tagConsumer, consumer), metricQueueSize, int64(n))
	}
}
