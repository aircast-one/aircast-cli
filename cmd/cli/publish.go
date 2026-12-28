package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/pavliha/aircast/aircast-cli/internal/auth"
	"github.com/pavliha/aircast/aircast-cli/internal/publish"
	log "github.com/sirupsen/logrus"
)

const publishUsage = `Put an extension in the Aircast store. Everyone can install it at once.

usage: aircast-cli publish [--check] [--api address] [folder or zip]

Without a folder or zip, it sends the folder you are in.

`

func runPublish(args []string) int {
	flags := flag.NewFlagSet("publish", flag.ContinueOnError)
	apiURL := flags.String("api", getEnv("AIRCAST_API_URL", defaultAPI), "Aircast server")
	check := flags.Bool("check", false, "Pack and list the files, and send nothing")
	flags.Usage = func() {
		_, _ = fmt.Fprint(flags.Output(), publishUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() > 1 {
		flags.Usage()
		return 2
	}
	source := "."
	if flags.NArg() == 1 {
		source = flags.Arg(0)
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	tokens, err := auth.NewTokenStore()
	if err == nil {
		err = publishFrom(ctx, os.Stdout, source, *apiURL, *check, tokens)
	}
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Not sent: %s\n", err)
		return 1
	}
	return 0
}

func publishFrom(ctx context.Context, out io.Writer, source, apiURL string, check bool, tokens *auth.TokenStore) error {
	p, err := publish.Open(source)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "%s %s, %d files, %d KB:\n  %s\n", p.ID, p.Version, len(p.Files), (len(p.Zip)+1023)/1024, strings.Join(p.Files, "\n  "))
	if check {
		return nil
	}
	if err = send(ctx, p.Zip, apiURL, tokens); errors.Is(err, publish.ErrSignedOut) {
		if err = tokens.DeleteToken(); err == nil {
			err = send(ctx, p.Zip, apiURL, tokens)
		}
	}
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "\n✓ %s %s is in the Aircast store. Drones can install it in a few minutes.\n", p.ID, p.Version)
	return nil
}

func send(ctx context.Context, archive []byte, apiURL string, tokens *auth.TokenStore) error {
	token, err := signIn(ctx, tokens, apiURL, log.WithField("app", "aircast-cli"))
	if err != nil {
		return err
	}
	return publish.NewStore(apiURL, token).Send(ctx, archive)
}
