-- Рейтинг Эло. Начальное значение и нижняя граница те же, что в internal/domain/rating.go.
ALTER TABLE users ADD COLUMN rating INTEGER NOT NULL DEFAULT 1000,
    ADD CONSTRAINT users_rating_min CHECK (rating >= 100);

-- Изменение рейтинга за партию. Пусто у отменённых и у сыгранных до появления рейтинга.
ALTER TABLE game_sessions
    ADD COLUMN player1_rating_before INTEGER,
    ADD COLUMN player1_rating_after  INTEGER,
    ADD COLUMN player2_rating_before INTEGER,
    ADD COLUMN player2_rating_after  INTEGER,
    ADD CONSTRAINT game_sessions_ratings_together CHECK (
        num_nulls(player1_rating_before, player1_rating_after, player2_rating_before, player2_rating_after) IN (0, 4)
    );

-- Помощь: добавленное время и блок.
ALTER TYPE move_type ADD VALUE 'time';
ALTER TYPE move_type ADD VALUE 'block';
