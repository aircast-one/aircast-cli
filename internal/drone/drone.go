package drone

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"
)

const (
	patience  = 2 * time.Minute
	maxAnswer = 16 << 20
	Running   = "running"
)

var busy = []string{"", "installing", "updating", "starting"}

type Drone struct {
	Address string
	Pause   time.Duration
}

type Upload struct {
	ID          string   `json:"id"`
	Extension   string   `json:"extension"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	Permissions []string `json:"permissions"`
	Error       string   `json:"error"`
}

type Extension struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Error string `json:"error"`
	Port  int    `json:"port"`
}

func (d Drone) Upload(ctx context.Context, archive []byte) (Upload, error) {
	var u Upload
	return u, d.call(ctx, http.MethodPost, "/uploads", archive, &u)
}

func (d Drone) Install(ctx context.Context, u Upload) (Extension, error) {
	if err := d.call(ctx, http.MethodPost, "/uploads/"+u.ID+"/install", nil, &struct{}{}); err != nil {
		return Extension{}, err
	}
	if found, err := d.settled(ctx, u.Extension); err != nil || found.State != Running {
		return found, err
	}
	return d.settled(ctx, u.Extension)
}

func (d Drone) settled(ctx context.Context, id string) (Extension, error) {
	for {
		select {
		case <-ctx.Done():
			return Extension{}, ctx.Err()
		case <-time.After(d.Pause):
		}
		var now struct {
			Extensions []Extension `json:"extensions"`
			Upload     *Upload     `json:"upload"`
		}
		if err := d.call(ctx, http.MethodGet, "", nil, &now); err != nil {
			return Extension{}, err
		}
		if now.Upload != nil && now.Upload.Extension == id && now.Upload.Error != "" {
			return Extension{}, errors.New(now.Upload.Error)
		}
		n := slices.IndexFunc(now.Extensions, func(e Extension) bool { return e.ID == id })
		if n >= 0 && !slices.Contains(busy, now.Extensions[n].State) {
			return now.Extensions[n], nil
		}
	}
}

func (d Drone) Logs(ctx context.Context, id string, lines int) (string, error) {
	raw, err := d.send(ctx, http.MethodGet, fmt.Sprintf("/%s/logs?lines=%d", id, lines), nil)
	return string(raw), err
}

func (d Drone) call(ctx context.Context, method, path string, body []byte, into any) error {
	raw, err := d.send(ctx, method, path, body)
	if err != nil {
		return err
	}
	if err = json.Unmarshal(raw, into); err != nil {
		return fmt.Errorf("%s isn't an Aircast drone, or its software is too old", d.Address)
	}
	return nil
}

func (d Drone) send(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, patience)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, d.URL()+"/api/v1/extensions"+path, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("%s doesn't answer. Check that it is on and on your network, or use its IP address: %w", d.Address, err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAnswer))
	if err != nil {
		return nil, err
	}
	if res.StatusCode/100 == 2 {
		return raw, nil
	}
	var why struct {
		Error    string   `json:"error"`
		Problems []string `json:"problems"`
	}
	_ = json.Unmarshal(raw, &why)
	return nil, errors.New(cmp.Or(strings.Join(why.Problems, "\n  - "), why.Error, d.Address+" answered "+res.Status+": its software may be too old for this"))
}

func (d Drone) URL() string {
	if strings.Contains(d.Address, "://") {
		return strings.TrimSuffix(d.Address, "/")
	}
	return "http://" + d.Address
}
