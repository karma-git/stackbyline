-- +goose Up
ALTER TABLE installation ADD COLUMN okta_issuer text NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE installation DROP COLUMN okta_issuer;
