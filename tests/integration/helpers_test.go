//go:build integration

package integration_test

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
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
	_, token := loginSession(t, username, password)
	return token
}

// doRequest returns a response whose body must be closed by the caller.
func doRequest(t *testing.T, method, path string, body any, token string) *http.Response {
	t.Helper()
	return requestWithContext(suiteCtx, t, method, path, body, token)
}

func requestWithContext(ctx context.Context, t *testing.T, method, path string, body any, token string) *http.Response {
	t.Helper()
	return sendRequest(ctx, t, httpClient, method, path, body, token, nil)
}

func sendRequest(ctx context.Context, t *testing.T, client *http.Client, method, path string,
	body any, token string, modify func(*http.Request),
) *http.Response {
	t.Helper()
	var reqBody io.Reader
	if body != nil {
		reqBody = mustJSON(t, body)
	}
	req, err := http.NewRequestWithContext(ctx, method, apiBase+path, reqBody)
	if err != nil {
		t.Fatalf("doRequest: NewRequest: %v", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if method == http.MethodPost && (path == "/admin/login" || path == "/admin/refresh" || path == "/admin/logout") {
		req.Header.Set("Origin", apiBase)
		req.Header.Set("X-Zero-Link-CSRF", "1")
	}
	if modify != nil {
		modify(req)
	}
	resp, err := client.Do(req)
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

func assertRedirect(t *testing.T, code, destination string) {
	t.Helper()
	resp := doRequest(t, http.MethodGet, "/"+code, nil, "")
	assertStatusAndClose(t, resp, http.StatusFound)
	if locations := resp.Header.Values("Location"); len(locations) != 1 || locations[0] != destination {
		t.Fatal("expected one matching redirect destination")
	}
}

// decodeJSON decodes the response body into v and closes the body.
func decodeJSON(t *testing.T, resp *http.Response, v any) {
	t.Helper()
	defer closeResource(t, resp.Body)
	dec := json.NewDecoder(resp.Body)
	if err := dec.Decode(v); err != nil {
		t.Fatalf("decodeJSON: %v", err)
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		t.Fatal("trailing data in response")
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

type linkResponse struct {
	Code string
	Data struct {
		ID        int64
		Code      string
		OriginURL string `json:"origin_url"`
		Status    int
	}
}

func assertActiveLink(t *testing.T, token string, id int64, code, destination string) {
	t.Helper()
	path := fmt.Sprintf("/admin/links/%d", id)
	resp := doRequest(t, http.MethodGet, path, nil, token)
	assertStatus(t, resp, http.StatusOK)
	var link linkResponse
	decodeJSON(t, resp, &link)
	if link.Code != "OK" || link.Data.ID != id || link.Data.Code != code ||
		link.Data.Status != 1 || link.Data.OriginURL != destination {
		t.Fatal("unexpected link details")
	}
}

func disableLink(t *testing.T, token string, id int64) {
	t.Helper()
	path := fmt.Sprintf("/admin/links/%d", id)
	resp := doRequest(t, http.MethodPatch, path, map[string]int{"status": 2}, token)
	assertStatus(t, resp, http.StatusOK)
	var disabled linkResponse
	decodeJSON(t, resp, &disabled)
	if disabled.Code != "OK" || disabled.Data.ID != id || disabled.Data.Status != 2 {
		t.Fatal("link was not disabled")
	}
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
