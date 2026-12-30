package email

import (
	"bufio"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"net"
	"net/mail"
	"strings"
	"testing"
)

// Простейший SMTP-сервер: принимает одно письмо и отдаёт его текст.
func fakeSMTP(t *testing.T) (port string, received <-chan string) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	out := make(chan string, 1)
	go func() {
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		in := bufio.NewReader(conn)
		io.WriteString(conn, "220 test\r\n")
		for {
			line, err := in.ReadString('\n')
			if err != nil {
				return
			}
			switch {
			case strings.HasPrefix(line, "DATA"):
				io.WriteString(conn, "354 go\r\n")
				var msg strings.Builder
				for {
					l, err := in.ReadString('\n')
					if err != nil || l == ".\r\n" {
						break
					}
					msg.WriteString(l)
				}
				out <- msg.String()
				io.WriteString(conn, "250 ok\r\n")
			case strings.HasPrefix(line, "QUIT"):
				io.WriteString(conn, "221 bye\r\n")
				return
			default:
				io.WriteString(conn, "250 ok\r\n")
			}
		}
	}()
	_, port, _ = net.SplitHostPort(ln.Addr().String())
	return port, out
}

func TestSendVerificationCode(t *testing.T) {
	port, received := fakeSMTP(t)
	s, err := NewSmtpEmailSender("127.0.0.1", port, "", "", "noreply@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SendVerificationCode(context.Background(), "user@example.org", "Вася", "012345"); err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(<-received))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != "Код подтверждения: 012345" {
		t.Fatalf("тема %q %v", subject, err)
	}
	from, err := msg.Header.AddressList("From")
	if err != nil || from[0].Name != siteName || from[0].Address != "noreply@example.com" {
		t.Fatalf("отправитель %v %v", from, err)
	}
	if _, err := msg.Header.Date(); err != nil || msg.Header.Get("Message-ID") == "" || msg.Header.Get("Content-Type") != "text/plain; charset=utf-8" {
		t.Fatalf("заголовки %v", msg.Header)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, msg.Body))
	if err != nil || !strings.Contains(string(body), "«Вася»: 012345") {
		t.Fatalf("тело %q %v", body, err)
	}
}

func TestSendPasswordReset(t *testing.T) {
	port, received := fakeSMTP(t)
	s, err := NewSmtpEmailSender("127.0.0.1", port, "", "", "noreply@example.com")
	if err != nil {
		t.Fatal(err)
	}
	link := "https://kino.example/reset-password#token=" + strings.Repeat("a", 43)
	if err := s.SendPasswordReset(context.Background(), "user@example.org", "Вася", link); err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(strings.NewReader(<-received))
	if err != nil {
		t.Fatal(err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject"))
	if err != nil || subject != "Восстановление пароля" {
		t.Fatalf("тема %q %v", subject, err)
	}
	body, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, msg.Body))
	if err != nil || !strings.Contains(string(body), "\r\n"+link+"\r\n") || !strings.Contains(string(body), "Вася") {
		t.Fatalf("тело %q %v", body, err)
	}
}
