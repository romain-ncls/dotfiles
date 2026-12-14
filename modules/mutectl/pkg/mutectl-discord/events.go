package main

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"
)

// followEvents reads mutectl-service's Server-Sent Events and passes each
// event's name (mute, unmute, afk) to cmds. It reconnects a second after the
// stream ends, as the plugin did.
func followEvents(url string, cmds chan<- string) {
	var lastErr string
	for {
		err := readEvents(url, func(name string) {
			select {
			case cmds <- name:
			default:
				log.Printf("%s: dropped, the previous commands are still waiting", name)
			}
		}, func() {
			if lastErr != "" {
				log.Print("following mutectl-service again")
				lastErr = ""
			}
		})
		if err.Error() != lastErr { // log once, not every second while it's down
			log.Printf("mutectl-service's events: %v", err)
			lastErr = err.Error()
		}
		time.Sleep(time.Second)
	}
}

func readEvents(url string, emit func(string), connected func()) error {
	resp, err := http.Get(url)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("%s", resp.Status)
	}
	connected()
	return parseEvents(resp.Body, emit)
}

// parseEvents calls emit with the name of each event in an SSE stream.
func parseEvents(r io.Reader, emit func(string)) error {
	sc := bufio.NewScanner(r)
	name := ""
	for sc.Scan() {
		line := sc.Text()
		switch {
		case line == "":
			if name != "" {
				emit(name)
			}
			name = ""
		case strings.HasPrefix(line, "event:"):
			name = strings.TrimSpace(strings.TrimPrefix(line, "event:"))
		}
	}
	if err := sc.Err(); err != nil {
		return err
	}
	return errors.New("stream ended")
}
