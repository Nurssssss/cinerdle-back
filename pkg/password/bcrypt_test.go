package password

import (
	apperrors "cinerdle-back/pkg/errors"
	"context"
	"errors"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/crypto/bcrypt"
)

func TestHashAndCheck(t *testing.T) {
	h := NewBcryptHasher(bcrypt.MinCost)
	hash, err := h.Hash(t.Context(), "password1")
	if err != nil {
		t.Fatal(err)
	}
	for password, want := range map[string]bool{"password1": true, "password2": false} {
		if ok, err := h.Check(t.Context(), password, hash); ok != want || err != nil {
			t.Fatal(password, ok, err)
		}
	}
	if len(h.slots) != 0 {
		t.Fatal("место не освобождено")
	}
}

func TestHashingIsBounded(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h := NewBcryptHasher(bcrypt.MinCost)
		for range cap(h.slots) { // все места заняты
			h.slots <- struct{}{}
		}
		started := time.Now()
		if _, err := h.Hash(t.Context(), "password1"); !errors.Is(err, apperrors.ErrServerBusy) || time.Since(started) != maxWait {
			t.Fatal(err, time.Since(started))
		}
		ctx, cancel := context.WithCancel(t.Context())
		cancel()
		if _, err := h.Check(ctx, "password1", ""); !errors.Is(err, context.Canceled) {
			t.Fatal(err)
		}
		time.AfterFunc(time.Second, h.release)
		if _, err := h.Hash(t.Context(), "password1"); err != nil {
			t.Fatal("не дождались места", err)
		}
	})
}
