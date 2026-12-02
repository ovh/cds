package api

import (
	"context"
	"net/http"
	"sort"
	"time"

	"github.com/rockbears/log"
	"go.opencensus.io/stats"
	"go.opencensus.io/tag"

	"github.com/ovh/cds/engine/api/hatchery"
	"github.com/ovh/cds/engine/service"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/telemetry"
)

func (api *API) postHatcheryCapacityHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.isHatchery),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			var c sdk.HatcheryCapacity
			if err := service.UnmarshalBody(req, &c); err != nil {
				return err
			}
			consumer := getHatcheryConsumer(ctx)
			if consumer == nil {
				return sdk.WithStack(sdk.ErrForbidden)
			}
			return hatchery.StoreCapacity(api.Cache, consumer.AuthConsumerHatchery.HatcheryID, c)
		}
}

func (api *API) getHatcheriesCapacityHandler() ([]service.RbacChecker, service.Handler) {
	return service.RBAC(api.globalHatcheryManage),
		func(ctx context.Context, w http.ResponseWriter, req *http.Request) error {
			views, err := api.loadHatcheriesCapacity(ctx)
			if err != nil {
				return err
			}
			return service.WriteJSON(w, views, http.StatusOK)
		}
}

func (api *API) loadHatcheriesCapacity(ctx context.Context) ([]sdk.HatcheryCapacityView, error) {
	hatcheries, err := hatchery.LoadHatcheries(ctx, api.mustDB())
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(hatcheries))
	for _, h := range hatcheries {
		ids = append(ids, h.ID)
	}
	capacities, err := hatchery.LoadCapacities(ctx, api.Cache, ids)
	if err != nil {
		return nil, err
	}

	views := make([]sdk.HatcheryCapacityView, 0, len(hatcheries))
	for _, h := range hatcheries {
		v := sdk.HatcheryCapacityView{
			HatcheryID:   h.ID,
			HatcheryName: h.Name,
		}
		if c, ok := capacities[h.ID]; ok {
			c := c
			v.Capacity = &c.Capacity
			v.Updated = &c.Updated
		}
		views = append(views, v)
	}
	sort.Slice(views, func(i, j int) bool { return views[i].HatcheryName < views[j].HatcheryName })
	return views, nil
}

// Labels never carry a project, workflow or job, see job-resource-report.md §2.
var jobResourceMetrics struct {
	workers      *stats.Int64Measure
	maxWorkers   *stats.Int64Measure
	vcpu         *stats.Int64Measure
	maxVCPU      *stats.Int64Measure
	limitReached *stats.Int64Measure
}

const (
	tagJobResourceHatchery  = "hatchery"
	tagJobResourceRegion    = "region"
	tagJobResourceModelType = "model_type"
	tagJobResourceLimit     = "limit"
)

func (api *API) initJobResourceMetrics(ctx context.Context) error {
	m := &jobResourceMetrics
	m.workers = stats.Int64("cds/api/job_resource/hatchery_workers", "workers of a hatchery", stats.UnitDimensionless)
	m.maxWorkers = stats.Int64("cds/api/job_resource/hatchery_max_workers", "maximum workers of a hatchery", stats.UnitDimensionless)
	m.vcpu = stats.Int64("cds/api/job_resource/hatchery_vcpu", "vCPU allocated by a hatchery", stats.UnitDimensionless)
	m.maxVCPU = stats.Int64("cds/api/job_resource/hatchery_max_vcpu", "maximum vCPU of a hatchery", stats.UnitDimensionless)
	m.limitReached = stats.Int64("cds/api/job_resource/hatchery_limit_reached", "1 when the limit made the hatchery decline a job", stats.UnitDimensionless)

	keys := []tag.Key{
		telemetry.MustNewKey(tagJobResourceHatchery),
		telemetry.MustNewKey(tagJobResourceRegion),
		telemetry.MustNewKey(tagJobResourceModelType),
	}
	return telemetry.RegisterView(ctx,
		telemetry.NewViewLast("cds/api/job_resource/hatchery_workers", m.workers, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_max_workers", m.maxWorkers, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_vcpu", m.vcpu, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_max_vcpu", m.maxVCPU, keys),
		telemetry.NewViewLast("cds/api/job_resource/hatchery_limit_reached", m.limitReached, append(keys, telemetry.MustNewKey(tagJobResourceLimit))),
	)
}

func jobResourceMetricsContext(ctx context.Context, hatcheryName, regionName, modelType string) context.Context {
	return telemetry.ContextWithTag(ctx,
		tagJobResourceHatchery, hatcheryName,
		tagJobResourceRegion, regionName,
		tagJobResourceModelType, modelType)
}

func (api *API) jobResourceRoutine(ctx context.Context, delay time.Duration) {
	if err := api.initJobResourceMetrics(ctx); err != nil {
		log.ErrorWithStackTrace(ctx, err)
	}
	ticker := time.NewTicker(delay)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := api.recordHatcheryCapacityMetrics(ctx); err != nil {
				log.ErrorWithStackTrace(ctx, err)
			}
		}
	}
}

func (api *API) recordHatcheryCapacityMetrics(ctx context.Context) error {
	m := &jobResourceMetrics
	if m.workers == nil {
		return nil
	}
	views, err := api.loadHatcheriesCapacity(ctx)
	if err != nil {
		return err
	}
	for _, v := range views {
		if v.Capacity == nil {
			continue
		}
		mctx := jobResourceMetricsContext(ctx, v.HatcheryName, v.Capacity.Region, v.Capacity.ModelType)
		stats.Record(mctx,
			m.workers.M(v.Capacity.Workers),
			m.maxWorkers.M(v.Capacity.MaxWorkers),
			m.vcpu.M(v.Capacity.VCPU),
			m.maxVCPU.M(v.Capacity.MaxVCPU),
		)
		reached := make(map[string]bool, len(v.Capacity.LimitReached))
		for _, l := range v.Capacity.LimitReached {
			reached[l] = true
		}
		for _, l := range []string{sdk.HatcheryLimitWorkers, sdk.HatcheryLimitVCPU, sdk.HatcheryLimitMemory, sdk.HatcheryLimitProvider} {
			var n int64
			if reached[l] {
				n = 1
			}
			stats.Record(telemetry.ContextWithTag(mctx, tagJobResourceLimit, l), m.limitReached.M(n))
		}
	}
	return nil
}
