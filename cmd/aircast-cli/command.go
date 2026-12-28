package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"syscall"
)

type command struct {
	name    string
	usage   string
	atLeast int
	atMost  int
	failed  string
	define  func(*flag.FlagSet)
	run     func(ctx context.Context, args []string) error
}

func (c command) start(args []string) int {
	flags := flag.NewFlagSet(c.name, flag.ContinueOnError)
	if c.define != nil {
		c.define(flags)
	}
	flags.Usage = func() {
		_, _ = fmt.Fprint(flags.Output(), c.usage)
		flags.PrintDefaults()
	}
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if flags.NArg() < c.atLeast || flags.NArg() > c.atMost {
		flags.Usage()
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := c.run(ctx, flags.Args()); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "%s: %s\n", c.failed, err)
		return 1
	}
	return 0
}

func serverFlag(flags *flag.FlagSet) *string {
	return flags.String("api", getEnv("AIRCAST_API_URL", defaultAPI), "Aircast server")
}

func first(args []string, otherwise string) string {
	if len(args) == 0 {
		return otherwise
	}
	return args[0]
}
