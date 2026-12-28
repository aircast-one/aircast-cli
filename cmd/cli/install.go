package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/pavliha/aircast/aircast-cli/internal/publish"
)

const installUsage = `Add extensions that yours can't work without. A drone installs them together with yours.

usage: aircast-cli install [--api address] @owner/name ...

`

func runInstall(args []string) int {
	flags := flag.NewFlagSet("install", flag.ContinueOnError)
	apiURL := flags.String("api", getEnv("AIRCAST_API_URL", defaultAPI), "Aircast server")
	flags.Usage = func() {
		_, _ = fmt.Fprint(flags.Output(), installUsage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}
	if flags.NArg() == 0 {
		flags.Usage()
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := install(ctx, os.Stdout, *apiURL, flags.Args()); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Not added: %s\n", err)
		return 1
	}
	return 0
}

func install(ctx context.Context, out io.Writer, apiURL string, ids []string) error {
	store := publish.NewStore(apiURL, "")
	found := make([]publish.Extension, len(ids))
	for n, id := range ids {
		e, err := store.Find(ctx, id)
		if err != nil {
			return err
		}
		found[n] = e
	}
	if err := publish.Depend(found...); err != nil {
		return err
	}
	for _, e := range found {
		_, _ = fmt.Fprintf(out, "✓ Added %s (%s), version %s or newer\n", e.Name, e.ID, e.Version)
	}
	return nil
}
