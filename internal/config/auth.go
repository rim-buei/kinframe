package config

import (
	"errors"
	"net"
	"net/url"
	"strings"
)

// ValidateAuth allows HTTP and the fake provider only for local development.
// Workers do not load session keys or serve browser requests.
func (c Config) ValidateAuth() error {
	secret := strings.TrimSpace(c.SessionSecret)
	if secret == "" || secret == "change-me-to-a-long-random-string" {
		return errors.New("set SESSION_SECRET to a private random value")
	}
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("PUBLIC_BASE_URL must be an HTTP or HTTPS origin")
	}
	local := strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback()
	if !local {
		if u.Scheme != "https" {
			return errors.New("PUBLIC_BASE_URL requires HTTPS outside localhost")
		}
		if c.DevFakeOIDC {
			return errors.New("DEV_FAKE_OIDC is only available on localhost")
		}
		if len(secret) < 32 {
			return errors.New("SESSION_SECRET must contain at least 32 bytes outside localhost")
		}
	}
	return nil
}
