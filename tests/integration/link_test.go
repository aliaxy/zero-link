//go:build integration

package integration_test

import (
	"fmt"
	"net/http"
	"testing"
)

func TestLogin_Success(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	if len(token) < 10 {
		t.Fatal("token looks invalid")
	}
}

func TestLogin_WrongPassword(t *testing.T) {
	resp := doRequest(t, http.MethodPost, "/admin/login", map[string]string{
		"username": testAdminUsername,
		"password": "definitely-wrong-password",
	}, "")
	assertStatus(t, resp, http.StatusUnauthorized)

	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	decodeJSON(t, resp, &body)
	if body.Code != "INVALID_CREDENTIALS" {
		t.Fatalf("code = %q, want %q", body.Code, "INVALID_CREDENTIALS")
	}
}

func TestProfile_Authenticated(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)

	resp := doRequest(t, http.MethodGet, "/admin/profile", nil, token)
	assertStatus(t, resp, http.StatusOK)

	var envelope struct {
		Data struct {
			Username string `json:"username"`
		} `json:"data"`
	}
	decodeJSON(t, resp, &envelope)
	if envelope.Data.Username != testAdminUsername {
		t.Fatalf("username = %q, want %q", envelope.Data.Username, testAdminUsername)
	}
}

func TestAuth_Required(t *testing.T) {
	endpoints := []struct {
		method string
		path   string
	}{
		{http.MethodGet, "/admin/profile"},
		{http.MethodPatch, "/admin/password"},
		{http.MethodGet, "/admin/links"},
		{http.MethodPost, "/admin/links"},
		{http.MethodGet, "/admin/links/1"},
		{http.MethodPatch, "/admin/links/1"},
		{http.MethodDelete, "/admin/links/1"},
		{http.MethodGet, "/admin/links/1/stats"},
	}
	for _, ep := range endpoints {
		t.Run(ep.method+" "+ep.path, func(t *testing.T) {
			resp := doRequest(t, ep.method, ep.path, nil, "")
			assertStatusAndClose(t, resp, http.StatusUnauthorized)
		})
	}
}

func TestLink_FullCRUD(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	originURL := uniqueURL("crud")

	// CREATE
	id, code := createLink(t, token, originURL)

	if len(code) != 6 {
		t.Fatalf("auto-generated code length = %d, want 6", len(code))
	}

	// LIST — created link must appear
	{
		resp := doRequest(t, http.MethodGet, "/admin/links", nil, token)
		assertStatus(t, resp, http.StatusOK)
		var envelope struct {
			Data struct {
				Items []struct {
					ID int64 `json:"id"`
				} `json:"items"`
			} `json:"data"`
		}
		decodeJSON(t, resp, &envelope)
		found := false
		for _, item := range envelope.Data.Items {
			if item.ID == id {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("list: created link id=%d not found in response", id)
		}
	}

	assertActiveLink(t, token, id, code, originURL)

	// UPDATE — change origin URL and title
	newURL := uniqueURL("updated")
	{
		resp := doRequest(t, http.MethodPatch, fmt.Sprintf("/admin/links/%d", id), map[string]string{
			"origin_url": newURL,
			"title":      "Updated Title",
		}, token)
		assertStatus(t, resp, http.StatusOK)
		var envelope struct {
			Data struct {
				OriginURL string `json:"origin_url"`
				Title     string `json:"title"`
			} `json:"data"`
		}
		decodeJSON(t, resp, &envelope)
		if envelope.Data.OriginURL != newURL {
			t.Fatal("update: destination mismatch")
		}
		if envelope.Data.Title != "Updated Title" {
			t.Fatalf("update: title = %q, want %q", envelope.Data.Title, "Updated Title")
		}
	}

	// DELETE
	{
		resp := doRequest(t, http.MethodDelete, fmt.Sprintf("/admin/links/%d", id), nil, token)
		assertStatus(t, resp, http.StatusOK)
		var envelope struct {
			Data struct {
				Deleted bool `json:"deleted"`
			} `json:"data"`
		}
		decodeJSON(t, resp, &envelope)
		if !envelope.Data.Deleted {
			t.Fatal("delete: deleted = false, want true")
		}
	}
}

func TestLink_NotFound(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	resp := doRequest(t, http.MethodGet, "/admin/links/999999999", nil, token)
	assertStatusAndClose(t, resp, http.StatusNotFound)
}

func TestRedirect_Active(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	originURL := uniqueURL("redirect-active")
	_, code := createLink(t, token, originURL)

	assertRedirect(t, code, originURL)
}

func TestRedirect_NotFound(t *testing.T) {
	resp := doRequest(t, http.MethodGet, "/zz_no_such_code_xyz", nil, "")
	assertStatusAndClose(t, resp, http.StatusNotFound)
}

func TestRedirect_Disabled(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	originURL := uniqueURL("disabled")
	id, code := createLink(t, token, originURL)

	disableLink(t, token, id)
	resp := doRequest(t, http.MethodGet, "/"+code, nil, "")
	assertStatusAndClose(t, resp, http.StatusForbidden)
}

func TestRedirect_Expired(t *testing.T) {
	token := doLogin(t, testAdminUsername, testAdminPassword)
	// The API validates that expire_at must be in the future, so we cannot pass
	// a past timestamp at creation time. Instead, create without expiry and then
	// backdate directly in the DB — the Redis cache has no entry for this code
	// yet (never resolved), so the next FindOneByCode reads from DB.
	id, code := createLink(t, token, uniqueURL("expired"))

	backdateLink(t, id)

	redirectResp := doRequest(t, http.MethodGet, "/"+code, nil, "")
	assertStatusAndClose(t, redirectResp, http.StatusGone)
}
