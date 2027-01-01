// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package admin

import (
	"context"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"
	"github.com/aliaxy/zero-link/services/link-api/internal/auth"
	"github.com/aliaxy/zero-link/services/link-api/internal/svc"
	"github.com/aliaxy/zero-link/services/link-api/internal/types"
	"github.com/aliaxy/zero-link/services/link-rpc/client/adminservice"

	"github.com/zeromicro/go-zero/core/logx"
)

// LogoutLogic revokes the current login.
type LogoutLogic struct {
	logx.Logger
	ctx    context.Context
	svcCtx *svc.ServiceContext
}

// NewLogoutLogic binds the session client.
func NewLogoutLogic(ctx context.Context, svcCtx *svc.ServiceContext) *LogoutLogic {
	return &LogoutLogic{
		Logger: logx.WithContext(ctx),
		ctx:    ctx,
		svcCtx: svcCtx,
	}
}

// Logout accepts a missing cookie after a successful prior logout.
func (l *LogoutLogic) Logout(raw string) (resp *types.LogoutResponse, err error) {
	if raw != "" {
		_, err = l.svcCtx.AdminRPC.RevokeAdminSession(l.ctx, &adminservice.RevokeAdminSessionRequest{
			RefreshDigest: auth.RefreshDigest(raw),
		})
		if err != nil {
			return nil, apierror.MutationFailure(err, apierror.InvalidSession)
		}
	}
	return &types.LogoutResponse{Code: "OK", Message: "ok"}, nil
}
