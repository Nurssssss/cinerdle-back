// Package errors содержит ошибки, которые можно показать клиенту.
package errors

// AppError это ошибка с кодом из docs/API.md и текстом для пользователя.
type AppError struct {
	Code    string
	Message string
}

func (e *AppError) Error() string { return e.Code + ": " + e.Message }

// InvalidInput создаёт ошибку проверки ввода с понятным пояснением.
func InvalidInput(message string) *AppError {
	return &AppError{Code: "invalid_input", Message: message}
}

var (
	ErrUnauthorized       = &AppError{"unauthorized", "Нужно войти"}
	ErrInvalidCredentials = &AppError{"invalid_credentials", "Неверная почта или пароль"}
	ErrEmailTaken         = &AppError{"email_taken", "Эта почта уже зарегистрирована"}
	ErrNicknameTaken      = &AppError{"nickname_taken", "Этот ник уже занят"}
	ErrCodeInvalid        = &AppError{"code_invalid", "Неверный код"}
	ErrCodeExpired        = &AppError{"code_expired", "Код больше не действует, запросите новый"}
	ErrServerBusy         = &AppError{"rate_limited", "Сервер сейчас занят, попробуйте через минуту"}
	ErrResetInvalid       = &AppError{"reset_invalid", "Ссылка не действует, запросите новую"}
	ErrInviteNotFound     = &AppError{"invite_not_found", "Приглашение не найдено, истекло или уже использовано"}
	ErrNotFound           = &AppError{"not_found", "Не найдено"}
	ErrRateLimited        = &AppError{"rate_limited", "Слишком много запросов, подождите немного"}
	ErrInternal           = &AppError{"internal", "Внутренняя ошибка сервера"}
	ErrTMDbUnavailable    = &AppError{"tmdb_unavailable", "База фильмов сейчас недоступна"}
	ErrEmailUnavailable   = &AppError{"email_unavailable", "Не получается отправить письмо, регистрация временно недоступна"}
)
