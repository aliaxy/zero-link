// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package admin

import (
	"net/http"

	"github.com/aliaxy/zero-link/services/link-api/internal/logic/admin"
	"github.com/aliaxy/zero-link/services/link-api/internal/svc"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// LogoutHandler handles POST /admin/logout.
func LogoutHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		previous, ok := readRefreshCookie(w, r, false)
		if !ok {
			return
		}
		l := admin.NewLogoutLogic(r.Context(), svcCtx)
		resp, err := l.Logout(previous)
		if err != nil {
			httpx.ErrorCtx(r.Context(), w, err)
		} else {
			clearRefreshCookie(w, svcCtx.Config.Auth)
			httpx.OkJsonCtx(r.Context(), w, resp)
		}
	}
}
