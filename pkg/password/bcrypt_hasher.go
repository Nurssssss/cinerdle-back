package password

import (
	apperrors "cinerdle-back/pkg/errors"
	"context"
	"log/slog"
	"runtime"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const maxWait = 5 * time.Second // сколько ждём очереди

// BcryptHasher считает не больше нескольких хешей сразу: каждый занимает ядро
// на доли секунды, и толпа входов остановила бы идущие игры.
type BcryptHasher struct {
	cost  int
	slots chan struct{}
}

func NewBcryptHasher(cost int) *BcryptHasher {
	// Одно ядро, если оно не единственное, остаётся остальному серверу.
	return &BcryptHasher{cost: cost, slots: make(chan struct{}, max(1, runtime.GOMAXPROCS(0)-1))}
}

func (bh *BcryptHasher) Hash(ctx context.Context, password string) (string, error) {
	if err := bh.acquire(ctx); err != nil {
		return "", err
	}
	defer bh.release()
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bh.cost)
	return string(hash), err
}

func (bh *BcryptHasher) Check(ctx context.Context, password, hash string) (bool, error) {
	if err := bh.acquire(ctx); err != nil {
		return false, err
	}
	defer bh.release()
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil, nil
}

// acquire ждёт свободного места. Не дождались: ErrServerBusy.
func (bh *BcryptHasher) acquire(ctx context.Context) error {
	timeout := time.NewTimer(maxWait)
	defer timeout.Stop()
	select {
	case bh.slots <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	case <-timeout.C:
		slog.Warn("проверка паролей перегружена, запрос отклонён")
		return apperrors.ErrServerBusy
	}
}

func (bh *BcryptHasher) release() { <-bh.slots }
