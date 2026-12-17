package app_test

import (
	"testing"

	"github.com/google/uuid"

	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

func TestFindMemberDepositStatusAndOwnership(t *testing.T) {
	f := newFixture(t).ready()
	f.startWatcher()
	aliceAddress := f.address(f.alice)

	f.detect(aliceAddress, txid(1), 0, 700)
	f.waitProcessed()
	got, err := f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.aliceMem, txid(1), 0)
	if err != nil || got != (walletapp.Deposit{AmountZat: 700, Confirmed: false}) {
		t.Fatalf("pending deposit = %+v, err %v, want 700 unconfirmed", got, err)
	}

	f.confirm(aliceAddress, txid(1), 0, 700)
	f.waitProcessed()
	got, err = f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.aliceMem, txid(1), 0)
	if err != nil || got != (walletapp.Deposit{AmountZat: 700, Confirmed: true}) {
		t.Fatalf("confirmed deposit = %+v, err %v, want 700 confirmed", got, err)
	}
}

func TestFindMemberDepositRejectsForeignMissingAndNonIncoming(t *testing.T) {
	f := newFixture(t).ready()
	aliceAddress := f.address(f.alice)
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, output_index, direction, amount_zat, address, member_id, status)
		VALUES ($1, $2, 1, 'incoming', 500, $3, $4, 'confirmed')`, f.fundID, txid(1), aliceAddress, f.aliceMem)
	// Пополнение на основной адрес фонда не привязано ни к какому участнику.
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, status)
		VALUES ($1, $2, 'incoming', 900, 'utest1fundaddress', 'confirmed')`, f.fundID, txid(2))
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, fee_zat, status)
		VALUES ($1, $2, 'outgoing', 300, 10, 'confirmed')`, f.fundID, txid(3))

	// Чужое пополнение отличается от несуществующего: заёмщик не может засчитать чужие деньги.
	if _, err := f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.ownerMem, txid(1), 1); err == nil {
		t.Error("foreign deposit accepted")
	} else {
		wantCode(t, err, "deposit_not_owned")
	}
	if _, err := f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.aliceMem, txid(2), 0); err == nil {
		t.Error("deposit to the fund address accepted as a member deposit")
	} else {
		wantCode(t, err, "deposit_not_owned")
	}

	for name, call := range map[string]func() error{
		"unknown txid": func() error {
			_, err := f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.aliceMem, txid(9), 0)
			return err
		},
		"other output index": func() error {
			_, err := f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.aliceMem, txid(1), 0)
			return err
		},
		"outgoing row": func() error {
			_, err := f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.aliceMem, txid(3), 0)
			return err
		},
		"huge output index": func() error {
			_, err := f.svc.Wallet.FindMemberDeposit(ctx, f.fundID, f.aliceMem, txid(1), 1<<31)
			return err
		},
		"other fund": func() error {
			_, err := f.svc.Wallet.FindMemberDeposit(ctx, uuid.New(), f.aliceMem, txid(1), 1)
			return err
		},
	} {
		if err := call(); err != apperr.ErrNotFound {
			t.Errorf("%s: err = %v, want not found", name, err)
		}
	}
}
