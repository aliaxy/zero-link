// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package admin

import (
	"net/http"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"
	"github.com/aliaxy/zero-link/services/link-api/internal/logic/admin"
	"github.com/aliaxy/zero-link/services/link-api/internal/svc"
	"github.com/aliaxy/zero-link/services/link-api/internal/types"

	"github.com/zeromicro/go-zero/rest/httpx"
)

// LoginHandler handles POST /admin/login.
func LoginHandler(svcCtx *svc.ServiceContext) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req types.LoginRequest
		if err := httpx.Parse(r, &req); err != nil {
			apierror.BadRequest.Write(w)
			return
		}

		l := admin.NewLoginLogic(r.Context(), svcCtx)
		grant, err := l.Login(&req)
		writeSession(w, r, svcCtx.Config.Auth, grant, err)
	}
}
