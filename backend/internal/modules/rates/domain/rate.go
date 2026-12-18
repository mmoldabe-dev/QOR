// Package domain описывает справочный курс ZEC к тенге. Курс нужен только для показа
// приблизительной суммы: учёт фонда ведётся в zatoshi и от курса не зависит.
package domain

import (
	"errors"
	"math/big"
	"strings"
	"time"
)

type Source string

const (
	// SourceLive это значение публичного провайдера.
	SourceLive Source = "live"
	// SourceFallback это фиксированный курс из настроек сервера.
	SourceFallback Source = "fallback"
)

// Rate это курс в тенге за 1 ZEC. Value десятичная строка: деньги не проходят через float.
type Rate struct {
	Value     string
	Source    Source
	UpdatedAt time.Time
}

var ErrInvalidRate = errors.New("rate must be a positive decimal below 1e12 with at most 8 fraction digits")

const (
	maxRateLen  = 40
	rateDigits  = 8
	rateCeiling = 1_000_000_000_000
	// rateCeilingDigits это число цифр в целой части максимального курса.
	rateCeilingDigits = 12
)

// ParseRate разбирает число провайдера или настройки и приводит его к каноничной десятичной строке
// без экспоненты и хвостовых нулей. Длину ограничиваем до разбора: big.Rat раскрывает экспоненту.
func ParseRate(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || len(raw) > maxRateLen {
		return "", ErrInvalidRate
	}
	r, ok := new(big.Rat).SetString(raw)
	if !ok || r.Sign() <= 0 || r.Cmp(new(big.Rat).SetInt64(rateCeiling)) >= 0 {
		return "", ErrInvalidRate
	}
	out := r.FloatString(rateDigits)
	// Округление вверх могло дотянуть значение до потолка.
	if len(out) > rateCeilingDigits+1+rateDigits {
		return "", ErrInvalidRate
	}
	out = strings.TrimRight(out, "0")
	out = strings.TrimSuffix(out, ".")
	// Курс меньше 1e-8 округлился бы до нуля.
	if out == "" || out == "0" {
		return "", ErrInvalidRate
	}
	return out, nil
}
