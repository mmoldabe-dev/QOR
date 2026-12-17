// Package app содержит сценарии чата фонда. Читать и писать могут все действующие участники,
// включая ограниченных: права на деньги чат не затрагивает.
package app

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/domain"
)

type Cursor struct {
	At time.Time
	ID uuid.UUID
}

type Page struct {
	Items      []domain.Message
	NextCursor *Cursor
}

type Repository interface {
	// LockAuthor берёт блокировку отправителя до конца транзакции: лимит частоты считается по таблице
	// сообщений, и два параллельных сообщения одного участника не должны пройти проверку вместе.
	LockAuthor(ctx context.Context, memberID uuid.UUID) error
	// CountSince возвращает число сообщений автора, созданных строго позже since.
	CountSince(ctx context.Context, memberID uuid.UUID, since time.Time) (int, error)
	Insert(ctx context.Context, m domain.Message) (domain.Message, error)
	List(ctx context.Context, fundID uuid.UUID, after *Cursor, limit int32) ([]domain.Message, error)
}

type Member struct{ ID uuid.UUID }

type Members interface {
	// Require возвращает apperr.ErrNotFound, если пользователь не действующий участник фонда.
	Require(ctx context.Context, fundID, userID uuid.UUID) (Member, error)
}

type Events interface {
	Publish(ctx context.Context, fundID uuid.UUID, eventType string, data any, memberIDs []uuid.UUID) error
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Service struct {
	repo    Repository
	members Members
	events  Events
	tx      Tx
	// OnPosted вызывается после коммита нового сообщения, для метрик.
	OnPosted func()
	// Now задаёт время сообщений; в тестах подменяется.
	Now func() time.Time
}

func NewService(repo Repository, members Members, events Events, tx Tx) *Service {
	return &Service{repo: repo, members: members, events: events, tx: tx, Now: time.Now}
}

// Post записывает сообщение. Аудита нет намеренно: чат слишком шумный, деньги он не двигает.
func (s *Service) Post(ctx context.Context, actor, fundID uuid.UUID, body string) (domain.Message, error) {
	body, err := domain.NormalizeBody(body)
	if err != nil {
		return domain.Message{}, err
	}
	var posted domain.Message
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		member, err := s.members.Require(ctx, fundID, actor)
		if err != nil {
			return err
		}
		if err := s.repo.LockAuthor(ctx, member.ID); err != nil {
			return err
		}
		// Время берём под блокировкой: порядок сообщений автора совпадает с порядком коммитов.
		now := s.Now().UTC().Truncate(time.Microsecond)
		recent, err := s.repo.CountSince(ctx, member.ID, now.Add(-domain.RateWindow))
		if err != nil {
			return err
		}
		if recent >= domain.RateLimit {
			return domain.ErrRateLimited
		}
		posted, err = s.repo.Insert(ctx, domain.Message{FundID: fundID, AuthorMemberID: member.ID, Body: body, CreatedAt: now})
		if err != nil {
			return err
		}
		event := map[string]any{"message_id": posted.ID, "author_member_id": posted.AuthorMemberID, "body": posted.Body}
		if err := s.events.Publish(ctx, fundID, "chat.message", event, nil); err != nil {
			return fmt.Errorf("publish chat.message: %w", err)
		}
		return nil
	})
	if err != nil {
		return domain.Message{}, err
	}
	if s.OnPosted != nil {
		s.OnPosted()
	}
	return posted, nil
}

// List возвращает сообщения от новых к старым.
func (s *Service) List(ctx context.Context, actor, fundID uuid.UUID, after *Cursor, limit int32) (Page, error) {
	if _, err := s.members.Require(ctx, fundID, actor); err != nil {
		return Page{}, err
	}
	rows, err := s.repo.List(ctx, fundID, after, limit+1)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: rows}
	if int32(len(rows)) > limit {
		page.Items = rows[:limit]
		last := page.Items[limit-1]
		page.NextCursor = &Cursor{At: last.CreatedAt, ID: last.ID}
	}
	return page, nil
}
