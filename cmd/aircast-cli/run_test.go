package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aircast-one/aircast-cli/internal/drone"
	"github.com/aircast-one/aircast-cli/internal/scaffold"
)

type screen struct {
	mu    sync.Mutex
	text  bytes.Buffer
	until string
	seen  func()
}

func (s *screen) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n, err := s.text.Write(p)
	if s.until != "" && strings.Contains(s.text.String(), s.until) {
		s.seen()
	}
	return n, err
}

func program(t *testing.T, code string) {
	t.Helper()
	if _, err := exec.LookPath("sh"); err != nil {
		t.Fatal(err)
	}
	t.Chdir(t.TempDir())
	if err := os.WriteFile("main.sh", []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("extension.json", []byte(`{"id": "@jane/hello", "version": "0.1.0", "name": "Hello", "author": "Jane", "summary": "Says hello.", "run": ["sh", "main.sh"], "port": 8090}`), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunGivesTheProgramASimulatedDrone(t *testing.T) {
	program(t, `echo "$AIRCASTD_API"; test -d "$STATE_DIRECTORY" && test -d "$RUNTIME_DIRECTORY" && echo ready; exec sleep 60`)
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	out := &screen{until: "\nready\n", seen: stop}
	if err := simulate(ctx, out, "."); err != nil {
		t.Fatalf("Ctrl+C is not a failure: %s", err)
	}
	if text := out.text.String(); !strings.Contains(text, "\nhttp://127.0.0.1:") || !strings.Contains(text, "http://localhost:8090") {
		t.Errorf("printed:\n%s", text)
	}
	if _, err := os.Stat(stateFolder); err != nil {
		t.Errorf("its files are gone: %s", err)
	}
}

func TestRunSaysWhyTheProgramStopped(t *testing.T) {
	for code, why := range map[string]string{"exit 3": "exit status 3", "true": "ended by itself"} {
		program(t, code)
		if err := simulate(t.Context(), io.Discard, "."); err == nil || !strings.Contains(err.Error(), why) {
			t.Errorf("%s: got %v", code, err)
		}
	}
	program(t, "")
	if err := os.WriteFile("extension.json", []byte(`{"id": "hello"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := simulate(t.Context(), io.Discard, "."); err == nil || !strings.Contains(err.Error(), "say in run what to start") {
		t.Errorf("got %v", err)
	}
}

func TestRunOnADronePrintsTheLogOfACrash(t *testing.T) {
	program(t, "echo hello")
	for state, want := range map[string]string{"running": "✓ Running: http://", "crashing": "NameError on line 3"} {
		mux := http.NewServeMux()
		mux.HandleFunc("POST /api/v1/extensions/uploads", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, `{"id": "u1", "extension": "@jane/hello", "name": "Hello", "version": "0.1.0", "permissions": ["Show a web page"]}`)
		})
		mux.HandleFunc("POST /api/v1/extensions/uploads/u1/install", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{}`) })
		mux.HandleFunc("GET /api/v1/extensions", func(w http.ResponseWriter, _ *http.Request) {
			_, _ = fmt.Fprintf(w, `{"extensions": [{"id": "@jane/hello", "state": %q}]}`, state)
		})
		mux.HandleFunc("GET /api/v1/extensions/@jane/hello/logs", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, "NameError on line 3\n") })
		server := httptest.NewServer(mux)
		var out bytes.Buffer
		err := deploy(t.Context(), &out, ".", drone.Drone{Address: server.URL, Pause: time.Millisecond})
		server.Close()
		if (err == nil) != (state == "running") || !strings.Contains(out.String(), want) || !strings.Contains(out.String(), "  - Show a web page") {
			t.Errorf("%s: %v\n%s", state, err, &out)
		}
	}
}

func TestTheGuideForAIsMatchesTheTool(t *testing.T) {
	t.Chdir(t.TempDir())
	folder, err := scaffold.Create("@jane/battery-watch")
	if err != nil {
		t.Fatal(err)
	}
	guide, err := os.ReadFile(folder + "/AGENTS.md")
	if err != nil {
		t.Fatal(err)
	}
	text := string(guide)
	for name := range commands {
		if name != "create" && !strings.Contains(text, "aircast-cli "+name) {
			t.Errorf("AGENTS.md doesn't mention %s", name)
		}
	}
	if !strings.Contains(text, simulatorAddress) || !strings.Contains(text, "extensions/@jane/battery-watch/page") || strings.Contains(text, "%") && strings.Contains(text, "%ID%") {
		t.Error("AGENTS.md has a wrong address or name")
	}
	for block := range strings.SplitSeq(text, "```json\n") {
		sample, _, _ := strings.Cut(block, "```")
		if strings.HasPrefix(strings.TrimSpace(sample), "{") && !json.Valid([]byte(sample)) {
			t.Errorf("not JSON:\n%s", sample)
		}
	}
}
