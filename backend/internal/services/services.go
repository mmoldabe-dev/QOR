package services

import (
	"github.com/jackc/pgx/v5/pgxpool"

	analyticsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/analytics/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/audit"
	calendarpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/adapters/postgres"
	calendarapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/calendar/app"
	chatpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/adapters/postgres"
	chatapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/chat/app"
	closingpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/adapters/postgres"
	closingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/closing/app"
	equityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/equity/app"
	fundspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/adapters/postgres"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identitypg "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/adapters/postgres"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	keygenpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/adapters/postgres"
	keygenapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/keygen/app"
	ledgerpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/adapters/postgres"
	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	loanspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/adapters/postgres"
	loansapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/loans/app"
	membershippg "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/adapters/postgres"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	potspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/adapters/postgres"
	potsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/pots/app"
	proposalspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/adapters/postgres"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
	signingpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/adapters/postgres"
	signingapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/app"
	splitspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/adapters/postgres"
	splitsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/splits/app"
	walletpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/adapters/postgres"
	walletapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/app"
	walletdomain "github.com/mmoldabe-dev/QOR/backend/internal/modules/wallet/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/outbox"
)

// Services это собранные сценарии всех модулей. Модули не знают друг друга: связи заданы здесь.
type Services struct {
	DB        *db.DB
	Audit     *audit.Service
	Outbox    *outbox.Store
	Identity  *identityapp.Service
	Funds     *fundsapp.Service
	Members   *membershipapp.Service
	Ledger    *ledgerapp.Service
	Proposals *proposalsapp.Service
	Wallet    *walletapp.Service
	Keygen    *keygenapp.Service
	Signing   *signingapp.Service
	Splits    *splitsapp.Service
	Pots      *potsapp.Service
	Loans     *loansapp.Service
	Equity    *equityapp.Service
	Calendar  *calendarapp.Service
	Chat      *chatapp.Service
	Analytics *analyticsapp.Service
	Closing   *closingapp.Service
	// Watcher применяет события блокчейна к учёту; запускается отдельно (Watcher.Run).
	Watcher *walletapp.Watcher
}

func NewServices(pool *pgxpool.Pool, hasher identityapp.Argon2Params, secret []byte, provider walletdomain.PaymentProvider) (*Services, error) {
	database := db.New(pool)
	auditSvc := audit.New(database)
	events := outbox.NewStore(database)

	fundRepo := fundspg.NewRepository(database)
	ledgerSvc := ledgerapp.NewService(ledgerpg.NewRepository(database), fundRepo, database)
	members := membershipapp.NewService(membershippg.NewRepository(database), database, auditSvc, events, fundRepo, keygenpg.NewRepository(database), secret)
	fundsSvc := fundsapp.NewService(fundRepo, members, ledgerSvc, auditSvc, events, database)
	identitySvc, err := identityapp.NewService(identitypg.NewRepository(database), database, auditSvc, hasher)
	if err != nil {
		return nil, err
	}
	// Заявки запускают сессию подписи, подпись двигает статус заявки: ссылка на заявки заполняется ниже.
	proposalState := &signingProposals{}
	// Копилки и займы зависят от заявок, а заявки и подпись от них: ссылки заполняются после создания.
	potsForProposals, loansForProposals, loansForSigning := &proposalPots{}, &proposalLoans{}, &signingLoans{}
	// Закрытие фонда решает, закрывать ли фонд после подтверждённой выплаты, и появляется после службы подписи.
	closerForSigning := &signingCloser{}
	signingSvc := signingapp.NewService(signingpg.NewRepository(database), signingMembers{members}, fundRepo, signingLedger{ledgerSvc},
		signingProvider{provider}, proposalState, loansForSigning, closerForSigning, auditSvc, events, database, signingapp.Options{})
	proposalsSvc := proposalsapp.NewService(proposalspg.NewRepository(database), proposalMembers{members}, proposalFunds{fundRepo},
		proposalLedger{ledgerSvc}, proposalWallet{provider}, proposalSigning{signingSvc}, potsForProposals, loansForProposals, auditSvc, events, database)
	proposalState.svc = proposalsSvc
	walletDeps := walletapp.Deps{
		Repo: walletpg.NewRepository(database), Members: walletMembers{members}, Funds: fundRepo, Ledger: walletLedger{ledgerSvc},
		Provider: provider, Audit: auditSvc, Events: events, Tx: database,
	}
	walletSvc := walletapp.NewService(walletDeps)
	watcher := walletapp.NewWatcher(walletDeps)
	watcher.OnDeposit = proposalsSvc.RetryInsufficient
	watcher.SetOutgoingHandler(signingSvc)
	svc := &Services{DB: database, Audit: auditSvc, Outbox: events, Identity: identitySvc, Funds: fundsSvc, Members: members, Ledger: ledgerSvc, Proposals: proposalsSvc,
		Signing: signingSvc, Wallet: walletSvc, Watcher: watcher}
	svc.Chat = chatapp.NewService(chatpg.NewRepository(database), chatMembers{members}, events, database)
	svc.Analytics = analyticsapp.NewService(analyticsMembers{members}, analyticsLedger{ledgerapp.NewAnalytics(ledgerpg.NewRepository(database))}, walletSvc,
		analyticsRecipients{proposalsapp.NewAnalytics(proposalspg.NewRepository(database))})
	svc.Keygen = NewKeygen(svc, keygenWallets{walletSvc})
	svc.Pots = potsapp.NewService(potspg.NewRepository(database), potsMembers{members}, fundRepo, potsLedger{ledgerSvc}, proposalsSvc, auditSvc, events, database)
	svc.Splits = splitsapp.NewService(splitspg.NewRepository(database), splitsMembers{members}, auditSvc, events, database)
	// Вклады считаются из данных займов, а займы спрашивают у вкладов свободную часть: ссылка заполняется ниже.
	equityForLoans := &loansEquity{}
	svc.Loans = loansapp.NewService(loanspg.NewRepository(database), loansMembers{members}, fundRepo, loansLedger{ledgerSvc}, loansWallet{walletSvc}, equityForLoans,
		auditSvc, events, database)
	svc.Calendar = calendarapp.NewService(calendarpg.NewRepository(database), calendarMembers{members}, calendarProposals{proposalsSvc}, calendarLoans{svc.Loans},
		calendarFunds{fundRepo}, auditSvc, events, database)
	potsForProposals.svc, loansForProposals.svc, loansForSigning.svc = svc.Pots, svc.Loans, svc.Loans
	svc.Equity = equityapp.NewService(equityMembers{members}, walletSvc, equityLoans{svc.Loans})
	equityForLoans.svc = svc.Equity
	svc.Closing = closingapp.NewService(closingpg.NewRepository(database), closingFunds{fundRepo, fundsSvc}, closingMembers{members}, closingEquity{svc.Equity},
		closingLedger{ledgerSvc}, walletSvc, svc.Pots, svc.Loans, closingProposals{proposalsSvc}, closingWallet{provider}, auditSvc, database)
	closerForSigning.svc = svc.Closing
	return svc, nil
}
