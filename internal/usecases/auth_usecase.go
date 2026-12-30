package usecases

import (
	"cinerdle-back/internal/domain"
	apperrors "cinerdle-back/pkg/errors"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"math/big"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/gofrs/uuid"
)

const (
	codeTTL         = 15 * time.Minute
	maxCodeAttempts = 5
	restoreTimeout  = 5 * time.Second
)

type UserRepository interface {
	CreateGuest(ctx context.Context, nickname string) (*domain.User, error)
	FindByEmail(ctx context.Context, email string) (*domain.User, error)
	FindByID(ctx context.Context, id uuid.UUID) (*domain.User, error)
	AccountNicknameExists(ctx context.Context, nickname string) (bool, error)
	UpdateNickname(ctx context.Context, id uuid.UUID, nickname string) (*domain.User, error)
}

type RegistrationRepository interface {
	Create(ctx context.Context, reg *domain.Registration, replaces uuid.UUID) error
	Delete(ctx context.Context, id uuid.UUID) error
	Find(ctx context.Context, id uuid.UUID, email string) (*domain.Registration, error)
	ReplaceCode(ctx context.Context, id uuid.UUID, codeHash []byte, expiresAt time.Time) error
	// RestoreCode возвращает прежний код, если с тех пор его не сменили снова.
	RestoreCode(ctx context.Context, previous *domain.Registration, replacedBy []byte) error
	UseAttempt(ctx context.Context, id uuid.UUID, email string) (*domain.Registration, error)
	Complete(ctx context.Context, reg *domain.Registration) (*domain.User, error)
}

type PasswordHasher interface {
	// Оба могут отказать с rate_limited, если сервер перегружен.
	Hash(ctx context.Context, password string) (string, error)
	Check(ctx context.Context, password, hash string) (bool, error)
}

type EmailSender interface {
	SendVerificationCode(ctx context.Context, to, nickname, code string) error
	SendPasswordReset(ctx context.Context, to, nickname, link string) error
}

// EmailLimiter ограничивает число писем на один адрес.
type EmailLimiter interface {
	Allow(email string) bool
	Refund(email string)
}

type AuthUseCase struct {
	userRepo         UserRepository
	registrationRepo RegistrationRepository
	passwordHasher   PasswordHasher
	emailSender      EmailSender // nil: почта не настроена
	mailLimits       MailLimits
	codeSecret       []byte
	dummyHash        string
}

func NewAuthCase(userRepo UserRepository, registrationRepo RegistrationRepository, passwordHasher PasswordHasher, emailSender EmailSender, mailLimits MailLimits, secret string) (*AuthUseCase, error) {
	dummyHash, err := passwordHasher.Hash(context.Background(), rand.Text())
	if err != nil {
		return nil, err
	}
	return &AuthUseCase{
		userRepo:         userRepo,
		registrationRepo: registrationRepo,
		passwordHasher:   passwordHasher,
		emailSender:      emailSender,
		mailLimits:       mailLimits,
		codeSecret:       []byte("registration-code:" + secret),
		dummyHash:        dummyHash,
	}, nil
}

func (ac *AuthUseCase) CreateGuest(ctx context.Context, nickname string) (*domain.User, error) {
	nickname, err := cleanNickname(nickname)
	if err != nil {
		return nil, err
	}
	user, err := ac.userRepo.CreateGuest(ctx, nickname)
	if err != nil {
		return nil, fmt.Errorf("создание гостя: %w", err)
	}
	return user, nil
}

type RegisterInput struct {
	Email    string
	Password string
	Nickname string
	UserID   uuid.UUID // кто сейчас вошёл; uuid.Nil, если никто
	Previous uuid.UUID // прошлая заявка из этого же браузера, её код отменяется
}

// Register создаёт заявку и отправляет код. Возвращает заявку, id которой
// надо запомнить в браузере: код принимается только вместе с ним.
func (ac *AuthUseCase) Register(ctx context.Context, in RegisterInput) (*domain.Registration, error) {
	email, err := cleanEmail(in.Email)
	if err != nil {
		return nil, err
	}
	nickname, err := cleanNickname(in.Nickname)
	if err != nil {
		return nil, err
	}
	if err := checkPassword(in.Password); err != nil {
		return nil, err
	}
	if ac.emailSender == nil {
		return nil, apperrors.ErrEmailUnavailable
	}
	if _, err := ac.userRepo.FindByEmail(ctx, email); err == nil {
		return nil, apperrors.ErrEmailTaken
	} else if !errors.Is(err, apperrors.ErrNotFound) {
		return nil, fmt.Errorf("поиск почты: %w", err)
	}
	if taken, err := ac.userRepo.AccountNicknameExists(ctx, nickname); err != nil {
		return nil, fmt.Errorf("поиск ника: %w", err)
	} else if taken {
		return nil, apperrors.ErrNicknameTaken
	}

	hash, err := ac.passwordHasher.Hash(ctx, in.Password)
	if err != nil {
		return nil, fmt.Errorf("хеш пароля: %w", err)
	}
	id, err := uuid.NewV4()
	if err != nil {
		return nil, err
	}
	code, err := newCode()
	if err != nil {
		return nil, err
	}
	reg := &domain.Registration{
		ID: id, Email: email, Nickname: nickname, PasswordHash: hash,
		CodeHash: ac.codeHash(id, code), ExpiresAt: time.Now().Add(codeTTL),
	}
	if in.UserID != uuid.Nil {
		user, err := ac.userRepo.FindByID(ctx, in.UserID)
		if err != nil && !errors.Is(err, apperrors.ErrNotFound) {
			return nil, fmt.Errorf("поиск гостя: %w", err)
		}
		if err == nil && user.IsGuest {
			reg.GuestID = uuid.NullUUID{UUID: user.ID, Valid: true}
		}
	}
	// Запас писем тратится только здесь: отказы выше его не касаются.
	if err := ac.mailLimits.take(email); err != nil {
		return nil, err
	}
	if err := ac.registrationRepo.Create(ctx, reg, in.Previous); err != nil {
		ac.mailLimits.refund(email)
		return nil, fmt.Errorf("сохранение заявки: %w", err)
	}
	if err := ac.emailSender.SendVerificationCode(ctx, email, nickname, code); err != nil {
		ac.mailLimits.refund(email)
		slog.Error("письмо с кодом не отправлено", "error", err)
		if err := ac.registrationRepo.Delete(context.WithoutCancel(ctx), reg.ID); err != nil {
			slog.Error("заявка без письма не удалена", "error", err)
		}
		return nil, apperrors.ErrEmailUnavailable
	}
	return reg, nil
}

// ResendCode отправляет новый код для заявки из этого браузера и возвращает
// почту. Есть ли заявка и ушло ли письмо, клиент не узнаёт: ответ всегда один.
func (ac *AuthUseCase) ResendCode(ctx context.Context, registrationID uuid.UUID, email string) (string, error) {
	email, err := cleanEmail(email)
	if err != nil {
		return "", err
	}
	// Общий предел проверяем до поиска заявки: ответ не зависит от того, есть ли она.
	if ac.emailSender == nil || ac.mailLimits.Total.Exhausted() {
		return "", apperrors.ErrEmailUnavailable
	}
	// Если клиент ушёл, начатое всё равно доводим до конца: иначе код в базе и
	// код в письме разойдутся.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), mailTimeout)
	defer cancel()
	reg, err := ac.registrationRepo.Find(ctx, registrationID, email)
	if errors.Is(err, apperrors.ErrNotFound) {
		return email, nil
	}
	if err != nil {
		return "", fmt.Errorf("чтение заявки: %w", err)
	}
	code, err := newCode()
	if err != nil {
		return "", err
	}
	if err := ac.mailLimits.take(email); err != nil {
		return "", err
	}
	// Сначала код, потом письмо: иначе письмо может прийти с кодом, которого
	// в базе ещё нет или уже не будет.
	hash := ac.codeHash(reg.ID, code)
	if err := ac.registrationRepo.ReplaceCode(ctx, reg.ID, hash, time.Now().Add(codeTTL)); err != nil {
		ac.mailLimits.refund(email)
		return "", fmt.Errorf("замена кода: %w", err)
	}
	if err := ac.emailSender.SendVerificationCode(ctx, email, reg.Nickname, code); err != nil {
		ac.mailLimits.refund(email)
		slog.Error("повторное письмо с кодом не отправлено", "error", err)
		// Письма нет, поэтому возвращаем прежний код. ctx мог уже истечь.
		restoreCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), restoreTimeout)
		defer cancel()
		if err := ac.registrationRepo.RestoreCode(restoreCtx, reg, hash); err != nil {
			slog.Error("прежний код не возвращён", "error", err)
		}
	}
	return email, nil
}

func newCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n), nil
}

func (ac *AuthUseCase) VerifyEmail(ctx context.Context, registrationID uuid.UUID, email, code string) (*domain.User, error) {
	email, err := cleanEmail(email)
	if err != nil {
		return nil, err
	}
	reg, err := ac.registrationRepo.UseAttempt(ctx, registrationID, email)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, apperrors.ErrCodeInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("чтение заявки: %w", err)
	}
	if reg.Attempts > maxCodeAttempts || !time.Now().Before(reg.ExpiresAt) {
		return nil, apperrors.ErrCodeExpired
	}
	if !hmac.Equal(reg.CodeHash, ac.codeHash(reg.ID, strings.TrimSpace(code))) {
		return nil, apperrors.ErrCodeInvalid
	}
	user, err := ac.registrationRepo.Complete(ctx, reg)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, apperrors.ErrCodeInvalid
	}
	if err != nil {
		return nil, fmt.Errorf("создание аккаунта: %w", err)
	}
	return user, nil
}

func (ac *AuthUseCase) Login(ctx context.Context, email, password string) (*domain.User, error) {
	email, err := cleanEmail(email)
	if err != nil {
		return nil, err
	}
	user, err := ac.userRepo.FindByEmail(ctx, email)
	if errors.Is(err, apperrors.ErrNotFound) {
		// Та же работа, что и для существующей почты: время ответа её не выдаёт.
		if _, err := ac.passwordHasher.Check(ctx, password, ac.dummyHash); err != nil {
			return nil, err
		}
		return nil, apperrors.ErrInvalidCredentials
	}
	if err != nil {
		return nil, fmt.Errorf("поиск почты: %w", err)
	}
	ok, err := ac.passwordHasher.Check(ctx, password, user.PasswordHash)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, apperrors.ErrInvalidCredentials
	}
	return user, nil
}

// GetProfile возвращает пользователя или ErrUnauthorized, если его больше нет.
func (ac *AuthUseCase) GetProfile(ctx context.Context, userID uuid.UUID) (*domain.User, error) {
	user, err := ac.userRepo.FindByID(ctx, userID)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, apperrors.ErrUnauthorized
	}
	if err != nil {
		return nil, fmt.Errorf("чтение профиля: %w", err)
	}
	return user, nil
}

func (ac *AuthUseCase) ChangeNickname(ctx context.Context, userID uuid.UUID, nickname string) (*domain.User, error) {
	nickname, err := cleanNickname(nickname)
	if err != nil {
		return nil, err
	}
	user, err := ac.userRepo.UpdateNickname(ctx, userID, nickname)
	if errors.Is(err, apperrors.ErrNotFound) {
		return nil, apperrors.ErrUnauthorized
	}
	if err != nil {
		return nil, fmt.Errorf("смена ника: %w", err)
	}
	return user, nil
}

// codeHash подписывает код секретом сервера: простой хеш шести цифр легко перебрать.
func (ac *AuthUseCase) codeHash(id uuid.UUID, code string) []byte {
	mac := hmac.New(sha256.New, ac.codeSecret)
	mac.Write(id.Bytes())
	mac.Write([]byte(code))
	return mac.Sum(nil)
}

// nicknameSymbols: русские, казахские и английские буквы, цифры, пробел, дефис и
// подчёркивание. Тот же набор в миграции 0007_nickname_symbols.sql.
var nicknameSymbols = regexp.MustCompile(`^[а-яА-ЯёЁәғқңөұүһіӘҒҚҢӨҰҮҺІa-zA-Z0-9 _-]+$`)

// cleanNickname проверяет новый ник. При входе не вызывается: старые аккаунты
// входят с любым ником.
func cleanNickname(nickname string) (string, error) {
	badSymbols := apperrors.InvalidInput("В нике можно только буквы, цифры, пробел, дефис и подчёркивание")
	if !utf8.ValidString(nickname) {
		return "", badSymbols
	}
	nickname = strings.Join(strings.Fields(nickname), " ")
	if n := utf8.RuneCountInString(nickname); n < 2 || n > 20 {
		return "", apperrors.InvalidInput("Ник должен быть от 2 до 20 символов")
	}
	if !nicknameSymbols.MatchString(nickname) || strings.Trim(nickname, " _-") == "" {
		return "", badSymbols
	}
	if bannedNickname(nickname) {
		return "", apperrors.InvalidInput("Такой ник нельзя. Выберите другой.")
	}
	return nickname, nil
}

func checkPassword(password string) error {
	if len(password) < 8 || len(password) > 72 {
		return apperrors.InvalidInput("Пароль должен быть от 8 до 72 байт (русская буква занимает 2 байта)")
	}
	return nil
}

func cleanEmail(email string) (string, error) {
	email = strings.ToLower(strings.TrimSpace(email))
	invalid := apperrors.InvalidInput("Введите корректную почту")
	if len(email) > 254 {
		return "", invalid
	}
	for _, r := range email {
		if r > unicode.MaxASCII {
			return "", invalid
		}
	}
	parsed, err := mail.ParseAddress(email)
	if err != nil || parsed.Address != email || !strings.Contains(email[strings.LastIndex(email, "@")+1:], ".") {
		return "", invalid
	}
	return email, nil
}
