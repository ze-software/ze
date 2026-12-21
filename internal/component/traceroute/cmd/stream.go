// Design: docs/architecture/api/commands.md -- streaming traceroute session
// Overview: register.go -- RPC + local-handler registration for this module
//
// stream.go provides the continuous traceroute session used by `monitor traceroute`.
// The CLI/hub streaming factories call NewTracerouteSession; ICMP echo packets and
// target resolution come from internal/core/probe.

package cmd

import (
	"context"
	"encoding/binary"
	"net"
	"net/netip"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/probe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var _ = env.MustRegister(env.EnvEntry{
	Key:         "ze.trace.probe",
	Type:        "bool",
	Default:     "false",
	Description: "Trace ICMP probe send/receive in streamProbeRound (stderr diagnostic)",
})

func probeTraceEnabled() bool {
	return env.GetBool("ze.trace.probe", false)
}

func identifierHex(echoID uint16) []byte {
	return []byte{byte(echoID >> 8), byte(echoID)}
}

// tracerouteRoundMin is the shortest streaming round. A live view starts the
// next round as soon as one ends, so a round that settled early still lasts
// this long, or a close target would be probed as fast as it answers.
const tracerouteRoundMin = time.Second

// NewTracerouteSession starts a streaming probe round for the given target. A
// hop that has not answered after wait is reported unanswered.
// Returns a channel of hop results, a cancel function, and an error.
func NewTracerouteSession(ctx context.Context, target string, maxHops int, wait time.Duration) (<-chan map[string]any, context.CancelFunc, error) {
	addr, err := probe.ResolveTarget(target, probe.FamilyAny)
	if err != nil {
		return nil, nil, err
	}

	ch := make(chan map[string]any, maxHops)
	roundCtx, cancel := context.WithCancel(ctx)

	go streamProbeRound(roundCtx, addr, maxHops, wait, ch)

	return ch, cancel, nil
}

// streamProbeRound sends one probe at each TTL, all at the same time, and
// writes the hop results to out when the round ends: once it is settled
// (probeRoundSettled) and tracerouteRoundMin has passed, or after deadline.
// Unanswered hops are sent with addr="*" and rtt-ms=nil. Canceling ctx ends
// the round at once. The channel is closed when the round ends.
// Each message is a map with keys: "ttl" (int), "addr" (string), "rtt-ms" (float64 or nil).
//
// Set ze.trace.probe=true to emit per-packet diagnostics to stderr.
func streamProbeRound(ctx context.Context, dest netip.Addr, maxHops int, deadline time.Duration, out chan<- map[string]any) {
	defer close(out)

	trace := probeTraceEnabled()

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
	rawConn, err := openRawProbeConn(ctx, probe.FamilyOf(dest), netip.Addr{}, probe.DFOff)
	if err != nil {
		return
	}

	conn := newTTLConn(rawConn, isV6)
	defer func() { _ = conn.Close() }()

	// The identifier is the socket's own, so concurrent rounds on one host
	// answer to different identifiers.
	echoID := conn.Identifier()
	identifierBytes := identifierHex(echoID)
	dst := &net.IPAddr{IP: dest.AsSlice()}
	sendTimes := make([]time.Time, maxHops)

	if trace {
		var tb textbuf.Buffer
		tb.Str("[probe] round start dest=").Str(dest.String())
		tb.Str(" echoID=0x").Hex(identifierBytes)
		tb.Str(" maxHops=").Int(int64(maxHops)).Byte('\n')
		tb.StdErr() //nolint:errcheck // trace
	}

	for ttl := 1; ttl <= maxHops; ttl++ {
		if setErr := conn.setTTL(ttl); setErr != nil {
			if trace {
				var tb textbuf.Buffer
				tb.Str("[probe] setTTL(").Int(int64(ttl)).Str(") failed: ").Err(setErr).Byte('\n')
				tb.StdErr() //nolint:errcheck // trace
			}
			continue
		}
		seq := uint16(ttl - 1)
		pkt := probe.BuildICMPEcho(icmpEcho, echoID, seq, []byte("ze-probe"))
		sendTimes[ttl-1] = time.Now()
		if _, writeErr := conn.WriteTo(pkt, dst); writeErr != nil {
			if trace {
				var tb textbuf.Buffer
				tb.Str("[probe] send ttl=").Int(int64(ttl)).Str(" failed: ").Err(writeErr).Byte('\n')
				tb.StdErr() //nolint:errcheck // trace
			}
			continue
		}
		if trace {
			var tb textbuf.Buffer
			tb.Str("[probe] send ttl=").Int(int64(ttl))
			tb.Str(" seq=").Int(int64(seq))
			tb.Str(" echoID=0x").Hex(identifierBytes).Byte('\n')
			tb.StdErr() //nolint:errcheck // trace
		}
	}

	results := make([]probeResult, maxHops)
	reachedTTL := 0
	collecting := time.Now()
	// Without a deadline a read could block for good, so a socket that refuses
	// one is never read and every hop is reported unanswered.
	bounded := conn.SetDeadline(collecting.Add(deadline)) == nil
	// A canceled round wakes the read below rather than hold its socket until
	// the deadline.
	stopWake := context.AfterFunc(ctx, func() { _ = conn.SetDeadline(time.Now()) })
	defer stopWake()
	rb := make([]byte, 1500)
	total := 0

	// The deadline bounds this loop: a read past it fails and ends the round.
	for bounded && !probeRoundSettled(results, defaultHopProbes) {
		if ctx.Err() != nil {
			return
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
				if trace {
					var tb textbuf.Buffer
					tb.Str("[probe] recv type=").Int(int64(msgType))
					tb.Str(" from=").Str(addr)
					tb.Str(" n=").Int(int64(n))
					tb.Str(" bad-offset hex=").Hex(rb[:min(n, 64)]).Byte('\n')
					tb.StdErr() //nolint:errcheck // trace
				}
				continue
			}
			embID := binary.BigEndian.Uint16(rb[off+4 : off+6])
			embSeq := binary.BigEndian.Uint16(rb[off+6 : off+8])
			if embID != echoID {
				if trace {
					var tb textbuf.Buffer
					tb.Str("[probe] recv type=").Int(int64(msgType))
					tb.Str(" from=").Str(addr)
					tb.Str(" embID=0x").Hex(identifierHex(embID))
					tb.Str(" want=0x").Hex(identifierBytes)
					tb.Str(" FILTERED\n")
					tb.StdErr() //nolint:errcheck // trace
				}
				continue
			}
			ttl := int(embSeq) + 1
			if ttl < 1 || ttl > maxHops || results[ttl-1].hasRTT {
				if trace {
					var tb textbuf.Buffer
					tb.Str("[probe] recv type=").Int(int64(msgType))
					tb.Str(" from=").Str(addr)
					tb.Str(" embSeq=").Int(int64(embSeq))
					tb.Str(" ttl=").Int(int64(ttl))
					if ttl >= 1 && ttl <= maxHops && results[ttl-1].hasRTT {
						tb.Str(" DUPLICATE")
					} else {
						tb.Str(" OUT-OF-RANGE")
					}
					tb.Byte('\n')
					tb.StdErr() //nolint:errcheck // trace
				}
				continue
			}
			r := &results[ttl-1]
			r.addr = addr
			r.rttMS = float64(time.Since(sendTimes[ttl-1]).Microseconds()) / 1000.0
			r.hasRTT = true
			total++
			if msgType == icmpDestUnreach && rb[1] == portUnreach {
				r.reached = true
				if reachedTTL == 0 || ttl < reachedTTL {
					reachedTTL = ttl
				}
			}

			if trace {
				var tb textbuf.Buffer
				tb.Str("[probe] recv type=").Int(int64(msgType))
				tb.Str(" from=").Str(addr)
				tb.Str(" ttl=").Int(int64(ttl))
				tb.Str(" rtt=").Str(strconv.FormatFloat(r.rttMS, 'f', 3, 64)).Str("ms")
				if r.reached {
					tb.Str(" REACHED")
				}
				tb.Byte('\n')
				tb.StdErr() //nolint:errcheck // trace
			}

		case icmpEchoReply:
			replyID := binary.BigEndian.Uint16(rb[4:6])
			replySeq := binary.BigEndian.Uint16(rb[6:8])
			if replyID != echoID {
				if trace {
					var tb textbuf.Buffer
					tb.Str("[probe] recv echo-reply from=").Str(addr)
					tb.Str(" replyID=0x").Hex(identifierHex(replyID))
					tb.Str(" want=0x").Hex(identifierBytes)
					tb.Str(" FILTERED\n")
					tb.StdErr() //nolint:errcheck // trace
				}
				continue
			}
			ttl := int(replySeq) + 1
			if ttl < 1 || ttl > maxHops || results[ttl-1].hasRTT {
				if trace {
					var tb textbuf.Buffer
					tb.Str("[probe] recv echo-reply from=").Str(addr)
					tb.Str(" seq=").Int(int64(replySeq))
					tb.Str(" ttl=").Int(int64(ttl))
					if ttl >= 1 && ttl <= maxHops && results[ttl-1].hasRTT {
						tb.Str(" DUPLICATE")
					} else {
						tb.Str(" OUT-OF-RANGE")
					}
					tb.Byte('\n')
					tb.StdErr() //nolint:errcheck // trace
				}
				continue
			}
			r := &results[ttl-1]
			r.addr = addr
			r.rttMS = float64(time.Since(sendTimes[ttl-1]).Microseconds()) / 1000.0
			r.hasRTT = true
			r.reached = true
			total++
			if reachedTTL == 0 || ttl < reachedTTL {
				reachedTTL = ttl
			}

			if trace {
				var tb textbuf.Buffer
				tb.Str("[probe] recv echo-reply from=").Str(addr)
				tb.Str(" ttl=").Int(int64(ttl))
				tb.Str(" rtt=").Str(strconv.FormatFloat(r.rttMS, 'f', 3, 64)).Str("ms REACHED\n")
				tb.StdErr() //nolint:errcheck // trace
			}

		default:
			if trace {
				var tb textbuf.Buffer
				tb.Str("[probe] recv unknown type=").Int(int64(msgType))
				tb.Str(" from=").Str(addr)
				tb.Str(" n=").Int(int64(n))
				tb.Str(" hex=").Hex(rb[:min(n, 32)]).Byte('\n')
				tb.StdErr() //nolint:errcheck // trace
			}
		}
	}

	if pause := time.Until(collecting.Add(min(deadline, tracerouteRoundMin))); pause > 0 {
		rest := time.NewTimer(pause)
		defer rest.Stop()
		select {
		case <-rest.C:
		case <-ctx.Done():
			return
		}
	}

	limit := maxHops
	if reachedTTL > 0 {
		limit = reachedTTL
	}

	if trace {
		var tb textbuf.Buffer
		tb.Str("[probe] round done: ").Int(int64(total)).Str("/").Int(int64(maxHops)).Str(" answered")
		tb.Str(" limit=").Int(int64(limit)).Byte('\n')
		tb.StdErr() //nolint:errcheck // trace
	}

	for i := range limit {
		r := &results[i]
		hop := map[string]any{fieldTTL: i + 1}
		if r.hasRTT {
			hop[fieldAddr] = r.addr
			hop[fieldRTT] = r.rttMS
		} else {
			hop[fieldAddr] = "*"
			hop[fieldRTT] = nil
		}
		select {
		case out <- hop:
		case <-ctx.Done():
			return
		}
	}
}
