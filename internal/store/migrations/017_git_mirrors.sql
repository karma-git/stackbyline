-- +goose Up
-- OIDC suggestions are private. Only an explicit selection is usable in Git.
CREATE TABLE git_profiles (
 user_id bigint NOT NULL REFERENCES users, issuer text NOT NULL,
 preferred_login text NOT NULL DEFAULT '', verified_emails text[] NOT NULL DEFAULT '{}',
 login text NOT NULL DEFAULT '', email text NOT NULL DEFAULT '',
 PRIMARY KEY(user_id,issuer),
 CHECK(email='' OR (login<>'' AND email=ANY(verified_emails)))
);
CREATE UNIQUE INDEX git_login ON git_profiles(issuer,lower(login)) WHERE login<>'';
CREATE VIEW git_mirror_authors AS
 SELECT p.user_id,p.issuer,p.login,p.email,u.name FROM git_profiles p JOIN users u ON u.id=p.user_id
 WHERE p.email<>'' AND u.name<>'' AND u.name=btrim(u.name) AND octet_length(u.name)<=256
 AND u.name !~ '[<>[:cntrl:]]'
 AND EXISTS(SELECT FROM identities i WHERE i.issuer=p.issuer AND i.user_id=p.user_id);

-- The opaque target includes the connection ID, installation, project, branch
-- and directory. Neither the GitLab token nor an email is part of a job.
CREATE TABLE git_mirror_bindings (
 target text NOT NULL, article_id bigint NOT NULL, event bigint NOT NULL DEFAULT 1,
 published_version integer NOT NULL,
 path text, owned boolean NOT NULL DEFAULT false,
 expected_sha text NOT NULL DEFAULT '', expected_event bigint, push_until timestamptz,
 PRIMARY KEY(target,article_id), UNIQUE(target,path),
 FOREIGN KEY(article_id,published_version) REFERENCES article_revisions,
 CHECK(NOT owned OR path IS NOT NULL)
);
CREATE INDEX mirror_article ON git_mirror_bindings(article_id);

ALTER TABLE editorial_jobs
 DROP CONSTRAINT editorial_jobs_state_check,
 DROP CONSTRAINT editorial_jobs_article_id_version_kind_lang_profile_key,
 ADD COLUMN mirror_target text,
 ADD COLUMN mirror_event bigint,
 ADD COLUMN mirror_action text,
 ADD COLUMN mirror_actor bigint REFERENCES users,
 ADD COLUMN mirror_sha text,
 ADD FOREIGN KEY(mirror_target,article_id) REFERENCES git_mirror_bindings,
 ADD CONSTRAINT editorial_jobs_state_check CHECK(state IN ('queued','ready','failed') OR (kind='mirror' AND state='cancelled')),
 ADD CHECK(kind<>'mirror' OR (mirror_target IS NOT NULL AND mirror_event IS NOT NULL
   AND mirror_actor IS NOT NULL AND mirror_action IS NOT NULL
   AND mirror_action IN ('Publish','Update','Unpublish','Archive'))),
 ADD UNIQUE(mirror_target,article_id,mirror_event);
CREATE UNIQUE INDEX generation_job ON editorial_jobs(article_id,version,kind,lang,profile) WHERE kind<>'mirror';
CREATE INDEX outstanding_mirrors ON editorial_jobs(mirror_target,article_id,mirror_event)
 WHERE kind='mirror' AND state IN ('queued','failed');

-- +goose Down
DELETE FROM job_outbox WHERE job_id IN (SELECT id FROM editorial_jobs WHERE kind='mirror');
DELETE FROM editorial_jobs WHERE kind='mirror';
DROP INDEX generation_job;
ALTER TABLE editorial_jobs
 DROP COLUMN mirror_target, DROP COLUMN mirror_event, DROP COLUMN mirror_action,
 DROP COLUMN mirror_actor, DROP COLUMN mirror_sha,
 ADD UNIQUE(article_id,version,kind,lang,profile);
ALTER TABLE editorial_jobs DROP CONSTRAINT editorial_jobs_state_check;
ALTER TABLE editorial_jobs ADD CHECK(state IN ('queued','ready','failed'));
DROP TABLE git_mirror_bindings;
DROP VIEW git_mirror_authors;
DROP TABLE git_profiles;
