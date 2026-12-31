package publish

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

const (
	manifestFile = "extension.json"
)

var leftOut = []string{"__pycache__", "node_modules", "dist", "AGENTS.md", "CLAUDE.md"}

type Package struct {
	Manifest Manifest
	Files    []string
	Zip      []byte
	files    []*zip.File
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
	archive, err := zip.NewReader(bytes.NewReader(raw), int64(len(raw)))
	if err != nil {
		return Package{}, fmt.Errorf("%s isn't a zip file", source)
	}
	files := slices.DeleteFunc(slices.Clone(archive.File), func(f *zip.File) bool { return f.FileInfo().IsDir() })
	names := make([]string, len(files))
	for n, f := range files {
		names[n] = f.Name
	}
	manifest, err := manifestIn(files)
	if err != nil {
		return Package{}, err
	}
	return Package{Manifest: manifest, Files: names, Zip: raw, files: files}, nil
}

func manifestIn(files []*zip.File) (Manifest, error) {
	n := slices.IndexFunc(files, func(f *zip.File) bool { return f.Name == manifestFile })
	if n < 0 {
		n = slices.IndexFunc(files, func(f *zip.File) bool { return path.Base(f.Name) == manifestFile && strings.Count(f.Name, "/") == 1 })
	}
	if n < 0 {
		return Manifest{}, fmt.Errorf("there is no %s in it", manifestFile)
	}
	in, err := files[n].Open()
	if err != nil {
		return Manifest{}, err
	}
	defer func() { _ = in.Close() }()
	text, err := io.ReadAll(io.LimitReader(in, wholeBytes))
	if err != nil {
		return Manifest{}, err
	}
	return parseManifest(text)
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
	if len(m.Run) == 0 {
		return Manifest{}, fmt.Errorf("%s: say in run what to start, like [\"python3\", \"main.py\"]", manifestFile)
	}
	return m, nil
}

func read(source string, folder bool) ([]byte, error) {
	if folder {
		return pack(os.DirFS(source))
	}
	return os.ReadFile(source)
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
