-- +goose Up
-- Existing jobs keep their IDs, attempt counts, results and delivery receipts.
ALTER TABLE editorial_jobs
 ADD COLUMN next_attempt_at timestamptz NOT NULL DEFAULT now(),
 ADD COLUMN lease_id bigint NOT NULL DEFAULT 0,
 ADD COLUMN lease_until timestamptz;
UPDATE editorial_jobs SET next_attempt_at=queued_at WHERE state='queued';
CREATE INDEX due_jobs ON editorial_jobs(next_attempt_at,id) WHERE state='queued';

-- A dispatcher can lose a publish acknowledgement independently of the worker.
ALTER TABLE job_outbox
 ADD COLUMN send_epoch bigint NOT NULL DEFAULT 0,
 ADD COLUMN publishing_until timestamptz;

-- Counters live in the database so a separate web process sees worker activity.
CREATE TABLE job_queue_stats (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 expired_leases bigint NOT NULL DEFAULT 0,
 delivery_errors bigint NOT NULL DEFAULT 0,
 completed_jobs bigint NOT NULL DEFAULT 0,
 completion_seconds double precision NOT NULL DEFAULT 0
);
INSERT INTO job_queue_stats DEFAULT VALUES;

-- +goose Down
-- Older dispatchers rely on an unsent record to resume queued work.
UPDATE job_outbox SET sent_at=NULL
 WHERE job_id IN (SELECT id FROM editorial_jobs WHERE state='queued');
DROP TABLE job_queue_stats;
ALTER TABLE job_outbox DROP COLUMN publishing_until, DROP COLUMN send_epoch;
ALTER TABLE editorial_jobs DROP COLUMN next_attempt_at, DROP COLUMN lease_id, DROP COLUMN lease_until;
