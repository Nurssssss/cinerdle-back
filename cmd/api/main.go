package main

import (
	"cinerdle-back/internal/app"
	"cinerdle-back/pkg/config"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/joho/godotenv"
)

const shutdownTimeout = 25 * time.Second

func main() {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	if err := run(); err != nil {
		slog.Error("сервер остановлен с ошибкой", "error", err)
		os.Exit(1)
	}
}

func run() error {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		// Текст ошибки разбора может содержать строку файла, то есть секрет.
		return errors.New(".env: файл не удалось прочитать или разобрать")
	}
	cfg, err := config.LoadConfig()
	if err != nil {
		return fmt.Errorf("настройки: %w", err)
	}
	if cfg.WeakSecret() {
		slog.Warn("JWT_SECRET короче 32 символов: годится только для локального запуска")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	a, err := app.New(ctx, cfg, app.Options{})
	if err != nil {
		return err
	}
	server := &http.Server{
		Addr:    cfg.Port,
		Handler: a.Handler,
		// На WebSocket не влияют: при переходе соединения дедлайны снимаются.
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      40 * time.Second,
		IdleTimeout:       2 * time.Minute,
	}
	serveErr := make(chan error, 1)
	go func() { serveErr <- server.ListenAndServe() }()
	slog.Info("сервер запущен", "addr", cfg.Port)

	select {
	case err = <-serveErr: // например, порт занят
	case <-ctx.Done():
		slog.Info("останавливаемся")
	}
	stop() // повторный сигнал завершит процесс сразу

	shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	return errors.Join(err, a.Shutdown(shutdownCtx, server.Shutdown))
}
