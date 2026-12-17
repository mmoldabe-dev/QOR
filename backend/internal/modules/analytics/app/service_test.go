package app_test

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"

	analytics "github.com/mmoldabe-dev/QOR/backend/internal/modules/analytics/app"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	ledger "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/domain"
	membership "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/domain"
	walletfake "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/fake"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
	"github.com/mmoldabe-dev/QOR/backend/internal/services"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var ctx = context.Background()

type person struct{ user, member uuid.UUID }

type fixture struct {
	t                         *testing.T
	svc                       *services.Services
	fundID                    uuid.UUID
	owner, member, restricted person
	outsider                  uuid.UUID
	seq                       int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	svc, err := services.NewServices(pgtest.New(t), identityapp.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}, []byte("test-secret-test-secret-test-secret"), walletfake.New())
	if err != nil {
		t.Fatal(err)
	}
	f := &fixture{t: t, svc: svc}
	ownerUser := f.user("owner")
	fund, err := svc.Funds.Create(ctx, ownerUser, fundsapp.CreateInput{Name: "Фонд", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.fundID = fund.ID
	f.owner = f.person(ownerUser)
	f.member = f.join("member", membership.MemberRole)
	f.restricted = f.join("restricted", membership.Restricted)
	f.outsider = f.user("outsider")
	return f
}

func (f *fixture) user(name string) uuid.UUID {
	f.t.Helper()
	user, _, err := f.svc.Identity.Register(ctx, name+"@x.test", name, "correct horse battery", "10.5.5."+name)
	if err != nil {
		f.t.Fatal(err)
	}
	return user.ID
}

func (f *fixture) person(user uuid.UUID) person {
	f.t.Helper()
	m, err := f.svc.Members.Require(ctx, f.fundID, user)
	if err != nil {
		f.t.Fatal(err)
	}
	return person{user: user, member: m.ID}
}

func (f *fixture) join(name string, role membership.Role) person {
	f.t.Helper()
	user := f.user(name)
	invite, err := f.svc.Members.CreateInvite(ctx, f.owner.user, f.fundID, role, "invite-"+name)
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.svc.Members.Accept(ctx, user, invite.Token); err != nil {
		f.t.Fatal(err)
	}
	return f.person(user)
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.svc.DB.Pool().Exec(ctx, sql, args...); err != nil {
		f.t.Fatal(err)
	}
}

// post записывает ledger-транзакцию с заданным временем: сервис ledger ставит текущее, а отчёты зависят от даты.
func (f *fixture) post(fundID uuid.UUID, at time.Time, kind string, postings ...ledger.Posting) {
	f.t.Helper()
	if ledger.Sum(postings) != 0 {
		f.t.Fatalf("unbalanced postings %v", postings)
	}
	f.seq++
	tx, err := f.svc.DB.Pool().Begin(ctx)
	if err != nil {
		f.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var txID uuid.UUID
	err = tx.QueryRow(ctx, "INSERT INTO ledger_transactions (fund_id, idempotency_key, kind, created_at) VALUES ($1, $2, $3, $4) RETURNING id",
		fundID, fmt.Sprintf("test:%d", f.seq), kind, at).Scan(&txID)
	if err != nil {
		f.t.Fatal(err)
	}
	for _, p := range postings {
		_, err := tx.Exec(ctx, "INSERT INTO ledger_accounts (fund_id, code, allow_negative) VALUES ($1, $2, false) ON CONFLICT (fund_id, code) DO NOTHING", fundID, p.Account)
		if err != nil {
			f.t.Fatal(err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO ledger_entries (transaction_id, account_id, fund_id, amount_zat)
			SELECT $1, id, $2, $4 FROM ledger_accounts WHERE fund_id = $2 AND code = $3`, txID, fundID, p.Account, int64(p.Amount))
		if err != nil {
			f.t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) deposit(at time.Time, amount int64) {
	f.t.Helper()
	f.post(f.fundID, at, ledgerapp.KindDeposit, ledger.Posting{Account: ledger.AccExternal, Amount: ledger.Zatoshi(-amount)},
		ledger.Posting{Account: ledger.AccAvailable, Amount: ledger.Zatoshi(amount)})
}

func day(month time.Month, d, h, m, s int) time.Time {
	return time.Date(2026, month, d, h, m, s, 0, time.UTC)
}

func (f *fixture) get(actor uuid.UUID, from, to time.Time, bucket analytics.Bucket) (analytics.Report, error) {
	return f.svc.Analytics.Get(ctx, actor, f.fundID, from, to, bucket)
}

func (f *fixture) mustGet(actor uuid.UUID, from, to time.Time, bucket analytics.Bucket) analytics.Report {
	f.t.Helper()
	r, err := f.get(actor, from, to, bucket)
	if err != nil {
		f.t.Fatal(err)
	}
	return r
}

func wantKind(t *testing.T, err error, kind apperr.Kind) {
	t.Helper()
	if appErr, ok := apperr.As(err); !ok || appErr.Kind != kind {
		t.Fatalf("err = %v, want kind %v", err, kind)
	}
}

type want struct {
	start                          time.Time
	inflow, outflow, fees, balance int64
}

func checkSeries(t *testing.T, got []analytics.Period, wants []want) {
	t.Helper()
	if len(got) != len(wants) {
		t.Fatalf("got %d periods %+v, want %d", len(got), got, len(wants))
	}
	for i, w := range wants {
		g := got[i]
		if !g.Start.Equal(w.start) || g.InflowZat != w.inflow || g.OutflowZat != w.outflow || g.FeesZat != w.fees || g.BalanceZat != w.balance {
			t.Errorf("period %d = %+v, want %+v", i, g, w)
		}
	}
}

// seedLedger строит историю фонда и возвращает счёт копилки и гарантии. Свободные деньги меняют только
// пополнения и расходы: копилки, гарантии и погашение займа общую сумму не двигают.
func (f *fixture) seedLedger() {
	f.t.Helper()
	pot := ledger.PotAccount(uuid.New())
	guarantee := "hold:guarantee:" + uuid.NewString()
	loan := ledger.LoanAccount(uuid.New())
	av, hold, ext, fees := ledger.AccAvailable, ledger.AccHold, ledger.AccExternal, ledger.AccFees
	p := func(account string, amount int64) ledger.Posting {
		return ledger.Posting{Account: account, Amount: ledger.Zatoshi(amount)}
	}

	f.deposit(day(time.November, 20, 12, 0, 0), 1000) // до диапазона недельного отчёта
	f.deposit(day(time.December, 2, 9, 0, 0), 500)
	f.post(f.fundID, day(time.December, 3, 9, 0, 0), ledgerapp.KindReserve, p(av, -300), p(hold, 300))
	f.post(f.fundID, day(time.December, 3, 10, 0, 0), ledgerapp.KindSettle, p(hold, -300), p(ext, 250), p(fees, 20), p(av, 30))
	f.deposit(day(time.December, 6, 23, 59, 59), 100) // воскресенье: последний миг недели 30 ноября
	f.deposit(day(time.December, 7, 0, 0, 0), 40)     // понедельник: первый миг следующей недели
	f.post(f.fundID, day(time.December, 9, 8, 0, 0), ledgerapp.KindTransfer, p(av, -200), p(pot, 200))
	f.post(f.fundID, day(time.December, 9, 9, 0, 0), ledgerapp.KindTransfer, p(av, -100), p(guarantee, 100))
	f.post(f.fundID, day(time.December, 10, 8, 0, 0), ledgerapp.KindReserve, p(av, -150), p(hold, 150))
	f.post(f.fundID, day(time.December, 10, 9, 0, 0), ledgerapp.KindDisburse, p(hold, -150), p(loan, 120), p(fees, 10), p(av, 20))
	// Погашение займа: требование убывает, external возвращается; это не расход и не поступление.
	f.post(f.fundID, day(time.December, 11, 9, 0, 0), ledgerapp.KindRepayment, p(loan, -50), p(ext, 50))
	f.deposit(day(time.December, 24, 9, 0, 0), 70)
	f.deposit(day(time.December, 28, 23, 59, 59), 5)
	f.deposit(day(time.December, 29, 0, 0, 0), 999)
	f.deposit(day(time.December, 31, 23, 59, 59), 11)
	f.deposit(time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), 13)
}

func TestWeeklySeriesFillsEmptyBucketsAndKeepsBalanceContinuous(t *testing.T) {
	f := newFixture(t)
	f.seedLedger()
	// Чужой фонд в отчёт не попадает.
	other, err := f.svc.Funds.Create(ctx, f.outsider, fundsapp.CreateInput{Name: "Чужой", Threshold: 2})
	if err != nil {
		t.Fatal(err)
	}
	f.post(other.ID, day(time.December, 4, 9, 0, 0), ledgerapp.KindDeposit, ledger.Posting{Account: ledger.AccExternal, Amount: -7777},
		ledger.Posting{Account: ledger.AccAvailable, Amount: 7777})

	r := f.mustGet(f.restricted.user, day(time.December, 1, 0, 0, 0), day(time.December, 29, 0, 0, 0), analytics.BucketWeek)
	if r.Bucket != analytics.BucketWeek {
		t.Fatalf("bucket = %s", r.Bucket)
	}
	checkSeries(t, r.Series, []want{
		// Неделя начинается с понедельника 30 ноября, но считаются только операции внутри [from, to).
		{day(time.November, 30, 0, 0, 0), 600, 250, 20, 1330},
		{day(time.December, 7, 0, 0, 0), 40, 120, 10, 1240},
		{day(time.December, 14, 0, 0, 0), 0, 0, 0, 1240},
		{day(time.December, 21, 0, 0, 0), 70, 0, 0, 1310},
		{day(time.December, 28, 0, 0, 0), 5, 0, 0, 1315},
	})

	// Остаток на конец последнего периода равен деньгам фонда по счетам.
	var total int64
	err = f.svc.DB.Pool().QueryRow(ctx, `SELECT COALESCE(SUM(e.amount_zat), 0)::bigint FROM ledger_entries e
		JOIN ledger_accounts a ON a.id = e.account_id JOIN ledger_transactions t ON t.id = e.transaction_id
		WHERE e.fund_id = $1 AND t.created_at < $2 AND a.code NOT IN ('external', 'fees') AND a.code NOT LIKE 'receivable:%'`,
		f.fundID, day(time.December, 29, 0, 0, 0)).Scan(&total)
	if err != nil || total != 1315 {
		t.Fatalf("fund total from accounts = %d, %v", total, err)
	}
}

func TestMonthlySeriesSplitsAtMonthBoundaryAndCarriesBalance(t *testing.T) {
	f := newFixture(t)
	f.seedLedger()
	r := f.mustGet(f.owner.user, day(time.November, 15, 0, 0, 0), time.Date(2027, time.January, 5, 0, 0, 0, 0, time.UTC), "")
	if r.Bucket != analytics.BucketMonth {
		t.Fatalf("default bucket = %s", r.Bucket)
	}
	checkSeries(t, r.Series, []want{
		{day(time.November, 1, 0, 0, 0), 1000, 0, 0, 1000},
		{day(time.December, 1, 0, 0, 0), 500 + 100 + 40 + 70 + 5 + 999 + 11, 250 + 120, 30, 1000 + 1725 - 370 - 30},
		{time.Date(2027, time.January, 1, 0, 0, 0, 0, time.UTC), 13, 0, 0, 2338},
	})
}

func TestDailySeriesCountsOnlyInsideTheRangeAndOpensWithPriorBalance(t *testing.T) {
	f := newFixture(t)
	f.seedLedger()
	// Диапазон начинается в середине дня: расход 3 декабря в 10:00 уже в начальном остатке.
	r := f.mustGet(f.member.user, day(time.December, 3, 12, 0, 0), day(time.December, 5, 12, 0, 0), analytics.BucketDay)
	checkSeries(t, r.Series, []want{
		{day(time.December, 3, 0, 0, 0), 0, 0, 0, 1230},
		{day(time.December, 4, 0, 0, 0), 0, 0, 0, 1230},
		{day(time.December, 5, 0, 0, 0), 0, 0, 0, 1230},
	})
	// Диапазон до первой операции: остаток нулевой, периоды пустые.
	r = f.mustGet(f.member.user, day(time.October, 1, 0, 0, 0), day(time.October, 3, 0, 0, 0), analytics.BucketDay)
	checkSeries(t, r.Series, []want{{day(time.October, 1, 0, 0, 0), 0, 0, 0, 0}, {day(time.October, 2, 0, 0, 0), 0, 0, 0, 0}})
	// Верхняя граница не включается: операция ровно в 'to' не считается и новый период не создаёт.
	r = f.mustGet(f.member.user, day(time.December, 6, 0, 0, 0), day(time.December, 7, 0, 0, 0), analytics.BucketDay)
	checkSeries(t, r.Series, []want{{day(time.December, 6, 0, 0, 0), 100, 0, 0, 1330}})
}

func TestSeriesIgnoresInternalMovesAndLoanRepayments(t *testing.T) {
	f := newFixture(t)
	f.seedLedger()
	// 9-11 декабря: копилка, гарантия, заём и погашение; фонд платит заёмщику 120 и 10 комиссии.
	r := f.mustGet(f.owner.user, day(time.December, 9, 0, 0, 0), day(time.December, 12, 0, 0, 0), analytics.BucketDay)
	checkSeries(t, r.Series, []want{
		{day(time.December, 9, 0, 0, 0), 0, 0, 0, 1230 + 40 + 100 - 0},
		{day(time.December, 10, 0, 0, 0), 0, 120, 10, 1230 + 40 + 100 - 130},
		{day(time.December, 11, 0, 0, 0), 0, 0, 0, 1230 + 40 + 100 - 130},
	})
}

func TestAnalyticsIsForMembersOnlyAndValidatesInput(t *testing.T) {
	f := newFixture(t)
	from, to := day(time.December, 1, 0, 0, 0), day(time.December, 20, 0, 0, 0)
	for _, p := range []person{f.owner, f.member, f.restricted} {
		if _, err := f.get(p.user, from, to, analytics.BucketDay); err != nil {
			t.Errorf("member %v: %v", p.member, err)
		}
	}
	_, err := f.get(f.outsider, from, to, analytics.BucketDay)
	wantKind(t, err, apperr.NotFound)
	// Посторонний получает 404 и при неверных параметрах: проверка доступа первая.
	_, err = f.get(f.outsider, to, from, "year")
	wantKind(t, err, apperr.NotFound)

	for name, c := range map[string]struct {
		from, to time.Time
		bucket   analytics.Bucket
	}{
		"to equals from":   {from, from, analytics.BucketDay},
		"to before from":   {to, from, analytics.BucketDay},
		"367 days":         {from, from.Add(analytics.MaxRange + time.Second), analytics.BucketMonth},
		"unknown bucket":   {from, to, "year"},
		"uppercase bucket": {from, to, "DAY"},
	} {
		_, err := f.get(f.owner.user, c.from, c.to, c.bucket)
		if appErr, ok := apperr.As(err); !ok || appErr.Kind != apperr.Validation {
			t.Errorf("%s: err = %v, want validation error", name, err)
		}
	}
	// Ровно 366 дней допустимы.
	r, err := f.get(f.owner.user, from, from.Add(analytics.MaxRange), analytics.BucketDay)
	if err != nil || len(r.Series) != 366 {
		t.Fatalf("366 days: %d periods, %v", len(r.Series), err)
	}
}

// chainRow создаёт строку цепочки; у подтверждённого пополнения обнаружение на двое суток раньше подтверждения.
func (f *fixture) chainRow(txid, direction, status string, member *uuid.UUID, amount int64, confirmed time.Time) {
	f.t.Helper()
	var address *string
	if direction == "incoming" {
		a := "utest1addr-" + txid
		address = &a
	}
	var confirmedAt *time.Time
	if direction == "incoming" && status == "confirmed" {
		confirmedAt = &confirmed
	}
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, member_id, status, detected_at, confirmed_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`, f.fundID, txid, direction, amount, address, member, status, confirmed.Add(-48*time.Hour), confirmedAt)
}

func TestByMemberSumsConfirmedDepositsInRangeOnly(t *testing.T) {
	f := newFixture(t)
	from, to := day(time.December, 1, 0, 0, 0), day(time.December, 10, 0, 0, 0)
	inside := day(time.December, 5, 0, 0, 0)
	a, b := f.owner.member, f.member.member
	f.chainRow("t1", "incoming", "confirmed", &a, 100, inside)
	f.chainRow("t2", "incoming", "confirmed", &a, 50, from)                  // нижняя граница включается
	f.chainRow("t3", "incoming", "confirmed", &b, 150, inside)               // равная сумма: порядок по идентификатору
	f.chainRow("t4", "incoming", "confirmed", &b, 1, to)                     // верхняя граница не включается
	f.chainRow("t5", "incoming", "confirmed", &b, 1, from.Add(-time.Second)) // до диапазона
	f.chainRow("t6", "incoming", "pending", &b, 999, inside)                 // не подтверждено
	f.chainRow("t8", "incoming", "confirmed", nil, 999, inside)              // без участника
	f.chainRow("t9", "outgoing", "confirmed", nil, 999, inside)              // не пополнение
	f.chainRow("t10", "incoming", "confirmed", &f.restricted.member, 7, inside)

	r := f.mustGet(f.restricted.user, from, to, analytics.BucketMonth)
	if len(r.ByMember) != 3 {
		t.Fatalf("by_member = %+v", r.ByMember)
	}
	// 150 у обоих: порядок по возрастанию идентификатора, меньшие суммы после.
	if r.ByMember[0].DepositsZat != 150 || r.ByMember[1].DepositsZat != 150 || r.ByMember[2] != (analytics.MemberDeposit{MemberID: f.restricted.member, DepositsZat: 7}) {
		t.Fatalf("by_member = %+v", r.ByMember)
	}
	if r.ByMember[0].MemberID.String() > r.ByMember[1].MemberID.String() {
		t.Errorf("tie is not ordered by member id: %+v", r.ByMember)
	}
	ids := map[uuid.UUID]bool{r.ByMember[0].MemberID: true, r.ByMember[1].MemberID: true}
	if !ids[a] || !ids[b] {
		t.Errorf("by_member ids = %v", ids)
	}
}

func (f *fixture) proposal(kind, status, recipient string, amount int64, updated time.Time) {
	f.t.Helper()
	var borrower, payee *uuid.UUID
	author := f.member.member
	switch kind {
	case "loan":
		borrower = &f.owner.member
	case "reimbursement":
		payee = &author
	}
	if kind == "pot_transfer" {
		f.t.Fatal("pot_transfer has no recipient; not used here")
	}
	f.exec(`INSERT INTO proposals (fund_id, author_member_id, kind, status, amount_zat, max_fee_zat, recipient, purpose, expires_at, updated_at, borrower_member_id, payee_member_id)
		VALUES ($1, $2, $3, $4, $5, 0, $6, 'цель', now() + interval '1 day', $7, $8, $9)`,
		f.fundID, author, kind, status, amount, recipient, updated, borrower, payee)
}

func TestTopRecipientsGroupsConfirmedPaymentsAndOrdersDeterministically(t *testing.T) {
	f := newFixture(t)
	from, to := day(time.December, 1, 0, 0, 0), day(time.December, 10, 0, 0, 0)
	inside := day(time.December, 5, 0, 0, 0)

	f.proposal("spend", "confirmed", "utest1big", 300, inside)
	f.proposal("loan", "confirmed", "utest1big", 200, inside)          // тот же получатель из разных видов: 500 и 2
	f.proposal("reimbursement", "confirmed", "utest1mid", 500, inside) // 500 и 1: при равной сумме больше выплат выше
	f.proposal("spend", "confirmed", "utest1b-tie", 100, inside)
	f.proposal("spend", "confirmed", "utest1a-tie", 100, inside) // равны по сумме и числу: по адресу
	f.proposal("spend", "voting", "utest1skip", 9999, inside)
	f.proposal("spend", "failed", "utest1skip", 9999, inside)
	f.proposal("spend", "broadcast", "utest1skip", 9999, inside)
	f.proposal("spend", "confirmed", "utest1skip", 9999, from.Add(-time.Second))
	f.proposal("spend", "confirmed", "utest1skip", 9999, to)

	r := f.mustGet(f.restricted.user, from, to, analytics.BucketMonth)
	got := r.TopRecipients
	wantOrder := []analytics.Recipient{
		{Address: "utest1big", TotalZat: 500, Count: 2},
		{Address: "utest1mid", TotalZat: 500, Count: 1},
		{Address: "utest1a-tie", TotalZat: 100, Count: 1},
		{Address: "utest1b-tie", TotalZat: 100, Count: 1},
	}
	if len(got) != len(wantOrder) {
		t.Fatalf("top recipients = %+v", got)
	}
	for i := range wantOrder {
		if got[i] != wantOrder[i] {
			t.Errorf("recipient %d = %+v, want %+v", i, got[i], wantOrder[i])
		}
	}

	// Не больше десяти получателей, остальные отсекаются.
	for i := 0; i < 12; i++ {
		f.proposal("spend", "confirmed", fmt.Sprintf("utest1many-%02d", i), int64(1000+i), inside)
	}
	r = f.mustGet(f.owner.user, from, to, analytics.BucketMonth)
	if len(r.TopRecipients) != analytics.TopRecipientsLimit || r.TopRecipients[0].Address != "utest1many-11" || r.TopRecipients[9].Address != "utest1many-02" {
		t.Fatalf("top 10 = %+v", r.TopRecipients)
	}
}

// Пополнение, обнаруженное в один день и подтверждённое в следующий, попадает в один и тот же период
// и в by_member, и в series.inflow_zat.
func TestByMemberAndSeriesShareTheConfirmationClock(t *testing.T) {
	f := newFixture(t)
	owner := f.owner.member
	detected, confirmed := day(time.December, 5, 23, 0, 0), day(time.December, 6, 1, 0, 0)
	f.exec(`INSERT INTO chain_transactions (fund_id, txid, direction, amount_zat, address, member_id, status, detected_at, confirmed_at)
		VALUES ($1, 'late', 'incoming', 100, 'utest1late', $2, 'confirmed', $3, $4)`, f.fundID, owner, detected, confirmed)
	f.deposit(confirmed, 100)

	for _, c := range []struct {
		from, to       time.Time
		inflow, member int64
	}{
		{day(time.December, 5, 0, 0, 0), day(time.December, 6, 0, 0, 0), 0, 0},
		{day(time.December, 6, 0, 0, 0), day(time.December, 7, 0, 0, 0), 100, 100},
	} {
		r := f.mustGet(f.member.user, c.from, c.to, analytics.BucketDay)
		var member int64
		for _, m := range r.ByMember {
			member += m.DepositsZat
		}
		if r.Series[0].InflowZat != c.inflow || member != c.member {
			t.Errorf("%v: series inflow %d, by_member %d, want %d/%d", c.from, r.Series[0].InflowZat, member, c.inflow, c.member)
		}
	}
}
