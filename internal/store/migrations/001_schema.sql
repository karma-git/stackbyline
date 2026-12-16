-- +goose Up
CREATE TABLE users (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 name text NOT NULL, bio text NOT NULL DEFAULT '',
 role text NOT NULL CHECK (role IN ('admin','author','member'))
);
CREATE TABLE identities (
 issuer text NOT NULL, subject text NOT NULL,
 user_id bigint NOT NULL REFERENCES users, PRIMARY KEY(issuer,subject)
);
CREATE TABLE sessions (
 hash text PRIMARY KEY, user_id bigint NOT NULL REFERENCES users,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '7 days'
);
CREATE INDEX session_expiry ON sessions(expires_at);
CREATE TABLE login_attempts (
 hash text PRIMARY KEY, nonce text NOT NULL, verifier text NOT NULL,
 expires_at timestamptz NOT NULL DEFAULT now()+interval '10 minutes'
);
CREATE TABLE articles (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 slug text NOT NULL UNIQUE, author_id bigint NOT NULL REFERENCES users,
 title text NOT NULL, description text NOT NULL, tags text[] NOT NULL,
 body_md text NOT NULL, body_html text NOT NULL, version integer NOT NULL DEFAULT 1,
 status text NOT NULL CHECK (status IN ('draft','published','archived')),
 published_at timestamptz, updated_at timestamptz NOT NULL DEFAULT now(),
 search tsvector NOT NULL,
 CHECK (status <> 'published' OR published_at IS NOT NULL)
);
CREATE INDEX feed ON articles(published_at DESC,id DESC) WHERE status='published';
CREATE INDEX by_author ON articles(author_id,updated_at DESC);
CREATE INDEX search_idx ON articles USING gin(search) WHERE status='published';
CREATE INDEX topic_idx ON articles USING gin(tags);
-- +goose StatementBegin
CREATE FUNCTION index_article() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 NEW.search := setweight(to_tsvector('simple',NEW.title),'A')
 || setweight(to_tsvector('simple',array_to_string(NEW.tags,' ')),'A')
 || setweight(to_tsvector('simple',NEW.description),'B')
 || setweight(to_tsvector('simple',NEW.body_md),'C');
 RETURN NEW;
END $$;
-- +goose StatementEnd
CREATE TRIGGER article_index BEFORE INSERT OR UPDATE ON articles FOR EACH ROW EXECUTE FUNCTION index_article();

CREATE TABLE article_revisions (
 article_id bigint REFERENCES articles, version int, editor_id bigint NOT NULL REFERENCES users,
 document jsonb NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(article_id, version)
);
CREATE TABLE assets (
 id text PRIMARY KEY, owner_id bigint NOT NULL REFERENCES users, mime text NOT NULL
);
CREATE TABLE article_assets (
 article_id bigint REFERENCES articles, asset_id text REFERENCES assets,
 PRIMARY KEY(article_id, asset_id)
);
CREATE INDEX linked_assets ON article_assets(asset_id);
CREATE TABLE comments (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, article_id bigint NOT NULL REFERENCES articles,
 author_id bigint NOT NULL REFERENCES users, body text NOT NULL,
 created_at timestamptz NOT NULL DEFAULT now(), hidden boolean NOT NULL DEFAULT false
);
CREATE INDEX discussion ON comments(article_id,id);
CREATE TABLE votes (
 article_id bigint REFERENCES articles, user_id bigint REFERENCES users, PRIMARY KEY(article_id,user_id)
);
CREATE TABLE bookmarks (
 article_id bigint REFERENCES articles, user_id bigint REFERENCES users, PRIMARY KEY(article_id,user_id)
);
CREATE INDEX saved ON bookmarks(user_id);
CREATE TABLE author_follows (
 follower bigint REFERENCES users, author bigint REFERENCES users, PRIMARY KEY(follower,author), CHECK(follower<>author)
);
CREATE TABLE tag_follows (
 follower bigint REFERENCES users, tag text, PRIMARY KEY(follower,tag)
);
CREATE TABLE endorsements (
 endorser bigint REFERENCES users, recipient bigint REFERENCES users, tag text,
 PRIMARY KEY(endorser,recipient,tag), CHECK(endorser<>recipient)
);
CREATE TABLE reputation_events (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, voter bigint NOT NULL REFERENCES users,
 article_id bigint NOT NULL REFERENCES articles, delta int NOT NULL CHECK(delta IN (-1,1)),
 at timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX article_events ON reputation_events(article_id);
CREATE TABLE moderation_actions (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY, actor bigint NOT NULL REFERENCES users,
 action text NOT NULL, target bigint NOT NULL, at timestamptz NOT NULL DEFAULT now()
);

-- +goose Down
DROP TABLE moderation_actions, reputation_events, endorsements, tag_follows, author_follows, bookmarks,
 votes, comments, article_assets, assets, article_revisions, articles, login_attempts, sessions, identities, users;
DROP FUNCTION index_article();
