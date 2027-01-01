// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package admin

import (
	"net/http"

	"github.com/aliaxy/zero-link/services/link-api/internal/logic/admin"
	"github.com/aliaxy/zero-link/services/link-api/internal/svc"
)

// RefreshTokenHandler handles POST /admin/refresh.
func RefreshTokenHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		previous, ok := readRefreshCookie(w, r, true)
		if !ok {
			return
		}
		l := admin.NewRefreshTokenLogic(r.Context(), svcCtx)
		grant, err := l.RefreshToken(previous)
		writeSession(w, r, svcCtx.Config.Auth, grant, err)
	}
}
