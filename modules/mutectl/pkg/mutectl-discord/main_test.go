package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"
)

const testClientID = "42"

// fakeDiscord answers the RPC commands mutectl-discord uses, like Discord does.
type fakeDiscord struct {
	t        *testing.T
	ln       net.Listener
	mu       sync.Mutex
	cmds     []string          // every command received, in order
	settings []map[string]bool // SET_VOICE_SETTINGS args
	valid    map[string]bool   // access tokens AUTHENTICATE takes
}

func newFakeDiscord(t *testing.T) *fakeDiscord {
	dir := t.TempDir()
	t.Setenv("XDG_RUNTIME_DIR", dir)
	ln, err := net.Listen("unix", filepath.Join(dir, "discord-ipc-0"))
	if err != nil {
		t.Fatal(err)
	}
	f := &fakeDiscord{t: t, ln: ln, valid: map[string]bool{}}
	t.Cleanup(func() { ln.Close() })
	go f.serve()
	return f
}

func (f *fakeDiscord) serve() {
	for {
		nc, err := f.ln.Accept()
		if err != nil {
			return
		}
		go f.handle(nc)
	}
}

func writeTestFrame(nc net.Conn, op uint32, v any) {
	c := &conn{nc: nc}
	c.send(op, v)
}

func (f *fakeDiscord) handle(nc net.Conn) {
	defer nc.Close()
	op, p, err := readFrame(nc)
	if err != nil || op != opHandshake {
		return
	}
	var hs struct {
		V        int    `json:"v"`
		ClientID string `json:"client_id"`
	}
	json.Unmarshal(p, &hs)
	if hs.V != 1 || hs.ClientID != testClientID {
		writeTestFrame(nc, opClose, rpcError{Code: 4000, Message: "Invalid Client ID"})
		return
	}
	writeTestFrame(nc, opFrame, map[string]any{"cmd": "DISPATCH", "evt": "READY", "data": map[string]any{"v": 1}})
	for {
		op, p, err := readFrame(nc)
		if err != nil || op == opClose {
			return
		}
		var req struct {
			Cmd   string          `json:"cmd"`
			Args  json.RawMessage `json:"args"`
			Nonce string          `json:"nonce"`
		}
		json.Unmarshal(p, &req)
		f.mu.Lock()
		f.cmds = append(f.cmds, req.Cmd)
		f.mu.Unlock()
		reply := map[string]any{"cmd": req.Cmd, "nonce": req.Nonce, "evt": nil, "data": nil}
		fail := func(code int, msg string) {
			reply["evt"] = "ERROR"
			reply["data"] = rpcError{Code: code, Message: msg}
		}
		switch req.Cmd {
		case "AUTHORIZE":
			reply["data"] = map[string]string{"code": "c0de"}
		case "AUTHENTICATE":
			var a struct {
				AccessToken string `json:"access_token"`
			}
			json.Unmarshal(req.Args, &a)
			f.mu.Lock()
			ok := f.valid[a.AccessToken]
			f.mu.Unlock()
			if !ok {
				fail(4009, "Invalid OAuth2 access token")
			}
		case "SET_VOICE_SETTINGS":
			var s map[string]bool
			json.Unmarshal(req.Args, &s)
			f.mu.Lock()
			f.settings = append(f.settings, s)
			f.mu.Unlock()
			reply["data"] = s
		default:
			fail(4000, "unknown command")
		}
		writeTestFrame(nc, opFrame, reply)
	}
}

func (f *fakeDiscord) allow(token string) {
	f.mu.Lock()
	f.valid[token] = true
	f.mu.Unlock()
}

func (f *fakeDiscord) voice() []map[string]bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]map[string]bool(nil), f.settings...)
}

func (f *fakeDiscord) commands() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.cmds...)
}

// fakeTokenEndpoint is Discord's OAuth2 token endpoint: it takes the code
// "c0de" and the refresh tokens in refresh, and hands out access tokens that
// fakeDiscord then takes.
func fakeTokenEndpoint(t *testing.T, f *fakeDiscord, refresh map[string]bool) *httptest.Server {
	n := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.ParseForm()
		if r.Form.Get("client_id") != testClientID || r.Form.Get("client_secret") != "s3cret" {
			w.WriteHeader(http.StatusUnauthorized)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_client"})
			return
		}
		ok := false
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			ok = r.Form.Get("code") == "c0de" && r.Form.Get("redirect_uri") == "http://127.0.0.1"
		case "refresh_token":
			ok = refresh[r.Form.Get("refresh_token")]
		}
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			json.NewEncoder(w).Encode(map[string]string{"error": "invalid_grant"})
			return
		}
		n++
		access := "access-" + string(rune('0'+n))
		f.allow(access)
		json.NewEncoder(w).Encode(map[string]any{
			"access_token": access, "refresh_token": "refresh-" + string(rune('0'+n)),
			"expires_in": 604800, "scope": "rpc rpc.voice.read rpc.voice.write", "token_type": "Bearer",
		})
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newTestOAuth(t *testing.T, tokenURL string) *oauth {
	dir := t.TempDir()
	secret := filepath.Join(dir, "discord-secret")
	if err := os.WriteFile(secret, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &oauth{
		clientID:    testClientID,
		redirectURI: "http://127.0.0.1",
		secretFile:  secret,
		tokenFile:   filepath.Join(dir, "state", "mutectl", "discord-token.json"),
		tokenURL:    tokenURL,
		http:        &http.Client{Timeout: 5 * time.Second},
	}
}

func connect(t *testing.T) *conn {
	nc, err := findSocket()
	if err != nil {
		t.Fatal(err)
	}
	c, err := handshake(nc, testClientID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestFirstLoginAsksForApprovalThenSetsVoice(t *testing.T) {
	f := newFakeDiscord(t)
	o := newTestOAuth(t, fakeTokenEndpoint(t, f, nil).URL)
	c := connect(t)

	if err := o.login(c); err != nil {
		t.Fatal(err)
	}
	if got, want := f.commands(), []string{"AUTHORIZE", "AUTHENTICATE"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("commands %v, want %v", got, want)
	}
	st, err := os.Stat(o.tokenFile)
	if err != nil {
		t.Fatal(err)
	}
	if st.Mode().Perm() != 0o600 {
		t.Errorf("token file mode %v, want 0600", st.Mode().Perm())
	}
	if tok := o.load(); tok == nil || tok.AccessToken != "access-1" || time.Until(tok.ExpiresAt) < 6*24*time.Hour {
		t.Errorf("stored token %+v", tok)
	}

	for _, cmd := range []string{"afk", "mute", "unmute"} {
		if err := apply(c, cmd); err != nil {
			t.Fatal(err)
		}
	}
	want := []map[string]bool{
		{"mute": true, "deaf": true},
		{"mute": true, "deaf": false},
		{"mute": false, "deaf": false},
	}
	if got := f.voice(); !reflect.DeepEqual(got, want) {
		t.Errorf("voice settings %v, want %v", got, want)
	}
}

func TestStoredTokenNeedsNoApproval(t *testing.T) {
	f := newFakeDiscord(t)
	o := newTestOAuth(t, fakeTokenEndpoint(t, f, nil).URL)
	f.allow("kept")
	o.save(&token{AccessToken: "kept", RefreshToken: "r", ExpiresAt: time.Now().Add(48 * time.Hour)})

	if err := o.login(connect(t)); err != nil {
		t.Fatal(err)
	}
	if got, want := f.commands(), []string{"AUTHENTICATE"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("commands %v, want %v", got, want)
	}
}

func TestExpiredTokenIsRefreshed(t *testing.T) {
	f := newFakeDiscord(t)
	o := newTestOAuth(t, fakeTokenEndpoint(t, f, map[string]bool{"old-refresh": true}).URL)
	o.save(&token{AccessToken: "old", RefreshToken: "old-refresh", ExpiresAt: time.Now().Add(-time.Hour)})

	if err := o.login(connect(t)); err != nil {
		t.Fatal(err)
	}
	if got, want := f.commands(), []string{"AUTHENTICATE"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("commands %v, want %v (no popup)", got, want)
	}
	if tok := o.load(); tok.AccessToken != "access-1" || tok.RefreshToken != "refresh-1" {
		t.Errorf("stored token %+v, want the refreshed one", tok)
	}
}

func TestRefusedTokensFallBackToApproval(t *testing.T) {
	f := newFakeDiscord(t)
	o := newTestOAuth(t, fakeTokenEndpoint(t, f, nil).URL) // takes no refresh token
	o.save(&token{AccessToken: "revoked", RefreshToken: "revoked-refresh"})

	if err := o.login(connect(t)); err != nil {
		t.Fatal(err)
	}
	if got, want := f.commands(), []string{"AUTHENTICATE", "AUTHORIZE", "AUTHENTICATE"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("commands %v, want %v", got, want)
	}
}

func TestNoSecretNoPopup(t *testing.T) {
	f := newFakeDiscord(t)
	o := newTestOAuth(t, fakeTokenEndpoint(t, f, nil).URL)
	os.Remove(o.secretFile)

	if err := o.login(connect(t)); err == nil {
		t.Fatal("login without a secret succeeded")
	}
	if got := f.commands(); len(got) != 0 {
		t.Fatalf("commands %v, want none", got)
	}
}

func TestWrongClientIDIsRefusedAtHandshake(t *testing.T) {
	newFakeDiscord(t)
	nc, err := findSocket()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := handshake(nc, "7"); err == nil || !strings.Contains(err.Error(), "4000") {
		t.Fatalf("handshake error %v, want Discord's 4000", err)
	}
}

func TestParseEvents(t *testing.T) {
	stream := "event: mute\ndata: mute\n\n: comment\n\nevent: afk\ndata: afk\n\ndata: unnamed\n\nevent: unmute\ndata: unmute\n\n"
	var got []string
	err := parseEvents(strings.NewReader(stream), func(name string) { got = append(got, name) })
	if want := []string{"mute", "afk", "unmute"}; !reflect.DeepEqual(got, want) {
		t.Errorf("events %v, want %v", got, want)
	}
	if err == nil {
		t.Error("parseEvents returned nil at the end of the stream")
	}
}
