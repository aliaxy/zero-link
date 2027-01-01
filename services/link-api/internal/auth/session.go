package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"

	"github.com/aliaxy/zero-link/services/link-rpc/client/adminservice"
)

const refreshTokenBytes = 32

// RefreshDigest is the only representation sent to the session RPCs.
func RefreshDigest(raw string) []byte {
	digest := sha256.Sum256([]byte(raw))
	return digest[:]
}

func issueCredential(
	issue func([]byte) (*adminservice.AdminSession, error),
) (*adminservice.AdminSession, string, error) {
	secret := make([]byte, refreshTokenBytes)
	rand.Read(secret)
	raw := base64.RawURLEncoding.EncodeToString(secret)
	session, err := issue(RefreshDigest(raw))
	if err != nil {
		return nil, "", err
	}
	if session == nil || len(session.SessionId) != sessionIDBytes || session.Admin.GetId() <= 0 {
		return nil, "", errors.New("invalid session response")
	}
	return session, raw, nil
}

// CreateSession releases the opaque credential only after the RPC confirms commit.
func CreateSession(ctx context.Context, client adminservice.AdminService, username, password string) (
	*adminservice.AdminSession, string, error,
) {
	return issueCredential(func(digest []byte) (*adminservice.AdminSession, error) {
		resp, err := client.CreateAdminSession(ctx, &adminservice.CreateAdminSessionRequest{
			Username: username, Password: password, RefreshDigest: digest,
		})
		return resp.GetSession(), err
	})
}

// RotateSession never retries a request that may have consumed the previous credential.
func RotateSession(ctx context.Context, client adminservice.AdminService, previous string) (
	*adminservice.AdminSession, string, error,
) {
	return issueCredential(func(digest []byte) (*adminservice.AdminSession, error) {
		resp, err := client.RotateAdminSession(ctx, &adminservice.RotateAdminSessionRequest{
			RefreshDigest: RefreshDigest(previous), ReplacementDigest: digest,
		})
		return resp.GetSession(), err
	})
}
