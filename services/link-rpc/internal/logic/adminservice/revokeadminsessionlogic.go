package adminservicelogic

import (
	"context"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/svc"
	"github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"

	"github.com/zeromicro/go-zero/core/logx"
)

// RevokeAdminSessionLogic handles the RevokeAdminSession RPC.
type RevokeAdminSessionLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewRevokeAdminSessionLogic binds the request context and service dependencies.
func NewRevokeAdminSessionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RevokeAdminSessionLogic {
	return &RevokeAdminSessionLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// RevokeAdminSession signs out the session identified by a refresh digest.
func (l *RevokeAdminSessionLogic) RevokeAdminSession(
	in *linkv1.RevokeAdminSessionRequest,
) (*linkv1.RevokeAdminSessionResponse, error) {
	err := l.svcCtx.Sessions.Revoke(l.ctx, in.GetRefreshDigest())
	if err != nil {
		return nil, sessionError(l.ctx, err)
	}
	return &linkv1.RevokeAdminSessionResponse{}, nil
}
