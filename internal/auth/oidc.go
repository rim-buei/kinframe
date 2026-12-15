// Package auth implements OIDC (Google) and encrypted cookie sessions.
package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/coreos/go-oidc/v3/oidc"
	"github.com/rim-buei/kinframe/internal/config"
	"golang.org/x/oauth2"
)

// ErrNotConfigured is returned when a provider's client credentials are missing.
var ErrNotConfigured = errors.New("OIDC provider not configured")

// Provider identifies an SSO provider.
type Provider string

const (
	ProviderGoogle Provider = "google"
	ProviderDev    Provider = "dev" // local fake IdP only
)

// Identity is the verified subject from an ID token / userinfo response.
type Identity struct {
	GoogleHosted    bool
	Provider        Provider
	ProviderSubject string
	Email           string
	DisplayName     string
	AvatarURL       string
}

// OIDCClient starts authorization and exchanges callbacks.
type OIDCClient interface {
	Configured(provider Provider) bool
	AuthCodeURL(provider Provider, state string) (string, error)
	Exchange(ctx context.Context, state OIDCState, code string) (Identity, error)
}

// RealOIDC is immutable after discovery. Its zero value disables Google login.
type RealOIDC struct {
	oauth    *oauth2.Config
	verifier *oidc.IDTokenVerifier
	http     *http.Client
}

func NewOIDC(ctx context.Context, cfg config.Config) (*RealOIDC, error) {
	if cfg.GoogleClientID == "" || cfg.GoogleClientSecret == "" {
		return &RealOIDC{}, nil
	}
	provider, err := oidc.NewProvider(ctx, "https://accounts.google.com")
	if err != nil {
		return nil, fmt.Errorf("google oidc discovery: %w", err)
	}
	return &RealOIDC{
		oauth: &oauth2.Config{
			ClientID:     cfg.GoogleClientID,
			ClientSecret: cfg.GoogleClientSecret,
			RedirectURL:  cfg.PublicBaseURL + "/auth/callback/google",
			Endpoint:     provider.Endpoint(),
			Scopes:       []string{oidc.ScopeOpenID, "email", "profile"},
		},
		verifier: provider.Verifier(&oidc.Config{ClientID: cfg.GoogleClientID}),
		http:     &http.Client{Timeout: 15 * time.Second},
	}, nil
}

func (c *RealOIDC) Configured(provider Provider) bool {
	return provider == ProviderGoogle && c.oauth != nil
}

func (c *RealOIDC) AuthCodeURL(provider Provider, state string) (string, error) {
	if !c.Configured(provider) {
		return "", ErrNotConfigured
	}
	return c.oauth.AuthCodeURL(state, oauth2.AccessTypeOnline), nil
}

func (c *RealOIDC) Exchange(ctx context.Context, state OIDCState, code string) (Identity, error) {
	if !c.Configured(state.Provider) {
		return Identity{}, ErrNotConfigured
	}
	if code == "" {
		return Identity{}, errors.New("missing authorization code")
	}
	ctx = context.WithValue(ctx, oauth2.HTTPClient, c.http)
	tok, err := c.oauth.Exchange(ctx, code)
	if err != nil {
		return Identity{}, fmt.Errorf("token exchange: %w", err)
	}
	rawID, ok := tok.Extra("id_token").(string)
	if !ok || rawID == "" {
		return Identity{}, fmt.Errorf("missing id_token")
	}
	idToken, err := c.verifier.Verify(ctx, rawID)
	if err != nil {
		return Identity{}, fmt.Errorf("verify id_token: %w", err)
	}

	var claims struct {
		Verified bool   `json:"email_verified"`
		Domain   string `json:"hd"`
		Email    string `json:"email"`
		Name     string `json:"name"`
		Picture  string `json:"picture"`
	}
	if err := idToken.Claims(&claims); err != nil {
		return Identity{}, fmt.Errorf("id_token claims: %w", err)
	}

	if !claims.Verified || claims.Email == "" {
		return Identity{}, errors.New("verified Google email required")
	}
	return Identity{
		GoogleHosted:    claims.Domain != "" || strings.HasSuffix(strings.ToLower(claims.Email), "@gmail.com"),
		Provider:        state.Provider,
		ProviderSubject: idToken.Subject,
		Email:           claims.Email,
		DisplayName:     claims.Name,
		AvatarURL:       claims.Picture,
	}, nil
}

// ParseProvider maps a path segment to a Provider.
func ParseProvider(s string) (Provider, error) {
	switch Provider(strings.ToLower(s)) {
	case ProviderGoogle:
		return ProviderGoogle, nil
	case ProviderDev:
		return ProviderDev, nil
	default:
		return "", fmt.Errorf("unknown provider %q", s)
	}
}
