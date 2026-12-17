package app_test

import (
	"bytes"
	"slices"
	"testing"

	"github.com/google/uuid"

	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
)

// Состав читается страницами: участники с одинаковым временем вступления не теряются и не повторяются
// на границе страниц, а вышедшие в состав не входят.
func TestActiveMembersReadsTheWholeRosterAcrossPages(t *testing.T) {
	f := newFixture(t)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.svc.DB.Pool().Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	// Один оператор: у всех 1200 участников одно и то же joined_at, порядок задаёт только id.
	exec(`INSERT INTO users (email, name, password_hash) SELECT 'bulk' || g || '@x.test', 'bulk' || g, 'h' FROM generate_series(1, 1200) g`)
	exec(`INSERT INTO fund_members (fund_id, user_id, role) SELECT $1, id, 'member' FROM users WHERE email LIKE 'bulk%@x.test'`, f.fundID)
	var left uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, `UPDATE fund_members SET left_at = now() WHERE id = (SELECT id FROM fund_members WHERE fund_id = $1 AND role = 'member' ORDER BY id LIMIT 1) RETURNING id`, f.fundID).Scan(&left); err != nil {
		t.Fatal(err)
	}

	members, err := f.svc.Members.ActiveMembers(ctx, f.fundID)
	if err != nil {
		t.Fatal(err)
	}
	// owner, alice, bob, carol и 1200 новых без одного вышедшего (он мог оказаться и среди первых троих).
	if len(members) != 4+1200-1 {
		t.Fatalf("members = %d, want %d", len(members), 4+1200-1)
	}
	seen := map[uuid.UUID]bool{}
	for _, m := range members {
		if seen[m.ID] {
			t.Fatalf("member %s returned twice", m.ID)
		}
		if m.ID == left {
			t.Errorf("a member who left is in the roster")
		}
		seen[m.ID] = true
	}
	// Порядок вступления, при равном времени по id: так стоит курсор страниц.
	inOrder := slices.IsSortedFunc(members, func(a, b membership.Member) int {
		if c := a.JoinedAt.Compare(b.JoinedAt); c != 0 {
			return c
		}
		return bytes.Compare(a.ID[:], b.ID[:])
	})
	if !inOrder {
		t.Error("the roster is not in joining order")
	}
}
