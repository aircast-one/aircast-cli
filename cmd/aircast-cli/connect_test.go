package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aircast-one/aircast-cli/internal/api"
	"github.com/aircast-one/aircast-cli/internal/auth"
	"github.com/gorilla/websocket"
)

const falcon = "35f0f949-c3ca-479e-9b9f-f3f168c50244"

type fakeRelay struct {
	*httptest.Server
	refuse int
	drone  chan *websocket.Conn
}

func newFakeRelay(t *testing.T) *fakeRelay {
	t.Helper()
	relay := &fakeRelay{drone: make(chan *websocket.Conn, 4)}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /v1/user/devices", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode([]map[string]string{{"id": falcon, "name": "Falcon"}, {"id": "2", "name": "Heron"}})
	})
	mux.HandleFunc("GET /v1/user/devices/status", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("{}")) })
	mux.HandleFunc("GET /v1/mavlink/web/"+falcon+"/ws", func(w http.ResponseWriter, r *http.Request) {
		if relay.refuse != 0 {
			w.WriteHeader(relay.refuse)
			return
		}
		conn, err := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		relay.drone <- conn
	})
	relay.Server = httptest.NewServer(mux)
	t.Cleanup(relay.Close)
	return relay
}

func freeAddress(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().String()
}

func connectTo(ctx context.Context, t *testing.T, relay *fakeRelay, out io.Writer, tcp string) error {
	t.Helper()
	me := signedInto(t, relay.URL, "good")
	lastUsed, err := auth.NewConfigStore()
	if err != nil {
		t.Fatal(err)
	}
	return me.connect(ctx, out, "falcon", link{tcp: tcp}, lastUsed)
}

func sendFromDrone(t *testing.T, drone *websocket.Conn, message string) {
	t.Helper()
	if err := drone.WriteMessage(websocket.BinaryMessage, []byte(message)); err != nil {
		t.Fatal(err)
	}
}

func TestConnectTellsThePilotWhatHappens(t *testing.T) {
	relay := newFakeRelay(t)
	tcp := freeAddress(t)
	ctx, disconnect := context.WithCancel(t.Context())
	defer disconnect()
	said, out := io.Pipe()
	ended := make(chan error, 1)
	go func() {
		ended <- connectTo(ctx, t, relay, out, tcp)
		_ = out.Close()
	}()
	lines := bufio.NewScanner(said)
	waitFor := func(want string) {
		t.Helper()
		for lines.Scan() {
			if strings.Contains(lines.Text(), want) {
				return
			}
		}
		t.Fatalf("never said %q", want)
	}

	waitFor("Connecting to Falcon")
	drone := <-relay.drone
	waitFor("Ctrl+C")
	sendFromDrone(t, drone, "\x00\x01{\"type\":\"relay_status\",\"agent_connected\":false}")
	waitFor("Your drone is offline")
	sendFromDrone(t, drone, "\x00\x01{\"type\":\"relay_status\",\"agent_connected\":true}")
	waitFor("Your drone is online")

	station, err := net.Dial("tcp", tcp)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = station.Close() }()
	waitFor("Ground station connected")
	if _, err = station.Write([]byte("arm")); err != nil {
		t.Fatal(err)
	}
	if _, got, err := drone.ReadMessage(); string(got) != "arm" || err != nil {
		t.Errorf("the drone got %q, %v", got, err)
	}
	sendFromDrone(t, drone, "\x00\x02{\"type\":\"watchers\",\"count\":1}")
	sendFromDrone(t, drone, "heartbeat")
	got := make([]byte, 64)
	if n, err := station.Read(got); string(got[:n]) != "heartbeat" || err != nil {
		t.Errorf("the ground station got %q, %v", got[:n], err)
	}

	_ = drone.Close()
	waitFor("Lost the connection to Aircast")
	drone = <-relay.drone
	sendFromDrone(t, drone, "\x00\x01{\"type\":\"relay_status\",\"agent_connected\":true}")
	waitFor("Your drone is online")

	relay.refuse = http.StatusForbidden
	_ = drone.Close()
	waitFor("Lost the connection to Aircast")
	go func() { _, _ = io.Copy(io.Discard, said) }()
	if err := <-ended; err == nil || !strings.Contains(err.Error(), "you can't fly this drone") {
		t.Errorf("ended with %v", err)
	}
}

func TestConnectSaysWhyItCannot(t *testing.T) {
	busy, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = busy.Close() }()
	for _, c := range []struct {
		refuse int
		tcp    string
		want   string
	}{
		{http.StatusUnauthorized, "", "you were signed out"},
		{http.StatusForbidden, "", "Ask an admin"},
		{http.StatusBadGateway, "", "the server answered 502"},
		{0, busy.Addr().String(), "another program may have it"},
	} {
		relay := newFakeRelay(t)
		relay.refuse = c.refuse
		if err := connectTo(t.Context(), t, relay, io.Discard, c.tcp); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("said %v, want %q", err, c.want)
		}
	}
}

func TestADroneIsFoundByItsNameOrID(t *testing.T) {
	drones := []api.Device{{ID: "1", Name: "Falcon"}, {ID: "2", Name: "Heron", IsOnline: true}, {ID: "3", Name: "Twin"}, {ID: "4", Name: "twin"}}
	for _, c := range []struct{ wanted, last, id, refusal string }{
		{"falcon", "", "1", ""},
		{"2", "", "2", ""},
		{"", "2", "2", ""},
		{"osprey", "", "", "Yours: Falcon, Heron"},
		{"twin", "", "", "3 or 4"},
	} {
		got, err := chooseDrone(drones, c.wanted, c.last)
		if got.ID != c.id || (err == nil) != (c.refusal == "") || err != nil && !strings.Contains(err.Error(), c.refusal) {
			t.Errorf("%q gave %q, %v", c.wanted, got.ID, err)
		}
	}
	if _, err := chooseDrone(nil, "", ""); err == nil {
		t.Error("connected without a drone")
	}
}
