package adminservicelogic

import (
	"context"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/domain"
	"github.com/aliaxy/zero-link/services/link-rpc/internal/svc"
	"github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"

	"github.com/zeromicro/go-zero/core/logx"
)

// ChangeSessionPasswordLogic handles the ChangeSessionPassword RPC.
type ChangeSessionPasswordLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewChangeSessionPasswordLogic binds the request context and service dependencies.
func NewChangeSessionPasswordLogic(ctx context.Context, svcCtx *svc.ServiceContext) *ChangeSessionPasswordLogic {
	return &ChangeSessionPasswordLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// ChangeSessionPassword changes the password and revokes every session.
func (l *ChangeSessionPasswordLogic) ChangeSessionPassword(
	in *linkv1.ChangeSessionPasswordRequest,
) (*linkv1.ChangeSessionPasswordResponse, error) {
	err := domain.ChangeSessionPassword(l.ctx, l.svcCtx.Sessions, in.GetAdminId(), in.GetSessionId(),
		in.GetOldPassword(), in.GetNewPassword())
	if err != nil {
		return nil, sessionError(l.ctx, err)
	}
	return &linkv1.ChangeSessionPasswordResponse{}, nil
}
