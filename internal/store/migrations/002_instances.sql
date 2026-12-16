-- +goose Up
CREATE TABLE installation (
 singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton),
 mode text NOT NULL CHECK(mode IN ('corporate','demo','public')),
 issuer text NOT NULL
);
-- Existing installations predate the public mode. Never infer public access from an env change.
INSERT INTO installation(mode,issuer)
 SELECT CASE WHEN EXISTS(SELECT FROM identities WHERE issuer='demo') THEN 'demo' ELSE 'corporate' END,
 COALESCE((SELECT issuer FROM identities LIMIT 1),'')
 WHERE EXISTS(SELECT FROM users);

CREATE TABLE post_limits(
 user_id bigint REFERENCES users, window_start timestamptz NOT NULL,
 requests integer NOT NULL, PRIMARY KEY(user_id)
);
-- +goose Down
DROP TABLE post_limits, installation;
