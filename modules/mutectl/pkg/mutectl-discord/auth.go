package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// The scopes Discord granted in the Dec 14 test: an unapproved app gets them
// for its owner, without a tester list.
var scopes = []string{"rpc", "rpc.voice.read", "rpc.voice.write"}

const authorizeTimeout = 5 * time.Minute

// errApproval: asking for Discord's approval failed (refused, ignored, or the
// code couldn't be exchanged). The caller waits long before asking again, so
// Discord doesn't show the popup over and over.
var errApproval = errors.New("no approval from Discord")

// token is what we keep of an OAuth2 grant. A zero ExpiresAt means unknown.
type token struct {
	AccessToken  string    `json:"access_token"`
	RefreshToken string    `json:"refresh_token"`
	ExpiresAt    time.Time `json:"expires_at"`
	Scope        string    `json:"scope"`
}

// grantError is the token endpoint's refusal.
type grantError struct {
	Status      int
	Code        string
	Description string
}

func (e *grantError) Error() string {
	return fmt.Sprintf("token endpoint: HTTP %d %s %s", e.Status, e.Code, e.Description)
}

type oauth struct {
	clientID    string
	redirectURI string
	secretFile  string
	tokenFile   string
	tokenURL    string
	http        *http.Client
}

func (o *oauth) secret() (string, error) {
	b, err := os.ReadFile(o.secretFile)
	if err != nil {
		return "", fmt.Errorf("client secret: %w", err)
	}
	s := strings.TrimSpace(string(b))
	if s == "" {
		return "", fmt.Errorf("client secret: %s is empty", o.secretFile)
	}
	return s, nil
}

func (o *oauth) load() *token {
	b, err := os.ReadFile(o.tokenFile)
	if err != nil {
		return nil
	}
	t := &token{}
	if json.Unmarshal(b, t) != nil {
		return nil
	}
	return t
}

func (o *oauth) save(t *token) error {
	dir := filepath.Dir(o.tokenFile)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".discord-token-*") // mode 0600
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := json.NewEncoder(f).Encode(t); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), o.tokenFile)
}

// grant posts to Discord's token endpoint (form-encoded, with the secret).
func (o *oauth) grant(form url.Values) (*token, error) {
	secret, err := o.secret()
	if err != nil {
		return nil, err
	}
	form.Set("client_id", o.clientID)
	form.Set("client_secret", secret)
	req, err := http.NewRequest("POST", o.tokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("User-Agent", "mutectl-discord/1") // Discord's front refuses Go's default one
	resp, err := o.http.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var body struct {
		AccessToken  string `json:"access_token"`
		RefreshToken string `json:"refresh_token"`
		ExpiresIn    int    `json:"expires_in"`
		Scope        string `json:"scope"`
		Error        string `json:"error"`
		Description  string `json:"error_description"`
	}
	json.NewDecoder(resp.Body).Decode(&body)
	if resp.StatusCode != http.StatusOK || body.AccessToken == "" {
		return nil, &grantError{Status: resp.StatusCode, Code: body.Error, Description: body.Description}
	}
	t := &token{AccessToken: body.AccessToken, RefreshToken: body.RefreshToken, Scope: body.Scope}
	if body.ExpiresIn > 0 {
		t.ExpiresAt = time.Now().Add(time.Duration(body.ExpiresIn) * time.Second)
	}
	return t, nil
}

func authenticate(c *conn, accessToken string) error {
	_, err := c.call("AUTHENTICATE", map[string]string{"access_token": accessToken}, 15*time.Second)
	return err
}

// login authenticates the connection: with the stored token if Discord still
// takes it, else with a refreshed one, else by asking for Discord's approval
// (a popup in Discord) and exchanging the code it gives.
func (o *oauth) login(c *conn) error {
	t := o.load()
	if t != nil && t.AccessToken != "" && (t.ExpiresAt.IsZero() || time.Until(t.ExpiresAt) > time.Hour) {
		err := authenticate(c, t.AccessToken)
		var refused *rpcError
		if !errors.As(err, &refused) {
			return err // nil, or the connection is gone
		}
		log.Printf("Discord refused the stored token (%v)", err)
	}

	if t != nil && t.RefreshToken != "" {
		nt, err := o.grant(url.Values{"grant_type": {"refresh_token"}, "refresh_token": {t.RefreshToken}})
		var refused *grantError
		switch {
		case err == nil:
			if err := o.save(nt); err != nil {
				log.Printf("saving the token: %v", err)
			}
			return authenticate(c, nt.AccessToken)
		case !errors.As(err, &refused) || refused.Code != "invalid_grant":
			return fmt.Errorf("refreshing the token: %w", err) // offline, or Discord's trouble: try later
		}
		log.Printf("Discord refused the refresh token (%v)", err)
	}

	if _, err := o.secret(); err != nil {
		return err // no popup we couldn't complete
	}
	log.Print("asking for Discord's approval: a popup in Discord")
	raw, err := c.call("AUTHORIZE", map[string]any{"client_id": o.clientID, "scopes": scopes}, authorizeTimeout)
	if err != nil {
		var refused *rpcError
		if errors.As(err, &refused) || !isClosed(c) {
			return fmt.Errorf("%w: %v", errApproval, err)
		}
		return err
	}
	var d struct {
		Code string `json:"code"`
	}
	json.Unmarshal(raw, &d)
	nt, err := o.grant(url.Values{"grant_type": {"authorization_code"}, "code": {d.Code}, "redirect_uri": {o.redirectURI}})
	if err != nil {
		return fmt.Errorf("%w: exchanging the code: %v", errApproval, err)
	}
	if err := o.save(nt); err != nil {
		log.Printf("saving the token: %v", err)
	}
	return authenticate(c, nt.AccessToken)
}

func isClosed(c *conn) bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}
