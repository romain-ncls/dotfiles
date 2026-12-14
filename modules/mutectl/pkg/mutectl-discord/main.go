// mutectl-discord keeps Discord's own mute and deafen in step with mutectl,
// as the Vencord plugin did from inside Discord, but from outside it: it
// follows mutectl-service's events and sets Discord's voice settings through
// Discord's local RPC (the discord-ipc socket), which the Rust client
// (Phoenix) keeps too.
//
// It talks to Discord as the user's own Discord app (docs/manual-steps.md):
// Discord asks once for approval, then the token is renewed with its secret.
// One connection is kept open, so a command takes a few milliseconds;
// opening one and logging in takes 0.2-0.5 s.
package main

import (
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"time"
)

// voiceSettings is what each of mutectl's commands sets, as absolute values:
// mute also takes the deafen off (afk's), unmute takes both off.
var voiceSettings = map[string]map[string]bool{
	"mute":   {"mute": true, "deaf": false},
	"unmute": {"mute": false, "deaf": false},
	"afk":    {"mute": true, "deaf": true},
}

// Discord allows 2 connections a minute per app.
const connectGap = 30 * time.Second

type discord struct {
	clientID string
	oauth    *oauth
}

func main() {
	log.SetFlags(0) // journald adds the time
	home, _ := os.UserHomeDir()
	config, _ := os.UserConfigDir()
	state := os.Getenv("XDG_STATE_HOME")
	if state == "" {
		state = filepath.Join(home, ".local", "state")
	}
	events := flag.String("events", "http://127.0.0.1:4815/sse", "mutectl-service's event stream")
	clientID := flag.String("client-id", "1582030189938868275", "the Discord app's ID (docs/manual-steps.md)")
	redirect := flag.String("redirect-uri", "http://127.0.0.1", "a redirect URI set on the Discord app")
	secret := flag.String("secret", filepath.Join(config, "mutectl", "discord-secret"), "file holding the Discord app's client secret")
	tokenFile := flag.String("token", filepath.Join(state, "mutectl", "discord-token.json"), "where the OAuth2 token is kept")
	flag.Parse()

	cmds := make(chan string, 8)
	go followEvents(*events, cmds)

	d := &discord{
		clientID: *clientID,
		oauth: &oauth{
			clientID:    *clientID,
			redirectURI: *redirect,
			secretFile:  *secret,
			tokenFile:   *tokenFile,
			tokenURL:    "https://discord.com/api/oauth2/token",
			http:        &http.Client{Timeout: 15 * time.Second},
		},
	}
	d.run(cmds)
}

// run connects to Discord whenever it runs, and applies the commands while
// connected. Commands that come while it isn't connected are dropped, as the
// plugin missed them while Discord was closed.
func (d *discord) run(cmds <-chan string) {
	var last time.Time
	running := true
	for {
		nc, err := findSocket()
		if err != nil {
			if running {
				log.Print(err)
				running = false
			}
			idle(cmds, 5*time.Second)
			continue
		}
		running = true
		if wait := connectGap - time.Since(last); wait > 0 {
			nc.Close()
			idle(cmds, wait)
			continue
		}
		last = time.Now()
		c, err := handshake(nc, d.clientID)
		if err != nil {
			log.Print(err)
			continue
		}
		if err := d.oauth.login(c); err != nil {
			c.Close()
			log.Printf("logging in to Discord: %v", err)
			if errors.Is(err, errApproval) {
				idle(cmds, 10*time.Minute)
			}
			continue
		}
		log.Print("connected to Discord")
		d.serve(c, cmds)
		log.Printf("disconnected from Discord: %v", c.err)
	}
}

func (d *discord) serve(c *conn, cmds <-chan string) {
	defer c.Close()
	for {
		select {
		case <-c.done:
			return
		case cmd := <-cmds:
			if err := apply(c, cmd); err != nil {
				log.Printf("%s: %v", cmd, err)
			}
		}
	}
}

func apply(c *conn, cmd string) error {
	settings, ok := voiceSettings[cmd]
	if !ok {
		return errors.New("unknown command")
	}
	_, err := c.call("SET_VOICE_SETTINGS", settings, 5*time.Second)
	return err
}

// idle waits, dropping the commands that come meanwhile.
func idle(cmds <-chan string, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			return
		case cmd := <-cmds:
			log.Printf("%s: not connected to Discord, skipped", cmd)
		}
	}
}
