// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package admin

import (
	"context"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"
	"github.com/aliaxy/zero-link/services/link-api/internal/auth"
	"github.com/aliaxy/zero-link/services/link-api/internal/svc"

	"github.com/zeromicro/go-zero/core/logx"
)

// RefreshTokenLogic rotates a refresh token and issues a new access token.
type RefreshTokenLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewRefreshTokenLogic creates refresh token rotation logic.
func NewRefreshTokenLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RefreshTokenLogic {
	return &RefreshTokenLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// RefreshToken rotates the cookie exactly once.
func (l *RefreshTokenLogic) RefreshToken(previous string) (*SessionGrant, error) {
	session, raw, err := auth.RotateSession(l.ctx, l.svcCtx.AdminRPC, previous)
	if err != nil {
		return nil, apierror.MutationFailure(err, apierror.InvalidSession)
	}
	return sessionResponse(l.svcCtx.TokenManager, session, raw)
}
