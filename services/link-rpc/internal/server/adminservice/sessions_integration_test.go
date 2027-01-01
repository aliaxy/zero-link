//go:build integration

package server_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"net"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aliaxy/zero-link/services/link-rpc/internal/domain"
	"github.com/aliaxy/zero-link/services/link-rpc/internal/model"
	"github.com/aliaxy/zero-link/services/link-rpc/internal/server/adminservice"
	"github.com/aliaxy/zero-link/services/link-rpc/internal/svc"
	pb "github.com/aliaxy/zero-link/services/link-rpc/pb/link/v1"
	"github.com/aliaxy/zero-link/tests/sessiondb"
	"golang.org/x/crypto/bcrypt"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"
)

// Exercise generated RPC dispatch, two independent pools and a controllable UTC clock.
func newClient(t *testing.T, store *model.SessionStore, opts ...grpc.ServerOption) pb.AdminServiceClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	rpc := grpc.NewServer(opts...)
	pb.RegisterAdminServiceServer(rpc, server.NewAdminServiceServer(&svc.ServiceContext{
		AdminUserModel: store, Sessions: store,
	}))
	t.Cleanup(rpc.Stop)
	go func() {
		if err := rpc.Serve(listener); err != nil && !errors.Is(err, grpc.ErrServerStopped) {
			t.Error(err)
		}
	}()
	conn, err := grpc.NewClient("passthrough:///admin", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithDisableRetry(), grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := conn.Close(); err != nil {
			t.Error(err)
		}
	})
	return pb.NewAdminServiceClient(conn)
}

// afterCommit intercepts a successful RPC before gRPC sends its response.
func afterCommit(action func(context.Context) error) grpc.ServerOption {
	return grpc.UnaryInterceptor(func(ctx context.Context, req any, _ *grpc.UnaryServerInfo,
		handler grpc.UnaryHandler,
	) (any, error) {
		response, err := handler(ctx, req)
		if err != nil {
			return nil, err
		}
		if err := action(ctx); err != nil {
			return nil, err
		}
		return response, nil
	})
}

func digest(label string) []byte {
	d := sha256.Sum256([]byte(label))
	return d[:]
}

func login(t *testing.T, client pb.AdminServiceClient, label string) []byte {
	t.Helper()
	resp, err := client.CreateAdminSession(t.Context(), &pb.CreateAdminSessionRequest{
		Username: "admin", Password: "initial", RefreshDigest: digest(label),
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.GetSession().GetSessionId()) != 16 || resp.Session.Admin.GetId() != 1 {
		t.Fatal("invalid login")
	}
	return resp.Session.SessionId
}

func rotation(ctx context.Context, c pb.AdminServiceClient, from, to string) error {
	_, err := c.RotateAdminSession(ctx, &pb.RotateAdminSessionRequest{
		RefreshDigest: digest(from), ReplacementDigest: digest(to),
	})
	return err
}

func validate(ctx context.Context, c pb.AdminServiceClient, id []byte, active bool) error {
	_, err := c.ValidateAdminSession(ctx, &pb.ValidateAdminSessionRequest{AdminId: 1, SessionId: id, Foreground: active})
	return err
}

func requireCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if got := status.Code(err); got != want {
		t.Fatalf("expected %s, got %s", want, got)
	}
}

func compete(left, right func() error) (error, error) {
	var ready, done sync.WaitGroup
	ready.Add(2)
	start := make(chan struct{})
	var a, b error
	race := func(fn func() error, slot *error) {
		ready.Done()
		<-start
		*slot = fn()
	}
	done.Go(func() { race(left, &a) })
	done.Go(func() { race(right, &b) })
	ready.Wait()
	close(start)
	done.Wait()
	return a, b
}

func TestSessionTransactions(t *testing.T) {
	db, second := sessiondb.Open(t, "../../../../../migrations")
	var micros atomic.Int64
	clock := func() time.Time { return time.UnixMicro(micros.Load()).UTC() }
	const idle, lifetime = 30 * time.Minute, 8 * time.Hour
	ownerLocation := time.FixedZone("owner", 8*60*60)
	store := model.NewSessionStore(db, ownerLocation, clock, idle, lifetime)
	primary := newClient(t, store)
	peer := newClient(t, model.NewSessionStore(second, ownerLocation, clock, idle, lifetime))
	hash, err := bcrypt.GenerateFromPassword([]byte("initial"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(t *testing.T, query string, args ...any) {
		t.Helper()
		if _, err := db.ExecContext(t.Context(), query, args...); err != nil {
			t.Fatal(err)
		}
	}
	run := func(name string, fn func(*testing.T)) {
		exec(t, "DELETE FROM admin_refresh_token")
		exec(t, "DELETE FROM admin_session")
		exec(t, "UPDATE admin_user SET password_hash=?, status=1 WHERE id=1", hash)
		micros.Store(time.Date(2030, 1, 1, 0, 0, 0, 123456000, time.UTC).UnixMicro())
		t.Run(name, fn)
	}
	run("owner-wall-clock-and-utc-deadlines", func(t *testing.T) {
		exec(t, "UPDATE admin_user SET created_at='2026-01-01 08:00:00' WHERE id=1")
		id := login(t, primary, "zone")
		resp, err := peer.ValidateAdminSession(t.Context(), &pb.ValidateAdminSessionRequest{AdminId: 1, SessionId: id})
		requireCode(t, err, codes.OK)
		if resp.GetSession().GetAdmin().GetCreatedAt() != "2026-01-01T08:00:00+08:00" {
			t.Fatal("owner creation time lost the configured DSN location")
		}
		var created time.Time
		const query = "SELECT created_at FROM admin_session WHERE session_id=?"
		if err := db.QueryRowContext(t.Context(), query, id).Scan(&created); err != nil {
			t.Fatal(err)
		}
		if !created.Equal(clock()) {
			t.Fatal("owner time zone shifted the session deadline clock")
		}
	})
	run("one-issue-then-replay-revocation", func(t *testing.T) {
		id := login(t, primary, "device")
		other := login(t, peer, "other")
		a, b := compete(func() error { return rotation(t.Context(), primary, "device", "left") },
			func() error { return rotation(t.Context(), peer, "device", "right") })
		if a != nil {
			a, b = b, a
		}
		requireCode(t, a, codes.OK)
		requireCode(t, b, codes.Unauthenticated)
		requireCode(t, validate(t.Context(), primary, id, false), codes.Unauthenticated)
		for _, token := range []string{"left", "right"} {
			requireCode(t, rotation(t.Context(), peer, token, "descendant"), codes.Unauthenticated)
		}
		requireCode(t, validate(t.Context(), peer, other, false), codes.OK)
	})
	run("unknown-and-historical-digests", func(t *testing.T) {
		id := login(t, primary, "one")
		requireCode(t, rotation(t.Context(), peer, "unknown", "new"), codes.Unauthenticated)
		requireCode(t, rotation(t.Context(), primary, "one", "two"), codes.OK)
		requireCode(t, rotation(t.Context(), peer, "two", "three"), codes.OK)
		if err := store.Cleanup(t.Context()); err != nil {
			t.Fatal(err)
		}
		requireCode(t, rotation(t.Context(), primary, "one", "four"), codes.Unauthenticated)
		requireCode(t, validate(t.Context(), peer, id, true), codes.Unauthenticated)
	})
	run("invalid-replacement-does-not-mask-replay", func(t *testing.T) {
		id := login(t, primary, "before")
		invalid := &pb.RotateAdminSessionRequest{RefreshDigest: digest("before")}
		_, err := peer.RotateAdminSession(t.Context(), invalid)
		requireCode(t, err, codes.Unauthenticated)
		requireCode(t, rotation(t.Context(), primary, "before", "after"), codes.OK)
		_, err = peer.RotateAdminSession(t.Context(), invalid)
		requireCode(t, err, codes.Unauthenticated)
		requireCode(t, validate(t.Context(), primary, id, false), codes.Unauthenticated)
		_, err = peer.ChangeSessionPassword(t.Context(), &pb.ChangeSessionPasswordRequest{
			AdminId: 1, SessionId: id, OldPassword: "wrong", NewPassword: "changed",
		})
		requireCode(t, err, codes.Unauthenticated)
	})
	run("logout-races-rotation", func(t *testing.T) {
		id := login(t, primary, "login")
		logout := func() error {
			_, err := peer.RevokeAdminSession(t.Context(), &pb.RevokeAdminSessionRequest{RefreshDigest: digest("login")})
			return err
		}
		rotate, revoke := compete(func() error { return rotation(t.Context(), primary, "login", "next") }, logout)
		if rotate != nil {
			requireCode(t, rotate, codes.Unauthenticated)
		}
		requireCode(t, revoke, codes.OK)
		requireCode(t, validate(t.Context(), peer, id, false), codes.Unauthenticated)
		requireCode(t, rotation(t.Context(), primary, "next", "last"), codes.Unauthenticated)
		requireCode(t, logout(), codes.OK)
	})
	run("password-races-rotation-and-stale-login", func(t *testing.T) {
		id := login(t, primary, "login")
		other := login(t, peer, "second")
		verified, err := domain.AuthenticateAdmin(t.Context(), store, "admin", "initial")
		if err != nil {
			t.Fatal(err)
		}
		rotate, change := compete(func() error { return rotation(t.Context(), primary, "login", "next") }, func() error {
			_, err := peer.ChangeSessionPassword(t.Context(), &pb.ChangeSessionPasswordRequest{
				AdminId: 1, SessionId: other, OldPassword: "initial", NewPassword: "changed",
			})
			return err
		})
		if rotate != nil {
			requireCode(t, rotate, codes.Unauthenticated)
		}
		requireCode(t, change, codes.OK)
		for _, sid := range [][]byte{id, other} {
			requireCode(t, validate(t.Context(), primary, sid, false), codes.Unauthenticated)
		}
		requireCode(t, rotation(t.Context(), peer, "next", "again"), codes.Unauthenticated)
		session, err := store.Create(t.Context(), verified, digest("stale"))
		if session != nil || !errors.Is(err, model.ErrSessionDenied) {
			t.Fatal("stale password snapshot created a session")
		}
		_, err = primary.AuthenticateAdmin(t.Context(), &pb.AuthenticateAdminRequest{Username: "admin", Password: "initial"})
		requireCode(t, err, codes.Unauthenticated)
		_, err = primary.CreateAdminSession(t.Context(), &pb.CreateAdminSessionRequest{
			Username: "admin", Password: "changed", RefreshDigest: digest("fresh"),
		})
		requireCode(t, err, codes.OK)
	})
	// Hold the first response after commit while the other server performs the
	// competing operation. Both commit orders are deterministic, independent of bcrypt timing.
	for _, reason := range []string{"logout", "password"} {
		for _, rotateFirst := range []bool{true, false} {
			order := "revoke-first"
			if rotateFirst {
				order = "rotate-first"
			}
			run(reason+"-"+order+"-late-response", func(t *testing.T) {
				id := login(t, primary, "before")
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				committed, release := make(chan struct{}), make(chan struct{})
				delayed := newClient(t, store, afterCommit(func(ctx context.Context) error {
					close(committed)
					select {
					case <-release:
						return nil
					case <-ctx.Done():
						return ctx.Err()
					}
				}))
				rotate := func(c pb.AdminServiceClient) error { return rotation(ctx, c, "before", "after") }
				revoke := func(c pb.AdminServiceClient) error {
					if reason == "logout" {
						_, err := c.RevokeAdminSession(ctx, &pb.RevokeAdminSessionRequest{RefreshDigest: digest("before")})
						return err
					}
					_, err := c.ChangeSessionPassword(ctx, &pb.ChangeSessionPasswordRequest{
						AdminId: 1, SessionId: id, OldPassword: "initial", NewPassword: "changed",
					})
					return err
				}
				first, second, want := rotate, revoke, codes.OK
				if !rotateFirst {
					first, second, want = revoke, rotate, codes.Unauthenticated
				}
				done := make(chan error, 1)
				go func() { done <- first(delayed) }()
				select {
				case <-committed:
				case err := <-done:
					t.Fatalf("first operation did not reach the response barrier: %v", err)
				case <-ctx.Done():
					t.Fatal("timed out waiting for commit")
				}
				requireCode(t, second(peer), want)
				close(release)
				requireCode(t, <-done, codes.OK)
				requireCode(t, validate(ctx, peer, id, false), codes.Unauthenticated)
				requireCode(t, rotation(ctx, peer, "after", "later"), codes.Unauthenticated)
			})
		}
	}
	run("authorized-before-logout", func(t *testing.T) {
		id := login(t, primary, "before")
		// The first authorization succeeded. Complete logout on the second
		// connection before allowing the first operation to use its result.
		delayed := newClient(t, store, afterCommit(func(ctx context.Context) error {
			_, err := peer.RevokeAdminSession(ctx, &pb.RevokeAdminSessionRequest{RefreshDigest: digest("before")})
			return err
		}))
		ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
		defer cancel()
		requireCode(t, validate(ctx, delayed, id, false), codes.OK)
		requireCode(t, validate(ctx, primary, id, false), codes.Unauthenticated)
	})
	run("lost-rotation-response", func(t *testing.T) {
		id := login(t, primary, "before")
		var commits atomic.Int32
		lost := newClient(t, store, afterCommit(func(context.Context) error {
			commits.Add(1)
			return status.Error(codes.Unavailable, "simulated lost response")
		}))
		requireCode(t, rotation(t.Context(), lost, "before", "after"), codes.Unavailable)
		if commits.Load() != 1 {
			t.Fatal("expected one committed rotation")
		}
		requireCode(t, validate(t.Context(), peer, id, false), codes.OK)
		requireCode(t, rotation(t.Context(), peer, "after", "last"), codes.OK)
	})
	run("legacy-password-revokes-sessions", func(t *testing.T) {
		id := login(t, primary, "legacy")
		for _, sid := range [][]byte{nil, id[:15], make([]byte, 16)} {
			_, err := peer.ChangeSessionPassword(t.Context(), &pb.ChangeSessionPasswordRequest{
				AdminId: 1, SessionId: sid, OldPassword: "initial", NewPassword: "changed",
			})
			requireCode(t, err, codes.Unauthenticated)
		}
		_, err := peer.ChangeSessionPassword(t.Context(), &pb.ChangeSessionPasswordRequest{
			AdminId: 1, SessionId: id, OldPassword: "wrong", NewPassword: "changed",
		})
		requireCode(t, err, codes.PermissionDenied)
		requireCode(t, validate(t.Context(), primary, id, false), codes.OK)
		_, err = primary.ChangePassword(t.Context(), &pb.ChangePasswordRequest{
			AdminId: 1, OldPassword: "initial", NewPassword: "changed",
		})
		requireCode(t, err, codes.OK)
		requireCode(t, validate(t.Context(), peer, id, false), codes.Unauthenticated)
	})
	run("failed-writes-rollback", func(t *testing.T) {
		id := login(t, primary, "login")
		other := login(t, peer, "other")
		requireCode(t, rotation(t.Context(), primary, "login", "other"), codes.Aborted)
		requireCode(t, rotation(t.Context(), peer, "login", "rotated"), codes.OK)
		exec(t, "ALTER TABLE admin_session ADD CONSTRAINT fail_revoke CHECK (revoked_at IS NULL)")
		_, err := primary.ChangeSessionPassword(t.Context(), &pb.ChangeSessionPasswordRequest{
			AdminId: 1, SessionId: id, OldPassword: "initial", NewPassword: "changed",
		})
		exec(t, "ALTER TABLE admin_session DROP CHECK fail_revoke")
		requireCode(t, err, codes.Aborted)
		login(t, peer, "still-original")
		requireCode(t, validate(t.Context(), peer, id, false), codes.OK)
		requireCode(t, validate(t.Context(), peer, other, false), codes.OK)
	})
	run("disabled-or-missing-current", func(t *testing.T) {
		id := login(t, primary, "login")
		exec(t, "UPDATE admin_user SET status=2 WHERE id=1")
		requireCode(t, validate(t.Context(), peer, id, true), codes.Unauthenticated)
		requireCode(t, rotation(t.Context(), primary, "login", "next"), codes.Unauthenticated)
		_, err := peer.CreateAdminSession(t.Context(), &pb.CreateAdminSessionRequest{
			Username: "admin", Password: "initial", RefreshDigest: digest("other"),
		})
		requireCode(t, err, codes.Unauthenticated)
		exec(t, "UPDATE admin_user SET status=1 WHERE id=1")
		exec(t, "DELETE FROM admin_refresh_token")
		requireCode(t, validate(t.Context(), peer, id, false), codes.Unauthenticated)
	})
	run("exact-idle-deadline", func(t *testing.T) {
		id := login(t, primary, "login")
		micros.Add(idle.Microseconds() - 1)
		requireCode(t, validate(t.Context(), peer, id, false), codes.OK)
		requireCode(t, rotation(t.Context(), primary, "login", "next"), codes.OK)
		micros.Add(1)
		requireCode(t, validate(t.Context(), peer, id, true), codes.Unauthenticated)
		requireCode(t, rotation(t.Context(), primary, "next", "last"), codes.Unauthenticated)
	})
	run("activity-cannot-extend-absolute-deadline", func(t *testing.T) {
		id := login(t, primary, "login")
		start := micros.Load()
		for i := 1; i < 32; i++ {
			micros.Add((idle / 2).Microseconds())
			requireCode(t, validate(t.Context(), peer, id, true), codes.OK)
		}
		micros.Store(start + lifetime.Microseconds() - 1)
		requireCode(t, validate(t.Context(), peer, id, true), codes.OK)
		micros.Add(1)
		requireCode(t, validate(t.Context(), primary, id, true), codes.Unauthenticated)
	})
	run("bounded-cleanup", func(t *testing.T) {
		id := login(t, primary, "old")
		exec(t, `INSERT INTO admin_refresh_token (digest,session_id,issued_at,consumed_at)
 WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i+1 FROM n WHERE i<501)
 SELECT UNHEX(SHA2(CONCAT('old',i),256)),?,?,? FROM n`, id, clock(), clock())
		micros.Add(idle.Microseconds())
		active := login(t, peer, "active")
		for _, remaining := range []int{2, 0} {
			if err := store.Cleanup(t.Context()); err != nil {
				t.Fatal(err)
			}
			var count int
			if err := db.QueryRowContext(t.Context(),
				"SELECT COUNT(*) FROM admin_refresh_token WHERE session_id=?", id).Scan(&count); err != nil || count != remaining {
				t.Fatalf("expected %d remaining digests, got %d, err=%v", remaining, count, err)
			}
		}
		requireCode(t, validate(t.Context(), peer, active, false), codes.OK)
	})
}
