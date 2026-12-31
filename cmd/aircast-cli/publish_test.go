package main

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aircast-one/aircast-cli/internal/auth"
)

const helloManifest = `{"id": "@jane/hello-drone", "version": "0.1.0", "name": "Hello drone", "author": "Jane", "summary": "Says hello.", "run": ["python3", "main.py"]}`

type fakeStore struct {
	*httptest.Server
	uploaded []byte
	checked  []byte
	refuses  string
	tokens   []map[string]any
	signIns  int
	breaks   int
	answer   func(w http.ResponseWriter)
}

func newFakeStore(t *testing.T) *fakeStore {
	t.Helper()
	s := &fakeStore{answer: func(w http.ResponseWriter) { w.WriteHeader(http.StatusCreated); _, _ = io.WriteString(w, "{}") }}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
	mux.HandleFunc("POST /v1/oauth2/cli/code", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"device_code": "d", "user_code": "ABC", "expires_in": 60, "interval": 1})
	})
	mux.HandleFunc("POST /v1/oauth2/cli/token", func(w http.ResponseWriter, _ *http.Request) {
		s.signIns++
		reply(w, map[string]any{"access_token": "good"})
	})
	mux.HandleFunc("POST /v1/extensions/check", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("a check needs no account")
		}
		s.checked, _ = io.ReadAll(r.Body)
		if s.refuses != "" {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, s.refuses)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/extensions/uploads", func(w http.ResponseWriter, r *http.Request) {
		id, secret, _ := r.BasicAuth()
		if r.Header.Get("Authorization") != "Bearer good" && id+":"+secret != "github:s3cr3t" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]string{"id": "u1", "upload_url": s.URL + "/bucket"})
	})
	mux.HandleFunc("GET /v1/oauth2/clients", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, append([]map[string]any{{"id": "0", "name": "obs", "scopes": []string{"sfu:view"}}}, s.tokens...))
	})
	mux.HandleFunc("POST /v1/oauth2/clients", func(w http.ResponseWriter, r *http.Request) {
		var made map[string]any
		_ = json.NewDecoder(r.Body).Decode(&made)
		made["id"] = "7"
		s.tokens = append(s.tokens, made)
		w.WriteHeader(http.StatusCreated)
		reply(w, map[string]string{"client_id": "github", "client_secret": "s3cr3t"})
	})
	mux.HandleFunc("DELETE /v1/oauth2/clients/7", func(w http.ResponseWriter, _ *http.Request) {
		s.tokens = nil
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("PUT /bucket", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "" {
			t.Error("the sign-in went to the file server")
		}
		if s.breaks > 0 {
			s.breaks--
			panic(http.ErrAbortHandler)
		}
		s.uploaded, _ = io.ReadAll(r.Body)
		if r.ContentLength != int64(len(s.uploaded)) {
			t.Error("the upload doesn't say its size")
		}
	})
	mux.HandleFunc("POST /v1/extensions/uploads/u1/submit", func(w http.ResponseWriter, _ *http.Request) { s.answer(w) })
	s.Server = httptest.NewServer(mux)
	t.Cleanup(s.Close)
	return s
}

func tokensWith(t *testing.T, apiURL, token string) *auth.TokenStore {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", os.Getenv("HOME"))
	tokens, err := auth.NewTokenStore()
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		if err = tokens.SaveToken(&auth.StoredToken{AccessToken: token, ExpiresAt: time.Now().Add(time.Hour), APIURL: apiURL}); err != nil {
			t.Fatal(err)
		}
	}
	return tokens
}

func helloFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	for name, text := range map[string]string{
		"extension.json": helloManifest, "main.py": "print(1)", "lib/a.py": "", ".env": "SECRET=1",
		".git/config": "", "node_modules/x.js": "", "dist/old.zip": "", "lib/__pycache__/a.pyc": "",
	} {
		file := filepath.Join(folder, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(filepath.Join(folder, "main.py"), 0o700); err != nil {
		t.Fatal(err)
	}
	return folder
}

func TestPublishSendsTheFolderWithoutHiddenAndBuiltFiles(t *testing.T) {
	store := newFakeStore(t)
	var out bytes.Buffer
	if err := publishFrom(t.Context(), &out, helloFolder(t), store.URL, tokensWith(t, store.URL, "good")); err != nil {
		t.Fatal(err)
	}
	archive, err := zip.NewReader(bytes.NewReader(store.uploaded), int64(len(store.uploaded)))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(archive.File))
	for _, f := range archive.File {
		names = append(names, f.Name)
		if f.Name == "main.py" && f.Mode()&0o100 == 0 {
			t.Error("the program lost its right to run")
		}
	}
	if want := []string{"extension.json", "lib/a.py", "main.py"}; !slices.Equal(names, want) {
		t.Errorf("sent %v, want %v", names, want)
	}
	if !strings.Contains(out.String(), "lib/a.py") {
		t.Errorf("didn't list the files:\n%s", out.String())
	}
	if !strings.Contains(out.String(), "@jane/hello-drone 0.1.0 is in the Aircast store") || store.signIns != 0 {
		t.Errorf("signed in %d times, said %q", store.signIns, out.String())
	}
}

func TestPublishSignsInWhenTheOldSignInIsRefused(t *testing.T) {
	store := newFakeStore(t)
	if err := publishFrom(t.Context(), io.Discard, helloFolder(t), store.URL, tokensWith(t, store.URL, "old")); err != nil {
		t.Fatal(err)
	}
	if store.signIns != 1 || len(store.uploaded) == 0 {
		t.Errorf("signed in %d times, sent %d bytes", store.signIns, len(store.uploaded))
	}
}

func TestPublishWithATokenNeedsNoSignIn(t *testing.T) {
	store := newFakeStore(t)
	tokens := tokensWith(t, store.URL, "")
	t.Setenv("AIRCAST_TOKEN", "github:s3cr3t")
	if err := publishFrom(t.Context(), io.Discard, helloFolder(t), store.URL, tokens); err != nil {
		t.Fatal(err)
	}
	if store.signIns != 0 || len(store.uploaded) == 0 {
		t.Errorf("signed in %d times, sent %d bytes", store.signIns, len(store.uploaded))
	}
	t.Setenv("AIRCAST_TOKEN", "github:revoked")
	if err := publishFrom(t.Context(), io.Discard, helloFolder(t), store.URL, tokens); !errors.Is(err, errTokenRefused) || store.signIns != 0 {
		t.Errorf("said %v and signed in %d times", err, store.signIns)
	}
}

func TestTokensAreMadeListedAndRevoked(t *testing.T) {
	store := newFakeStore(t)
	tokens := tokensWith(t, store.URL, "good")
	say := func(name string, revoke bool) string {
		var out bytes.Buffer
		if err := manageTokens(t.Context(), &out, name, revoke, store.URL, tokens); err != nil {
			return err.Error()
		}
		return out.String()
	}
	for _, step := range []struct {
		name   string
		revoke bool
		want   string
	}{
		{"", false, "You have no tokens"},
		{"github", false, "\ngithub:s3cr3t\n"},
		{"github", false, "already have a token named github"},
		{"", false, "github, made"},
		{"obs", true, "no token named obs"},
		{"github", true, "github can't publish anymore"},
		{"", false, "You have no tokens"},
		{"", true, "say which token"},
	} {
		if got := say(step.name, step.revoke); !strings.Contains(got, step.want) {
			t.Errorf("token %q, revoke %v: said %q, want %q", step.name, step.revoke, got, step.want)
		}
	}
}

func TestPublishSaysWhatToFix(t *testing.T) {
	store := newFakeStore(t)
	for body, want := range map[string]string{
		`{"error":"fix","problems":["version: use three numbers","run: missing"]}`: "there is something to fix:\n  - version: use three numbers\n  - run: missing",
		`{"code":422,"message":"send a higher version"}`:                           "send a higher version",
	} {
		store.answer = func(w http.ResponseWriter) {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = io.WriteString(w, body)
		}
		err := publishFrom(t.Context(), io.Discard, helloFolder(t), store.URL, tokensWith(t, store.URL, "good"))
		if err == nil || err.Error() != want {
			t.Errorf("said %v, want %q", err, want)
		}
	}
}

func TestPublishSendsAgainWhenTheUploadBreaksOff(t *testing.T) {
	store := newFakeStore(t)
	store.breaks = 3
	if err := publishFrom(t.Context(), io.Discard, helloFolder(t), store.URL, tokensWith(t, store.URL, "good")); err != nil {
		t.Fatal(err)
	}
	store.breaks = 100
	err := publishFrom(t.Context(), io.Discard, helloFolder(t), store.URL, tokensWith(t, store.URL, "good"))
	if err == nil || !strings.Contains(err.Error(), "check your internet connection") || strings.Contains(err.Error(), "/bucket") {
		t.Errorf("said %v", err)
	}
}

func TestCheckAsksTheStoreAndPublishesNothing(t *testing.T) {
	store := newFakeStore(t)
	if err := check(t.Context(), io.Discard, helloFolder(t), store.URL); err != nil {
		t.Fatal(err)
	}
	if store.signIns != 0 || store.uploaded != nil || store.checked == nil {
		t.Errorf("signed in %d times, uploaded %d bytes, checked %d", store.signIns, len(store.uploaded), len(store.checked))
	}
	store.refuses = `{"error":"fix","problems":["version: use three numbers"]}`
	const want = "there is something to fix:\n  - version: use three numbers"
	if err := check(t.Context(), io.Discard, helloFolder(t), store.URL); err == nil || err.Error() != want {
		t.Errorf("said %v", err)
	}
	err := publishFrom(t.Context(), io.Discard, helloFolder(t), store.URL, tokensWith(t, store.URL, "good"))
	if err == nil || err.Error() != want || store.uploaded != nil {
		t.Errorf("said %v and uploaded %d bytes", err, len(store.uploaded))
	}
	store.refuses = `{"error":"Too many checks."}`
	if err = check(t.Context(), io.Discard, helloFolder(t), store.URL); err == nil || err.Error() != "Too many checks." {
		t.Errorf("said %v", err)
	}
}

func TestPublishNeedsAnExtension(t *testing.T) {
	store := newFakeStore(t)
	err := publishFrom(t.Context(), io.Discard, t.TempDir(), store.URL, tokensWith(t, store.URL, "good"))
	if err == nil || !strings.Contains(err.Error(), "there is no extension.json") {
		t.Errorf("said %v", err)
	}
}
