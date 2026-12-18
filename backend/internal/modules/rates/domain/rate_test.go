package domain_test

import (
	"testing"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/domain"
)

func TestParseRate(t *testing.T) {
	valid := map[string]string{
		"18250.37":        "18250.37",
		" 20000 ":         "20000",
		"20000.000":       "20000",
		"1.8e4":           "18000",
		"0.12345678":      "0.12345678",
		"0.123456789":     "0.12345679",
		"18250.370000001": "18250.37",
	}
	for in, want := range valid {
		got, err := domain.ParseRate(in)
		if err != nil || got != want {
			t.Errorf("ParseRate(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"", "0", "-5", "abc", "NaN", "Inf", "1e12", "1e1000000000", "0.000000001", "999999999999.9999999999999999999999999"} {
		if got, err := domain.ParseRate(in); err == nil {
			t.Errorf("ParseRate(%q) = %q, want error", in, got)
		}
	}
}
