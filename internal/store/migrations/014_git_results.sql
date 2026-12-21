-- +goose Up
-- git_imports remains the success-only cursor used for ancestry checks.
-- A failed attempt can become a receipt, never the other way round.
CREATE TABLE git_import_results (
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 source text NOT NULL,
 path text NOT NULL,
 sha text NOT NULL,
 request_number bigint NOT NULL,
 author_id bigint NOT NULL,
 status text NOT NULL,
 code text NOT NULL DEFAULT '',
 line integer NOT NULL DEFAULT 0,
 col integer NOT NULL DEFAULT 0,
 receipt bigint REFERENCES git_imports(seq),
 updated_at timestamptz DEFAULT now(),
 UNIQUE(source, path, sha)
);
CREATE INDEX git_results_by_source ON git_import_results(source, author_id, seq DESC);

-- Earlier successful imports have a version but no attempt timestamp for
-- unchanged files. Keep those dates unknown instead of using migration time.
INSERT INTO git_import_results(source,path,sha,request_number,author_id,status,receipt,updated_at)
SELECT i.source, i.path, i.sha, i.request_number, r.editor_id,
 CASE WHEN r.document->'git'->>'sha'=i.sha THEN 'published' ELSE 'unchanged' END,
 i.seq, CASE WHEN r.document->'git'->>'sha'=i.sha THEN r.created_at END
FROM git_imports i JOIN article_revisions r ON (r.article_id,r.version)=(i.article_id,i.version)
ORDER BY i.seq;

-- +goose Down
DROP TABLE git_import_results;
