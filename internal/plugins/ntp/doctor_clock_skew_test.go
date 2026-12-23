// VALIDATES: the clock-skew check warns from a reply the client would use and
// says nothing from a reply the client refuses. Method: a real UDP server on
// loopback answers every request with a time ten minutes ahead, so each case
// but the refused field is the same.
// PREVENTS: the doctor telling an operator that a correct clock is wrong because
// a server sent a kiss code, had no time of its own, or was not the one asked.

package ntp

import (
	"encoding/binary"
	"net"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/diagnostic"
)

// ntpUnixSeconds is the number of seconds from 1900 to 1970.
const ntpUnixSeconds = 2208988800

// putNTPTime writes t as a 64-bit NTP timestamp.
func putNTPTime(b []byte, t time.Time) {
	binary.BigEndian.PutUint32(b[0:4], uint32(t.Unix()+ntpUnixSeconds))
	binary.BigEndian.PutUint32(b[4:8], uint32((uint64(t.Nanosecond())<<32)/uint64(time.Second)))
}

// serveNTP answers each request with a stratum 2 version 4 reply whose clock is
// ahead of the host by ahead, after change edited it. It returns the address.
func serveNTP(t *testing.T, ahead time.Duration, change func(reply []byte)) string {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		req := make([]byte, 512)
		for {
			n, client, readErr := conn.ReadFromUDP(req)
			if readErr != nil {
				return
			}
			if n < sntpPacketLen {
				continue
			}
			now := time.Now().Add(ahead)
			reply := make([]byte, sntpPacketLen)
			reply[0] = 0x24 // leap 0, version 4, mode 4 (server)
			reply[1] = 2    // stratum
			putNTPTime(reply[16:24], now.Add(-time.Minute))
			copy(reply[24:32], req[40:48]) // origin: the transmit timestamp of the request
			putNTPTime(reply[32:40], now)
			putNTPTime(reply[40:48], now)
			change(reply)
			if _, writeErr := conn.WriteToUDP(reply, client); writeErr != nil {
				return
			}
		}
	}()
	t.Cleanup(func() {
		if closeErr := conn.Close(); closeErr != nil {
			t.Errorf("close: %v", closeErr)
		}
		<-done
	})
	return conn.LocalAddr().String()
}

func TestCheckClockSkew(t *testing.T) {
	cases := []struct {
		name   string
		ahead  time.Duration
		change func(reply []byte)
		warns  bool
	}{
		{"usable reply", 10 * time.Minute, func([]byte) {}, true},
		{"usable reply, clock behind", -10 * time.Minute, func([]byte) {}, true},
		{"clock right", 0, func([]byte) {}, false},
		{"client mode", 10 * time.Minute, func(b []byte) { b[0] = 0x23 }, false},
		{"leap alarm", 10 * time.Minute, func(b []byte) { b[0] = 0xE4 }, false},
		{"stratum 16", 10 * time.Minute, func(b []byte) { b[1] = 16 }, false},
		{"kiss code", 10 * time.Minute, func(b []byte) {
			b[1] = 0
			copy(b[12:16], "RATE")
		}, false},
		{"origin is not the request", 10 * time.Minute, func(b []byte) { b[31] ^= 0xFF }, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			previous := clockSkewServer
			clockSkewServer = serveNTP(t, tc.ahead, tc.change)
			t.Cleanup(func() { clockSkewServer = previous })

			diags := checkClockSkew(diagnostic.DoctorCheckContext{})
			if !tc.warns {
				if len(diags) != 0 {
					t.Fatalf("diagnostics = %+v, want none", diags)
				}
				return
			}
			requireOneDiag(t, diags, codeClockSkew, diagnostic.SeverityWarning)
		})
	}
}
