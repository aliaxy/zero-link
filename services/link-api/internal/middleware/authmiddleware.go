// Package middleware contains link-api HTTP middleware.
package middleware

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"
	"github.com/aliaxy/zero-link/services/link-api/internal/auth"
	"github.com/aliaxy/zero-link/services/link-rpc/client/adminservice"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type contextKey string

const adminSubjectContextKey contextKey = "admin-subject"

// AuthMiddleware validates management Bearer tokens.
type AuthMiddleware struct {
	tokenManager *auth.TokenManager
	admin        adminservice.AdminService
}

// NewAuthMiddleware creates management authentication middleware.
func NewAuthMiddleware(tokenManager *auth.TokenManager, admin adminservice.AdminService) *AuthMiddleware {
	return &AuthMiddleware{
		tokenManager: tokenManager, admin: admin,
	}
}

// Handle rejects unauthenticated requests and stores the admin subject on success.
func (m *AuthMiddleware) Handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		subject, err := m.authenticate(r)
		expired := errors.Is(err, auth.ErrAccessExpired)
		if err != nil && !expired {
			apierror.InvalidAccess.Write(w)
			return
		}

		// Only an expired, still-live session may trigger automatic renewal.
		validated, err := m.admin.ValidateAdminSession(r.Context(), &adminservice.ValidateAdminSessionRequest{
			AdminId: subject.ID, SessionId: subject.SessionID,
			Foreground: !expired && singleHeader(r, "X-Zero-Link-Activity", "foreground"),
		})
		if status.Code(err) == codes.Unauthenticated {
			apierror.InvalidSession.Write(w)
			return
		}
		session := validated.GetSession()
		if err != nil || session.GetAdmin().GetId() != subject.ID || !bytes.Equal(session.GetSessionId(), subject.SessionID) {
			apierror.Unavailable.Write(w)
			return
		}
		if expired {
			apierror.AccessExpired.Write(w)
			return
		}
		subject.Username = session.Admin.Username
		subject.Status, subject.CreatedAt = session.Admin.Status, session.Admin.CreatedAt
		idle := time.UnixMicro(session.IdleExpiresUnixMicros).UTC()
		w.Header().Set("X-Zero-Link-Idle-Expires-At", idle.Format(time.RFC3339Nano))
		logx.WithContext(r.Context()).Infow("admin authenticated",
			logx.Field("admin_id", subject.ID),
			logx.Field("username", subject.Username),
		)
		ctx := ContextWithAdminSubject(r.Context(), subject)
		next(w, r.WithContext(ctx))
	}
}

// AdminSubjectFromContext returns the authenticated administrator subject from context.
func AdminSubjectFromContext(ctx context.Context) (auth.AdminSubject, bool) {
	subject, ok := ctx.Value(adminSubjectContextKey).(auth.AdminSubject)
	return subject, ok
}

// ContextWithAdminSubject stores the authenticated administrator subject in context.
func ContextWithAdminSubject(ctx context.Context, subject auth.AdminSubject) context.Context {
	return context.WithValue(ctx, adminSubjectContextKey, subject)
}

func (m *AuthMiddleware) authenticate(r *http.Request) (auth.AdminSubject, error) {
	const prefix = "Bearer "

	header := r.Header.Get("Authorization")
	if len(r.Header.Values("Authorization")) != 1 || !strings.HasPrefix(header, prefix) {
		return auth.AdminSubject{}, auth.ErrInvalidToken
	}

	return m.tokenManager.Validate(strings.TrimSpace(strings.TrimPrefix(header, prefix)))
}
