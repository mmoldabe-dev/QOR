package services

import (
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/audit"
	fundspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/adapters/postgres"
	fundsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/funds/app"
	identitypg "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/adapters/postgres"
	identityapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	ledgerpg "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/adapters/postgres"
	ledgerapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/ledger/app"
	membershippg "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/adapters/postgres"
	membershipapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/membership/app"
	proposalspg "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/adapters/postgres"
	proposalsapp "github.com/mmoldabe-dev/QOR/backend/internal/modules/proposals/app"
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
}

func NewServices(pool *pgxpool.Pool, hasher identityapp.Argon2Params, secret []byte, provider walletdomain.PaymentProvider) (*Services, error) {
	database := db.New(pool)
	auditSvc := audit.New(database)
	events := outbox.NewStore(database)

	fundRepo := fundspg.NewRepository(database)
	ledgerSvc := ledgerapp.NewService(ledgerpg.NewRepository(database), fundRepo, database)
	members := membershipapp.NewService(membershippg.NewRepository(database), database, auditSvc, events, fundRepo, secret)
	fundsSvc := fundsapp.NewService(fundRepo, members, ledgerSvc, auditSvc, database)
	identitySvc, err := identityapp.NewService(identitypg.NewRepository(database), database, auditSvc, hasher)
	if err != nil {
		return nil, err
	}
	proposalsSvc := proposalsapp.NewService(proposalspg.NewRepository(database), proposalMembers{members}, proposalFunds{fundRepo},
		proposalLedger{ledgerSvc}, proposalWallet{provider}, auditSvc, events, database)
	return &Services{DB: database, Audit: auditSvc, Outbox: events, Identity: identitySvc, Funds: fundsSvc, Members: members, Ledger: ledgerSvc, Proposals: proposalsSvc}, nil
}
