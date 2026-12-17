// Package app содержит сценарии календаря: события фонда, личные напоминания и выдача вместе
// с производными записями соседних модулей. Напоминания уходят в outbox в той же транзакции,
// где событие помечается отправленным: ровно один раз даже при нескольких воркерах и сбоях.
package app

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

const (
	// reminderBatch ограничивает одну транзакцию рассылки: пачка занимает строки, пока она открыта.
	reminderBatch = 100

	eventReminderDue = "reminder.due"
)

type Repository interface {
	// LockMember берёт блокировку календаря участника до конца транзакции.
	LockMember(ctx context.Context, memberID uuid.UUID) error
	// CountMember возвращает число неудалённых предстоящих событий участника.
	CountMember(ctx context.Context, memberID uuid.UUID) (int, error)
	Insert(ctx context.Context, e domain.Event) (domain.Event, error)
	// Get возвращает apperr.ErrNotFound, если события нет или оно удалено.
	Get(ctx context.Context, id uuid.UUID) (domain.Event, error)
	// Delete помечает событие удалённым и возвращает apperr.ErrNotFound, если оно уже удалено.
	Delete(ctx context.Context, id uuid.UUID) error
	// List возвращает события фонда и личные события memberID, начало которых в [from, to).
	List(ctx context.Context, fundID, memberID uuid.UUID, from, to time.Time) ([]domain.Event, error)
	// ClaimDue занимает до limit наступивших напоминаний и помечает их отправленными. Занятые
	// другой транзакцией строки пропускаются. Вызывать внутри транзакции.
	ClaimDue(ctx context.Context, limit int32) ([]Reminder, error)
}

// Reminder это занятое напоминание: что и кому отправить.
type Reminder struct {
	EventID    uuid.UUID
	FundID     uuid.UUID
	Title      string
	StartsAt   time.Time
	Visibility domain.Visibility
	AuthorID   uuid.UUID
}

type Member struct {
	ID   uuid.UUID
	Role string
}

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
}

type ProposalDeadline struct {
	ProposalID uuid.UUID
	Purpose    string
	ExpiresAt  time.Time
}

type Proposals interface {
	// OpenDeadlines возвращает сроки голосования открытых заявок фонда в [from, to).
	OpenDeadlines(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]ProposalDeadline, error)
}

type LoanDeadline struct {
	LoanID uuid.UUID
	DueAt  time.Time
}

type Loans interface {
	// DueLoans возвращает действующие займы фонда со сроком возврата в [from, to).
	DueLoans(ctx context.Context, fundID uuid.UUID, from, to time.Time) ([]LoanDeadline, error)
}

type Funds interface {
	// EndsAt возвращает дату окончания фонда; nil, если её нет.
	EndsAt(ctx context.Context, fundID uuid.UUID) (*time.Time, error)
}

type Auditor interface {
	Record(ctx context.Context, chainKey string, fundID, actor *uuid.UUID, action string, payload any) error
}

type Events interface {
	Publish(ctx context.Context, fundID uuid.UUID, eventType string, data any, memberIDs []uuid.UUID) error
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo      Repository
	members   Members
	proposals Proposals
	loans     Loans
	funds     Funds
	audit     Auditor
	events    Events
	tx        Tx
	now       func() time.Time
}

func NewService(repo Repository, members Members, proposals Proposals, loans Loans, funds Funds, audit Auditor, events Events, tx Tx) *Service {
	return &Service{repo: repo, members: members, proposals: proposals, loans: loans, funds: funds, audit: audit, events: events, tx: tx, now: time.Now}
}

type CreateInput struct {
	Title      string
	StartsAt   time.Time
	RemindAt   *time.Time
	Visibility domain.Visibility
}

func auditChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }

func (s *Service) Create(ctx context.Context, actor, fundID uuid.UUID, in CreateInput) (domain.Event, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return domain.Event{}, err
	}
	if !in.Visibility.Valid() {
		return domain.Event{}, apperr.Invalid("visibility must be personal or fund")
	}
	if !domain.CanCreate(member.Role, in.Visibility) {
		return domain.Event{}, apperr.ErrForbidden
	}
	title, err := domain.NormalizeTitle(in.Title)
	if err != nil {
		return domain.Event{}, err
	}
	if err := domain.ValidateReminder(in.RemindAt, in.StartsAt, s.now()); err != nil {
		return domain.Event{}, err
	}

	var created domain.Event
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.LockMember(ctx, member.ID); err != nil {
			return err
		}
		// Роль могла измениться, пока ждали блокировку.
		current, err := s.members.Require(ctx, fundID, actor)
		if err != nil {
			return err
		}
		if !domain.CanCreate(current.Role, in.Visibility) {
			return apperr.ErrForbidden
		}
		n, err := s.repo.CountMember(ctx, current.ID)
		if err != nil {
			return err
		}
		if n >= domain.MaxEventsPerMember {
			return domain.ErrLimit
		}
		created, err = s.repo.Insert(ctx, domain.Event{
			FundID: fundID, Title: title, StartsAt: in.StartsAt, RemindAt: in.RemindAt,
			Visibility: in.Visibility, CreatedByMemberID: current.ID,
		})
		if err != nil {
			return err
		}
		return s.audit.Record(ctx, auditChain(fundID), &fundID, &actor, "calendar.event_created", auditEvent(created))
	})
	return created, err
}

// Delete удаляет событие. Личное событие чужого участника не существует для вызывающего (404),
// событие фонда удаляют автор, owner и admin.
func (s *Service) Delete(ctx context.Context, actor, eventID uuid.UUID) error {
	event, err := s.repo.Get(ctx, eventID)
	if err != nil {
		return err
	}
	member, err := s.members.Require(ctx, event.FundID, actor)
	if err != nil {
		return err
	}
	isAuthor := event.CreatedByMemberID == member.ID
	switch {
	case isAuthor:
	case event.Visibility == domain.Personal:
		return apperr.ErrNotFound
	case !domain.CanManageFundEvents(member.Role):
		return apperr.ErrForbidden
	}
	return s.tx.Do(ctx, func(ctx context.Context) error {
		if err := s.repo.Delete(ctx, eventID); err != nil {
			return err
		}
		return s.audit.Record(ctx, auditChain(event.FundID), &event.FundID, &actor, "calendar.event_deleted", auditEvent(event))
	})
}

// Entries возвращает записи календаря в [from, to): события фонда, личные события вызывающего
// и производные записи, по возрастанию начала, при равенстве по id.
func (s *Service) Entries(ctx context.Context, actor, fundID uuid.UUID, from, to time.Time) ([]domain.Entry, error) {
	member, err := s.members.Require(ctx, fundID, actor)
	if err != nil {
		return nil, err
	}
	if err := domain.ValidateRange(from, to); err != nil {
		return nil, err
	}
	events, err := s.repo.List(ctx, fundID, member.ID, from, to)
	if err != nil {
		return nil, err
	}
	out := make([]domain.Entry, 0, len(events))
	for _, e := range events {
		out = append(out, domain.Entry{
			ID: domain.EntryID(domain.SourceCustom, e.ID), Source: domain.SourceCustom,
			Title: e.Title, StartsAt: e.StartsAt, RemindAt: e.RemindAt, Visibility: e.Visibility,
		})
	}

	deadlines, err := s.proposals.OpenDeadlines(ctx, fundID, from, to)
	if err != nil {
		return nil, fmt.Errorf("proposal deadlines: %w", err)
	}
	for _, d := range deadlines {
		out = append(out, derived(domain.SourceProposal, d.ProposalID, d.Purpose, d.ExpiresAt))
	}
	loans, err := s.loans.DueLoans(ctx, fundID, from, to)
	if err != nil {
		return nil, fmt.Errorf("due loans: %w", err)
	}
	for _, l := range loans {
		out = append(out, derived(domain.SourceLoan, l.LoanID, domain.TitleLoanDue, l.DueAt))
	}
	endsAt, err := s.funds.EndsAt(ctx, fundID)
	if err != nil {
		return nil, fmt.Errorf("fund end date: %w", err)
	}
	if endsAt != nil && !endsAt.Before(from) && endsAt.Before(to) {
		out = append(out, derived(domain.SourceFund, fundID, domain.TitleFundEnds, *endsAt))
	}

	slices.SortFunc(out, func(a, b domain.Entry) int {
		if c := a.StartsAt.Compare(b.StartsAt); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out, nil
}

func derived(source domain.Source, refID uuid.UUID, title string, at time.Time) domain.Entry {
	return domain.Entry{ID: domain.EntryID(source, refID), Source: source, RefID: &refID, Title: title, StartsAt: at, Visibility: domain.Fund}
}

// reminderData соответствует схеме события reminder.due.
type reminderData struct {
	EventID  uuid.UUID `json:"event_id"`
	Title    string    `json:"title"`
	StartsAt time.Time `json:"starts_at"`
}

// FireDue рассылает все наступившие напоминания и возвращает их число. Каждая пачка идёт своей
// транзакцией: занятие строк и запись событий в outbox фиксируются вместе, поэтому сбой между
// ними не теряет напоминание и не отправляет его дважды.
func (s *Service) FireDue(ctx context.Context) (int, error) {
	total := 0
	for {
		n, err := s.fireBatch(ctx)
		if err != nil {
			return total, err
		}
		total += n
		if n < reminderBatch {
			return total, nil
		}
	}
}

func (s *Service) fireBatch(ctx context.Context) (int, error) {
	var fired int
	err := s.tx.Do(ctx, func(ctx context.Context) error {
		due, err := s.repo.ClaimDue(ctx, reminderBatch)
		if err != nil {
			return err
		}
		for _, r := range due {
			// Личное напоминание получает только автор, напоминание фонда все участники.
			var audience []uuid.UUID
			if r.Visibility == domain.Personal {
				audience = []uuid.UUID{r.AuthorID}
			}
			data := reminderData{EventID: r.EventID, Title: r.Title, StartsAt: r.StartsAt}
			if err := s.events.Publish(ctx, r.FundID, eventReminderDue, data, audience); err != nil {
				return err
			}
		}
		fired = len(due)
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("fire reminders: %w", err)
	}
	return fired, nil
}

func auditEvent(e domain.Event) map[string]any {
	return map[string]any{"event_id": e.ID, "visibility": e.Visibility, "starts_at": e.StartsAt}
}
