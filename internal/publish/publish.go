package publish

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	patience    = 10 * time.Minute
	uploadTries = 8
)

var (
	ErrSignedOut = errors.New("you are signed out")
	ErrNotListed = errors.New("it isn't in the store")
	ErrNoStore   = errors.New("this server has no extension store yet")
)

type Problems []string

func (p Problems) Error() string {
	return "there is something to fix:\n  - " + strings.Join(p, "\n  - ")
}

type Store struct {
	address string
	token   string
	client  *http.Client
}

func NewStore(address, token string) Store {
	return Store{address: strings.TrimSuffix(address, "/") + "/v1/extensions", token: token, client: &http.Client{Timeout: patience}}
}

func (s Store) Send(ctx context.Context, archive []byte) error {
	var upload struct {
		ID  string `json:"id"`
		URL string `json:"upload_url"`
	}
	if err := s.post(ctx, "/uploads", map[string]int{"bytes": len(archive)}, &upload); err != nil {
		return err
	}
	if err := s.put(ctx, upload.URL, archive); err != nil {
		return err
	}
	return s.post(ctx, "/uploads/"+upload.ID+"/submit", nil, &struct{}{})
}

func (s Store) put(ctx context.Context, address string, archive []byte) error {
	var broken error
	for range uploadTries {
		req, err := http.NewRequestWithContext(ctx, http.MethodPut, address, bytes.NewReader(archive))
		if err != nil {
			return err
		}
		res, err := s.client.Do(req)
		if err == nil {
			return stored(res)
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		broken = withoutAddress(err)
	}
	return fmt.Errorf("the upload broke off %d times, check your internet connection: %w", uploadTries, broken)
}

func stored(res *http.Response) error {
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("upload the zip: the server answered %s", res.Status)
	}
	return nil
}

func withoutAddress(err error) error {
	var failed *url.Error
	if errors.As(err, &failed) {
		return failed.Err
	}
	return err
}

func (s Store) post(ctx context.Context, path string, body, answer any) error {
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.address+path, bytes.NewReader(raw))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+s.token)
	res, err := s.client.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode/100 != 2 {
		return refusal(res)
	}
	return json.NewDecoder(res.Body).Decode(answer)
}

func refusal(res *http.Response) error {
	var why struct {
		Message  string   `json:"message"`
		Problems Problems `json:"problems"`
	}
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	_ = json.Unmarshal(raw, &why)
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return ErrSignedOut
	case res.StatusCode == http.StatusNotFound:
		return ErrNoStore
	case len(why.Problems) > 0:
		return why.Problems
	case why.Message != "":
		return errors.New(why.Message)
	}
	return fmt.Errorf("the server answered %s", res.Status)
}
