package scaffold

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"slices"
	"strings"
)

const (
	requirements = "requirements.txt"
	manifest     = "extension.json"
	dronePython  = "3.13"
)

func Install(ctx context.Context, out io.Writer, libraries []string) error {
	if at := slices.IndexFunc(libraries, func(l string) bool { return strings.HasPrefix(l, "-") }); at >= 0 {
		return fmt.Errorf("%s isn't a library", libraries[at])
	}
	if _, err := os.Stat(manifest); err != nil {
		return fmt.Errorf("there is no %s here: run this in your extension's folder", manifest)
	}
	listed, err := os.ReadFile(requirements)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if len(listed) == 0 && len(libraries) == 0 {
		return fmt.Errorf("say which library to install, like aircast-cli install pyserial")
	}
	args := []string{
		"-m", "pip", "install", "--target", "lib", "--upgrade", "--no-compile", "--disable-pip-version-check",
		"--only-binary=:all:", "--implementation", "cp", "--python-version", dronePython,
		"--platform", "manylinux_2_34_aarch64", "--platform", "manylinux_2_28_aarch64", "--platform", "manylinux2014_aarch64",
	}
	if len(listed) > 0 {
		args = append(args, "-r", requirements)
	}
	pip := exec.CommandContext(ctx, "python3", append(args, libraries...)...)
	pip.Stdout, pip.Stderr = out, out
	if err = pip.Run(); errors.Is(err, exec.ErrNotFound) {
		return errors.New("this needs Python 3 on your computer")
	} else if err != nil {
		return fmt.Errorf("pip could not install them for the drone: %w", err)
	}
	return os.WriteFile(requirements, []byte(withLibraries(string(listed), libraries)), 0o644)
}

func withLibraries(listed string, libraries []string) string {
	lines := strings.FieldsFunc(listed, func(r rune) bool { return r == '\n' || r == '\r' })
	for _, l := range libraries {
		if !slices.Contains(lines, l) {
			lines = append(lines, l)
		}
	}
	return strings.Join(lines, "\n") + "\n"
}
