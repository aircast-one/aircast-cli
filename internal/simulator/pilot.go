package simulator

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"io"
	"net"
)

const (
	frameStart     = 0xFD
	frameHeader    = 10
	frameChecksum  = 2
	statusText     = 253
	statusTextSeed = 83
	longestFrame   = 300
	longestText    = 50
)

var severities = []string{"emergency", "alert", "critical", "error", "warning", "notice", "info", "debug"}

func ShowPilot(conn net.PacketConn, out io.Writer) {
	packet := make([]byte, longestFrame)
	for {
		n, _, err := conn.ReadFrom(packet)
		if err != nil {
			return
		}
		if line := pilotSees(packet[:n]); line != "" {
			_, _ = fmt.Fprintln(out, line)
		}
	}
}

func pilotSees(packet []byte) string {
	if len(packet) < frameHeader+frameChecksum || packet[0] != frameStart {
		return "Not shown to the pilot: this isn't a MAVLink 2 message"
	}
	if int(packet[7])|int(packet[8])<<8|int(packet[9])<<16 != statusText {
		return ""
	}
	end := frameHeader + int(packet[1])
	if packet[1] == 0 || len(packet) != end+frameChecksum {
		return "Not shown to the pilot: the message has the wrong length"
	}
	if checksum(packet[1:end], statusTextSeed) != binary.LittleEndian.Uint16(packet[end:]) {
		return "Not shown to the pilot: the message has a wrong checksum"
	}
	severity, text := int(packet[frameHeader]), packet[frameHeader+1:end]
	if severity >= len(severities) {
		return fmt.Sprintf("Not shown to the pilot: %d isn't a severity, use 0 to 7", severity)
	}
	text, _, _ = bytes.Cut(text[:min(len(text), longestText)], []byte{0})
	return fmt.Sprintf("Pilot sees (%s): %s", severities[severity], text)
}

func checksum(frame []byte, seed byte) uint16 {
	sum := uint16(0xFFFF)
	for _, b := range append(bytes.Clone(frame), seed) {
		low := b ^ byte(sum)
		low ^= low << 4
		sum = sum>>8 ^ uint16(low)<<8 ^ uint16(low)<<3 ^ uint16(low)>>4
	}
	return sum
}
