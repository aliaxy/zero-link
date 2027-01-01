// Code scaffolded by goctl. Safe to edit.
// goctl 1.9.2

// Package svc wires link-api service dependencies.
package svc

import (
	"github.com/aliaxy/zero-link/services/link-api/internal/auth"
	"github.com/aliaxy/zero-link/services/link-api/internal/config"
	"github.com/aliaxy/zero-link/services/link-api/internal/middleware"
	"github.com/aliaxy/zero-link/services/link-rpc/client/adminservice"
	"github.com/aliaxy/zero-link/services/link-rpc/client/analyticsservice"
	"github.com/aliaxy/zero-link/services/link-rpc/client/healthservice"
	"github.com/aliaxy/zero-link/services/link-rpc/client/linkservice"
	linkv1 "github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"

	"github.com/zeromicro/go-zero/core/proc"
	"github.com/zeromicro/go-zero/core/stores/redis"
	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/zrpc"
)

// ServiceContext holds dependencies shared by link-api handlers.
type ServiceContext struct {
	Config                   config.Config
	AuthMiddleware           rest.Middleware
	AnalyticsMiddleware      rest.Middleware
	IPRateLimitMiddleware    rest.Middleware
	LoginRateLimitMiddleware rest.Middleware
	TokenManager             *auth.TokenManager
	SessionOriginMiddleware  rest.Middleware
	Redis                    *redis.Redis
	HealthRPC                healthservice.HealthService
	AdminRPC                 adminservice.AdminService
	LinkRPC                  linkservice.LinkService
	AnalyticsRPC             analyticsservice.AnalyticsService
}

// NewServiceContext creates a link-api service context.
func NewServiceContext(c config.Config) *ServiceContext {
	tokenManager := auth.NewTokenManager(auth.Config{
		Secret:          c.Auth.Secret,
		TokenTTLSeconds: c.Auth.TokenTTLSeconds,
	})

	// Failed and slow calls must never log passwords or credential digests.
	for _, method := range linkv1.AdminService_ServiceDesc.Methods {
		zrpc.DontLogClientContentForMethod("/" + linkv1.AdminService_ServiceDesc.ServiceName + "/" + method.MethodName)
	}
	rpcClient := zrpc.MustNewClient(c.LinkRPC)
	adminRPC := adminservice.NewAdminService(rpcClient)
	analyticsRPC := analyticsservice.NewAnalyticsService(rpcClient)
	redisClient := redis.MustNewRedis(c.Redis)

	am := middleware.NewAnalyticsMiddleware(analyticsRPC, c.RateLimit.TrustedProxies)
	proc.AddShutdownListener(am.Stop)

	return &ServiceContext{
		Config:                  c,
		TokenManager:            tokenManager,
		SessionOriginMiddleware: middleware.NewSessionOriginMiddleware(c.Auth.PublicOrigin).Handle,
		Redis:                   redisClient,
		AuthMiddleware:          middleware.NewAuthMiddleware(tokenManager, adminRPC).Handle,
		AnalyticsMiddleware:     am.Handle,
		IPRateLimitMiddleware: middleware.NewIPRateLimitMiddleware(
			redisClient, 1, c.RateLimit.RedirectPerIPPerSecond, "rl:redirect:ip:", c.RateLimit.TrustedProxies,
		).Handle,
		LoginRateLimitMiddleware: middleware.NewLoginRateLimitMiddleware(
			redisClient, c.RateLimit.LoginPerIPPerMinute, c.RateLimit.TrustedProxies,
		).Handle,
		HealthRPC:    healthservice.NewHealthService(rpcClient),
		AdminRPC:     adminRPC,
		LinkRPC:      linkservice.NewLinkService(rpcClient),
		AnalyticsRPC: analyticsRPC,
	}
}
