package main

import (
	"context"
	"flag"
	"slices"
	"testing"
)

func TestOptionsWorkBeforeAndAfterTheName(t *testing.T) {
	for _, args := range [][]string{{"--tcp", ":1", "falcon"}, {"falcon", "--tcp", ":1"}} {
		var tcp *string
		var words []string
		code := command{
			name: "connect", atMost: 1,
			define: func(flags *flag.FlagSet) { tcp = flags.String("tcp", "", "") },
			run: func(_ context.Context, args []string) error {
				words = args
				return nil
			},
		}.start(args)
		if code != 0 || *tcp != ":1" || !slices.Equal(words, []string{"falcon"}) {
			t.Errorf("%q gave %d, %q, %q", args, code, *tcp, words)
		}
	}
}
