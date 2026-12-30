package config

import (
	"strings"
	"testing"
	"time"
)

func set(t *testing.T, values map[string]string) {
	t.Helper()
	for _, name := range []string{"PORT", "DATABASE_URL", "JWT_SECRET", "TMDB_API_KEY", "TMDB_BASE_URL", "APPBASE_URL", "SMTP_ADDRESS",
		"SMTP_PORT", "SMTP_LOGIN", "SMTP_PASSWORD", "SMTP_FROM", "WEB_DIR", "TRUST_PROXY", "TURN_DURATION", "PAGE_RETURN_TIME", "MAIL_PER_HOUR", "MAIL_PER_DAY"} {
		t.Setenv(name, values[name])
	}
}

func TestLoadConfig(t *testing.T) {
	set(t, map[string]string{"DATABASE_URL": "x", "JWT_SECRET": "short", "TMDB_API_KEY": "k", "PORT": "9000"})
	cfg, err := LoadConfig()
	if err != nil || cfg.Port != ":9000" || cfg.TurnDuration != 30*time.Second || cfg.PageReturn != 3*time.Second || cfg.TrustProxy || cfg.SMTPConfigured() || cfg.MailPerHour != 100 || cfg.MailPerDay != 300 || !cfg.WeakSecret() {
		t.Fatalf("%+v %v", cfg, err)
	}

	set(t, map[string]string{"APPBASE_URL": "https://a.b", "JWT_SECRET": "short-secret", "SMTP_ADDRESS": "smtp", "TRUST_PROXY": "да", "TURN_DURATION": "30", "PAGE_RETURN_TIME": "10ms", "MAIL_PER_HOUR": "много", "MAIL_PER_DAY": "-1"})
	_, err = LoadConfig()
	if err == nil {
		t.Fatal("ошибки не найдены")
	}
	for _, name := range []string{"DATABASE_URL", "TMDB_API_KEY", "JWT_SECRET", "SMTP_FROM", "TRUST_PROXY", "TURN_DURATION", "PAGE_RETURN_TIME", "MAIL_PER_HOUR", "MAIL_PER_DAY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("нет сообщения о %s", name)
		}
	}
	if strings.Contains(err.Error(), "short-secret") {
		t.Error("секрет попал в ошибку")
	}
}
