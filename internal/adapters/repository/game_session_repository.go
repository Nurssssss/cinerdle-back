package repository

import (
	"cinerdle-back/internal/domain"
	"context"
	"database/sql"
	"fmt"

	"github.com/lib/pq"
)

type PostgresGameSessionRepository struct {
	db *sql.DB
}

func NewPostgressGameSessionRepository(db *sql.DB) *PostgresGameSessionRepository {
	return &PostgresGameSessionRepository{db: db}
}

// CreateSession записывает начало игры и возвращает рейтинги обоих игроков на этот момент.
func (r *PostgresGameSessionRepository) CreateSession(ctx context.Context, s *domain.GameSession) (first, second int, err error) {
	err = r.db.QueryRowContext(ctx, `INSERT INTO game_sessions
		(id, player1_id, player2_id, first_turn_user_id, status, start_movie_id, last_movie_id, started_at)
		VALUES ($1, $2, $3, $4, 'in_progress', $5, $5, $6)
		RETURNING (SELECT rating FROM users WHERE id = player1_id), (SELECT rating FROM users WHERE id = player2_id)`,
		s.ID, s.FirstPlayerID, s.SecondPlayerID, s.FirstTurnUserID, s.StartMovieID, s.StartedAt).Scan(&first, &second)
	return first, second, err
}

// FinishSession в одной транзакции закрывает игру, сохраняет ходы и меняет
// статистику с рейтингом. Повторный вызов для законченной игры ничего не делает.
func (r *PostgresGameSessionRepository) FinishSession(ctx context.Context, result domain.GameResult) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	status := "finished"
	if result.Reason == domain.EndCancelled {
		status = "cancelled"
	}
	res, err := tx.ExecContext(ctx, `UPDATE game_sessions
		SET status = $2::game_status, end_reason = $3::game_end_reason, winner_id = $4, ended_at = $5,
			last_movie_id = COALESCE((SELECT id FROM movies WHERE id = $6), last_movie_id)
		WHERE id = $1 AND status = 'in_progress'`,
		result.SessionID, status, string(result.Reason), result.WinnerID, result.EndedAt, result.LastMovieID)
	if err != nil {
		return fmt.Errorf("закрытие игры: %w", err)
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return nil
	}

	if len(result.Moves) > 0 {
		stmt, err := tx.PrepareContext(ctx, `INSERT INTO game_moves (session_id, number, user_id, movie_id, move_type, is_valid, created_at)
			VALUES ($1, $2, $3, (SELECT id FROM movies WHERE id = $4), $5::move_type, $6, $7)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for i, m := range result.Moves {
			valid := sql.NullBool{Bool: m.IsValid, Valid: m.Type == domain.MoveGuess}
			if _, err := stmt.ExecContext(ctx, result.SessionID, i+1, m.UserID, m.MovieID, string(m.Type), valid, m.CreatedAt); err != nil {
				return fmt.Errorf("сохранение хода: %w", err)
			}
		}
	}
	if result.WinnerID.Valid && result.LoserID.Valid {
		_, err := tx.ExecContext(ctx, `UPDATE users SET
			wins = wins + (id = $1)::int, losses = losses + (id = $2)::int, updated_at = now()
			WHERE id = ANY($3::uuid[])`, result.WinnerID.UUID, result.LoserID.UUID,
			pq.Array([]string{result.WinnerID.UUID.String(), result.LoserID.UUID.String()}))
		if err != nil {
			return fmt.Errorf("статистика: %w", err)
		}
	}
	for _, c := range result.Ratings {
		if _, err := tx.ExecContext(ctx, "UPDATE users SET rating = $2 WHERE id = $1", c.UserID, c.After); err != nil {
			return fmt.Errorf("рейтинг: %w", err)
		}
	}
	if len(result.Ratings) == 2 {
		first, second := result.Ratings[0], result.Ratings[1]
		_, err := tx.ExecContext(ctx, `UPDATE game_sessions SET
			player1_rating_before = CASE player1_id WHEN $2 THEN $3::int ELSE $5::int END,
			player1_rating_after  = CASE player1_id WHEN $2 THEN $4::int ELSE $6::int END,
			player2_rating_before = CASE player2_id WHEN $2 THEN $3::int ELSE $5::int END,
			player2_rating_after  = CASE player2_id WHEN $2 THEN $4::int ELSE $6::int END
			WHERE id = $1`, result.SessionID, first.UserID, first.Before, first.After, second.Before, second.After)
		if err != nil {
			return fmt.Errorf("история рейтинга: %w", err)
		}
	}
	return tx.Commit()
}

// CancelUnfinished закрывает игры, оставшиеся от прошлого запуска процесса.
func (r *PostgresGameSessionRepository) CancelUnfinished(ctx context.Context) (int64, error) {
	res, err := r.db.ExecContext(ctx, `UPDATE game_sessions
		SET status = 'cancelled', end_reason = 'cancelled', ended_at = now() WHERE status = 'in_progress'`)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}
