// Design: docs/guide/bmp.md -- A Slow Collector Cannot Stall BGP
// RFC: standards/rfc/short/rfc7854.md
// Related: internal/component/bgp/plugins/bmp/sender_drain.go -- enqueueLocked, the
// overflow reset this fixture drives
// Related: plugin_fixture_04_bmp.go -- the other BMP collector fixtures
//
// The slow BMP collector of test/plugin/bmp-slow-collector-reset.ci, and the
// observer plugin that watches ze's side of it. Both register in
// plugin_fixture_04.go.
//
// The collector reads ze's sender stream at a paced rate that keeps every one
// of ze's socket writes inside its per-write deadline while the backlog grows,
// so ze's transmit queue reaches its byte bound and the session is reset there.
// The two processes coordinate through three marker files named for the
// collector port:
//
//	.monitoring  collector -> observer: Route Monitoring is flowing, so ze has
//	             published the connection and "connected" means it
//	.release     observer -> collector: ze reported the session gone, read the
//	             rest of the stream at full speed
//	.done        collector -> observer: the stream ended and was judged
//
// The backlog has to land in ze's queue, and the kernel stands between the two
// processes. A loopback sender's send buffer alone grows to the tcp_wmem
// maximum (4 MiB by default), which is thirty times the bound the test lowers
// the queue to: with it in the way ze's queue stays empty until ze is megabytes
// ahead of the collector. slowCollectorSocket04 therefore shrinks both kernel
// buffers from the collector's side, before the handshake.

package fixture

import (
	"bufio"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

const (
	// slowCollectorRate04 is the slow phase's read rate in bytes per second.
	// ze's drain writes at most one 65588-byte transmit page per write with a
	// 10 s deadline (internal/component/bgp/plugins/bmp/sender.go
	// writeTimeout), so at this rate a write finishes in about four seconds
	// once the socket buffers are full: the deadline stays out of reach, and
	// it is the byte bound that ends the session. The rate is also what ze has
	// to out-produce for a backlog to exist at all, so it is kept low: in the
	// red run of 2026-11-29 a collector reading 40 KB/s had drained the socket
	// when ze stopped, so ze had produced no faster than that.
	slowCollectorRate04 = 16384

	// slowCollectorBurst04 caps the read allowance the collector can save up:
	// one second of the rate. A collector the scheduler held back catches up to
	// its average rate, which is what keeps ze's write inside its deadline on
	// a starved machine, and a stream that was idle for a while is not then
	// read in one gulp.
	slowCollectorBurst04 = slowCollectorRate04

	// slowCollectorTick04 is how long the collector waits for allowance when
	// it has none.
	slowCollectorTick04 = 100 * time.Millisecond

	// slowCollectorReadBuffer04 caps the collector's socket receive buffer, so
	// the kernel on the collector side absorbs as little of the backlog as it
	// can and ze's queue is what holds it.
	slowCollectorReadBuffer04 = 16384

	// slowCollectorSegment04 is the TCP maximum segment size the collector
	// announces in its SYN-ACK. Linux sizes a sender's send buffer in segments
	// (tcp_sndbuf_expand: two congestion windows of at least ten segments
	// each), and a loopback segment is 64 KiB, so ze's send buffer starts above
	// 2 MiB whatever the collector reads. An Ethernet-sized segment brings the
	// same arithmetic to tens of kilobytes, and the small receive window keeps
	// the congestion window from growing far past it.
	slowCollectorSegment04 = 1400

	// RFC 7854 Section 4.1 message types the collector tells apart.
	bmpMsgRouteMonitoring04 = 0
	bmpMsgInitiation04      = 4
	bmpMsgTermination04     = 5
)

func bmpSlowMarker04(port, suffix string) string {
	return filepath.Join(os.TempDir(), "ze-fixture-bmp-slow-"+port+suffix)
}

// markerExists04 reports whether the marker at path exists. A stat failure
// other than absence is an error, never read as "not yet".
func markerExists04(path string) (bool, error) {
	_, err := os.Stat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, fmt.Errorf("stat marker %s: %w", path, err)
}

// waitMarker04 polls for the marker at path, within attempts polls delay apart.
func waitMarker04(ctx context.Context, path string, attempts int, delay time.Duration) error {
	var statErr error
	found := Poll(ctx, attempts, delay, func() bool {
		exists, err := markerExists04(path)
		if err != nil {
			statErr = err
			return true
		}
		return exists
	})
	if statErr != nil {
		return statErr
	}
	if !found {
		return fmt.Errorf("marker %s never appeared", path)
	}
	return nil
}

// slowCollectorSocket04 sets the two options that keep the kernel from holding
// the backlog, on the listening socket so that the handshake of the one
// connection it accepts already carries them: the receive buffer, which the
// accepted socket inherits and which fixes the window it offers, and the
// segment size, which fixes how ze's kernel sizes its send buffer.
func slowCollectorSocket04(_, _ string, raw syscall.RawConn) error {
	var optionErr error
	if err := raw.Control(func(fd uintptr) {
		if err := syscall.SetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF, slowCollectorReadBuffer04); err != nil {
			optionErr = fmt.Errorf("cap the collector receive buffer: %w", err)
			return
		}
		if err := syscall.SetsockoptInt(int(fd), syscall.IPPROTO_TCP, syscall.TCP_MAXSEG, slowCollectorSegment04); err != nil {
			optionErr = fmt.Errorf("cap the collector segment size: %w", err)
		}
	}); err != nil {
		return fmt.Errorf("reach the collector listening socket: %w", err)
	}
	return optionErr
}

// pacedReader04 reads at slowCollectorRate04 until the release marker appears;
// from then on it reads at full speed. It counts what the slow phase read and
// how: a read that returned everything it was allowed found ze ahead of the
// collector, and a read that returned less found the socket dry, which is ze
// producing slower than the collector reads.
// NOT safe for concurrent use: the collector's one reading goroutine owns it.
type pacedReader04 struct {
	conn     net.Conn
	tick     *time.Ticker
	release  string
	released bool

	began     time.Time     // when the slow phase started
	refilled  time.Time     // when the allowance was last topped up
	allowance int           // bytes the slow phase may read now
	slowFor   time.Duration // how long the slow phase lasted, once released

	slowOctets int // bytes the slow phase read
	fullReads  int // slow reads that returned all they were allowed
	shortReads int // slow reads the socket could not fill
}

func newPacedReader04(conn net.Conn, tick *time.Ticker, release string) *pacedReader04 {
	now := time.Now()
	return &pacedReader04{conn: conn, tick: tick, release: release, began: now, refilled: now}
}

// refill adds the allowance earned since the last refill, up to the burst.
func (r *pacedReader04) refill(now time.Time) {
	earned := int(now.Sub(r.refilled)/time.Millisecond) * slowCollectorRate04 / 1000
	if earned == 0 {
		return
	}
	r.refilled = now
	r.allowance = min(r.allowance+earned, slowCollectorBurst04)
}

// slowDuration is how long the slow phase has lasted, or lasted.
func (r *pacedReader04) slowDuration() time.Duration {
	if r.released {
		return r.slowFor
	}
	return time.Since(r.began)
}

func (r *pacedReader04) Read(p []byte) (int, error) {
	if r.released {
		return r.conn.Read(p)
	}
	r.refill(time.Now())
	for r.allowance == 0 {
		<-r.tick.C
		r.refill(time.Now())
	}
	released, err := markerExists04(r.release)
	if err != nil {
		return 0, err
	}
	if released {
		r.slowFor = time.Since(r.began)
		r.released = true
		fmt.Fprintln(os.Stderr, "BMP-SLOW-COLLECTOR: released, reading the rest at full speed")
		return r.conn.Read(p)
	}
	if len(p) > r.allowance {
		p = p[:r.allowance]
	}
	n, err := r.conn.Read(p)
	r.allowance -= n
	r.slowOctets += n
	if n == len(p) {
		r.fullReads++
	} else {
		r.shortReads++
	}
	return n, err
}

// streamEnded04 reports whether err is how a reset stream ends at the
// collector: a clean close, a close inside a message (the drain's in-flight
// write was cut by the reset), or a TCP reset.
func streamEnded04(err error) bool {
	if errors.Is(err, io.EOF) {
		return true
	}
	if errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	return errors.Is(err, syscall.ECONNRESET)
}

// bmpSlowCollector04 accepts ze's one sender connection, reads it slowly until
// the observer releases it, then reads to the end of the stream and judges it:
// the stream MUST open with Initiation, MUST carry Route Monitoring, and its
// last complete message MUST NOT be a Termination, because the overflow reset
// is a bare TCP close (sender_drain.go enqueueLocked).
func bmpSlowCollector04(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New("usage: collector <port>")
	}
	port := args[0]
	for _, suffix := range []string{".monitoring", ".release", ".done"} {
		if err := os.Remove(bmpSlowMarker04(port, suffix)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove stale collector marker: %w", err)
		}
	}
	listen := net.ListenConfig{Control: slowCollectorSocket04}
	listener, err := listen.Listen(ctx, "tcp", net.JoinHostPort("127.0.0.1", port))
	if err != nil {
		return err
	}
	deadline := time.Now().Add(WaitBudget(85, 80*time.Second))
	// The runner holds ze until this line appears (the ready= key on the
	// collector's cmd=background line), so ze never dials a closed port.
	var ready textbuf.Buffer
	ready.Str("BMP-SLOW-COLLECTOR: listening on ").Str(port).Byte('\n').StdErr() //nolint:errcheck // fixture diagnostics
	if tcp, ok := listener.(*net.TCPListener); ok {
		if err := tcp.SetDeadline(deadline); err != nil {
			listener.Close() //nolint:errcheck // fixture teardown on the error path
			return fmt.Errorf("set the collector accept deadline: %w", err)
		}
	}
	conn, err := listener.Accept()
	// One session only: closing the listener refuses ze's reconnect, so
	// "connected" cannot turn true again after the reset.
	listener.Close() //nolint:errcheck // fixture teardown
	if err != nil {
		fmt.Fprintln(os.Stderr, "BMP-SLOW-COLLECTOR: failed: no connection accepted before the deadline")
		return err
	}
	defer conn.Close() //nolint:errcheck // fixture teardown
	if err := conn.SetDeadline(deadline); err != nil {
		return fmt.Errorf("set the collector read deadline: %w", err)
	}

	tick := time.NewTicker(slowCollectorTick04)
	defer tick.Stop()
	paced := newPacedReader04(conn, tick, bmpSlowMarker04(port, ".release"))
	stream := bufio.NewReaderSize(paced, 4096)

	verdict := judgeSlowStream04(stream, port)
	verdict.report(paced)
	if err := os.WriteFile(bmpSlowMarker04(port, ".done"), []byte("1\n"), 0o600); err != nil {
		return fmt.Errorf("write collector done marker: %w", err)
	}
	return verdict.err
}

// slowVerdict04 is what the collector concluded about the stream, and what it
// counted on the way: the counts are printed whatever the verdict, because a
// red run is read from them.
type slowVerdict04 struct {
	octets     int // bytes of complete BMP messages read
	messages   int // complete BMP messages read
	monitoring int // Route Monitoring messages among them
	last       int // type of the last complete message, -1 before the first
	err        error
}

// report prints the verdict in the sentinel shape the .ci matches, then one
// line of counts. Read together the counts say which side was ahead: a slow
// phase made of full reads had ze ahead of the collector, so a session that
// was not reset then held its backlog somewhere other than a full queue; a
// slow phase made of short reads had the collector waiting for ze, and
// slow-bytes over slow-ms is then the rate ze produced at.
func (v slowVerdict04) report(paced *pacedReader04) {
	var out textbuf.Buffer
	if v.err != nil {
		out.Str("BMP-SLOW-COLLECTOR: failed: ").Str(v.err.Error()).Byte('\n')
	} else {
		out.Str("BMP-SLOW-COLLECTOR: stream ended without termination after ").Int(int64(v.monitoring)).
			Str(" route-monitoring messages\n")
	}
	out.Str("BMP-SLOW-COLLECTOR: counts: stream-bytes=").Int(int64(v.octets)).
		Str(" messages=").Int(int64(v.messages)).
		Str(" route-monitoring=").Int(int64(v.monitoring)).
		Str(" last-type=").Int(int64(v.last)).
		Str(" slow-bytes=").Int(int64(paced.slowOctets)).
		Str(" slow-ms=").Int(paced.slowDuration().Milliseconds()).
		Str(" full-reads=").Int(int64(paced.fullReads)).
		Str(" short-reads=").Int(int64(paced.shortReads)).
		Str(" rate-bytes-per-second=").Int(slowCollectorRate04).
		Byte('\n').StdErr() //nolint:errcheck // fixture diagnostics
}

// judgeSlowStream04 reads BMP messages until the stream ends, writing the
// .monitoring marker at the first Route Monitoring.
func judgeSlowStream04(stream io.Reader, port string) slowVerdict04 {
	verdict := slowVerdict04{last: -1}
	header := make([]byte, 6)
	payload := make([]byte, 65535)
	for {
		if _, err := io.ReadFull(stream, header); err != nil {
			return endOfSlowStream04(verdict, err)
		}
		length := binary.BigEndian.Uint32(header[1:5])
		if header[0] != 3 {
			verdict.err = fmt.Errorf("BMP version %d, want 3", header[0])
			return verdict
		}
		if length < 6 {
			verdict.err = fmt.Errorf("BMP length %d below the 6-byte common header", length)
			return verdict
		}
		if length > 65535 {
			verdict.err = fmt.Errorf("BMP length %d above 65535", length)
			return verdict
		}
		if _, err := io.ReadFull(stream, payload[:length-6]); err != nil {
			return endOfSlowStream04(verdict, err)
		}
		kind := int(header[5])
		if verdict.messages == 0 && kind != bmpMsgInitiation04 {
			verdict.err = fmt.Errorf("first message type %d, want Initiation (%d)", kind, bmpMsgInitiation04)
			return verdict
		}
		verdict.messages++
		verdict.octets += int(length)
		verdict.last = kind
		if kind != bmpMsgRouteMonitoring04 {
			continue
		}
		verdict.monitoring++
		if verdict.monitoring == 1 {
			if err := os.WriteFile(bmpSlowMarker04(port, ".monitoring"), []byte("1\n"), 0o600); err != nil {
				verdict.err = fmt.Errorf("write collector monitoring marker: %w", err)
				return verdict
			}
		}
	}
}

// endOfSlowStream04 judges the stream once a read failed: the failure must be
// the end of the stream, after Route Monitoring, with no Termination last.
func endOfSlowStream04(verdict slowVerdict04, err error) slowVerdict04 {
	if !streamEnded04(err) {
		verdict.err = fmt.Errorf("reading the stream: %w", err)
		return verdict
	}
	if verdict.monitoring == 0 {
		verdict.err = errors.New("the stream ended before any Route Monitoring")
		return verdict
	}
	if verdict.last == bmpMsgTermination04 {
		verdict.err = errors.New("the stream ended with a Termination message; the overflow reset is a bare TCP close")
	}
	return verdict
}

// bmpSlowObserver04 waits for Route Monitoring to reach the collector, then
// for ze to report that collector disconnected, which with the collector's
// listener closed is the reset and nothing else; then it releases the
// collector and waits for its verdict, and for ze to have sent the BGP peer
// its End-of-RIB, before the daemon stops.
func bmpSlowObserver04(ctx context.Context, p *sdk.Plugin) error {
	const delay = 200 * time.Millisecond
	_, value, err := pollCommand04(ctx, p, WaitAttempts(20, delay, 100), "show bmp | collectors", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		collectors := mapSlice04(data["collectors"])
		return status == statusDone && len(collectors) == 1 && number04(collectors[0]["port"]) > 0
	})
	if err != nil {
		return err
	}
	data, _ := value.(map[string]any)
	port := strconv.Itoa(int(number04(mapSlice04(data["collectors"])[0]["port"])))

	if err := waitMarker04(ctx, bmpSlowMarker04(port, ".monitoring"), WaitAttempts(30, delay, 150), delay); err != nil {
		return fmt.Errorf("the collector never received a Route Monitoring message: %w", err)
	}
	if _, _, err := pollCommand04(ctx, p, WaitAttempts(40, delay, 200), "show bmp | collectors", func(status string, value any) bool {
		data, _ := value.(map[string]any)
		collectors := mapSlice04(data["collectors"])
		return status == statusDone && len(collectors) == 1 && collectors[0]["connected"] == false
	}); err != nil {
		return fmt.Errorf("ze never reset the slow collector's session: %w", err)
	}
	fmt.Fprintln(os.Stderr, "BMP-SLOW-OBSERVER: ze reports the collector disconnected")

	if err := os.WriteFile(bmpSlowMarker04(port, ".release"), []byte("1\n"), 0o600); err != nil {
		return fmt.Errorf("write collector release marker: %w", err)
	}
	if err := waitMarker04(ctx, bmpSlowMarker04(port, ".done"), WaitAttempts(20, delay, 100), delay); err != nil {
		return fmt.Errorf("the collector never judged the end of its stream: %w", err)
	}
	// The BGP peer's script expects ze's End-of-RIB, the only frame ze sends
	// it. Route Monitoring reached the collector, so the session was up, and
	// ze sends its End-of-RIB as the session starts: this wait normally
	// returns at once. It makes that send a checked condition, not an
	// assumption, before Observe asks the daemon to stop.
	if err := waitPeerEOR04(ctx, p); err != nil {
		return fmt.Errorf("ze never sent its End-of-RIB to the BGP peer: %w", err)
	}
	return nil
}
