package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"math"
	"os"

	"github.com/aircast-one/aircast-cli/internal/publish"
)

const installUsage = `Add extensions that yours can't work without. A drone installs them together with yours.

usage: aircast-cli install [--api address] @owner/name ...

`

func runInstall(args []string) int {
	var apiURL *string
	return command{
		name: "install", usage: installUsage, atLeast: 1, atMost: math.MaxInt, failed: "Not added",
		define: func(flags *flag.FlagSet) { apiURL = serverFlag(flags) },
		run: func(ctx context.Context, ids []string) error {
			return install(ctx, os.Stdout, *apiURL, ids)
		},
	}.start(args)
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
