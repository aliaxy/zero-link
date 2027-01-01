package adminservicelogic

import (
	"context"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/domain"
	"github.com/aliaxy/zero-link/services/link-rpc/internal/svc"
	"github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"

	"github.com/zeromicro/go-zero/core/logx"
)

// CreateAdminSessionLogic handles the CreateAdminSession RPC.
type CreateAdminSessionLogic struct {
	ctx    context.Context
	svcCtx *svc.ServiceContext
	logx.Logger
}

// NewCreateAdminSessionLogic binds the request context and service dependencies.
func NewCreateAdminSessionLogic(ctx context.Context, svcCtx *svc.ServiceContext) *CreateAdminSessionLogic {
	return &CreateAdminSessionLogic{
		ctx:    ctx,
		svcCtx: svcCtx,
		Logger: logx.WithContext(ctx),
	}
}

// CreateAdminSession binds a verified password to a fresh session.
func (l *CreateAdminSessionLogic) CreateAdminSession(
	in *linkv1.CreateAdminSessionRequest,
) (*linkv1.CreateAdminSessionResponse, error) {
	a, err := domain.AuthenticateAdmin(l.ctx, l.svcCtx.Sessions, in.GetUsername(), in.GetPassword())
	if err != nil {
		return nil, sessionError(l.ctx, err)
	}
	session, err := l.svcCtx.Sessions.Create(l.ctx, a, in.GetRefreshDigest())
	if err != nil {
		return nil, sessionError(l.ctx, err)
	}
	return &linkv1.CreateAdminSessionResponse{Session: sessionMessage(session)}, nil
}
