// Design: docs/architecture/doctor-and-health-checks.md -- deterministic UDP NTP mock server for clock-skew tests
// Related: internal/plugins/ntp/doctor_clock_skew.go -- checkClockSkew

package fixture

import (
	"context"
	"encoding/binary"
	"flag"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	ntpMockPacketLen   = 48
	ntpMockUnixSeconds = 2208988800
)

func init() {
	Register("ntp/mock-server", runNTPMockServer)
}

func runNTPMockServer(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("ntp/mock-server", flag.ContinueOnError)
	bind := fs.String("bind", "127.0.0.1", "UDP bind IP address")
	port := fs.Int("port", 0, "UDP listen port")
	offset := fs.Duration("offset", 0, "clock offset added to current host time in NTP replies")
	logPath := fs.String("log", "", "optional file path to append one line per received NTP request")
	if err := fs.Parse(args); err != nil {
		return err
	}
	parsedBind, err := netip.ParseAddr(*bind)
	if err != nil {
		return fmt.Errorf("parse --bind %q: %w", *bind, err)
	}

	var lc net.ListenConfig
	addr := net.JoinHostPort(parsedBind.Unmap().String(), strconv.Itoa(*port))
	pc, err := lc.ListenPacket(ctx, "udp", addr)
	if err != nil {
		return fmt.Errorf("listen %s: %w", addr, err)
	}
	stopClose := context.AfterFunc(ctx, func() { _ = pc.Close() })
	defer func() {
		stopClose()
		_ = pc.Close()
	}()

	var ready textbuf.Buffer
	ready.Str("ntp-mock: listening on ").Str(pc.LocalAddr().String()).Byte('\n')
	_, _ = os.Stderr.WriteString(ready.String())

	req := make([]byte, 512)
	for {
		n, remote, readErr := pc.ReadFrom(req)
		if readErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			return readErr
		}
		if n < ntpMockPacketLen {
			continue
		}
		if *logPath != "" {
			appendNTPMockLog(*logPath, remote.String())
		}
		now := time.Now().Add(*offset)
		reply := make([]byte, ntpMockPacketLen)
		reply[0] = 0x24 // leap 0, version 4, mode 4 (server)
		reply[1] = 2    // stratum 2
		putNTPMockTimestamp(reply[16:24], now.Add(-time.Minute))
		copy(reply[24:32], req[40:48]) // origin: transmit timestamp of request
		putNTPMockTimestamp(reply[32:40], now)
		putNTPMockTimestamp(reply[40:48], now)
		if _, writeErr := pc.WriteTo(reply, remote); writeErr != nil {
			if ctx.Err() != nil {
				return nil
			}
			return writeErr
		}
	}
}

func putNTPMockTimestamp(b []byte, t time.Time) {
	secs := max(t.Unix()+ntpMockUnixSeconds, 0)
	binary.BigEndian.PutUint32(b[0:4], uint32(secs)) //nolint:gosec // bounded non-negative NTP epoch seconds
	frac := (uint64(t.Nanosecond()) << 32) / uint64(time.Second)
	binary.BigEndian.PutUint32(b[4:8], uint32(frac)) //nolint:gosec // fractional second fits in uint32
}

func appendNTPMockLog(path, remote string) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) //nolint:gosec // test fixture log path from CLI arg; cliio:allow test fixture appends NTP peer records to a file path, never stdout
	if err != nil {
		return
	}
	_, _ = f.WriteString(remote + "\n")
	_ = f.Close()
}
