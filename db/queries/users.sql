-- name: CreateUser :one
INSERT INTO users (username, email, phone_number, password_hash, notification_channel)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users WHERE id = $1;

-- name: GetUserByLogin :one
-- An email match wins, so nobody can take over another account's email login
-- by registering it as a username.
SELECT * FROM users
WHERE username = sqlc.arg(login)::text OR email = sqlc.arg(login)::text
ORDER BY COALESCE(email = sqlc.arg(login)::text, false) DESC
LIMIT 1;

-- name: UpdateUser :one
UPDATE users
SET username             = COALESCE(sqlc.narg(username), username),
    email                = CASE WHEN sqlc.arg(set_email)::boolean THEN sqlc.narg(email) ELSE email END,
    phone_number         = CASE WHEN sqlc.arg(set_phone)::boolean THEN sqlc.narg(phone_number) ELSE phone_number END,
    notification_channel = CASE WHEN sqlc.arg(set_channel)::boolean THEN sqlc.narg(notification_channel) ELSE notification_channel END
WHERE id = sqlc.arg(id)
RETURNING *;

-- name: DeleteUser :execrows
DELETE FROM users WHERE id = $1;
