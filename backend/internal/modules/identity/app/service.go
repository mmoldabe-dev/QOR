// Package app содержит сценарии регистрации, входа и проверки сессии.
package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/identity/domain"
)

const (
	SessionTTL        = 14 * 24 * time.Hour
	loginWindow       = 15 * time.Minute
	loginLimitEmail   = 5
	loginLimitIP      = 30
	registerWindow    = time.Hour
	registerLimitIP   = 10
	sessionTokenBytes = 32
)

type StoredUser struct {
	domain.User
	PasswordHash string
}

type Repository interface {
	CreateUser(ctx context.Context, email, name, passwordHash string) (domain.User, error)
	UserByEmail(ctx context.Context, email string) (StoredUser, error)
	CreateSession(ctx context.Context, userID uuid.UUID, tokenHash []byte, expiresAt time.Time) error
	UserBySession(ctx context.Context, tokenHash []byte) (domain.User, error)
	DeleteSession(ctx context.Context, tokenHash []byte) error
	HitRateLimit(ctx context.Context, key string, window time.Duration) (int, error)
	ResetRateLimit(ctx context.Context, key string) error
	PurgeExpiredSessions(ctx context.Context) error
}

type Tx interface {
	Do(ctx context.Context, fn func(ctx context.Context) error) error
}

type Auditor interface {
	Record(ctx context.Context, chainKey string, fundID, actor *uuid.UUID, action string, payload any) error
}

type Service struct {
	repo   Repository
	tx     Tx
	audit  Auditor
	hasher Argon2Params
	now    func() time.Time
	dummy  string // хеш для сравнения, когда почта не найдена: время ответа не выдаёт наличие аккаунта
}

func NewService(repo Repository, tx Tx, audit Auditor, hasher Argon2Params) (*Service, error) {
	dummy, err := hasher.Hash("dummy-password-for-timing")
	if err != nil {
		return nil, fmt.Errorf("prepare dummy hash: %w", err)
	}
	return &Service{repo: repo, tx: tx, audit: audit, hasher: hasher, now: time.Now, dummy: dummy}, nil
}

// Session это выданный браузеру токен. Хранится только его хеш.
type Session struct {
	Token     string
	ExpiresAt time.Time
}

func (s *Service) Register(ctx context.Context, email, name, password, clientIP string) (domain.User, Session, error) {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return domain.User{}, Session{}, err
	}
	name, err = domain.NormalizeName(name)
	if err != nil {
		return domain.User{}, Session{}, err
	}
	if err := domain.ValidatePassword(password); err != nil {
		return domain.User{}, Session{}, err
	}
	if err := s.limit(ctx, "register:ip:"+hashKey(clientIP), registerWindow, registerLimitIP); err != nil {
		return domain.User{}, Session{}, err
	}
	hash, err := s.hasher.Hash(password)
	if err != nil {
		return domain.User{}, Session{}, err
	}

	var user domain.User
	var session Session
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if user, err = s.repo.CreateUser(ctx, email, name, hash); err != nil {
			return err
		}
		if session, err = s.openSession(ctx, user.ID); err != nil {
			return err
		}
		chain := "user:" + user.ID.String()
		return s.audit.Record(ctx, chain, nil, &user.ID, "user.registered", map[string]string{"user_id": user.ID.String()})
	})
	if err != nil {
		return domain.User{}, Session{}, err
	}
	return user, session, nil
}

func (s *Service) Login(ctx context.Context, email, password, clientIP string) (domain.User, Session, error) {
	email = strings.TrimSpace(email)
	emailKey := "login:email:" + hashKey(strings.ToLower(email))
	if err := s.limit(ctx, emailKey, loginWindow, loginLimitEmail); err != nil {
		return domain.User{}, Session{}, err
	}
	if err := s.limit(ctx, "login:ip:"+hashKey(clientIP), loginWindow, loginLimitIP); err != nil {
		return domain.User{}, Session{}, err
	}

	stored, err := s.repo.UserByEmail(ctx, email)
	hash := stored.PasswordHash
	if errors.Is(err, domain.ErrInvalidCredentials) {
		hash = s.dummy
	} else if err != nil {
		return domain.User{}, Session{}, err
	}
	ok, verifyErr := Verify(password, hash)
	if verifyErr != nil {
		return domain.User{}, Session{}, fmt.Errorf("verify password: %w", verifyErr)
	}
	if !ok || stored.ID == uuid.Nil {
		return domain.User{}, Session{}, domain.ErrInvalidCredentials
	}

	var session Session
	err = s.tx.Do(ctx, func(ctx context.Context) error {
		var err error
		if session, err = s.openSession(ctx, stored.ID); err != nil {
			return err
		}
		return s.repo.ResetRateLimit(ctx, emailKey)
	})
	if err != nil {
		return domain.User{}, Session{}, err
	}
	return stored.User, session, nil
}

// Authenticate находит пользователя по токену из cookie.
func (s *Service) Authenticate(ctx context.Context, token string) (domain.User, error) {
	if token == "" {
		return domain.User{}, domain.ErrUnauthenticated
	}
	return s.repo.UserBySession(ctx, tokenHash(token))
}

func (s *Service) Logout(ctx context.Context, token string) error {
	if token == "" {
		return nil
	}
	return s.repo.DeleteSession(ctx, tokenHash(token))
}

func (s *Service) openSession(ctx context.Context, userID uuid.UUID) (Session, error) {
	raw := make([]byte, sessionTokenBytes)
	if _, err := rand.Read(raw); err != nil {
		return Session{}, fmt.Errorf("generate session token: %w", err)
	}
	token := base64.RawURLEncoding.EncodeToString(raw)
	expires := s.now().Add(SessionTTL)
	if err := s.repo.CreateSession(ctx, userID, tokenHash(token), expires); err != nil {
		return Session{}, err
	}
	return Session{Token: token, ExpiresAt: expires}, nil
}

func (s *Service) limit(ctx context.Context, key string, window time.Duration, max int) error {
	hits, err := s.repo.HitRateLimit(ctx, key, window)
	if err != nil {
		return err
	}
	if hits > max {
		return domain.ErrRateLimited
	}
	return nil
}

func tokenHash(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// hashKey не даёт почте и IP попасть в таблицу в открытом виде.
func hashKey(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:16])
}

// PurgeSessions удаляет истёкшие сессии.
func (s *Service) PurgeSessions(ctx context.Context) error { return s.repo.PurgeExpiredSessions(ctx) }
