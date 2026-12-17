package services

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/audit"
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
	fundsSvc := fundsapp.NewService(fundRepo, members, ledgerSvc, auditSvc, database)
	identitySvc, err := identityapp.NewService(identitypg.NewRepository(database), database, auditSvc, hasher)
	if err != nil {
		return nil, err
	}
	// Заявки запускают сессию подписи, подпись двигает статус заявки: ссылка на заявки заполняется ниже.
	proposalState := &signingProposals{}
	// Копилки и займы зависят от заявок, а заявки и подпись от них: ссылки заполняются после создания.
	potsForProposals, loansForProposals, loansForSigning := &proposalPots{}, &proposalLoans{}, &signingLoans{}
	signingSvc := signingapp.NewService(signingpg.NewRepository(database), signingMembers{members}, fundRepo, signingLedger{ledgerSvc},
		signingProvider{provider}, proposalState, loansForSigning, auditSvc, events, database, signingapp.Options{})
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
	svc.Keygen = NewKeygen(svc, keygenWallets{walletSvc})
	svc.Pots = potsapp.NewService(potspg.NewRepository(database), potsMembers{members}, fundRepo, potsLedger{ledgerSvc}, proposalsSvc, auditSvc, events, database)
	svc.Splits = splitsapp.NewService(splitspg.NewRepository(database), splitsMembers{members}, auditSvc, events, database)
	svc.Loans = loansapp.NewService(loanspg.NewRepository(database), loansMembers{members}, fundRepo, loansLedger{ledgerSvc}, loansWallet{walletSvc}, auditSvc, events, database)
	potsForProposals.svc, loansForProposals.svc, loansForSigning.svc = svc.Pots, svc.Loans, svc.Loans
	return svc, nil
}
