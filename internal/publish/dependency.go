package publish

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"

	"github.com/tidwall/pretty"
	"github.com/tidwall/sjson"
)

type Extension struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Name    string `json:"name"`
}

func (s Store) Find(ctx context.Context, id string) (Extension, error) {
	owner, name, named := strings.Cut(id, "/")
	if !named || !strings.HasPrefix(owner, "@") || name == "" {
		return Extension{}, fmt.Errorf("%q isn't an extension: write it like @jane/hello-drone", id)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.extensions()+"/catalog/"+url.PathEscape(owner)+"/"+url.PathEscape(name), nil)
	if err != nil {
		return Extension{}, err
	}
	res, err := s.client.Do(req)
	if err != nil {
		return Extension{}, err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode == http.StatusNotFound {
		return Extension{}, fmt.Errorf("%s: %w", id, ErrNotListed)
	}
	if res.StatusCode/100 != 2 {
		return Extension{}, refusal(res)
	}
	var found Extension
	if err = json.NewDecoder(res.Body).Decode(&found); err != nil {
		return Extension{}, err
	}
	if found.ID != id || found.Version == "" {
		return Extension{}, fmt.Errorf("the store gave a wrong answer for %s", id)
	}
	if at := strings.IndexAny(found.Version, "+~-"); at >= 0 {
		found.Version = found.Version[:at]
	}
	return found, nil
}

func Depend(found ...Extension) error {
	raw, err := os.ReadFile(manifestFile)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("there is no %s here: run this in your extension's folder", manifestFile)
	} else if err != nil {
		return err
	}
	var own struct {
		ID           string            `json:"id"`
		Dependencies map[string]string `json:"dependencies"`
	}
	if err = json.Unmarshal(raw, &own); err != nil {
		return fmt.Errorf("%s can't be read: %w", manifestFile, err)
	}
	if own.Dependencies == nil {
		own.Dependencies = map[string]string{}
	}
	for _, e := range found {
		if e.ID == own.ID {
			return fmt.Errorf("%s is this extension", e.ID)
		}
		own.Dependencies[e.ID] = e.Version
	}
	if raw, err = sjson.SetBytes(raw, "dependencies", own.Dependencies); err != nil {
		return err
	}
	return os.WriteFile(manifestFile, pretty.Pretty(raw), 0o644)
}
