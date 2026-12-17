// Package domain содержит церемонию создания ключа (DKG): состав, статусы и правила раундов.
// Сервер только координирует: пакеты для него непрозрачные байты, ключевого материала здесь нет.
package domain

import (
	"time"

	"github.com/google/uuid"

	"github.com/mmoldabe-dev/QOR/backend/internal/platform/apperr"
)

type Status string

const (
	Round1            Status = "round1"
	Round2            Status = "round2"
	Finalizing        Status = "finalizing"
	RegisteringWallet Status = "registering_wallet"
	Completed         Status = "completed"
	Failed            Status = "failed"
	Expired           Status = "expired"
)

// Live: церемония занимает фонд, новую запустить нельзя.
func (s Status) Live() bool {
	return s == Round1 || s == Round2 || s == Finalizing || s == RegisteringWallet
}

const (
	// MaxPackageBytes ограничивает пакеты DKG и результат: реальные пакеты на порядки меньше.
	MaxPackageBytes = 64 << 10
	// MaxTransportKeyBytes ограничивает публичный транспортный ключ.
	MaxTransportKeyBytes = 4 << 10
	// MaxParticipants: FROST-идентификатор занимает один байт, ноль зарезервирован.
	MaxParticipants = 255
	// TTL это время на всю церемонию с момента запуска.
	TTL = 15 * time.Minute
)

var (
	ErrRoundClosed    = apperr.New(apperr.Conflict, "keygen_round_closed", "the keygen session or round does not accept this operation")
	ErrRosterChanged  = apperr.New(apperr.Conflict, "keygen_roster_changed", "a participant left or lost the right to sign, start a new ceremony")
	ErrResultConflict = apperr.New(apperr.Conflict, "keygen_result_conflict", "participants produced different group packages, the ceremony failed")
	ErrInvalidRoster  = apperr.New(apperr.Unprocessable, "invalid_keygen_roster", "the ceremony roster is not valid")
	ErrInvalidPackage = apperr.New(apperr.Unprocessable, "invalid_keygen_package", "the keygen package is not valid")
	ErrNotParticipant = apperr.New(apperr.Forbidden, "forbidden", "only ceremony participants can use this session")
)

// CanHoldKey: подписывать могут owner, admin и member; restricted нет.
func CanHoldKey(role string) bool { return role == "owner" || role == "admin" || role == "member" }

type Participant struct {
	MemberID uuid.UUID
	// Identifier это FROST-идентификатор 1..255, назначается при запуске по порядку списка.
	Identifier         int32
	Round1Package      []byte
	TransportPublicKey []byte
	Round1Submitted    bool
	Round2Submitted    bool
	Finalized          bool
}

type Session struct {
	ID        uuid.UUID
	FundID    uuid.UUID
	Status    Status
	Threshold int32
	CreatedBy uuid.UUID
	ExpiresAt time.Time
	CreatedAt time.Time
	// Participants в порядке идентификаторов.
	Participants []Participant
}

func (s Session) Participant(memberID uuid.UUID) (Participant, bool) {
	for _, p := range s.Participants {
		if p.MemberID == memberID {
			return p, true
		}
	}
	return Participant{}, false
}

func (s Session) MemberIDs() []uuid.UUID {
	ids := make([]uuid.UUID, len(s.Participants))
	for i, p := range s.Participants {
		ids[i] = p.MemberID
	}
	return ids
}

// AllDone сообщает, что каждый участник прошёл шаг, заданный done.
func (s Session) AllDone(done func(Participant) bool) bool {
	for _, p := range s.Participants {
		if !done(p) {
			return false
		}
	}
	return true
}

// Expired: срок вышел. Регистрация кошелька не истекает: к этому моменту ключ уже создан.
func (s Session) Expired(now time.Time) bool {
	return s.Status != RegisteringWallet && !s.ExpiresAt.After(now)
}

// Envelope это шифротекст второго раунда от отправителя получателю.
type Envelope struct {
	SenderMemberID    uuid.UUID
	RecipientMemberID uuid.UUID
	EncryptedPackage  []byte
}

// View это сессия глазами одного участника.
type View struct {
	Session
	MyReceived        []Envelope
	MyRound1Submitted bool
	MyRound2Submitted bool
	MyFinalized       bool
}

// ValidateRoster проверяет состав при запуске: уникальные участники, владелец среди них,
// не меньше порога фонда и не больше 255.
func ValidateRoster(memberIDs []uuid.UUID, owner uuid.UUID, threshold int32) error {
	if len(memberIDs) < 2 || len(memberIDs) > MaxParticipants || int32(len(memberIDs)) < threshold {
		return ErrInvalidRoster
	}
	seen := make(map[uuid.UUID]struct{}, len(memberIDs))
	hasOwner := false
	for _, id := range memberIDs {
		if _, dup := seen[id]; dup {
			return ErrInvalidRoster
		}
		seen[id] = struct{}{}
		hasOwner = hasOwner || id == owner
	}
	if !hasOwner {
		return ErrInvalidRoster
	}
	return nil
}

// ValidateRound1 проверяет размеры публичного пакета и транспортного ключа.
func ValidateRound1(publicPackage, transportKey []byte) error {
	if len(publicPackage) == 0 || len(publicPackage) > MaxPackageBytes ||
		len(transportKey) == 0 || len(transportKey) > MaxTransportKeyBytes {
		return ErrInvalidPackage
	}
	return nil
}

// ValidateRound2 требует ровно один непустой пакет каждому другому участнику:
// без повторов, без пакета самому себе и без посторонних получателей.
func ValidateRound2(sender uuid.UUID, participants []Participant, packages []Envelope) error {
	if len(packages) != len(participants)-1 {
		return ErrInvalidPackage
	}
	want := make(map[uuid.UUID]struct{}, len(participants))
	for _, p := range participants {
		if p.MemberID != sender {
			want[p.MemberID] = struct{}{}
		}
	}
	for _, env := range packages {
		if _, ok := want[env.RecipientMemberID]; !ok {
			return ErrInvalidPackage // себе, посторонний или повтор
		}
		if len(env.EncryptedPackage) == 0 || len(env.EncryptedPackage) > MaxPackageBytes {
			return ErrInvalidPackage
		}
		delete(want, env.RecipientMemberID)
	}
	return nil
}

// ValidateGroupPackage проверяет размер публичного результата.
func ValidateGroupPackage(pkg []byte) error {
	if len(pkg) == 0 || len(pkg) > MaxPackageBytes {
		return ErrInvalidPackage
	}
	return nil
}
