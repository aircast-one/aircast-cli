package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/aircast-one/aircast-cli/internal/drone"
	"github.com/aircast-one/aircast-cli/internal/publish"
	"github.com/aircast-one/aircast-cli/internal/simulator"
)

const (
	runUsage = `Run the extension in this folder.

usage: aircast-cli run                 on this computer, with a simulated drone
       aircast-cli run aircast.local   on your drone, at this address

`
	simulatorAddress = "127.0.0.1:8780"
	mavlinkAddress   = "127.0.0.1:14550"
	stateFolder      = ".state"
	linesAfterCrash  = 40
	changeEvery      = 500 * time.Millisecond
	lookEvery        = 3 * time.Second
	stopWithin       = 3 * time.Second
)

func runRun(args []string) int {
	return command{
		name: "run", usage: runUsage, atMost: 1, failed: "Not running",
		run: func(ctx context.Context, args []string) error {
			if len(args) == 0 {
				return simulate(ctx, os.Stdout, ".")
			}
			return deploy(ctx, os.Stdout, ".", drone.Drone{Address: args[0], Pause: lookEvery})
		},
	}.start(args)
}

func deploy(ctx context.Context, out io.Writer, folder string, d drone.Drone) error {
	p, err := publish.Open(folder)
	if err != nil {
		return err
	}
	u, err := d.Upload(ctx, p.Zip)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(out, "Installing %s %s on %s. It can:\n", u.Name, u.Version, d.Address)
	for _, what := range u.Permissions {
		_, _ = fmt.Fprintf(out, "  - %s\n", what)
	}
	e, err := d.Install(ctx, u)
	if err != nil {
		return err
	}
	if e.State != drone.Running {
		printed, _ := d.Logs(ctx, e.ID, linesAfterCrash)
		_, _ = fmt.Fprintf(out, "\n%s\n", strings.TrimSpace(printed))
		return fmt.Errorf("it is installed but %s. %s", e.State, e.Error)
	}
	_, _ = fmt.Fprintf(out, "\n✓ Running: %s/extensions/%s/settings\n", d.URL(), e.ID)
	if p.Manifest.Port != 0 {
		host, _, _ := strings.Cut(strings.TrimPrefix(d.URL(), "http://"), ":")
		_, _ = fmt.Fprintf(out, "  Its page: http://%s:%d\n", host, p.Manifest.Port)
	}
	_, _ = fmt.Fprintf(out, "  What it prints: aircast-cli logs %s\n", d.Address)
	return nil
}

func simulate(ctx context.Context, out io.Writer, folder string) error {
	m, err := publish.ReadManifest(folder)
	if err != nil {
		return err
	}
	if folder, err = filepath.Abs(folder); err != nil {
		return err
	}
	state := filepath.Join(folder, stateFolder)
	if err = os.MkdirAll(state, 0o755); err != nil {
		return err
	}
	runtime, err := os.MkdirTemp("", "aircast")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(runtime) }()
	listener, err := net.Listen("tcp", simulatorAddress)
	if err != nil {
		listener, err = net.Listen("tcp", "127.0.0.1:0")
	}
	if err != nil {
		return err
	}
	extension := simulator.Extension{ID: m.ID, Name: m.Name, Version: m.Version, Socket: filepath.Join(runtime, "api.sock"), MayAskAPI: m.MayAskDrone()}
	server := &http.Server{Handler: simulator.New(extension, changeEvery).Handler(), ReadHeaderTimeout: stopWithin}
	go func() { _ = server.Serve(listener) }()
	defer func() { _ = server.Close() }()
	address := "http://" + listener.Addr().String()

	_, _ = fmt.Fprintf(out, "Simulated drone: %s\n  Change it: curl -X PUT %s/simulator/vehicle -d '{\"batteryPct\": 15}'\n", address, address)
	if m.Port != 0 {
		_, _ = fmt.Fprintf(out, "Its page: http://localhost:%d\n", m.Port)
	} else {
		_, _ = fmt.Fprintf(out, "Its page: curl %s/api/v1/extensions/%s/page\n", address, m.ID)
	}
	if pilot, listenErr := net.ListenPacket("udp", mavlinkAddress); listenErr != nil {
		_, _ = fmt.Fprintf(out, "Messages to the pilot don't show here: another program uses %s\n", mavlinkAddress)
	} else {
		defer func() { _ = pilot.Close() }()
		go simulator.ShowPilot(pilot, out)
	}
	_, _ = fmt.Fprintf(out, "Ctrl+C stops it.\n\n$ %s\n", strings.Join(m.Run, " "))

	program := m.Run[0]
	if !slices.Contains(publish.Interpreters, program) {
		program = filepath.Join(folder, program)
	}
	cmd := exec.CommandContext(ctx, program, m.Run[1:]...)
	cmd.Dir, cmd.Stdout, cmd.Stderr, cmd.WaitDelay = folder, out, out, stopWithin
	cmd.Env = append(os.Environ(), "AIRCASTD_API="+address, "STATE_DIRECTORY="+state, "RUNTIME_DIRECTORY="+runtime, "PYTHONUNBUFFERED=1")
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	err = cmd.Run()
	var stopped *exec.ExitError
	switch {
	case ctx.Err() != nil:
		return nil
	case errors.As(err, &stopped):
		return fmt.Errorf("the program stopped: %w", err)
	case err != nil:
		return fmt.Errorf("%s doesn't start here. A program built for the drone runs only there: aircast-cli run aircast.local (%w)", m.Run[0], err)
	}
	return errors.New("the program ended by itself. On a drone it would start again after 5 seconds, so keep it running")
}
