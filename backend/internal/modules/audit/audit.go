// Package audit ведёт журнал действий с цепочкой хешей: незаметно изменить, вставить
// или удалить запись нельзя, проверка пересчитывает всю цепочку.
package audit

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/audit/adapters/postgres/sqlcgen"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
)

const verifyPageSize = 1000

type Service struct {
	db  *db.DB
	now func() time.Time
}

func New(database *db.DB) *Service { return &Service{db: database, now: time.Now} }

func FundChain(fundID uuid.UUID) string { return "fund:" + fundID.String() }
func UserChain(userID uuid.UUID) string { return "user:" + userID.String() }

type Verification struct {
	Valid     bool
	Entries   int64
	BrokenSeq int64
}

// Record добавляет запись в цепочку. Вызывать нужно внутри транзакции изменения: запись
// появится вместе с ним. Параллельные записи одной цепочки выстраиваются блокировкой.
func (s *Service) Record(ctx context.Context, chainKey string, fundID, actor *uuid.UUID, action string, payload any) error {
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("encode audit payload: %w", err)
	}
	return s.db.Do(ctx, func(ctx context.Context) error {
		q := sqlcgen.New(s.db.Q(ctx))
		if err := q.LockChain(ctx, chainKey); err != nil {
			return fmt.Errorf("lock audit chain: %w", err)
		}
		seq, prev := int64(1), make([]byte, sha256.Size)
		head, err := q.GetChainHead(ctx, chainKey)
		switch {
		case err == nil:
			seq, prev = head.Seq+1, head.Hash
		case !db.IsNoRows(err):
			return fmt.Errorf("read audit chain head: %w", err)
		}
		createdAt := s.now().UTC().Truncate(time.Microsecond)
		hash := entryHash(prev, seq, fundID, actor, action, string(body), createdAt)
		return q.InsertAuditEntry(ctx, sqlcgen.InsertAuditEntryParams{
			ChainKey: chainKey, Seq: seq, FundID: nullUUID(fundID), ActorUserID: nullUUID(actor),
			Action: action, Payload: string(body), CreatedAt: createdAt, PrevHash: prev, Hash: hash,
		})
	})
}

// Verify пересчитывает цепочку и находит первую нарушенную запись.
func (s *Service) Verify(ctx context.Context, chainKey string) (Verification, error) {
	q := sqlcgen.New(s.db.Q(ctx))
	result := Verification{Valid: true}
	prev, expectedSeq := make([]byte, sha256.Size), int64(1)
	for {
		rows, err := q.ListChainFrom(ctx, sqlcgen.ListChainFromParams{ChainKey: chainKey, AfterSeq: expectedSeq - 1, PageSize: verifyPageSize})
		if err != nil {
			return Verification{}, fmt.Errorf("read audit chain: %w", err)
		}
		for _, row := range rows {
			var fund, actor *uuid.UUID
			if row.FundID.Valid {
				fund = &row.FundID.UUID
			}
			if row.ActorUserID.Valid {
				actor = &row.ActorUserID.UUID
			}
			want := entryHash(prev, row.Seq, fund, actor, row.Action, row.Payload, row.CreatedAt)
			if row.Seq != expectedSeq || !bytes.Equal(row.PrevHash, prev) || !bytes.Equal(row.Hash, want) {
				return Verification{Valid: false, Entries: result.Entries, BrokenSeq: expectedSeq}, nil
			}
			prev, expectedSeq = row.Hash, expectedSeq+1
			result.Entries++
		}
		if len(rows) < verifyPageSize {
			return result, nil
		}
	}
}

func nullUUID(id *uuid.UUID) uuid.NullUUID {
	if id == nil {
		return uuid.NullUUID{}
	}
	return uuid.NullUUID{UUID: *id, Valid: true}
}

// entryHash хеширует поля с длиной перед каждым, чтобы границы полей были однозначны.
func entryHash(prev []byte, seq int64, fund, actor *uuid.UUID, action, payload string, createdAt time.Time) []byte {
	h := sha256.New()
	write := func(b []byte) {
		var size [8]byte
		binary.BigEndian.PutUint64(size[:], uint64(len(b)))
		h.Write(size[:])
		h.Write(b)
	}
	write(prev)
	write([]byte(fmt.Sprint(seq)))
	for _, id := range []*uuid.UUID{fund, actor} {
		if id == nil {
			write(nil)
		} else {
			write(id[:])
		}
	}
	write([]byte(action))
	write([]byte(payload))
	write([]byte(fmt.Sprint(createdAt.UnixMicro())))
	return h.Sum(nil)
}
