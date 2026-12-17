package app

import (
	"context"
	"math"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

// Deposit это входящий выход транзакции на адрес участника.
type Deposit struct {
	AmountZat int64
	// Confirmed: пополнение подтверждено сетью и зачислено в ledger.
	Confirmed bool
}

// FindMemberDeposit ищет входящее пополнение по txid и номеру выхода. Возвращает
// apperr.ErrNotFound, если такого пополнения нет, и domain.ErrDepositNotOwned, если оно есть,
// но сделано не на адрес участника memberID.
func (s *Service) FindMemberDeposit(ctx context.Context, fundID, memberID uuid.UUID, txid string, outputIndex uint32) (Deposit, error) {
	// В БД индекс выхода int32: больший индекс существовать не может.
	if outputIndex > math.MaxInt32 {
		return Deposit{}, apperr.ErrNotFound
	}
	row, err := s.Repo.IncomingRow(ctx, fundID, txid, int32(outputIndex))
	if err != nil {
		return Deposit{}, err
	}
	if row == nil {
		return Deposit{}, apperr.ErrNotFound
	}
	if row.MemberID == nil || *row.MemberID != memberID {
		return Deposit{}, domain.ErrDepositNotOwned
	}
	return Deposit{AmountZat: row.AmountZat, Confirmed: row.Status == StatusConfirmed}, nil
}
