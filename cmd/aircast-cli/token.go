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
)

const (
	tokenVariable = "AIRCAST_TOKEN"
	tokenUsage    = `Make a token that publishes your extensions without a browser, for GitHub Actions and scripts.

usage: aircast-cli token              list your tokens
       aircast-cli token github       make one named github
       aircast-cli token -revoke github

Set it as AIRCAST_TOKEN where you run aircast-cli publish. It can only publish.

`
)

var errTokenRefused = errors.New(tokenVariable + " was refused. It is mistyped or revoked, so make another one with aircast-cli token")

func runToken(args []string) int {
	var apiURL *string
	var revoke *bool
	return command{
		name: "token", usage: tokenUsage, atMost: 1, failed: "Not done",
		define: func(flags *flag.FlagSet) {
			apiURL = serverFlag(flags)
			revoke = flags.Bool("revoke", false, "Stop the token with this name")
		},
		run: func(ctx context.Context, args []string) error {
			tokens, err := auth.NewTokenStore()
			if err != nil {
				return err
			}
			return manageTokens(ctx, os.Stdout, first(args, ""), *revoke, *apiURL, tokens)
		},
	}.start(args)
}

func manageTokens(ctx context.Context, out io.Writer, name string, revoke bool, apiURL string, tokens *auth.TokenStore) error {
	if revoke && name == "" {
		return errors.New("say which token to revoke")
	}
	return signedIn(ctx, apiURL, tokens, func(token string) error {
		s := publish.NewStore(apiURL, token)
		switch {
		case revoke:
			if err := s.RevokeToken(ctx, name); err != nil {
				return err
			}
			_, _ = fmt.Fprintf(out, "✓ %s can't publish anymore\n", name)
			return nil
		case name != "":
			token, err := s.CreateToken(ctx, name)
			if err != nil {
				return err
			}
			_, _ = fmt.Fprintf(out, "Copy it now, it isn't shown again. Set it as %s:\n\n%s\n", tokenVariable, token)
			return nil
		}
		found, err := s.Tokens(ctx)
		if err != nil {
			return err
		}
		if len(found) == 0 {
			_, _ = fmt.Fprintln(out, "You have no tokens. Make one: aircast-cli token github")
		}
		for _, t := range found {
			_, _ = fmt.Fprintf(out, "%s, made %s\n", t.Name, t.CreatedAt.Format("2 January 2006"))
		}
		return nil
	})
}
