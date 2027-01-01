// Code scaffolded by goctl. Safe to edit.
// goctl 1.10.2

package middleware

import (
	"net/http"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"
)

func singleHeader(r *http.Request, name, value string) bool {
	values := r.Header.Values(name)
	return len(values) == 1 && values[0] == value
}

// SessionOriginMiddleware protects cookie operations before rate limiting or mutation.
type SessionOriginMiddleware struct{ origin string }

// NewSessionOriginMiddleware requires the configured external origin.
func NewSessionOriginMiddleware(origin string) *SessionOriginMiddleware {
	return &SessionOriginMiddleware{origin: origin}
}

// Handle checks both CSRF signals on every cookie operation.
func (m *SessionOriginMiddleware) Handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		if m.origin == "" || !singleHeader(r, "Origin", m.origin) || !singleHeader(r, "X-Zero-Link-CSRF", "1") {
			apierror.OriginRejected.Write(w)
			return
		}
		if r.URL.RawQuery != "" {
			apierror.BadRequest.Write(w)
			return
		}
		next(w, r)
	}
}
