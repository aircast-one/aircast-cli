package publish

import (
	"archive/zip"
	"bytes"
	"context"
	"io"
	"net/http"
	"path"
	"slices"
	"strconv"
	"strings"
)

const (
	headBytes    = 64
	wholeBytes   = 1<<20 + 1
	outlineBytes = 8 << 20
)

var readWhole = []string{manifestFile, "icon.svg", "openapi.json"}

func (s Store) Check(ctx context.Context, p Package) error {
	outline, err := p.outline()
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.extensions()+"/check?unpacked="+strconv.FormatUint(p.unpacked(), 10), bytes.NewReader(outline))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/zip")
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return refusal(res)
	}
	return nil
}

func (p Package) unpacked() uint64 {
	var all uint64
	for _, f := range p.files {
		all += f.UncompressedSize64
	}
	return all
}

func (p Package) outline() ([]byte, error) {
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	left := int64(outlineBytes)
	for _, f := range p.files {
		most := int64(headBytes)
		if whole(f.Name) && left >= wholeBytes {
			most = wholeBytes
		}
		written, err := addStart(archive, f, most)
		if err != nil {
			return nil, err
		}
		left -= written
	}
	err := archive.Close()
	return out.Bytes(), err
}

func whole(name string) bool {
	return slices.Contains(readWhole, path.Base(name)) || strings.Contains("/"+name, "/screenshots/")
}

func addStart(archive *zip.Writer, f *zip.File, most int64) (int64, error) {
	header := &zip.FileHeader{Name: f.Name, Method: zip.Deflate}
	header.SetMode(f.Mode())
	target, err := archive.CreateHeader(header)
	if err != nil {
		return 0, err
	}
	in, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer func() { _ = in.Close() }()
	return io.Copy(target, io.LimitReader(in, most))
}
