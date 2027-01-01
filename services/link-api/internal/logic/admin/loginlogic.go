// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

// Package admin contains link-api management request logic.
package admin

import (
	"context"
	"time"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"
	"github.com/aliaxy/zero-link/services/link-api/internal/auth"
	"github.com/aliaxy/zero-link/services/link-api/internal/convert"
	"github.com/aliaxy/zero-link/services/link-api/internal/svc"
	"github.com/aliaxy/zero-link/services/link-api/internal/types"
	"github.com/aliaxy/zero-link/services/link-rpc/client/adminservice"

	"github.com/zeromicro/go-zero/core/logx"
)

// LoginLogic coordinates administrator login.
type LoginLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewLoginLogic creates administrator login logic.
func NewLoginLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LoginLogic {
	return &LoginLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// SessionGrant carries the JSON envelope and private cookie material separately.
type SessionGrant struct {
	Response      *types.LoginResponse
	CookieValue   string    `json:"-"`
	CookieExpires time.Time `json:"-"`
}

// Login keeps the raw cookie separate from the JSON response.
func (l *LoginLogic) Login(req *types.LoginRequest) (*SessionGrant, error) {
	session, raw, err := auth.CreateSession(l.ctx, l.svcCtx.AdminRPC, req.Username, req.Password)
	if err != nil {
		return nil, apierror.MutationFailure(err, apierror.InvalidCredentials)
	}
	l.Infow("login success", logx.Field("admin_id", session.Admin.Id))
	return sessionResponse(l.svcCtx.TokenManager, session, raw)
}

func sessionResponse(
	manager *auth.TokenManager, session *adminservice.AdminSession, raw string,
) (*SessionGrant, error) {
	subject := convert.AdminSubjectFromRPC(session.Admin)
	subject.SessionID = session.SessionId
	idle := time.UnixMicro(session.IdleExpiresUnixMicros).UTC()
	absolute := time.UnixMicro(session.AbsoluteExpiresUnixMicros).UTC()
	deadline := time.UnixMicro(min(session.IdleExpiresUnixMicros, session.AbsoluteExpiresUnixMicros))
	token, expires, err := manager.Create(subject, deadline)
	if err != nil {
		return nil, apierror.OutcomeUnknown
	}
	resp := &types.LoginResponse{Code: "OK", Message: "ok", Data: types.LoginData{
		AccessToken: token, AccessTokenExpiresAt: expires.Format(time.RFC3339Nano),
		IdleExpiresAt: idle.Format(time.RFC3339Nano), AbsoluteExpiresAt: absolute.Format(time.RFC3339Nano),
		Admin: convert.AdminInfoFromRPC(session.Admin),
	}}
	return &SessionGrant{Response: resp, CookieValue: raw, CookieExpires: absolute}, nil
}
