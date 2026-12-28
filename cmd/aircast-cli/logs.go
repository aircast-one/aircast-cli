package main

import (
	"context"
	"flag"
	"fmt"

	"github.com/aircast-one/aircast-cli/internal/drone"
	"github.com/aircast-one/aircast-cli/internal/publish"
)

const logsUsage = `Show what an extension printed on a drone, and when it started and stopped.

usage: aircast-cli logs [--lines 200] aircast.local [@owner/name]

Without a name, it is the extension in this folder.

`

func runLogs(args []string) int {
	var lines *int
	return command{
		name: "logs", usage: logsUsage, atLeast: 1, atMost: 2, failed: "No logs",
		define: func(flags *flag.FlagSet) { lines = flags.Int("lines", 200, "How many of the last lines") },
		run: func(ctx context.Context, args []string) error {
			id := first(args[1:], "")
			if id == "" {
				m, err := publish.ReadManifest(".")
				if err != nil {
					return err
				}
				id = m.ID
			}
			printed, err := drone.Drone{Address: args[0]}.Logs(ctx, id, *lines)
			fmt.Print(printed)
			return err
		},
	}.start(args)
}
