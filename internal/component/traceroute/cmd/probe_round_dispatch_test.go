// Design: docs/architecture/diagnostics/active-probes.md -- the timeout and the probes of a probe round
// Related: probe_round.go -- roundArgsOf, doProbeRound, roundHopOf
// Related: stream.go -- streamProbeRound, the round of the live routes

package cmd

import (
	"context"
	"encoding/binary"
	"io"
	"net"
	"net/netip"
	"os"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/probe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const roundTarget = "192.0.2.1"

// roundConn is a ttlSetter that hands over its scripted replies, then blocks
// each read until the deadline, as a socket no more answers reach does. It
// keeps the first deadline a round sets. Safe for concurrent use.
type roundConn struct {
	mu      sync.Mutex
	replies [][]byte
	// ttl is the time-to-live set last, and sent holds the time-to-live and
	// the sequence number of each probe written, in order.
	ttl      int
	sent     [][2]int
	first    time.Time
	deadline time.Time
	changed  chan struct{}
	// onDeadline, when set, runs once, after the first deadline is kept.
	onDeadline func()
	// expired makes a read with no reply fail at once, as if its deadline had
	// passed, for a test that asks only which deadline was set.
	expired bool
}

func newRoundConn(replies ...[]byte) *roundConn {
	return &roundConn{replies: replies, changed: make(chan struct{}, 1)}
}

func (c *roundConn) Identifier() uint16                          { return 7 }
func (c *roundConn) Close() error                                { return nil }
func (c *roundConn) DrainErrors(_ func(probe.QueuedError)) error { return nil }

func (c *roundConn) setTTL(ttl int) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.ttl = ttl
	return nil
}

func (c *roundConn) WriteTo(p []byte, _ net.Addr) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sent = append(c.sent, [2]int{c.ttl, int(binary.BigEndian.Uint16(p[6:8]))})
	return len(p), nil
}

func (c *roundConn) SetDeadline(at time.Time) error {
	c.mu.Lock()
	c.deadline = at
	var notify func()
	if c.first.IsZero() {
		c.first = at
		notify = c.onDeadline
	}
	c.mu.Unlock()
	select {
	case c.changed <- struct{}{}:
	default: // A wake is already pending, and the read reloads the deadline.
	}
	if notify != nil {
		notify()
	}
	return nil
}

func (c *roundConn) ReadFrom(b []byte) (int, net.Addr, error) {
	for {
		c.mu.Lock()
		if len(c.replies) > 0 {
			n := copy(b, c.replies[0])
			c.replies = c.replies[1:]
			c.mu.Unlock()
			return n, &net.IPAddr{IP: net.ParseIP(roundTarget)}, nil
		}
		remaining := time.Until(c.deadline)
		expired := c.expired
		c.mu.Unlock()
		if expired || remaining <= 0 {
			return 0, nil, os.ErrDeadlineExceeded
		}
		timer := time.NewTimer(remaining)
		select {
		case <-timer.C:
		case <-c.changed:
			timer.Stop()
		}
	}
}

func (c *roundConn) firstDeadline() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.first
}

// targetReply is the echo reply of the target to the nth probe of the round,
// counted from 1.
func targetReply(nth int) []byte {
	_, reply := probe.EchoTypes(netip.MustParseAddr(roundTarget))
	b := make([]byte, 8)
	b[0] = reply
	binary.BigEndian.PutUint16(b[4:6], 7)
	binary.BigEndian.PutUint16(b[6:8], uint16(nth-1))
	return b
}

// expiredReply is the Time Exceeded a router answers to the nth probe of the
// round, counted from 1: the ICMP error header, the IPv4 header it quotes, and
// the echo header behind it.
func expiredReply(nth int) []byte {
	b := make([]byte, 36)
	b[0] = 11
	b[8] = 0x45
	binary.BigEndian.PutUint16(b[32:34], 7)
	binary.BigEndian.PutUint16(b[34:36], uint16(nth-1))
	return b
}

// standInRound makes conn the socket of every round the test runs, and counts
// the sockets opened.
func standInRound(t *testing.T, conn *roundConn) *int {
	t.Helper()
	opened := new(int)
	realOpener, realTTLConn := openProbeConn, newTTLConn
	openProbeConn = func(context.Context, probe.Family, netip.Addr, probe.DFMode) (probeSocket, error) {
		*opened++
		return deadProbeConn{}, nil
	}
	newTTLConn = func(probeSocket, bool) ttlSetter { return conn }
	t.Cleanup(func() { openProbeConn, newTTLConn = realOpener, realTTLConn })
	return opened
}

// tracerouteDispatcher answers a dispatcher loaded the way the daemon loads
// its builtins: every registered RPC at the path its YANG declares.
func tracerouteDispatcher(t *testing.T) *plugindispatch.Dispatcher {
	t.Helper()
	loader, err := yang.DefaultLoader()
	require.NoError(t, err, "load the embedded YANG modules")
	d := plugindispatch.NewDispatcher()
	require.NoError(t, plugindispatch.LoadBuiltins(d, yang.WireMethodToPath(loader),
		yang.PathToDescription(loader), yang.PathToHelp(loader), yang.PathToArgDefs(loader), yang.BuildCommandTree(loader)))
	return d
}

// TestProbeRoundWaitsForTheTypedTimeout dispatches each line and compares the
// deadline its round set on the socket with the time around the dispatch.
//
// VALIDATES: the timeout of show probe-round and of the one-shot monitor
// traceroute is the wait of the round, 1s when absent.
// PREVENTS: a timeout the command accepts and never reads.
func TestProbeRoundWaitsForTheTypedTimeout(t *testing.T) {
	d := tracerouteDispatcher(t)
	for _, tc := range []struct {
		line string
		wait time.Duration
		hops int
	}{
		{"show probe-round 192.0.2.1", time.Second, 16},
		{"show probe-round 192.0.2.1 timeout 5s", 5 * time.Second, 16},
		{"show probe-round destination 192.0.2.1 timeout 30s max-hops 30", 30 * time.Second, 30},
		{"monitor traceroute 192.0.2.1", time.Second, 16},
		{"monitor traceroute 192.0.2.1 max-hops 4 timeout 5s", 5 * time.Second, 4},
	} {
		t.Run(tc.line, func(t *testing.T) {
			conn := newRoundConn()
			conn.expired = true
			standInRound(t, conn)

			before := time.Now()
			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, tc.line)
			after := time.Now()

			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			got := conn.firstDeadline()
			assert.False(t, got.Before(before.Add(tc.wait)), "the round waits %v, want %v", got.Sub(before), tc.wait)
			assert.False(t, got.After(after.Add(tc.wait)), "the round waits %v, want %v", got.Sub(after), tc.wait)
			data, isMap := resp.Data.(plugin.Map)
			require.True(t, isMap, "data is %T", resp.Data)
			assert.Len(t, data[fieldHops], tc.hops)
		})
	}
}

// TestProbeRoundSendsTheTypedProbes dispatches each line and reads the
// time-to-live and the sequence number of every packet its round wrote.
//
// VALIDATES: show probe-round sends the typed number of probes at each hop,
// one when absent, each with a sequence number of its own; monitor traceroute
// sends one.
// PREVENTS: a probes value the command accepts and never reads.
func TestProbeRoundSendsTheTypedProbes(t *testing.T) {
	d := tracerouteDispatcher(t)
	for _, tc := range []struct {
		line         string
		hops, probes int
	}{
		{"show probe-round 192.0.2.1 max-hops 4", 4, 1},
		{"show probe-round 192.0.2.1 max-hops 4 probes 3", 4, 3},
		{"show probe-round probes 10 destination 192.0.2.1 max-hops 64", 64, 10},
		{"monitor traceroute 192.0.2.1 max-hops 4", 4, 1},
	} {
		t.Run(tc.line, func(t *testing.T) {
			conn := newRoundConn()
			conn.expired = true
			standInRound(t, conn)

			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, tc.line)
			require.NoError(t, err)
			require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
			require.Len(t, conn.sent, tc.hops*tc.probes)
			for i, sent := range conn.sent {
				assert.Equal(t, [2]int{i/tc.probes + 1, i}, sent, "packet %d", i)
			}
			data, isMap := resp.Data.(plugin.Map)
			require.True(t, isMap, "data is %T", resp.Data)
			assert.Len(t, data[fieldHops], tc.hops, "one row for each hop, whatever its probes")
		})
	}
}

// TestProbeRoundAnswersOneRowForSeveralProbes dispatches a round whose router
// answers two of the three probes of hop 1, and whose target answers all those
// of hop 2.
//
// VALIDATES: a hop with several probes answers in the row show traceroute
// gives it, and the round ends at the hop that reached the target.
// PREVENTS: a reply counted for the hop its sequence number names when each
// hop has one probe.
func TestProbeRoundAnswersOneRowForSeveralProbes(t *testing.T) {
	d := tracerouteDispatcher(t)
	conn := newRoundConn(expiredReply(1), targetReply(6), expiredReply(3), targetReply(4), targetReply(5))
	conn.expired = true
	standInRound(t, conn)

	resp, err := d.Dispatch(&plugindispatch.CommandContext{}, "show probe-round 192.0.2.1 probes 3 max-hops 4")
	require.NoError(t, err)
	require.Equal(t, plugin.StatusDone, resp.Status, resp.Error)
	data, isMap := resp.Data.(plugin.Map)
	require.True(t, isMap, "data is %T", resp.Data)
	hops, isHops := data[fieldHops].([]map[string]any)
	require.True(t, isHops, "hops is %T", data[fieldHops])
	require.Len(t, hops, 2)
	for i, hop := range hops {
		assert.Len(t, hop, 3, "hop %d", i+1)
		assert.Equal(t, i+1, hop[fieldTTL])
		assert.Equal(t, roundTarget, hop[fieldAddr])
		assert.IsType(t, float64(0), hop["rtt-ms"])
	}
}

// TestRoundHopOfFollowsShowTraceroute folds the results of one hop.
//
// VALIDATES: a hop names the router of its first answered probe and the time
// of its last answered one, and reached the target when any probe did.
// PREVENTS: a lost probe hiding the answers of the others.
func TestRoundHopOfFollowsShowTraceroute(t *testing.T) {
	near := probeResult{addr: "10.0.0.1", rttMS: 1, hasRTT: true}
	far := probeResult{addr: "10.0.0.2", rttMS: 2, hasRTT: true, reached: true}
	for _, tc := range []struct {
		name    string
		results []probeResult
		addr    string
		rtt     any
		reached bool
	}{
		{"one answer", []probeResult{near}, "10.0.0.1", 1.0, false},
		{"no answer", []probeResult{{}, {}}, "*", nil, false},
		{"first and last lost", []probeResult{{}, near, far, {}}, "10.0.0.1", 2.0, true},
		{"target first", []probeResult{far, near}, "10.0.0.2", 1.0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hop, reached := roundHopOf(5, tc.results)
			assert.Equal(t, map[string]any{fieldTTL: 5, fieldAddr: tc.addr, "rtt-ms": tc.rtt}, hop)
			assert.Equal(t, tc.reached, reached)
		})
	}
}

// TestRoundWaitsForEveryProbeThatMatters measures rounds of three probes at
// each hop, with a 30s wait, on a virtual clock.
//
// VALIDATES: a round ends early once every probe up to the target's hop has
// answered, and waits for one that has not, on the target's hop or before it.
// PREVENTS: a round that ends at the first answer of each hop, and one that
// waits for a hop beyond the target.
func TestRoundWaitsForEveryProbeThatMatters(t *testing.T) {
	const wait = 30 * time.Second
	for _, tc := range []struct {
		name    string
		replies [][]byte
		took    time.Duration
	}{
		{"all answered", [][]byte{
			expiredReply(1), expiredReply(2), expiredReply(3), targetReply(4), targetReply(5), targetReply(6),
		}, 0},
		{"one lost at the target", [][]byte{
			expiredReply(1), expiredReply(2), expiredReply(3), targetReply(4), targetReply(5),
		}, wait},
		{"one lost before it", [][]byte{
			expiredReply(1), expiredReply(2), targetReply(4), targetReply(5), targetReply(6),
		}, wait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				standInRound(t, newRoundConn(tc.replies...))
				start := time.Now()
				hops, err := doProbeRound(netip.MustParseAddr(roundTarget), 8, 3, wait)
				require.NoError(t, err)
				assert.Len(t, hops, 2)
				assert.Equal(t, tc.took, time.Since(start))
			})
		})
	}
}

// TestProbeRoundRefusesWhatItDoesNotRead dispatches a line with each word a
// probe round cannot honor and proves no socket was opened.
//
// VALIDATES: monitor traceroute refuses probes and do-not-fragment, and a value
// out of range and a missing target are refused.
// PREVENTS: a round that ignores a word the operator typed.
func TestProbeRoundRefusesWhatItDoesNotRead(t *testing.T) {
	d := tracerouteDispatcher(t)
	for _, line := range []string{
		"show probe-round",
		"show probe-round 192.0.2.1 probes",
		"show probe-round 192.0.2.1 probes 0",
		"show probe-round 192.0.2.1 probes 11",
		"show probe-round 192.0.2.1 do-not-fragment honor-cache",
		"show probe-round 192.0.2.1 timeout 31s",
		"show probe-round 192.0.2.1 timeout 500ms",
		"show probe-round 192.0.2.1 max-hops 65",
		"monitor traceroute 192.0.2.1 probes 3",
		"monitor traceroute 192.0.2.1 do-not-fragment honor-cache",
		"monitor traceroute 192.0.2.1 timeout 31s",
	} {
		t.Run(line, func(t *testing.T) {
			opened := standInRound(t, newRoundConn(targetReply(1)))
			resp, err := d.Dispatch(&plugindispatch.CommandContext{}, line)
			if err == nil {
				require.NotNil(t, resp)
				assert.Equal(t, plugin.StatusError, resp.Status, "the line was answered: %v", resp.Data)
			}
			assert.Zero(t, *opened, "a refused line opened a socket")
		})
	}
}

// TestStreamedMonitorWaitsForTheTypedTimeout runs the streaming route with
// the leaves the model validated and stops it once its first round has set a
// deadline.
//
// VALIDATES: the timeout of a streamed monitor traceroute is the wait of each
// round.
// PREVENTS: the streaming route keeping a fixed one-second wait.
func TestStreamedMonitorWaitsForTheTypedTimeout(t *testing.T) {
	validated, err := command.ValidateModelArgs("monitor traceroute", []string{roundTarget, "timeout", "5s"}, nil)
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	conn := newRoundConn()
	conn.onDeadline = cancel
	standInRound(t, conn)

	before := time.Now()
	require.NoError(t, streamMonitorTraceroute(ctx, nil, io.Discard, "", validated))
	after := time.Now()

	got := conn.firstDeadline()
	assert.False(t, got.Before(before.Add(5*time.Second)), "the round waits %v, want 5s", got.Sub(before))
	assert.False(t, got.After(after.Add(5*time.Second)), "the round waits %v, want 5s", got.Sub(after))
}

// TestRoundEndsOnceSettled measures rounds with a 30s wait on a virtual clock:
// one whose target answered at the first hop, and one nothing answered.
//
// VALIDATES: a settled round ends early, a streamed one after one second; an
// unanswered round lasts its whole wait.
// PREVENTS: a long timeout making every round that long, and a live view
// probing a close target with no pause.
func TestRoundEndsOnceSettled(t *testing.T) {
	const wait = 30 * time.Second
	target := netip.MustParseAddr(roundTarget)
	for _, tc := range []struct {
		name            string
		replies         [][]byte
		hops            int
		batch, streamed time.Duration
	}{
		{"target answers", [][]byte{targetReply(1)}, 1, 0, time.Second},
		{"nothing answers", nil, 3, wait, wait},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				standInRound(t, newRoundConn(tc.replies...))
				start := time.Now()
				hops, err := doProbeRound(target, 3, 1, wait)
				require.NoError(t, err)
				assert.Len(t, hops, tc.hops)
				assert.Equal(t, tc.batch, time.Since(start), "one-shot round")
			})
			synctest.Test(t, func(t *testing.T) {
				standInRound(t, newRoundConn(tc.replies...))
				start := time.Now()
				out := make(chan map[string]any, 3)
				go streamProbeRound(t.Context(), target, 3, wait, out)
				got := 0
				for range out {
					got++
				}
				assert.Equal(t, tc.hops, got)
				assert.Equal(t, tc.streamed, time.Since(start), "streamed round")
			})
		})
	}
}

// TestCanceledRoundEndsAtOnce cancels a round that is blocked reading with a
// 30s deadline, on a virtual clock.
//
// VALIDATES: canceling a streamed round releases its socket at once.
// PREVENTS: a view the operator closed holding a raw socket for its timeout.
func TestCanceledRoundEndsAtOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		standInRound(t, newRoundConn())
		ctx, cancel := context.WithCancel(t.Context())
		start := time.Now()
		out := make(chan map[string]any, 3)
		go streamProbeRound(ctx, netip.MustParseAddr(roundTarget), 3, 30*time.Second, out)
		synctest.Wait()
		cancel()
		for range out {
			t.Error("a canceled round reported a hop")
		}
		assert.Zero(t, time.Since(start), "the canceled round kept waiting")
	})
}

// TestTracerouteDestKeywordIsNotTheTarget reads show traceroute's target in
// both spellings.
//
// VALIDATES: `show traceroute destination <address>` traces the address.
// PREVENTS: the keyword being resolved as a host name.
func TestTracerouteDestKeywordIsNotTheTarget(t *testing.T) {
	for _, words := range [][]string{{roundTarget}, {probe.Destination, roundTarget}} {
		req, err := parseTraceWords(t, words)
		var tb textbuf.Buffer
		line := tb.Join(words, " ").String()
		require.NoError(t, err, line)
		assert.Equal(t, roundTarget, req.target.String(), line)
	}
	require.Contains(t, modelRefusal(t, showTraceroutePath, probe.Destination), "requires a value")
	_, err := parseTraceWords(t, nil)
	require.ErrorIs(t, err, errTracerouteMissingTarget)
}
