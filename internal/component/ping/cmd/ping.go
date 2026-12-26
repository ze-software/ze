// Design: docs/architecture/diagnostics/active-probes.md -- ICMP ping from the router
// Related: stream.go -- streaming ping session; ICMP helpers in internal/core/probe

package cmd

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"os"
	"sort"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/probe"
)

// Result keys every ping handler writes and reads.
const (
	// fieldStatus is the per-probe result key: "ok" when a reply came back,
	// "timeout" when none did.
	fieldStatus      = "status"
	fieldSent        = "sent"
	fieldReceived    = "received"
	fieldLossPercent = "loss-percent"
	fieldRTTMs       = "rtt-ms"
)

// CLI argument keywords shared across the ping handlers in this package.
const (
	argCount    = "count"
	argInterval = "interval"
	argSize     = "size"
	argTimeout  = "timeout"
)

var (
	errPingMissingDestinationAddress = errors.New("ping: missing destination address")
	// errPingNoProbesSent is returned when a count>0 batch put no probe on the
	// wire at all (e.g. the first WriteTo failed with ENETUNREACH/EPERM). The
	// serial engine surfaced the write error directly; runPingSession swallows it
	// (it only emits per-probe maps), so the batch reconstructs the failure from
	// the empty result rather than reporting a misleading sent=0/loss=0% success.
	errPingNoProbesSent = errors.New("ping: no probe could be sent (destination unreachable or permission denied)")
)

const (
	defaultPingCount   = 5
	maxPingCount       = 100
	defaultPingTimeout = 5 * time.Second
	maxPingTimeout     = 30 * time.Second
	// maxPingSize is the largest ICMP echo payload that still fits a 65535-byte
	// IP datagram after the 20-byte IPv4 and 8-byte ICMP headers.
	maxPingSize = 65507

	// defaultPingBatchInterval paces show ping's probe sends. show ping has no
	// operator-facing interval knob (unlike monitor ping); this internal cadence
	// exists so a large batch does not burst count packets onto the raw socket at
	// once -- count 100 size 65507 would queue ~6.5 MB instantly and risk a
	// WriteTo error. It is small enough that a healthy batch still returns
	// promptly: the pacing for the maximum count is maxPingCount * this, well
	// under a second. The bug this fixes lived in the coupling of send rate to
	// reply latency, not in the send rate itself, so a small fixed pace suffices.
	defaultPingBatchInterval = 10 * time.Millisecond

	// Monitor-only bounds. These match the interactive CLI's own monitor parser
	// (internal/component/cli/model_ping.go parsePingMonitorArgs) so `monitor
	// ping` accepts the same arguments whether or not a daemon is running.
	defaultPingMonitorInterval = time.Second
	minPingMonitorInterval     = 100 * time.Millisecond
	maxPingMonitorInterval     = 30 * time.Second
)

// monitorPingArgs is the parsed form of a `monitor ping` invocation.
// Count 0 streams until interrupted; Size 0 sends the default payload.
type monitorPingArgs struct {
	Dest     netip.Addr
	Interval time.Duration
	Timeout  time.Duration
	Count    int
	Size     int
}

// Leaf names of `monitor ping`, as ze-ping-cmd.yang declares them.
const (
	leafMonitorInterval = "interval"
	leafMonitorTimeout  = "timeout"
	leafMonitorCount    = "count"
	leafMonitorSize     = "size"
)

// monitorPingArgsOf reads `monitor ping <destination> [interval <dur>] [timeout <dur>]
// [count <n>] [size <bytes>]` from the leaves the model validated
// (ze-ping-cmd.yang). The model judges each value's spelling and the count and
// size ranges; this function adds what YANG cannot state: the duration bounds
// and the resolution of the destination.
//
// The bounds match the interactive CLI's own monitor parser
// (internal/component/cli/model_ping.go parsePingMonitorArgs) so the command
// behaves the same with and without a daemon. The interval is read here, not
// by parsePingArgs, which has no interval: `monitor ping <destination> interval
// 500ms` once fell through to a hardcoded 1s.
func monitorPingArgsOf(validated command.ValidatedArgs) (monitorPingArgs, error) {
	out := monitorPingArgs{
		Interval: defaultPingMonitorInterval,
		Timeout:  defaultPingTimeout,
	}
	target, found := validated.Value(probe.Destination)
	if !found {
		return out, errPingMissingDestinationAddress
	}
	if err := probe.ValidateTarget(target); err != nil {
		return out, fmt.Errorf("monitor ping: invalid destination %q: %w", target, err)
	}
	addr, err := probe.ResolveTarget(target, probe.FamilyAny)
	if err != nil {
		// A refusal that names its own fix (a zone that selects no interface) is
		// the whole answer, as every other ping command gives it.
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return out, refusal
		}
		return out, fmt.Errorf("monitor ping: invalid destination %q: %w", target, err)
	}
	out.Dest = addr
	if value, found := validated.Keyed(leafMonitorInterval); found {
		d, err := time.ParseDuration(value)
		if err != nil || d < minPingMonitorInterval || d > maxPingMonitorInterval {
			return out, fmt.Errorf("monitor ping: interval must be %s-%s", minPingMonitorInterval, maxPingMonitorInterval)
		}
		out.Interval = d
	}
	if value, found := validated.Keyed(leafMonitorTimeout); found {
		d, err := time.ParseDuration(value)
		if err != nil || d < time.Second || d > maxPingTimeout {
			return out, fmt.Errorf("monitor ping: timeout must be 1s-%s", maxPingTimeout)
		}
		out.Timeout = d
	}
	if value, found := validated.Keyed(leafMonitorCount); found {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > maxPingCount {
			return out, fmt.Errorf("monitor ping: count must be 1-%d", maxPingCount)
		}
		out.Count = n
	}
	if value, found := validated.Keyed(leafMonitorSize); found {
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > maxPingSize {
			return out, fmt.Errorf("monitor ping: size must be 1-%d", maxPingSize)
		}
		out.Size = n
	}
	return out, nil
}

// handleShowPing is the RPC handler for `show ping` (ze-ping:show-ping): a bounded
// batch of ICMP echo requests sent from the router, returning per-reply RTT
// and an aggregate summary. It is the daemon route of pingResults, the
// producer `ze show ping` runs with no daemon, so the two answer alike.
func handleShowPing(_ *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	results, err := pingResults(validated)
	if err != nil {
		return plugin.OperatorErrorResponse(err), nil
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: results}, nil
}

// showPingPath is the command both routes of pingResults answer.
const showPingPath = "show ping"

// pingResults is the one producer of `show ping`: the daemon RPC and the
// local no-daemon route (showPingLocal) share the same operator error.
func pingResults(validated command.ValidatedArgs) (plugin.Map, *opererr.Error) {
	dest, count, timeout, opts, err := parsePingArgs(validated)
	if err != nil {
		// A refusal that already names its own fix (a zone that selects no
		// interface) is the answer: the general fix below would replace it.
		if refusal, ok := errors.AsType[*opererr.Error](err); ok {
			return nil, refusal
		}
		return nil, opererr.Wrap(err, showPingPath+" could not read the request",
			"The command needs an IP address and valid probe options", showPingPath+" help")
	}
	results, err := doPing(dest, count, timeout, opts)
	if err != nil {
		return nil, opererr.Wrap(err, showPingPath+" could not complete the probes",
			"The host could not collect a result for the requested destination", showPingPath+" 127.0.0.1")
	}
	return plugin.Map(results), nil
}

// pingAnswer is pingResults as the local route's answer: the payload, or the
// same refusal the daemon returns.
func pingAnswer(validated command.ValidatedArgs) command.LocalAnswer {
	results, err := pingResults(validated)
	if err != nil {
		return command.LocalRefusal(1, err)
	}
	return command.LocalAnswer{Payload: results}
}

// renderPing draws the show ping answer as the local route always printed it.
func renderPing(path string, payload any) int {
	results, isMap := payload.(plugin.Map)
	if !isMap {
		return command.RenderLocalAnswer(path, payload)
	}
	printPingResults(os.Stdout, results)
	return 0
}

// boundedPingArg reads the whole number of the argument called name, from 1 to
// limit. Text that is no number gets the same refusal as one out of range.
func boundedPingArg(name, value string, limit int) (int, error) {
	refusal := fmt.Errorf("ping: %s must be 1-%d", name, limit)
	n, err := strconv.Atoi(value)
	if err != nil {
		return 0, refusal
	}
	if n < 1 {
		return 0, refusal
	}
	if n > limit {
		return 0, refusal
	}
	return n, nil
}

// parsePingArgs reads `show ping <destination> [count <n>] [size <bytes>]
// [timeout <dur>] [do-not-fragment honor-cache|bypass-cache]` from the leaves
// the model validated, as monitorPingArgsOf does. It never reads the typed
// words again: the binder has already decided which word is a keyword and which
// is a value, so a host named timeout is a destination and COUNT is count.
// The returned pingOpts carries the optional ICMP payload size, whose zero
// value means the engine picks its default, and the DF mode, which is DFOff
// when the keyword is absent.
func parsePingArgs(validated command.ValidatedArgs) (netip.Addr, int, time.Duration, pingOpts, error) {
	var dest netip.Addr
	opts := pingOpts{df: probe.DFOff}
	count := defaultPingCount
	timeout := defaultPingTimeout

	if value, typed := validated.Keyed(argCount); typed {
		n, err := boundedPingArg(argCount, value, maxPingCount)
		if err != nil {
			return dest, 0, 0, opts, err
		}
		count = n
	}
	if value, typed := validated.Keyed(argSize); typed {
		n, err := boundedPingArg(argSize, value, maxPingSize)
		if err != nil {
			return dest, 0, 0, opts, err
		}
		opts.size = n
	}
	if value, typed := validated.Keyed(argTimeout); typed {
		refusal := fmt.Errorf("ping: timeout must be 1s-%s", maxPingTimeout)
		d, err := time.ParseDuration(value)
		if err != nil {
			return dest, 0, 0, opts, refusal
		}
		if d < time.Second {
			return dest, 0, 0, opts, refusal
		}
		if d > maxPingTimeout {
			return dest, 0, 0, opts, refusal
		}
		timeout = d
	}
	if value, typed := validated.Keyed(probe.DFKeyword); typed {
		mode, err := probe.DFModeOfValue(value)
		if err != nil {
			return dest, 0, 0, opts, fmt.Errorf("ping: %w", err)
		}
		opts.df = mode
	}

	// The destination is read last because it can ask a DNS server, and a line
	// whose other values are refused asks nothing.
	target, found := validated.Value(probe.Destination)
	if !found {
		return dest, 0, 0, opts, errPingMissingDestinationAddress
	}
	if err := probe.ValidateTarget(target); err != nil {
		return dest, 0, 0, opts, fmt.Errorf("ping: invalid destination %q: %w", target, err)
	}
	dest, err := probe.ResolveTarget(target, probe.FamilyAny)
	if err != nil {
		return dest, 0, 0, opts, fmt.Errorf("ping: invalid destination %q: %w", target, err)
	}
	return dest, count, timeout, opts, nil
}

// pingOpts carries the optional arguments of one ping run. source is the
// local address the socket binds to, and the zero Addr leaves it to the
// kernel. size is the ICMP payload in bytes, and zero sends the default
// marker. df is the Don't Fragment mode: every constructor names it, because
// the zero mode is refused by the probe layer rather than read as off.
type pingOpts struct {
	source netip.Addr
	size   int
	df     probe.DFMode
}

// openProbeConn is the one socket construction every prober calls, in a
// variable so a test can stand a recorder in its place and reach the
// constructor through the real command path without CAP_NET_RAW.
var openProbeConn = func(ctx context.Context, family probe.Family, bind netip.Addr, df probe.DFMode) (pingConn, error) {
	sock, err := probe.OpenICMP(ctx, family, bind, df, defaultInstanceDevice)
	if err != nil {
		return nil, err
	}
	return sock, nil
}

// defaultInstanceDevice is the device of the default network instance, which
// has none. Every ping leaves from that instance: the commands take no other.
const defaultInstanceDevice = ""

// readPathMTU is the kernel's path MTU estimate for a destination, in a
// variable so a test can stand a fixed answer in its place: the real read
// connects a UDP socket to the destination, and its answer is the host's
// route.
var readPathMTU = func(ctx context.Context, dest netip.Addr) (uint32, error) {
	return probe.KernelPathMTU(ctx, dest, defaultInstanceDevice)
}

// fieldPathMTU is the summary key a DF run carries: the kernel's path MTU
// estimate for the destination once the probes have run, which is the value
// the run left in the cache. A router's answer under honor-cache lowers it,
// and bypass-cache probes the wire without consulting it. The key is absent
// when the kernel holds no estimate; a zero is never written.
const fieldPathMTU = "path-mtu"

// pingPayload returns the ICMP echo payload for a requested size. size <= 0
// yields the small default marker; otherwise the payload is exactly size bytes
// with the marker copied into the front, so a capture still identifies the
// sender. Shared by the batch engine (doPing) and the streaming session
// (streamPing) so `show ping ... size N` and `monitor ping ... size N` put the
// same bytes on the wire.
func pingPayload(size int) []byte {
	if size <= 0 {
		return []byte("ze-ping")
	}
	b := make([]byte, size)
	copy(b, "ze-ping")
	return b
}

func doPing(dest netip.Addr, count int, timeout time.Duration, opts pingOpts) (map[string]any, error) {
	return doPingCtx(context.Background(), dest, count, timeout, opts)
}

func doPingCtx(ctx context.Context, dest netip.Addr, count int, timeout time.Duration, opts pingOpts) (map[string]any, error) {
	icmpEcho, icmpEchoReply := probe.EchoTypes(dest)

	conn, err := openProbeConn(ctx, probe.FamilyOf(dest), opts.source, opts.df)
	if err != nil {
		return nil, fmt.Errorf("ping: %w", err)
	}

	// runPingBatch takes ownership of conn and closes it exactly once. It returns
	// an error when a count>0 batch put nothing on the wire (fail closed), which
	// doPingCtx propagates so the handler reports StatusError rather than a
	// misleading 0%-loss result.
	result, err := runPingBatch(ctx, conn, clock.RealClock{}, dest, defaultPingBatchInterval, timeout, count, opts.size, icmpEcho, icmpEchoReply)
	if err != nil {
		return nil, err
	}
	if opts.df == probe.DFOff {
		return result, nil
	}
	mtu, mtuErr := readPathMTU(ctx, dest)
	if mtuErr != nil {
		// The kernel holds no estimate (no route to the destination, or a
		// platform with no IP_MTU): the key stays absent rather than zero.
		// This package holds no logger, so the read failure itself is not
		// surfaced.
		return result, nil //nolint:nilerr // mtuErr is not the ping's verdict: the echo batch above succeeded, and an absent path-MTU key is the documented answer when the kernel holds no estimate
	}
	result[fieldPathMTU] = int(mtu)
	return result, nil
}

// runPingBatch runs a bounded ICMP echo batch over an already-open conn and an
// injected clock, returning the show-ping result map. It is the seam the unit
// tests exercise with a fake conn + fake clock (no CAP_NET_RAW, no wall-clock
// sleeps), the same reason the streaming session grew one.
//
// It reuses the streaming session's sender/receiver split (runPingSession):
// probe sends are paced by interval and each reply is matched to its probe by
// sequence number, so a lost probe no longer blocks the next send. The old
// serial loop sent probe seq+1 only after seq's own reply-or-deadline, so a
// black-holed target serialized to count*timeout -- a `show ping count 100
// timeout 30s` run against a black hole took ~50 minutes. The decoupled batch is
// bounded by ~(count*interval)+timeout instead. Sharing runPingSession (rather
// than a second seq-keyed receiver) is the R-4 mitigation in the spec: one
// matcher, no drift between the batch and streaming paths.
//
// conn is owned here: runPingSession closes it exactly once on teardown.
func runPingBatch(
	ctx context.Context,
	conn pingConn,
	clk clock.Clock,
	dest netip.Addr,
	interval, timeout time.Duration,
	count, size int,
	icmpEcho, icmpEchoReply byte,
) (map[string]any, error) {
	if count <= 0 {
		// A batch of no probes: nothing to send. Close the socket we were handed
		// and return the empty-but-well-formed result. Guarding here is
		// load-bearing: runPingSession treats count == 0 as "stream until the
		// context is canceled", so passing a non-positive count straight through
		// would turn a bounded batch into an unbounded hang (fail-closed).
		if closeErr := conn.Close(); closeErr != nil {
			// Nothing actionable on an empty batch; the close is still made so we
			// do not leak the socket we were handed.
			_ = closeErr
		}
		return emptyPingResult(dest), nil
	}

	// runPingSession streams one map per probe (seq/status[/rtt-ms] -- the exact
	// per-reply shape show ping returns) and closes out once the bounded run
	// ends. Buffer to count so it never blocks emitting while we aggregate.
	out := make(chan map[string]any, count)
	go runPingSession(ctx, conn, clk, dest, interval, timeout, count, size, icmpEcho, icmpEchoReply, out)

	replies := make([]map[string]any, 0, count)
	for r := range out {
		replies = append(replies, r)
	}

	// runPingSession emits in resolution order (a late or lost probe resolves
	// after later ones); sort by sequence so the batch output is deterministic
	// and keeps the old serial 0..N-1 order that printPingResults (offline.go)
	// and ping-show.ci render.
	sort.Slice(replies, func(i, j int) bool {
		si, _ := replies[i]["seq"].(int)
		sj, _ := replies[j]["seq"].(int)
		return si < sj
	})

	// Fail closed: a count>0 batch that collected no replies never put a probe on
	// the wire (every successful send resolves to exactly one reply-or-timeout
	// map). runPingSession swallows the WriteTo error, so an empty result means
	// either the first send failed (unreachable/permission) or the caller
	// canceled before any probe went out. Reporting that as sent=0/received=0/
	// loss-percent=0 would render a transport failure as a healthy 0%-loss answer
	// -- the fail-open pattern ai/rules/evidence.md forbids. Surface it
	// as an error instead, matching the serial engine's StatusError on write.
	if len(replies) == 0 {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, fmt.Errorf("ping: canceled before any probe was sent: %w", ctxErr)
		}
		return nil, errPingNoProbesSent
	}

	return summarizePingReplies(dest, replies), nil
}

// summarizePingReplies builds the show-ping result map from the per-probe
// replies collected from the session, preserving the exact shape the serial
// engine produced. sent counts every probe that reached the wire (each
// collected reply is one successful WriteTo, so a probe the kernel refused
// against its cache is not counted), received counts the ok replies, and
// min/avg/max are present only when at least one probe was answered. A run
// in which any probe was refused for its size also carries the two next-hop
// MTU keys: the smallest value reported, because RFC 1191 Section 3 lets an
// estimate only decrease on a report, or reported=false when every refusal
// came without one.
func summarizePingReplies(dest netip.Addr, replies []map[string]any) map[string]any {
	sent := len(replies)
	received := 0
	refused := 0
	var mtuMin int
	var minMs, maxMs, sumMs float64
	for _, r := range replies {
		status, _ := r[fieldStatus].(string)
		if status == statusTooBigCached {
			sent--
		}
		if status == statusTooBig || status == statusTooBigCached {
			refused++
			if mtu, ok := r[fieldNextHopMTU].(int); ok {
				if mtuMin == 0 || mtu < mtuMin {
					mtuMin = mtu
				}
			}
			continue
		}
		if status != "ok" {
			continue
		}
		rtt, _ := r[fieldRTTMs].(float64)
		if received == 0 || rtt < minMs {
			minMs = rtt
		}
		if rtt > maxMs {
			maxMs = rtt
		}
		sumMs += rtt
		received++
	}

	lossPercent := 0.0
	if sent > 0 {
		lossPercent = float64(sent-received) / float64(sent) * 100
	}

	result := map[string]any{
		probe.Destination: dest.String(),
		fieldSent:         sent,
		fieldReceived:     received,
		fieldLossPercent:  lossPercent,
		fieldReplies:      replies,
	}
	if received > 0 {
		result["min-rtt-ms"] = minMs
		result["avg-rtt-ms"] = sumMs / float64(received)
		result["max-rtt-ms"] = maxMs
	}
	if refused > 0 {
		result[fieldNextHopMTUReported] = mtuMin > 0
		if mtuMin > 0 {
			result[fieldNextHopMTU] = mtuMin
		}
	}
	return result
}

// emptyPingResult is the well-formed result map for a batch that sent nothing.
// replies is a non-nil []map[string]any so printPingResults' type assertion
// (offline.go) holds.
func emptyPingResult(dest netip.Addr) map[string]any {
	return map[string]any{
		probe.Destination: dest.String(),
		fieldSent:         0,
		fieldReceived:     0,
		fieldLossPercent:  0.0,
		fieldReplies:      make([]map[string]any, 0),
	}
}
