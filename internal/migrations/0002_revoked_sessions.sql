-- Сессии, завершённые выходом. Строка нужна, пока жив хоть один токен сессии.
CREATE TABLE revoked_sessions (
    session_id UUID PRIMARY KEY,
    expires_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX revoked_sessions_expires_at ON revoked_sessions (expires_at);
