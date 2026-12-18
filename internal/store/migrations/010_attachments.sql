-- +goose Up
ALTER TABLE assets ADD COLUMN bytes bigint NOT NULL DEFAULT 0 CHECK (bytes >= 0),
    ADD COLUMN in_r2 boolean NOT NULL DEFAULT false;
CREATE INDEX assets_by_owner ON assets (owner_id);
ALTER TABLE speech_tracks ADD COLUMN in_r2 boolean NOT NULL DEFAULT false;

-- +goose Down
ALTER TABLE speech_tracks DROP COLUMN in_r2;
DROP INDEX assets_by_owner;
ALTER TABLE assets DROP COLUMN in_r2, DROP COLUMN bytes;
