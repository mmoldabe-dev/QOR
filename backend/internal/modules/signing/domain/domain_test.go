package domain_test

import (
	"testing"
	"time"

	"github.com/mmoldabe-dev/QOR/backend/internal/modules/signing/domain"
)

func TestEffectiveStatusExpiresOnlyBeforeBroadcast(t *testing.T) {
	deadline := time.Date(2026, 12, 17, 10, 0, 0, 0, time.UTC)
	cases := []struct {
		status domain.Status
		now    time.Time
		want   domain.Status
	}{
		{domain.CollectingCommitments, deadline.Add(-time.Second), domain.CollectingCommitments},
		{domain.CollectingCommitments, deadline, domain.Expired}, // подписи не принимаются уже в момент срока
		{domain.PreparingPackage, deadline.Add(time.Minute), domain.Expired},
		{domain.CollectingShares, deadline.Add(time.Minute), domain.Expired},
		// После попытки отправки срок ничего не значит: транзакция могла уйти в сеть.
		{domain.Broadcasting, deadline.Add(time.Hour), domain.Broadcasting},
		{domain.Broadcast, deadline.Add(time.Hour), domain.Broadcast},
		{domain.Failed, deadline.Add(time.Hour), domain.Failed},
	}
	for _, c := range cases {
		s := domain.Session{Status: c.status, Deadline: deadline}
		if got := s.EffectiveStatus(c.now); got != c.want {
			t.Errorf("%s at %v: effective status = %s, want %s", c.status, c.now.Sub(deadline), got, c.want)
		}
	}
}

func TestPayloadSizeLimits(t *testing.T) {
	for name, check := range map[string]func([]byte) error{"commitment": domain.ValidateCommitment, "share": domain.ValidateShare} {
		if err := check(nil); err == nil {
			t.Errorf("%s: empty payload accepted", name)
		}
		if err := check(make([]byte, 1)); err != nil {
			t.Errorf("%s: one byte rejected: %v", name, err)
		}
		if err := check(make([]byte, domain.MaxPayloadBytes)); err != nil {
			t.Errorf("%s: maximum size rejected: %v", name, err)
		}
		if err := check(make([]byte, domain.MaxPayloadBytes+1)); err == nil {
			t.Errorf("%s: oversized payload accepted", name)
		}
	}
}

func TestEventReasonMapsOnlyDeadlineToExpired(t *testing.T) {
	cases := map[string]string{
		domain.ReasonDeadline:       domain.EventExpired,
		domain.ReasonFeeLimit:       domain.EventSigningFailed,
		domain.ReasonInsufficient:   domain.EventSigningFailed,
		domain.ReasonInvalidAddress: domain.EventSigningFailed,
		domain.ReasonInvalidInput:   domain.EventSigningFailed,
		domain.ReasonInvalidShare:   domain.EventSigningFailed,
	}
	for reason, want := range cases {
		if got := domain.EventReason(reason); got != want {
			t.Errorf("EventReason(%q) = %q, want %q", reason, got, want)
		}
	}
}
