-- Список известных фильмов для мгновенного поиска в браузере. Одна строка.
CREATE TABLE movie_catalog (
    id         boolean PRIMARY KEY DEFAULT true CHECK (id),
    movies     bytea NOT NULL,
    updated_at timestamptz NOT NULL DEFAULT now()
);
