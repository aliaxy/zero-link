package adminservicelogic

import (
	"errors"
	"strings"
	"testing"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/model"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

func TestSessionFailureMapping(t *testing.T) {
	for _, tc := range []struct {
		err  error
		want codes.Code
	}{
		{model.ErrCommitUnknown, codes.Unknown},
		{model.ErrSessionDenied, codes.Unauthenticated},
		{errors.New("driver detail"), codes.Aborted},
	} {
		err := sessionError(t.Context(), tc.err)
		if status.Code(err) != tc.want || strings.Contains(err.Error(), "driver detail") {
			t.Fatalf("expected sanitized %s", tc.want)
		}
	}
}
