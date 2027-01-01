package admin

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/aliaxy/zero-link/services/link-api/internal/config"
)

func TestProductionCookieScope(t *testing.T) {
	for _, raw := range []string{"placeholder", ""} {
		w := httptest.NewRecorder()
		setRefreshCookie(w, config.AuthConfig{CookiePath: "/api/admin"}, raw, time.Now().Add(time.Hour))
		c, err := http.ParseSetCookie(w.Header().Get("Set-Cookie"))
		if err != nil || c.Name != refreshCookie || c.Domain != "" || c.Path != "/api/admin" || !c.Secure ||
			!c.HttpOnly || c.SameSite != http.SameSiteStrictMode || (raw == "") != (c.MaxAge < 0) {
			t.Fatal("incorrect production cookie attributes")
		}
	}
}
