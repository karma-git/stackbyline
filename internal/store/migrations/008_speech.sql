-- +goose Up
CREATE TABLE speech_tracks (
 job_id bigint PRIMARY KEY REFERENCES editorial_jobs,
 asset text NOT NULL UNIQUE CHECK(asset ~ '^[0-9a-f]{64}$')
);
-- +goose Down
DROP TABLE speech_tracks;
