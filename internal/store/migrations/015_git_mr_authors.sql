-- +goose Up
-- An MR can arrive before its author first signs in. Only a failed attempt
-- may lack a local user. A successful retry fills in the author and receipt.
ALTER TABLE git_import_results
 ALTER COLUMN author_id DROP NOT NULL,
 ADD CONSTRAINT git_receipt_requires_author CHECK (receipt IS NULL OR author_id IS NOT NULL);

-- /api/me and /api/git/imports look up the signed-in user's issuers.
CREATE INDEX identities_by_user ON identities(user_id);

-- +goose Down
-- Resolve unassigned attempts before rolling back. Never invent an owner.
ALTER TABLE git_import_results
 ALTER COLUMN author_id SET NOT NULL,
 DROP CONSTRAINT git_receipt_requires_author;
DROP INDEX identities_by_user;
