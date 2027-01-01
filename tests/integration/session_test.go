//go:build integration

package integration_test

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"net/http"
	"net/http/cookiejar"
	"net/url"
	"strings"
	"testing"
	"time"
)

func loginSession(t *testing.T, username, password string) (*http.Client, string) {
	t.Helper()
	client := *httpClient
	jar, err := cookiejar.New(nil)
	if err != nil {
		t.Fatal("create cookie jar")
	}
	client.Jar = jar
	resp := sendRequest(suiteCtx, t, &client, http.MethodPost, "/admin/login", map[string]string{
		"username": username, "password": password,
	}, "", nil)
	token := readSession(t, resp)
	if sessionCookie(t, &client) == "" {
		t.Fatal("login cookie not retained")
	}
	return &client, token
}

func sessionCookie(t *testing.T, client *http.Client) string {
	t.Helper()
	endpoint, err := url.Parse(apiBase + "/admin/refresh")
	if err != nil {
		t.Fatal("invalid fixture origin")
	}
	for _, c := range client.Jar.Cookies(endpoint) {
		if c.Name == "zero_link_refresh" {
			return c.Value
		}
	}
	return ""
}

func cookiePost(t *testing.T, client *http.Client, path string) *http.Response {
	t.Helper()
	return sendRequest(suiteCtx, t, client, http.MethodPost, path, nil, "", nil)
}

//go:embed testdata/session.json
var sessionContract []byte

// Match the exact wire keys and JSON types consumed by the SPA. Never print values.
func matchesSessionContract(expected, actual any, secrets []string) bool {
	switch shape := expected.(type) {
	case map[string]any:
		fields, ok := actual.(map[string]any)
		if !ok || len(fields) != len(shape) {
			return false
		}
		for key, value := range shape {
			if key == "refresh_token" || !matchesSessionContract(value, fields[key], secrets) {
				return false
			}
		}
		return true
	case string:
		value, ok := actual.(string)
		for _, secret := range secrets {
			if strings.Contains(value, secret) {
				return false
			}
		}
		return ok
	case float64:
		_, ok := actual.(float64)
		return ok
	default:
		return false
	}
}

func TestSessionContractRejectsRefreshSecrets(t *testing.T) {
	secrets := []string{"previous-fixture", "replacement-fixture"}
	for _, tc := range []struct{ name, value string }{
		{"previous", secrets[0]},
		{"replacement", secrets[1]},
	} {
		t.Run(tc.name, func(t *testing.T) {
			shape := map[string]any{"message": "ok"}
			echo := map[string]any{"message": "unexpected " + tc.value}
			if matchesSessionContract(shape, echo, secrets) {
				t.Fatal("accepted an echoed refresh credential")
			}
		})
	}
}

func readSession(t *testing.T, resp *http.Response, previous ...string) string {
	t.Helper()
	assertStatus(t, resp, 200)
	cookies := resp.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "zero_link_refresh" || cookies[0].Value == "" ||
		cookies[0].Path != "/admin" || cookies[0].Domain != "" || !cookies[0].HttpOnly ||
		cookies[0].SameSite != http.SameSiteStrictMode || cookies[0].Secure ||
		resp.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("unsafe session cookie or cache policy")
	}
	var raw json.RawMessage
	decodeJSON(t, resp, &raw)
	var expected, actual any
	if json.Unmarshal(sessionContract, &expected) != nil || json.Unmarshal(raw, &actual) != nil ||
		!matchesSessionContract(expected, actual, append(previous, cookies[0].Value)) {
		t.Fatal("unexpected session JSON contract")
	}
	var result struct {
		Code string
		Data struct {
			Admin struct {
				ID       int64
				Username string
			}
			Access      string    `json:"access_token"`
			AccessUntil time.Time `json:"access_token_expires_at"`
			Idle        time.Time `json:"idle_expires_at"`
			Absolute    time.Time `json:"absolute_expires_at"`
		}
	}
	if json.Unmarshal(raw, &result) != nil {
		t.Fatal("invalid session JSON values")
	}
	d := result.Data
	if result.Code != "OK" || d.Admin.ID <= 0 || d.Admin.Username == "" || d.Access == "" ||
		d.AccessUntil.IsZero() || d.AccessUntil.After(d.Idle) || d.AccessUntil.After(d.Absolute) ||
		d.Absolute.Unix() != cookies[0].Expires.Unix() {
		t.Fatal("invalid session response")
	}
	return d.Access
}

func refreshSession(t *testing.T, client *http.Client) string {
	t.Helper()
	previous := sessionCookie(t, client)
	token := readSession(t, cookiePost(t, client, "/admin/refresh"), previous)
	if next := sessionCookie(t, client); next == "" || next == previous {
		t.Fatal("cookie did not rotate")
	}
	return token
}

func logoutSession(t *testing.T, client *http.Client) {
	t.Helper()
	resp := cookiePost(t, client, "/admin/logout")
	assertStatusAndClose(t, resp, 200)
	cookies := resp.Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge >= 0 || cookies[0].Path != "/admin" || sessionCookie(t, client) != "" {
		t.Fatal("logout did not expire cookie")
	}
}

func assertCode(t *testing.T, resp *http.Response, status int, code string) {
	t.Helper()
	assertStatus(t, resp, status)
	var result struct{ Code string }
	decodeJSON(t, resp, &result)
	if result.Code != code {
		t.Fatalf("expected %s", code)
	}
}

func assertSessionLost(t *testing.T, token string) {
	t.Helper()
	assertCode(t, doRequest(t, http.MethodGet, "/admin/profile", nil, token), 401, "SESSION_INVALID")
}

func TestCookieGuards(t *testing.T) {
	client, token := loginSession(t, testAdminUsername, testAdminPassword)
	for _, path := range []string{"/admin/login", "/admin/refresh", "/admin/logout"} {
		for _, bad := range []func(*http.Request){
			func(r *http.Request) { r.Header.Del("Origin") },
			func(r *http.Request) { r.Header.Set("Origin", "null") },
			func(r *http.Request) { r.Header.Set("Origin", apiBase+".invalid") },
			func(r *http.Request) { r.Header.Add("Origin", apiBase) },
			func(r *http.Request) { r.Header.Del("X-Zero-Link-CSRF") },
			func(r *http.Request) { r.Header.Set("X-Zero-Link-CSRF", "0") },
		} {
			resp := sendRequest(suiteCtx, t, client, http.MethodPost, path, nil, "", bad)
			assertCode(t, resp, 403, "ORIGIN_REJECTED")
		}
	}
	legacy := map[string]string{"refresh_token": "legacy"}
	resp := sendRequest(suiteCtx, t, client, http.MethodPost, "/admin/refresh", legacy, "", nil)
	assertCode(t, resp, 400, "BAD_REQUEST")
	assertCode(t, cookiePost(t, httpClient, "/admin/refresh"), 401, "SESSION_INVALID")
	next := refreshSession(t, client)
	logoutSession(t, client)
	logoutSession(t, client)
	assertSessionLost(t, token)
	assertSessionLost(t, next)
}

func TestConcurrentCookieRotation(t *testing.T) {
	client, token := loginSession(t, testAdminUsername, testAdminPassword)
	independent := doLogin(t, testAdminUsername, testAdminPassword)
	previous := sessionCookie(t, client)
	req, err := http.NewRequestWithContext(suiteCtx, http.MethodPost, apiBase+"/admin/refresh", nil)
	if err != nil {
		t.Fatal("refresh request")
	}
	req.Header.Set("Origin", apiBase)
	req.Header.Set("X-Zero-Link-CSRF", "1")
	req.AddCookie(&http.Cookie{Name: "zero_link_refresh", Value: previous})
	start := make(chan struct{})
	replies := make(chan *http.Response, 2)
	for range 2 {
		go func() {
			<-start
			resp, err := httpClient.Do(req.Clone(suiteCtx))
			if err != nil {
				replies <- nil
				return
			}
			replies <- resp
		}()
	}
	close(start)
	first, second := <-replies, <-replies
	if first == nil || second == nil {
		t.Fatal("concurrent refresh transport failure")
	}
	if first.StatusCode != 200 {
		first, second = second, first
	}
	winner := readSession(t, first, previous)
	assertCode(t, second, 401, "SESSION_INVALID")
	assertSessionLost(t, winner)
	assertSessionLost(t, token)
	assertStatusAndClose(t, doRequest(t, http.MethodGet, "/admin/profile", nil, independent), 200)
}

func TestPasswordRevokesSessions(t *testing.T) {
	owner := "password-" + rand.Text()
	_, err := fixturesDB.ExecContext(suiteCtx, `INSERT INTO admin_user(username,password_hash,status)
 SELECT ?, password_hash,status FROM admin_user WHERE username=?`, owner, testAdminUsername)
	if err != nil {
		t.Fatal("create disposable account")
	}
	client, token := loginSession(t, owner, testAdminPassword)
	other, second := loginSession(t, owner, testAdminPassword)
	replacement := rand.Text()
	change := func(old string) *http.Response {
		return sendRequest(suiteCtx, t, client, http.MethodPatch, "/admin/password", map[string]string{
			"old_password": old, "new_password": replacement,
		}, token, nil)
	}
	assertCode(t, sendRequest(suiteCtx, t, client, http.MethodPatch, "/admin/password", map[string]string{
		"old_password": testAdminPassword, "new_password": strings.Repeat("a", 73),
	}, token, nil), 400, "INVALID_ARGUMENT")
	assertCode(t, change("incorrect"), 403, "CURRENT_PASSWORD_INVALID")
	if sessionCookie(t, client) == "" {
		t.Fatal("incorrect password discarded cookie")
	}
	assertStatusAndClose(t, change(testAdminPassword), 200)
	if sessionCookie(t, client) != "" {
		t.Fatal("password change retained cookie")
	}
	assertSessionLost(t, token)
	assertSessionLost(t, second)
	assertCode(t, cookiePost(t, other, "/admin/refresh"), 401, "SESSION_INVALID")
	assertCode(t, doRequest(t, http.MethodPost, "/admin/login", map[string]string{
		"username": owner, "password": testAdminPassword,
	}, ""), 401, "INVALID_CREDENTIALS")
	doLogin(t, owner, replacement)
}

func TestForegroundActivity(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	profile := func(activity string) time.Time {
		t.Helper()
		resp := sendRequest(suiteCtx, t, httpClient, http.MethodGet, "/admin/profile", nil, token, func(req *http.Request) {
			if activity != "" {
				req.Header.Set("X-Zero-Link-Activity", activity)
			}
		})
		assertStatusAndClose(t, resp, 200)
		idle, err := time.Parse(time.RFC3339Nano, resp.Header.Get("X-Zero-Link-Idle-Expires-At"))
		if err != nil {
			t.Fatal("missing session idle deadline")
		}
		return idle
	}
	before := profile("")
	if !profile("background").Equal(before) {
		t.Fatal("polling advanced idle deadline")
	}
	after := profile("foreground")
	if !after.After(before) || !profile("").Equal(after) {
		t.Fatal("foreground activity did not advance deadline exactly once")
	}
}
