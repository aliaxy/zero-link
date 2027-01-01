package auth

import (
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

func TestTokenManager_CreateAndValidate(t *testing.T) {
	now := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	manager := NewTokenManager(Config{
		Secret:          "local-test-secret-for-unit-tests!!!!!",
		TokenTTLSeconds: 3600,
		Now:             func() time.Time { return now },
	})

	token, expiresAt, err := manager.Create(AdminSubject{
		ID:       42,
		Username: "admin", SessionID: make([]byte, 16),
	}, now.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if want := now.Add(time.Hour); !expiresAt.Equal(want) {
		t.Fatalf("expiresAt = %v, want %v", expiresAt, want)
	}

	got, err := manager.Validate(token)
	if err != nil {
		t.Fatalf("Validate() error = %v", err)
	}

	if got.ID != 42 {
		t.Fatalf("subject ID = %d, want 42", got.ID)
	}
	if got.Username != "admin" {
		t.Fatalf("subject username = %q, want admin", got.Username)
	}
}

func TestTokenManager_ValidateRejectsExpiredToken(t *testing.T) {
	issuedAt := time.Date(2026, 5, 27, 12, 0, 0, 0, time.UTC)
	manager := NewTokenManager(Config{
		Secret:          "local-test-secret-for-unit-tests!!!!!",
		TokenTTLSeconds: 1,
		Now:             func() time.Time { return issuedAt },
	})

	token, _, err := manager.Create(AdminSubject{
		ID:       42,
		Username: "admin", SessionID: make([]byte, 16),
	}, issuedAt.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	expiredManager := NewTokenManager(Config{
		Secret:          "local-test-secret-for-unit-tests!!!!!",
		TokenTTLSeconds: 1,
		Now:             func() time.Time { return issuedAt.Add(time.Second) },
	})

	if _, err := expiredManager.Validate(token); err != ErrAccessExpired {
		t.Fatal("Validate() error = nil, want expired token error")
	}
}

func TestTokenManager_ValidateRejectsWrongSecret(t *testing.T) {
	manager := NewTokenManager(Config{
		Secret:          "local-test-secret-for-unit-tests!!!!!",
		TokenTTLSeconds: 3600,
	})

	token, _, err := manager.Create(AdminSubject{
		ID:       42,
		Username: "admin", SessionID: make([]byte, 16),
	}, time.Now().Add(2*time.Hour))
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	wrongManager := NewTokenManager(Config{
		Secret:          "different-secret-for-unit-tests!!!!!",
		TokenTTLSeconds: 3600,
	})

	if _, err := wrongManager.Validate(token); err == nil {
		t.Fatal("Validate() error = nil, want signature error")
	}
}

func TestRejectSignedLegacyTokenAndRespectSessionDeadline(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	manager := NewTokenManager(Config{
		Secret: "unit-test-only", TokenTTLSeconds: 900, Now: func() time.Time { return now },
	})
	for _, expiration := range []time.Time{now.Add(time.Minute), now.Add(-time.Minute)} {
		legacy := jwt.NewWithClaims(jwt.SigningMethodHS256, jwt.MapClaims{
			"admin_id": 42, "username": "admin", "iat": now.Add(-time.Hour).Unix(), "exp": expiration.Unix(),
		})
		raw, err := legacy.SignedString(manager.secret)
		if err != nil {
			t.Fatal("legacy fixture signing failed")
		}
		if _, err = manager.Validate(raw); err != ErrInvalidToken {
			t.Fatal("legacy token must never trigger renewal")
		}
	}
	deadline := now.Add(30 * time.Second)
	token, expiry, err := manager.Create(AdminSubject{ID: 42, Username: "admin", SessionID: make([]byte, 16)}, deadline)
	if err != nil || !expiry.Equal(deadline) {
		t.Fatal("JWT not bounded by session deadline")
	}
	now = deadline
	if _, err = manager.Validate(token + "bad"); err != ErrInvalidToken {
		t.Fatal("invalid signature triggered renewal")
	}
}

func TestLastFractionOfSession(t *testing.T) {
	now := time.Date(2027, 1, 1, 0, 0, 0, 125000000, time.UTC)
	manager := NewTokenManager(Config{
		Secret: "unit-test-only", TokenTTLSeconds: 900, Now: func() time.Time { return now },
	})
	deadline := now.Add(125 * time.Millisecond)
	subject := AdminSubject{ID: 1, Username: "admin", SessionID: make([]byte, 16)}
	raw, expiry, err := manager.Create(subject, deadline)
	if err != nil || !expiry.Equal(deadline) {
		t.Fatal("lost fractional session lifetime")
	}
	if _, err = manager.Validate(raw); err != nil {
		t.Fatal("live session rejected")
	}
	now = deadline
	if _, err = manager.Validate(raw); err != ErrAccessExpired {
		t.Fatal("accepted token at expiry")
	}
}
