package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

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
	fmt.Printf("✓ Made %s in %s\n\nNext:\n  cd %s\n  aircast-cli install pyserial   add a Python library, if you need one\n  aircast-cli publish            send it to the Aircast store\n", args[0], folder, folder)
	return 0
}

func runInstall(args []string) int {
	if len(args) > 0 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Print("Put Python libraries in the lib folder, built for the drone.\n\nusage: aircast-cli install [library ...]\n\nWithout a library, it installs everything in requirements.txt.\n")
		return 0
	}
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	if err := scaffold.Install(ctx, os.Stdout, args); err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "Not installed: %s\n", err)
		return 1
	}
	fmt.Println("✓ The libraries are in lib, built for the drone")
	return 0
}
