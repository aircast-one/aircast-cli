package main

import (
	"context"
	"fmt"
	"time"

	"github.com/pavliha/aircast/aircast-cli/internal/auth"
	log "github.com/sirupsen/logrus"
)

const tokenKept = 24 * time.Hour

func signIn(ctx context.Context, tokens *auth.TokenStore, apiURL string, logger *log.Entry) (string, error) {
	stored, err := tokens.LoadToken()
	if err != nil {
		logger.WithError(err).Warn("Failed to load stored token")
	}
	if tokens.IsTokenValid(stored) && stored.APIURL == apiURL {
		return stored.AccessToken, nil
	}
	token, err := auth.NewDeviceCodeAuth(apiURL, logger).Authenticate(ctx)
	if err != nil {
		return "", err
	}
	err = tokens.SaveToken(&auth.StoredToken{AccessToken: token, TokenType: "Bearer", ExpiresAt: time.Now().Add(tokenKept), APIURL: apiURL})
	if err != nil {
		logger.WithError(err).Warn("Failed to save token (will need to re-authenticate next time)")
		return token, nil
	}
	fmt.Printf("✓ Token saved to: %s\n\n", tokens.GetTokenPath())
	return token, nil
}
