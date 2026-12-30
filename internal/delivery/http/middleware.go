package http

import (
	"bufio"
	"cinerdle-back/internal/delivery/dto"
	apperrors "cinerdle-back/pkg/errors"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"runtime/debug"
	"strings"
	"time"
)

const maxBodySize = 16 << 10

// statusWriter запоминает код ответа для журнала.
type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *statusWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.status = http.StatusOK
	}
	return w.ResponseWriter.Write(b)
}

// Hijack нужен для перехода на WebSocket.
func (w *statusWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	w.status = http.StatusSwitchingProtocols
	return http.NewResponseController(w.ResponseWriter).Hijack()
}

func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// withLogging пишет запрос в журнал и превращает панику в ответ 500.
func withLogging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started := time.Now()
		sw := &statusWriter{ResponseWriter: w}
		defer func() {
			if p := recover(); p != nil {
				slog.Error("паника при обработке запроса", "path", r.URL.Path, "panic", p, "stack", string(debug.Stack()))
				if sw.status == 0 {
					dto.WriteError(sw, apperrors.ErrInternal)
				}
			}
			if strings.HasPrefix(r.URL.Path, "/api/") && r.URL.Path != "/api/v1/healthz" {
				slog.Info("запрос", "method", r.Method, "path", r.URL.Path, "status", sw.status, "duration_ms", time.Since(started).Milliseconds())
			}
		}()
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		r.Body = http.MaxBytesReader(sw, r.Body, maxBodySize)
		next.ServeHTTP(sw, r)
	})
}

// checkOrigin отклоняет запросы, отправленные браузером с чужого сайта.
func (rt *Router) checkOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		safe := r.Method == http.MethodGet || r.Method == http.MethodHead || r.Method == http.MethodOptions
		if (!safe || r.URL.Path == wsPath) && !rt.originAllowed(r) {
			dto.WriteError(w, apperrors.InvalidInput("Запрос с другого сайта отклонён"))
			return
		}
		next.ServeHTTP(w, r)
	})
}

func (rt *Router) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // не браузер: чужой cookie у такого клиента нет
	}
	if rt.cfg.AllowedOrigin != "" && strings.EqualFold(origin, rt.cfg.AllowedOrigin) {
		return true
	}
	u, err := url.Parse(origin)
	return err == nil && u.Host != "" && strings.EqualFold(u.Host, r.Host)
}

// clientIP возвращает ключ клиента для ограничения частоты. Для IPv6 это
// сеть /64: её обычно целиком получает один абонент.
func (rt *Router) clientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if rt.cfg.TrustProxy {
		// Последний адрес дописал наш прокси, остальные мог подделать клиент.
		forwarded := strings.Join(r.Header.Values("X-Forwarded-For"), ",")
		last := strings.TrimSpace(forwarded[strings.LastIndex(forwarded, ",")+1:])
		if _, err := netip.ParseAddr(last); err == nil {
			host = last
		}
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	addr = addr.Unmap().WithZone("")
	if addr.Is6() {
		if prefix, err := addr.Prefix(64); err == nil {
			return prefix.String()
		}
	}
	return addr.String()
}
