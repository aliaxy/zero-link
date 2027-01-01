package adminservicelogic

import (
	"context"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/svc"
	"github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"

	"github.com/zeromicro/go-zero/core/logx"
)

// RotateAdminSessionLogic handles the RotateAdminSession RPC.
type RotateAdminSessionLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewRotateAdminSessionLogic binds the request context and service dependencies.
func NewRotateAdminSessionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *RotateAdminSessionLogic {
	return &RotateAdminSessionLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// RotateAdminSession consumes a refresh digest and detects replay.
func (l *RotateAdminSessionLogic) RotateAdminSession(
	in *linkv1.RotateAdminSessionRequest,
) (*linkv1.RotateAdminSessionResponse, error) {
	session, err := l.svcCtx.Sessions.Rotate(l.ctx, in.GetRefreshDigest(), in.GetReplacementDigest())
	if err != nil {
		return nil, sessionError(l.ctx, err)
	}
	return &linkv1.RotateAdminSessionResponse{Session: sessionMessage(session)}, nil
}
