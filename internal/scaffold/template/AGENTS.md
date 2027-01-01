# %NAME%: an Aircast drone extension

An extension is a program that runs on a drone's computer (ARM Linux, Debian) next to the Aircast software. `extension.json` describes it and `run` in it starts it. Any language works and there is no SDK: the program talks to the drone over HTTP.

This file, `CLAUDE.md`, and everything that starts with a dot stay out of the published zip. All other files go in, so put tests in a folder like `.tests`.

## Work in this loop

1. Change the code.
2. `aircast-cli run` starts it on this computer with a simulated drone. It keeps running, so start it in the background and read its output. It ends when the program ends. Start it again after every change, and run one at a time: a second one shows its messages to the pilot in the first. Saved files stay in `.state`: delete that folder to start fresh.
3. Put the drone in the state you need, then look at what the program does:
   ```bash
   curl -X PUT http://127.0.0.1:8780/simulator/vehicle -d '{"batteryPct": 15, "armed": true}'
   curl http://localhost:8090/
   ```
   `GET` reads the values. `null` removes one, as when the drone doesn't know it. `curl -X DELETE http://127.0.0.1:8780/simulator/vehicle` undoes the changes. If 8780 is taken, `run` prints another address.
4. `aircast-cli check` lists everything the store would refuse.
5. `aircast-cli run aircast.local` installs it on a real drone, waits, and prints the log if it crashes. Ask the drone's owner first: it may be about to fly. The drone must be disarmed.
6. `aircast-cli logs aircast.local` shows what it printed there.

Don't run `aircast-cli publish` unless the user asks for it. It puts the extension in the public store at once. `aircast-cli token github` makes a token for publishing from GitHub Actions: leave that to the user too, like `aircast-cli login` and `aircast-cli logout`. `aircast-cli connect` links a ground station to a drone for flying, and no extension needs it.

The simulated drone has flight data, live events, messages to the pilot and this extension's own API. It refuses a page the drone can't draw, and says why. It has no video, other MAVLink, parameters or gimbal: those need a real drone. It flies a 3-minute loop: 10 seconds on the ground, circles at 40 m, lands. The battery goes from 100 to 40%.

## Rules

- Take the drone's address from the environment variable `AIRCASTD_API`. When it is not set, use `http://127.0.0.1:80`.
- A value the drone doesn't know is left out of the answer. Check that it is there before you use it.
- Never let one failed request end the program. If it ends anyway, the drone starts it again after 5 seconds.
- Save files only in the folder named by `STATE_DIRECTORY`. The rest of the system is read-only. What is there stays after an update.
- `print` with a flush: everything printed goes to the log.
- Don't move the drone or change its parameters unless the user asked for exactly that. Test with the propellers off.
- Python on the drone has the standard library only. For more, add Debian packages to `packages`, like `python3-numpy`, or put pure Python libraries in a folder: `pip install --target lib --no-deps name`, then `sys.path.insert(0, "lib")`.
- Build other languages for `linux/arm64`, put the program in the folder and name it in `run`, like `["bin/hello"]`. To run on 32-bit drones too, put the builds in `arm64/bin/hello` and `armhf/bin/hello`; `run` stays the same. Files in those two folders reach only that kind of drone.

## extension.json

A field that isn't listed here is refused.

| Field | What |
| --- | --- |
| `id` | `@username/name`. It stays the same forever |
| `version` | Three numbers. Raise it for every update in the store |
| `name`, `author`, `summary` | Up to 40, 60 and 140 characters. No "Aircast" in the name or author |
| `run` | The program and its arguments: `["python3", "main.py"]`. No shell |
| `port` | Its own web page, 1024 to 65535. The drone links to it |
| `permissions` | `drone`: call the drone's API. `network`: the internet. `camera`, `serial`, `pins`: that hardware. `full`: root, only from the store |
| `packages` | Debian packages to install with it |
| `dependencies` | Other extensions it can't work without: `aircast-cli install @aircast/siyi` adds them |
| `needs` | Jobs another extension must do, whatever its make: `link`, `gimbal`, `detections`, `video-output`, `recordings`, `player`, or a job named like an extension: `@jane/sprayer` |
| `provides` | The same jobs, when this extension does them |
| `places` | Where else its page shows: `menu`, `camera`, `flight`, and `watch` for controls and drawings over the video |
| `does`, `worksWith`, `without`, `category`, `guide`, `source` | Texts for the store |
| `cameras` | Network cameras it works with: `id`, `label`, `models`, `host` (the camera's address), `cidr` (the drone's address on that network, like `192.168.144.2/24`), `name`. The drone offers them when someone adds a camera |
| `minAircast` | The oldest drone software it runs on |

A `port` includes the `drone` permission and the local network. Without a port and permissions there is no network at all, not even the drone's API. Ask for as little as you can: the owner sees the list before installing.

`icon.svg` is a one-colour icon of up to 8 KB. `screenshots/` holds up to 5 PNG or JPEG files of 1 MB for the store.

## The drone's API

| Call | What |
| --- | --- |
| `GET /api/v1/vehicle` | Mode, battery, position and speed, once |
| `GET /api/v1/events?topics=vehicle,cameras` | The same live, as server-sent events. Topics: `vehicle`, `cameras`, `uplink`, and what extensions publish: `@jane/sprayer/tank` is `GET /tank/events` of every extension that provides `@jane/sprayer`, and `gimbal/gimbal` where each gimbal points, as `{"@aircast/siyi": {…}}`, `{}` while none does |
| `GET /api/v1/roles` | Which extension does which job: `{"gimbal": "@aircast/siyi"}` |
| `GET /api/v1/roles/gimbal` | Every extension that does this job: `["@aircast/siyi"]` |
| `GET /api/v1/extensions/{id}/gimbal` | Where the gimbal points |
| `POST /api/v1/extensions/{id}/gimbal/point` | `{"pitch": -90, "yaw": 0}`, degrees, -90 is straight down |
| `POST /api/v1/extensions/{id}/gimbal/camera` | `{"action": "photo"}`, also `record-start`, `record-stop`, `zoom-in`, `zoom-out`, `zoom-stop` |
| `GET /api/v1/extensions/@aircast/fc-tools/params?prefix=BATT` | ArduPilot parameters. Needs `aircast-cli install @aircast/fc-tools` |
| `PUT /api/v1/extensions/@aircast/fc-tools/params` | `{"params": {"BATT_LOW_VOLT": 14.0}, "note": "why"}`, refused while armed |
| `rtsp://127.0.0.1:8554/{camera}` | Live video, for OpenCV, GStreamer or FFmpeg |
| `GET /api/v1/cameras/{camera}/frames?width=320` | Small grey pictures, already decoded |
| `udp://127.0.0.1:14550` | Raw MAVLink, both ways. Send a heartbeat first |
| `GET /api/v1/openapi.json` | Everything a real drone has |

An error is `{"error": "why"}`. 403: extensions may not call this. 409: not now, for example because it is armed. 503: what you asked for isn't running.

```json
{"live": true, "armed": true, "mode": "Guided", "lat": 41.7151, "lon": 44.8271, "altM": 120.5,
 "groundMS": 18.2, "climbMS": 0.4, "headingDeg": 270, "batteryPct": 76, "voltageV": 15.8, "currentA": 10.3,
 "satellites": 14, "gpsFix": 3, "homeDistM": 640.2, "homeBearing": 90, "flightSecs": 58, "flownM": 978}
```

`live` is false when the flight controller is silent for 5 seconds. Then only `live` and `armed` are there. `altM` is the height above home.

## Be a device of the drone

A winch, a dropper or a sprayer can be a MAVLink device. Any ground station or ArduPilot mission can then command it. It needs the `drone` permission. Get the library with `pip install --target lib --no-deps pymavlink`.

```python
import os
import sys
import time

os.environ["MAVLINK20"] = "1"
sys.path.insert(0, "lib")
from pymavlink import mavutil

mav = mavutil.mavlink
SYSTEM = 1
WINCH = mav.MAV_COMP_ID_WINCH
link = mavutil.mavlink_connection("udpout:127.0.0.1:14550", source_system=SYSTEM, source_component=WINCH)
beat = 0
while True:
    if time.monotonic() - beat > 1:
        beat = time.monotonic()
        link.mav.heartbeat_send(mav.MAV_TYPE_WINCH, mav.MAV_AUTOPILOT_INVALID, 0, 0, mav.MAV_STATE_ACTIVE)
    command = link.recv_match(type="COMMAND_LONG", blocking=True, timeout=0.2)
    if command and (command.target_system, command.target_component) == (SYSTEM, WINCH):
        known = command.command == mav.MAV_CMD_DO_WINCH
        if known:
            print("reel", command.param3, "m")
        result = mav.MAV_RESULT_ACCEPTED if known else mav.MAV_RESULT_UNSUPPORTED
        link.mav.command_ack_send(command.command, result, 0, 0, command.get_srcSystem(), command.get_srcComponent())
```

`SYSTEM` is `systemId` in `GET /api/v1/vehicle`, 1 on most drones. Use the component number MAVLink has for the device, or one from 25 to 99. The drone sends a command only to the device it is addressed to. `run` has no ground station to send commands with, so try those on a drone.

## Tell the pilot

A short message shows on every connected ground station, and most of them read a warning aloud. Send it over MAVLink, up to 50 characters:

```python
import socket
import struct


def tell_pilot(text, severity=4):
    payload = struct.pack("<B50s", severity, text.encode()[:50])
    frame = struct.pack("<BBBBBBHB", len(payload), 0, 0, 0, 1, 191, 253, 0) + payload
    crc = 0xFFFF
    for byte in frame + b"\x53":
        low = byte ^ (crc & 0xFF)
        low = (low ^ (low << 4)) & 0xFF
        crc = ((crc >> 8) ^ (low << 8) ^ (low << 3) ^ (low >> 4)) & 0xFFFF
    with socket.socket(socket.AF_INET, socket.SOCK_DGRAM) as link:
        link.sendto(b"\xfd" + frame + struct.pack("<H", crc), ("127.0.0.1", 14550))
```

Severity 2 is critical, 4 a warning, 6 information. `run` prints `Pilot sees (warning): Battery low`. Send it when something changes, and repeat it every minute at most. It needs the `drone` permission. There is no other way to notify anybody: no push, no e-mail, no sound on the drone.

## Its page

There are two ways:

- **Its own web page** on `port`, as the `main.py` you start with does. For the drone's look, use `<link rel="stylesheet">` with `GET /assets/styles/aircast.css` from the API, `<main>`, and the classes `card`, `row`, `buttons`, `status` and `numbers`. Text with `data-tone="good"`, `"warning"` or `"bad"` gets a colour.
- **Drawn by the drone**, which fits settings and a few readings. For this, replace `main.py` and remove `port`. It looks like the rest of Aircast and needs no port. The program answers `GET /page` with JSON on the Unix socket `api.sock` in the folder named by `RUNTIME_DIRECTORY`. Add the `drone` permission if it reads flight data.

```python
import json
import os
from http.server import BaseHTTPRequestHandler
from pathlib import Path
from socketserver import ThreadingUnixStreamServer

SOCKET = Path(os.environ["RUNTIME_DIRECTORY"], "api.sock")


class Page(BaseHTTPRequestHandler):
    def do_GET(self):
        self.answer(200, {"status": {"text": "Battery 76%", "tone": "ok"}, "sections": []})

    def do_PUT(self):
        sent = json.loads(self.rfile.read(int(self.headers["Content-Length"])))
        ok = sent["limit"].isdigit()
        self.answer(200 if ok else 400, {} if ok else {"error": "Type a number.", "field": "limit"})

    def answer(self, status, body):
        raw = json.dumps(body).encode()
        self.send_response(status)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(raw)))
        self.end_headers()
        self.wfile.write(raw)

    def log_message(self, *args):
        pass


SOCKET.unlink(missing_ok=True)
ThreadingUnixStreamServer(str(SOCKET), Page).serve_forever()
```

The drone asks for the page only while somebody looks at it, and waits 1 second at most. To watch something all the time, use a thread of your own. A page:

```json
{"status": {"text": "Battery 76%", "tone": "ok"},
 "sections": [{"title": "Warning", "blocks": [
   {"type": "alert", "text": "Battery is below 30%. Land soon.", "tone": "problem"},
   {"type": "row", "title": "Battery", "text": "76%", "badge": {"text": "fine", "tone": "ok"}},
   {"type": "form", "form": {"label": "Save", "method": "PUT", "path": "/settings", "success": "Saved.",
     "fields": [{"name": "limit", "label": "Warn below, %", "type": "number", "value": "30", "required": true}]}}]}]}
```

`status` is the line in the list of extensions. A tone is `ok`, `attention`, `problem`, `neutral` or `idle`. The blocks:

| Type | Its fields |
| --- | --- |
| `text`, `alert` | `text`, and `tone` for an alert |
| `row` | `title`, `text`, `badge`, `signal` from 0 to 100 |
| `details` | `details`: `[{"label", "value"}]` |
| `list` | `items`: `[{"title", "when", "lines": [], "badges": [], "actions": []}]`, and `text` for an empty list. An action is a form |
| `chart` | `title`, `chart`: `{"values": [], "max", "stepSeconds", "unit"}` |
| `form` | `form`: `{"label", "method", "path", "success", "confirm", "danger", "note", "values": {}, "fields": []}`. Without fields it is a button |
| `address` | A line to copy: `port`, `path` or `url`. With `text` it is a link |
| `links` | `links`: `[{"label", "path"}]` |
| `picture` | `path` of a JPEG or PNG this program serves, and `text` that describes it. The page reads it again up to 4 times a second, so it can be live |
| `folded` | `title`, `blocks`, `open` |

A field has `name`, `label`, `type`, `value`, `placeholder`, `hint` and `required`. Its type is `text`, `password`, `number`, `select` with `options`: `[{"value", "label"}]`, `file` with `accept`, `checkbox`, or `slider` with `min`, `max`, `step` and `unit`.

A form is sent to this same program: `path` `/settings` arrives as `PUT /settings` on the socket. It is JSON and every value is a string. An unticked checkbox is left out. Check the values yourself. Answer 200 with JSON, or 400 with `{"error", "field"}`. Try both:

```bash
curl http://127.0.0.1:8780/api/v1/extensions/%ID%/page
curl -X PUT http://127.0.0.1:8780/api/v1/extensions/%ID%/settings -d '{"limit": "25"}'
```

`places` in `extension.json` puts more on the drone's other pages. Each place asks for its own page in the same format: `menu` asks `GET /page/menu`, `camera` asks `GET /page/camera?camera=cam`, `flight` asks `GET /page/flight`.

`watch` puts controls and drawings over the live video. It asks `GET /page/watch/events?camera=cam` and keeps it open: answer with server-sent events, one now and one on every change, each a whole page on one `data:` line:

```json
{"sections": [{"title": "Winch", "blocks": [
  {"type": "row", "title": "Rope", "text": "12 m out"},
  {"type": "form", "form": {"method": "PUT", "path": "/speed", "fields": [{"name": "level", "label": "Speed", "type": "slider", "value": "40", "max": 100, "step": 5, "unit": "%"}]}},
  {"type": "form", "form": {"label": "Cut the rope", "method": "POST", "path": "/cut", "danger": true, "confirm": "The load falls. Cut it?"}}
]}], "shapes": [
  {"type": "box", "x": 0.4, "y": 0.4, "w": 0.2, "h": 0.25, "label": "Landing pad", "tone": "ok"},
  {"type": "line", "points": [[0.1, 0.8], [0.3, 0.7]], "tone": "attention"},
  {"type": "text", "x": 0.1, "y": 0.2, "label": "Wind 4 m/s"}
]}
```

Only `row`, `text`, `alert` and `form` show there. A form without a `label` has no button: it is sent when a value changes. `shapes` are drawn on the picture: places go from 0 to 1, from its top left corner. The simulator answers `event: problems` for a page the drone can't draw. Seeing it over a video needs a real drone.

More: https://aircast.one/docs/extensions/api, https://aircast.one/docs/extensions/settings-page, https://aircast.one/docs/extensions/manifest
