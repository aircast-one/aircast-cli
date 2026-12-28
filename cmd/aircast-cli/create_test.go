package main

import (
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aircast-one/aircast-cli/internal/publish"
	"github.com/aircast-one/aircast-cli/internal/scaffold"
)

func TestCreateMakesAnExtensionThatCanBePublished(t *testing.T) {
	t.Chdir(t.TempDir())
	folder, err := scaffold.Create("@jane/battery-watch")
	if err != nil {
		t.Fatal(err)
	}
	p, err := publish.Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(p.Files, " "); p.Manifest.ID != "@jane/battery-watch" || p.Manifest.Version != "0.1.0" || got != "extension.json icon.svg main.py" {
		t.Errorf("made %s %s with %s", p.Manifest.ID, p.Manifest.Version, got)
	}
	for _, name := range []string{"extension.json", "main.py"} {
		text, _ := os.ReadFile(filepath.Join(folder, name))
		if strings.Contains(string(text), "%NAME%") || !strings.Contains(string(text), "Battery watch") {
			t.Errorf("%s isn't filled in:\n%s", name, text)
		}
	}
	if _, err = scaffold.Create("@jane/battery-watch"); err == nil {
		t.Error("wrote over a folder that was there")
	}
}

func TestCreateRefusesABadName(t *testing.T) {
	t.Chdir(t.TempDir())
	for _, id := range []string{"battery-watch", "@jane", "@jane/../up", "@Jane/watch", "@jane/a/b"} {
		if _, err := scaffold.Create(id); err == nil {
			t.Errorf("took %q", id)
		}
	}
}

func TestInstallAddsExtensionsThisOneNeeds(t *testing.T) {
	t.Chdir(t.TempDir())
	store := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		version, listed := map[string]string{"/v1/extensions/catalog/@aircast/siyi": "0.3.0+SNAPSHOT.20261227225836", "/v1/extensions/catalog/@jane/hello-drone": "0.1.0"}[r.URL.Path]
		if !listed {
			http.NotFound(w, r)
			return
		}
		_, _ = fmt.Fprintf(w, `{"id":%q,"version":%q,"name":"SIYI camera"}`, strings.TrimPrefix(r.URL.Path, "/v1/extensions/catalog/"), version)
	}))
	defer store.Close()
	const before = `{"id":"@jane/hello-drone","run":["bin/hello"],"dependencies":{"@john/lens":"1.0.0","@aircast/siyi":"0.1.0"},"port":8090}`
	if err := install(t.Context(), io.Discard, store.URL, []string{"@aircast/siyi"}); err == nil {
		t.Error("worked outside an extension's folder")
	}
	if err := os.WriteFile("extension.json", []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"@john/missing", "@jane/hello-drone", "siyi", "@aircast/"} {
		if err := install(t.Context(), io.Discard, store.URL, []string{"@aircast/siyi", id}); err == nil {
			t.Errorf("took %s", id)
		}
	}
	if same, _ := os.ReadFile("extension.json"); string(same) != before {
		t.Errorf("a failed install changed the file:\n%s", same)
	}
	if err := install(t.Context(), io.Discard, store.URL, []string{"@aircast/siyi"}); err != nil {
		t.Fatal(err)
	}
	const want = `{
  "id": "@jane/hello-drone",
  "run": ["bin/hello"],
  "dependencies": {"@aircast/siyi": "0.3.0", "@john/lens": "1.0.0"},
  "port": 8090
}
`
	if got, _ := os.ReadFile("extension.json"); string(got) != want {
		t.Errorf("wrote:\n%s", got)
	}
}
