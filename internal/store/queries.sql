-- name: SessionUser :one
SELECT u.* FROM sessions s JOIN users u ON u.id=s.user_id WHERE s.hash=$1 AND s.expires_at>now();

-- name: StartSession :exec
INSERT INTO sessions(hash,user_id) VALUES ($1,$2);

-- name: RevokeSession :exec
DELETE FROM sessions WHERE hash=$1;

-- name: StartLogin :exec
INSERT INTO login_attempts(hash,nonce,verifier) VALUES ($1,$2,$3);

-- name: FinishLogin :one
DELETE FROM login_attempts WHERE hash=$1 AND expires_at>now() RETURNING nonce, verifier;

-- name: IdentityUser :one
SELECT user_id FROM identities WHERE issuer=$1 AND subject=$2;

-- name: AddUser :one
INSERT INTO users(name,role) VALUES($1,$2) RETURNING id;

-- name: LinkIdentity :exec
INSERT INTO identities(issuer,subject,user_id) VALUES($1,$2,$3);

-- name: GetUser :one
SELECT * FROM users WHERE id=$1;

-- name: UpdateBio :exec
UPDATE users SET bio=$2 WHERE id=$1;

-- name: Audit :exec
INSERT INTO moderation_actions(actor,action,target) VALUES($1,$2,$3);
