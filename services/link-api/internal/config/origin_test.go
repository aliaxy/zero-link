package config

import "testing"

func TestOriginProfile(t *testing.T) {
	for _, tc := range []struct {
		origin    string
		local, ok bool
	}{
		{"https://example.org", false, true},
		{"https://example.org:8443", false, true},
		{"http://localhost:5173", true, true},
		{"http://127.0.0.1", true, true},
		{"http://[::1]:8080", true, true},
		{"https://example.org", true, false},
		{"http://example.org", true, false},
		{"http://localhost", false, false},
		{"https://example.org/", false, false},
		{"https://example.org?", false, false},
		{"https://a@example.org", false, false},
		{"https://*.example.org", false, false},
		{"https://example.org:65536", false, false},
		{"null", false, false},
	} {
		cfg := Config{Auth: AuthConfig{PublicOrigin: tc.origin, AllowInsecureLoopback: tc.local}}
		if (cfg.ValidateSettings() == nil) != tc.ok {
			t.Errorf("unexpected origin validation for %s", tc.origin)
		}
	}
}
