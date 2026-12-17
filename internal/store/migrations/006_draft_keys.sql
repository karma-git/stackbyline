-- +goose Up
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scope_check,
 ADD CONSTRAINT api_tokens_scope_check CHECK(scope IN ('read','draft','publish'));
CREATE TABLE draft_requests (
 author_id bigint REFERENCES users, key_hash text, fingerprint text NOT NULL,
 article_id bigint REFERENCES articles, PRIMARY KEY(author_id,key_hash)
);
-- +goose Down
DROP TABLE draft_requests;
DELETE FROM api_tokens WHERE scope='draft';
ALTER TABLE api_tokens DROP CONSTRAINT api_tokens_scope_check,
 ADD CONSTRAINT api_tokens_scope_check CHECK(scope IN ('read','publish'));
