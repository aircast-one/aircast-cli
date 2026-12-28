package main

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavliha/aircast/aircast-cli/internal/publish"
	"github.com/pavliha/aircast/aircast-cli/internal/scaffold"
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
	if got := strings.Join(p.Files, " "); p.ID != "@jane/battery-watch" || p.Version != "0.1.0" || got != "extension.json icon.svg main.py" {
		t.Errorf("made %s %s with %s", p.ID, p.Version, got)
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

func fakePip(t *testing.T, script string) string {
	t.Helper()
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "python3"), []byte("#!/bin/sh\n"+script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	t.Chdir(t.TempDir())
	if err := os.WriteFile("extension.json", []byte(helloManifest), 0o600); err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestInstallGetsLibrariesForTheDroneAndRemembersThem(t *testing.T) {
	bin := fakePip(t, `echo "$@" > "${0%/*}/asked"`)
	for _, libraries := range [][]string{{"pyserial"}, {"pyserial", "smbus2==0.5.0"}, nil} {
		if err := scaffold.Install(t.Context(), io.Discard, libraries); err != nil {
			t.Fatal(err)
		}
	}
	listed, _ := os.ReadFile("requirements.txt")
	asked, _ := os.ReadFile(filepath.Join(bin, "asked"))
	if string(listed) != "pyserial\nsmbus2==0.5.0\n" {
		t.Errorf("remembered %q", listed)
	}
	if !strings.Contains(string(asked), "aarch64") || !strings.HasSuffix(strings.TrimSpace(string(asked)), "-r requirements.txt") {
		t.Errorf("asked pip for %s", asked)
	}
}

func TestInstallForgetsALibraryThatFailed(t *testing.T) {
	fakePip(t, "exit 1")
	if err := scaffold.Install(t.Context(), io.Discard, []string{"nonsense"}); err == nil {
		t.Error("said a failed library is installed")
	}
	if _, err := os.Stat("requirements.txt"); err == nil {
		t.Error("remembered a library that isn't there")
	}
}
