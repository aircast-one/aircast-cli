package simulator

import (
	"bufio"
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"math"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
)

const (
	loop         = 180.0
	takeoff      = 10.0
	landing      = 160.0
	altitude     = 40.0
	circle       = 100.0
	turn         = 60.0
	homeLat      = 41.7151
	homeLon      = 44.8271
	metresPerDeg = 111320.0
	maxChange    = 64 << 10
	pageWithin   = time.Second
	maxEvent     = 1 << 20
)

//go:embed aircast.css
var stylesheet []byte

var topics = map[string]any{"cameras": []string{}, "uplink": map[string]any{"kind": "wi-fi", "interface": "wlan0"}}

var extensionTopic = regexp.MustCompile(`^(@[a-z][a-z0-9-]*/)?[a-z][a-z0-9-]*/[a-z][a-z0-9-]*$`)

type Extension struct {
	ID        string
	Name      string
	Version   string
	Socket    string
	MayAskAPI bool
}

type Drone struct {
	Extension
	started time.Time
	every   time.Duration

	mu      sync.Mutex
	changed map[string]any
}

func New(e Extension, every time.Duration) *Drone {
	return &Drone{Extension: e, started: time.Now(), every: every, changed: map[string]any{}}
}

func (d *Drone) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/vehicle", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, d.vehicle()) })
	mux.HandleFunc("GET /api/v1/roles/{role...}", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, []string{}) })
	mux.HandleFunc("GET /api/v1/roles", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, map[string]string{}) })
	mux.HandleFunc("GET /api/v1/extensions", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]any{"extensions": []any{map[string]string{"id": d.ID, "name": d.Name, "version": d.Version, "state": "running"}}})
	})
	mux.HandleFunc("GET /api/v1/events", d.events)
	mux.Handle(d.own(), http.StripPrefix(strings.TrimSuffix(d.own(), "/"), d.extension()))
	mux.HandleFunc("GET /assets/styles/aircast.css", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css")
		_, _ = w.Write(stylesheet)
	})
	mux.HandleFunc("GET /simulator/vehicle", func(w http.ResponseWriter, _ *http.Request) { answer(w, http.StatusOK, d.vehicle()) })
	mux.HandleFunc("PUT /simulator/vehicle", d.change)
	mux.HandleFunc("DELETE /simulator/vehicle", func(w http.ResponseWriter, _ *http.Request) {
		d.mu.Lock()
		d.changed = map[string]any{}
		d.mu.Unlock()
		answer(w, http.StatusOK, d.vehicle())
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		refuse(w, http.StatusNotImplemented, "the simulated drone has no "+r.Method+" "+r.URL.Path+": try it on a real drone with aircast-cli run aircast.local")
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !d.MayAskAPI && strings.HasPrefix(r.URL.Path, "/api/") && !strings.HasPrefix(r.URL.Path, d.own()) {
			refuse(w, http.StatusForbidden, `on a real drone this call never arrives: add "drone" to permissions in extension.json and start run again`)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func (d *Drone) own() string { return "/api/v1/extensions/" + d.ID + "/" }

type wrongPage []string

func (w wrongPage) Error() string { return strings.Join(w, "; ") }

const watchEvents = "/page/watch/events"

func isPage(path string) bool {
	return path == "/page" || strings.HasPrefix(path, "/page/") && path != watchEvents
}

func checkedEvents(events io.ReadCloser) io.ReadCloser {
	out, in := io.Pipe()
	go func() {
		defer func() { _ = events.Close() }()
		lines := bufio.NewScanner(events)
		lines.Buffer(nil, maxEvent)
		for lines.Scan() {
			if _, err := fmt.Fprintln(in, checkedLine(lines.Text())); err != nil {
				return
			}
		}
		in.CloseWithError(lines.Err())
	}()
	return out
}

func checkedLine(line string) string {
	page, ok := strings.CutPrefix(line, "data:")
	if !ok {
		return line
	}
	problems := pageProblems([]byte(page), true)
	if len(problems) == 0 {
		return line
	}
	raw, _ := json.Marshal(problems)
	return "event: problems\ndata: " + string(raw)
}

func (d *Drone) extension() http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(&url.URL{Scheme: "http", Host: "extension"}) },
		Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", d.Socket)
		}},
		ModifyResponse: func(res *http.Response) error {
			if res.Request.Method == http.MethodGet && res.Request.URL.Path == watchEvents && res.StatusCode == http.StatusOK {
				res.Body = checkedEvents(res.Body)
				return nil
			}
			if res.Request.Method != http.MethodGet || !isPage(res.Request.URL.Path) || res.StatusCode != http.StatusOK {
				return nil
			}
			raw, err := io.ReadAll(res.Body)
			if err != nil {
				return err
			}
			if problems := pageProblems(raw, false); len(problems) > 0 {
				return wrongPage(problems)
			}
			res.Body = io.NopCloser(bytes.NewReader(raw))
			return nil
		},
		ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
			var wrong wrongPage
			if errors.As(err, &wrong) {
				answer(w, http.StatusBadGateway, map[string]any{"error": "the drone can't draw this page", "problems": wrong})
				return
			}
			if errors.Is(err, context.DeadlineExceeded) {
				refuse(w, http.StatusGatewayTimeout, "the page took longer than 1 second: read slow things in the background")
				return
			}
			refuse(w, http.StatusServiceUnavailable, "the extension doesn't answer on api.sock in RUNTIME_DIRECTORY")
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if isPage(r.URL.Path) {
			ctx, cancel := context.WithTimeout(r.Context(), pageWithin)
			defer cancel()
			r = r.WithContext(ctx)
		}
		proxy.ServeHTTP(w, r)
	})
}

func (d *Drone) change(w http.ResponseWriter, r *http.Request) {
	var values map[string]any
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxChange)).Decode(&values); err != nil {
		refuse(w, http.StatusBadRequest, `send the values to change, like {"batteryPct": 15}: `+err.Error())
		return
	}
	d.mu.Lock()
	maps.Copy(d.changed, values)
	d.mu.Unlock()
	answer(w, http.StatusOK, d.vehicle())
}

func (d *Drone) vehicle() map[string]any {
	state := flight(time.Since(d.started).Seconds())
	d.mu.Lock()
	defer d.mu.Unlock()
	for name, value := range d.changed {
		if value == nil {
			delete(state, name)
			continue
		}
		state[name] = value
	}
	if state["live"] != true {
		return map[string]any{"live": false, "armed": state["armed"]}
	}
	return state
}

func flight(seconds float64) map[string]any {
	at := math.Mod(seconds, loop)
	battery := math.Round(100 - 60*at/loop)
	state := map[string]any{
		"live": true, "armed": false, "mode": "Stabilize", "lat": homeLat, "lon": homeLon, "altM": 0.0,
		"climbMS": 0.0, "groundMS": 0.0, "headingDeg": 0, "homeDistM": 0.0, "homeBearing": 0,
		"batteryPct": battery, "voltageV": tenth(14 + 2.8*battery/100), "currentA": 0.4,
		"satellites": 14, "gpsFix": 3,
	}
	if at < takeoff || at >= landing {
		return state
	}
	angle := 2 * math.Pi * (at - takeoff) / turn
	north, east := circle*math.Sin(angle), circle*(1-math.Cos(angle))
	maps.Copy(state, map[string]any{
		"armed": true, "mode": "Guided", "altM": altitude, "groundMS": tenth(2 * math.Pi * circle / turn), "currentA": 12.5,
		"lat": homeLat + north/metresPerDeg, "lon": homeLon + east/(metresPerDeg*math.Cos(homeLat*math.Pi/180)),
		"headingDeg": bearing(math.Sin(angle), math.Cos(angle)),
		"homeDistM":  tenth(math.Hypot(north, east)), "homeBearing": bearing(-east, -north),
		"flightSecs": int(at - takeoff), "flownM": int(2 * math.Pi * circle * (at - takeoff) / turn),
	})
	return state
}

func bearing(east, north float64) int {
	return int(math.Round(math.Atan2(east, north)*180/math.Pi)+360) % 360
}

func tenth(value float64) float64 { return math.Round(value*10) / 10 }

func (d *Drone) events(w http.ResponseWriter, r *http.Request) {
	asked := strings.Split(r.URL.Query().Get("topics"), ",")
	for _, topic := range asked {
		if _, known := topics[topic]; !known && topic != "vehicle" && !extensionTopic.MatchString(topic) {
			refuse(w, http.StatusBadRequest, fmt.Sprintf("topics: %q isn't one of vehicle, %s, or a topic of an extension like @jane/sprayer/tank", topic, strings.Join(slices.Sorted(maps.Keys(topics)), ", ")))
			return
		}
	}
	w.Header().Set("Content-Type", "text/event-stream")
	sent := map[string]string{}
	tick := time.NewTicker(d.every)
	defer tick.Stop()
	for {
		for _, topic := range asked {
			state, known := topics[topic]
			switch {
			case topic == "vehicle":
				state = d.vehicle()
			case !known:
				state = map[string]any{}
			}
			raw, _ := json.Marshal(state)
			if sent[topic] == string(raw) {
				continue
			}
			sent[topic] = string(raw)
			if _, err := fmt.Fprintf(w, "event: %s\ndata: %s\n\n", topic, raw); err != nil {
				return
			}
		}
		_ = http.NewResponseController(w).Flush()
		select {
		case <-r.Context().Done():
			return
		case <-tick.C:
		}
	}
}

func refuse(w http.ResponseWriter, status int, why string) {
	answer(w, status, map[string]string{"error": why})
}

func answer(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
