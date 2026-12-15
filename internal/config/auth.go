package config

import (
	"errors"
	"net"
	"net/mail"
	"net/url"
	"regexp"
	"strings"
)

var mountPath = regexp.MustCompile("^(/[A-Za-z0-9_-]+)*$")

func (c Config) BasePath() string {
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil {
		return ""
	}
	return u.Path
}

// ValidateAuth allows HTTP and the fake provider only for local development.
// Workers do not load session keys or serve browser requests.
func (c Config) ValidateAuth() error {
	if c.RegistrationMode != "" && c.RegistrationMode != "open" && c.RegistrationMode != "invite_only" {
		return errors.New("REGISTRATION_MODE must be open or invite_only")
	}
	if c.SpaceCreationMode != "" && c.SpaceCreationMode != "all" && c.SpaceCreationMode != "admin_only" {
		return errors.New("SPACE_CREATION_MODE must be all or admin_only")
	}
	if c.AdminEmail != "" || c.RegistrationMode == "invite_only" || c.SpaceCreationMode == "admin_only" {
		addr, err := mail.ParseAddress(c.AdminEmail)
		if err != nil || addr.Address != c.AdminEmail {
			return errors.New("set ADMIN_EMAIL to a Gmail or Google Workspace address")
		}
	}
	secret := strings.TrimSpace(c.SessionSecret)
	if secret == "" || secret == "change-me-to-a-long-random-string" {
		return errors.New("set SESSION_SECRET to a private random value")
	}
	u, err := url.Parse(c.PublicBaseURL)
	if err != nil || u.Hostname() == "" || u.User != nil || !mountPath.MatchString(u.EscapedPath()) || strings.Contains(c.PublicBaseURL, "#") || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || (u.Scheme != "http" && u.Scheme != "https") {
		return errors.New("PUBLIC_BASE_URL must be an HTTP or HTTPS URL with an optional simple path")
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
