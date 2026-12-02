-- +migrate Up

-- Grouping fields are copied from the run job so that aggregations never read its wide rows.
CREATE TABLE "v2_job_resource_report" (
  "run_job_id"             uuid PRIMARY KEY,
  "workflow_run_id"        uuid NOT NULL,
  "project_key"            VARCHAR(255) NOT NULL,
  "vcs_server"             VARCHAR(255) NOT NULL DEFAULT '',
  "repository"             VARCHAR(255) NOT NULL DEFAULT '',
  "workflow_name"          VARCHAR(255) NOT NULL DEFAULT '',
  "run_number"             BIGINT NOT NULL DEFAULT 0,
  "job_id"                 VARCHAR(255) NOT NULL DEFAULT '',
  "region"                 VARCHAR(255) NOT NULL DEFAULT '',
  "model_type"             VARCHAR(255) NOT NULL DEFAULT '',
  "hatchery_name"          VARCHAR(512) NOT NULL DEFAULT '',
  "flavor"                 VARCHAR(255) NOT NULL DEFAULT '',
  "created"                TIMESTAMP WITH TIME ZONE NOT NULL DEFAULT NOW(),
  "started"                TIMESTAMP WITH TIME ZONE,
  "ended"                  TIMESTAMP WITH TIME ZONE,
  "allocation"             JSONB NOT NULL DEFAULT '{}',
  "usage"                  JSONB,
  "usage_updated"          TIMESTAMP WITH TIME ZONE,
  "end_reason"             VARCHAR(255) NOT NULL DEFAULT '',
  "core_seconds_allocated" DOUBLE PRECISION NOT NULL DEFAULT 0,
  "core_seconds_used"      DOUBLE PRECISION NOT NULL DEFAULT 0,
  "memory_seconds_allocated" DOUBLE PRECISION NOT NULL DEFAULT 0,
  "memory_seconds_unused"  DOUBLE PRECISION NOT NULL DEFAULT 0,
  "cpu_ratio"              DOUBLE PRECISION,
  "memory_ratio"           DOUBLE PRECISION,
  "oom_kills"              BIGINT NOT NULL DEFAULT 0,
  "verdict"                VARCHAR(50) NOT NULL DEFAULT '',
  "finalized"              BOOLEAN NOT NULL DEFAULT FALSE
);
-- The primary key indexes run_job_id already.
ALTER TABLE "v2_job_resource_report" ADD CONSTRAINT "FK_v2_job_resource_report_run_job"
  FOREIGN KEY ("run_job_id") REFERENCES "v2_workflow_run_job" ("id") ON DELETE CASCADE;
SELECT create_index('v2_job_resource_report', 'idx_v2_job_resource_report_project_ended', 'project_key,ended');
SELECT create_index('v2_job_resource_report', 'idx_v2_job_resource_report_ended', 'ended');
CREATE INDEX "idx_v2_job_resource_report_not_finalized" ON "v2_job_resource_report" ("created") WHERE NOT "finalized";

-- +migrate Down
DROP TABLE "v2_job_resource_report";
