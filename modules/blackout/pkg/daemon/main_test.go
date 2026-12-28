package main

import (
	"net"
	"os"
	"syscall"
	"testing"
	"time"
)

// testApp is an app with one output, talking to a compositor that never
// answers.
func testApp(t *testing.T) *app {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { syscall.Close(fds[1]) })
	file := os.NewFile(uintptr(fds[0]), "wayland")
	defer file.Close()
	f, err := net.FileConn(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	w := &conn{c: f.(*net.UnixConn), nextID: 100, handlers: map[uint32]handler{}}
	a := &app{
		w: w, timeout: 5 * time.Minute,
		compositor: 2, layerShell: 3, pixels: 4, viewporter: 5, seat: 6, notifier: 7, notifierVersion: 2,
		outputs: map[uint32]*output{1: {id: 8, version: 4}},
	}
	a.watchIdle()
	return a
}

func (a *app) covered() bool { return a.outputs[1].cover != nil }

func check(t *testing.T, a *app, want bool, when string) {
	t.Helper()
	if a.w.err != nil {
		t.Fatal(a.w.err)
	}
	if a.covered() != want {
		t.Fatalf("%s: black is %v, want %v", when, a.covered(), want)
	}
}

func TestOffEndsNow(t *testing.T) {
	a := testApp(t)
	a.demand(commands["off"])
	check(t, a, false, "off while the screens are on")
	a.demand(commands["now"])
	check(t, a, true, "now")
	a.demand(commands["now"])
	check(t, a, true, "now again")
	a.demand(commands["off"])
	check(t, a, false, "off")
	a.demand(commands["now"])
	check(t, a, true, "now after off")
}

// off while idle: no input ends that idle, so the timeout has to start again.
func TestOffEndsIdle(t *testing.T) {
	a := testApp(t)
	first := a.idleNote
	a.w.handlers[first](0, &args{})
	check(t, a, true, "idle")
	a.demand(commands["off"])
	check(t, a, false, "off")
	if a.w.handlers[first] != nil {
		t.Fatal("the old idle notification is still followed")
	}
	a.w.handlers[a.idleNote](0, &args{})
	check(t, a, true, "idle again")
	a.w.handlers[a.idleNote](1, &args{})
	check(t, a, false, "input")
}

func TestToggle(t *testing.T) {
	a := testApp(t)
	a.demand(commands["toggle"])
	check(t, a, true, "toggle")
	a.demand(commands["toggle"])
	check(t, a, false, "toggle again")
	a.w.handlers[a.idleNote](0, &args{})
	a.demand(commands["toggle"])
	check(t, a, false, "toggle while idle")
}
