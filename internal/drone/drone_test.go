package drone

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fake(t *testing.T, lists ...string) Drone {
	t.Helper()
	asked := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/extensions/uploads", func(w http.ResponseWriter, r *http.Request) {
		if raw, _ := io.ReadAll(r.Body); string(raw) != "zip" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, `{"error": "x", "problems": ["port: use a number", "id: write it"]}`)
			return
		}
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"id": "u1", "extension": "@jane/hello", "name": "Hello", "version": "0.1.0", "permissions": ["Use the cameras"]}`)
	})
	mux.HandleFunc("POST /api/v1/extensions/uploads/u1/install", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) })
	mux.HandleFunc("GET /api/v1/extensions", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, lists[min(asked, len(lists)-1)])
		asked++
	})
	mux.HandleFunc("GET /api/v1/extensions/@jane/hello/logs", func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, "last "+r.URL.Query().Get("lines"))
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	return Drone{Address: server.URL, Pause: time.Millisecond}
}

func state(name, why string) string {
	return `{"extensions": [{"id": "@jane/other", "state": "running"}, {"id": "@jane/hello", "state": "` + name + `", "error": "` + why + `"}]}`
}

func TestInstallWaitsUntilTheExtensionStaysUp(t *testing.T) {
	for name, c := range map[string]struct {
		lists        []string
		state, error string
	}{
		"runs":              {[]string{`{"extensions": []}`, state("installing", ""), state("starting", ""), state("running", "")}, "running", ""},
		"crashes later":     {[]string{state("installing", ""), state("running", ""), state("crashing", "It stopped with: NameError")}, "crashing", "It stopped with: NameError"},
		"apt could not":     {[]string{`{"extensions": [], "upload": {"extension": "@jane/hello", "error": "no space left"}}`}, "", "no space left"},
		"another zip waits": {[]string{`{"extensions": [{"id": "@jane/hello", "state": "running"}], "upload": {"extension": "@jane/other", "error": "x"}}`}, "running", ""},
	} {
		t.Run(name, func(t *testing.T) {
			d := fake(t, c.lists...)
			u, err := d.Upload(context.Background(), []byte("zip"))
			if err != nil || u.Permissions[0] != "Use the cameras" {
				t.Fatalf("got %v, %v", u, err)
			}
			e, err := d.Install(context.Background(), u)
			why := e.Error
			if err != nil {
				why = err.Error()
			}
			if e.State != c.state || why != c.error {
				t.Fatalf("got %+v, %v", e, err)
			}
		})
	}
}

func TestTheDroneSaysWhatIsWrong(t *testing.T) {
	d := fake(t, `{}`)
	if _, err := d.Upload(context.Background(), []byte("bad")); err == nil || !strings.Contains(err.Error(), "port: use a number\n  - id: write it") {
		t.Fatalf("got %v", err)
	}
	if text, err := d.Logs(context.Background(), "@jane/hello", 40); err != nil || text != "last 40" {
		t.Fatalf("got %q, %v", text, err)
	}
	if _, err := d.Logs(context.Background(), "@jane/none", 40); err == nil || !strings.Contains(err.Error(), "too old") {
		t.Fatalf("got %v", err)
	}
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	if _, err := (Drone{Address: gone.URL}).Logs(context.Background(), "@jane/hello", 1); err == nil || !strings.Contains(err.Error(), "doesn't answer") {
		t.Fatalf("got %v", err)
	}
}

func TestAddressesWorkWithAndWithoutHTTP(t *testing.T) {
	for address, url := range map[string]string{"aircast.local": "http://aircast.local", "192.168.1.7:8080": "http://192.168.1.7:8080", "https://drone.example/": "https://drone.example"} {
		if got := (Drone{Address: address}).URL(); got != url {
			t.Errorf("%s: got %s", address, got)
		}
	}
}
