package admin

import (
	"net/http"
	"time"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"
	"github.com/aliaxy/zero-link/services/link-api/internal/config"
	"github.com/aliaxy/zero-link/services/link-api/internal/logic/admin"

	"github.com/zeromicro/go-zero/rest/httpx"
)

const refreshCookie = "zero_link_refresh"

func readRefreshCookie(w http.ResponseWriter, r *http.Request, required bool) (string, bool) {
	cookies := r.CookiesNamed(refreshCookie)
	if r.ContentLength != 0 || len(cookies) > 1 {
		apierror.BadRequest.Write(w)
		return "", false
	}
	if len(cookies) == 0 || cookies[0].Value == "" {
		if required {
			apierror.InvalidSession.Write(w)
		}
		return "", !required
	}
	return cookies[0].Value, true
}

func setRefreshCookie(w http.ResponseWriter, c config.AuthConfig, raw string, expiry time.Time) {
	cookie := http.Cookie{
		Name: refreshCookie, Value: raw, Path: c.CookiePath, HttpOnly: true,
		Secure: !c.AllowInsecureLoopback, SameSite: http.SameSiteStrictMode, Expires: expiry.UTC(),
	}
	if raw == "" {
		cookie.MaxAge = -1
	}
	http.SetCookie(w, &cookie)
}

func clearRefreshCookie(w http.ResponseWriter, c config.AuthConfig) {
	setRefreshCookie(w, c, "", time.Unix(1, 0))
}

func writeSession(w http.ResponseWriter, r *http.Request, c config.AuthConfig,
	grant *admin.SessionGrant, err error,
) {
	if err != nil {
		httpx.ErrorCtx(r.Context(), w, err)
		return
	}
	// Foreground activity can advance the idle deadline without rotating the cookie.
	setRefreshCookie(w, c, grant.CookieValue, grant.CookieExpires)
	httpx.OkJsonCtx(r.Context(), w, grant.Response)
}
