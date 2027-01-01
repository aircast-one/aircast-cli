# Aircast CLI - Quick Start

Connect QGroundControl, Mission Planner or MAVProxy to your Aircast drone over the internet.

## 1. Install

macOS and Linux:

```bash
curl -fsSL https://raw.githubusercontent.com/aircast-one/aircast-cli/master/install.sh | sh
```

Windows: download the zip from [Releases](https://github.com/aircast-one/aircast-cli/releases) and put `aircast-cli.exe` in a folder on your PATH.

## 2. Connect

```bash
aircast-cli connect
```

The first time, your browser opens to sign in. Then choose your drone. Next time it connects to the same drone if it is online. To pick one yourself, give its name: `aircast-cli connect falcon`.

```
Connecting to Falcon

In your ground station, add a TCP connection to 127.0.0.1:5169
Keep this open while you fly. Ctrl+C disconnects.

✓ Your drone is online
```

## 3. Add the connection to your ground station

You do this once. The address is `127.0.0.1`, port `5169`.

- **QGroundControl:** Application Settings → Comm Links → Add, type TCP, then Connect
- **Mission Planner:** choose TCP at the top right, then Connect
- **MAVProxy:** `mavproxy.py --master=tcp:127.0.0.1:5169`

`aircast-cli` says `✓ Ground station connected` when it works.

## If something is wrong

| It says | What to do |
| --- | --- |
| Your drone is offline | Turn the drone on and check its internet. It connects by itself when the drone is back |
| you can't fly this drone | Ask an admin of its organisation to make you a pilot |
| another program may have it | Another program uses the port. Choose another: `aircast-cli connect --tcp 127.0.0.1:14551` |
| could not reach | Check your internet connection |

`aircast-cli connect --log-level debug` shows everything it does.

## Your sign-in

You stay signed in until you haven't used `aircast-cli` for 90 days, and sign in again at least once a year. `aircast-cli logout` signs this computer out, and `aircast-cli logout --everywhere` signs out all your computers.
