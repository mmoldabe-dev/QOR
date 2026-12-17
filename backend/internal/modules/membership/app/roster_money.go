package app

import (
	"context"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
)

// rosterPage это размер страницы при чтении всего состава фонда.
const rosterPage = 500

// ActiveMembers возвращает всех действующих участников фонда в порядке вступления. Права проверяет
// вызывающий: метод нужен модулям, которые считают по всему составу.
func (s *Service) ActiveMembers(ctx context.Context, fundID uuid.UUID) ([]domain.Member, error) {
	var out []domain.Member
	var after *Cursor
	for {
		rows, err := s.repo.List(ctx, fundID, after, rosterPage)
		if err != nil {
			return nil, err
		}
		out = append(out, rows...)
		if len(rows) < rosterPage {
			return out, nil
		}
		last := rows[len(rows)-1]
		after = &Cursor{At: last.JoinedAt, ID: last.ID}
	}
}
