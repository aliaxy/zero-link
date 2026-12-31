//go:build integration

package integration_test

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/aliaxy/zero-link/tests/internal/testenv"
)

// All requests must stay on the local API, including redirects and bearer tokens.
var httpClient = testenv.LocalHTTPClient(10 * time.Second)

func closeResource(t *testing.T, resource io.Closer) {
	t.Helper()
	if err := resource.Close(); err != nil {
		t.Errorf("close %T: %v", resource, err)
	}
}

// doLogin calls POST /admin/login and returns the JWT token.
// It fails the test immediately if the response is not 200 or token is empty.
func doLogin(t *testing.T, username, password string) string {
	t.Helper()
	resp := doRequest(t, http.MethodPost, "/admin/login", map[string]string{
		"username": username,
		"password": password,
	}, "")
	assertStatus(t, resp, http.StatusOK)
	var envelope struct {
		Data struct {
			AccessToken  string `json:"access_token"`
			RefreshToken string `json:"refresh_token"`
		} `json:"data"`
	}
	decodeJSON(t, resp, &envelope)
	if envelope.Data.AccessToken == "" || envelope.Data.RefreshToken == "" {
		t.Fatal("doLogin: missing access or refresh token")
	}
	return envelope.Data.AccessToken
}

// doRequest returns a response whose body must be closed by the caller.
func doRequest(t *testing.T, method, path string, body any, token string) *http.Response {
	t.Helper()
	var reqBody io.Reader
	if body != nil {
		reqBody = mustJSON(t, body)
	}
	req, err := http.NewRequestWithContext(suiteCtx, method, apiBase+path, reqBody)
	if err != nil {
		t.Fatalf("doRequest: NewRequest: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := httpClient.Do(req)
	if err != nil {
		t.Fatalf("doRequest %s %s: %v", method, path, err)
	}
	return resp
}

func uniqueURL(scenario string) string {
	return "https://example.com/" + scenario + "-" + rand.Text()
}

// mustJSON encodes v to JSON and returns an io.Reader.
func mustJSON(t *testing.T, v any) io.Reader {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("mustJSON: %v", err)
	}
	return bytes.NewReader(data)
}

// assertStatus fails the test if resp.StatusCode != want.
// It closes the body on failure without logging potentially sensitive content.
func assertStatus(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	if resp.StatusCode != want {
		closeResource(t, resp.Body)
		t.Fatalf("status = %d, want %d", resp.StatusCode, want)
	}
}

// assertStatusAndClose is for callers that need no response body.
func assertStatusAndClose(t *testing.T, resp *http.Response, want int) {
	t.Helper()
	assertStatus(t, resp, want)
	closeResource(t, resp.Body)
}

// decodeJSON decodes the response body into v and closes the body.
func decodeJSON(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer closeResource(t, resp.Body)
	if err := json.NewDecoder(resp.Body).Decode(v); err != nil {
		t.Fatalf("decodeJSON: %v", err)
	}
}

// createLink calls POST /admin/links and returns (id, code).
// It fails the test if the response is not 200.
func createLink(t *testing.T, token, originURL string) (id int64, code string) {
	t.Helper()
	resp := doRequest(t, http.MethodPost, "/admin/links", map[string]string{
		"origin_url": originURL,
	}, token)
	assertStatus(t, resp, http.StatusOK)
	var envelope struct {
		Data struct {
			ID   int64  `json:"id"`
			Code string `json:"code"`
		} `json:"data"`
	}
	decodeJSON(t, resp, &envelope)
	if envelope.Data.ID == 0 {
		t.Fatal("createLink: id is 0")
	}
	if envelope.Data.Code == "" {
		t.Fatal("createLink: code is empty")
	}
	return envelope.Data.ID, envelope.Data.Code
}

// Backdate an unvisited link. All other mutations go through the API.
func backdateLink(t *testing.T, id int64) {
	t.Helper()
	const query = "UPDATE short_link SET expire_at = '2020-01-01 00:00:00' WHERE id = ?"
	result, err := fixturesDB.ExecContext(suiteCtx, query, id)
	if err != nil {
		t.Fatalf("backdate link: %v", err)
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		t.Fatalf("backdate link: rows=%d, err=%v", n, err)
	}
}
