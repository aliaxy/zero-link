// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

package middleware

import (
	"net/http"

	"github.com/aliaxy/zero-link/services/link-api/internal/apierror"

	"github.com/zeromicro/go-zero/core/limit"
	"github.com/zeromicro/go-zero/core/logx"
	"github.com/zeromicro/go-zero/core/stores/redis"
)

// LoginRateLimitMiddleware limits login attempts per client IP to prevent brute force attacks.
// It shares a one-minute window across login and refresh.
type LoginRateLimitMiddleware struct {
	inner *IPRateLimitMiddleware
}

// NewLoginRateLimitMiddleware creates a login rate limiter capped at quota attempts per minute per IP.
func NewLoginRateLimitMiddleware(store *redis.Redis, quota int, trustedProxies []string) *LoginRateLimitMiddleware {
	return &LoginRateLimitMiddleware{
		inner: NewIPRateLimitMiddleware(store, 60, quota, "rl:login:ip:", trustedProxies),
	}
}

// Handle rejects excessive login attempts with 429 Too Many Requests.
func (m *LoginRateLimitMiddleware) Handle(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		code, err := m.inner.take(r)
		switch {
		case err != nil:
			logx.WithContext(r.Context()).Errorw("admin rate limiter unavailable", logx.Field("dependency", "redis"))
			apierror.Unavailable.Write(w)
		case code == limit.OverQuota:
			apierror.RateLimited.Write(w)
		default:
			next(w, r)
		}
	}
}
