package main

import (
	"fmt"
	"os"
	"slices"
)

const defaultAPI = "https://api.aircast.one"

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

const usage = `usage: aircast-cli <command>

Fly:
  connect [drone]         connect your ground station to a drone

Build an extension:
  create @username/name   make a new one
  run [address]           try it here with a simulated drone, or on yours
  logs address            see what it printed on the drone
  install @owner/name     add another extension it needs
  check                   see what the store would refuse
  publish                 put it in the Aircast store
  token name              publish from GitHub Actions, without a browser

Your account:
  login                   sign in
  logout                  sign out

aircast-cli <command> --help tells more.
`

var commands = map[string]func([]string) int{
	"connect": runConnect, "login": runLogin, "logout": runLogout,
	"create": runCreate, "install": runInstall, "run": runRun, "logs": runLogs, "check": runCheck, "publish": runPublish, "token": runToken,
}

func main() {
	os.Exit(start(os.Args[1:]))
}

func start(args []string) int {
	if len(args) == 0 || slices.Contains([]string{"help", "-h", "-help", "--help"}, args[0]) {
		fmt.Print(usage)
		return 0
	}
	if slices.Contains([]string{"version", "-version", "--version"}, args[0]) {
		fmt.Printf("aircast-cli version %s (commit: %s, built: %s)\n", version, commit, date)
		return 0
	}
	if run, known := commands[args[0]]; known {
		return run(args[1:])
	}
	_, _ = fmt.Fprintf(os.Stderr, "There is no command %q. See them all: aircast-cli --help\n", args[0])
	return 2
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
