package cleanup

import (
	"context"
	"time"

	"github.com/zeromicro/go-zero/core/logx"
)

// RunSessions runs one bounded pass on startup and once a minute until shutdown.
func RunSessions(ctx context.Context, pass func(context.Context) error) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for ctx.Err() == nil {
		if err := pass(ctx); err != nil && ctx.Err() == nil {
			logx.WithContext(ctx).Errorw("cleanup failed", logx.Field("job", "admin_sessions"))
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
