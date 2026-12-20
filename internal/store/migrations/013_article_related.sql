-- +goose Up
-- Only index the active version. A pending working copy stays in article_revisions.
ALTER TABLE articles ADD COLUMN related jsonb;
CREATE INDEX articles_related ON articles USING gin (related jsonb_path_ops)
 WHERE related IS NOT NULL;

-- +goose Down
DROP INDEX articles_related;
ALTER TABLE articles DROP COLUMN related;
