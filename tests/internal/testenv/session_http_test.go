//go:build integration

package testenv

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v4"
	"github.com/redis/go-redis/v9"
)

const sessionArg = "--zero-link-session-faults"

func init() {
	if len(os.Args) == 2 && os.Args[1] == sessionArg {
		runSupervisor(checkSessionDependencies)
	}
}

// Keep faults, short-lived JWTs and private store credentials inside one disposable supervisor.
func TestSessionHTTPDependencies(t *testing.T) {
	stack, err := startStack(t.Context(), "../../..", sessionArg)
	if err != nil {
		t.Fatal(err)
	}
	if err = stack.Close(); err != nil {
		t.Error(err)
	}
}

type sessionProbe struct {
	client *http.Client
	stack  *serviceStack
	access string
}

func (p *sessionProbe) request(path string, expected int, code string) error {
	var body io.Reader
	method := http.MethodPost
	switch path {
	case "/admin/login":
		body = strings.NewReader(`{"username":"admin","password":"zerolink"}`)
	case "/admin/password":
		method = http.MethodPatch
		body = strings.NewReader(`{"old_password":"zerolink","new_password":"isolated-password"}`)
	case "/admin/profile":
		method = http.MethodGet
	}
	req, err := http.NewRequestWithContext(p.stack.Context, method, p.stack.APIURL+path, body)
	if err != nil {
		return errors.New("session probe request")
	}
	req.Header.Set("Content-Type", "application/json")
	if method == http.MethodGet || method == http.MethodPatch {
		req.Header.Set("Authorization", "Bearer "+p.access)
	} else {
		req.Header.Set("Origin", p.stack.APIURL)
		req.Header.Set("X-Zero-Link-CSRF", "1")
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return fmt.Errorf("%s transport failure", path)
	}
	var result struct {
		Code string
		Data struct {
			Access string `json:"access_token"`
		}
	}
	err = json.NewDecoder(resp.Body).Decode(&result)
	if resp.Body.Close() != nil || err != nil || resp.StatusCode != expected || result.Code != code {
		return fmt.Errorf("%s status %d, expected %d %s", path, resp.StatusCode, expected, code)
	}
	if expected == 200 && (path == "/admin/login" || path == "/admin/refresh") {
		if result.Data.Access == "" {
			return errors.New("missing access credential")
		}
		p.access = result.Data.Access
	}
	return nil
}

func checkSessionDependencies(s *serviceStack) (err error) {
	var signingKey string
	err = s.startWith(func(_ context.Context, _ *Stores, f *fixtures) error {
		signingKey = f.api.Auth.Secret
		return nil
	})
	if err != nil {
		return err
	}
	p := sessionProbe{client: LocalHTTPClient(8 * time.Second), stack: s}
	defer p.client.CloseIdleConnections()
	p.client.Jar, err = cookiejar.New(nil)
	if err != nil {
		return err
	}
	if err = p.request("/admin/login", 200, "OK"); err != nil {
		return err
	}
	if err = p.expireAccess(signingKey); err != nil {
		return err
	}
	if err = p.request("/admin/profile", 401, "ACCESS_EXPIRED"); err != nil {
		return err
	}
	if err = p.checkDatabaseFailure(); err != nil {
		return err
	}
	// A confirmed pre-commit failure must leave the previous cookie usable.
	if err = p.request("/admin/refresh", 200, "OK"); err != nil {
		return err
	}
	if err = p.request("/admin/profile", 200, "OK"); err != nil {
		return err
	}

	// A second login must remain usable for password revocation after logout.
	other := sessionProbe{client: LocalHTTPClient(8 * time.Second), stack: s}
	defer other.client.CloseIdleConnections()
	if err = other.request("/admin/login", 200, "OK"); err != nil {
		return err
	}
	if err = p.expireAccess(signingKey); err != nil {
		return err
	}

	// Stop only the Redis owned by this disposable supervisor. Do not use
	// configured application endpoints or any development store.
	opts := s.Stores.Redis
	// Redis closes the connection to acknowledge SHUTDOWN. Retrying on EOF
	// can replace that acknowledgement with a connection-refused error.
	opts.MaxRetries = -1
	cache := redis.NewClient(&opts)
	defer func() { err = errors.Join(err, cache.Close()) }()
	if cache.Ping(s.Context).Err() != nil {
		return errors.New("isolated Redis unreachable before fault")
	}
	shutdownErr := cache.ShutdownNoSave(s.Context).Err()
	if cache.Ping(s.Context).Err() == nil {
		if shutdownErr != nil {
			return errors.New("isolated Redis rejected shutdown")
		}
		return errors.New("isolated Redis still available")
	}
	if s.Context.Err() != nil {
		return context.Cause(s.Context)
	}
	for _, path := range []string{"/admin/login", "/admin/refresh"} {
		if err = p.request(path, 503, "SERVICE_UNAVAILABLE"); err != nil {
			return err
		}
	}
	if err = p.request("/admin/logout", 200, "OK"); err != nil {
		return err
	}
	if err = p.request("/admin/profile", 401, "SESSION_INVALID"); err != nil {
		return err
	}
	if err = other.request("/admin/password", 200, "OK"); err != nil {
		return err
	}
	return other.request("/admin/profile", 401, "SESSION_INVALID")
}

// Re-sign a real session with fixed past dates under this fixture's ephemeral
// key. No wall-clock sleeps or clock overrides in the service binaries.
func (p *sessionProbe) expireAccess(key string) error {
	token, err := jwt.Parse(p.access, func(*jwt.Token) (any, error) { return []byte(key), nil },
		jwt.WithValidMethods([]string{"HS256"}))
	if err != nil || !token.Valid {
		return errors.New("invalid signed session fixture")
	}
	claims, ok := token.Claims.(jwt.MapClaims)
	if !ok {
		return errors.New("missing session fixture claims")
	}
	claims["iat"], claims["exp"] = 1700000000, 1700000900
	p.access, err = jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(key))
	if err != nil {
		return errors.New("session fixture signing failed")
	}
	return nil
}

func (p *sessionProbe) checkDatabaseFailure() (err error) {
	db, err := sql.Open("mysql", p.stack.Stores.MySQL.FormatDSN())
	if err != nil {
		return errors.New("opening private session fixture")
	}
	defer func() { err = errors.Join(err, db.Close()) }()
	ctx := p.stack.Context
	if _, err = db.ExecContext(ctx, "RENAME TABLE admin_session TO unavailable_session"); err != nil {
		return errors.New("session fault setup")
	}
	defer func() {
		if _, restore := db.ExecContext(ctx, "RENAME TABLE unavailable_session TO admin_session"); restore != nil {
			err = errors.Join(err, errors.New("session fault teardown"))
		}
	}()
	for _, path := range []string{"/admin/profile", "/admin/refresh", "/admin/logout", "/admin/login"} {
		if err = p.request(path, 503, "SERVICE_UNAVAILABLE"); err != nil {
			return err
		}
	}
	return nil
}
