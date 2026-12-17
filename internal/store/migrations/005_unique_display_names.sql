-- +goose Up
-- PostgreSQL 18, UTF8. Fold case independently of the server locale.
CREATE UNIQUE INDEX users_display_name_key ON users
 ((normalize(casefold(normalize(btrim(name)) COLLATE pg_unicode_fast)) COLLATE "C"));

-- +goose Down
DROP INDEX users_display_name_key;
