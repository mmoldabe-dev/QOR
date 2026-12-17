package app

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// Recipient это получатель подтверждённых выплат.
type Recipient struct {
	Address  string
	TotalZat int64
	Count    int
}

type RecipientsRepository interface {
	// TopRecipients возвращает не больше limit получателей по убыванию суммы, затем числа выплат и адреса.
	TopRecipients(ctx context.Context, fundID uuid.UUID, from, to time.Time, limit int32) ([]Recipient, error)
}

// Analytics читает заявки для отчётов и ничего не меняет.
type Analytics struct{ repo RecipientsRepository }

func NewAnalytics(repo RecipientsRepository) *Analytics { return &Analytics{repo: repo} }

// TopRecipients считает подтверждённые расходы, возмещения и займы за [from, to) по адресу получателя.
// Заявки по статусу confirmed датируются последним изменением статуса. Права проверяет вызывающий.
func (a *Analytics) TopRecipients(ctx context.Context, fundID uuid.UUID, from, to time.Time, limit int32) ([]Recipient, error) {
	return a.repo.TopRecipients(ctx, fundID, from, to, limit)
}
