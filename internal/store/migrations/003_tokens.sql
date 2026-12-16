-- +goose Up
CREATE TABLE api_tokens (
 id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 hash text NOT NULL UNIQUE, user_id bigint NOT NULL REFERENCES users,
 scope text NOT NULL CHECK(scope IN ('read','publish')),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '30 days'
);
CREATE INDEX tokens_owner ON api_tokens(user_id);
-- +goose Down
DROP TABLE api_tokens;
