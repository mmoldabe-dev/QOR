package pagination_test

import (
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pagination"
)

func TestTextCursorRoundTripKeepsMicroseconds(t *testing.T) {
	in := pagination.TextCursor{At: time.Date(2026, 1, 2, 3, 4, 5, 123456000, time.UTC), Key: strings.Repeat("ab", 32)}
	out, err := pagination.DecodeText(in.Encode())
	if err != nil || out == nil || !out.At.Equal(in.At) || out.Key != in.Key {
		t.Fatalf("decoded = %+v, %v, want %+v", out, err, in)
	}
	if first, err := pagination.DecodeText(""); first != nil || err != nil {
		t.Errorf("empty cursor = %+v, %v, want the first page", first, err)
	}
}

func TestDecodeRejectsMalformedCursors(t *testing.T) {
	raw := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	for _, bad := range []string{"!!!", raw("no-separator"), raw("abc|key"), raw("1700000000000000|"), raw("1700000000000000|" + strings.Repeat("a", 200))} {
		if _, err := pagination.DecodeText(bad); err == nil {
			t.Errorf("DecodeText(%q) accepted", bad)
		} else if appErr, ok := apperr.As(err); !ok || appErr.Kind != apperr.Validation {
			t.Errorf("DecodeText(%q) err = %v, want a validation error", bad, err)
		}
	}
	// Курсор с uuid остаётся рабочим для Decode, а текстовый ключ в нём недопустим.
	id := uuid.New()
	if c, err := pagination.Decode(pagination.Cursor{At: time.Now(), ID: id}.Encode()); err != nil || c.ID != id {
		t.Errorf("Decode = %+v, %v", c, err)
	}
	if _, err := pagination.Decode(pagination.TextCursor{At: time.Now(), Key: "not-a-uuid"}.Encode()); err == nil {
		t.Error("Decode accepted a non-uuid key")
	}
}
