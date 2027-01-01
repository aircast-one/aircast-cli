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
	words, err := parse(flags, args)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	} else if err != nil {
		return 2
	}
	if len(words) < c.atLeast || len(words) > c.atMost {
		flags.Usage()
		return 2
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := c.run(ctx, words); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "%s: %s\n", c.failed, err)
		return 1
	}
	return 0
}

func parse(flags *flag.FlagSet, args []string) ([]string, error) {
	if err := flags.Parse(args); err != nil || flags.NArg() == 0 {
		return nil, err
	}
	word, rest := flags.Arg(0), flags.Args()[1:]
	words, err := parse(flags, rest)
	return append([]string{word}, words...), err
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
