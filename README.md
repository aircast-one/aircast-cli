# Aircast CLI

Build extensions for Aircast drones, by hand or with an AI: see [Make an extension](#make-an-extension).

It also allows traditional MAVLink ground control stations (QGroundControl, Mission Planner, MAVProxy) to connect to the Aircast WebSocket MAVLink proxy via TCP or UDP.

## Overview

The Aircast API uses WebSocket for MAVLink communication, but most ground control software expects TCP or UDP connections. This bridge solves that problem by:

1. Connecting to the Aircast API WebSocket endpoint
2. Listening for TCP/UDP connections from MAVLink clients
3. Forwarding MAVLink messages bidirectionally

```
[QGroundControl] ←→ TCP ←→ [aircast-cli] ←→ WebSocket ←→ [Aircast API] ←→ [Device]
```

## Installation

macOS and Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/aircast-one/aircast-cli/master/install.sh | sh
```

It downloads the newest release for your computer, checks it, and puts `aircast-cli` in `~/.local/bin`.

Windows: download the zip from [Releases](https://github.com/aircast-one/aircast-cli/releases) and put `aircast-cli.exe` in a folder on your PATH.

With Go:

```bash
go install github.com/aircast-one/aircast-cli/cmd/aircast-cli@latest
```

## Usage

### First Time - Dead Simple!

Just run with your device ID - authentication happens automatically:

```bash
aircast-cli --device 35f0f949-c3ca-479e-9b9f-f3f168c50244
```

You'll see:
```
Authentication required...

╔═══════════════════════════════════════════════════════════════╗
║                   Aircast Authentication                      ║
╚═══════════════════════════════════════════════════════════════╝

To authenticate aircast-cli, visit this URL:

  https://app.aircast.one/activate?user_code=ABCD-EFGH

Code expires in 15 minutes.

Waiting for authorization...
```

Open the URL, approve, and you're done! You stay signed in until you haven't used aircast-cli for 90 days, and sign in again at least once a year.

### Subsequent Runs

Same command - uses saved token automatically:

```bash
aircast-cli --device 35f0f949-c3ca-479e-9b9f-f3f168c50244
```

### Custom TCP/UDP Ports

```bash
aircast-cli \
  --device 35f0f949-c3ca-479e-9b9f-f3f168c50244 \
  --tcp 127.0.0.1:14551 \
  --udp 127.0.0.1:14552
```

### Local Development

```bash
aircast-cli \
  --device 35f0f949-c3ca-479e-9b9f-f3f168c50244 \
  --api http://localhost:3333
```

### Command Line Options

- `--device <id>` - Device ID to connect to (asks when left out)
- `--api <url>` - API base URL (default: https://api.aircast.one)
- `--tcp <address>` - TCP listen address (default: 127.0.0.1:5169)
- `--udp <address>` - UDP listen address (optional)
- `--login` - Sign out, then sign in again
- `--logout` - Sign this computer out
- `--logout-everywhere` - Sign aircast-cli out on all your computers
- `--log-level <level>` - Log level: trace, debug, info, warn, error (default: info)
- `--version` - Show version information

### Managing Authentication

```bash
# Sign in again
aircast-cli --device YOUR_DEVICE_ID --login

# Sign this computer out
aircast-cli --logout

# Lost a computer? Sign aircast-cli out on all of them
aircast-cli --logout-everywhere

# Where the sign-ins are, one for each server
~/.aircast/token.json
```

## Make an extension

```bash
aircast-cli create @jane/hello-drone
cd hello-drone
aircast-cli run
```

`create` makes a folder with a small working extension in Python. Use your Aircast username in place of `jane`. An extension can be written in any language: change `run` in `extension.json` to start your own program, [built for the drone](#programs-you-build).

| Command | What it does |
| --- | --- |
| `aircast-cli run` | Starts the extension on your computer with a simulated drone |
| `aircast-cli run aircast.local` | Installs it on your drone, and prints its log if it crashes |
| `aircast-cli logs aircast.local` | Shows what it printed on the drone |
| `aircast-cli install @aircast/siyi` | Adds another extension yours can't work without |
| `aircast-cli check` | Asks the store for everything it would refuse, and publishes nothing |
| `aircast-cli publish` | Puts it in the Aircast store |
| `aircast-cli token github` | Makes a token to publish from GitHub Actions |

### With an AI

Open the folder in Claude Code, Codex, Cursor or another assistant and say what you want, like "warn me when the battery is below 30%". `AGENTS.md` in the folder tells it how extensions work, what it can ask the drone, and how to try its own changes. That file stays out of the published zip.

### The simulated drone

It flies a 3-minute loop, and the battery goes down. Give it any value to see what your extension does:

```bash
curl -X PUT http://127.0.0.1:8780/simulator/vehicle -d '{"batteryPct": 15}'
curl -X DELETE http://127.0.0.1:8780/simulator/vehicle
```

It has flight data, live events and your extension's own API, and the terminal shows what your extension tells the pilot. It refuses a page that a drone can't draw, and says why. For video, parameters and gimbals, use a real drone.

### Programs you build

Build them for ARM Linux. Most drones are 64-bit (`arm64`), and small boards like the Banana Pi M2 Zero are 32-bit (`armhf`). For both, use two folders:

```
extension.json
arm64/hello
armhf/hello
```

`run` stays `["hello"]`: each drone gets its own folder's files next to the shared ones. In Go, that is `GOARCH=arm64` and `GOARCH=arm GOARM=7`, both with `GOOS=linux CGO_ENABLED=0`.

### Other extensions

`install` looks an extension up in the store and writes it to `dependencies` in `extension.json`, with the oldest version that works. A drone installs it together with yours, and its owner sees what both can do first.

## Publish an extension

In the folder that holds your `extension.json`:

```bash
aircast-cli publish
```

It packs the folder, signs you in through the browser the first time, and puts the extension in the Aircast store at once. If the store finds something to fix, it lists it and publishes nothing.

- Raise `version` in `extension.json` before you send an update.
- Hidden files, `AGENTS.md`, `CLAUDE.md`, `node_modules`, `dist` and `__pycache__` are left out. The command lists every file it packs.
- If your program has to be built first, make the zip yourself and send that: `aircast-cli publish my-extension.zip`.

### From GitHub Actions

```bash
aircast-cli token github
```

It shows a token once. Save it as a secret named `AIRCAST_TOKEN` in your repository, and publish every release:

```yaml
- uses: aircast-one/aircast-cli@master
  with:
    package: my-extension.zip
    token: ${{ secrets.AIRCAST_TOKEN }}
```

Without a token it only checks, which is what you want on a pull request. `package` is a zip or a folder, and `api` picks another store. When a tag starts the workflow, the tag has to be `v` and the version in `extension.json`.

The token can only publish your extensions. `aircast-cli token` lists yours, and `aircast-cli token -revoke github` stops one at once.

## Authentication

Authentication uses **OAuth2 Device Code Flow** (RFC 8628): you approve the sign-in in your browser, and the command line never sees your password.

## Connecting Ground Control Software

### QGroundControl

1. Start the bridge:
   ```bash
   aircast-cli --device YOUR_DEVICE_ID
   ```

2. In QGroundControl:
   - Go to **Application Settings** → **Comm Links**
   - Add new connection
   - Type: **TCP**
   - Server Address: **127.0.0.1**
   - Port: **5169**
   - Click **OK** and **Connect**

### Mission Planner

1. Start the bridge:
   ```bash
   aircast-cli --device YOUR_DEVICE_ID
   ```

2. In Mission Planner:
   - Top right dropdown: Select **TCP**
   - Click **Connect**
   - Enter **127.0.0.1:5169**
   - Click **OK**

### MAVProxy

```bash
# Start the bridge
aircast-cli --device YOUR_DEVICE_ID

# In another terminal, start MAVProxy
mavproxy.py --master=tcp:127.0.0.1:5169
```

## Features

- ✅ TCP and UDP support
- ✅ Multiple simultaneous TCP clients
- ✅ Multiple simultaneous UDP clients
- ✅ Automatic WebSocket reconnection
- ✅ Binary MAVLink message forwarding
- ✅ Authentication with Bearer token
- ✅ Configurable logging

## Architecture

The bridge operates as a bidirectional proxy:

**From Ground Station → Device:**
1. Ground station sends MAVLink message to TCP/UDP
2. Bridge reads from TCP/UDP socket
3. Bridge forwards message to WebSocket (binary)
4. Aircast API routes message to device

**From Device → Ground Station:**
1. Device sends MAVLink message through Aircast API
2. Aircast API sends message via WebSocket (binary)
3. Bridge reads from WebSocket
4. Bridge forwards to all connected TCP/UDP clients

## Troubleshooting

### Cannot connect to WebSocket

```
Failed to connect to WebSocket: websocket: bad handshake
```

**Solution**: Check your authentication token is valid and not expired.

### TCP port already in use

```
Failed to start TCP listener: listen tcp 127.0.0.1:5169: bind: address already in use
```

**Solution**: Another application is using port 5169. Either:
- Stop the other application
- Use a different port: `--tcp 127.0.0.1:14551`

### No data received in ground station

**Check**:
1. Bridge is connected: Look for "WebSocket connected" in logs
2. Ground station is connected: Look for "TCP client connected" in logs
3. MAVLink proxy is running on the API side
4. Device is sending MAVLink data

**Enable debug logging**:
```bash
aircast-cli --device YOUR_DEVICE_ID --log-level debug
```

## Development

### Running tests

```bash
go test ./...
```

### Building for different platforms

```bash
# Linux
GOOS=linux GOARCH=amd64 go build -o aircast-cli ./cmd/aircast-cli

# Windows
GOOS=windows GOARCH=amd64 go build -o aircast-cli.exe ./cmd/aircast-cli

# macOS (ARM)
GOOS=darwin GOARCH=arm64 go build -o aircast-cli ./cmd/aircast-cli
```

## License

Same as the main Aircast project.
