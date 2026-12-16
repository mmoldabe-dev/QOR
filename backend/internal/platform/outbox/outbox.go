// Package outbox пишет события в БД в той же транзакции, что и изменение, и рассылает их
// отдельным заданием. Доставка минимум один раз: клиент отбрасывает дубли по id события.
package outbox

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/outbox/sqlcgen"
)

type Event struct {
	ID         uuid.UUID
	FundID     uuid.UUID
	Type       string
	Data       json.RawMessage
	MemberIDs  []uuid.UUID // пусто: событие видят все участники фонда
	OccurredAt time.Time
}

type Store struct{ db *db.DB }

func NewStore(database *db.DB) *Store { return &Store{db: database} }

// Publish добавляет событие. Вызывать внутри транзакции изменения.
func (s *Store) Publish(ctx context.Context, fundID uuid.UUID, eventType string, data any, memberIDs []uuid.UUID) error {
	body, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("encode event data: %w", err)
	}
	err = sqlcgen.New(s.db.Q(ctx)).InsertEvent(ctx, sqlcgen.InsertEventParams{FundID: fundID, Type: eventType, Data: body, MemberIds: memberIDs})
	if err != nil {
		return fmt.Errorf("insert outbox event: %w", err)
	}
	return nil
}

// Deliverer получает события для рассылки клиентам.
type Deliverer interface {
	Deliver(ctx context.Context, event Event)
}

// Relay забирает неотправленные события пачкой и отдаёт Deliverer. SKIP LOCKED позволяет
// запускать несколько экземпляров. Если рассылка прервётся до коммита, события уйдут повторно.
func (s *Store) Relay(ctx context.Context, batchSize int32, target Deliverer) (int, error) {
	published := 0
	err := s.db.Do(ctx, func(ctx context.Context) error {
		q := sqlcgen.New(s.db.Q(ctx))
		rows, err := q.ClaimEvents(ctx, batchSize)
		if err != nil {
			return fmt.Errorf("claim outbox events: %w", err)
		}
		if len(rows) == 0 {
			return nil
		}
		ids := make([]int64, 0, len(rows))
		for _, row := range rows {
			target.Deliver(ctx, Event{ID: row.EventID, FundID: row.FundID, Type: row.Type, Data: row.Data, MemberIDs: row.MemberIds, OccurredAt: row.OccurredAt})
			ids = append(ids, row.ID)
		}
		if err := q.MarkEventsPublished(ctx, ids); err != nil {
			return fmt.Errorf("mark outbox events published: %w", err)
		}
		published = len(rows)
		return nil
	})
	return published, err
}
