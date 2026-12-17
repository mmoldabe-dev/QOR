package app_test

import (
	"testing"

	"github.com/google/uuid"

	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	ledgerdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
)

// В чистый вклад идут только подтверждённые входящие на адрес участника: ожидающие, отказавшие,
// исходящие, пополнения на общий адрес фонда и чужие фонды в сумму не попадают.
func TestMemberDepositsCountsOnlyConfirmedIncomingOfMembers(t *testing.T) {
	f := newFixture(t).ready()
	aliceAddress, ownerAddress := f.address(f.alice), f.address(f.owner)

	if got, err := f.svc.Wallet.MemberDeposits(ctx, f.fundID); err != nil || len(got) != 0 {
		t.Fatalf("deposits of a fund without income = %v, err %v, want none", got, err)
	}

	insert := func(fundID uuid.UUID, tx string, output int, direction string, amount int64, address *string, member *uuid.UUID, status string) {
		t.Helper()
		f.exec(`INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`, fundID, tx, output, direction, amount, address, member, status)
	}
	insert(f.fundID, txid(1), 0, "incoming", 500, &aliceAddress, &f.aliceMem, "confirmed")
	insert(f.fundID, txid(1), 1, "incoming", 300, &aliceAddress, &f.aliceMem, "confirmed")
	insert(f.fundID, txid(2), 0, "incoming", 900, &aliceAddress, &f.aliceMem, "pending")
	insert(f.fundID, txid(3), 0, "incoming", 40, &ownerAddress, &f.ownerMem, "confirmed")
	fundAddress := "utest1fundaddress"
	insert(f.fundID, txid(4), 0, "incoming", 9_000, &fundAddress, nil, "confirmed")
	insert(f.fundID, txid(5), 0, "outgoing", 700, nil, nil, "confirmed")

	other, err := f.svc.Funds.Create(ctx, f.owner, fundsapp.CreateInput{Name: "Другой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	var otherMember uuid.UUID
	if err := f.svc.DB.Pool().QueryRow(ctx, "SELECT id FROM fund_members WHERE fund_id = $1 AND user_id = $2", other.ID, f.owner).Scan(&otherMember); err != nil {
		t.Fatal(err)
	}
	otherAddress := "utest1otherfund"
	insert(other.ID, txid(6), 0, "incoming", 5_000, &otherAddress, &otherMember, "confirmed")

	got, err := f.svc.Wallet.MemberDeposits(ctx, f.fundID)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[f.aliceMem] != 800 || got[f.ownerMem] != 40 {
		t.Errorf("deposits = %v, want alice 800 and owner 40 only", got)
	}
	otherDeposits, err := f.svc.Wallet.MemberDeposits(ctx, other.ID)
	if err != nil || len(otherDeposits) != 1 || otherDeposits[otherMember] != 5_000 {
		t.Errorf("deposits of the other fund = %v, err %v", otherDeposits, err)
	}
}

// Деньги, заблокированные под гарантию, остаются деньгами фонда: баланс показывает их отдельной
// строкой, свободные уменьшаются, а сверка с блокчейном расхождения не видит.
func TestGuaranteeHoldStaysInFundBalanceAndReconciliation(t *testing.T) {
	f := newFixture(t).ready()
	f.startWatcher()
	address := f.address(f.alice)
	f.deposit(address, txid(1), 1_000)
	f.waitProcessed()

	hold := ledgerdomain.GuaranteeAccount(uuid.New())
	if err := f.svc.Ledger.OpenAccount(ctx, f.fundID, hold); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Ledger.Transfer(ctx, f.fundID, "lock", ledgerdomain.AccAvailable, hold, 400); err != nil {
		t.Fatal(err)
	}

	got := f.balance(f.alice)
	if got.AvailableZat != 600 || got.GuaranteeHoldZat != 400 || got.OutgoingHoldZat != 0 || got.PotsZat != 0 {
		t.Errorf("balance = %+v, want available 600 and guarantee hold 400", got)
	}
	result, err := f.svc.Wallet.CheckFund(ctx, f.fundID)
	if err != nil {
		t.Fatal(err)
	}
	if result.LedgerZat != 1_000 || result.DiffZat != 0 {
		t.Errorf("reconciliation = %+v, want the locked 400 counted in ledger 1000 without a diff", result)
	}
}
