// Package app отдаёт справочный курс ZEC к тенге: кэш в памяти, один запрос к провайдеру
// на всех ожидающих и фиксированный курс, когда провайдер недоступен.
package app

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/rates/domain"
)

const (
	// TTL это срок, в течение которого удачный курс считается свежим.
	TTL = 5 * time.Minute
	// RetryAfter не даёт сбойному провайдеру получать запрос на каждое обращение клиента.
	RetryAfter = 30 * time.Second
	// FetchTimeout ограничивает один запрос к провайдеру.
	FetchTimeout = 3 * time.Second
)

// Source возвращает каноничную десятичную строку курса (тенге за 1 ZEC).
type Source interface {
	Fetch(ctx context.Context) (string, error)
}

type Options struct {
	Source Source
	// Fallback это курс из настроек; разбирается и нормализуется при создании сервиса.
	Fallback string
	Logger   *slog.Logger
	// Now подменяется в тестах.
	Now func() time.Time
}

type Service struct {
	source   Source
	fallback domain.Rate
	logger   *slog.Logger
	now      func() time.Time
	group    singleflight.Group

	mu       sync.Mutex
	live     *domain.Rate
	failedAt time.Time
}

func New(o Options) (*Service, error) {
	value, err := domain.ParseRate(o.Fallback)
	if err != nil {
		return nil, fmt.Errorf("fallback rate: %w", err)
	}
	now := o.Now
	if now == nil {
		now = time.Now
	}
	return &Service{
		source:   o.Source,
		fallback: domain.Rate{Value: value, Source: domain.SourceFallback, UpdatedAt: now().UTC()},
		logger:   o.Logger,
		now:      now,
	}, nil
}

// Get никогда не возвращает ошибку: при сбое провайдера отдаётся последнее удачное значение, иначе fallback.
func (s *Service) Get(ctx context.Context) domain.Rate {
	if rate, ok := s.cached(); ok {
		return rate
	}
	// Запрос не привязан к контексту первого клиента: отмена одного не должна ломать остальных ожидающих.
	fetchCtx := context.WithoutCancel(ctx)
	v, _, _ := s.group.Do("zec-kzt", func() (any, error) {
		if rate, ok := s.cached(); ok {
			return rate, nil
		}
		return s.refresh(fetchCtx), nil
	})
	return v.(domain.Rate)
}

// cached возвращает значение без обращения к провайдеру: свежее, либо любое при недавнем сбое.
func (s *Service) cached() (domain.Rate, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if s.live != nil && now.Sub(s.live.UpdatedAt) < TTL {
		return *s.live, true
	}
	if !s.failedAt.IsZero() && now.Sub(s.failedAt) < RetryAfter {
		return s.best(), true
	}
	return domain.Rate{}, false
}

func (s *Service) refresh(ctx context.Context) domain.Rate {
	ctx, cancel := context.WithTimeout(ctx, FetchTimeout)
	defer cancel()
	value, err := s.source.Fetch(ctx)

	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		s.failedAt = s.now()
		s.logger.Warn("zec/kzt rate unavailable", "error", err, "serving_live", s.live != nil)
		return s.best()
	}
	s.failedAt = time.Time{}
	s.live = &domain.Rate{Value: value, Source: domain.SourceLive, UpdatedAt: s.now().UTC()}
	return *s.live
}

// best это последнее удачное значение или fallback. Вызывать под s.mu.
func (s *Service) best() domain.Rate {
	if s.live != nil {
		return *s.live
	}
	return s.fallback
}
