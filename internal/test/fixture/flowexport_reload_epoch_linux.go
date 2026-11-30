//go:build linux

// Design: docs/architecture/flowexport/flow-export-1-counter-export.md -- NetFlow v9 sysUpTime epoch across a reload.
// Related: register_flowexport_reload_epoch_linux.go -- registers this receiver.
package fixture

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// flowEpochSlackMs bounds how far a datagram's sysUpTime may trail the host
// boot clock read right after the datagram arrived. The encoder stamps the
// header before the send, so the header never leads the later read, and a
// loaded machine delays delivery by well under this.
const flowEpochSlackMs = 3000

// flowEpochReadWindow bounds each wait for a datagram. polling-interval 1
// produces one per second.
const flowEpochReadWindow = 10 * time.Second

// flowExportReloadEpoch answers whether NetFlow v9 sysUpTime counts from the
// host's boot, before a reload and after it. The first exporter sends to the
// first port; the reloaded configuration moves the collector to the second
// port, so a datagram there can only come from the exporter the reload
// rebuilt through newExporter.
func flowExportReloadEpoch(ctx context.Context, args []string) error {
	firstPort, err := parsePort(args, 0)
	if err != nil {
		return err
	}
	secondPort, err := parsePort(args, 1)
	if err != nil {
		return err
	}
	firstSock, err := listenUDP(firstPort)
	if err != nil {
		return err
	}
	defer firstSock.Close() //nolint:errcheck // fixture teardown
	secondSock, err := listenUDP(secondPort)
	if err != nil {
		return err
	}
	defer secondSock.Close() //nolint:errcheck // fixture teardown

	return Observe(ctx, "flowexport-reload-epoch", &sdk.Registration{}, func(ctx context.Context, _ *sdk.Plugin) error {
		before, err := readSysUpTimeAgainstBoot(firstSock, "before the reload")
		if err != nil {
			return err
		}
		pid, err := waitDaemon(ctx, 200)
		if err != nil {
			return err
		}
		if err := stageReloadConfig(); err != nil {
			return err
		}
		if err := signalProcess(pid, syscall.SIGHUP); err != nil {
			return err
		}
		after, err := readSysUpTimeAgainstBoot(secondSock, "after the reload")
		if err != nil {
			return err
		}
		// RFC 3954 Section 5.1: sysUpTime is "Time in milliseconds since
		// this device was first booted." A reload boots nothing, so the
		// rebuilt exporter keeps counting on the same epoch. The field is 32
		// bits wide and wraps, so the difference is taken modulo 2^32.
		elapsed := after - before
		if elapsed > uint32(2*flowEpochReadWindow.Milliseconds()) {
			return fmt.Errorf("sysUpTime went from %d ms to %d ms across the reload: the rebuilt exporter restarted its epoch",
				before, after)
		}
		_, err = fmt.Fprintln(os.Stderr, "OK: NetFlow v9 sysUpTime counts from the host boot before and after the reload")
		return err
	})
}

// readSysUpTimeAgainstBoot reads one NetFlow v9 datagram from sock and
// answers its sysUpTime after checking it against the host's CLOCK_BOOTTIME,
// read as soon as the datagram arrived.
func readSysUpTimeAgainstBoot(sock *net.UDPConn, when string) (uint32, error) {
	if err := sock.SetReadDeadline(time.Now().Add(flowEpochReadWindow)); err != nil {
		return 0, fmt.Errorf("%s: set read deadline: %w", when, err)
	}
	data := make([]byte, 65535)
	n, _, err := sock.ReadFromUDP(data)
	if err != nil {
		return 0, fmt.Errorf("%s: no NetFlow v9 datagram arrived: %w", when, err)
	}
	var boot unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &boot); err != nil {
		return 0, fmt.Errorf("%s: read CLOCK_BOOTTIME: %w", when, err)
	}
	if n < 24 {
		return 0, fmt.Errorf("%s: NetFlow v9 datagram too short: %d bytes", when, n)
	}
	if version := binary.BigEndian.Uint16(data[:2]); version != 9 {
		return 0, fmt.Errorf("%s: NetFlow version=%d want 9", when, version)
	}
	sysUpTime := binary.BigEndian.Uint32(data[4:8])
	// The header field is 32 bits of milliseconds, so the boot clock is
	// compared modulo 2^32 too.
	bootMs := uint32(boot.Nano() / int64(time.Millisecond)) //nolint:gosec // modulo 2^32 is the field's own wrap
	lag := bootMs - sysUpTime
	if lag > flowEpochSlackMs {
		return 0, fmt.Errorf("%s: sysUpTime=%d ms but the host booted %d ms ago: the exporter does not count from the host's boot",
			when, sysUpTime, bootMs)
	}
	return sysUpTime, nil
}
