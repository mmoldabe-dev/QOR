package pgtest

import (
	"context"
	"os"
	"testing"
)

func TestMain(m *testing.M) { os.Exit(Run(m)) }

func TestNewGivesMigratedIsolatedDatabases(t *testing.T) {
	ctx := context.Background()
	a, b := New(t), New(t)

	if _, err := a.Exec(ctx, `INSERT INTO users(email,name,password_hash) VALUES ('a@x.io','A','h')`); err != nil {
		t.Fatal(err)
	}
	var inA, inB int
	if err := a.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&inA); err != nil {
		t.Fatal(err)
	}
	if err := b.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&inB); err != nil {
		t.Fatal(err)
	}
	if inA != 1 || inB != 0 {
		t.Errorf("users in A = %d, in B = %d, want 1 and 0", inA, inB)
	}
	var river int
	if err := a.QueryRow(ctx, `SELECT count(*) FROM river_job`).Scan(&river); err != nil {
		t.Errorf("river tables are missing: %v", err)
	}
}
