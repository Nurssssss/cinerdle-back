// Package app собирает приложение из частей. Используется main и сквозными тестами.
package app

import (
	"cinerdle-back/internal/adapters/email"
	"cinerdle-back/internal/adapters/repository"
	"cinerdle-back/internal/adapters/tmdb"
	delivery "cinerdle-back/internal/delivery/http"
	"cinerdle-back/internal/delivery/websocket"
	"cinerdle-back/internal/migrations"
	"cinerdle-back/internal/usecases"
	"cinerdle-back/internal/usecases/game"
	"cinerdle-back/pkg/config"
	"cinerdle-back/pkg/jwt"
	"cinerdle-back/pkg/password"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"sync"
	"time"

	_ "github.com/lib/pq"
)

const (
	sessionTTL     = 30 * 24 * time.Hour
	connectTimeout = 10 * time.Second
	// Меньше общего времени остановки: надо успеть закрыть и сервер.
	engineStopTimeout = 15 * time.Second
)

// Options меняет то, что в тестах отличается от рабочего запуска.
type Options struct {
	EmailSender usecases.EmailSender // вместо SMTP из настроек
	BcryptCost  int                  // 0: рабочее значение
	Limits      *delivery.Limits     // nil: рабочие ограничения
}

type App struct {
	Handler http.Handler

	db         *sql.DB
	engine     *game.Engine
	ws         *websocket.GameWebsocketHandler
	passwords  *usecases.PasswordUseCase
	stop       context.CancelFunc
	background sync.WaitGroup
}

func New(ctx context.Context, cfg *config.Config, opts Options) (_ *App, err error) {
	db, err := sql.Open("postgres", cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("DATABASE_URL: %w", withoutURL(err))
	}
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	db.SetMaxOpenConns(20)
	db.SetMaxIdleConns(10)
	db.SetConnMaxIdleTime(5 * time.Minute)

	pingCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := db.PingContext(pingCtx); err != nil {
		return nil, fmt.Errorf("подключение к базе: %w", withoutURL(err))
	}
	if err := migrations.Run(ctx, db); err != nil {
		return nil, fmt.Errorf("миграции: %w", err)
	}

	gameRepo := repository.NewPostgressGameSessionRepository(db)
	if n, err := gameRepo.CancelUnfinished(ctx); err != nil {
		return nil, fmt.Errorf("отмена незаконченных игр: %w", err)
	} else if n > 0 {
		slog.Info("отменены игры прошлого запуска", "count", n)
	}

	sender := opts.EmailSender
	if sender == nil && cfg.SMTPConfigured() {
		if sender, err = email.NewSmtpEmailSender(cfg.SMTPAddress, cfg.SMTPPort, cfg.SMTPLogin, cfg.SMTPPassword, cfg.SMTPFrom); err != nil {
			return nil, err
		}
	}
	if sender == nil {
		slog.Warn("SMTP не настроен: играть можно гостем, регистрация недоступна")
	}

	limits := delivery.DefaultLimits()
	if opts.Limits != nil {
		limits = *opts.Limits
	}
	cost := opts.BcryptCost
	if cost == 0 {
		cost = 12
	}
	mailBudget := usecases.NewMailBudget(cfg.MailPerHour, cfg.MailPerDay)
	users, hasher := repository.NewPostgresUserRepository(db), password.NewBcryptHasher(cost)
	authCase, err := usecases.NewAuthCase(
		users, repository.NewPostgresRegistrationRepository(db), hasher, sender,
		usecases.MailLimits{Address: limits.RegisterEmail, Total: mailBudget}, cfg.JWTSecret,
	)
	if err != nil {
		return nil, err
	}
	if sender != nil && cfg.AppBaseURL == "" {
		slog.Warn("APPBASE_URL не задан: восстановление пароля недоступно")
	}
	passwordCase := usecases.NewPasswordUseCase(
		users, repository.NewPostgresPasswordResetRepository(db), hasher, sender,
		usecases.MailLimits{Address: limits.ResetEmail, Total: mailBudget}, cfg.AppBaseURL,
	)
	movieCase := usecases.NewMovieUseCase(
		tmdb.NewTMDbClient(cfg.TMDbBaseURL, cfg.TMDbAPIKey), repository.NewPostgresMovieRepository(db),
	)
	engine := game.NewEngine(movieCase, gameRepo, cfg.TurnDuration, cfg.PageReturn, cfg.StartCountdown)
	sessionCase := usecases.NewSessionUseCase(
		jwt.NewJwtManagerImpl(cfg.JWTSecret), repository.NewPostgresRevokedSessionRepository(db), sessionTTL,
	)
	ws := websocket.NewWebsocketHandler(sessionCase, authCase, engine, limits.Invite)

	handler, err := delivery.NewRouter(delivery.Config{
		AllowedOrigin: siteOrigin(cfg.AppBaseURL),
		SecureCookies: cfg.IsHTTPS(),
		TrustProxy:    cfg.TrustProxy,
		SessionTTL:    sessionTTL,
		WebDir:        cfg.WebDir,
		Limits:        limits,
	}, delivery.Services{
		Auth: authCase, Passwords: passwordCase, Movies: movieCase, Sessions: sessionCase,
		Games: engine, WebSocket: ws, Ping: db.PingContext,
	}).Handler()
	if err != nil {
		return nil, err
	}

	background, stop := context.WithCancel(context.Background())
	a := &App{Handler: handler, db: db, engine: engine, ws: ws, passwords: passwordCase, stop: stop}
	a.background.Go(func() { movieCase.MaintainStartPool(background) })
	a.background.Go(func() { movieCase.MaintainCatalog(background) })
	return a, nil
}

// Shutdown отменяет игры, закрывает WebSocket, затем останавливает
// переданный HTTP-сервер и базу.
func (a *App) Shutdown(ctx context.Context, stopServer func(context.Context) error) error {
	a.stop()
	engineCtx, cancel := context.WithTimeout(ctx, engineStopTimeout)
	defer cancel()
	err := a.engine.Shutdown(engineCtx)
	a.ws.Wait(ctx)
	err = errors.Join(err, stopServer(ctx))
	a.passwords.Wait(ctx)
	a.background.Wait()
	return errors.Join(err, a.db.Close())
}

func siteOrigin(baseURL string) string {
	u, err := url.Parse(baseURL)
	if err != nil || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// withoutURL убирает из ошибки разбора адрес базы: в нём пароль.
func withoutURL(err error) error {
	var ue *url.Error
	if errors.As(err, &ue) {
		return ue.Err
	}
	return err
}
