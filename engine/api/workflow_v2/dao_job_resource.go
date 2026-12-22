package workflow_v2

import (
	"context"
	"time"

	"github.com/go-gorp/gorp"
	"github.com/lib/pq"

	"github.com/ovh/cds/engine/api/database/gorpmapping"
	"github.com/ovh/cds/sdk"
)

// jobRunInFlightStatuses are the statuses of a job that may still run, and so still report.
var jobRunInFlightStatuses = pq.StringArray{
	string(sdk.V2WorkflowRunJobStatusUnknown), string(sdk.V2WorkflowRunJobStatusBlocked),
	string(sdk.V2WorkflowRunJobStatusBuilding), string(sdk.V2WorkflowRunJobStatusWaiting),
	string(sdk.V2WorkflowRunJobStatusScheduling), string(sdk.V2WorkflowRunJobStatusRetrying),
}

// jobRunRunningStatuses are the statuses of a job a hatchery holds a worker for.
var jobRunRunningStatuses = pq.StringArray{
	string(sdk.V2WorkflowRunJobStatusScheduling), string(sdk.V2WorkflowRunJobStatusBuilding),
}

// jobResourceReportArgs fills a new report; each writer then only updates its own part, see job-resource-report.md §1.2.
func jobResourceReportArgs(jobRun sdk.V2WorkflowRunJob) map[string]interface{} {
	return map[string]interface{}{
		"run_job_id":      jobRun.ID,
		"workflow_run_id": jobRun.WorkflowRunID,
		"project_key":     jobRun.ProjectKey,
		"vcs_server":      jobRun.VCSServer,
		"repository":      jobRun.Repository,
		"workflow_name":   jobRun.WorkflowName,
		"run_number":      jobRun.RunNumber,
		"job_id":          jobRun.JobID,
		"region":          jobRun.Region,
		"model_type":      jobRun.ModelType,
		"hatchery_name":   jobRun.HatcheryName,
		"flavor":          jobRun.Job.RunsOn.Flavor,
		"allocation":      sdk.V2JobResourceAllocation{FlavorRequested: jobRun.Job.RunsOn.Flavor},
		"usage":           nil,
		"usage_updated":   nil,
		"end_reason":      "",
	}
}

func UpsertJobResourceUsage(ctx context.Context, db gorp.SqlExecutor, jobRun sdk.V2WorkflowRunJob, usage sdk.V2JobResourceUsage) error {
	args := jobResourceReportArgs(jobRun)
	args["usage"] = usage
	args["usage_updated"] = time.Now()
	_, err := db.Exec(`
		INSERT INTO v2_job_resource_report (run_job_id, workflow_run_id, project_key, vcs_server, repository,
			workflow_name, run_number, job_id, region, model_type, hatchery_name, flavor, allocation, usage,
			usage_updated, end_reason)
		VALUES (:run_job_id, :workflow_run_id, :project_key, :vcs_server, :repository,
			:workflow_name, :run_number, :job_id, :region, :model_type, :hatchery_name, :flavor, :allocation, :usage,
			:usage_updated, :end_reason)
		ON CONFLICT (run_job_id) DO UPDATE SET
			hatchery_name = EXCLUDED.hatchery_name,
			finalized = FALSE,
			usage = EXCLUDED.usage,
			usage_updated = EXCLUDED.usage_updated`, args)
	return sdk.WithStack(err)
}

// UpsertJobResourceHatchery leaves the parts missing from the report untouched; a service OOM does not replace a worker OOM.
func UpsertJobResourceHatchery(ctx context.Context, db gorp.SqlExecutor, jobRun sdk.V2WorkflowRunJob, report sdk.V2JobResourceHatcheryReport) error {
	args := jobResourceReportArgs(jobRun)
	args["end_reason"] = report.EndReason
	args["worker_oom"] = sdk.V2JobResourceEndReasonOOMKilled
	args["service_oom"] = sdk.V2JobResourceEndReasonServiceOOMKilled
	args["has_allocation"] = report.Allocation != nil
	if report.Allocation != nil {
		alloc := *report.Allocation
		if alloc.FlavorRequested == "" {
			alloc.FlavorRequested = jobRun.Job.RunsOn.Flavor
		}
		args["allocation"] = alloc
		if alloc.Flavor != "" {
			args["flavor"] = alloc.Flavor
		}
	}
	_, err := db.Exec(`
		INSERT INTO v2_job_resource_report (run_job_id, workflow_run_id, project_key, vcs_server, repository,
			workflow_name, run_number, job_id, region, model_type, hatchery_name, flavor, allocation, usage,
			usage_updated, end_reason)
		VALUES (:run_job_id, :workflow_run_id, :project_key, :vcs_server, :repository,
			:workflow_name, :run_number, :job_id, :region, :model_type, :hatchery_name, :flavor, :allocation, :usage,
			:usage_updated, :end_reason)
		ON CONFLICT (run_job_id) DO UPDATE SET
			hatchery_name = EXCLUDED.hatchery_name,
			finalized = FALSE,
			allocation = CASE WHEN :has_allocation THEN EXCLUDED.allocation ELSE v2_job_resource_report.allocation END,
			flavor = CASE WHEN :has_allocation THEN EXCLUDED.flavor ELSE v2_job_resource_report.flavor END,
			end_reason = CASE
				WHEN EXCLUDED.end_reason = '' THEN v2_job_resource_report.end_reason
				WHEN v2_job_resource_report.end_reason = :worker_oom AND EXCLUDED.end_reason = :service_oom
					THEN v2_job_resource_report.end_reason
				ELSE EXCLUDED.end_reason
			END`, args)
	return sdk.WithStack(err)
}

func LoadJobResourceReport(ctx context.Context, db gorp.SqlExecutor, runJobID string) (*sdk.V2JobResourceReport, error) {
	query := gorpmapping.NewQuery(`SELECT * FROM v2_job_resource_report WHERE run_job_id = $1`).Args(runJobID)
	var report dbJobResourceReport
	found, err := gorpmapping.Get(ctx, db, query, &report)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, sdk.WithStack(sdk.ErrNotFound)
	}
	return &report.V2JobResourceReport, nil
}

func LoadRunningJobResourceReports(ctx context.Context, db gorp.SqlExecutor) ([]sdk.V2JobResourceReport, error) {
	var rows []jobResourceReportWithJob
	if _, err := db.Select(&rows, `
		SELECT r.*, j.started AS job_started
		FROM v2_job_resource_report r
		JOIN v2_workflow_run_job j ON j.id = r.run_job_id
		WHERE NOT r.finalized
			AND j.status = ANY($1)
			AND NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)
		ORDER BY r.created`, jobRunRunningStatuses); err != nil {
		return nil, sdk.WithStack(err)
	}
	reports := make([]sdk.V2JobResourceReport, 0, len(rows))
	for _, row := range rows {
		row.Started = row.JobStarted
		reports = append(reports, row.V2JobResourceReport)
	}
	return reports, nil
}

// jobResourceReportWithJob is a join with the job, out of reach of gorp mapping: its loads select it themselves.
type jobResourceReportWithJob struct {
	sdk.V2JobResourceReport
	JobStarted *time.Time `db:"job_started"`
	JobEnded   *time.Time `db:"job_ended"`
}

// FinalizeJobResourceReports returns the first-time finalizations and the count of rows processed;
// SKIP LOCKED lets API instances share the work.
func FinalizeJobResourceReports(ctx context.Context, db *gorp.DbMap, grace time.Duration, limit int, thresholds sdk.V2JobResourceThresholds) ([]sdk.V2JobResourceReport, int, error) {
	tx, err := db.Begin()
	if err != nil {
		return nil, 0, sdk.WithStack(err)
	}
	defer tx.Rollback() // nolint

	var rows []jobResourceReportWithJob
	if _, err := tx.Select(&rows, `
		SELECT r.*, j.started AS job_started, j.ended AS job_ended
		FROM v2_job_resource_report r
		JOIN v2_workflow_run_job j ON j.id = r.run_job_id
		WHERE NOT r.finalized
			AND j.ended IS NOT NULL AND j.ended < $1
			AND NOT (j.status = ANY($2))
		ORDER BY j.ended
		LIMIT $3
		FOR UPDATE OF r SKIP LOCKED`, time.Now().Add(-grace), jobRunInFlightStatuses, limit); err != nil {
		return nil, 0, sdk.WithStack(err)
	}

	var firsts []sdk.V2JobResourceReport
	for _, row := range rows {
		r := row.V2JobResourceReport
		first := r.Verdict == ""
		r.ComputeDerived(row.JobStarted, row.JobEnded, thresholds)
		r.Finalized = true
		if err := gorpmapping.UpdateColumns(tx, &dbJobResourceReport{V2JobResourceReport: r}, func(cm *gorp.ColumnMap) bool {
			return jobResourceDerivedColumns[cm.ColumnName]
		}); err != nil {
			return nil, 0, err
		}
		if first {
			firsts = append(firsts, r)
		}
	}
	return firsts, len(rows), sdk.WithStack(tx.Commit())
}

// RecomputeJobResourceReports computes again the derived values of the finalized reports after the given run job,
// of a project or of all; it returns the last report read, empty once all were, and how many verdicts changed.
// A report being updated meanwhile is skipped: it is finalized again with the current rules.
func RecomputeJobResourceReports(ctx context.Context, db *gorp.DbMap, projectKey, after string, limit int, thresholds sdk.V2JobResourceThresholds) (string, int, error) {
	tx, err := db.Begin()
	if err != nil {
		return "", 0, sdk.WithStack(err)
	}
	defer tx.Rollback() // nolint

	var rows []dbJobResourceReport
	if _, err := tx.Select(&rows, `
		SELECT * FROM v2_job_resource_report
		WHERE finalized AND ($1 = '' OR project_key = $1) AND run_job_id > $2
		ORDER BY run_job_id
		LIMIT $3
		FOR UPDATE SKIP LOCKED`, projectKey, after, limit); err != nil {
		return "", 0, sdk.WithStack(err)
	}

	var changed int
	for _, row := range rows {
		r := row.V2JobResourceReport
		previous := r.Verdict
		r.ComputeDerived(r.Started, r.Ended, thresholds)
		if err := gorpmapping.UpdateColumns(tx, &dbJobResourceReport{V2JobResourceReport: r}, func(cm *gorp.ColumnMap) bool {
			return jobResourceDerivedColumns[cm.ColumnName]
		}); err != nil {
			return "", 0, err
		}
		if r.Verdict != previous {
			changed++
		}
	}
	if err := tx.Commit(); err != nil {
		return "", 0, sdk.WithStack(err)
	}
	if len(rows) < limit {
		return "", changed, nil
	}
	return rows[len(rows)-1].RunJobID, changed, nil
}

// jobResourceDerivedColumns are the part of a report the API writes, see job-resource-report.md §1.2.
var jobResourceDerivedColumns = map[string]bool{
	"started":                  true,
	"ended":                    true,
	"core_seconds_allocated":   true,
	"core_seconds_used":        true,
	"memory_seconds_allocated": true,
	"memory_seconds_unused":    true,
	"cpu_ratio":                true,
	"memory_ratio":             true,
	"oom_kills":                true,
	"verdict":                  true,
	"finalized":                true,
}

// JobResourceAggregateFilters narrow the Resources page of a project, see job-resource-report.md §5.4.
type JobResourceAggregateFilters struct {
	ProjectKey string
	// Workflow is the path vcs_server/repository/workflow_name: names repeat across repositories.
	Workflow string
	Flavor   string
	Since    time.Time
	Until    time.Time
	Limit    int
	// All also keeps the pairs whose last run fits or was not measured.
	All bool
}

type jobResourceVerdictColumns struct {
	VerdictOOM        int64 `db:"verdict_oom"`
	VerdictUndersized int64 `db:"verdict_undersized"`
	VerdictOversized  int64 `db:"verdict_oversized"`
	VerdictFits       int64 `db:"verdict_fits"`
	VerdictUnknown    int64 `db:"verdict_unknown"`
}

func (c jobResourceVerdictColumns) verdicts() map[string]int64 {
	res := map[string]int64{}
	for v, n := range map[sdk.V2JobResourceVerdict]int64{
		sdk.V2JobResourceVerdictOOM:        c.VerdictOOM,
		sdk.V2JobResourceVerdictUndersized: c.VerdictUndersized,
		sdk.V2JobResourceVerdictOversized:  c.VerdictOversized,
		sdk.V2JobResourceVerdictFits:       c.VerdictFits,
		sdk.V2JobResourceVerdictUnknown:    c.VerdictUnknown,
	} {
		if n > 0 {
			res[string(v)] = n
		}
	}
	return res
}

type dbJobResourceAggregate struct {
	sdk.V2JobResourceAggregate
	jobResourceVerdictColumns
	// Pairs counts the job and flavor pairs of the period, before the limit.
	Pairs int64 `db:"pairs"`
}

func (row dbJobResourceAggregate) aggregate() sdk.V2JobResourceAggregate {
	a := row.V2JobResourceAggregate
	a.Verdicts = row.verdicts()
	return a
}

// The queries below share their columns, see job-resource-report.md §3.1: a run whose CPU could not be
// measured leaves no core-second unused, and the hatchery default size is read from the allocation.

// aggregateProjectJobResources returns every job and flavor pair of the project, the ones leaving the most CPU unused first.
func aggregateProjectJobResources(ctx context.Context, db gorp.SqlExecutor, f JobResourceAggregateFilters) ([]sdk.V2JobResourceAggregate, error) {
	var rows []dbJobResourceAggregate
	if _, err := db.Select(&rows, `
		SELECT project_key, vcs_server, repository, workflow_name, job_id, flavor,
			COUNT(*) AS runs,
			SUM(core_seconds_allocated) AS core_seconds_allocated,
			SUM(core_seconds_used) AS core_seconds_used,
			COALESCE(SUM(core_seconds_used) FILTER (WHERE core_seconds_allocated > 0), 0) AS core_seconds_used_reserved,
			COALESCE(SUM(GREATEST(core_seconds_allocated - core_seconds_used, 0))
				FILTER (WHERE (usage->>'cpu_max')::DOUBLE PRECISION > 0), 0) AS core_seconds_unused,
			SUM(memory_seconds_allocated) AS memory_seconds_allocated,
			SUM(memory_seconds_unused) AS memory_seconds_unused,
			COALESCE(SUM(EXTRACT(EPOCH FROM ended - started)) FILTER (WHERE ended > started), 0) AS building_seconds,
			COALESCE(SUM(core_seconds_allocated)
				FILTER (WHERE COALESCE((allocation->>'default')::BOOLEAN, FALSE)), 0) AS core_seconds_allocated_default,
			COALESCE(SUM(memory_seconds_allocated)
				FILTER (WHERE COALESCE((allocation->>'default')::BOOLEAN, FALSE)), 0) AS memory_seconds_allocated_default,
			MAX((allocation->>'vcpu')::DOUBLE PRECISION) AS vcpu,
			MAX(COALESCE(NULLIF((allocation->>'memory')::BIGINT, 0), (usage->>'memory_limit')::BIGINT)) AS memory,
			MAX((usage->>'cpu_p95')::DOUBLE PRECISION) FILTER (WHERE (usage->>'cpu_max')::DOUBLE PRECISION > 0) AS cpu_p95_max,
			MAX((usage->>'memory_peak')::BIGINT) FILTER (WHERE (usage->>'memory_peak')::BIGINT > 0) AS memory_peak_max,
			BOOL_OR(COALESCE((allocation->>'default')::BOOLEAN, FALSE)) AS default_size,
			percentile_cont(0.95) WITHIN GROUP (ORDER BY memory_ratio) AS memory_ratio_p95,
			SUM(oom_kills) AS oom_kills,
			COUNT(*) FILTER (WHERE verdict = 'oom') AS verdict_oom,
			COUNT(*) FILTER (WHERE verdict = 'undersized') AS verdict_undersized,
			COUNT(*) FILTER (WHERE verdict = 'oversized') AS verdict_oversized,
			COUNT(*) FILTER (WHERE verdict = 'fits') AS verdict_fits,
			COUNT(*) FILTER (WHERE verdict = 'unknown') AS verdict_unknown,
			(array_agg(verdict ORDER BY ended DESC))[1] AS verdict
		FROM v2_job_resource_report r
		WHERE finalized
			AND ended >= :since AND ended < :until
			AND project_key = :project_key
			AND (:workflow = '' OR vcs_server || '/' || repository || '/' || workflow_name = :workflow)
			AND (:flavor = '' OR flavor = :flavor)
			AND NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)
		GROUP BY project_key, vcs_server, repository, workflow_name, job_id, flavor
		ORDER BY core_seconds_unused DESC, workflow_name, job_id, flavor`,
		map[string]interface{}{
			"since":       f.Since,
			"until":       f.Until,
			"project_key": f.ProjectKey,
			"workflow":    f.Workflow,
			"flavor":      f.Flavor,
		}); err != nil {
		return nil, sdk.WithStack(err)
	}
	res := make([]sdk.V2JobResourceAggregate, 0, len(rows))
	for _, row := range rows {
		res = append(res, row.aggregate())
	}
	return res, nil
}

// RankJobResources returns the job and flavor pairs of every project wasting the most CPU, or memory, and how
// many pairs the period holds. It leaves the memory ratio out: its percentile would sort every report of the period.
func RankJobResources(ctx context.Context, db gorp.SqlExecutor, since, until time.Time, limit int, byMemory bool) ([]sdk.V2JobResourceAggregate, int64, error) {
	var rows []dbJobResourceAggregate
	if _, err := db.Select(&rows, `
		WITH job_flavors AS (
			SELECT project_key, vcs_server, repository, workflow_name, job_id, flavor,
				COUNT(*) AS runs,
				SUM(core_seconds_allocated) AS core_seconds_allocated,
				SUM(core_seconds_used) AS core_seconds_used,
				COALESCE(SUM(core_seconds_used) FILTER (WHERE core_seconds_allocated > 0), 0) AS core_seconds_used_reserved,
				COALESCE(SUM(GREATEST(core_seconds_allocated - core_seconds_used, 0))
					FILTER (WHERE (usage->>'cpu_max')::DOUBLE PRECISION > 0), 0) AS core_seconds_unused,
				SUM(memory_seconds_allocated) AS memory_seconds_allocated,
				SUM(memory_seconds_unused) AS memory_seconds_unused,
				COALESCE(SUM(EXTRACT(EPOCH FROM ended - started)) FILTER (WHERE ended > started), 0) AS building_seconds,
				COALESCE(SUM(core_seconds_allocated)
					FILTER (WHERE COALESCE((allocation->>'default')::BOOLEAN, FALSE)), 0) AS core_seconds_allocated_default,
				COALESCE(SUM(memory_seconds_allocated)
					FILTER (WHERE COALESCE((allocation->>'default')::BOOLEAN, FALSE)), 0) AS memory_seconds_allocated_default,
				MAX((allocation->>'vcpu')::DOUBLE PRECISION) AS vcpu,
				MAX(COALESCE(NULLIF((allocation->>'memory')::BIGINT, 0), (usage->>'memory_limit')::BIGINT)) AS memory,
				MAX((usage->>'cpu_p95')::DOUBLE PRECISION) FILTER (WHERE (usage->>'cpu_max')::DOUBLE PRECISION > 0) AS cpu_p95_max,
				MAX((usage->>'memory_peak')::BIGINT) FILTER (WHERE (usage->>'memory_peak')::BIGINT > 0) AS memory_peak_max,
				BOOL_OR(COALESCE((allocation->>'default')::BOOLEAN, FALSE)) AS default_size,
				SUM(oom_kills) AS oom_kills,
				COUNT(*) FILTER (WHERE verdict = 'oom') AS verdict_oom,
				COUNT(*) FILTER (WHERE verdict = 'undersized') AS verdict_undersized,
				COUNT(*) FILTER (WHERE verdict = 'oversized') AS verdict_oversized,
				COUNT(*) FILTER (WHERE verdict = 'fits') AS verdict_fits,
				COUNT(*) FILTER (WHERE verdict = 'unknown') AS verdict_unknown
			FROM v2_job_resource_report r
			WHERE finalized
				AND ended >= :since AND ended < :until
				AND NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)
			GROUP BY project_key, vcs_server, repository, workflow_name, job_id, flavor
		)
		SELECT *, COUNT(*) OVER () AS pairs
		FROM job_flavors
		ORDER BY CASE WHEN :by_memory THEN memory_seconds_unused ELSE core_seconds_unused END DESC,
			project_key, workflow_name, job_id, flavor
		LIMIT :limit`,
		map[string]interface{}{
			"since":     since,
			"until":     until,
			"by_memory": byMemory,
			"limit":     limit,
		}); err != nil {
		return nil, 0, sdk.WithStack(err)
	}
	res := make([]sdk.V2JobResourceAggregate, 0, len(rows))
	var pairs int64
	for _, row := range rows {
		res = append(res, row.aggregate())
		pairs = row.Pairs
	}
	return res, pairs, nil
}

// RankProjectJobResources returns the projects reserving the most CPU, or memory, over the period, as aggregates
// with no workflow, job nor flavor.
func RankProjectJobResources(ctx context.Context, db gorp.SqlExecutor, since, until time.Time, limit int, byMemory bool) ([]sdk.V2JobResourceAggregate, error) {
	var rows []dbJobResourceAggregate
	if _, err := db.Select(&rows, `
		SELECT project_key,
			COUNT(*) AS runs,
			SUM(core_seconds_allocated) AS core_seconds_allocated,
			SUM(core_seconds_used) AS core_seconds_used,
			COALESCE(SUM(core_seconds_used) FILTER (WHERE core_seconds_allocated > 0), 0) AS core_seconds_used_reserved,
			COALESCE(SUM(GREATEST(core_seconds_allocated - core_seconds_used, 0))
				FILTER (WHERE (usage->>'cpu_max')::DOUBLE PRECISION > 0), 0) AS core_seconds_unused,
			SUM(memory_seconds_allocated) AS memory_seconds_allocated,
			SUM(memory_seconds_unused) AS memory_seconds_unused,
			COALESCE(SUM(EXTRACT(EPOCH FROM ended - started)) FILTER (WHERE ended > started), 0) AS building_seconds,
			SUM(oom_kills) AS oom_kills
		FROM v2_job_resource_report r
		WHERE finalized
			AND ended >= :since AND ended < :until
			AND NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)
		GROUP BY project_key
		ORDER BY CASE WHEN :by_memory THEN SUM(memory_seconds_allocated) ELSE SUM(core_seconds_allocated) END DESC, project_key
		LIMIT :limit`,
		map[string]interface{}{
			"since":     since,
			"until":     until,
			"by_memory": byMemory,
			"limit":     limit,
		}); err != nil {
		return nil, sdk.WithStack(err)
	}
	res := make([]sdk.V2JobResourceAggregate, 0, len(rows))
	for _, row := range rows {
		res = append(res, row.aggregate())
	}
	return res, nil
}

// RankOOMJobResources returns the job and flavor pairs of every project with the most out of memory kills. They are
// picked first, so that only their reports are sorted to find their last verdict.
func RankOOMJobResources(ctx context.Context, db gorp.SqlExecutor, since, until time.Time, limit int) ([]sdk.V2JobResourceAggregate, error) {
	var rows []dbJobResourceAggregate
	if _, err := db.Select(&rows, `
		WITH killed AS (
			SELECT project_key, vcs_server, repository, workflow_name, job_id, flavor
			FROM v2_job_resource_report r
			WHERE finalized AND oom_kills > 0
				AND ended >= :since AND ended < :until
				AND NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)
			GROUP BY project_key, vcs_server, repository, workflow_name, job_id, flavor
			ORDER BY SUM(oom_kills) DESC, project_key, vcs_server, repository, workflow_name, job_id, flavor
			LIMIT :limit
		)
		SELECT project_key, vcs_server, repository, workflow_name, job_id, flavor,
			COUNT(*) AS runs,
			MAX(COALESCE(NULLIF((allocation->>'memory')::BIGINT, 0), (usage->>'memory_limit')::BIGINT)) AS memory,
			MAX((usage->>'memory_peak')::BIGINT) FILTER (WHERE (usage->>'memory_peak')::BIGINT > 0) AS memory_peak_max,
			BOOL_OR(COALESCE((allocation->>'default')::BOOLEAN, FALSE)) AS default_size,
			SUM(oom_kills) AS oom_kills,
			COUNT(*) FILTER (WHERE verdict = 'oom') AS verdict_oom,
			COUNT(*) FILTER (WHERE verdict = 'undersized') AS verdict_undersized,
			COUNT(*) FILTER (WHERE verdict = 'oversized') AS verdict_oversized,
			COUNT(*) FILTER (WHERE verdict = 'fits') AS verdict_fits,
			COUNT(*) FILTER (WHERE verdict = 'unknown') AS verdict_unknown,
			(array_agg(verdict ORDER BY ended DESC))[1] AS verdict
		FROM v2_job_resource_report r
		JOIN killed USING (project_key, vcs_server, repository, workflow_name, job_id, flavor)
		WHERE finalized
			AND ended >= :since AND ended < :until
			AND NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)
		GROUP BY project_key, vcs_server, repository, workflow_name, job_id, flavor
		ORDER BY SUM(oom_kills) DESC, project_key, vcs_server, repository, workflow_name, job_id, flavor`,
		map[string]interface{}{
			"since": since,
			"until": until,
			"limit": limit,
		}); err != nil {
		return nil, sdk.WithStack(err)
	}
	res := make([]sdk.V2JobResourceAggregate, 0, len(rows))
	for _, row := range rows {
		res = append(res, row.aggregate())
	}
	return res, nil
}

// SumJobResourceReports gives the totals of every project over the period.
func SumJobResourceReports(ctx context.Context, db gorp.SqlExecutor, since, until time.Time) (sdk.V2JobResourceSummary, error) {
	res := sdk.V2JobResourceSummary{Verdicts: map[string]int64{}}
	var rows []dbJobResourceAggregate
	if _, err := db.Select(&rows, `
		SELECT COUNT(*) AS runs,
			SUM(core_seconds_allocated) AS core_seconds_allocated,
			SUM(core_seconds_used) AS core_seconds_used,
			COALESCE(SUM(core_seconds_used) FILTER (WHERE core_seconds_allocated > 0), 0) AS core_seconds_used_reserved,
			COALESCE(SUM(GREATEST(core_seconds_allocated - core_seconds_used, 0))
				FILTER (WHERE (usage->>'cpu_max')::DOUBLE PRECISION > 0), 0) AS core_seconds_unused,
			SUM(memory_seconds_allocated) AS memory_seconds_allocated,
			SUM(memory_seconds_unused) AS memory_seconds_unused,
			COALESCE(SUM(EXTRACT(EPOCH FROM ended - started)) FILTER (WHERE ended > started), 0) AS building_seconds,
			COALESCE(SUM(core_seconds_allocated)
				FILTER (WHERE COALESCE((allocation->>'default')::BOOLEAN, FALSE)), 0) AS core_seconds_allocated_default,
			COALESCE(SUM(memory_seconds_allocated)
				FILTER (WHERE COALESCE((allocation->>'default')::BOOLEAN, FALSE)), 0) AS memory_seconds_allocated_default,
			SUM(oom_kills) AS oom_kills,
			COUNT(*) FILTER (WHERE verdict = 'oom') AS verdict_oom,
			COUNT(*) FILTER (WHERE verdict = 'undersized') AS verdict_undersized,
			COUNT(*) FILTER (WHERE verdict = 'oversized') AS verdict_oversized,
			COUNT(*) FILTER (WHERE verdict = 'fits') AS verdict_fits,
			COUNT(*) FILTER (WHERE verdict = 'unknown') AS verdict_unknown
		FROM v2_job_resource_report r
		WHERE finalized
			AND ended >= :since AND ended < :until
			AND NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)
		HAVING COUNT(*) > 0`,
		map[string]interface{}{
			"since": since,
			"until": until,
		}); err != nil {
		return res, sdk.WithStack(err)
	}
	for _, row := range rows {
		res.Add(row.aggregate())
	}
	return res, nil
}

// ReportJobResources sums the pairs in Go, cheaper than a second read of the period.
func ReportJobResources(ctx context.Context, db gorp.SqlExecutor, f JobResourceAggregateFilters) (sdk.V2JobResourceProjectReport, error) {
	pairs, err := aggregateProjectJobResources(ctx, db, f)
	if err != nil {
		return sdk.V2JobResourceProjectReport{}, err
	}

	res := sdk.V2JobResourceProjectReport{
		Summary: sdk.V2JobResourceSummary{Verdicts: map[string]int64{}},
		Jobs:    []sdk.V2JobResourceAggregate{},
	}
	workflows, flavors := map[string]bool{}, map[string]bool{}
	for _, p := range pairs {
		res.Summary.Add(p)
		if w := p.VCSServer + "/" + p.Repository + "/" + p.WorkflowName; !workflows[w] {
			workflows[w] = true
			res.Workflows = append(res.Workflows, w)
		}
		if p.Flavor != "" && !flavors[p.Flavor] {
			flavors[p.Flavor] = true
			res.Flavors = append(res.Flavors, p.Flavor)
		}
		if !f.All && (p.Verdict == sdk.V2JobResourceVerdictFits || p.Verdict == sdk.V2JobResourceVerdictUnknown) {
			res.Hidden++
			continue
		}
		if len(res.Jobs) < f.Limit {
			res.Jobs = append(res.Jobs, p)
		} else {
			res.Truncated++
		}
	}
	return res, nil
}

func CountWaitingRunJobsByRegionAndModelType(ctx context.Context, db gorp.SqlExecutor) (map[[2]string]int64, error) {
	var rows []struct {
		Region    string `db:"region"`
		ModelType string `db:"model_type"`
		Count     int64  `db:"count"`
	}
	if _, err := db.Select(&rows, `SELECT COALESCE(region, '') AS region, COALESCE(model_type, '') AS model_type, COUNT(*) AS count
		FROM v2_workflow_run_job WHERE status = $1 GROUP BY 1, 2`, string(sdk.V2WorkflowRunJobStatusWaiting)); err != nil {
		return nil, sdk.WithStack(err)
	}
	res := make(map[[2]string]int64, len(rows))
	for _, r := range rows {
		res[[2]string{r.Region, r.ModelType}] = r.Count
	}
	return res, nil
}

func CountQueuedRunJobsByStatusInRegions(ctx context.Context, db gorp.SqlExecutor, regions []string) ([]sdk.V2QueueCount, error) {
	counts := []sdk.V2QueueCount{}
	if _, err := db.Select(&counts, `SELECT status AS value, COUNT(*) AS count
		FROM v2_workflow_run_job WHERE status = ANY($1) AND region = ANY($2)
		GROUP BY status ORDER BY count DESC`, pq.StringArray(sdk.V2WorkflowRunJobQueuedStatuses), pq.StringArray(regions)); err != nil {
		return nil, sdk.WithStack(err)
	}
	return counts, nil
}
