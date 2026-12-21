// Design: docs/architecture/diagnostics/active-probes.md -- batch probe round (show probe-round RPC)
// Related: traceroute.go -- shared ICMP helpers (ttlSetter, embeddedICMPOffset, addrFromNetAddr)

package cmd

import (
	"context"
	"encoding/binary"
	"fmt"
	"net"
	"net/netip"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/probe"
)

// The round `show probe-round` runs when the command names no max-hops, no
// timeout and no probes, as does a one-shot `monitor traceroute`. Its probes
// default is one, not the three of `show traceroute`: a round with no probes
// typed sends one packet to each hop and waits for one answer from it.
const (
	defaultProbeMaxHops = 16
	defaultProbeWait    = time.Second
	defaultHopProbes    = 1
)

// probeRoundArgs is what one probe round runs with.
type probeRoundArgs struct {
	target  netip.Addr
	maxHops int
	wait    time.Duration
}

// roundArgsOf reads `<target> [max-hops <n>] [timeout <dur>]`, the arguments of
// `show probe-round` and `monitor traceroute`, from the leaves the model
// validated (ze-traceroute-cmd.yang). targetLeaf is the leaf that holds the
// target, and maxHops is what the round probes when max-hops is absent. Each
// value goes through the reader `show traceroute` uses for the same keyword.
func roundArgsOf(validated command.ValidatedArgs, targetLeaf string, maxHops int) (probeRoundArgs, error) {
	req := probeRoundArgs{maxHops: maxHops, wait: defaultProbeWait}
	target, found := validated.Value(targetLeaf)
	if !found {
		return req, errTracerouteMissingTarget
	}
	var err error
	if value, typed := validated.Keyed(leafMaxHops); typed {
		if req.maxHops, err = tracerouteMaxHopsOf(value); err != nil {
			return req, err
		}
	}
	if value, typed := validated.Keyed(argTimeout); typed {
		if req.wait, err = tracerouteTimeoutOf(value); err != nil {
			return req, err
		}
	}
	// The target is read last because it can ask a DNS server, and a line
	// whose other values are refused asks nothing.
	if req.target, err = tracerouteTargetOf(target); err != nil {
		return req, err
	}
	return req, nil
}

// handleProbeRound runs a single parallel traceroute probe round: the RPC
// handler of `show probe-round` (ze-traceroute:show-probe-round). Its probes
// value is read here, before the target, and not by roundArgsOf, because
// `monitor traceroute` takes no probes.
func handleProbeRound(_ *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	probes := defaultHopProbes
	if value, typed := validated.Keyed(leafProbes); typed {
		var err error
		if probes, err = tracerouteProbesOf(value); err != nil {
			return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
		}
	}
	req, err := roundArgsOf(validated, leafDest, defaultProbeMaxHops)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, nil //nolint:nilerr // operational error in Response
	}
	return probeRoundAnswer(req, probes), nil
}

// probeRoundAnswer runs one parallel round for req, with probes probes at each
// hop, and answers its hops, or the probe error.
func probeRoundAnswer(req probeRoundArgs, probes int) *plugin.Response {
	hops, err := doProbeRound(req.target, req.maxHops, probes, req.wait)
	if err != nil {
		return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}
	}
	return &plugin.Response{Status: plugin.StatusDone, Data: plugin.Map{
		fieldHops: hops,
	}}
}

// probeResult is what one probe learned. A round keeps its results in the
// order of the probes' sequence numbers: all the probes of the first hop, then
// all those of the second.
type probeResult struct {
	addr    string
	rttMS   float64
	hasRTT  bool
	reached bool
}

// probeRoundSettled reports whether no later answer can change what the round
// reports: all the probes of every hop up to the first that reached the
// destination have answered, or all the probes of every hop have. probes is
// the number of results each hop has in results.
func probeRoundSettled(results []probeResult, probes int) bool {
	for hop := range slices.Chunk(results, probes) {
		reached := false
		for i := range hop {
			if !hop[i].hasRTT {
				return false
			}
			reached = reached || hop[i].reached
		}
		if reached {
			return true
		}
	}
	return true
}

// roundHopOf folds the probes sent at one time-to-live into the hop that
// `show traceroute` answers for them: the address the first answered probe
// saw, and the round-trip time of the last answered one. It also reports
// whether a probe reached the destination. A hop with no answer reads "*" and
// a nil time.
func roundHopOf(ttl int, results []probeResult) (map[string]any, bool) {
	hop := map[string]any{fieldTTL: ttl, fieldAddr: "*", fieldRTT: nil}
	answered, reached := false, false
	for i := range results {
		if !results[i].hasRTT {
			continue
		}
		if !answered {
			hop[fieldAddr] = results[i].addr
		}
		answered = true
		hop[fieldRTT] = results[i].rttMS
		reached = reached || results[i].reached
	}
	return hop, reached
}

// doProbeRound sends probes probes at each time-to-live up to maxHops, all at
// the same time, and collects the answers until the round is settled or
// deadline has passed.
func doProbeRound(dest netip.Addr, maxHops, probes int, deadline time.Duration) ([]map[string]any, error) {
	icmpEcho, icmpEchoReply := probe.EchoTypes(dest)
	icmpTimeExceeded := byte(11)
	icmpDestUnreach := byte(3)
	portUnreach := byte(icmpv4PortUnreach)
	isV6 := dest.Is6()
	if isV6 {
		icmpTimeExceeded = 3
		icmpDestUnreach = 1
		portUnreach = icmpv6PortUnreach
	}

	// This surface carries no DF keyword yet, so the mode is named here as off
	// rather than left to the zero value the probe layer refuses.
	rawConn, err := openRawProbeConn(context.Background(), probe.FamilyOf(dest), netip.Addr{}, probe.DFOff)
	if err != nil {
		return nil, fmt.Errorf("probe: %w", err)
	}

	conn := newTTLConn(rawConn, isV6)
	defer func() { _ = conn.Close() }()

	echoID := conn.Identifier()
	dst := &net.IPAddr{IP: dest.AsSlice()}
	// One result for each probe sent: at most maxTracerouteMaxHops hops of
	// maxTracerouteProbes probes, so an index always fits a sequence number.
	results := make([]probeResult, maxHops*probes)
	sendTimes := make([]time.Time, len(results))

	for ttl := 1; ttl <= maxHops; ttl++ {
		if setErr := conn.setTTL(ttl); setErr != nil {
			return nil, fmt.Errorf("probe: set TTL %d: %w", ttl, setErr)
		}
		for p := range probes {
			sent := (ttl-1)*probes + p
			pkt := probe.BuildICMPEcho(icmpEcho, echoID, uint16(sent), []byte("ze-probe"))
			sendTimes[sent] = time.Now()
			if _, writeErr := conn.WriteTo(pkt, dst); writeErr != nil {
				return nil, fmt.Errorf("probe: write TTL %d: %w", ttl, writeErr)
			}
		}
	}

	end := time.Now().Add(deadline)
	rb := make([]byte, 1500)

	for !probeRoundSettled(results, probes) {
		remaining := time.Until(end)
		if remaining <= 0 {
			break
		}
		if setErr := conn.SetDeadline(time.Now().Add(remaining)); setErr != nil {
			break
		}

		n, from, readErr := conn.ReadFrom(rb)
		if readErr != nil {
			break
		}
		if n < 8 {
			continue
		}

		addr := addrFromNetAddr(from)
		msgType := rb[0]

		switch msgType {
		case icmpTimeExceeded, icmpDestUnreach:
			off := embeddedICMPOffset(rb, n, isV6)
			if off < 0 {
				continue
			}
			embID := binary.BigEndian.Uint16(rb[off+4 : off+6])
			sent := int(binary.BigEndian.Uint16(rb[off+6 : off+8]))
			if embID != echoID {
				continue
			}
			if sent >= len(results) {
				continue
			}
			r := &results[sent]
			if r.hasRTT {
				continue
			}
			r.addr = addr
			r.rttMS = float64(time.Since(sendTimes[sent]).Microseconds()) / 1000.0
			r.hasRTT = true
			if msgType == icmpDestUnreach && rb[1] == portUnreach {
				r.reached = true
			}

		case icmpEchoReply:
			replyID := binary.BigEndian.Uint16(rb[4:6])
			sent := int(binary.BigEndian.Uint16(rb[6:8]))
			if replyID != echoID {
				continue
			}
			if sent >= len(results) {
				continue
			}
			r := &results[sent]
			if r.hasRTT {
				continue
			}
			r.addr = addr
			r.rttMS = float64(time.Since(sendTimes[sent]).Microseconds()) / 1000.0
			r.hasRTT = true
			r.reached = true
		}
	}

	// The lowest hop that reached the destination is the last one reported.
	hops := make([]map[string]any, 0, maxHops)
	for hopResults := range slices.Chunk(results, probes) {
		hop, reached := roundHopOf(len(hops)+1, hopResults)
		hops = append(hops, hop)
		if reached {
			break
		}
	}
	return hops, nil
}
