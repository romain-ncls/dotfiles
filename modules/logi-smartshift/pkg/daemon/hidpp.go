package main

import (
	"bytes"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	featSmartShift   = 0x2111 // SmartShift enhanced (with tunable scroll force)
	featDeviceStatus = 0x1D4B // wireless device status: tells us when the mouse reconnects
	swid             = 0x0A   // our software id; the kernel driver and events use others

	direct    = 0xFF // device index of a mouse that has its own hidraw node
	boltSlots = 6    // a Bolt receiver's devices are at indexes 1 to 6 of its node
)

var errTimeout = errors.New("no answer")

// Mouse is a Logitech device spoken to in HID++ 2.0 over its hidraw node, or
// over its Bolt receiver's.
type Mouse struct {
	name     string // the node, and the slot on a receiver
	index    byte   // direct, or the slot
	f        *os.File
	mu       sync.Mutex // one request at a time
	replies  chan []byte
	features map[uint16]byte
	events   chan []byte // reports the mouse sends on its own
	gone     chan struct{}
}

func openMouse(node string, index byte) (*Mouse, error) {
	f, err := os.OpenFile(node, os.O_RDWR, 0)
	if err != nil {
		return nil, err
	}
	m := &Mouse{name: mouseName(node, index), index: index, f: f, replies: make(chan []byte, 8), events: make(chan []byte, 8), features: map[uint16]byte{}, gone: make(chan struct{})}
	go m.readLoop()
	return m, nil
}

func mouseName(node string, index byte) string {
	if index == direct {
		return node
	}
	return fmt.Sprintf("%s slot %d", node, index)
}

func (m *Mouse) Close() { m.f.Close() }

// readLoop hands replies to request and everything else to events.
func (m *Mouse) readLoop() {
	defer close(m.gone)
	buf := make([]byte, 64)
	for {
		n, err := m.f.Read(buf)
		if err != nil {
			return
		}
		r := append([]byte(nil), buf[:n]...)
		if len(r) < 6 || (r[0] != 0x10 && r[0] != 0x11) {
			continue
		}
		if m.index != direct && r[1] != m.index { // another device of the receiver
			continue
		}
		if r[3]&0x0F == swid || (r[2] == 0xFF || r[2] == 0x8F) && r[4]&0x0F == swid {
			select {
			case m.replies <- r:
			default:
			}
		} else {
			select {
			case m.events <- r:
			default:
			}
		}
	}
}

func (m *Mouse) request(index, fn byte, params ...byte) ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	fnsw := fn<<4 | swid
	msg := make([]byte, 20)
	copy(msg, []byte{0x11, m.index, index, fnsw})
	copy(msg[4:], params)
	for len(m.replies) > 0 { // drop late replies to an earlier request
		<-m.replies
	}
	if _, err := m.f.Write(msg); err != nil {
		return nil, err
	}
	// An idle mouse on a Bolt receiver listens every half second or so, and
	// was seen to answer after a full one.
	timeout := time.After(3 * time.Second)
	for {
		select {
		case r := <-m.replies:
			if (r[2] == 0xFF || r[2] == 0x8F) && r[3] == index && r[4] == fnsw {
				return nil, fmt.Errorf("%s: HID++ error %#x", m.name, r[5])
			}
			if r[2] == index && r[3] == fnsw {
				return r[4:], nil
			}
		case <-m.gone:
			return nil, fmt.Errorf("%s: gone", m.name)
		case <-timeout:
			return nil, fmt.Errorf("%s: %w", m.name, errTimeout)
		}
	}
}

// feature returns the index of a HID++ 2.0 feature (0 = the device lacks it).
func (m *Mouse) feature(id uint16) (byte, error) {
	if i, ok := m.features[id]; ok {
		return i, nil
	}
	r, err := m.request(0, 0, byte(id>>8), byte(id))
	if err != nil {
		return 0, err
	}
	m.features[id] = r[0]
	return r[0], nil
}

// Read returns the wheel mode (1 free-spin, 2 ratchet), the auto-disengage
// threshold and the scroll force.
func (m *Mouse) Read() (mode, threshold, force byte, err error) {
	i, err := m.feature(featSmartShift)
	if err != nil {
		return
	}
	r, err := m.request(i, 1)
	if err != nil {
		return
	}
	return r[0], r[1], r[2], nil
}

func (m *Mouse) Apply(p Profile) error {
	threshold := byte(0xFF) // never free-spins
	if p.SmartShift {
		threshold = sensitivityToThreshold(p.Sensitivity)
	}
	force := byte(min(100, max(1, p.Force)))
	// The wheel only takes new values when the mode is sent with them (0 =
	// "unchanged" stores them until the next power cycle). Send the current
	// mode back, so a free-spin chosen with the button stays.
	mode, _, _, err := m.Read()
	if err != nil {
		return err
	}
	i, _ := m.feature(featSmartShift)
	_, err = m.request(i, 2, mode, threshold, force)
	return err
}

// sensitivityToThreshold maps Options+ sensitivity (0-100, higher = free-spins
// sooner) to the device's auto-disengage threshold (higher = needs a faster
// flick): 50 + round(-0.46 * s), the formula in logioptionsplus_agent.exe
// (devio_feature_xsmartshift; 0 -> 50, 50 -> 27, 88 -> 10, 100 -> 4).
func sensitivityToThreshold(s int) byte {
	return byte(50 + math.Round(float64(min(100, max(0, s)))*-46/100))
}

// hidppNodes returns the hidraw nodes of Logitech devices that speak HID++,
// and whether each is a Bolt receiver. The kernel has no driver for that one
// (added for 7.3, then reverted): its mice have no node of their own, and are
// spoken to through the receiver's. Should the driver come back, it gives
// them their nodes, as it does behind the older receivers.
func hidppNodes() map[string]bool {
	nodes := map[string]bool{}
	dirs, _ := filepath.Glob("/sys/class/hidraw/hidraw*")
	for _, dir := range dirs {
		uevent, err1 := os.ReadFile(dir + "/device/uevent")
		desc, err2 := os.ReadFile(dir + "/device/report_descriptor")
		if err1 != nil || err2 != nil || !strings.Contains(string(uevent), ":0000046D:") ||
			!bytes.Contains(desc, []byte{0x85, 0x11}) { // no long HID++ report
			continue
		}
		driver, _ := os.Readlink(dir + "/device/driver")
		nodes["/dev/"+filepath.Base(dir)] = strings.Contains(string(uevent), ":0000046D:0000C548") &&
			filepath.Base(driver) != "logitech-djreceiver"
	}
	return nodes
}

// findMice opens the Logitech mice that have SmartShift, skipping those in
// skip (by name).
func findMice(skip map[string]*Mouse) []*Mouse {
	var mice []*Mouse
	for node, bolt := range hidppNodes() {
		indexes := []byte{direct}
		if bolt {
			indexes = indexes[:0]
			for slot := byte(1); slot <= boltSlots; slot++ {
				indexes = append(indexes, slot)
			}
		}
		for _, index := range indexes {
			if _, ok := skip[mouseName(node, index)]; ok {
				continue
			}
			m, err := openMouse(node, index)
			if err != nil {
				continue
			}
			if i, err := m.feature(featSmartShift); err == nil && i != 0 {
				mice = append(mice, m)
			} else {
				m.Close()
			}
		}
	}
	return mice
}

// linkReport reads a receiver's report that one of its devices connected or
// went away (HID++ 1.0 notification 0x41).
func linkReport(r []byte) (slot byte, up, ok bool) {
	if len(r) < 7 || r[0] != 0x10 || r[2] != 0x41 || r[1] < 1 || r[1] > boltSlots {
		return 0, false, false
	}
	return r[1], r[4]&0x40 == 0, true
}
