// Package pagination кодирует курсор страницы: время и идентификатор последней записи.
package pagination

import (
	"encoding/base64"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	DefaultLimit = 20
	MaxLimit     = 100

	maxKeyLength = 128
)

var errInvalidCursor = apperr.Invalid("invalid cursor")

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

func (c Cursor) Encode() string {
	raw := fmt.Sprintf("%d|%s", c.At.UnixMicro(), c.ID)
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

// Decode разбирает курсор. Пустая строка означает первую страницу.
func Decode(value string) (*Cursor, error) {
	if value == "" {
		return nil, nil
	}
	at, key, err := split(value)
	if err != nil {
		return nil, err
	}
	parsed, err := uuid.Parse(key)
	if err != nil {
		return nil, errInvalidCursor
	}
	return &Cursor{At: at, ID: parsed}, nil
}

// TextCursor устроен как Cursor, но ключом служит строка, например txid.
type TextCursor struct {
	At  time.Time
	Key string
}

func (c TextCursor) Encode() string {
	return base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil, "%d|%s", c.At.UnixMicro(), c.Key))
}

// DecodeText разбирает курсор с текстовым ключом. Пустая строка означает первую страницу.
func DecodeText(value string) (*TextCursor, error) {
	if value == "" {
		return nil, nil
	}
	at, key, err := split(value)
	if err != nil {
		return nil, err
	}
	if key == "" || len(key) > maxKeyLength {
		return nil, errInvalidCursor
	}
	return &TextCursor{At: at, Key: key}, nil
}

func split(value string) (time.Time, string, error) {
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return time.Time{}, "", errInvalidCursor
	}
	micro, key, found := strings.Cut(string(raw), "|")
	if !found {
		return time.Time{}, "", errInvalidCursor
	}
	var us int64
	if _, err := fmt.Sscanf(micro, "%d", &us); err != nil {
		return time.Time{}, "", errInvalidCursor
	}
	return time.UnixMicro(us).UTC(), key, nil
}

// Limit приводит limit из запроса к допустимому значению.
func Limit(requested *int32) int32 {
	if requested == nil {
		return DefaultLimit
	}
	return min(max(*requested, 1), MaxLimit)
}
