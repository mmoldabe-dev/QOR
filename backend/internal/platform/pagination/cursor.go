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
)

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
	invalid := apperr.Invalid("invalid cursor")
	raw, err := base64.RawURLEncoding.DecodeString(value)
	if err != nil {
		return nil, invalid
	}
	micro, id, found := strings.Cut(string(raw), "|")
	if !found {
		return nil, invalid
	}
	var us int64
	if _, err := fmt.Sscanf(micro, "%d", &us); err != nil {
		return nil, invalid
	}
	parsed, err := uuid.Parse(id)
	if err != nil {
		return nil, invalid
	}
	return &Cursor{At: time.UnixMicro(us).UTC(), ID: parsed}, nil
}

// Limit приводит limit из запроса к допустимому значению.
func Limit(requested *int32) int32 {
	if requested == nil {
		return DefaultLimit
	}
	return min(max(*requested, 1), MaxLimit)
}
