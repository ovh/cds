package workflow_v2

import (
	"context"
	"time"

	"github.com/go-gorp/gorp"
	"github.com/lib/pq"

	"github.com/ovh/cds/sdk"
)

const jobResourceReportColumns = `r.run_job_id, r.workflow_run_id, r.project_key, r.vcs_server, r.repository,
	r.workflow_name, r.run_number, r.job_id, r.region, r.model_type, r.hatchery_name, r.flavor, r.created,
	r.started, r.ended, r.allocation, r.usage, r.usage_updated, r.end_reason, r.core_seconds_allocated,
	r.core_seconds_used, r.memory_seconds_allocated, r.memory_seconds_unused, r.cpu_ratio, r.memory_ratio,
	r.oom_kills, r.verdict, r.finalized`

// jobRunInFlightStatuses are the statuses of a job that may still run, and so still report.
var jobRunInFlightStatuses = pq.StringArray{
	string(sdk.V2WorkflowRunJobStatusUnknown), string(sdk.V2WorkflowRunJobStatusBlocked),
	string(sdk.V2WorkflowRunJobStatusBuilding), string(sdk.V2WorkflowRunJobStatusWaiting),
	string(sdk.V2WorkflowRunJobStatusScheduling), string(sdk.V2WorkflowRunJobStatusRetrying),
}

// jobResourceRunNotDeleted expects the report table aliased as r.
const jobResourceRunNotDeleted = `NOT EXISTS (SELECT 1 FROM v2_workflow_run wr WHERE wr.id = r.workflow_run_id AND wr.to_delete IS TRUE)`

// jobRunRunningStatuses are the statuses of a job a hatchery holds a worker for.
var jobRunRunningStatuses = pq.StringArray{
	string(sdk.V2WorkflowRunJobStatusScheduling), string(sdk.V2WorkflowRunJobStatusBuilding),
}

// Upsert prefix: each writer appends its own SET part.
const jobResourceReportInsert = `INSERT INTO v2_job_resource_report (run_job_id, workflow_run_id, project_key,
	vcs_server, repository, workflow_name, run_number, job_id, region, model_type, hatchery_name, flavor,
	allocation, usage, usage_updated, end_reason)
	VALUES (:run_job_id, :workflow_run_id, :project_key, :vcs_server, :repository, :workflow_name, :run_number,
	:job_id, :region, :model_type, :hatchery_name, :flavor, :allocation, :usage, :usage_updated, :end_reason)
	ON CONFLICT (run_job_id) DO UPDATE SET hatchery_name = EXCLUDED.hatchery_name, finalized = FALSE, `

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
	_, err := db.Exec(jobResourceReportInsert+`usage = EXCLUDED.usage, usage_updated = EXCLUDED.usage_updated`, args)
	return sdk.WithStack(err)
}

// UpsertJobResourceHatchery leaves the parts missing from the report untouched.
func UpsertJobResourceHatchery(ctx context.Context, db gorp.SqlExecutor, jobRun sdk.V2WorkflowRunJob, report sdk.V2JobResourceHatcheryReport) error {
	args := jobResourceReportArgs(jobRun)
	// A service OOM does not replace a worker OOM.
	set := `end_reason = CASE
		WHEN EXCLUDED.end_reason = '' THEN v2_job_resource_report.end_reason
		WHEN v2_job_resource_report.end_reason = :worker_oom AND EXCLUDED.end_reason = :service_oom THEN v2_job_resource_report.end_reason
		ELSE EXCLUDED.end_reason END`
	args["worker_oom"] = sdk.V2JobResourceEndReasonOOMKilled
	args["service_oom"] = sdk.V2JobResourceEndReasonServiceOOMKilled
	if report.Allocation != nil {
		alloc := *report.Allocation
		if alloc.FlavorRequested == "" {
			alloc.FlavorRequested = jobRun.Job.RunsOn.Flavor
		}
		args["allocation"] = alloc
		if alloc.Flavor != "" {
			args["flavor"] = alloc.Flavor
		}
		set += `, allocation = EXCLUDED.allocation, flavor = EXCLUDED.flavor`
	}
	args["end_reason"] = report.EndReason
	_, err := db.Exec(jobResourceReportInsert+set, args)
	return sdk.WithStack(err)
}

func LoadJobResourceReport(ctx context.Context, db gorp.SqlExecutor, runJobID string) (*sdk.V2JobResourceReport, error) {
	var reports []sdk.V2JobResourceReport
	if _, err := db.Select(&reports, `SELECT `+jobResourceReportColumns+` FROM v2_job_resource_report r WHERE r.run_job_id = $1`, runJobID); err != nil {
		return nil, sdk.WithStack(err)
	}
	if len(reports) == 0 {
		return nil, sdk.WithStack(sdk.ErrNotFound)
	}
	return &reports[0], nil
}

func LoadRunningJobResourceReports(ctx context.Context, db gorp.SqlExecutor) ([]sdk.V2JobResourceReport, error) {
	var rows []jobResourceReportWithJob
	if _, err := db.Select(&rows, `SELECT `+jobResourceReportColumns+`, j.started AS job_started
		FROM v2_job_resource_report r JOIN v2_workflow_run_job j ON j.id = r.run_job_id
		WHERE NOT r.finalized AND j.status = ANY($1) AND `+jobResourceRunNotDeleted+`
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
	if _, err := tx.Select(&rows, `SELECT `+jobResourceReportColumns+`, j.started AS job_started, j.ended AS job_ended
		FROM v2_job_resource_report r JOIN v2_workflow_run_job j ON j.id = r.run_job_id
		WHERE NOT r.finalized AND j.ended IS NOT NULL AND j.ended < $1 AND NOT (j.status = ANY($2))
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
		if _, err := tx.Exec(`UPDATE v2_job_resource_report SET started = $2, ended = $3, core_seconds_allocated = $4,
			core_seconds_used = $5, memory_seconds_allocated = $6, memory_seconds_unused = $7, cpu_ratio = $8,
			memory_ratio = $9, oom_kills = $10, verdict = $11, finalized = TRUE
			WHERE run_job_id = $1`,
			r.RunJobID, r.Started, r.Ended, r.CoreSecondsAllocated, r.CoreSecondsUsed, r.MemorySecondsAllocated,
			r.MemorySecondsUnused, r.CPURatio, r.MemoryRatio, r.OOMKills, string(r.Verdict)); err != nil {
			return nil, 0, sdk.WithStack(err)
		}
		if first {
			firsts = append(firsts, r)
		}
	}
	return firsts, len(rows), sdk.WithStack(tx.Commit())
}
