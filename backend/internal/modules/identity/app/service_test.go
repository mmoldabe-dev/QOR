package app_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/audit"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/adapters/postgres"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/app"
	"github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/domain"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/db"
	"github.com/mmoldabe-dev/QOR/backend/internal/platform/pgtest"
)

func TestMain(m *testing.M) { os.Exit(pgtest.Run(m)) }

var cheapHash = app.Argon2Params{MemoryKiB: 8, Time: 1, Threads: 1}

func newService(t *testing.T) (*app.Service, *db.DB) {
	t.Helper()
	database := db.New(pgtest.New(t))
	svc, err := app.NewService(postgres.NewRepository(database), database, audit.New(database), cheapHash)
	if err != nil {
		t.Fatal(err)
	}
	return svc, database
}

const goodPassword = "correct horse battery"

func TestRegisterLoginAuthenticateLogout(t *testing.T) {
	ctx := context.Background()
	svc, database := newService(t)

	user, session, err := svc.Register(ctx, " Madiyar@Example.test ", "  Мадияр ", goodPassword, "10.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	if user.Email != "Madiyar@Example.test" || user.Name != "Мадияр" {
		t.Errorf("user = %+v, want trimmed values", user)
	}
	if got, err := svc.Authenticate(ctx, session.Token); err != nil || got.ID != user.ID {
		t.Errorf("authenticate after register: %v, %+v", err, got)
	}

	// Пароль и токен не лежат в БД открытым текстом.
	var hash string
	if err := database.Pool().QueryRow(ctx, `SELECT password_hash FROM users`).Scan(&hash); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(hash, "$argon2id$") || strings.Contains(hash, goodPassword) {
		t.Errorf("password is not stored as argon2id hash: %q", hash)
	}
	var tokenCount int
	if err := database.Pool().QueryRow(ctx, `SELECT count(*) FROM sessions WHERE token_hash = convert_to($1,'UTF8')`, session.Token).Scan(&tokenCount); err != nil || tokenCount != 0 {
		t.Errorf("raw session token is stored: %v, count %d", err, tokenCount)
	}

	_, second, err := svc.Login(ctx, "MADIYAR@example.test", goodPassword, "10.0.0.1")
	if err != nil {
		t.Fatalf("login with different email case: %v", err)
	}
	if err := svc.Logout(ctx, second.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Authenticate(ctx, second.Token); !errors.Is(err, domain.ErrUnauthenticated) {
		t.Errorf("authenticate after logout: err = %v, want ErrUnauthenticated", err)
	}
	if _, err := svc.Authenticate(ctx, session.Token); err != nil {
		t.Errorf("logout of one session closed another: %v", err)
	}
	if err := svc.Logout(ctx, ""); err != nil {
		t.Errorf("logout without session: %v", err)
	}
}

func TestRegisterRejectsBadInputAndDuplicates(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)

	for name, in := range map[string][3]string{
		"bad email":      {"not-an-email", "A", goodPassword},
		"display name":   {"A <a@x.test>", "A", goodPassword},
		"empty name":     {"a@x.test", "   ", goodPassword},
		"short password": {"a@x.test", "A", "short"},
		"long password":  {"a@x.test", "A", strings.Repeat("x", 129)},
	} {
		_, _, err := svc.Register(ctx, in[0], in[1], in[2], "10.0.0.2")
		if appErr, ok := apperr.As(err); !ok || appErr.Kind != apperr.Validation {
			t.Errorf("%s: err = %v, want validation error", name, err)
		}
	}

	if _, _, err := svc.Register(ctx, "dup@x.test", "A", goodPassword, "10.0.0.3"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := svc.Register(ctx, "DUP@x.test", "B", goodPassword, "10.0.0.3"); !errors.Is(err, domain.ErrEmailTaken) {
		t.Errorf("duplicate email: err = %v, want ErrEmailTaken", err)
	}
}

func TestLoginFailuresAreUniformAndRateLimited(t *testing.T) {
	ctx := context.Background()
	svc, _ := newService(t)
	if _, _, err := svc.Register(ctx, "u@x.test", "U", goodPassword, "10.0.0.4"); err != nil {
		t.Fatal(err)
	}

	_, _, wrongPassword := svc.Login(ctx, "u@x.test", "wrong password!", "10.0.0.5")
	_, _, unknownEmail := svc.Login(ctx, "nobody@x.test", "wrong password!", "10.0.0.5")
	if !errors.Is(wrongPassword, domain.ErrInvalidCredentials) || !errors.Is(unknownEmail, domain.ErrInvalidCredentials) {
		t.Errorf("errors = %v and %v, want the same ErrInvalidCredentials", wrongPassword, unknownEmail)
	}

	for range 3 {
		_, _, _ = svc.Login(ctx, "u@x.test", "wrong password!", "10.0.0.6")
	}
	// Пятая попытка за окно ещё разрешена, шестая нет, даже с верным паролем.
	if _, _, err := svc.Login(ctx, "u@x.test", goodPassword, "10.0.0.7"); err != nil {
		t.Fatalf("fifth attempt with the right password: %v", err)
	}
	for range 5 {
		_, _, _ = svc.Login(ctx, "u@x.test", "wrong password!", "10.0.0.8")
	}
	if _, _, err := svc.Login(ctx, "u@x.test", goodPassword, "10.0.0.9"); !errors.Is(err, domain.ErrRateLimited) {
		t.Errorf("attempt after the limit: err = %v, want ErrRateLimited", err)
	}
}

func TestPasswordVerify(t *testing.T) {
	hash, err := cheapHash.Hash("secret-password-1")
	if err != nil {
		t.Fatal(err)
	}
	if ok, err := app.Verify("secret-password-1", hash); err != nil || !ok {
		t.Errorf("right password: %v, %t", err, ok)
	}
	if ok, _ := app.Verify("secret-password-2", hash); ok {
		t.Error("wrong password accepted")
	}
	if _, err := app.Verify("x", "$argon2id$broken"); err == nil {
		t.Error("malformed hash accepted")
	}
	other, _ := cheapHash.Hash("secret-password-1")
	if other == hash {
		t.Error("two hashes of one password are equal: salt is not random")
	}
}
