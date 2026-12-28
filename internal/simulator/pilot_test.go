package simulator

import (
	"encoding/hex"
	"strings"
	"testing"
)

func TestOnlyWholeMessagesReachThePilot(t *testing.T) {
	raw, err := hex.DecodeString("fd0c00000001bffd000004" + hex.EncodeToString([]byte("Battery low")))
	if err != nil {
		t.Fatal(err)
	}
	sum := checksum(raw[1:], statusTextSeed)
	good := append(raw, byte(sum), byte(sum>>8))
	broken := append(append([]byte{}, raw...), 0, 0)
	heartbeat := append([]byte{frameStart, 0, 0, 0, 0, 1, 191, 0, 0, 0}, 0, 0)
	for want, packet := range map[string][]byte{
		"Pilot sees (warning): Battery low": good,
		"wrong checksum":                    broken,
		"wrong length":                      good[:20],
		"isn't a MAVLink 2 message":         []byte("Battery low"),
	} {
		if got := pilotSees(packet); !strings.Contains(got, want) {
			t.Errorf("want %q, got %q", want, got)
		}
	}
	if got := pilotSees(heartbeat); got != "" {
		t.Errorf("a heartbeat shows %q", got)
	}
}

func TestTheChecksumIsMAVLinks(t *testing.T) {
	if got := checksum([]byte("12345678"), '9'); got != 0x6F91 {
		t.Errorf("got %#x", got)
	}
}
