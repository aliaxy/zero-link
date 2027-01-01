package configvalidator

import (
	"strings"
	"testing"

	"github.com/aliaxy/zero-link/services/link-api/internal/config"
)

func TestCheckAuthBoundaries(t *testing.T) {
	var cfg config.Config
	cfg.RateLimit.RedirectPerIPPerSecond = 1
	cfg.RateLimit.LoginPerIPPerMinute = 1
	for _, tc := range []struct {
		name   string
		secret string
		ttl    int64
		want   string
	}{
		{"minimum", strings.Repeat("a", 32), 1, ""},
		{"multibyte", strings.Repeat("界", 31), 1, "invalid config: Auth.Secret"},
		{"empty", "", 1, "invalid config: Auth.Secret"},
		{"zero", strings.Repeat("a", 32), 0, "invalid config: Auth.TokenTTLSeconds"},
		{"negative", strings.Repeat("a", 32), -1, "invalid config: Auth.TokenTTLSeconds"},
		{"multiple", "private-marker", -42, "invalid config: Auth.Secret, Auth.TokenTTLSeconds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cfg.Auth = config.AuthConfig{
				PublicOrigin: "https://example.org", CookiePath: "/api/admin",
				Secret: tc.secret, TokenTTLSeconds: tc.ttl,
			}
			err := check(cfg)
			if tc.want == "" {
				if err != nil {
					t.Fatal("valid authentication settings rejected")
				}
			} else if err == nil || err.Error() != tc.want {
				t.Fatalf("expected field-only diagnostic %q", tc.want)
			}
		})
	}
}

func TestCheckRateLimits(t *testing.T) {
	for _, tc := range []struct {
		name            string
		redirect, login int
		field           string
	}{
		{"zero-redirect", 0, 1, "RateLimit.RedirectPerIPPerSecond"},
		{"negative-redirect", -1, 1, "RateLimit.RedirectPerIPPerSecond"},
		{"zero-login", 1, 0, "RateLimit.LoginPerIPPerMinute"},
		{"negative-login", 1, -1, "RateLimit.LoginPerIPPerMinute"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var cfg config.Config
			cfg.Auth = config.AuthConfig{
				PublicOrigin: "https://example.org", CookiePath: "/api/admin",
				Secret: strings.Repeat("a", 32), TokenTTLSeconds: 1,
			}
			cfg.RateLimit.RedirectPerIPPerSecond = tc.redirect
			cfg.RateLimit.LoginPerIPPerMinute = tc.login
			if err := check(cfg); err == nil || err.Error() != "invalid config: "+tc.field {
				t.Fatalf("expected a diagnostic naming only %s", tc.field)
			}
		})
	}
}

func TestCheckRedactsInvalidInputs(t *testing.T) {
	if err := check(nil); err == nil || err.Error() != "invalid config" {
		t.Fatal("expected a generic diagnostic for invalid validator input")
	}
	cfg := struct {
		Keys map[string]string `validate:"dive,required"`
	}{Keys: map[string]string{"private-key": ""}}
	if err := check(cfg); err == nil || err.Error() != "invalid config: Keys" {
		t.Fatal("expected the field name without the map key")
	}
}
