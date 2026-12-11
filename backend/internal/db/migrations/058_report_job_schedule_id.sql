-- Migration 058: report_jobs.schedule_id
-- Links a report_job back to the schedule that fired it, so the UI can show
-- a "מתוזמן" (scheduled) badge in the report library. NULL means the job was
-- created manually via the report builder. ON DELETE SET NULL: deleting a
-- schedule must not delete or orphan-break jobs it already produced.

ALTER TABLE report_jobs
    ADD COLUMN IF NOT EXISTS schedule_id UUID REFERENCES report_schedules(id) ON DELETE SET NULL;

CREATE INDEX IF NOT EXISTS report_jobs_schedule_idx
    ON report_jobs(schedule_id)
    WHERE schedule_id IS NOT NULL;
