package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/aircast-one/aircast-cli/internal/scaffold"
)

const made = `✓ Made %s in %s

Next:
  cd %s
  aircast-cli run                 try it on this computer, with a simulated drone
  aircast-cli run aircast.local   put it on your drone
  aircast-cli publish             put it in the Aircast store

Building with an AI? Open this folder in it and say what you want. AGENTS.md tells it the rest.
`

func runCreate(args []string) int {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		_, _ = fmt.Fprint(os.Stderr, "Make a new extension in a new folder.\n\nusage: aircast-cli create @your-username/its-name\n")
		return 2
	}
	folder, err := scaffold.Create(args[0])
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Not made: %s\n", err)
		return 1
	}
	fmt.Printf(made, args[0], folder, folder)
	return 0
}
