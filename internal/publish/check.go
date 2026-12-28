package publish

import (
	"archive/zip"
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"maps"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	iconFile          = "icon.svg"
	screenshotFolder  = "screenshots/"
	maxFiles          = 5000
	maxListed         = 5
	maxUnpacked       = 200 << 20
	maxManifest       = 64 << 10
	maxIcon           = 8 << 10
	maxTexts          = 16 << 10
	maxScreenshots    = 5
	maxScreenshot     = 1 << 20
	maxScreenshotSide = 5000
	elfHeader         = 20
	elfMachineAt      = 18
	elf64             = 2
	elfARM64          = 183
)

var (
	elfMagic     = []byte("\x7fELF")
	Interpreters = []string{"python3", "node", "sh", "bash"}
)

func inspect(archive *zip.Reader) (Manifest, []string, error) {
	files, problems := usable(archive.File)
	if len(problems) > 0 {
		return Manifest{}, nil, problems
	}
	names := slices.Sorted(maps.Keys(files))
	raw, found := files[manifestFile]
	if !found {
		return Manifest{}, nil, fmt.Errorf("there is no %s in it", manifestFile)
	}
	if raw.UncompressedSize64 > maxManifest {
		return Manifest{}, nil, Problems{fmt.Sprintf("%s: use a file of %d KB or less", manifestFile, maxManifest>>10)}
	}
	text, err := contents(raw, maxManifest)
	if err != nil {
		return Manifest{}, nil, err
	}
	m, err := parseManifest(text)
	if err != nil {
		return Manifest{}, nil, err
	}
	problems = slices.Concat(m.problems(), iconProblems(m, files[iconFile], len(text)), programProblems(files, names), runProblems(m.Run, files), screenshotProblems(files, names))
	if len(problems) > 0 {
		return Manifest{}, nil, problems
	}
	return m, names, nil
}

func usable(all []*zip.File) (map[string]*zip.File, Problems) {
	all = slices.DeleteFunc(slices.Clone(all), func(f *zip.File) bool {
		return f.FileInfo().IsDir() || strings.HasPrefix(f.Name, "__MACOSX/") || path.Base(f.Name) == ".DS_Store"
	})
	if len(all) > maxFiles {
		return nil, Problems{fmt.Sprintf("the zip holds %d files, and the most is %d", len(all), maxFiles)}
	}
	folder := topFolder(all)
	files := make(map[string]*zip.File, len(all))
	var problems Problems
	var unpacked uint64
	for _, f := range all {
		name := strings.TrimPrefix(f.Name, folder)
		switch {
		case !filepath.IsLocal(name) || path.Clean(name) != name || strings.Contains(name, `\`) || hasControl(name):
			problems = append(problems, fmt.Sprintf("%q isn't a usable file name", name))
		case !f.Mode().IsRegular():
			problems = append(problems, name+" is a link or a special file, and only normal files are allowed")
		case files[name] != nil:
			problems = append(problems, name+" is in the zip twice")
		}
		files[name] = f
		unpacked += f.UncompressedSize64
	}
	if unpacked > maxUnpacked {
		problems = append(problems, fmt.Sprintf("the files take more than %d MB unpacked", maxUnpacked>>20))
	}
	return files, problems[:min(len(problems), maxListed)]
}

func topFolder(files []*zip.File) string {
	if len(files) == 0 || slices.ContainsFunc(files, func(f *zip.File) bool { return f.Name == manifestFile }) {
		return ""
	}
	folder, _, found := strings.Cut(files[0].Name, "/")
	if !found || slices.ContainsFunc(files, func(f *zip.File) bool { return !strings.HasPrefix(f.Name, folder+"/") }) {
		return ""
	}
	return folder + "/"
}

func contents(f *zip.File, most int64) ([]byte, error) {
	in, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = in.Close() }()
	return io.ReadAll(io.LimitReader(in, most))
}

func iconProblems(m Manifest, icon *zip.File, manifestSize int) Problems {
	drawn := []byte(m.Icon)
	if icon != nil {
		drawn, _ = contents(icon, maxIcon+1)
	}
	var p Problems
	if len(drawn) > maxIcon {
		p = append(p, fmt.Sprintf("%s: use a file of %d bytes or less", iconFile, maxIcon))
	}
	if len(drawn) > 0 && !bytes.Contains(drawn, []byte("<svg")) {
		p = append(p, iconFile+": this isn't an SVG picture")
	}
	if manifestSize+len(drawn) > maxTexts {
		p = append(p, manifestFile+": the texts and icon are too long together")
	}
	return p
}

func programProblems(files map[string]*zip.File, names []string) Problems {
	var p Problems
	for _, name := range names {
		head, _ := contents(files[name], elfHeader)
		if bytes.HasPrefix(head, elfMagic) && (len(head) < elfHeader || head[4] != elf64 || binary.LittleEndian.Uint16(head[elfMachineAt:]) != elfARM64) {
			p = append(p, name+" isn't built for the drone: build it for 64-bit ARM Linux (arm64)")
		}
	}
	return p[:min(len(p), maxListed)]
}

func runProblems(run []string, files map[string]*zip.File) Problems {
	if len(run) == 0 {
		return nil
	}
	program := run[0]
	if slices.Contains(Interpreters, program) {
		if len(run) < 2 {
			return Problems{"run: say which file " + program + " should start"}
		}
		if !strings.HasPrefix(run[1], "-") && files[run[1]] == nil {
			return Problems{"run: there is no " + run[1] + " in the zip"}
		}
		return nil
	}
	if files[program] == nil {
		return Problems{"run: there is no " + program + " in the zip"}
	}
	if head, _ := contents(files[program], elfHeader); !bytes.HasPrefix(head, elfMagic) && !bytes.HasPrefix(head, []byte("#!")) {
		return Problems{fmt.Sprintf(`run: %s isn't a program. Start a script with its language, like ["python3", "%s"]`, program, program)}
	}
	return nil
}

func screenshotProblems(files map[string]*zip.File, names []string) Problems {
	shots := slices.DeleteFunc(slices.Clone(names), func(name string) bool { return !strings.HasPrefix(name, screenshotFolder) })
	if len(shots) > maxScreenshots {
		return Problems{fmt.Sprintf("%s holds %d files, and the most is %d", screenshotFolder, len(shots), maxScreenshots)}
	}
	var p Problems
	for _, name := range shots {
		picture, _ := contents(files[name], maxScreenshot+1)
		size, _, err := image.DecodeConfig(bytes.NewReader(picture))
		switch {
		case len(picture) > maxScreenshot:
			p = append(p, fmt.Sprintf("%s: use a picture of %d MB or less", name, maxScreenshot>>20))
		case err != nil:
			p = append(p, name+": use a PNG or JPEG picture")
		case size.Width > maxScreenshotSide || size.Height > maxScreenshotSide:
			p = append(p, fmt.Sprintf("%s: use a picture of at most %d pixels on each side", name, maxScreenshotSide))
		}
	}
	return p
}

func (s Store) CheckDependencies(ctx context.Context, m Manifest) error {
	var p Problems
	for _, id := range slices.Sorted(maps.Keys(m.Dependencies)) {
		found, err := s.Find(ctx, id)
		switch oldest := m.Dependencies[id]; {
		case errors.Is(err, ErrNotListed):
			p = append(p, fmt.Sprintf("dependencies: %s isn't in the store", id))
		case err != nil:
			return err
		case older(found.Version, oldest):
			p = append(p, fmt.Sprintf("dependencies: the newest %s in the store is %s, not %s", id, found.Version, oldest))
		}
	}
	if len(p) > 0 {
		return p
	}
	return nil
}

func older(a, b string) bool {
	number := func(text string) int { n, _ := strconv.Atoi(text); return n }
	return slices.CompareFunc(strings.Split(a, "."), strings.Split(b, "."), func(x, y string) int { return cmp.Compare(number(x), number(y)) }) < 0
}
