package auth

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"testing"

	"github.com/aliaxy/zero-link/services/link-rpc/client/adminservice"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

type sessionClient struct {
	adminservice.AdminService
	login    *adminservice.CreateAdminSessionRequest
	rotation *adminservice.RotateAdminSessionRequest
	calls    int
	err      error
}

func successfulSession() *adminservice.AdminSession {
	return &adminservice.AdminSession{
		SessionId: make([]byte, 16), Admin: &adminservice.AdminProfile{Id: 1},
	}
}

func (c *sessionClient) CreateAdminSession(_ context.Context, in *adminservice.CreateAdminSessionRequest,
	_ ...grpc.CallOption,
) (*adminservice.CreateAdminSessionResponse, error) {
	c.login = in
	return &adminservice.CreateAdminSessionResponse{Session: successfulSession()}, c.err
}

func (c *sessionClient) RotateAdminSession(_ context.Context, in *adminservice.RotateAdminSessionRequest,
	_ ...grpc.CallOption,
) (*adminservice.RotateAdminSessionResponse, error) {
	c.calls++
	c.rotation = in
	return &adminservice.RotateAdminSessionResponse{Session: successfulSession()}, c.err
}

func TestSessionCredentialBoundary(t *testing.T) {
	client := new(sessionClient)
	_, raw, err := CreateSession(t.Context(), client, "owner", "password")
	if err != nil {
		t.Fatal(err)
	}
	_, next, err := RotateSession(t.Context(), client, raw)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{raw, next} {
		decoded, err := base64.RawURLEncoding.DecodeString(v)
		if err != nil || len(decoded) != 32 {
			t.Fatal("expected 32 random bytes")
		}
	}
	first, second := sha256.Sum256([]byte(raw)), sha256.Sum256([]byte(next))
	if raw == next || !bytes.Equal(first[:], client.login.RefreshDigest) ||
		!bytes.Equal(first[:], client.rotation.RefreshDigest) ||
		!bytes.Equal(second[:], client.rotation.ReplacementDigest) {
		t.Fatal("expected distinct credentials and only their digests on the RPC boundary")
	}
}

func TestSessionFailureDiscardsCredential(t *testing.T) {
	for _, code := range []codes.Code{codes.Unknown, codes.Unavailable, codes.DeadlineExceeded, codes.Aborted} {
		t.Run(code.String(), func(t *testing.T) {
			client := &sessionClient{err: status.Error(code, "session write failed")}
			session, raw, err := CreateSession(t.Context(), client, "owner", "password")
			if status.Code(err) != code || session != nil || raw != "" {
				t.Fatal("login lost the outcome or exposed a credential")
			}
			session, raw, err = RotateSession(t.Context(), client, "previous")
			if status.Code(err) != code || session != nil || raw != "" || client.calls != 1 {
				t.Fatal("rotation retried, lost the outcome or released an unconfirmed credential")
			}
		})
	}
}
