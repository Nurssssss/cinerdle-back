CREATE TABLE users (
    id            UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    email         TEXT UNIQUE,                 -- хранится в нижнем регистре
    password_hash TEXT,
    nickname      TEXT NOT NULL,
    nickname_key  TEXT NOT NULL,               -- ник в нижнем регистре
    is_guest      BOOLEAN NOT NULL,
    wins          INTEGER NOT NULL DEFAULT 0,
    losses        INTEGER NOT NULL DEFAULT 0,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at    TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT users_guest_or_account CHECK (
        (is_guest AND email IS NULL AND password_hash IS NULL)
        OR (NOT is_guest AND email IS NOT NULL AND password_hash IS NOT NULL)
    )
);
CREATE UNIQUE INDEX users_account_nickname_key ON users (nickname_key) WHERE NOT is_guest;

-- Заявки на регистрацию. Почту не занимают: на одну почту их может быть несколько.
CREATE TABLE registrations (
    id            UUID PRIMARY KEY,
    email         TEXT NOT NULL,
    nickname      TEXT NOT NULL,
    password_hash TEXT NOT NULL,
    code_hash     BYTEA NOT NULL,
    attempts      INTEGER NOT NULL DEFAULT 0,
    expires_at    TIMESTAMPTZ NOT NULL,
    guest_id      UUID REFERENCES users (id) ON DELETE SET NULL,
    created_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);
CREATE INDEX registrations_email ON registrations (email);
CREATE INDEX registrations_expires_at ON registrations (expires_at);

-- Кэш TMDb. Фильм попадает сюда только вместе со своими людьми.
CREATE TABLE movies (
    id             INTEGER PRIMARY KEY,
    title          TEXT NOT NULL,
    original_title TEXT NOT NULL,
    poster_path    TEXT,
    release_date   DATE,
    overview       TEXT NOT NULL,
    popularity     DOUBLE PRECISION NOT NULL,
    vote_average   DOUBLE PRECISION NOT NULL,
    created_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at     TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE persons (
    id           INTEGER PRIMARY KEY,
    name         TEXT NOT NULL,
    profile_path TEXT,
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TYPE person_role AS ENUM ('actor', 'director', 'composer');

CREATE TABLE movie_person_roles (
    movie_id  INTEGER NOT NULL REFERENCES movies (id) ON DELETE CASCADE,
    person_id INTEGER NOT NULL REFERENCES persons (id) ON DELETE CASCADE,
    role      person_role NOT NULL,
    position  INTEGER NOT NULL,                -- порядок в титрах
    PRIMARY KEY (movie_id, person_id, role)
);
CREATE INDEX movie_person_roles_person_id ON movie_person_roles (person_id);

-- Известные фильмы, с которых может начаться игра.
CREATE TABLE start_movies (
    movie_id INTEGER PRIMARY KEY REFERENCES movies (id) ON DELETE CASCADE,
    added_at TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TYPE game_status AS ENUM ('in_progress', 'finished', 'cancelled');
CREATE TYPE game_end_reason AS ENUM ('timeout', 'surrender', 'cancelled');

CREATE TABLE game_sessions (
    id                 UUID PRIMARY KEY,
    player1_id         UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    player2_id         UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    first_turn_user_id UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    status             game_status NOT NULL,
    end_reason         game_end_reason,
    start_movie_id     INTEGER REFERENCES movies (id) ON DELETE SET NULL,
    last_movie_id      INTEGER REFERENCES movies (id) ON DELETE SET NULL,
    winner_id          UUID REFERENCES users (id) ON DELETE SET NULL,
    started_at         TIMESTAMPTZ NOT NULL,
    ended_at           TIMESTAMPTZ,
    CONSTRAINT game_sessions_two_players CHECK (player1_id <> player2_id)
);
CREATE INDEX game_sessions_player1_id ON game_sessions (player1_id);
CREATE INDEX game_sessions_player2_id ON game_sessions (player2_id);
CREATE INDEX game_sessions_in_progress ON game_sessions (id) WHERE status = 'in_progress';

CREATE TYPE move_type AS ENUM ('movie_guess', 'skip', 'hint');

CREATE TABLE game_moves (
    session_id UUID NOT NULL REFERENCES game_sessions (id) ON DELETE CASCADE,
    number     INTEGER NOT NULL,               -- порядок хода в игре, с 1
    user_id    UUID NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    movie_id   INTEGER REFERENCES movies (id) ON DELETE SET NULL,
    move_type  move_type NOT NULL,
    is_valid   BOOLEAN,                        -- NULL для пропуска и подсказки
    created_at TIMESTAMPTZ NOT NULL,
    PRIMARY KEY (session_id, number)
);
CREATE INDEX game_moves_user_id ON game_moves (user_id);
