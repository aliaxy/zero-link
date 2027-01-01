// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

// Package config defines link-api runtime configuration.
package config

import (
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
)

// AuthConfig contains management JWT settings.
type AuthConfig struct {
	Secret                string `json:"Secret" validate:"required,min=32"`
	TokenTTLSeconds       int64  `json:"TokenTTLSeconds" validate:"gt=0,lte=9223372036"`
	PublicOrigin          string `json:"PublicOrigin" validate:"required"`
	CookiePath            string `json:"CookiePath" validate:"oneof=/admin /api/admin"`
	AllowInsecureLoopback bool   `json:"AllowInsecureLoopback"`
}

// RateLimitConfig holds per-route rate limit quotas.
type RateLimitConfig struct {
	RedirectPerIPPerSecond int      `json:"RedirectPerIPPerSecond" validate:"gt=0"`
	LoginPerIPPerMinute    int      `json:"LoginPerIPPerMinute" validate:"gt=0"`
	TrustedProxies         []string `json:"TrustedProxies"`
}

// Config contains the HTTP server and upstream RPC client settings.
type Config struct {
	rest.RestConf
	Auth AuthConfig

	LinkRPC   zrpc.RpcClientConf
	Redis     redis.RedisConf
	RateLimit RateLimitConfig
}
