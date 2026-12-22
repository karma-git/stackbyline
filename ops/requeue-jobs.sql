-- Stop all old dispatchers and workers before a planned driver change.
-- Leave delayed retries, attempts and terminal jobs untouched.
DO $$
BEGIN
 IF EXISTS (SELECT FROM editorial_jobs j JOIN job_outbox o ON j.id=o.job_id
            WHERE j.state='queued' AND (j.lease_until>now() OR o.publishing_until>now())) THEN
  RAISE EXCEPTION 'Job leases are still active. Stop workers and wait for expiry.';
 END IF;
 UPDATE job_outbox SET sent_at=NULL, publishing_until=NULL, send_epoch=send_epoch+1
  WHERE job_id IN (SELECT id FROM editorial_jobs WHERE state='queued');
END $$;
