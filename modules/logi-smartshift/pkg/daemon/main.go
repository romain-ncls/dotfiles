// logi-smartshift sets SmartShift, its sensitivity and the scroll force of
// Logitech mice per app on KDE Plasma, like Logi Options+ does on Windows.
//
// A KWin script, loaded by the daemon, reports each window activation over
// D-Bus. The daemon picks the matching profile in /etc/logi-smartshift.toml
// and sends one HID++ command (feature 0x2111, SmartShift enhanced) to every
// Logitech mouse on /dev/hidraw*. It never touches wheel events or the wheel
// resolution, so the kernel's hi-res smooth scrolling is left alone. A mouse on
// a Logi Bolt receiver is spoken to through the receiver.
//
// Usage:
//
//	logi-smartshift           run the daemon (the systemd user service does this)
//	logi-smartshift status    print the raw values each mouse holds now
package main

import (
	"fmt"
	"log"
	"os"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/BurntSushi/toml"
	"github.com/godbus/dbus/v5"
	"golang.org/x/sys/unix"
)

const (
	configPath = "/etc/logi-smartshift.toml"
	kwinScript = "/usr/share/logi-smartshift/logi-smartshift.js"
	busName    = "local.LogiWheel"
	objectPath = "/local/LogiWheel"
)

type Profile struct {
	SmartShift  bool `toml:"smartshift"`
	Sensitivity int  `toml:"sensitivity"`
	Force       int  `toml:"force"`
}

// profileFor returns the [app.<name>] profile matching a window's class or
// desktop file name, with the keys it leaves out taken from [default].
func profileFor(class, desktop string) (string, Profile) {
	var cfg struct {
		Default toml.Primitive
		App     map[string]toml.Primitive
	}
	p := Profile{SmartShift: true, Sensitivity: 50, Force: 50}
	md, err := toml.DecodeFile(configPath, &cfg)
	if err != nil {
		log.Printf("%s: %v; using defaults", configPath, err)
		return "default", p
	}
	md.PrimitiveDecode(cfg.Default, &p)
	for name, prim := range cfg.App {
		if strings.EqualFold(name, class) || strings.EqualFold(name, desktop) {
			md.PrimitiveDecode(prim, &p)
			return name, p
		}
	}
	return "default", p
}

type daemon struct {
	mu        sync.Mutex
	mice      map[string]*Mouse
	receivers map[string]bool // Bolt receivers being watched, by node
	profile   *Profile
}

func (d *daemon) apply(m *Mouse) {
	if d.profile == nil {
		return
	}
	if err := m.Apply(*d.profile); err != nil {
		log.Print(err)
	}
}

func (d *daemon) rescan() {
	d.mu.Lock()
	defer d.mu.Unlock()
	for node, bolt := range hidppNodes() {
		if bolt && !d.receivers[node] {
			d.receivers[node] = true
			go d.watchReceiver(node)
		}
	}
	for _, m := range findMice(d.mice) {
		log.Printf("%s: SmartShift mouse found", m.name)
		status, _ := m.feature(featDeviceStatus)
		d.mice[m.name] = m
		d.apply(m)
		go d.watch(m, status)
	}
}

// watch re-sends the profile when the mouse reconnects (it forgets the wheel
// settings) and forgets the mouse when its node goes away.
func (d *daemon) watch(m *Mouse, status byte) {
	for {
		select {
		case r := <-m.events:
			if status != 0 && r[2] == status && r[3]>>4 == 0 {
				time.Sleep(500 * time.Millisecond)
				d.mu.Lock()
				d.apply(m)
				d.mu.Unlock()
			}
		case <-m.gone:
			log.Printf("%s: gone", m.name)
			d.mu.Lock()
			if d.mice[m.name] == m {
				delete(d.mice, m.name)
			}
			d.mu.Unlock()
			m.Close()
			return
		}
	}
}

// watchReceiver drops a Bolt receiver's mouse when it goes away and finds it
// again when it's back: the receiver's node stays, so nothing in /dev says so.
func (d *daemon) watchReceiver(node string) {
	defer func() {
		d.mu.Lock()
		delete(d.receivers, node)
		d.mu.Unlock()
	}()
	f, err := os.OpenFile(node, os.O_RDWR, 0)
	if err != nil {
		return
	}
	defer f.Close()
	// Have the receiver report its devices' links (register 0x00, wireless
	// notifications); it forgets this when unplugged.
	if _, err := f.Write([]byte{0x10, 0xFF, 0x80, 0x00, 0x00, 0x01, 0x00}); err != nil {
		log.Printf("%s: %v", node, err)
	}
	buf := make([]byte, 64)
	for {
		n, err := f.Read(buf)
		if err != nil {
			return
		}
		slot, up, ok := linkReport(buf[:n])
		if !ok {
			continue
		}
		d.mu.Lock()
		if m := d.mice[mouseName(node, slot)]; m != nil {
			m.Close() // watch forgets it
		}
		d.mu.Unlock()
		if up {
			time.AfterFunc(500*time.Millisecond, d.rescan)
		}
	}
}

// ActiveWindow is called by the KWin script over D-Bus.
func (d *daemon) ActiveWindow(class, desktop string) *dbus.Error {
	go func() {
		name, p := profileFor(class, desktop)
		d.mu.Lock()
		defer d.mu.Unlock()
		if d.profile != nil && *d.profile == p {
			return
		}
		d.profile = &p
		log.Printf("%s -> [%s] %+v", firstSet(class, desktop), name, p)
		for _, m := range d.mice {
			d.apply(m)
		}
	}()
	return nil
}

func firstSet(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

// loadKWinScript (re)loads the script, so it reports the window that is
// active right now.
func loadKWinScript(conn *dbus.Conn) error {
	kwin := conn.Object("org.kde.KWin", "/Scripting")
	const iface = "org.kde.kwin.Scripting."
	var loaded bool
	if err := kwin.Call(iface+"isScriptLoaded", 0, "logi-smartshift").Store(&loaded); err != nil {
		return err
	}
	if loaded {
		kwin.Call(iface+"unloadScript", 0, "logi-smartshift")
	}
	if err := kwin.Call(iface+"loadScript", 0, kwinScript, "logi-smartshift").Err; err != nil {
		return err
	}
	return kwin.Call(iface+"start", 0).Err
}

func runDaemon() {
	log.SetFlags(0)
	conn, err := dbus.ConnectSessionBus()
	if err != nil {
		log.Fatal(err)
	}
	d := &daemon{mice: map[string]*Mouse{}, receivers: map[string]bool{}}
	if err := conn.Export(d, objectPath, busName); err != nil {
		log.Fatal(err)
	}
	reply, err := conn.RequestName(busName, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		log.Fatalf("D-Bus name %s taken (%v)", busName, err)
	}
	d.rescan()
	if err := loadKWinScript(conn); err != nil {
		log.Fatalf("loading the KWin script: %v", err)
	}
	go func() {
		for range time.Tick(30 * time.Second) { // in case an inotify event was missed
			d.rescan()
		}
	}()
	watchDev(d.rescan)
}

// watchDev calls rescan as soon as a hidraw node appears in /dev or gets its
// access rights (udev's uaccess ACL lands just after the node is created), so
// a mouse switched back to this PC gets its profile right away.
func watchDev(rescan func()) {
	fd, err := unix.InotifyInit1(unix.IN_CLOEXEC)
	if err != nil {
		log.Fatal(err)
	}
	if _, err := unix.InotifyAddWatch(fd, "/dev", unix.IN_CREATE|unix.IN_ATTRIB); err != nil {
		log.Fatal(err)
	}
	buf := make([]byte, 4096)
	for {
		n, err := unix.Read(fd, buf)
		if err != nil {
			log.Fatal(err)
		}
		hidraw := false
		for off := 0; off+unix.SizeofInotifyEvent <= n; {
			ev := (*unix.InotifyEvent)(unsafe.Pointer(&buf[off]))
			name := strings.TrimRight(string(buf[off+unix.SizeofInotifyEvent:off+unix.SizeofInotifyEvent+int(ev.Len)]), "\x00")
			hidraw = hidraw || strings.HasPrefix(name, "hidraw")
			off += unix.SizeofInotifyEvent + int(ev.Len)
		}
		if hidraw {
			rescan()
		}
	}
}

func status() {
	mice := findMice(nil)
	if len(mice) == 0 {
		fmt.Fprintln(os.Stderr, "no SmartShift mouse found (connected? readable /dev/hidraw*?)")
		os.Exit(1)
	}
	for _, m := range mice {
		mode, threshold, force, err := m.Read()
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			continue
		}
		name := map[byte]string{1: "free-spin", 2: "ratchet"}[mode]
		fmt.Printf("%s: wheel %s, auto-disengage threshold %d, force %d\n", m.name, name, threshold, force)
	}
}

func main() {
	switch {
	case len(os.Args) == 1:
		runDaemon()
	case len(os.Args) == 2 && os.Args[1] == "status":
		status()
	default:
		fmt.Fprintln(os.Stderr, "usage: logi-smartshift [status]")
		os.Exit(2)
	}
}
