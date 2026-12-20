package google

import (
	"context"
	"errors"

	"github.com/coreos/go-oidc/v3/oidc"
	"golang.org/x/oauth2"

	"dtros.panel/backend/internal/platform/config"
)

type Provider struct {
	oauth    oauth2.Config
	verifier *oidc.IDTokenVerifier
}

func New(c config.Config) (*Provider, error) {
	if c.GoogleClientID == "" && c.GoogleSecret == "" && c.GoogleRedirect == "" {
		return nil, nil
	}
	if c.GoogleClientID == "" || c.GoogleSecret == "" || c.GoogleRedirect == "" {
		return nil, errors.New("incomplete Google OIDC configuration")
	}
	oauth := oauth2.Config{ClientID: c.GoogleClientID, ClientSecret: c.GoogleSecret, RedirectURL: c.GoogleRedirect,
		Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams},
		Scopes:   []string{oidc.ScopeOpenID, "email"}}
	keys := oidc.NewRemoteKeySet(context.Background(), "https://www.googleapis.com/oauth2/v3/certs")
	verifier := oidc.NewVerifier("https://accounts.google.com", keys, &oidc.Config{ClientID: c.GoogleClientID, SupportedSigningAlgs: []string{"RS256"}})
	return &Provider{oauth, verifier}, nil
}

func (p *Provider) URL(state, nonce, verifier string) string {
	return p.oauth.AuthCodeURL(state, oidc.Nonce(nonce), oauth2.S256ChallengeOption(verifier))
}

func (p *Provider) Subject(ctx context.Context, code, nonce, verifier string) (string, error) {
	token, err := p.oauth.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return "", errors.New("google exchange failed")
	}
	raw, _ := token.Extra("id_token").(string)
	id, err := p.verifier.Verify(ctx, raw)
	if err != nil || id.Nonce != nonce || id.Subject == "" {
		return "", errors.New("invalid Google token")
	}
	return id.Subject, nil
}
