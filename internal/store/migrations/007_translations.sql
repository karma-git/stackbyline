-- +goose Up
-- The live article remains readable while its author edits another immutable revision.
ALTER TABLE articles ADD COLUMN pending_version integer, ADD COLUMN english_version integer,
 ADD CHECK(pending_version IS NULL OR (status IN ('published','archived') AND pending_version>version));

CREATE TABLE editorial_jobs (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 article_id bigint NOT NULL, version integer NOT NULL,
 kind text NOT NULL, lang text NOT NULL, profile text NOT NULL DEFAULT '',
 state text NOT NULL DEFAULT 'queued' CHECK(state IN ('queued','ready','failed')),
 attempts integer NOT NULL DEFAULT 0, error text NOT NULL DEFAULT '',
 queued_at timestamptz NOT NULL DEFAULT now(),
 FOREIGN KEY(article_id,version) REFERENCES article_revisions,
 UNIQUE(article_id,version,kind,lang,profile)
);
CREATE INDEX queued_jobs ON editorial_jobs(queued_at) WHERE state='queued';
CREATE TABLE job_outbox (
 job_id bigint PRIMARY KEY REFERENCES editorial_jobs, sent_at timestamptz
);
CREATE INDEX unsent_jobs ON job_outbox(job_id) WHERE sent_at IS NULL;

CREATE TABLE translations (
 article_id bigint, version integer,
 title text NOT NULL, description text NOT NULL, body_md text NOT NULL, body_html text NOT NULL,
 search tsvector GENERATED ALWAYS AS (
  setweight(to_tsvector('simple',title),'A') ||
  setweight(to_tsvector('simple',description),'B') ||
  setweight(to_tsvector('simple',body_md),'C')) STORED,
 PRIMARY KEY(article_id,version), FOREIGN KEY(article_id,version) REFERENCES article_revisions
);
CREATE INDEX translation_search ON translations USING gin(search);
ALTER TABLE articles ADD FOREIGN KEY(id,english_version) REFERENCES translations,
 ADD FOREIGN KEY(id,pending_version) REFERENCES article_revisions DEFERRABLE INITIALLY DEFERRED;
-- +goose Down
ALTER TABLE articles DROP COLUMN pending_version, DROP COLUMN english_version;
DROP TABLE translations,job_outbox,editorial_jobs;
