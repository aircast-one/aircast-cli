package publish

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

const (
	manifestFile = "extension.json"
	maxZip       = 50 << 20
)

var leftOut = []string{"__pycache__", "node_modules", "dist", "AGENTS.md", "CLAUDE.md"}

type Package struct {
	Manifest Manifest
	Files    []string
	Zip      []byte
}

func Open(source string) (Package, error) {
	info, err := os.Stat(source)
	if err != nil {
		return Package{}, err
	}
	raw, err := read(source, info.IsDir())
	if err != nil {
		return Package{}, err
	}
	if len(raw) > maxZip {
		return Package{}, fmt.Errorf("the zip is %d MB, and the store takes up to %d MB", len(raw)>>20, maxZip>>20)
	}
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return Package{}, fmt.Errorf("%s isn't a zip file", source)
	}
	manifest, files, err := inspect(archive)
	if err != nil {
		return Package{}, err
	}
	return Package{Manifest: manifest, Files: files, Zip: raw}, nil
}

func ReadManifest(folder string) (Manifest, error) {
	raw, err := os.ReadFile(filepath.Join(folder, manifestFile))
	if errors.Is(err, fs.ErrNotExist) {
		return Manifest{}, fmt.Errorf("there is no %s here: run this in your extension's folder", manifestFile)
	} else if err != nil {
		return Manifest{}, err
	}
	m, err := parseManifest(raw)
	if err != nil {
		return Manifest{}, err
	}
	if p := m.problems(); len(p) > 0 {
		return Manifest{}, p
	}
	return m, nil
}

func read(source string, folder bool) ([]byte, error) {
	if folder {
		return pack(os.DirFS(source))
	}
	f, err := os.Open(source)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, maxZip+1))
}

func pack(folder fs.FS) ([]byte, error) {
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	err := fs.WalkDir(folder, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if name != "." && (strings.HasPrefix(entry.Name(), ".") || slices.Contains(leftOut, entry.Name())) {
			if entry.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		return add(archive, folder, name, entry)
	})
	err = errors.Join(err, archive.Close())
	return out.Bytes(), err
}

func add(archive *zip.Writer, folder fs.FS, name string, entry fs.DirEntry) error {
	info, err := entry.Info()
	if err != nil {
		return err
	}
	header, err := zip.FileInfoHeader(info)
	if err != nil {
		return err
	}
	header.Name, header.Method = name, zip.Deflate
	target, err := archive.CreateHeader(header)
	if err != nil {
		return err
	}
	f, err := folder.Open(name)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	_, err = io.Copy(target, f)
	return err
}
