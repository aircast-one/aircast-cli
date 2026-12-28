import html
import json
import os
import pathlib
import sys
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

sys.path.insert(0, str(pathlib.Path(__file__).with_name("lib")))

API = os.environ.get("AIRCASTD_API", "http://127.0.0.1:80")
PORT = json.loads(pathlib.Path(__file__).with_name("extension.json").read_text())["port"]

PAGE = """<!doctype html>
<html lang="en">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<meta http-equiv="refresh" content="2">
<title>%NAME%</title>
<link rel="stylesheet" href="/aircast.css">
<main>
<h1>{title}</h1>
<section class="card">
{details}
</section>
</main>
</html>
"""


def read_vehicle():
    with urllib.request.urlopen(f"{API}/api/v1/vehicle", timeout=3) as response:
        return json.load(response)


def read_stylesheet():
    try:
        with urllib.request.urlopen(f"{API}/assets/styles/aircast.css", timeout=3) as response:
            return response.read()
    except OSError:
        return b""


def describe(vehicle):
    if not vehicle.get("live"):
        return "No flight controller", ["Connect one and this page updates by itself."]
    readings = [
        ("Flight mode", "mode", str),
        ("Battery", "batteryPct", lambda percent: f"{percent}%"),
        ("Altitude", "altM", lambda metres: f"{round(metres)} m"),
    ]
    return "Armed" if vehicle.get("armed") else "Disarmed", [
        f"{label}: {show(vehicle[key])}" for label, key, show in readings if key in vehicle
    ]


def render():
    try:
        title, details = describe(read_vehicle())
    except (OSError, ValueError) as error:
        title, details = "Aircast does not answer", [str(error)]
    return PAGE.format(title=html.escape(title), details="\n".join(f"<p>{html.escape(line)}</p>" for line in details))


class Handler(BaseHTTPRequestHandler):
    def do_GET(self):
        if self.path == "/aircast.css":
            self.reply("text/css", read_stylesheet())
        else:
            self.reply("text/html; charset=utf-8", render().encode())

    def reply(self, content_type, body):
        self.send_response(200)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)

    def log_message(self, *args):
        pass


if __name__ == "__main__":
    print(f"%ID% listens on port {PORT}", flush=True)
    ThreadingHTTPServer(("", PORT), Handler).serve_forever()
