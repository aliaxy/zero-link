package adminservicelogic

import (
	"context"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/svc"
	"github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"

	"github.com/zeromicro/go-zero/core/logx"
)

// ValidateAdminSessionLogic handles the ValidateAdminSession RPC.
type ValidateAdminSessionLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewValidateAdminSessionLogic binds the request context and service dependencies.
func NewValidateAdminSessionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ValidateAdminSessionLogic {
	return &ValidateAdminSessionLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ValidateAdminSession checks the primary and conditionally records activity.
func (l *ValidateAdminSessionLogic) ValidateAdminSession(
	in *linkv1.ValidateAdminSessionRequest,
) (*linkv1.ValidateAdminSessionResponse, error) {
	session, err := l.svcCtx.Sessions.Validate(l.ctx, in.GetAdminId(), in.GetSessionId(), in.GetForeground())
	if err != nil {
		return nil, sessionError(l.ctx, err)
	}
	return &linkv1.ValidateAdminSessionResponse{Session: sessionMessage(session)}, nil
}
