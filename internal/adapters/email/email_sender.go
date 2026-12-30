package email

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/base64"
	"fmt"
	"mime"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"
)

const (
	siteName    = "Киногик"
	sendTimeout = 15 * time.Second
)

type SmtpEmailSender struct {
	address  string
	port     string
	login    string
	password string
	from     mail.Address
}

func NewSmtpEmailSender(address, port, login, password, from string) (*SmtpEmailSender, error) {
	parsed, err := mail.ParseAddress(from)
	if err != nil {
		return nil, fmt.Errorf("адрес отправителя %q: %w", from, err)
	}
	if parsed.Name == "" {
		parsed.Name = siteName
	}
	return &SmtpEmailSender{address: address, port: port, login: login, password: password, from: *parsed}, nil
}

func (s *SmtpEmailSender) SendVerificationCode(ctx context.Context, to, nickname, code string) error {
	body := fmt.Sprintf("Здравствуйте!\n\nКод подтверждения для регистрации с ником «%s»: %s\n\n"+
		"Код действует 15 минут. Если вы не регистрировались, никому его не сообщайте и просто удалите это письмо.\n\n%s\n",
		nickname, code, siteName)
	return s.deliver(ctx, to, "Код подтверждения: "+code, body)
}

func (s *SmtpEmailSender) SendPasswordReset(ctx context.Context, to, nickname, link string) error {
	body := fmt.Sprintf("Здравствуйте, %s!\n\nЧтобы задать новый пароль, откройте ссылку:\n\n%s\n\n"+
		"Ссылка действует 30 минут и сработает один раз. Если вы не просили сменить пароль, просто удалите это письмо: "+
		"пароль останется прежним.\n\n%s\n", nickname, link, siteName)
	return s.deliver(ctx, to, "Восстановление пароля", body)
}

func (s *SmtpEmailSender) deliver(ctx context.Context, to, subject, body string) error {
	msg := s.message(to, subject, body)
	if err := s.send(ctx, to, msg); err != nil {
		return fmt.Errorf("smtp: %w", err)
	}
	return nil
}

func (s *SmtpEmailSender) message(to, subject, body string) []byte {
	domain := s.from.Address[strings.LastIndex(s.from.Address, "@")+1:]
	var b strings.Builder
	for _, h := range [][2]string{
		{"From", s.from.String()},
		{"To", (&mail.Address{Address: to}).String()},
		{"Subject", mime.BEncoding.Encode("utf-8", subject)},
		{"Date", time.Now().Format(time.RFC1123Z)},
		{"Message-ID", "<" + rand.Text() + "@" + domain + ">"},
		{"Auto-Submitted", "auto-generated"},
		{"MIME-Version", "1.0"},
		{"Content-Type", "text/plain; charset=utf-8"},
		{"Content-Transfer-Encoding", "base64"},
	} {
		b.WriteString(h[0] + ": " + h[1] + "\r\n")
	}
	b.WriteString("\r\n")
	encoded := base64.StdEncoding.EncodeToString([]byte(strings.ReplaceAll(body, "\n", "\r\n")))
	for len(encoded) > 76 {
		b.WriteString(encoded[:76] + "\r\n")
		encoded = encoded[76:]
	}
	b.WriteString(encoded + "\r\n")
	return []byte(b.String())
}

// send работает как smtp.SendMail, но с таймаутом и поддержкой порта 465.
func (s *SmtpEmailSender) send(ctx context.Context, to string, msg []byte) error {
	ctx, cancel := context.WithTimeout(ctx, sendTimeout)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(s.address, s.port))
	if err != nil {
		return err
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return err
	}
	tlsConfig := &tls.Config{ServerName: s.address, MinVersion: tls.VersionTLS12}
	if s.port == "465" {
		conn = tls.Client(conn, tlsConfig)
	}
	c, err := smtp.NewClient(conn, s.address)
	if err != nil {
		return err
	}
	defer c.Close()
	if ok, _ := c.Extension("STARTTLS"); ok && s.port != "465" {
		if err := c.StartTLS(tlsConfig); err != nil {
			return err
		}
	}
	if s.login != "" {
		// PlainAuth сам откажется слать пароль без TLS (кроме localhost).
		if err := c.Auth(smtp.PlainAuth("", s.login, s.password, s.address)); err != nil {
			return err
		}
	}
	if err := c.Mail(s.from.Address); err != nil {
		return err
	}
	if err := c.Rcpt(to); err != nil {
		return err
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(msg); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	_ = c.Quit() // письмо уже принято, ошибка прощания не важна
	return nil
}
