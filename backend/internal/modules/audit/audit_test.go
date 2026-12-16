package audit_test

import (
	"context"
	"os"
	"sync"
	"testing"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/audit"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

func setup(t *testing.T) (*audit.Service, *db.DB) {
	t.Helper()
	database := db.New(pgtest.New(t))
	return audit.New(database), database
}

func record(t *testing.T, svc *audit.Service, chain string, n int) {
	t.Helper()
	for i := range n {
		if err := svc.Record(ctx, chain, nil, nil, "test.action", map[string]int{"i": i}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEmptyAndValidChain(t *testing.T) {
	svc, _ := setup(t)
	if got, err := svc.Verify(ctx, "fund:none"); err != nil || !got.Valid || got.Entries != 0 {
		t.Errorf("empty chain: %+v, %v", got, err)
	}
	record(t, svc, "fund:a", 5)
	if got, err := svc.Verify(ctx, "fund:a"); err != nil || !got.Valid || got.Entries != 5 {
		t.Errorf("valid chain: %+v, %v", got, err)
	}
}

func TestDatabaseRejectsEditingAndDeleting(t *testing.T) {
	svc, database := setup(t)
	record(t, svc, "fund:a", 2)
	if _, err := database.Pool().Exec(ctx, `UPDATE audit_log SET action = 'x.forged'`); err == nil {
		t.Error("UPDATE of audit_log succeeded")
	}
	if _, err := database.Pool().Exec(ctx, `DELETE FROM audit_log`); err == nil {
		t.Error("DELETE of audit_log succeeded")
	}
	if _, err := database.Pool().Exec(ctx, `TRUNCATE audit_log`); err == nil {
		t.Error("TRUNCATE of audit_log succeeded")
	}
}

// Даже если кто-то с правами владельца отключил триггер, подмену видно при проверке.
func TestVerifyDetectsTampering(t *testing.T) {
	for name, tamper := range map[string]string{
		"payload edited": `UPDATE audit_log SET payload = '{"i":99}' WHERE chain_key = 'fund:a' AND seq = 3`,
		"action edited":  `UPDATE audit_log SET action = 'forged.action' WHERE chain_key = 'fund:a' AND seq = 3`,
		"entry deleted":  `DELETE FROM audit_log WHERE chain_key = 'fund:a' AND seq = 3`,
		"last deleted":   `DELETE FROM audit_log WHERE chain_key = 'fund:a' AND seq = 5`,
		"hash replaced":  `UPDATE audit_log SET hash = decode(repeat('00', 32), 'hex') WHERE chain_key = 'fund:a' AND seq = 3`,
	} {
		t.Run(name, func(t *testing.T) {
			svc, database := setup(t)
			record(t, svc, "fund:a", 5)
			record(t, svc, "fund:b", 2)
			for _, stmt := range []string{`ALTER TABLE audit_log DISABLE TRIGGER USER`, tamper} {
				if _, err := database.Pool().Exec(ctx, stmt); err != nil {
					t.Fatal(err)
				}
			}
			got, err := svc.Verify(ctx, "fund:a")
			if err != nil {
				t.Fatal(err)
			}
			if name == "last deleted" {
				// Удаление хвоста цепочки по самой цепочке не видно: она остаётся целой, но короче.
				if !got.Valid || got.Entries != 4 {
					t.Errorf("result = %+v, want a valid shorter chain", got)
				}
				return
			}
			if got.Valid || got.BrokenSeq != 3 {
				t.Errorf("result = %+v, want broken at seq 3", got)
			}
			if other, _ := svc.Verify(ctx, "fund:b"); !other.Valid {
				t.Error("tampering with one chain broke another chain")
			}
		})
	}
}

func TestConcurrentRecordsKeepChainIntact(t *testing.T) {
	svc, _ := setup(t)
	var wg sync.WaitGroup
	for range 30 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := svc.Record(ctx, "fund:c", nil, nil, "test.action", map[string]string{"k": "v"}); err != nil {
				t.Errorf("record: %v", err)
			}
		}()
	}
	wg.Wait()
	if got, err := svc.Verify(ctx, "fund:c"); err != nil || !got.Valid || got.Entries != 30 {
		t.Errorf("chain after concurrent records: %+v, %v", got, err)
	}
}
