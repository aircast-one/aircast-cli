package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/aircast-one/aircast-cli/internal/auth"
)

type fakeAccount struct {
	*httptest.Server
	valid   []string
	signIns int
	broken  bool
}

func newFakeAccount(t *testing.T, name string) *fakeAccount {
	t.Helper()
	a := &fakeAccount{}
	mux := http.NewServeMux()
	reply := func(w http.ResponseWriter, body any) { _ = json.NewEncoder(w).Encode(body) }
	asSignedIn := func(do func(w http.ResponseWriter, token string)) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			token := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			switch {
			case a.broken:
				w.WriteHeader(http.StatusBadGateway)
			case !slices.Contains(a.valid, token):
				w.WriteHeader(http.StatusUnauthorized)
			default:
				do(w, token)
			}
		}
	}
	mux.HandleFunc("POST /v1/oauth2/cli/code", func(w http.ResponseWriter, _ *http.Request) {
		reply(w, map[string]any{"device_code": "d", "user_code": "ABC", "expires_in": 60, "interval": 1})
	})
	mux.HandleFunc("POST /v1/oauth2/cli/token", func(w http.ResponseWriter, _ *http.Request) {
		a.signIns++
		token := name + strings.Repeat("+", a.signIns)
		a.valid = append(a.valid, token)
		reply(w, map[string]any{"access_token": token})
	})
	mux.HandleFunc("GET /v1/user/devices", asSignedIn(func(w http.ResponseWriter, _ string) { reply(w, []map[string]string{{"id": name}}) }))
	mux.HandleFunc("GET /v1/user/devices/status", asSignedIn(func(w http.ResponseWriter, _ string) { reply(w, map[string]any{}) }))
	mux.HandleFunc("DELETE /v1/oauth2/user/sessions", asSignedIn(func(_ http.ResponseWriter, token string) {
		a.valid = slices.DeleteFunc(a.valid, func(v string) bool { return v == token })
	}))
	mux.HandleFunc("DELETE /v1/oauth2/cli/sessions", asSignedIn(func(w http.ResponseWriter, _ string) {
		a.valid = nil
		w.WriteHeader(http.StatusNoContent)
	}))
	a.Server = httptest.NewServer(mux)
	t.Cleanup(a.Close)
	return a
}

func use(t *testing.T, a *fakeAccount, tokens *auth.TokenStore, wantSignIns int) {
	t.Helper()
	if _, devices, err := findDevices(t.Context(), a.URL, tokens); err != nil || len(devices) != 1 {
		t.Fatalf("found %v, %v", devices, err)
	}
	if a.signIns != wantSignIns {
		t.Errorf("opened the browser %d times, want %d", a.signIns, wantSignIns)
	}
}

func TestASignInStillWorksWeeksLater(t *testing.T) {
	account := newFakeAccount(t, "prod")
	tokens := tokensWith(t, account.URL, "")
	use(t, account, tokens, 1)
	weeksAgo := time.Now().Add(-60 * 24 * time.Hour)
	if err := os.Chtimes(tokens.GetTokenPath(), weeksAgo, weeksAgo); err != nil {
		t.Fatal(err)
	}
	later, err := auth.NewTokenStore()
	if err != nil {
		t.Fatal(err)
	}
	use(t, account, later, 1)
	saved, err := os.ReadFile(tokens.GetTokenPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "expires") {
		t.Errorf("only the server knows when a sign-in ends, but the file says:\n%s", saved)
	}
}

func TestTwoServersStaySignedInSideBySide(t *testing.T) {
	prod, dev := newFakeAccount(t, "prod"), newFakeAccount(t, "dev")
	tokens := tokensWith(t, prod.URL, "")
	use(t, prod, tokens, 1)
	use(t, dev, tokens, 1)
	use(t, prod, tokens, 1)
	use(t, dev, tokens, 1)

	dev.valid = nil
	use(t, dev, tokens, 2)
	use(t, dev, tokens, 2)
	use(t, prod, tokens, 1)
}

func TestTheSavedSignInIsOnlyReadableByItsOwner(t *testing.T) {
	tokens := tokensWith(t, "", "")
	if err := os.WriteFile(tokens.GetTokenPath(), []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := tokens.SaveToken("https://api.aircast.one/", "t"); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(tokens.GetTokenPath())
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Errorf("the file is %v", info.Mode().Perm())
	}
	if token, err := tokens.LoadToken("https://api.aircast.one"); token != "t" || err != nil {
		t.Errorf("read %q, %v", token, err)
	}
}

func TestSigningOutCancelsTheSignInOnTheServer(t *testing.T) {
	account, other := newFakeAccount(t, "prod"), newFakeAccount(t, "dev")
	tokens := tokensWith(t, account.URL, "")
	use(t, account, tokens, 1)
	use(t, other, tokens, 1)
	account.valid = append(account.valid, "laptop")

	if err := signOut(t.Context(), io.Discard, account.URL, tokens); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(account.valid, []string{"laptop"}) {
		t.Errorf("still valid: %v", account.valid)
	}
	use(t, other, tokens, 1)
	use(t, account, tokens, 2)

	if err := signOutEverywhere(t.Context(), io.Discard, account.URL, tokens); err != nil || len(account.valid) != 0 {
		t.Errorf("still valid: %v, %v", account.valid, err)
	}
	var out bytes.Buffer
	if err := signOut(t.Context(), &out, account.URL, tokens); err != nil || !strings.Contains(out.String(), "not signed in") {
		t.Errorf("said %q, %v", out.String(), err)
	}
}

func TestSigningOutSaysWhenTheServerDidNotHearIt(t *testing.T) {
	account := newFakeAccount(t, "prod")
	tokens := tokensWith(t, account.URL, "")
	use(t, account, tokens, 1)
	account.broken = true
	err := signOut(t.Context(), io.Discard, account.URL, tokens)
	if err == nil || !strings.Contains(err.Error(), "--logout-everywhere") {
		t.Errorf("said %v", err)
	}
	if token, _ := tokens.LoadToken(account.URL); token != "" {
		t.Error("this computer still has the sign-in")
	}
}
