-- +goose Up
CREATE TABLE avatars (
 user_id bigint PRIMARY KEY REFERENCES users ON DELETE CASCADE,
 path text NOT NULL UNIQUE,
 jpeg bytea NOT NULL CHECK (octet_length(jpeg) BETWEEN 1 AND 131072)
);
-- +goose Down
DROP TABLE avatars;
