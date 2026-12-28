package main

import (
	"fmt"
	"os"
	"strings"

	"github.com/pavliha/aircast/aircast-cli/internal/scaffold"
)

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
	fmt.Printf("✓ Made %s in %s\n\nNext:\n  cd %s\n  aircast-cli install @aircast/siyi   add an extension yours needs, if any\n  aircast-cli publish                 put it in the Aircast store\n", args[0], folder, folder)
	return 0
}
