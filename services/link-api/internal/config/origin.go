package config

import (
	"errors"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

// ValidateSettings checks the external origin and cookie transport together.
// Never infer either from an inbound Host or Forwarded header.
func (c Config) ValidateSettings() error {
	const invalid = "invalid config: Auth.PublicOrigin"
	origin := c.Auth.PublicOrigin
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || u.User != nil || origin != u.Scheme+"://"+u.Host ||
		strings.HasSuffix(u.Host, ":") || strings.ContainsAny(u.Host, "%*,") {
		return errors.New(invalid)
	}
	if port := u.Port(); port != "" {
		n, err := strconv.ParseUint(port, 10, 16)
		if err != nil || n == 0 {
			return errors.New(invalid)
		}
	}
	if c.Auth.AllowInsecureLoopback {
		ip, _ := netip.ParseAddr(u.Hostname())
		if u.Scheme != "http" || (u.Hostname() != "localhost" && !ip.IsLoopback()) {
			return errors.New(invalid)
		}
	} else if u.Scheme != "https" {
		return errors.New(invalid)
	}
	return nil
}
