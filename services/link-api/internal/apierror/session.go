package apierror

import (
	"net/http"

	"github.com/zeromicro/go-zero/rest/httpx"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Failure carries only safe, stable client-facing details.
type Failure struct {
	status int
	body   ErrorEnvelope
}

func (f *Failure) Error() string { return f.body.Code }

// Write reports an early middleware failure before a handler runs.
func (f *Failure) Write(w http.ResponseWriter) { httpx.WriteJson(w, f.status, f.body) }

// Session errors keep recovery decisions independent of text and transport details.
var (
	InvalidArgument    = &Failure{400, ErrorEnvelope{"INVALID_ARGUMENT", "invalid session input"}}
	BadRequest         = &Failure{400, ErrorEnvelope{"BAD_REQUEST", "invalid request parameters"}}
	InvalidAccess      = &Failure{401, ErrorEnvelope{"UNAUTHENTICATED", "missing or invalid bearer token"}}
	AccessExpired      = &Failure{401, ErrorEnvelope{"ACCESS_EXPIRED", "access token expired"}}
	InvalidSession     = &Failure{401, ErrorEnvelope{"SESSION_INVALID", "session unavailable or expired"}}
	InvalidCredentials = &Failure{401, ErrorEnvelope{"INVALID_CREDENTIALS", "invalid username or password"}}
	WrongPassword      = &Failure{403, ErrorEnvelope{"CURRENT_PASSWORD_INVALID", "incorrect current password"}}
	OriginRejected     = &Failure{403, ErrorEnvelope{"ORIGIN_REJECTED", "invalid origin or request header"}}
	RateLimited        = &Failure{429, ErrorEnvelope{"RATE_LIMITED", "too many requests"}}
	Unavailable        = &Failure{503, ErrorEnvelope{"SERVICE_UNAVAILABLE", "service temporarily unavailable"}}
	OutcomeUnknown     = &Failure{503, ErrorEnvelope{"OUTCOME_UNKNOWN", "could not confirm request outcome"}}
)

// MutationFailure treats transport errors as ambiguous even when the connection failed.
func MutationFailure(err error, denied *Failure) *Failure {
	switch status.Code(err) {
	case codes.InvalidArgument:
		return InvalidArgument
	case codes.Unauthenticated:
		return denied
	case codes.PermissionDenied:
		return WrongPassword
	case codes.Aborted:
		return Unavailable
	default:
		return OutcomeUnknown
	}
}
