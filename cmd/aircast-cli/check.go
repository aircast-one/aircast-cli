package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/aircast-one/aircast-cli/internal/publish"
)

const checkUsage = `Ask the store for everything it would refuse. It publishes nothing and needs no account.

usage: aircast-cli check [--api address] [folder or zip]

Without a folder or zip, it checks the folder you are in.

`

func runCheck(args []string) int {
	var apiURL *string
	return command{
		name: "check", usage: checkUsage, atMost: 1, failed: "Not ready",
		define: func(flags *flag.FlagSet) { apiURL = serverFlag(flags) },
		run: func(ctx context.Context, args []string) error {
			return check(ctx, os.Stdout, first(args, "."), *apiURL)
		},
	}.start(args)
}

func check(ctx context.Context, out io.Writer, source, apiURL string) error {
	p, err := publish.Open(source)
	if err != nil {
		return err
	}
	list(out, p)
	if err = publish.NewStore(apiURL, "").Check(ctx, p); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "\n✓ Ready to publish\n")
	return nil
}

func list(out io.Writer, p publish.Package) {
	_, _ = fmt.Fprintf(out, "%s %s, %d files, %d KB:\n  %s\n", p.Manifest.ID, p.Manifest.Version, len(p.Files), (len(p.Zip)+1023)/1024, strings.Join(p.Files, "\n  "))
}
