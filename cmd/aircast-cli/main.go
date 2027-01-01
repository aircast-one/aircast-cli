package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/aircast-one/aircast-cli/internal/api"
	"github.com/aircast-one/aircast-cli/internal/auth"
	"github.com/aircast-one/aircast-cli/internal/cli"
	"github.com/aircast-one/aircast-cli/internal/ui"
	"github.com/joho/godotenv"
	log "github.com/sirupsen/logrus"
)

const defaultAPI = "https://api.aircast.one"

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

const usage = `usage: aircast-cli <command>

Build an extension:
  create @username/name   make a new one
  run [address]           try it here with a simulated drone, or on yours
  logs address            see what it printed on the drone
  install @owner/name     add another extension it needs
  check                   see what the store would refuse
  publish                 put it in the Aircast store
  token name              publish from GitHub Actions, without a browser

aircast-cli <command> --help tells more.

Without a command, it connects your ground station to a drone:
`

var commands = map[string]func([]string) int{
	"create": runCreate, "install": runInstall, "run": runRun, "logs": runLogs, "check": runCheck, "publish": runPublish, "token": runToken,
}

func main() {
	if len(os.Args) > 1 {
		if run, known := commands[os.Args[1]]; known {
			os.Exit(run(os.Args[2:]))
		}
	}
	if unknownCommand(os.Args[1:]) {
		_, _ = fmt.Fprintf(os.Stderr, "There is no command %q. See them all: aircast-cli --help\n", os.Args[1])
		os.Exit(2)
	}

	_ = godotenv.Load()

	var (
		deviceID    = flag.String("device", "", "Device ID to connect to (optional - will prompt to select)")
		apiURL      = flag.String("api", getEnv("AIRCAST_API_URL", defaultAPI), "API base URL")
		tcpListen   = flag.String("tcp", getEnv("AIRCAST_TCP_LISTEN", "127.0.0.1:5169"), "TCP listen address for MAVLink clients")
		udpListen   = flag.String("udp", getEnv("AIRCAST_UDP_LISTEN", ""), "UDP listen address for MAVLink clients (optional)")
		doLogin     = flag.Bool("login", false, "Sign out, then sign in again")
		doLogout    = flag.Bool("logout", false, "Sign this computer out")
		logoutAll   = flag.Bool("logout-everywhere", false, "Sign aircast-cli out on all your computers")
		logLevel    = flag.String("log-level", getEnv("LOG_LEVEL", "info"), "Log level (trace, debug, info, warn, error)")
		showVersion = flag.Bool("version", false, "Show version information")
	)

	flag.Usage = func() {
		_, _ = fmt.Fprint(flag.CommandLine.Output(), usage)
		flag.PrintDefaults()
	}
	flag.Parse()

	if *showVersion {
		fmt.Printf("aircast-cli version %s (commit: %s, built: %s)\n", version, commit, date)
		os.Exit(0)
	}

	level, err := log.ParseLevel(*logLevel)
	if err != nil {
		log.WithError(err).Fatal("Invalid log level")
	}
	log.SetLevel(level)
	log.SetFormatter(&log.TextFormatter{
		FullTimestamp: true,
	})

	logger := log.WithField("app", "aircast-cli")

	tokenStore, err := auth.NewTokenStore()
	if err != nil {
		logger.WithError(err).Fatal("Failed to initialize token store")
	}

	configStore, err := auth.NewConfigStore()
	if err != nil {
		logger.WithError(err).Fatal("Failed to initialize config store")
	}

	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	if *doLogout || *logoutAll {
		leave := signOut
		if *logoutAll {
			leave = signOutEverywhere
		}
		if err := leave(ctx, os.Stdout, *apiURL, tokenStore); err != nil {
			logger.WithError(err).Fatal("Failed to sign out")
		}
		return
	}

	if *doLogin {
		logger.Info("Forcing re-authentication")
		if err := signOut(ctx, os.Stdout, *apiURL, tokenStore); err != nil {
			logger.WithError(err).Warn("Failed to sign out")
		}
	}

	accessToken, devices, err := findDevices(ctx, *apiURL, tokenStore)
	if err != nil {
		logger.WithError(err).Fatal("Failed to fetch devices")
	}

	selectedDeviceID := *deviceID

	if selectedDeviceID == "" {
		lastDeviceID, err := configStore.GetLastDevice()
		if err != nil {
			logger.WithError(err).Warn("Failed to load last device from config")
		}

		if lastDeviceID != "" {
			for _, device := range devices {
				if device.ID == lastDeviceID {
					if device.IsOnline {
						selectedDeviceID = lastDeviceID
						fmt.Printf("✓ Auto-connecting to last device: %s\n\n", device.Name)
						logger.WithField("device_id", lastDeviceID).Debug("Auto-selected last device")
					} else {
						fmt.Printf("⚠ Last device (%s) is offline, please select a device\n\n", device.Name)
						logger.WithField("device_id", lastDeviceID).Warn("Last device is offline")
					}
					break
				}
			}
		}

		if selectedDeviceID == "" {
			selectedDevice, err := ui.PickDevice(devices)
			if err != nil {
				logger.WithError(err).Fatal("Failed to select device")
			}

			selectedDeviceID = selectedDevice.ID
		}

		if err := configStore.SaveLastDevice(selectedDeviceID); err != nil {
			logger.WithError(err).Warn("Failed to save last device to config")
		}
	}

	wsURL := buildWebSocketURL(*apiURL, selectedDeviceID)

	config := &cli.Config{
		WebSocketURL: wsURL,
		AuthToken:    accessToken,
		TCPAddress:   *tcpListen,
		UDPAddress:   *udpListen,
		Logger:       logger,
	}

	b, err := cli.New(config)
	if err != nil {
		logger.WithError(err).Fatal("Failed to create bridge")
	}

	if err := b.Start(); err != nil {
		logger.WithError(err).Fatal("Failed to start bridge")
	}

	fmt.Println("╔═══════════════════════════════════════════════════════════════╗")
	fmt.Println("║          🚀 MAVLink Bridge Running                           ║")
	fmt.Println("╚═══════════════════════════════════════════════════════════════╝")
	fmt.Println()
	fmt.Printf("  📡 Device:     %s\n", selectedDeviceID)
	fmt.Printf("  🔌 TCP Port:   %s\n", *tcpListen)
	if *udpListen != "" {
		fmt.Printf("  🔌 UDP Port:   %s\n", *udpListen)
	}
	fmt.Println()
	fmt.Println("  🛩️  Connect your ground control station to:")
	fmt.Printf("     tcp://%s\n", *tcpListen)
	if *udpListen != "" {
		fmt.Printf("     udp://%s\n", *udpListen)
	}
	fmt.Println()
	fmt.Println("  💡 Waiting for device MAVLink proxy to start...")
	fmt.Println("  ⏹️  Press Ctrl+C to stop")
	fmt.Println()

	logger.WithFields(log.Fields{
		"websocket": wsURL,
		"tcp":       *tcpListen,
		"udp":       *udpListen,
	}).Info("Bridge started")

	<-ctx.Done()

	fmt.Println()
	logger.Info("Shutting down...")
	if err := b.Stop(); err != nil {
		logger.WithError(err).Error("Error during shutdown")
	}
	fmt.Println("✓ Bridge stopped")
}

func findDevices(ctx context.Context, apiURL string, tokens *auth.TokenStore) (string, []api.Device, error) {
	var signedInWith string
	var devices []api.Device
	err := signedIn(ctx, apiURL, tokens, func(token string) (err error) {
		signedInWith = token
		devices, err = api.NewClient(apiURL, token).GetDevices(ctx)
		return err
	})
	return signedInWith, devices, err
}

func unknownCommand(args []string) bool {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return false
	}
	_, known := commands[args[0]]
	return !known
}

func buildWebSocketURL(apiURL, deviceID string) string {
	wsURL := fmt.Sprintf("%s/v1/mavlink/web/%s/ws", apiURL, deviceID)

	if len(wsURL) >= 7 && wsURL[:7] == "http://" {
		return "ws://" + wsURL[7:]
	} else if len(wsURL) >= 8 && wsURL[:8] == "https://" {
		return "wss://" + wsURL[8:]
	}

	return wsURL
}

func getEnv(key, defaultValue string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return defaultValue
}
