package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/aircast-one/aircast-cli/internal/auth"
	"github.com/aircast-one/aircast-cli/internal/publish"
	log "github.com/sirupsen/logrus"
)

const publishUsage = `Put an extension in the Aircast store. Everyone can install it at once.

usage: aircast-cli publish [--api address] [folder or zip]

Without a folder or zip, it sends the folder you are in. Set AIRCAST_TOKEN to publish
without a browser: aircast-cli token makes one.

`

func runPublish(args []string) int {
	var apiURL *string
	return command{
		name: "publish", usage: publishUsage, atMost: 1, failed: "Not sent",
		define: func(flags *flag.FlagSet) { apiURL = serverFlag(flags) },
		run: func(ctx context.Context, args []string) error {
			tokens, err := auth.NewTokenStore()
			if err != nil {
				return err
			}
			return publishFrom(ctx, os.Stdout, first(args, "."), *apiURL, tokens)
		},
	}.start(args)
}

func publishFrom(ctx context.Context, out io.Writer, source, apiURL string, tokens *auth.TokenStore) error {
	p, err := publish.Open(source)
	if err != nil {
		return err
	}
	list(out, p)
	if err = publish.NewStore(apiURL, "").Check(ctx, p); err != nil {
		return err
	}
	send := func(s publish.Store) error { return s.Send(ctx, p.Zip) }
	if token := os.Getenv(tokenVariable); token != "" {
		if err = send(publish.NewStore(apiURL, token)); errors.Is(err, publish.ErrSignedOut) {
			err = errTokenRefused
		}
	} else {
		err = signedIn(ctx, apiURL, tokens, send)
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "\n✓ %s %s is in the Aircast store. Drones can install it in a few minutes.\n", p.Manifest.ID, p.Manifest.Version)
	return nil
}

func signedIn(ctx context.Context, apiURL string, tokens *auth.TokenStore, do func(publish.Store) error) error {
	try := func() error {
		token, err := signIn(ctx, tokens, apiURL, log.WithField("app", "aircast-cli"))
		if err != nil {
			return err
		}
		return do(publish.NewStore(apiURL, token))
	}
	err := try()
	if !errors.Is(err, publish.ErrSignedOut) {
		return err
	}
	if err = tokens.DeleteToken(); err != nil {
		return err
	}
	return try()
}
