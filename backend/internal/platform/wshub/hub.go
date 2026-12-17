// Package wshub рассылает события фондов подключённым браузерам по WebSocket.
package wshub

import (
	"context"
	"encoding/json"
	"log/slog"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/google/uuid"
	"github.com/prometheus/client_golang/prometheus"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/outbox"
)

const (
	sendQueue    = 64
	writeTimeout = 10 * time.Second
	pingInterval = 30 * time.Second
)

// Membership это пара фонд и участник, по ней клиент получает события своих фондов.
type Membership struct{ FundID, MemberID uuid.UUID }

type Hub struct {
	log     *slog.Logger
	mu      sync.RWMutex
	clients map[*client]struct{}
	gauge   prometheus.Gauge
}

type client struct {
	userID uuid.UUID
	mu     sync.Mutex
	funds  map[uuid.UUID]uuid.UUID // фонд -> участник
	send   chan []byte
	cancel context.CancelFunc
}

func New(log *slog.Logger, registry prometheus.Registerer) (*Hub, error) {
	gauge := prometheus.NewGauge(prometheus.GaugeOpts{Name: "ws_connections", Help: "Open WebSocket connections."})
	if err := registry.Register(gauge); err != nil {
		return nil, err
	}
	return &Hub{log: log, clients: make(map[*client]struct{}), gauge: gauge}, nil
}

type envelope struct {
	ID         uuid.UUID       `json:"id"`
	Type       string          `json:"type"`
	FundID     uuid.UUID       `json:"fund_id"`
	OccurredAt time.Time       `json:"occurred_at"`
	Data       json.RawMessage `json:"data"`
}

// Serve ведёт соединение до его закрытия. Клиент получает события своих фондов.
func (h *Hub) Serve(ctx context.Context, conn *websocket.Conn, userID uuid.UUID, memberships []Membership) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	c := &client{userID: userID, funds: make(map[uuid.UUID]uuid.UUID), send: make(chan []byte, sendQueue), cancel: cancel}
	for _, m := range memberships {
		c.funds[m.FundID] = m.MemberID
	}
	h.add(c)
	defer h.remove(c)

	// Чтение нужно, чтобы обрабатывать ping, close и обрыв. Данные от клиента не принимаются.
	go func() {
		defer cancel()
		for {
			if _, _, err := conn.Read(ctx); err != nil {
				return
			}
		}
	}()

	ticker := time.NewTicker(pingInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			_ = conn.Close(websocket.StatusNormalClosure, "")
			return
		case msg := <-c.send:
			writeCtx, stop := context.WithTimeout(ctx, writeTimeout)
			err := conn.Write(writeCtx, websocket.MessageText, msg)
			stop()
			if err != nil {
				_ = conn.Close(websocket.StatusInternalError, "write failed")
				return
			}
		case <-ticker.C:
			pingCtx, stop := context.WithTimeout(ctx, writeTimeout)
			err := conn.Ping(pingCtx)
			stop()
			if err != nil {
				_ = conn.Close(websocket.StatusGoingAway, "ping failed")
				return
			}
		}
	}
}

func (h *Hub) add(c *client) {
	h.mu.Lock()
	h.clients[c] = struct{}{}
	h.mu.Unlock()
	h.gauge.Inc()
}

func (h *Hub) remove(c *client) {
	h.mu.Lock()
	delete(h.clients, c)
	h.mu.Unlock()
	h.gauge.Dec()
}

// Deliver рассылает событие. Медленного клиента, у которого очередь переполнилась, отключаем:
// он переподключится и перезапросит данные, остальные не ждут.
func (h *Hub) Deliver(_ context.Context, event outbox.Event) {
	message, err := json.Marshal(envelope{ID: event.ID, Type: event.Type, FundID: event.FundID, OccurredAt: event.OccurredAt.UTC(), Data: event.Data})
	if err != nil {
		h.log.Error("encode event", "error", err, "event_type", event.Type)
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for c := range h.clients {
		c.track(event)
		if !c.wants(event) {
			continue
		}
		select {
		case c.send <- message:
		default:
			h.log.Warn("websocket client is too slow, disconnecting", "fund_id", event.FundID)
			c.cancel()
		}
	}
}

// track обновляет состав фондов клиента по событиям вступления и выхода.
func (c *client) track(event outbox.Event) {
	if event.Type != "member.joined" && event.Type != "member.left" {
		return
	}
	var data struct {
		UserID   uuid.UUID `json:"user_id"`
		MemberID uuid.UUID `json:"member_id"`
	}
	if json.Unmarshal(event.Data, &data) != nil || data.UserID != c.userID {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if event.Type == "member.joined" {
		c.funds[event.FundID] = data.MemberID
	} else {
		delete(c.funds, event.FundID)
	}
}

func (c *client) wants(event outbox.Event) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	memberID, ok := c.funds[event.FundID]
	if !ok {
		return false
	}
	if len(event.MemberIDs) == 0 {
		return true
	}
	for _, id := range event.MemberIDs {
		if id == memberID {
			return true
		}
	}
	return false
}
