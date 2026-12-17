package services

import (
	"context"

	"github.com/google/uuid"

	equityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/app"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
)

// Адаптеры портов модуля вкладов. Пополнения отдаёт служба кошелька напрямую: её MemberDeposits
// совпадает с портом.

type equityMembers struct{ members *membershipapp.Service }

func (a equityMembers) Require(ctx context.Context, fundID, userID uuid.UUID) (equityapp.Member, error) {
	m, err := a.members.Require(ctx, fundID, userID)
	if err != nil {
		return equityapp.Member{}, err
	}
	return equityapp.Member{ID: m.ID}, nil
}

func (a equityMembers) ActiveMemberIDs(ctx context.Context, fundID uuid.UUID) ([]uuid.UUID, error) {
	members, err := a.members.ActiveMembers(ctx, fundID)
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(members))
	for i, m := range members {
		ids[i] = m.ID
	}
	return ids, nil
}

type equityLoans struct{ loans *loansapp.Service }

func (a equityLoans) EquityFigures(ctx context.Context, fundID uuid.UUID) (map[uuid.UUID]equityapp.Figures, error) {
	figures, err := a.loans.EquityFigures(ctx, fundID)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]equityapp.Figures, len(figures))
	for id, f := range figures {
		out[id] = equityapp.Figures{BorrowedZat: f.BorrowedZat, CoverPaidZat: f.CoverPaidZat, CoverReceivedZat: f.CoverReceivedZat}
	}
	return out, nil
}

func (a equityLoans) ActivePledged(ctx context.Context, fundID, memberID uuid.UUID) (int64, error) {
	return a.loans.ActivePledged(ctx, fundID, memberID)
}
