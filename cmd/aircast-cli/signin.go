package main

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/aircast-one/aircast-cli/internal/api"
	"github.com/aircast-one/aircast-cli/internal/auth"
	"github.com/aircast-one/aircast-cli/internal/publish"
	log "github.com/sirupsen/logrus"
)

func signIn(ctx context.Context, tokens *auth.TokenStore, apiURL string, logger *log.Entry) (string, error) {
	stored, err := tokens.LoadToken(apiURL)
	if err != nil {
		logger.WithError(err).Warn("Failed to load stored token")
	}
	if stored != "" {
		return stored, nil
	}
	token, err := auth.NewDeviceCodeAuth(apiURL, logger).Authenticate(ctx)
	if err != nil {
		return "", err
	}
	err = tokens.SaveToken(apiURL, token)
	if err != nil {
		logger.WithError(err).Warn("Failed to save token (will need to re-authenticate next time)")
		return token, nil
	}
	fmt.Printf("✓ Token saved to: %s\n\n", tokens.GetTokenPath())
	return token, nil
}

func signedIn(ctx context.Context, apiURL string, tokens *auth.TokenStore, do func(token string) error) error {
	try := func() error {
		token, err := signIn(ctx, tokens, apiURL, log.WithField("app", "aircast-cli"))
		if err != nil {
			return err
		}
		return do(token)
	}
	err := try()
	if !signedOut(err) {
		return err
	}
	if err = tokens.DeleteToken(apiURL); err != nil {
		return err
	}
	return try()
}

func signedOut(err error) bool {
	return errors.Is(err, publish.ErrSignedOut) || api.IsAuthError(err)
}

func signOut(ctx context.Context, out io.Writer, apiURL string, tokens *auth.TokenStore) error {
	token, err := tokens.LoadToken(apiURL)
	if err != nil {
		return err
	}
	if token == "" {
		_, _ = fmt.Fprintf(out, "You are not signed in to %s\n", apiURL)
		return nil
	}
	refused := api.NewClient(apiURL, token).SignOut(ctx)
	if err = tokens.DeleteToken(apiURL); err != nil {
		return err
	}
	if refused != nil && !signedOut(refused) {
		return fmt.Errorf("this computer forgot the sign-in, but %s didn't cancel it: %w. To cancel it, run aircast-cli --logout-everywhere", apiURL, refused)
	}
	_, _ = fmt.Fprintf(out, "✓ Signed out of %s\n", apiURL)
	return nil
}

func signOutEverywhere(ctx context.Context, out io.Writer, apiURL string, tokens *auth.TokenStore) error {
	err := signedIn(ctx, apiURL, tokens, func(token string) error { return api.NewClient(apiURL, token).SignOutEverywhere(ctx) })
	if err != nil {
		return err
	}
	if err = tokens.DeleteToken(apiURL); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "✓ Signed aircast-cli out of %s on all your computers\n", apiURL)
	return nil
}
