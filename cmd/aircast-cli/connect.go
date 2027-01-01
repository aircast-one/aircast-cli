package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/aircast-one/aircast-cli/internal/api"
	"github.com/aircast-one/aircast-cli/internal/auth"
	"github.com/aircast-one/aircast-cli/internal/cli"
	"github.com/aircast-one/aircast-cli/internal/ui"
	"github.com/joho/godotenv"
	log "github.com/sirupsen/logrus"
)

const connectUsage = `Connect QGroundControl, Mission Planner or MAVProxy to your drone over the internet.

usage: aircast-cli connect           the drone you used last, or choose one
       aircast-cli connect falcon    the drone with this name or ID

`

type link struct {
	tcp, udp string
	logLevel string
}

func runConnect(args []string) int {
	_ = godotenv.Load()
	var apiURL *string
	var to link
	return command{
		name: "connect", usage: connectUsage, atMost: 1, failed: "Not connected",
		define: func(flags *flag.FlagSet) {
			apiURL = serverFlag(flags)
			flags.StringVar(&to.tcp, "tcp", getEnv("AIRCAST_TCP_LISTEN", "127.0.0.1:5169"), "Where your ground station connects over TCP")
			flags.StringVar(&to.udp, "udp", getEnv("AIRCAST_UDP_LISTEN", ""), "Where your ground station connects over UDP, off when empty")
			flags.StringVar(&to.logLevel, "log-level", getEnv("LOG_LEVEL", "warn"), "How much to log: trace, debug, info, warn or error")
		},
		run: func(ctx context.Context, args []string) error {
			level, err := log.ParseLevel(to.logLevel)
			if err != nil {
				return err
			}
			log.SetLevel(level)
			a, err := accountAt(*apiURL)
			if err != nil {
				return err
			}
			lastUsed, err := auth.NewConfigStore()
			if err != nil {
				return err
			}
			return a.connect(ctx, os.Stdout, first(args, ""), to, lastUsed)
		},
	}.start(args)
}

func (a account) connect(ctx context.Context, out io.Writer, wanted string, to link, lastUsed *auth.ConfigStore) error {
	token, drones, err := a.drones(ctx)
	if err != nil {
		return err
	}
	last, err := lastUsed.GetLastDevice()
	if err != nil {
		log.WithError(err).Warn("Failed to load last device from config")
	}
	drone, err := chooseDrone(drones, wanted, last)
	if err != nil {
		return err
	}
	bridge, err := cli.New(&cli.Config{
		WebSocketURL: buildWebSocketURL(a.server, drone.ID),
		AuthToken:    token,
		TCPAddress:   to.tcp,
		UDPAddress:   to.udp,
		Say:          func(line string) { _, _ = fmt.Fprintln(out, line) },
	})
	if err != nil {
		return err
	}
	defer func() { _ = bridge.Stop() }()
	_, _ = fmt.Fprintf(out, "Connecting to %s\n", drone.Name)
	if err = bridge.Start(); err != nil {
		return err
	}
	if err = lastUsed.SaveLastDevice(drone.ID); err != nil {
		log.WithError(err).Warn("Failed to save last device to config")
	}
	_, _ = fmt.Fprint(out, groundStationHelp(to))
	select {
	case <-ctx.Done():
		return nil
	case err = <-bridge.Failed():
		return err
	}
}

func groundStationHelp(to link) string {
	help := fmt.Sprintf("\nIn your ground station, add a TCP connection to %s\n", to.tcp)
	if to.udp != "" {
		help += fmt.Sprintf("or send UDP to %s\n", to.udp)
	}
	return help + "Keep this open while you fly. Ctrl+C disconnects.\n\n"
}

func chooseDrone(drones []api.Device, wanted, last string) (api.Device, error) {
	if len(drones) == 0 {
		return api.Device{}, fmt.Errorf("you have no drones yet. Add one in your Aircast account")
	}
	if wanted == "" {
		for _, d := range drones {
			if d.ID == last && d.IsOnline {
				return d, nil
			}
		}
		picked, err := ui.PickDevice(drones)
		if err != nil {
			return api.Device{}, err
		}
		return *picked, nil
	}
	var found []api.Device
	names := make([]string, 0, len(drones))
	for _, d := range drones {
		if strings.EqualFold(d.ID, wanted) {
			return d, nil
		}
		if strings.EqualFold(d.Name, wanted) {
			found = append(found, d)
		}
		names = append(names, d.Name)
	}
	switch len(found) {
	case 0:
		return api.Device{}, fmt.Errorf("you have no drone named %s. Yours: %s", wanted, strings.Join(names, ", "))
	case 1:
		return found[0], nil
	}
	return api.Device{}, fmt.Errorf("%d drones are named %s. Use the ID of one: %s or %s", len(found), wanted, found[0].ID, found[1].ID)
}

func buildWebSocketURL(apiURL, deviceID string) string {
	return "ws" + strings.TrimPrefix(strings.TrimRight(apiURL, "/"), "http") + "/v1/mavlink/web/" + deviceID + "/ws"
}
