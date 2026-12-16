// Package idempotency делает POST безопасным для повтора: тот же ключ и тот же запрос
// возвращают сохранённый ответ, тот же ключ с другим запросом это конфликт.
// Не использовать для ответов с секретами: ответ хранится в БД как есть.
package idempotency

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"regexp"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/idempotency/sqlcgen"
)

var (
	keyPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,128}$`)
	// ErrKeyReused: ключ уже использован с другим запросом.
	ErrKeyReused = apperr.New(apperr.Conflict, "idempotency_key_reused", "idempotency key was used for a different request")
)

type Store struct{ db *db.DB }

func NewStore(database *db.DB) *Store { return &Store{db: database} }

// ValidateKey проверяет формат заголовка Idempotency-Key.
func ValidateKey(key string) error {
	if !keyPattern.MatchString(key) {
		return apperr.Invalid("Idempotency-Key must be 1 to 128 characters of A-Z a-z 0-9 . _ ~ -")
	}
	return nil
}

// Do выполняет fn один раз для пары (пользователь, операция, ключ). fn и запись ключа
// идут одной транзакцией: либо сохранено всё, либо ничего. Параллельные повторы ждут первого.
// authorize вызывается до поиска сохранённого ответа, чтобы повтор не обходил проверку прав.
func Do[T any](ctx context.Context, s *Store, userID uuid.UUID, operation, key string, request any, authorize func(context.Context) error, fn func(context.Context) (T, error)) (T, error) {
	var zero T
	if err := ValidateKey(key); err != nil {
		return zero, err
	}
	if authorize != nil {
		if err := authorize(ctx); err != nil {
			return zero, err
		}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return zero, fmt.Errorf("encode request: %w", err)
	}
	hash := sha256.Sum256(body)

	var result T
	err = s.db.Do(ctx, func(ctx context.Context) error {
		q := sqlcgen.New(s.db.Q(ctx))
		if err := q.LockKey(ctx, userID.String()+"|"+operation+"|"+key); err != nil {
			return fmt.Errorf("lock idempotency key: %w", err)
		}
		saved, err := q.GetKey(ctx, sqlcgen.GetKeyParams{UserID: userID, Operation: operation, Key: key})
		switch {
		case err == nil:
			if !bytes.Equal(saved.RequestHash, hash[:]) {
				return ErrKeyReused
			}
			if err := json.Unmarshal(saved.ResponseBody, &result); err != nil {
				return fmt.Errorf("decode saved response: %w", err)
			}
			return nil
		case !db.IsNoRows(err):
			return fmt.Errorf("read idempotency key: %w", err)
		}
		if result, err = fn(ctx); err != nil {
			return err
		}
		response, err := json.Marshal(result)
		if err != nil {
			return fmt.Errorf("encode response: %w", err)
		}
		return q.SaveKey(ctx, sqlcgen.SaveKeyParams{UserID: userID, Operation: operation, Key: key, RequestHash: hash[:], StatusCode: 201, ResponseBody: response})
	})
	if err != nil {
		return zero, err
	}
	return result, nil
}
