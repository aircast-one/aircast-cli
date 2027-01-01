package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"

	"github.com/aircast-one/aircast-cli/internal/api"
	"github.com/aircast-one/aircast-cli/internal/auth"
	"github.com/aircast-one/aircast-cli/internal/publish"
	"github.com/joho/godotenv"
	log "github.com/sirupsen/logrus"
)

const (
	loginUsage = `Sign in to Aircast in your browser. Other commands ask for it when they need it.

usage: aircast-cli login

`
	logoutUsage = `Sign this computer out of Aircast.

usage: aircast-cli logout
       aircast-cli logout --everywhere   lost a computer? This signs out all of them

`
)

type account struct {
	server string
	tokens *auth.TokenStore
	browse func(link string) error
}

func accountAt(server string) (account, error) {
	tokens, err := auth.NewTokenStore()
	return account{server: server, tokens: tokens, browse: auth.OpenBrowser}, err
}

func runLogin(args []string) int {
	_ = godotenv.Load()
	var apiURL *string
	return command{
		name: "login", usage: loginUsage, failed: "Not signed in",
		define: func(flags *flag.FlagSet) { apiURL = serverFlag(flags) },
		run: func(ctx context.Context, _ []string) error {
			a, err := accountAt(*apiURL)
			if err != nil {
				return err
			}
			return a.login(ctx, os.Stdout)
		},
	}.start(args)
}

func runLogout(args []string) int {
	_ = godotenv.Load()
	var apiURL *string
	var everywhere *bool
	return command{
		name: "logout", usage: logoutUsage, failed: "Not signed out",
		define: func(flags *flag.FlagSet) {
			apiURL = serverFlag(flags)
			everywhere = flags.Bool("everywhere", false, "Sign aircast-cli out on all your computers")
		},
		run: func(ctx context.Context, _ []string) error {
			a, err := accountAt(*apiURL)
			if err != nil {
				return err
			}
			if *everywhere {
				return a.signOutEverywhere(ctx, os.Stdout)
			}
			return a.signOut(ctx, os.Stdout)
		},
	}.start(args)
}

func (a account) login(ctx context.Context, out io.Writer) error {
	if _, _, err := a.drones(ctx); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "✓ Signed in to %s\n", a.server)
	return nil
}

func (a account) signIn(ctx context.Context) (string, error) {
	stored, err := a.tokens.LoadToken(a.server)
	if err != nil {
		log.WithError(err).Warn("Failed to load stored token")
	}
	if stored != "" {
		return stored, nil
	}
	token, err := auth.NewDeviceCodeAuth(a.server, a.browse, nil).Authenticate(ctx)
	if err != nil {
		return "", err
	}
	if err = a.tokens.SaveToken(a.server, token); err != nil {
		log.WithError(err).Warn("Failed to save token (will need to re-authenticate next time)")
	}
	return token, nil
}

func (a account) signedIn(ctx context.Context, do func(token string) error) error {
	try := func() error {
		token, err := a.signIn(ctx)
		if err != nil {
			return err
		}
		return do(token)
	}
	err := try()
	if !signedOut(err) {
		return err
	}
	if err = a.tokens.DeleteToken(a.server); err != nil {
		return err
	}
	return try()
}

func (a account) drones(ctx context.Context) (string, []api.Device, error) {
	var signedInWith string
	var devices []api.Device
	err := a.signedIn(ctx, func(token string) (err error) {
		signedInWith = token
		devices, err = api.NewClient(a.server, token).GetDevices(ctx)
		return err
	})
	return signedInWith, devices, err
}

func signedOut(err error) bool {
	return errors.Is(err, publish.ErrSignedOut) || api.IsAuthError(err)
}

func (a account) signOut(ctx context.Context, out io.Writer) error {
	token, err := a.tokens.LoadToken(a.server)
	if err != nil {
		return err
	}
	if token == "" {
		_, _ = fmt.Fprintf(out, "You are not signed in to %s\n", a.server)
		return nil
	}
	refused := api.NewClient(a.server, token).SignOut(ctx)
	if err = a.tokens.DeleteToken(a.server); err != nil {
		return err
	}
	if refused != nil && !signedOut(refused) {
		return fmt.Errorf("this computer forgot the sign-in, but %s didn't cancel it: %w. To cancel it, run aircast-cli logout --everywhere", a.server, refused)
	}
	_, _ = fmt.Fprintf(out, "✓ Signed out of %s\n", a.server)
	return nil
}

func (a account) signOutEverywhere(ctx context.Context, out io.Writer) error {
	err := a.signedIn(ctx, func(token string) error { return api.NewClient(a.server, token).SignOutEverywhere(ctx) })
	if err != nil {
		return err
	}
	if err = a.tokens.DeleteToken(a.server); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "✓ Signed aircast-cli out of %s on all your computers\n", a.server)
	return nil
}
