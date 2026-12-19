-- +goose Up
ALTER TABLE articles ADD COLUMN git_source jsonb,
 ADD CHECK (git_source IS NULL OR (body_md='' AND body_html='' AND pending_version IS NULL AND status<>'draft'));

-- A Git import supplies the weighted search vector directly. Preserve it when
-- approving translations or moderating an article without its Markdown.
DROP TRIGGER article_index ON articles;
CREATE TRIGGER article_index BEFORE INSERT OR UPDATE ON articles
 FOR EACH ROW WHEN (NEW.git_source IS NULL) EXECUTE FUNCTION index_article();

CREATE TABLE git_imports (
 seq bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 source text NOT NULL,
 path text NOT NULL,
 sha text NOT NULL,
 request_number bigint NOT NULL,
 article_id bigint NOT NULL,
 version integer NOT NULL,
 FOREIGN KEY(article_id, version) REFERENCES article_revisions,
 UNIQUE(source, path, sha)
);
CREATE INDEX git_latest ON git_imports(source,path,seq DESC);

-- +goose Down
-- Refuse to discard the only pointers to existing originals.
-- +goose StatementBegin
DO $$ BEGIN
 IF EXISTS (SELECT FROM articles WHERE git_source IS NOT NULL) THEN
  RAISE EXCEPTION 'Migrate Git articles before rolling back Git publishing';
 END IF;
END $$;
-- +goose StatementEnd
DROP TABLE git_imports;
DROP TRIGGER article_index ON articles;
ALTER TABLE articles DROP COLUMN git_source;
CREATE TRIGGER article_index BEFORE INSERT OR UPDATE ON articles FOR EACH ROW EXECUTE FUNCTION index_article();
