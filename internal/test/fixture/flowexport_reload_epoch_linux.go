//go:build linux

// Design: docs/architecture/flowexport/flow-export-1-counter-export.md -- NetFlow v9 sysUpTime epoch across a reload.
// Related: register_flowexport_reload_epoch_linux.go -- registers this receiver.
package fixture

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"os"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// flowEpochSlackMs bounds how far a datagram's sysUpTime may trail the host
// boot clock at the instant the kernel queued the datagram on the receiver's
// socket. The encoder stamps the header before the send, so the header never
// leads that instant; only the daemon's own stamp-to-send gap separates them.
// The instant is the kernel's receive timestamp, never the moment this
// receiver read the socket: the observer starts after the exporter's first
// datagrams were already queued, and how long they waited there depends on
// the machine's load, not on the epoch under test.
const flowEpochSlackMs = 3000

// flowEpochStamp is one datagram's header sysUpTime beside the host boot
// clock, in milliseconds modulo 2^32, at the instant the kernel queued it.
type flowEpochStamp struct {
	sysUpTime uint32
	bootMs    uint32
}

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
	// Both sockets stamp arrivals before the daemon can send to either, so
	// every datagram the observer reads carries its kernel receive time.
	if err := stampArrivals(firstSock); err != nil {
		return err
	}
	if err := stampArrivals(secondSock); err != nil {
		return err
	}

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
		// rebuilt exporter keeps counting on the same epoch: its sysUpTime
		// advances by the boot-clock time between the two arrivals, within
		// the slack. The field is 32 bits wide and wraps, so both
		// differences are taken modulo 2^32, and their gap is read signed:
		// each stamp trails its own arrival by up to the slack, so the gap
		// may fall either side of zero.
		advanced := after.sysUpTime - before.sysUpTime
		passed := after.bootMs - before.bootMs
		drift := int64(int32(passed - advanced)) //nolint:gosec // a wrapped difference read as signed is the point
		if drift > flowEpochSlackMs {
			return fmt.Errorf("sysUpTime went from %d ms to %d ms across the reload while the host clock moved %d ms: the rebuilt exporter restarted its epoch",
				before.sysUpTime, after.sysUpTime, passed)
		}
		if -drift > flowEpochSlackMs {
			return fmt.Errorf("sysUpTime went from %d ms to %d ms across the reload while the host clock moved only %d ms: the rebuilt exporter runs ahead of the host's boot",
				before.sysUpTime, after.sysUpTime, passed)
		}
		_, err = fmt.Fprintln(os.Stderr, "OK: NetFlow v9 sysUpTime counts from the host boot before and after the reload")
		return err
	})
}

// stampArrivals makes the kernel record, on every datagram sock receives, the
// CLOCK_REALTIME instant it queued the datagram (SO_TIMESTAMPNS).
func stampArrivals(sock *net.UDPConn) error {
	raw, err := sock.SyscallConn()
	if err != nil {
		return fmt.Errorf("syscall conn: %w", err)
	}
	var innerErr error
	if ctrlErr := raw.Control(func(fd uintptr) {
		innerErr = unix.SetsockoptInt(int(fd), unix.SOL_SOCKET, unix.SO_TIMESTAMPNS, 1)
	}); ctrlErr != nil {
		return fmt.Errorf("rawconn control: %w", ctrlErr)
	}
	if innerErr != nil {
		return fmt.Errorf("setsockopt SO_TIMESTAMPNS: %w", innerErr)
	}
	return nil
}

// readSysUpTimeAgainstBoot reads one NetFlow v9 datagram from sock and
// answers its sysUpTime beside the host's CLOCK_BOOTTIME at the instant the
// kernel queued it, after checking the one counts from the other.
func readSysUpTimeAgainstBoot(sock *net.UDPConn, when string) (flowEpochStamp, error) {
	if err := sock.SetReadDeadline(time.Now().Add(flowEpochReadWindow)); err != nil {
		return flowEpochStamp{}, fmt.Errorf("%s: set read deadline: %w", when, err)
	}
	data := make([]byte, 65535)
	// Room for one control message holding the kernel's struct timespec,
	// which is what SCM_TIMESTAMPNS carries.
	oob := make([]byte, unix.CmsgSpace(binary.Size(unix.Timespec{})))
	n, oobn, _, _, err := sock.ReadMsgUDP(data, oob)
	if err != nil {
		return flowEpochStamp{}, fmt.Errorf("%s: no NetFlow v9 datagram arrived: %w", when, err)
	}
	var boot, now unix.Timespec
	if err := unix.ClockGettime(unix.CLOCK_BOOTTIME, &boot); err != nil {
		return flowEpochStamp{}, fmt.Errorf("%s: read CLOCK_BOOTTIME: %w", when, err)
	}
	if err := unix.ClockGettime(unix.CLOCK_REALTIME, &now); err != nil {
		return flowEpochStamp{}, fmt.Errorf("%s: read CLOCK_REALTIME: %w", when, err)
	}
	arrival, err := arrivalOf(oob[:oobn])
	if err != nil {
		return flowEpochStamp{}, fmt.Errorf("%s: %w", when, err)
	}
	queued := now.Nano() - arrival
	if queued < 0 {
		return flowEpochStamp{}, fmt.Errorf("%s: the datagram arrived %d ns after the clock read that followed it: CLOCK_REALTIME stepped back, so the arrival instant cannot be placed", when, -queued)
	}
	if n < 24 {
		return flowEpochStamp{}, fmt.Errorf("%s: NetFlow v9 datagram too short: %d bytes", when, n)
	}
	if version := binary.BigEndian.Uint16(data[:2]); version != 9 {
		return flowEpochStamp{}, fmt.Errorf("%s: NetFlow version=%d want 9", when, version)
	}
	// The header field is 32 bits of milliseconds, so the boot clock is
	// compared modulo 2^32 too.
	stamp := flowEpochStamp{
		sysUpTime: binary.BigEndian.Uint32(data[4:8]),
		bootMs:    uint32((boot.Nano() - queued) / int64(time.Millisecond)), //nolint:gosec // modulo 2^32 is the field's own wrap
	}
	lag := stamp.bootMs - stamp.sysUpTime
	if lag > flowEpochSlackMs {
		return flowEpochStamp{}, fmt.Errorf("%s: sysUpTime=%d ms but the host had booted %d ms before the datagram arrived: the exporter does not count from the host's boot",
			when, stamp.sysUpTime, stamp.bootMs)
	}
	return stamp, nil
}

// arrivalOf answers the SCM_TIMESTAMPNS instant, in nanoseconds of
// CLOCK_REALTIME, that the control messages of one datagram carry. A datagram
// without it is refused: its arrival instant is unknown.
func arrivalOf(oob []byte) (int64, error) {
	messages, err := unix.ParseSocketControlMessage(oob)
	if err != nil {
		return 0, fmt.Errorf("parse the datagram's control messages: %w", err)
	}
	for _, message := range messages {
		if message.Header.Level != unix.SOL_SOCKET {
			continue
		}
		if message.Header.Type != unix.SCM_TIMESTAMPNS {
			continue
		}
		var arrival unix.Timespec
		if _, err := binary.Decode(message.Data, binary.NativeEndian, &arrival); err != nil {
			return 0, fmt.Errorf("decode SCM_TIMESTAMPNS of %d octets: %w", len(message.Data), err)
		}
		return arrival.Nano(), nil
	}
	return 0, errors.New("the datagram carries no SCM_TIMESTAMPNS, so its arrival instant is unknown")
}
