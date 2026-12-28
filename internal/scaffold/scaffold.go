package scaffold

import (
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

//go:embed all:template
var files embed.FS

var idPattern = regexp.MustCompile(`^@([a-z][a-z0-9]*(?:-[a-z0-9]+)*)/([a-z][a-z0-9]*(?:-[a-z0-9]+)*)$`)

func Create(id string) (string, error) {
	parts := idPattern.FindStringSubmatch(id)
	if parts == nil {
		return "", fmt.Errorf("%q isn't an extension name: write @, your Aircast username, a slash and a name, like @jane/hello-drone", id)
	}
	folder := parts[2]
	if err := os.Mkdir(folder, 0o755); errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("there is already a %s here", folder)
	} else if err != nil {
		return "", err
	}
	template, err := fs.Sub(files, "template")
	if err != nil {
		return "", err
	}
	title := strings.ReplaceAll(folder, "-", " ")
	fill := strings.NewReplacer("%ID%", id, "%OWNER%", parts[1], "%NAME%", strings.ToUpper(title[:1])+title[1:])
	return folder, fs.WalkDir(template, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil || entry.IsDir() {
			return err
		}
		text, err := fs.ReadFile(template, name)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(folder, name), []byte(fill.Replace(string(text))), 0o644)
	})
}
