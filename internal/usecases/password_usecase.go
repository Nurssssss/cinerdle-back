package usecases

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/gofrs/uuid"
)

const (
	resetTTL        = 30 * time.Minute
	resetTokenBytes = 32
	maxResetMails   = 32 // столько писем готовится одновременно
)

type PasswordResetRepository interface {
	Save(ctx context.Context, userID uuid.UUID, tokenHash []byte, expires time.Time) error
	Exists(ctx context.Context, tokenHash []byte) (bool, error)
	Use(ctx context.Context, tokenHash []byte, passwordHash string) (*domain.User, error)
}

type PasswordUseCase struct {
	users   UserRepository
	resets  PasswordResetRepository
	hasher  PasswordHasher
	sender  EmailSender // nil: почта не настроена
	limits  MailLimits
	siteURL string // пусто: ссылку построить нельзя
	slots   chan struct{}
	mails   sync.WaitGroup
}

func NewPasswordUseCase(users UserRepository, resets PasswordResetRepository, hasher PasswordHasher, sender EmailSender, limits MailLimits, siteURL string) *PasswordUseCase {
	return &PasswordUseCase{
		users: users, resets: resets, hasher: hasher, sender: sender, limits: limits, siteURL: siteURL,
		slots: make(chan struct{}, maxResetMails),
	}
}

// Forgot принимает запрос на сброс и возвращает почту. Аккаунт ищется уже
// после ответа: ни текст, ни время ответа не выдают, есть ли он.
func (p *PasswordUseCase) Forgot(email string) (string, error) {
	email, err := cleanEmail(email)
	if err != nil {
		return "", err
	}
	// Общий предел одинаков для всех адресов, поэтому об аккаунте не говорит.
	if p.sender == nil || p.siteURL == "" || p.limits.Total.Exhausted() {
		return "", apperrors.ErrEmailUnavailable
	}
	select {
	case p.slots <- struct{}{}:
	default:
		slog.Error("сброс пароля: слишком много писем в работе, запрос пропущен")
		return email, nil
	}
	p.mails.Go(func() {
		defer func() { <-p.slots }()
		ctx, cancel := context.WithTimeout(context.Background(), mailTimeout)
		defer cancel()
		if err := p.sendLink(ctx, email); err != nil {
			slog.Error("сброс пароля: письмо не отправлено", "error", err)
		}
	})
	return email, nil
}

func (p *PasswordUseCase) sendLink(ctx context.Context, email string) error {
	user, err := p.users.FindByEmail(ctx, email)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	// Запас исчерпан: письмо не шлём, но и прежнюю ссылку не отменяем. Поэтому
	// посторонний не может ни завалить владельца письмами, ни закрыть ему сброс.
	if err := p.limits.take(email); err != nil {
		slog.Warn("сброс пароля: письмо не отправлено из-за лимита", "user_id", user.ID, "error", err)
		return nil
	}
	random := make([]byte, resetTokenBytes)
	if _, err := rand.Read(random); err != nil {
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(random)
	expires := time.Now().Add(resetTTL)
	// Сначала письмо: если оно не ушло, прежняя ссылка продолжит действовать.
	// Токен стоит после #, поэтому не попадает в журналы и Referer.
	if err := p.sender.SendPasswordReset(ctx, email, user.Nickname, p.siteURL+"/reset-password#token="+token); err != nil {
		p.limits.refund(email)
		return err
	}
	if err := p.resets.Save(ctx, user.ID, tokenHash(token), expires); err != nil {
		return fmt.Errorf("сохранение ссылки: %w", err)
	}
	return nil
}

// Reset меняет пароль по токену из письма и завершает все прежние входы.
func (p *PasswordUseCase) Reset(ctx context.Context, token, password string) (*domain.User, error) {
	if err := checkPassword(password); err != nil {
		return nil, err
	}
	hash := tokenHash(token)
	// Дешёвая проверка до дорогого хеша пароля. Решает всё равно Use.
	if ok, err := p.resets.Exists(ctx, hash); err != nil {
		return nil, fmt.Errorf("поиск ссылки: %w", err)
	} else if !ok {
		return nil, apperrors.ErrResetInvalid
	}
	passwordHash, err := p.hasher.Hash(ctx, password)
	if err != nil {
		return nil, fmt.Errorf("хеш пароля: %w", err)
	}
	user, err := p.resets.Use(ctx, hash, passwordHash)
	if err != nil {
		return nil, fmt.Errorf("смена пароля: %w", err)
	}
	return user, nil
}

// Wait ждёт письма, которые уже готовятся.
func (p *PasswordUseCase) Wait(ctx context.Context) {
	done := make(chan struct{})
	go func() {
		p.mails.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-ctx.Done():
	}
}

// tokenHash: токен случайный и длинный, поэтому быстрого хеша достаточно.
func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}
