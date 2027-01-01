package adminservicelogic

import (
	"context"
	"errors"

	"github.com/zeromicro/go-zero/core/logx"
	"google.golang.org/grpc"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/domain"
	"github.com/aliaxy/zero-link/services/link-rpc/internal/model"
	linkv1 "github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func sessionMessage(s *model.Session) *linkv1.AdminSession {
	return &linkv1.AdminSession{
		SessionId: s.ID, Admin: adminProfile(&s.Owner),
		IdleExpiresUnixMicros: s.IdleUntil.UnixMicro(), AbsoluteExpiresUnixMicros: s.AbsoluteUntil.UnixMicro(),
	}
}

// Never expose a driver error, credential or candidate replacement to the caller.
func sessionError(ctx context.Context, err error) error {
	method, _ := grpc.Method(ctx)

	switch {
	case errors.Is(err, model.ErrCommitUnknown):
		logx.WithContext(ctx).Errorw("session commit outcome unknown", logx.Field("method", method))
		return status.Error(codes.Unknown, "session outcome unknown")
	case errors.Is(err, domain.ErrInvalidArgument):
		return status.Error(codes.InvalidArgument, "invalid session input")
	case errors.Is(err, domain.ErrWrongPassword):
		return status.Error(codes.PermissionDenied, "incorrect current password")
	case errors.Is(err, model.ErrSessionDenied), errors.Is(err, domain.ErrUnauthenticated):
		return status.Error(codes.Unauthenticated, "unauthenticated")
	default:
		// Only the application signals Aborted. A transport Unavailable may follow a commit.
		logx.WithContext(ctx).Errorw("session operation aborted", logx.Field("method", method))
		return status.Error(codes.Aborted, "session operation did not commit")
	}
}
