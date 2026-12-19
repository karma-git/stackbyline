-- +goose Up
-- 011 left the name of its multi-column CHECK to PostgreSQL. Identify it by
-- git_source instead of relying on the numbering of unrelated article checks.
-- +goose StatementBegin
DO $$
DECLARE old_check name;
BEGIN
 SELECT c.conname INTO STRICT old_check
 FROM pg_constraint c JOIN pg_attribute a
 ON a.attrelid=c.conrelid AND a.attnum=ANY(c.conkey)
 WHERE c.conrelid='articles'::regclass AND c.contype='c' AND a.attname='git_source';
 EXECUTE format('ALTER TABLE articles DROP CONSTRAINT %I',old_check);
END $$;
-- +goose StatementEnd

-- Existing rows can have empty HTML until the operator runs -backfill-git-html.
ALTER TABLE articles ADD CONSTRAINT articles_git_content CHECK (
 git_source IS NULL OR (body_md='' AND pending_version IS NULL AND status<>'draft')
);

-- +goose Down
-- Refuse to discard published HTML when rolling back to the pointer-only schema.
ALTER TABLE articles DROP CONSTRAINT articles_git_content,
 ADD CHECK (git_source IS NULL OR (body_md='' AND body_html='' AND pending_version IS NULL AND status<>'draft'));
