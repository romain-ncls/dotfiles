package main

import "testing"

func TestSensitivityToThreshold(t *testing.T) {
	// 88 -> 10 was read back from an MX Anywhere 3S after Options+ set it
	for s, want := range map[int]byte{0: 50, 50: 27, 88: 10, 100: 4, -5: 50, 150: 4} {
		if got := sensitivityToThreshold(s); got != want {
			t.Errorf("sensitivityToThreshold(%d) = %d, want %d", s, got, want)
		}
	}
}

func TestLinkReport(t *testing.T) {
	for _, c := range []struct {
		r        []byte
		slot     byte
		up, want bool
	}{
		{[]byte{0x10, 0x02, 0x41, 0x10, 0x02, 0x37, 0xB0}, 2, true, true},
		{[]byte{0x10, 0x02, 0x41, 0x10, 0x42, 0x37, 0xB0}, 2, false, true},
		{[]byte{0x10, 0xFF, 0x41, 0x10, 0x02, 0x37, 0xB0}, 0, false, false}, // the receiver itself
		{[]byte{0x10, 0x02, 0x8F, 0x00, 0x0A, 0x04, 0x00}, 0, false, false}, // an error reply
		{[]byte{0x10, 0x02, 0x41}, 0, false, false},
	} {
		if slot, up, ok := linkReport(c.r); slot != c.slot || up != c.up || ok != c.want {
			t.Errorf("linkReport(% x) = %d, %v, %v", c.r, slot, up, ok)
		}
	}
}
