-- +migrate Up

-- A job run copied by a restart keeps the job run that ran; the default spares reads a NULL.
ALTER TABLE v2_workflow_run_job ADD COLUMN "origin_run_job_id" VARCHAR(36) NOT NULL DEFAULT '';

-- +migrate Down
ALTER TABLE v2_workflow_run_job DROP COLUMN "origin_run_job_id";
