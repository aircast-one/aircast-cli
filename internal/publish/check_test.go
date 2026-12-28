package publish

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func bundle(t *testing.T, changes map[string]any, files map[string]string) string {
	t.Helper()
	manifest := map[string]any{
		"id": "@jane/hello-drone", "version": "0.1.0", "name": "Hello drone", "author": "Jane Doe",
		"summary": "Shows the flight mode on a web page.", "run": []string{"python3", "hello.py"}, "port": 8090,
	}
	for name, value := range changes {
		manifest[name] = value
	}
	raw, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	all := map[string]string{"extension.json": string(raw), "hello.py": "print('hello')\n"}
	for name, text := range files {
		all[name] = text
	}
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for name, text := range all {
		w, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = io.WriteString(w, text); err != nil {
			t.Fatal(err)
		}
	}
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "hello.zip")
	if err = os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func expect(t *testing.T, err error, problem string) {
	t.Helper()
	if problem == "" && err != nil {
		t.Errorf("refused: %s", err)
	}
	if problem != "" && (err == nil || !strings.Contains(err.Error(), problem)) {
		t.Errorf("want %q, got %v", problem, err)
	}
}

func TestManifestsAreCheckedAsTheDroneAndTheStoreDo(t *testing.T) {
	raw, err := os.ReadFile("testdata/manifests.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name    string         `json:"name"`
		Changes map[string]any `json:"changes"`
		Problem string         `json:"problem"`
	}
	if err = json.Unmarshal(raw, &cases); err != nil || len(cases) == 0 {
		t.Fatalf("%d cases, %v", len(cases), err)
	}
	for _, c := range cases {
		t.Run(c.Name, func(t *testing.T) {
			_, err := Open(bundle(t, c.Changes, nil))
			expect(t, err, c.Problem)
		})
	}
}

func TestZipsAreCheckedAsTheStoreDoes(t *testing.T) {
	elf := func(class, machine byte) string {
		return "\x7fELF" + string([]byte{class}) + strings.Repeat("\x00", 13) + string([]byte{machine, 0})
	}
	for name, c := range map[string]struct {
		changes map[string]any
		files   map[string]string
		problem string
	}{
		"arm64 program":              {map[string]any{"run": []string{"hello"}}, map[string]string{"hello": elf(2, 183)}, ""},
		"program for a PC":           {map[string]any{"run": []string{"hello"}}, map[string]string{"hello": elf(2, 62)}, "hello isn't built for the drone"},
		"program for both drones":    {map[string]any{"run": []string{"hello"}}, map[string]string{"arm64/hello": elf(2, 183), "armhf/hello": elf(1, 40)}, ""},
		"program for one of two":     {map[string]any{"run": []string{"hello"}}, map[string]string{"arm64/hello": elf(2, 183), "armhf/other": elf(1, 40)}, "there is no hello in the zip"},
		"program that isn't there":   {map[string]any{"run": []string{"python3", "main.py"}}, nil, "there is no main.py"},
		"script without a language":  {map[string]any{"run": []string{"hello.py"}}, nil, `["python3", "hello.py"]`},
		"language without a script":  {map[string]any{"run": []string{"node"}}, nil, "which file node should start"},
		"icon":                       {nil, map[string]string{"icon.svg": "<svg/>"}, ""},
		"icon of another kind":       {nil, map[string]string{"icon.svg": "\x89PNG"}, "isn't an SVG"},
		"long icon":                  {nil, map[string]string{"icon.svg": "<svg>" + strings.Repeat(" ", maxIcon)}, "8192 bytes"},
		"screenshot of another kind": {nil, map[string]string{"screenshots/1.png": "GIF89a"}, "screenshots/1.png: use a PNG or JPEG"},
		"too many screenshots":       {nil, map[string]string{"screenshots/1": "", "screenshots/2": "", "screenshots/3": "", "screenshots/4": "", "screenshots/5": "", "screenshots/6": ""}, "the most is 5"},
		"path out of the folder":     {nil, map[string]string{"../evil": ""}, "isn't a usable file name"},
		"Aircast as the author":      {map[string]any{"author": "Aircast team"}, nil, "author: write your own name"},
		"Aircast in the name":        {map[string]any{"name": "Aircast gimbal"}, nil, "name: leave out Aircast"},
		"misspelled field":           {map[string]any{"permission": []string{"drone"}}, nil, `unknown field "permission"`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Open(bundle(t, c.changes, c.files))
			expect(t, err, c.problem)
		})
	}
}

func TestDependenciesAreLookedUpInTheStore(t *testing.T) {
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/extensions/catalog/@aircast/siyi" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"id": "@aircast/siyi", "name": "SIYI camera", "version": "0.10.0+SNAPSHOT.1"}`)
	}))
	defer store.Close()
	for name, c := range map[string]struct {
		needs   map[string]string
		problem string
	}{
		"nothing":         {nil, ""},
		"same version":    {map[string]string{"@aircast/siyi": "0.10.0"}, ""},
		"older is enough": {map[string]string{"@aircast/siyi": "0.9.0"}, ""},
		"too old":         {map[string]string{"@aircast/siyi": "0.11.0"}, "the newest @aircast/siyi in the store is 0.10.0, not 0.11.0"},
		"unknown":         {map[string]string{"@jane/nope": "1.0.0"}, "@jane/nope isn't in the store"},
	} {
		t.Run(name, func(t *testing.T) {
			expect(t, NewStore(store.URL, "").CheckDependencies(context.Background(), Manifest{Dependencies: c.needs}), c.problem)
		})
	}
}
