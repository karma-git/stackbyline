-- +goose Up
-- Existing rows have NULL language until the Markdown-aware local backfill.
-- Imports carry their own language in the pinned Git reference.
ALTER TABLE articles ADD COLUMN language text CHECK(language IN ('ru','en','und'));
ALTER TABLE articles ALTER COLUMN language SET DEFAULT 'und';
CREATE INDEX articles_missing_language ON articles(id) WHERE language IS NULL;

-- Immutable candidates allow a new draft and an older approved text to
-- coexist, even when both refer to the same source revision.
ALTER TABLE translations
 ADD COLUMN id bigint GENERATED ALWAYS AS IDENTITY,
 ADD COLUMN language text NOT NULL DEFAULT 'en' CHECK(language IN ('ru','en')),
 ADD COLUMN editor_id bigint REFERENCES users,
 ADD UNIQUE(article_id,version,language,id);
CREATE TABLE translation_publications (
 article_id bigint NOT NULL, version integer NOT NULL,
 language text NOT NULL, translation_id bigint NOT NULL,
 PRIMARY KEY (article_id,language),
 FOREIGN KEY (article_id,version,language,translation_id)
   REFERENCES translations(article_id,version,language,id)
);
INSERT INTO translation_publications(article_id,version,language,translation_id)
 SELECT a.id,t.version,'en',t.id FROM articles a
 JOIN translations t ON t.article_id=a.id AND t.version=a.english_version;
ALTER TABLE articles DROP COLUMN english_version;
ALTER TABLE translations DROP CONSTRAINT translations_pkey, ADD PRIMARY KEY(id);
ALTER TABLE translations ALTER COLUMN language DROP DEFAULT;

-- A replacement translation needs its own narration. Existing English
-- recordings were all translations, including tracks for stale revisions.
ALTER TABLE editorial_jobs
 ADD COLUMN translation_id bigint,
 ADD FOREIGN KEY(article_id,version,lang,translation_id)
   REFERENCES translations(article_id,version,language,id),
 ADD CHECK(translation_id IS NULL OR kind='speech'),
 DROP CONSTRAINT editorial_jobs_state_check,
 ADD CONSTRAINT editorial_jobs_state_check CHECK(state IN ('queued','ready','failed')
   OR (kind IN ('mirror','translation') AND state='cancelled'));
UPDATE editorial_jobs j SET translation_id=t.id FROM translations t
 WHERE j.kind='speech' AND j.lang='en' AND j.article_id=t.article_id AND j.version=t.version;
DROP INDEX generation_job;
CREATE UNIQUE INDEX generation_job ON editorial_jobs(article_id,version,kind,lang,profile,translation_id)
 NULLS NOT DISTINCT WHERE kind<>'mirror';

-- +goose Down
-- +goose StatementBegin
DO $$
BEGIN
 IF EXISTS(SELECT FROM translations WHERE language<>'en' OR editor_id IS NOT NULL)
   OR EXISTS(SELECT FROM editorial_jobs WHERE (kind='translation' AND (lang<>'en' OR state='cancelled'))
     OR (kind='speech' AND lang='en' AND translation_id IS NULL)) THEN
  RAISE EXCEPTION 'This database has new translation data. Restore a pre-upgrade backup.';
 END IF;
END $$;
-- +goose StatementEnd
DROP INDEX generation_job;
CREATE UNIQUE INDEX generation_job ON editorial_jobs(article_id,version,kind,lang,profile) WHERE kind<>'mirror';
ALTER TABLE editorial_jobs DROP COLUMN translation_id, DROP CONSTRAINT editorial_jobs_state_check,
 ADD CONSTRAINT editorial_jobs_state_check CHECK(state IN ('queued','ready','failed') OR (kind='mirror' AND state='cancelled'));
ALTER TABLE articles ADD COLUMN english_version integer;
UPDATE articles a SET english_version=p.version FROM translation_publications p WHERE a.id=p.article_id;
DROP TABLE translation_publications;
ALTER TABLE translations DROP COLUMN id, DROP COLUMN language, DROP COLUMN editor_id, ADD PRIMARY KEY(article_id,version);
ALTER TABLE articles ADD FOREIGN KEY(id,english_version) REFERENCES translations, DROP COLUMN language;
