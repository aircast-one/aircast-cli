package simulator

import (
	"bufio"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var hello = Extension{ID: "@jane/hello", MayAskAPI: true}

func ask(t *testing.T, method, address, body string) (int, map[string]any) {
	t.Helper()
	req, err := http.NewRequest(method, address, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	var answered map[string]any
	if err = json.NewDecoder(res.Body).Decode(&answered); err != nil {
		t.Fatal(err)
	}
	return res.StatusCode, answered
}

func TestAnyValueOfTheDroneCanBeChanged(t *testing.T) {
	drone := httptest.NewServer(New(hello, time.Millisecond).Handler())
	defer drone.Close()

	if _, v := ask(t, http.MethodPut, drone.URL+"/simulator/vehicle", `{"batteryPct": 12, "lat": null}`); v["batteryPct"] != 12.0 {
		t.Fatalf("got %v", v)
	}
	_, v := ask(t, http.MethodGet, drone.URL+"/api/v1/vehicle", "")
	if _, known := v["lat"]; known || v["batteryPct"] != 12.0 {
		t.Fatalf("the change did not stay: %v", v)
	}
	if _, v = ask(t, http.MethodPut, drone.URL+"/simulator/vehicle", `{"live": false}`); len(v) != 2 {
		t.Fatalf("a silent flight controller still says %v", v)
	}
	ask(t, http.MethodDelete, drone.URL+"/simulator/vehicle", "")
	if _, v = ask(t, http.MethodGet, drone.URL+"/api/v1/vehicle", ""); v["batteryPct"] == 12.0 || v["live"] != true || v["lat"] == nil {
		t.Fatalf("the change is still there: %v", v)
	}
	if code, v := ask(t, http.MethodPut, drone.URL+"/simulator/vehicle", `12`); code != http.StatusBadRequest || !strings.Contains(v["error"].(string), "batteryPct") {
		t.Fatalf("got %d %v", code, v)
	}
}

func TestTheDroneTakesOffFliesHomeAndLands(t *testing.T) {
	for _, c := range []struct {
		at    float64
		armed bool
	}{{0, false}, {9, false}, {40, true}, {159, true}, {161, false}, {loop + 40, true}} {
		state := flight(c.at)
		if state["armed"] != c.armed || (state["altM"] != 0.0) != c.armed {
			t.Errorf("at %v s: %v", c.at, state)
		}
	}
	east := flight(takeoff + turn/4)
	if east["headingDeg"] != 90 || east["homeBearing"] != 225 {
		t.Errorf("a quarter round: %v", east)
	}
	if home := flight(takeoff + turn); home["homeDistM"] != 0.0 {
		t.Errorf("a full round ends at home: %v", home)
	}
}

func TestProgramsFollowTheDroneLive(t *testing.T) {
	drone := httptest.NewServer(New(hello, time.Millisecond).Handler())
	defer drone.Close()
	res, err := http.Get(drone.URL + "/api/v1/events?topics=vehicle,cameras,gimbal/gimbal,@jane/sprayer/tank")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	lines := bufio.NewScanner(res.Body)
	until := func(text string) {
		for lines.Scan() {
			if strings.Contains(lines.Text(), text) {
				return
			}
		}
		t.Fatalf("no %q in the events", text)
	}
	until("event: vehicle")
	until("event: cameras")
	until("event: gimbal/gimbal")
	until("data: {}")
	until("event: @jane/sprayer/tank")
	until("data: {}")
	ask(t, http.MethodPut, drone.URL+"/simulator/vehicle", `{"batteryPct": 7}`)
	until(`"batteryPct":7`)

	if code, v := ask(t, http.MethodGet, drone.URL+"/api/v1/events?topics=battery", ""); code != http.StatusBadRequest || !strings.Contains(v["error"].(string), "vehicle") {
		t.Fatalf("got %d %v", code, v)
	}
}

func TestTheWatchPageIsCheckedAsItArrives(t *testing.T) {
	folder, err := os.MkdirTemp("", "sim")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(folder) }()
	socket := filepath.Join(folder, "api.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	good := `{"sections": [{"blocks": [{"type": "form", "form": {"method": "PUT", "path": "/speed", "fields": [{"name": "level", "type": "slider", "max": 100}]}}]}], "shapes": [{"type": "box", "x": 0.4, "y": 0.4, "w": 0.2, "h": 0.2}]}`
	pages := make(chan string, 1)
	program := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for page := range pages {
			_, _ = fmt.Fprintf(w, "data: %s\n\n", page)
			w.(http.Flusher).Flush()
		}
	})}}
	program.Start()
	defer program.Close()
	drone := httptest.NewServer(New(Extension{ID: "@jane/hello", Socket: socket}, time.Millisecond).Handler())
	defer drone.Close()
	pages <- good
	res, err := http.Get(drone.URL + "/api/v1/extensions/@jane/hello/page/watch/events?camera=cam")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	events := bufio.NewReader(res.Body)
	next := func() string {
		event := ""
		for {
			line, err := events.ReadString('\n')
			if err != nil {
				t.Fatal(err)
			}
			if line == "\n" {
				return event
			}
			event += line
		}
	}
	if got := next(); got != "data: "+good+"\n" {
		t.Errorf("got %q", got)
	}
	pages <- `{"shapes": [{"type": "circle"}, {"type": "line", "points": [[0, 0]]}, {"type": "text", "x": 40, "label": "far"}]}`
	got := next()
	for _, problem := range []string{"event: problems", "isn't a type of shape", "line needs points", "from 0 to 1"} {
		if !strings.Contains(got, problem) {
			t.Errorf("no %q in %q", problem, got)
		}
	}
	close(pages)
}

func TestCallsReachTheExtensionsOwnSocket(t *testing.T) {
	folder, err := os.MkdirTemp("", "sim")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.RemoveAll(folder) }()
	socket := filepath.Join(folder, "api.sock")
	drone := httptest.NewServer(New(Extension{ID: "@jane/hello", Socket: socket}, time.Millisecond).Handler())
	defer drone.Close()
	page := drone.URL + "/api/v1/extensions/@jane/hello/page"
	if code, _ := ask(t, http.MethodGet, page, ""); code != http.StatusServiceUnavailable {
		t.Fatalf("got %d before the program listens", code)
	}
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	program := &httptest.Server{Listener: listener, Config: &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, map[string]string{
			"/page":        `{"status": {"text": "fine", "tone": "ok"}, "sections": [{"title": "", "blocks": [{"type": "alert", "text": "Land", "tone": "problem"}]}]}`,
			"/page/flight": `{"status": {"tone": "good"}, "sections": [{"blocks": [{"type": "banner"}, {"type": "alert"}, {"type": "form", "form": {"label": "Save", "method": "GET", "path": "x", "fields": [{"name": "a", "type": "dial"}]}}]}]}`,
			"/page/menu":   `{"title": "x"}`,
			"/settings":    `{"limit": "30"}`,
		}[r.URL.Path])
	})}}
	program.Start()
	defer program.Close()
	if code, v := ask(t, http.MethodGet, page, ""); code != http.StatusOK || v["sections"] == nil {
		t.Fatalf("got %d %v", code, v)
	}
	if code, v := ask(t, http.MethodPut, strings.TrimSuffix(page, "/page")+"/settings", "{}"); code != http.StatusOK || v["limit"] != "30" {
		t.Fatalf("got %d %v", code, v)
	}
	if code, v := ask(t, http.MethodGet, page+"/menu", ""); code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(v["problems"]), `unknown field "title"`) {
		t.Fatalf("got %d %v", code, v)
	}
	code, v := ask(t, http.MethodGet, page+"/flight", "")
	for _, problem := range []string{`tone "good"`, `"banner" isn't a type`, "alert needs text", `"GET" isn't one of`, `"x" must start with /`, `"dial" isn't a type`} {
		if code != http.StatusBadGateway || !strings.Contains(fmt.Sprint(v["problems"]), problem) {
			t.Errorf("no %q in %d %v", problem, code, v)
		}
	}
	if code, v := ask(t, http.MethodGet, drone.URL+"/api/v1/vehicle", ""); code != http.StatusForbidden || !strings.Contains(v["error"].(string), "permissions") {
		t.Fatalf("an extension without permissions got %d %v", code, v)
	}
	if code, v := ask(t, http.MethodPost, drone.URL+"/simulator/none", ""); code != http.StatusNotImplemented || !strings.Contains(v["error"].(string), "real drone") {
		t.Fatalf("got %d %v", code, v)
	}
}
