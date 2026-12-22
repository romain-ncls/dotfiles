package pty

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

func run(t *testing.T, script string) (string, error) {
	t.Helper()
	var out strings.Builder
	err := Run(exec.Command("sh", "-c", script), os.Stdout, &out)
	return strings.ReplaceAll(out.String(), "\r\n", "\n"), err
}

func TestOrder(t *testing.T) {
	want := strings.Repeat("list\nquestion\n", 200)
	got, err := run(t, `for i in $(seq 200); do echo list; echo question >&2; done`)
	if err != nil || got != want {
		t.Errorf("%v, out of order:\n%s", err, got)
	}
}

func TestTerminalAndStatus(t *testing.T) {
	got, err := run(t, `[ -t 1 ] && [ -t 2 ] && echo terminal; exit 3`)
	var exit *exec.ExitError
	if got != "terminal\n" || !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("got %q, %v", got, err)
	}
}

// All of it is read, however slowly it is written on.
func TestSlowOutput(t *testing.T) {
	var out slow
	if err := Run(exec.Command("seq", "20000"), os.Stdout, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(out.String(), "\n20000\r\n") {
		t.Errorf("the end is missing: %d bytes", out.Len())
	}
}

type slow struct{ strings.Builder }

func (s *slow) Write(p []byte) (int, error) {
	time.Sleep(5 * time.Millisecond)
	return s.Builder.Write(p)
}

// A daemon the command started doesn't hold Run back.
func TestProcessLeftBehind(t *testing.T) {
	start := time.Now()
	got, err := run(t, `sleep 5 & echo done`)
	if err != nil || got != "done\n" {
		t.Errorf("got %q, %v", got, err)
	}
	if took := time.Since(start); took > 3*time.Second {
		t.Errorf("waited %s", took)
	}
}

// Ctrl-C doesn't kill lodestar before the command ended, and stops the run
// even when the command itself ends well.
func TestInterrupt(t *testing.T) {
	got, err := run(t, `trap "" INT; kill -INT $PPID; sleep 0.2; echo cleaned up`)
	if got != "cleaned up\n" || !errors.Is(err, ErrInterrupted) {
		t.Errorf("got %q, %v", got, err)
	}
}
