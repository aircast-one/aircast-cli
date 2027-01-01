package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"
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
		reply(w, map[string]any{"device_code": "d", "user_code": "ABC", "verification_uri_complete": a.URL + "/activate?user_code=ABC", "expires_in": 60, "interval": 1})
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

func use(t *testing.T, a *fakeAccount, as account, wantSignIns int) {
	t.Helper()
	as.server = a.URL
	if _, devices, err := as.drones(t.Context()); err != nil || len(devices) != 1 {
		t.Fatalf("found %v, %v", devices, err)
	}
	if a.signIns != wantSignIns {
		t.Errorf("opened the browser %d times, want %d", a.signIns, wantSignIns)
	}
}

func TestASignInStillWorksWeeksLater(t *testing.T) {
	server := newFakeAccount(t, "prod")
	me := signedInto(t, server.URL, "")
	use(t, server, me, 1)
	weeksAgo := time.Now().Add(-60 * 24 * time.Hour)
	if err := os.Chtimes(me.tokens.GetTokenPath(), weeksAgo, weeksAgo); err != nil {
		t.Fatal(err)
	}
	later, err := accountAt(server.URL)
	if err != nil {
		t.Fatal(err)
	}
	later.browse = me.browse
	use(t, server, later, 1)
	saved, err := os.ReadFile(me.tokens.GetTokenPath())
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "expires") {
		t.Errorf("only the server knows when a sign-in ends, but the file says:\n%s", saved)
	}
}

func TestTwoServersStaySignedInSideBySide(t *testing.T) {
	prod, dev := newFakeAccount(t, "prod"), newFakeAccount(t, "dev")
	me := signedInto(t, prod.URL, "")
	use(t, prod, me, 1)
	use(t, dev, me, 1)
	use(t, prod, me, 1)
	use(t, dev, me, 1)

	dev.valid = nil
	use(t, dev, me, 2)
	use(t, dev, me, 2)
	use(t, prod, me, 1)
}

func TestTheSavedSignInIsOnlyReadableByItsOwner(t *testing.T) {
	tokens := signedInto(t, "", "").tokens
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
	server, other := newFakeAccount(t, "prod"), newFakeAccount(t, "dev")
	me := signedInto(t, server.URL, "")
	use(t, server, me, 1)
	use(t, other, me, 1)
	server.valid = append(server.valid, "laptop")

	if err := me.signOut(t.Context(), io.Discard); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(server.valid, []string{"laptop"}) {
		t.Errorf("still valid: %v", server.valid)
	}
	use(t, other, me, 1)
	use(t, server, me, 2)

	if err := me.signOutEverywhere(t.Context(), io.Discard); err != nil || len(server.valid) != 0 {
		t.Errorf("still valid: %v, %v", server.valid, err)
	}
	var out bytes.Buffer
	if err := me.signOut(t.Context(), &out); err != nil || !strings.Contains(out.String(), "not signed in") {
		t.Errorf("said %q, %v", out.String(), err)
	}
}

func TestSigningOutSaysWhenTheServerDidNotHearIt(t *testing.T) {
	server := newFakeAccount(t, "prod")
	me := signedInto(t, server.URL, "")
	use(t, server, me, 1)
	server.broken = true
	err := me.signOut(t.Context(), io.Discard)
	if err == nil || !strings.Contains(err.Error(), "logout --everywhere") {
		t.Errorf("said %v", err)
	}
	if token, _ := me.tokens.LoadToken(server.URL); token != "" {
		t.Error("this computer still has the sign-in")
	}
}

func TestSigningInOpensTheBrowserAtTheLinkWithTheCode(t *testing.T) {
	server := newFakeAccount(t, "prod")
	me := signedInto(t, server.URL, "")
	var opened []string
	me.browse = func(link string) error {
		opened = append(opened, link)
		return nil
	}
	var out bytes.Buffer
	for range 2 {
		if err := me.login(t.Context(), &out); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(opened, []string{server.URL + "/activate?user_code=ABC"}) {
		t.Errorf("opened %q", opened)
	}
	if !strings.Contains(out.String(), "Signed in to "+server.URL) {
		t.Errorf("said %q", out.String())
	}
}

func TestSigningInWorksWithoutABrowser(t *testing.T) {
	server := newFakeAccount(t, "prod")
	me := signedInto(t, server.URL, "")
	me.browse = func(string) error { return errors.New("no screen") }
	use(t, server, me, 1)
}
