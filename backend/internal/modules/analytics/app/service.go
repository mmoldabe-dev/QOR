// Package app собирает аналитику фонда из чужих модулей через порты. Модуль ничего не пишет:
// данные принадлежат ledger, wallet и proposals, здесь они только складываются в один ответ.
package app

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Bucket string

const (
	BucketDay   Bucket = "day"
	BucketWeek  Bucket = "week"
	BucketMonth Bucket = "month"

	// MaxRange это наибольший диапазон запроса.
	MaxRange = 366 * 24 * time.Hour
	// TopRecipientsLimit это число получателей в ответе.
	TopRecipientsLimit = 10
)

var (
	ErrInvalidRange  = apperr.Invalid("from must be before to, and the range must not exceed 366 days")
	ErrInvalidBucket = apperr.Invalid("bucket must be one of day, week, month")
)

type Period struct {
	Start                                      time.Time
	InflowZat, OutflowZat, FeesZat, BalanceZat int64
}

type MemberDeposit struct {
	MemberID    uuid.UUID
	DepositsZat int64
}

type Recipient struct {
	Address  string
	TotalZat int64
	Count    int
}

type Report struct {
	Bucket        Bucket
	Series        []Period
	ByMember      []MemberDeposit
	TopRecipients []Recipient
}

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не действующий участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) error
}

type Ledger interface {
	// Series возвращает периоды, пересекающие [from, to), без пропусков.
	Series(ctx context.Context, fundID uuid.UUID, from, to time.Time, bucket Bucket) ([]Period, error)
}

type Deposits interface {
	// MemberDepositsBetween возвращает подтверждённые пополнения по участникам за [from, to).
	MemberDepositsBetween(ctx context.Context, fundID uuid.UUID, from, to time.Time) (map[uuid.UUID]int64, error)
}

type Recipients interface {
	TopRecipients(ctx context.Context, fundID uuid.UUID, from, to time.Time, limit int32) ([]Recipient, error)
}

type Service struct {
	members    Members
	ledger     Ledger
	deposits   Deposits
	recipients Recipients
}

func NewService(members Members, ledger Ledger, deposits Deposits, recipients Recipients) *Service {
	return &Service{members: members, ledger: ledger, deposits: deposits, recipients: recipients}
}

// Get собирает отчёт за [from, to). Пустой bucket означает месяц. Читать может любой участник фонда.
func (s *Service) Get(ctx context.Context, actor, fundID uuid.UUID, from, to time.Time, bucket Bucket) (Report, error) {
	if err := s.members.Require(ctx, fundID, actor); err != nil {
		return Report{}, err
	}
	if bucket == "" {
		bucket = BucketMonth
	}
	if bucket != BucketDay && bucket != BucketWeek && bucket != BucketMonth {
		return Report{}, ErrInvalidBucket
	}
	if !from.Before(to) || to.Sub(from) > MaxRange {
		return Report{}, ErrInvalidRange
	}
	series, err := s.ledger.Series(ctx, fundID, from, to, bucket)
	if err != nil {
		return Report{}, err
	}
	deposits, err := s.deposits.MemberDepositsBetween(ctx, fundID, from, to)
	if err != nil {
		return Report{}, err
	}
	top, err := s.recipients.TopRecipients(ctx, fundID, from, to, TopRecipientsLimit)
	if err != nil {
		return Report{}, err
	}
	byMember := make([]MemberDeposit, 0, len(deposits))
	for id, total := range deposits {
		byMember = append(byMember, MemberDeposit{MemberID: id, DepositsZat: total})
	}
	// Порядок детерминирован: крупные вклады первыми, при равенстве по идентификатору.
	slices.SortFunc(byMember, func(a, b MemberDeposit) int {
		if a.DepositsZat != b.DepositsZat {
			if a.DepositsZat > b.DepositsZat {
				return -1
			}
			return 1
		}
		return slices.Compare(a.MemberID[:], b.MemberID[:])
	})
	return Report{Bucket: bucket, Series: series, ByMember: byMember, TopRecipients: top}, nil
}
