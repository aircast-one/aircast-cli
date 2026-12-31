package publish

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAnOutlineHoldsTheTextsAndOnlyTheStartOfPrograms(t *testing.T) {
	folder := t.TempDir()
	program := "\x7fELF" + strings.Repeat("a", 3<<20)
	for name, text := range map[string]string{
		"extension.json": `{"id": "@jane/hello"}` + strings.Repeat(" ", 500), "icon.svg": "<svg>" + strings.Repeat(" ", 500),
		"arm64/hello": program, "screenshots/1.png": strings.Repeat("p", 500), "notes.txt": strings.Repeat("n", 500),
	} {
		file := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	p, err := Open(folder)
	if err != nil {
		t.Fatal(err)
	}
	if p.unpacked() < 3<<20 {
		t.Errorf("says %d bytes unpacked", p.unpacked())
	}
	raw, err := p.outline()
	if err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"extension.json": 521, "icon.svg": 505, "arm64/hello": 64, "screenshots/1.png": 500, "notes.txt": 64}
	if len(archive.File) != len(want) {
		t.Errorf("holds %d files, want %d", len(archive.File), len(want))
	}
	for _, f := range archive.File {
		in, err := f.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, _ := io.ReadAll(in)
		_ = in.Close()
		if len(text) != want[f.Name] || f.Mode()&0o100 == 0 {
			t.Errorf("%s has %d bytes and mode %s, want %d", f.Name, len(text), f.Mode(), want[f.Name])
		}
	}
}

func TestOutlinesStaySmall(t *testing.T) {
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	picture := bytes.Repeat([]byte("p"), 2<<20)
	for _, name := range strings.Split("abcdefghijklmnop", "") {
		w, err := archive.CreateHeader(&zip.FileHeader{Name: "screenshots/" + name, Method: zip.Deflate})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.Write(picture); err != nil {
			t.Fatal(err)
		}
	}
	w, err := archive.Create(manifestFile)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = io.WriteString(w, "{}")
	if err = archive.Close(); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "big.zip")
	if err = os.WriteFile(file, out.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	p, err := Open(file)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := p.outline()
	if err != nil {
		t.Fatal(err)
	}
	small, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if all := (Package{files: small.File}).unpacked(); all > outlineBytes+wholeBytes || len(small.File) != 17 {
		t.Errorf("%d files of %d bytes", len(small.File), all)
	}
}
