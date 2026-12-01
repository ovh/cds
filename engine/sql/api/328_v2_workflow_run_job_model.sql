-- +migrate Up

-- Denormalized out of the yaml job definition to be filterable; the default spares reads a NULL.
ALTER TABLE v2_workflow_run_job ADD COLUMN "model" TEXT NOT NULL DEFAULT '';

-- +migrate Down
ALTER TABLE v2_workflow_run_job DROP COLUMN "model";
