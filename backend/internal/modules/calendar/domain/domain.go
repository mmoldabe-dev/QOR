// Package domain содержит правила календаря фонда: события, напоминания и производные записи.
package domain

import (
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	MaxTitleLength = 200
	// MaxRange ограничивает окно выдачи: ответ не растёт вместе с запросом.
	MaxRange = 366 * 24 * time.Hour
	// MaxEventsPerMember это число неудалённых предстоящих событий одного участника в фонде.
	MaxEventsPerMember = 500
)

type Visibility string

const (
	Personal Visibility = "personal"
	Fund     Visibility = "fund"
)

func (v Visibility) Valid() bool { return v == Personal || v == Fund }

type Event struct {
	ID                uuid.UUID
	FundID            uuid.UUID
	Title             string
	StartsAt          time.Time
	RemindAt          *time.Time
	Visibility        Visibility
	CreatedByMemberID uuid.UUID
	CreatedAt         time.Time
}

type Source string

const (
	SourceCustom   Source = "custom"
	SourceProposal Source = "proposal"
	SourceLoan     Source = "loan"
	SourceFund     Source = "fund"
)

// Заголовки записей без собственного названия.
const (
	TitleLoanDue  = "Срок возврата займа"
	TitleFundEnds = "Окончание фонда"
)

// Entry это запись выдачи: событие или производная запись. ID непрозрачен для клиента.
type Entry struct {
	ID         string
	Source     Source
	RefID      *uuid.UUID
	Title      string
	StartsAt   time.Time
	RemindAt   *time.Time
	Visibility Visibility
}

var ErrLimit = apperr.New(apperr.Conflict, "calendar_limit", "too many calendar events: delete old ones first")

// EntryID строит id записи из источника и идентификатора объекта.
func EntryID(source Source, id uuid.UUID) string { return string(source) + ":" + id.String() }

func NormalizeTitle(raw string) (string, error) {
	// NUL и битый UTF-8 Postgres не принимает: без проверки это была бы ошибка 500.
	if !utf8.ValidString(raw) || strings.ContainsRune(raw, 0) {
		return "", apperr.Invalid("title contains invalid characters")
	}
	title := strings.TrimSpace(raw)
	if n := utf8.RuneCountInString(title); n < 1 || n > MaxTitleLength {
		return "", apperr.Invalid("title must be 1 to 200 characters")
	}
	return title, nil
}

// ValidateReminder: напоминание ещё впереди и не позже самого события.
func ValidateReminder(remindAt *time.Time, startsAt, now time.Time) error {
	switch {
	case remindAt == nil:
		return nil
	case !remindAt.After(now):
		return apperr.Invalid("remind_at must be in the future")
	case remindAt.After(startsAt):
		return apperr.Invalid("remind_at must not be later than starts_at")
	}
	return nil
}

func ValidateRange(from, to time.Time) error {
	switch {
	case !to.After(from):
		return apperr.Invalid("to must be after from")
	case to.Sub(from) > MaxRange:
		return apperr.Invalid("the range must not exceed 366 days")
	}
	return nil
}

// CanCreate: личное событие создаёт любой участник, событие фонда owner, admin и member.
func CanCreate(role string, v Visibility) bool {
	if v == Personal {
		return true
	}
	return role == "owner" || role == "admin" || role == "member"
}

func CanManageFundEvents(role string) bool { return role == "owner" || role == "admin" }
