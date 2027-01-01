package model

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// ActiveOwner is the only account state allowed to authorize a request.
	ActiveOwner = 1
	// SessionIDSize is the length of the random identifier carried in an access JWT.
	SessionIDSize = 16
)

var (
	// ErrSessionDenied covers invalid, expired and replayed credentials.
	ErrSessionDenied = errors.New("session invalid")
	// ErrCommitUnknown requires the caller to discard any proposed credential.
	ErrCommitUnknown = errors.New("session commit outcome unknown")
)

// Session contains the public owner view and server-enforced deadlines.
type Session struct {
	ID                       []byte
	Owner                    AdminUser
	IdleUntil, AbsoluteUntil time.Time
}

// SessionStore always reads the primary. The pool must decode DATETIME in UTC.
type SessionStore struct {
	db             *sql.DB
	ownerLocation  *time.Location
	clock          func() time.Time
	idle, lifetime time.Duration
}

// NewSessionStore binds a primary pool and a server clock to the session policy.
func NewSessionStore(
	db *sql.DB, ownerLocation *time.Location, clock func() time.Time, idle, lifetime time.Duration,
) *SessionStore {
	return &SessionStore{db: db, ownerLocation: ownerLocation, clock: clock, idle: idle, lifetime: lifetime}
}

func (s *SessionStore) now() time.Time { return s.clock().UTC().Truncate(time.Microsecond) }

// Keep bound hashes and digests out of SQL statement logging. Return only after
// Commit and preserve the distinction between a rejected write and an unknown commit.
func (s *SessionStore) transact(ctx context.Context, fn func(*sql.Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin session transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return fmt.Errorf("apply session transaction: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return ErrCommitUnknown
	}
	return nil
}

func expectOne(result sql.Result, err error) error {
	if err != nil {
		return fmt.Errorf("write session state: %w", err)
	}
	n, err := result.RowsAffected()
	if err != nil {
		return fmt.Errorf("check session write: %w", err)
	}
	if n != 1 {
		return errors.New("unexpected session write count")
	}
	return nil
}

const selectOwner = "SELECT id, username, password_hash, status, created_at FROM admin_user WHERE "

func (s *SessionStore) readOwner(row *sql.Row) (*AdminUser, error) {
	var a AdminUser
	err := row.Scan(&a.Id, &a.Username, &a.PasswordHash, &a.Status, &a.CreatedAt)
	if err != nil {
		return nil, fmt.Errorf("read owner: %w", err)
	}
	// The legacy owner DATETIME has no offset. Preserve its original DSN
	// interpretation even though this pool decodes session deadlines in UTC.
	t := a.CreatedAt
	a.CreatedAt = time.Date(t.Year(), t.Month(), t.Day(),
		t.Hour(), t.Minute(), t.Second(), t.Nanosecond(), s.ownerLocation)
	return &a, nil
}

// FindOneByUsername bypasses generated caches for password verification.
func (s *SessionStore) FindOneByUsername(ctx context.Context, username string) (*AdminUser, error) {
	return s.readOwner(s.db.QueryRowContext(ctx, selectOwner+"username=?", username))
}

// FindOne retrieves the primary account state for profile and password checks.
func (s *SessionStore) FindOne(ctx context.Context, id int64) (*AdminUser, error) {
	return s.readOwner(s.db.QueryRowContext(ctx, selectOwner+"id=?", id))
}

func (s *SessionStore) lockOwner(ctx context.Context, tx *sql.Tx, id int64) (*AdminUser, error) {
	a, err := s.readOwner(tx.QueryRowContext(ctx, selectOwner+"id=? FOR UPDATE", id))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrSessionDenied
	}
	return a, err
}

// The bcrypt comparison happens before locking. Reject a stale snapshot after any password change.
func (s *SessionStore) lockVerifiedOwner(ctx context.Context, tx *sql.Tx, verified *AdminUser) (*AdminUser, error) {
	a, err := s.lockOwner(ctx, tx, verified.Id)
	if err != nil {
		return nil, err
	}
	if a.Status != ActiveOwner || a.PasswordHash != verified.PasswordHash || a.Username != verified.Username {
		return nil, ErrSessionDenied
	}
	return a, nil
}

func insertCredential(ctx context.Context, tx *sql.Tx, id, digest []byte, now time.Time) error {
	return expectOne(tx.ExecContext(ctx,
		"INSERT INTO admin_refresh_token (session_id,digest,issued_at) VALUES (?,?,?)", id, digest, now))
}

// Create inserts the session and first credential under the verified owner's lock.
func (s *SessionStore) Create(ctx context.Context, verified *AdminUser, digest []byte) (*Session, error) {
	if len(digest) != sha256.Size {
		return nil, ErrSessionDenied
	}
	id := make([]byte, SessionIDSize)
	rand.Read(id)
	var result *Session
	err := s.transact(ctx, func(tx *sql.Tx) error {
		a, err := s.lockVerifiedOwner(ctx, tx, verified)
		if err != nil {
			return err
		}
		now := s.now()
		a.PasswordHash = ""
		result = &Session{ID: id, Owner: *a, IdleUntil: now.Add(s.idle), AbsoluteUntil: now.Add(s.lifetime)}
		if err := expectOne(tx.ExecContext(ctx, `INSERT INTO admin_session
 (session_id,owner_id,created_at,last_activity_at,idle_expires_at,absolute_expires_at)
 VALUES (?,?,?,?,?,?)`, id, a.Id, now, now, result.IdleUntil, result.AbsoluteUntil)); err != nil {
			return err
		}
		return insertCredential(ctx, tx, id, digest, now)
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

type lockedSession struct {
	Session
	last    time.Time
	revoked sql.NullTime
	current []byte
}

func (s *SessionStore) lockOwnerSession(
	ctx context.Context, tx *sql.Tx, owner int64, id []byte,
) (*lockedSession, error) {
	a, err := s.lockOwner(ctx, tx, owner)
	if err != nil {
		return nil, err
	}
	return lockSession(ctx, tx, a, id)
}

// The caller holds the owner lock. Always lock the session before its credential.
func lockSession(ctx context.Context, tx *sql.Tx, a *AdminUser, id []byte) (*lockedSession, error) {
	if len(id) != SessionIDSize {
		return nil, ErrSessionDenied
	}
	session := new(lockedSession)
	session.ID, session.Owner = id, *a
	session.Owner.PasswordHash = ""
	err := tx.QueryRowContext(ctx, `SELECT last_activity_at,idle_expires_at,absolute_expires_at,revoked_at
 FROM admin_session WHERE session_id=? AND owner_id=? FOR UPDATE`, id, a.Id).
		Scan(&session.last, &session.IdleUntil, &session.AbsoluteUntil, &session.revoked)
	if err != nil {
		return nil, sessionReadError(err)
	}
	err = tx.QueryRowContext(ctx, `SELECT digest FROM admin_refresh_token
 WHERE session_id=? AND current_slot=1 FOR UPDATE`, id).Scan(&session.current)
	if err != nil {
		return nil, sessionReadError(err)
	}
	return session, nil
}

func sessionReadError(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return ErrSessionDenied
	}
	return fmt.Errorf("read session credential: %w", err)
}

func (session *lockedSession) valid(now time.Time) bool {
	return session.Owner.Status == ActiveOwner && !session.revoked.Valid &&
		now.Before(session.IdleUntil) && now.Before(session.AbsoluteUntil)
}

// Validate checks a JWT's owner and session. Only foreground actions may extend idle time.
func (s *SessionStore) Validate(ctx context.Context, owner int64, id []byte, foreground bool) (*Session, error) {
	var result *Session
	err := s.transact(ctx, func(tx *sql.Tx) error {
		session, err := s.lockOwnerSession(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		now := s.now()
		if !session.valid(now) {
			return ErrSessionDenied
		}
		if foreground && now.After(session.last) {
			session.IdleUntil = now.Add(s.idle)
			if err := expectOne(tx.ExecContext(ctx,
				"UPDATE admin_session SET last_activity_at=?,idle_expires_at=? WHERE session_id=?",
				now, session.IdleUntil, id)); err != nil {
				return err
			}
		}
		result = &session.Session
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}

// A digest locates a candidate only. Recheck membership under locks, including
// spent credentials, so a racing logout still revokes the rotated session.
func (s *SessionStore) byDigest(ctx context.Context, digest []byte,
	fn func(tx *sql.Tx, session *lockedSession, now time.Time, spent bool) error,
) error {
	if len(digest) != sha256.Size {
		return ErrSessionDenied
	}
	var owner int64
	var id []byte
	err := s.db.QueryRowContext(ctx, `SELECT s.owner_id,s.session_id FROM admin_refresh_token t
 JOIN admin_session s ON s.session_id=t.session_id WHERE t.digest=?`, digest).Scan(&owner, &id)
	if err != nil {
		return sessionReadError(err)
	}
	return s.transact(ctx, func(tx *sql.Tx) error {
		session, err := s.lockOwnerSession(ctx, tx, owner, id)
		if err != nil {
			return err
		}
		spent := !bytes.Equal(session.current, digest)
		if spent {
			var used time.Time
			err = tx.QueryRowContext(ctx, `SELECT consumed_at FROM admin_refresh_token
 WHERE digest=? AND session_id=? AND consumed_at IS NOT NULL FOR UPDATE`, digest, id).Scan(&used)
			if err != nil {
				return sessionReadError(err)
			}
		}
		return fn(tx, session, s.now(), spent)
	})
}

func revoke(ctx context.Context, tx *sql.Tx, session *lockedSession, now time.Time) error {
	if session.revoked.Valid {
		return nil
	}
	return expectOne(tx.ExecContext(ctx,
		"UPDATE admin_session SET revoked_at=? WHERE session_id=? AND revoked_at IS NULL", now, session.ID))
}

// Rotate consumes a digest once. A confirmed replay commits revocation before denial.
func (s *SessionStore) Rotate(ctx context.Context, digest, next []byte) (*Session, error) {
	var result *Session
	err := s.byDigest(ctx, digest, func(tx *sql.Tx, session *lockedSession, now time.Time, spent bool) error {
		if spent {
			return revoke(ctx, tx, session, now)
		}
		if !session.valid(now) || len(next) != sha256.Size || bytes.Equal(digest, next) {
			return ErrSessionDenied
		}
		if err := expectOne(tx.ExecContext(ctx,
			"UPDATE admin_refresh_token SET consumed_at=? WHERE digest=? AND consumed_at IS NULL", now, digest)); err != nil {
			return err
		}
		if err := insertCredential(ctx, tx, session.ID, next, now); err != nil {
			return err
		}
		result = &session.Session
		return nil
	})
	if err != nil {
		return nil, err
	}
	if result == nil {
		return nil, ErrSessionDenied
	}
	return result, nil
}

// Revoke makes repeated logout with a missing or already revoked credential harmless.
func (s *SessionStore) Revoke(ctx context.Context, digest []byte) error {
	err := s.byDigest(ctx, digest, func(tx *sql.Tx, session *lockedSession, now time.Time, _ bool) error {
		return revoke(ctx, tx, session, now)
	})
	if errors.Is(err, ErrSessionDenied) {
		return nil
	}
	return err
}

// ReplacePassword atomically revokes all sessions. Only the legacy RPC omits the session ID.
func (s *SessionStore) ReplacePassword(ctx context.Context, verified *AdminUser, id []byte, hash string) error {
	return s.transact(ctx, func(tx *sql.Tx) error {
		a, err := s.lockVerifiedOwner(ctx, tx, verified)
		if err != nil {
			return err
		}
		if id != nil {
			session, err := lockSession(ctx, tx, a, id)
			if err != nil {
				return err
			}
			if !session.valid(s.now()) {
				return ErrSessionDenied
			}
		}
		if err := expectOne(tx.ExecContext(ctx, "UPDATE admin_user SET password_hash=? WHERE id=?", hash, a.Id)); err != nil {
			return fmt.Errorf("replace owner password: %w", err)
		}
		res, err := tx.ExecContext(ctx, `UPDATE admin_session SET revoked_at=?
 WHERE owner_id=? AND revoked_at IS NULL ORDER BY session_id`, s.now(), a.Id)
		if err != nil {
			return fmt.Errorf("revoke owner sessions: %w", err)
		}
		n, err := res.RowsAffected()
		if err != nil {
			return fmt.Errorf("count revoked sessions: %w", err)
		}
		if id != nil && n == 0 {
			return ErrSessionDenied
		}
		return nil
	})
}
