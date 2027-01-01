package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/aliaxy/zero-link/services/link-api/internal/svc"
	"github.com/aliaxy/zero-link/services/link-rpc/client/linkservice"

	"github.com/zeromicro/go-zero/rest"
	"github.com/zeromicro/go-zero/rest/pathvar"
	"google.golang.org/grpc"
)

type publicResolver struct{ linkservice.LinkService }

func (publicResolver) ResolveShortLink(context.Context, *linkservice.ResolveShortLinkRequest,
	...grpc.CallOption,
) (*linkservice.ResolveShortLinkResponse, error) {
	return &linkservice.ResolveShortLinkResponse{OriginUrl: "https://example.org"}, nil
}

func TestPublicRedirectSkipsSessionLookup(t *testing.T) {
	server, err := rest.NewServer(rest.RestConf{})
	if err != nil {
		t.Fatal(err)
	}
	pass := func(next http.HandlerFunc) http.HandlerFunc { return next }
	reject := func(http.HandlerFunc) http.HandlerFunc {
		return func(http.ResponseWriter, *http.Request) { t.Fatal("public redirect entered the management chain") }
	}
	RegisterHandlers(server, &svc.ServiceContext{
		AuthMiddleware: reject, SessionOriginMiddleware: reject, LoginRateLimitMiddleware: reject,
		IPRateLimitMiddleware: pass, AnalyticsMiddleware: pass, LinkRPC: publicResolver{},
	})
	for _, route := range server.Routes() {
		if route.Path != "/:code" || route.Method != http.MethodGet {
			continue
		}
		req := httptest.NewRequest(http.MethodGet, "/public", nil)
		w := httptest.NewRecorder()
		route.Handler(w, pathvar.WithVars(req, map[string]string{"code": "public"}))
		if w.Code != http.StatusFound {
			t.Fatal("expected redirect without AdminRPC")
		}
		return
	}
	t.Fatal("public redirect missing")
}
