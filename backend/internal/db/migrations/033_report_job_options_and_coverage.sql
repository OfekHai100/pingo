-- Migration 033: report job option persistence and coverage metadata.
-- These flags were accepted by the create/preview APIs but were not stored on
-- report_jobs, so generated jobs could differ from preview and reruns lost
-- options. Defaults preserve the previous worker behavior for existing jobs.

ALTER TABLE report_jobs
    ADD COLUMN IF NOT EXISTS include_comparison  BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS include_baseline    BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS include_raw_samples BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS critical_only       BOOLEAN NOT NULL DEFAULT FALSE,
    ADD COLUMN IF NOT EXISTS exclude_muted       BOOLEAN NOT NULL DEFAULT FALSE;

UPDATE report_jobs
SET coverage = analysis->'coverage_summary'
WHERE coverage IS NULL
  AND analysis IS NOT NULL
  AND analysis ? 'coverage_summary';

-- Older workers used status='partial' both for an actually partial period and
-- for complete periods with low data coverage. Job status should describe the
-- lifecycle; low coverage remains visible through report_jobs.coverage.
UPDATE report_jobs
SET status = 'complete'
WHERE status = 'partial'
  AND analysis IS NOT NULL
  AND analysis->>'period_class' = 'complete';
