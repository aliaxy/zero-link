package apierror

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/zeromicro/go-zero/rest/handler"
	"github.com/zeromicro/go-zero/rest/httpx"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSessionFailureMapping(t *testing.T) {
	for code, want := range map[codes.Code]*Failure{
		codes.InvalidArgument: InvalidArgument, codes.PermissionDenied: WrongPassword, codes.Unauthenticated: InvalidSession,
		codes.Aborted: Unavailable, codes.Unavailable: OutcomeUnknown, codes.Unknown: OutcomeUnknown,
		codes.DeadlineExceeded: OutcomeUnknown,
	} {
		err := MutationFailure(status.Error(code, "private-marker"), InvalidSession)
		httpCode, body := ErrorHandler(t.Context(), err)
		if httpCode != want.status || body != want.body {
			t.Errorf("wrong failure mapping for %v", code)
		}
	}
}

func TestHTTPTimeoutPreservesUncertainOutcome(t *testing.T) {
	httpx.SetErrorHandlerCtx(ErrorHandler)
	t.Cleanup(func() { httpx.SetErrorHandlerCtx(nil) })
	complete := make(chan struct{})
	defer close(complete)
	slow := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-complete })
	w := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/admin/refresh", nil)
	handler.TimeoutHandler(time.Millisecond)(slow).ServeHTTP(w, req)
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "OUTCOME_UNKNOWN") {
		t.Fatal("framework timeout must not allow a retry")
	}
	code, body := ErrorHandler(t.Context(), context.Canceled)
	if code != 503 || body != OutcomeUnknown.body {
		t.Fatal("client cancellation incorrectly reported")
	}
}
