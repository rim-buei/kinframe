package main

import (
	"context"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/secretsmanager"
)

type secretStub string

func (s secretStub) GetSecretValue(_ context.Context, in *secretsmanager.GetSecretValueInput, _ ...func(*secretsmanager.Options)) (*secretsmanager.GetSecretValueOutput, error) {
	if *in.SecretId != "arn:test" {
		return nil, invalid
	}
	raw := string(s)
	return &secretsmanager.GetSecretValueOutput{SecretString: &raw}, nil
}

func TestLoginSources(t *testing.T) {
	t.Setenv("LOGIN_SECRET_ARN", "")
	t.Setenv("GOOGLE_CLIENT_ID", "sam")
	t.Setenv("GOOGLE_CLIENT_SECRET", "secret")
	t.Setenv("SESSION_SECRET", "01234567890123456789012345678901")
	if got, err := loadLogin(t.Context(), nil); err != nil || got.ClientID != "sam" {
		t.Fatal("SAM login failed")
	}
	t.Setenv("LOGIN_SECRET_ARN", "arn:test")
	secret := secretStub(`{"client_id":"cloud","client_secret":"secret","session_secret":"01234567890123456789012345678901"}`)
	if got, err := loadLogin(t.Context(), secret); err != nil || got.ClientID != "cloud" {
		t.Fatal("secret login failed")
	}
	for _, bad := range []secretStub{"invalid", "{}", `{"client_id":"a","client_secret":"b","session_secret":"short"}`} {
		if _, err := loadLogin(t.Context(), bad); err == nil {
			t.Fatal("invalid secret accepted")
		}
	}
}
