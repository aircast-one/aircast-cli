package auth

import (
	"errors"
	"io"
	"os"
	"runtime"
	"strings"

	"github.com/pkg/browser"
)

func OpenBrowser(link string) error {
	if os.Getenv("SSH_CONNECTION") != "" {
		return errors.New("the browser would open on the other computer")
	}
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("this computer has no screen")
	}
	if !strings.HasPrefix(link, "https://") && !strings.HasPrefix(link, "http://") {
		return errors.New("not a web address")
	}
	browser.Stdout, browser.Stderr = io.Discard, io.Discard
	go func() { _ = browser.OpenURL(link) }()
	return nil
}
