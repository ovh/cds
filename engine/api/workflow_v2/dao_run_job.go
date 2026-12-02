package workflow_v2

import (
	"context"
	"time"

	"github.com/go-gorp/gorp"
	"github.com/lib/pq"
	"github.com/rockbears/log"
	"go.opencensus.io/trace"

	"github.com/ovh/cds/engine/api/database/gorpmapping"
	"github.com/ovh/cds/engine/api/user"
	"github.com/ovh/cds/engine/gorpmapper"
	"github.com/ovh/cds/sdk"
	"github.com/ovh/cds/sdk/telemetry"
)

func getAllRunJobs(ctx context.Context, db gorp.SqlExecutor, query gorpmapping.Query) ([]sdk.V2WorkflowRunJob, error) {
	var dbWkfRunJobs []dbWorkflowRunJob
	if err := gorpmapping.GetAll(ctx, db, query, &dbWkfRunJobs); err != nil {
		return nil, err
	}
	jobRuns := make([]sdk.V2WorkflowRunJob, 0, len(dbWkfRunJobs))
	for _, rj := range dbWkfRunJobs {
		isValid, err := gorpmapping.CheckSignature(rj, rj.Signature)
		if err != nil {
			return nil, err
		}
		if !isValid {
			log.Error(ctx, "run job %s on run %s: data corrupted", rj.ID, rj.WorkflowRunID)
			continue
		}
		if rj.Initiator.UserID == "" {
			rj.Initiator.UserID = rj.DeprecatedUserID
		}
		if rj.Initiator.UserID != "" && rj.Initiator.User == nil {
			u, err := user.LoadByID(ctx, db, rj.Initiator.UserID, user.LoadOptions.WithContacts)
			if err != nil {
				return nil, err
			}
			rj.Initiator.User = u.Initiator()
		}
		jobRuns = append(jobRuns, rj.V2WorkflowRunJob)
	}
	return jobRuns, nil
}

func getRunJob(ctx context.Context, db gorp.SqlExecutor, query gorpmapping.Query) (*sdk.V2WorkflowRunJob, error) {
	var dbWkfRunJob dbWorkflowRunJob
	found, err := gorpmapping.Get(ctx, db, query, &dbWkfRunJob)
	if err != nil {
		return nil, sdk.WithStack(err)
	}
	if !found {
		return nil, sdk.WithStack(sdk.ErrNotFound)
	}
	isValid, err := gorpmapping.CheckSignature(dbWkfRunJob, dbWkfRunJob.Signature)
	if err != nil {
		return nil, err
	}
	if !isValid {
		log.Error(ctx, "run job %s on run %s: data corrupted", dbWkfRunJob.ID, dbWkfRunJob.WorkflowRunID)
		return nil, sdk.WithStack(sdk.ErrNotFound)
	}
	if dbWkfRunJob.Initiator.UserID == "" {
		dbWkfRunJob.Initiator.UserID = dbWkfRunJob.DeprecatedUserID
	}
	if dbWkfRunJob.Initiator.UserID != "" && dbWkfRunJob.Initiator.User == nil {
		u, err := user.LoadByID(ctx, db, dbWkfRunJob.Initiator.UserID, user.LoadOptions.WithContacts)
		if err != nil {
			return nil, err
		}
		dbWkfRunJob.Initiator.User = u.Initiator()
	}
	return &dbWkfRunJob.V2WorkflowRunJob, nil
}

func InsertRunJob(ctx context.Context, db gorpmapper.SqlExecutorWithTx, wrj *sdk.V2WorkflowRunJob) error {
	ctx, next := telemetry.Span(ctx, "workflow_v2.InsertRunJob", trace.StringAttribute(telemetry.TagJob, wrj.JobID))
	defer next()
	if wrj.ID == "" {
		wrj.ID = sdk.UUID()
	}
	if wrj.Queued.IsZero() {
		wrj.Queued = time.Now()
	}
	dbWkfRunJob := &dbWorkflowRunJob{V2WorkflowRunJob: *wrj}

	// Compat code
	dbWkfRunJob.DeprecatedUserID = dbWkfRunJob.Initiator.UserID
	dbWkfRunJob.DeprecatedAdminMFA = dbWkfRunJob.Initiator.IsAdminWithMFA
	dbWkfRunJob.DeprecatedUsername = dbWkfRunJob.Initiator.Username()

	dbWkfRunJob.Model = dbWkfRunJob.Job.RunsOn.Model

	if dbWkfRunJob.Initiator.UserID == "" && dbWkfRunJob.Initiator.VCSUsername == "" {
		return sdk.NewErrorFrom(sdk.ErrUnknownError, "V2WorkflowRunJob initiator should not be nil")
	}

	if err := gorpmapping.InsertAndSign(ctx, db, dbWkfRunJob); err != nil {
		return err
	}
	*wrj = dbWkfRunJob.V2WorkflowRunJob
	return nil
}

func UpdateJobRun(ctx context.Context, db gorpmapper.SqlExecutorWithTx, wrj *sdk.V2WorkflowRunJob) error {
	ctx, next := telemetry.Span(ctx, "workflow_v2.UpdateJobRun")
	defer next()
	dbWkfRunJob := &dbWorkflowRunJob{V2WorkflowRunJob: *wrj}
	dbWkfRunJob.DeprecatedUserID = dbWkfRunJob.Initiator.UserID
	dbWkfRunJob.DeprecatedAdminMFA = dbWkfRunJob.Initiator.IsAdminWithMFA
	dbWkfRunJob.DeprecatedUsername = dbWkfRunJob.Initiator.Username()
	// RunsOn.Model is resolved after the insert, so the column is refreshed on every update.
	dbWkfRunJob.Model = dbWkfRunJob.Job.RunsOn.Model
	if err := gorpmapping.UpdateAndSign(ctx, db, dbWkfRunJob); err != nil {
		return err
	}
	*wrj = dbWkfRunJob.V2WorkflowRunJob
	return nil
}

func LoadRunJobsByRunID(ctx context.Context, db gorp.SqlExecutor, runID string, runAttempt int64) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "LoadRunJobsByRunID")
	defer next()
	query := gorpmapping.NewQuery(`
		WITH maxrunattemp AS (
			SELECT DISTINCT (job_id, matrix), job_id, matrix, max(retry) as retry
			FROM v2_workflow_run_job 
			WHERE workflow_run_id = $1  AND run_attempt = $2
			GROUP BY job_id, matrix
		)
		SELECT v2_workflow_run_job.*
		FROM v2_workflow_run_job
        JOIN maxrunattemp ON 
			maxrunattemp.job_id = v2_workflow_run_job.job_id AND 
			maxrunattemp.matrix = v2_workflow_run_job.matrix AND 
			maxrunattemp.retry = v2_workflow_run_job.retry
        WHERE v2_workflow_run_job.workflow_run_id = $1 AND v2_workflow_run_job.run_attempt = $2`).Args(runID, runAttempt)
	return getAllRunJobs(ctx, db, query)
}

func UnsafeLoadAllRunJobs(ctx context.Context, db gorp.SqlExecutor) ([]sdk.V2WorkflowRunJob, error) {
	query := "SELECT * from v2_workflow_run_job"
	var runJobs []sdk.V2WorkflowRunJob
	if _, err := db.Select(&runJobs, query); err != nil {
		return nil, sdk.WithStack(err)
	}
	return runJobs, nil
}

func LoadRunJobByID(ctx context.Context, db gorp.SqlExecutor, jobRunID string) (*sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadRunJobByID")
	defer next()
	query := gorpmapping.NewQuery("SELECT * from v2_workflow_run_job WHERE id = $1").Args(jobRunID)
	return getRunJob(ctx, db, query)
}

func LoadRunJobRetries(ctx context.Context, db gorp.SqlExecutor, parentJob sdk.V2WorkflowRunJob) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadRunJobByRunIDAndID")
	defer next()
	query := gorpmapping.NewQuery(`
		SELECT * 
		FROM v2_workflow_run_job 
		WHERE workflow_run_id = $1 AND job_id = $2 AND matrix = $3 and run_attempt = $4
	`).Args(parentJob.WorkflowRunID, parentJob.JobID, parentJob.Matrix, parentJob.RunAttempt)
	return getAllRunJobs(ctx, db, query)
}

func LoadRunJobByRunIDAndID(ctx context.Context, db gorp.SqlExecutor, wrID, jobRunID string) (*sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadRunJobByRunIDAndID")
	defer next()
	query := gorpmapping.NewQuery("SELECT * from v2_workflow_run_job WHERE workflow_run_id = $1 AND id = $2").Args(wrID, jobRunID)
	return getRunJob(ctx, db, query)
}

func LoadRunJobsByJobID(ctx context.Context, db gorp.SqlExecutor, wrID string, jobID string, runAttempt int64) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadRunJobsByJobID")
	defer next()
	query := gorpmapping.NewQuery(`
		WITH maxrunattemp AS (
			SELECT DISTINCT (job_id, matrix), job_id, matrix, max(retry) as retry
			FROM v2_workflow_run_job 
			WHERE workflow_run_id = $1 AND job_id = $2 AND run_attempt = $3
			GROUP BY job_id, matrix
		)
		SELECT v2_workflow_run_job.*
		FROM v2_workflow_run_job
        JOIN maxrunattemp ON 
			maxrunattemp.job_id = v2_workflow_run_job.job_id AND 
			maxrunattemp.matrix = v2_workflow_run_job.matrix AND 
			maxrunattemp.retry = v2_workflow_run_job.retry
        WHERE v2_workflow_run_job.workflow_run_id = $1 AND v2_workflow_run_job.job_id = $2 AND v2_workflow_run_job.run_attempt = $3`).
		Args(wrID, jobID, runAttempt)
	return getAllRunJobs(ctx, db, query)
}

func LoadQueuedRunJobByModelTypeAndRegionAndModelOSArch(ctx context.Context, db gorp.SqlExecutor, regionName string, modelType string, modelOSArch []string) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadQueuedRunJobByModelTypeAndRegion")
	defer next()
	query := gorpmapping.NewQuery("SELECT * from v2_workflow_run_job WHERE status = $1 AND model_type = $2 and region = $3 and model_osarch = ANY($4) ORDER BY queued").
		Args(sdk.StatusWaiting, modelType, regionName, pq.StringArray(modelOSArch))
	return getAllRunJobs(ctx, db, query)
}

func LoadRunJobsByRunIDAndStatus(ctx context.Context, db gorp.SqlExecutor, runID string, status []string, runAttempt int64) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadRunJobsByRunIDAndStatus")
	defer next()
	query := gorpmapping.NewQuery(`
		WITH maxrunattemp AS (
			SELECT DISTINCT (job_id, matrix), job_id, matrix, max(retry) as retry
			FROM v2_workflow_run_job 
			WHERE workflow_run_id = $1  AND run_attempt = $3
			GROUP BY job_id, matrix
		)
		SELECT v2_workflow_run_job.*
		FROM v2_workflow_run_job
        JOIN maxrunattemp ON 
			maxrunattemp.job_id = v2_workflow_run_job.job_id AND 
			maxrunattemp.matrix = v2_workflow_run_job.matrix AND 
			maxrunattemp.retry = v2_workflow_run_job.retry
        WHERE v2_workflow_run_job.workflow_run_id = $1 AND v2_workflow_run_job.status = ANY($2) AND v2_workflow_run_job.run_attempt = $3`).Args(runID, pq.StringArray(status), runAttempt)
	return getAllRunJobs(ctx, db, query)
}

func LoadOldScheduledRunJob(ctx context.Context, db gorp.SqlExecutor, timeout int64) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadOldScheduledRunJob")
	defer next()
	query := gorpmapping.NewQuery(`
    SELECT *
    FROM v2_workflow_run_job
    WHERE status = $1 AND now() - scheduled > $2 * INTERVAL '1' SECOND
    LIMIT 100
    `).Args(sdk.StatusScheduling, timeout)
	return getAllRunJobs(ctx, db, query)
}

func LoadOldWaitingRunJob(ctx context.Context, db gorp.SqlExecutor, timeout int64) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.LoadOldWaitingRunJob")
	defer next()
	query := gorpmapping.NewQuery(`
    SELECT *
    FROM v2_workflow_run_job
    WHERE status = $1 AND now() - queued > $2 * INTERVAL '1' SECOND
    LIMIT 100
    `).Args(sdk.StatusWaiting, timeout)
	return getAllRunJobs(ctx, db, query)
}

func LoadDeadJobs(ctx context.Context, db gorp.SqlExecutor) ([]sdk.V2WorkflowRunJob, error) {
	query := gorpmapping.NewQuery(`
    SELECT v2_workflow_run_job.*
		FROM v2_workflow_run_job
		LEFT JOIN v2_worker ON v2_worker.run_job_id = v2_workflow_run_job.id
		WHERE v2_workflow_run_job.status = $1 AND v2_worker.id IS NULL
    ORDER BY started
    LIMIT 100
  `).Args(sdk.StatusBuilding)
	return getAllRunJobs(ctx, db, query)
}

// QueueFilters: the Allowed* fields hold the caller's scope, empty meaning everything.
type QueueFilters struct {
	AllowedProjectKeys []string
	AllowedRegions     []string
	Status             []string
	Projects           []string
	Regions            []string
	ModelTypes         []string
	Models             []string
	OSArchs            []string
	Hatcheries         []string
	Initiators         []string
	Query              string
}

func (f QueueFilters) args() map[string]interface{} {
	status := f.Status
	if len(status) == 0 {
		status = sdk.V2WorkflowRunJobQueuedStatuses
	}
	return map[string]interface{}{
		"allowed_projects": pq.StringArray(f.AllowedProjectKeys),
		"allowed_regions":  pq.StringArray(f.AllowedRegions),
		"status":           pq.StringArray(status),
		"projects":         pq.StringArray(f.Projects),
		"regions":          pq.StringArray(f.Regions),
		"model_types":      pq.StringArray(f.ModelTypes),
		"models":           pq.StringArray(f.Models),
		"osarchs":          pq.StringArray(f.OSArchs),
		"hatcheries":       pq.StringArray(f.Hatcheries),
		"initiators":       pq.StringArray(f.Initiators),
		"query":            pq.StringArray(sdk.SearchQueryLikePatterns(f.Query)),
	}
}

const queueJobInitiator = `COALESCE(initiator -> 'user' ->> 'username', initiator ->> 'vcs_username')`

const queueQueryFilters = `
	(array_length(:allowed_projects::text[], 1) IS NULL OR project_key = ANY(:allowed_projects))
	AND (array_length(:allowed_regions::text[], 1) IS NULL OR region = ANY(:allowed_regions))
	AND status = ANY(:status)
	AND (array_length(:projects::text[], 1) IS NULL OR project_key = ANY(:projects))
	AND (array_length(:regions::text[], 1) IS NULL OR region = ANY(:regions))
	AND (array_length(:model_types::text[], 1) IS NULL OR model_type = ANY(:model_types))
	AND (array_length(:models::text[], 1) IS NULL OR model = ANY(:models))
	AND (array_length(:osarchs::text[], 1) IS NULL OR model_osarch = ANY(:osarchs))
	AND (array_length(:hatcheries::text[], 1) IS NULL OR hatchery_name = ANY(:hatcheries))
	AND (array_length(:initiators::text[], 1) IS NULL OR ` + queueJobInitiator + ` = ANY(:initiators))
	AND (array_length(:query::text[], 1) IS NULL OR LOWER(` + queueQuerySearchableText + `) LIKE ALL(:query::text[]))
`

// queueQuerySearchableText: see job-queue.md §2.4. CONCAT_WS skips NULL parts.
const queueQuerySearchableText = `CONCAT_WS(' ',
		id,
		project_key,
		CONCAT(vcs_server, '/', repository, '/', workflow_name),
		CONCAT(workflow_name, '#', run_number),
		job_id,
		status,
		region,
		model_type,
		model_osarch,
		model,
		hatchery_name,
		worker_name,
		` + queueJobInitiator + `,
		concurrency ->> 'name',
		matrix
	)`

func CountQueuedRunJobs(ctx context.Context, db gorp.SqlExecutor, filters QueueFilters) (int64, error) {
	_, next := telemetry.Span(ctx, "workflow_v2.CountQueuedRunJobs")
	defer next()

	count, err := db.SelectInt(`
		SELECT COUNT(1)
		FROM v2_workflow_run_job
		WHERE `+queueQueryFilters, filters.args())
	return count, sdk.WithStack(err)
}

func SearchQueuedRunJobs(ctx context.Context, db gorp.SqlExecutor, filters QueueFilters, offset int, limit int) ([]sdk.V2WorkflowRunJob, error) {
	ctx, next := telemetry.Span(ctx, "workflow_v2.SearchQueuedRunJobs")
	defer next()

	args := filters.args()
	args["offset"] = offset
	args["limit"] = limit

	query := gorpmapping.NewQuery(`
		SELECT v2_workflow_run_job.*
		FROM v2_workflow_run_job
		WHERE ` + queueQueryFilters + `
		ORDER BY queued ASC
		OFFSET :offset LIMIT :limit
	`).Args(args)
	return getAllRunJobs(ctx, db, query)
}

type dbQueueCount struct {
	Value string `db:"value"`
	Count int64  `db:"count"`
}

// The CountQueuedRunJobsBy* functions expect the authorized scope only, see job-queue.md §1.5.
func CountQueuedRunJobsByStatus(ctx context.Context, db gorp.SqlExecutor, filters QueueFilters) ([]sdk.V2QueueCount, error) {
	_, next := telemetry.Span(ctx, "workflow_v2.CountQueuedRunJobsByStatus")
	defer next()
	return countQueuedRunJobsBy(db, "status", filters)
}

func CountQueuedRunJobsByProject(ctx context.Context, db gorp.SqlExecutor, filters QueueFilters) ([]sdk.V2QueueCount, error) {
	_, next := telemetry.Span(ctx, "workflow_v2.CountQueuedRunJobsByProject")
	defer next()
	return countQueuedRunJobsBy(db, "project_key", filters)
}

func CountQueuedRunJobsByHatchery(ctx context.Context, db gorp.SqlExecutor, filters QueueFilters) ([]sdk.V2QueueCount, error) {
	_, next := telemetry.Span(ctx, "workflow_v2.CountQueuedRunJobsByHatchery")
	defer next()
	return countQueuedRunJobsBy(db, "hatchery_name", filters)
}

func CountQueuedRunJobsByRegion(ctx context.Context, db gorp.SqlExecutor, filters QueueFilters) ([]sdk.V2QueueCount, error) {
	_, next := telemetry.Span(ctx, "workflow_v2.CountQueuedRunJobsByRegion")
	defer next()
	return countQueuedRunJobsBy(db, "region", filters)
}

// column is concatenated into the query: only pass constant column names.
func countQueuedRunJobsBy(db gorp.SqlExecutor, column string, filters QueueFilters) ([]sdk.V2QueueCount, error) {
	var rows []dbQueueCount
	if _, err := db.Select(&rows, `
		SELECT `+column+` AS "value", COUNT(1) AS "count"
		FROM v2_workflow_run_job
		WHERE `+queueQueryFilters+`
		GROUP BY `+column+`
		ORDER BY COUNT(1) DESC, `+column+` ASC
	`, filters.args()); err != nil {
		return nil, sdk.WithStack(err)
	}

	counts := make([]sdk.V2QueueCount, 0, len(rows))
	for _, r := range rows {
		if r.Value == "" {
			continue
		}
		counts = append(counts, sdk.V2QueueCount{Value: r.Value, Count: r.Count})
	}
	return counts, nil
}

type QueueFilterValues struct {
	Key    string         `db:"key"`
	Values pq.StringArray `db:"values"`
}

// LoadQueueFilterValues expects the authorized scope only, see job-queue.md §2.2.
func LoadQueueFilterValues(ctx context.Context, db gorp.SqlExecutor, filters QueueFilters) ([]QueueFilterValues, error) {
	_, next := telemetry.Span(ctx, "workflow_v2.LoadQueueFilterValues")
	defer next()

	var values []QueueFilterValues
	if _, err := db.Select(&values, `
		WITH queue AS (
			SELECT
				project_key,
				region,
				model_osarch,
				model,
				hatchery_name,
				`+queueJobInitiator+` AS initiator
			FROM v2_workflow_run_job
			WHERE `+queueQueryFilters+`
		)
		SELECT 'project' AS "key", ARRAY(SELECT DISTINCT project_key FROM queue WHERE project_key <> '' ORDER BY 1) AS "values"
		UNION ALL SELECT 'region', ARRAY(SELECT DISTINCT region FROM queue WHERE region <> '' ORDER BY 1)
		UNION ALL SELECT 'osArch', ARRAY(SELECT DISTINCT model_osarch FROM queue WHERE model_osarch <> '' ORDER BY 1)
		UNION ALL SELECT 'model', ARRAY(SELECT DISTINCT model FROM queue WHERE model <> '' ORDER BY 1)
		UNION ALL SELECT 'hatchery', ARRAY(SELECT DISTINCT hatchery_name FROM queue WHERE hatchery_name <> '' ORDER BY 1)
		UNION ALL SELECT 'initiator', ARRAY(SELECT DISTINCT initiator FROM queue WHERE initiator IS NOT NULL AND initiator <> '' ORDER BY 1)
	`, filters.args()); err != nil {
		return nil, sdk.WithStack(err)
	}
	return values, nil
}
