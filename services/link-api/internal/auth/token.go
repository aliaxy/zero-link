// Package auth contains management authentication helpers for link-api.
package auth

import (
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"github.com/golang-jwt/jwt/v4"
)

const sessionIDBytes = 16

// Use the same precision as the MySQL session deadlines. Configure the JWT
// library once at package startup, before any concurrent signing or parsing.
func init() { jwt.TimePrecision = time.Microsecond }

// ErrInvalidToken reports an invalid or malformed management token.
var ErrInvalidToken = errors.New("invalid token")

// ErrAccessExpired distinguishes a signed session token eligible for renewal.
var ErrAccessExpired = errors.New("access expired")

// Config contains JWT token settings for management authentication.
type Config struct {
	Secret          string
	TokenTTLSeconds int64
	Now             func() time.Time
}

// AdminSubject is the authenticated administrator identity stored in a token.
type AdminSubject struct {
	ID        int64
	Username  string
	SessionID []byte
	// Filled from the authoritative session response only.
	Status    int64
	CreatedAt string
}

// TokenManager creates and validates management JWTs.
type TokenManager struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

type claims struct {
	SessionID []byte `json:"sid"`
	AdminID   int64  `json:"admin_id"`
	Username  string `json:"username"`
	jwt.RegisteredClaims
}

// NewTokenManager creates a token manager from configuration.
func NewTokenManager(c Config) *TokenManager {
	now := c.Now
	if now == nil {
		now = time.Now
	}

	return &TokenManager{
		secret: []byte(c.Secret),
		ttl:    time.Duration(c.TokenTTLSeconds) * time.Second,
		now:    now,
	}
}

// Create signs a JWT for the given administrator subject.
func (m *TokenManager) Create(subject AdminSubject, deadline time.Time) (string, time.Time, error) {
	now := m.now().UTC()
	expiresAt := now.Add(m.ttl)
	if deadline.Before(expiresAt) {
		expiresAt = deadline
	}
	expiresAt = expiresAt.UTC().Truncate(time.Microsecond)
	if !expiresAt.After(now) || len(subject.SessionID) != sessionIDBytes || subject.ID <= 0 || subject.Username == "" {
		return "", time.Time{}, ErrInvalidToken
	}
	registered := jwt.RegisteredClaims{
		ID:        rand.Text(),
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(expiresAt),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims{
		SessionID:        subject.SessionID,
		AdminID:          subject.ID,
		Username:         subject.Username,
		RegisteredClaims: registered,
	})

	signed, err := token.SignedString(m.secret)
	if err != nil {
		return "", time.Time{}, fmt.Errorf("sign management token: %w", err)
	}

	return signed, expiresAt, nil
}

// Validate verifies a JWT and returns its administrator subject.
func (m *TokenManager) Validate(rawToken string) (AdminSubject, error) {
	if rawToken == "" {
		return AdminSubject{}, ErrInvalidToken
	}

	parsedClaims := &claims{}
	parser := jwt.NewParser(jwt.WithoutClaimsValidation())
	token, err := parser.ParseWithClaims(rawToken, parsedClaims, func(token *jwt.Token) (any, error) {
		if token.Method != jwt.SigningMethodHS256 {
			return nil, ErrInvalidToken
		}
		return m.secret, nil
	})
	if err != nil || !token.Valid {
		return AdminSubject{}, ErrInvalidToken
	}

	now := m.now().UTC()
	if parsedClaims.ExpiresAt == nil || len(parsedClaims.SessionID) != sessionIDBytes ||
		parsedClaims.AdminID <= 0 || parsedClaims.Username == "" ||
		!parsedClaims.VerifyIssuedAt(now, true) || !parsedClaims.VerifyNotBefore(now, false) ||
		!parsedClaims.ExpiresAt.After(parsedClaims.IssuedAt.Time) {
		return AdminSubject{}, ErrInvalidToken
	}
	subject := AdminSubject{ID: parsedClaims.AdminID, Username: parsedClaims.Username, SessionID: parsedClaims.SessionID}
	if !parsedClaims.VerifyExpiresAt(now, true) {
		return subject, ErrAccessExpired
	}
	return subject, nil
}
