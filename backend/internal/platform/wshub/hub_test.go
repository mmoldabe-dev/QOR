package wshub

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/outbox"
)

func newTestClient(userID uuid.UUID, funds map[uuid.UUID]uuid.UUID) (*client, *bool) {
	cancelled := false
	return &client{userID: userID, funds: funds, send: make(chan []byte, sendQueue), cancel: func() { cancelled = true }}, &cancelled
}

func newHub(t *testing.T) *Hub {
	t.Helper()
	hub, err := New(slog.New(slog.NewJSONHandler(io.Discard, nil)), prometheus.NewRegistry())
	if err != nil {
		t.Fatal(err)
	}
	return hub
}

func event(fundID uuid.UUID, kind string, data any, members ...uuid.UUID) outbox.Event {
	raw, _ := json.Marshal(data)
	return outbox.Event{ID: uuid.New(), FundID: fundID, Type: kind, Data: raw, MemberIDs: members, OccurredAt: time.Now()}
}

func TestDeliverFiltersByFundAndMember(t *testing.T) {
	hub := newHub(t)
	fundA, fundB := uuid.New(), uuid.New()
	memberA1, memberA2 := uuid.New(), uuid.New()
	one, _ := newTestClient(uuid.New(), map[uuid.UUID]uuid.UUID{fundA: memberA1})
	two, _ := newTestClient(uuid.New(), map[uuid.UUID]uuid.UUID{fundA: memberA2})
	other, _ := newTestClient(uuid.New(), map[uuid.UUID]uuid.UUID{fundB: uuid.New()})
	for _, c := range []*client{one, two, other} {
		hub.add(c)
	}

	hub.Deliver(context.Background(), event(fundA, "proposal.created", nil))
	hub.Deliver(context.Background(), event(fundA, "signing.package_ready", nil, memberA1))
	if len(one.send) != 2 || len(two.send) != 1 || len(other.send) != 0 {
		t.Errorf("queues = %d %d %d, want 2 1 0", len(one.send), len(two.send), len(other.send))
	}
}

func TestJoinAndLeaveChangeSubscriptions(t *testing.T) {
	hub := newHub(t)
	fundID, userID, memberID := uuid.New(), uuid.New(), uuid.New()
	c, _ := newTestClient(userID, map[uuid.UUID]uuid.UUID{})
	hub.add(c)

	hub.Deliver(context.Background(), event(fundID, "member.joined", map[string]any{"user_id": userID, "member_id": memberID}))
	if len(c.send) != 1 {
		t.Fatalf("a new member did not receive their own join event (%d)", len(c.send))
	}
	hub.Deliver(context.Background(), event(fundID, "deposit.detected", nil))
	hub.Deliver(context.Background(), event(fundID, "member.left", map[string]any{"user_id": userID, "member_id": memberID}))
	hub.Deliver(context.Background(), event(fundID, "deposit.detected", nil))
	if len(c.send) != 2 { // joined, deposit; вышедший участник событий больше не получает, даже о своём выходе
		t.Errorf("queue = %d, want 2 (nothing after leaving)", len(c.send))
	}
	// Событие о вступлении другого пользователя подписку не меняет.
	stranger, _ := newTestClient(uuid.New(), map[uuid.UUID]uuid.UUID{})
	hub.add(stranger)
	hub.Deliver(context.Background(), event(fundID, "member.joined", map[string]any{"user_id": uuid.New(), "member_id": uuid.New()}))
	if len(stranger.send) != 0 {
		t.Error("another user's join subscribed this client")
	}
}

func TestSlowClientIsDroppedAndOthersContinue(t *testing.T) {
	hub := newHub(t)
	fundID, memberID := uuid.New(), uuid.New()
	slow, slowCancelled := newTestClient(uuid.New(), map[uuid.UUID]uuid.UUID{fundID: memberID})
	fast, fastCancelled := newTestClient(uuid.New(), map[uuid.UUID]uuid.UUID{fundID: memberID})
	hub.add(slow)
	hub.add(fast)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for range sendQueue + 5 {
			hub.Deliver(context.Background(), event(fundID, "deposit.detected", nil))
			select { // быстрый клиент читает
			case <-fast.send:
			default:
			}
		}
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Deliver blocked on a slow client")
	}
	if !*slowCancelled {
		t.Error("slow client was not disconnected")
	}
	if *fastCancelled {
		t.Error("fast client was disconnected")
	}
}
