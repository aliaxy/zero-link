package domain

import (
	"context"
	"errors"
	"fmt"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/model"
)

const (
	// AdminStatusActive allows an administrator to use management APIs.
	AdminStatusActive = model.ActiveOwner
	// AdminStatusDisabled blocks management authentication.
	AdminStatusDisabled = 2
)

var (
	// ErrInvalidArgument reports invalid management input.
	ErrInvalidArgument = errors.New("invalid argument")
	// ErrUnauthenticated reports invalid administrator credentials.
	ErrUnauthenticated = errors.New("unauthenticated")
	// ErrWrongPassword distinguishes a failed password confirmation from an invalid session.
	ErrWrongPassword = errors.New("incorrect current password")
	// ErrNotFound reports a missing or hidden management resource.
	ErrNotFound = errors.New("not found")
	// ErrConflict reports a duplicate management resource.
	ErrConflict = errors.New("conflict")
	// ErrPermissionDenied reports a disabled short link that cannot redirect.
	ErrPermissionDenied = errors.New("permission denied")
	// ErrGone reports an expired short link that can no longer redirect.
	ErrGone = errors.New("gone")
)

// AdminFinder finds administrator records by username.
type AdminFinder interface {
	FindOneByUsername(ctx context.Context, username string) (*model.AdminUser, error)
}

// AuthenticateAdmin validates administrator credentials and status.
func AuthenticateAdmin(ctx context.Context, finder AdminFinder, username, password string) (*model.AdminUser, error) {
	if username == "" || password == "" {
		return nil, ErrInvalidArgument
	}

	admin, err := finder.FindOneByUsername(ctx, username)
	if errors.Is(err, model.ErrNotFound) {
		return nil, ErrUnauthenticated
	}
	if err != nil {
		return nil, fmt.Errorf("find owner for login: %w", err)
	}
	if admin.Status != AdminStatusActive {
		return nil, ErrUnauthenticated
	}
	if !VerifyPassword(admin.PasswordHash, password) {
		return nil, ErrUnauthenticated
	}

	return admin, nil
}

// GetActiveAdminProfile returns an active administrator profile.
func GetActiveAdminProfile(admin *model.AdminUser) (*model.AdminUser, error) {
	if admin == nil || admin.Status != AdminStatusActive {
		return nil, ErrNotFound
	}
	return admin, nil
}

// ChangePassword preserves the legacy authenticated RPC until the HTTP switch.
func ChangePassword(ctx context.Context, store *model.SessionStore, adminID int64,
	oldPassword, newPassword string,
) error {
	return changePassword(ctx, store, adminID, nil, oldPassword, newPassword)
}

// ChangeSessionPassword never falls back to legacy authorization on a missing ID.
func ChangeSessionPassword(ctx context.Context, store *model.SessionStore, adminID int64, sessionID []byte,
	oldPassword, newPassword string,
) error {
	if len(sessionID) != model.SessionIDSize {
		return ErrUnauthenticated
	}
	return changePassword(ctx, store, adminID, sessionID, oldPassword, newPassword)
}

// Perform bcrypt outside the transaction. The store rechecks
// the verified hash under the owner lock before changing it and revoking sessions.
func changePassword(ctx context.Context, store *model.SessionStore, adminID int64, sessionID []byte,
	oldPassword, newPassword string,
) error {
	if adminID <= 0 || oldPassword == "" || newPassword == "" || len(newPassword) > 72 {
		return ErrInvalidArgument
	}
	admin, err := store.FindOne(ctx, adminID)
	if errors.Is(err, model.ErrNotFound) {
		return ErrUnauthenticated
	}
	if err != nil {
		return fmt.Errorf("read owner for password change: %w", err)
	}
	if admin.Status != AdminStatusActive {
		return ErrUnauthenticated
	}
	// Never reveal a password decision for an invalid session. Recheck under
	// the write lock after bcrypt, since logout can race the comparison.
	if sessionID != nil {
		if _, err := store.Validate(ctx, adminID, sessionID, false); err != nil {
			return err
		}
	}
	if !VerifyPassword(admin.PasswordHash, oldPassword) {
		return ErrWrongPassword
	}
	hash, err := HashPassword(newPassword)
	if err != nil {
		return fmt.Errorf("hash new password: %w", err)
	}
	return store.ReplacePassword(ctx, admin, sessionID, hash)
}
