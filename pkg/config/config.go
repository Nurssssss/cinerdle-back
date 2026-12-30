package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

type Config struct {
	Port         string // адрес для прослушивания, например ":8080"
	DatabaseURL  string
	JWTSecret    string
	TMDbAPIKey   string
	TMDbBaseURL  string
	AppBaseURL   string // адрес сайта, например https://example.com
	SMTPAddress  string
	SMTPPort     string
	SMTPLogin    string
	SMTPPassword string
	SMTPFrom     string
	WebDir       string // каталог собранного фронта; пусто: отдаётся только API
	TrustProxy   bool   // верить X-Forwarded-For
	TurnDuration time.Duration
	PageReturn   time.Duration // за сколько игрок должен вернуться на страницу игры
	// Отсчёт перед первым ходом. 0: игра начинается сразу.
	StartCountdown time.Duration
	// Сколько писем сервер отправляет всего, на все адреса. 0: без предела.
	MailPerHour, MailPerDay int
}

const minSecretLength = 32

// LoadConfig читает переменные окружения и проверяет обязательные.
func LoadConfig() (*Config, error) {
	cfg := &Config{
		Port:         envOr("PORT", ":8080"),
		DatabaseURL:  os.Getenv("DATABASE_URL"),
		JWTSecret:    os.Getenv("JWT_SECRET"),
		TMDbAPIKey:   os.Getenv("TMDB_API_KEY"),
		TMDbBaseURL:  envOr("TMDB_BASE_URL", "https://api.themoviedb.org/3"),
		AppBaseURL:   strings.TrimRight(os.Getenv("APPBASE_URL"), "/"),
		SMTPAddress:  os.Getenv("SMTP_ADDRESS"),
		SMTPPort:     envOr("SMTP_PORT", "587"),
		SMTPLogin:    os.Getenv("SMTP_LOGIN"),
		SMTPPassword: os.Getenv("SMTP_PASSWORD"),
		SMTPFrom:     envOr("SMTP_FROM", os.Getenv("SMTP_LOGIN")),
		WebDir:       os.Getenv("WEB_DIR"),
	}
	if !strings.Contains(cfg.Port, ":") {
		cfg.Port = ":" + cfg.Port
	}

	var errs []error
	for _, required := range []struct{ name, value string }{
		{"DATABASE_URL", cfg.DatabaseURL},
		{"JWT_SECRET", cfg.JWTSecret},
		{"TMDB_API_KEY", cfg.TMDbAPIKey},
	} {
		if required.value == "" {
			errs = append(errs, fmt.Errorf("не задана переменная %s", required.name))
		}
	}
	if cfg.AppBaseURL != "" {
		u, err := url.Parse(cfg.AppBaseURL)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			errs = append(errs, errors.New("APPBASE_URL должен быть адресом вида https://example.com"))
		}
	}
	if cfg.IsHTTPS() && cfg.JWTSecret != "" && len(cfg.JWTSecret) < minSecretLength {
		errs = append(errs, fmt.Errorf("JWT_SECRET для сайта на https должен быть не короче %d символов", minSecretLength))
	}
	if cfg.SMTPAddress != "" && cfg.SMTPFrom == "" {
		errs = append(errs, errors.New("задан SMTP_ADDRESS, но не задан SMTP_FROM или SMTP_LOGIN"))
	}
	var err error
	if cfg.TrustProxy, err = strconv.ParseBool(envOr("TRUST_PROXY", "false")); err != nil {
		errs = append(errs, errors.New("TRUST_PROXY должен быть true или false"))
	}
	if cfg.TurnDuration, err = time.ParseDuration(envOr("TURN_DURATION", "30s")); err != nil || cfg.TurnDuration < time.Second {
		errs = append(errs, errors.New("TURN_DURATION должен быть длительностью от 1s, например 30s"))
	}
	if cfg.PageReturn, err = time.ParseDuration(envOr("PAGE_RETURN_TIME", "3s")); err != nil || cfg.PageReturn < time.Second {
		errs = append(errs, errors.New("PAGE_RETURN_TIME должен быть длительностью от 1s, например 3s"))
	}
	if cfg.StartCountdown, err = time.ParseDuration(envOr("START_COUNTDOWN", "5s")); err != nil || cfg.StartCountdown < 0 {
		errs = append(errs, errors.New("START_COUNTDOWN должен быть длительностью от 0s, например 5s"))
	}
	for _, limit := range []struct {
		name, fallback string
		value          *int
	}{{"MAIL_PER_HOUR", "100", &cfg.MailPerHour}, {"MAIL_PER_DAY", "300", &cfg.MailPerDay}} {
		if *limit.value, err = strconv.Atoi(envOr(limit.name, limit.fallback)); err != nil || *limit.value < 0 {
			errs = append(errs, fmt.Errorf("%s должен быть целым числом от 0 (0: без предела)", limit.name))
		}
	}
	if len(errs) > 0 {
		return nil, errors.Join(errs...)
	}
	return cfg, nil
}

// IsHTTPS сообщает, что сайт открыт по https и cookie должна быть Secure.
func (c *Config) IsHTTPS() bool { return strings.HasPrefix(c.AppBaseURL, "https://") }

// WeakSecret сообщает, что секрет короче рекомендуемого.
func (c *Config) WeakSecret() bool { return len(c.JWTSecret) < minSecretLength }

// SMTPConfigured сообщает, можно ли отправлять письма.
func (c *Config) SMTPConfigured() bool { return c.SMTPAddress != "" }

func envOr(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
