-- Растёт при смене пароля. Входы, выданные с прежней версией, недействительны.
ALTER TABLE users ADD COLUMN session_version INTEGER NOT NULL DEFAULT 0;

-- Ссылки для сброса пароля, одна на пользователя. Сам токен есть только в письме.
CREATE TABLE password_resets (
    user_id    UUID PRIMARY KEY REFERENCES users (id) ON DELETE CASCADE,
    token_hash BYTEA NOT NULL UNIQUE,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX password_resets_expires_at ON password_resets (expires_at);
