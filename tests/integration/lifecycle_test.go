//go:build integration

package integration_test

import (
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"
)

// TestLinkLifecycle follows one link exclusively through the public HTTP API.
func TestLinkLifecycle(t *testing.T) {
	client, original := loginSession(t, testAdminUsername, testAdminPassword)
	t.Log("lifecycle login status=200 cookie=true")
	token := refreshSession(t, client)
	t.Log("lifecycle refresh status=200 rotated=true")
	destination := uniqueURL("lifecycle")
	id, code := createLink(t, token, destination)
	t.Log("lifecycle create status=200")
	assertActiveLink(t, token, id, code, destination)
	t.Log("lifecycle details status=200 destination_match=true")

	stats := statsQuery{token, id, time.Now()}
	for i := range 2 {
		assertRedirect(t, code, destination)
		t.Logf("lifecycle redirect_%d status=302 destination_match=true", i+1)
	}
	before := stats.awaitVisits(t, 2)
	for _, day := range slices.Sorted(maps.Keys(before)) {
		t.Logf("lifecycle stats status=200 day=%s pv=%d uv=%d", day, before[day].PV, before[day].UV)
	}

	disableLink(t, token, id)
	t.Log("lifecycle disable status=200")
	resp := doRequest(t, http.MethodGet, "/"+code, nil, "")
	assertStatusAndClose(t, resp, http.StatusForbidden)
	t.Log("lifecycle blocked status=403")
	stats.observeDisabled(t, before)
	logoutSession(t, client)
	t.Log("lifecycle logout status=200 deleted=true")
	for _, jwt := range []string{original, token} {
		assertSessionLost(t, jwt)
	}
	t.Log("lifecycle revoked status=401")
}
