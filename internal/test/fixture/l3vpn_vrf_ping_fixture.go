// Design: docs/architecture/diagnostics/active-probes.md -- VRF-bound ICMP echo fixture using probe.OpenICMP
// Related: register_l3vpn_pe.go -- fixture registration for interop/vrf-ping

package fixture

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/core/probe"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	l3vpnVRFPingDriverName = "interop/vrf-ping"
	l3vpnVRFPingUsage      = "usage: interop/vrf-ping <vrf> <src> <dst> <count> <timeout>"
	l3vpnVRFPingMaxCount   = 65535
)

type l3vpnVRFPingParams struct {
	vrf     string
	src     netip.Addr
	dst     netip.Addr
	count   int
	timeout time.Duration
}

func parseL3VPNVRFPingArgs(args []string) (l3vpnVRFPingParams, error) {
	if len(args) != 5 {
		return l3vpnVRFPingParams{}, errors.New(l3vpnVRFPingUsage)
	}
	vrf := args[0]
	if vrf == "" {
		return l3vpnVRFPingParams{}, errors.New("vrf must not be empty")
	}
	src, err := netip.ParseAddr(args[1])
	if err != nil {
		return l3vpnVRFPingParams{}, fmt.Errorf("parse source %q: %w", args[1], err)
	}
	src = src.Unmap()
	dst, err := netip.ParseAddr(args[2])
	if err != nil {
		return l3vpnVRFPingParams{}, fmt.Errorf("parse destination %q: %w", args[2], err)
	}
	dst = dst.Unmap()
	if src.Is4() != dst.Is4() {
		return l3vpnVRFPingParams{}, fmt.Errorf("source %s and destination %s must share an IP family", src, dst)
	}
	count, err := strconv.Atoi(args[3])
	if err != nil {
		return l3vpnVRFPingParams{}, fmt.Errorf("parse count %q: %w", args[3], err)
	}
	if count < 1 {
		return l3vpnVRFPingParams{}, fmt.Errorf("count %d must be between 1 and %d", count, l3vpnVRFPingMaxCount)
	}
	if count > l3vpnVRFPingMaxCount {
		return l3vpnVRFPingParams{}, fmt.Errorf("count %d must be between 1 and %d", count, l3vpnVRFPingMaxCount)
	}
	timeout, err := time.ParseDuration(args[4])
	if err != nil {
		return l3vpnVRFPingParams{}, fmt.Errorf("parse timeout %q: %w", args[4], err)
	}
	if timeout <= 0 {
		return l3vpnVRFPingParams{}, fmt.Errorf("timeout %s must be positive", timeout)
	}
	return l3vpnVRFPingParams{
		vrf:     vrf,
		src:     src,
		dst:     dst,
		count:   count,
		timeout: timeout,
	}, nil
}

// l3vpnVRFPingDriver sends ICMP echo requests bound to a VRF device and source
// IP via probe.OpenICMP (SO_BINDTODEVICE) without requiring cgroup2 VRF setup.
func l3vpnVRFPingDriver(ctx context.Context, args []string) error {
	params, err := parseL3VPNVRFPingArgs(args)
	if err != nil {
		return err
	}
	sock, err := probe.OpenICMP(ctx, probe.FamilyOf(params.dst), params.src, probe.DFOff, params.vrf)
	if err != nil {
		return fmt.Errorf("open ICMP socket in vrf %s (%s -> %s): %w", params.vrf, params.src, params.dst, err)
	}
	defer func() { _ = sock.Close() }()

	reqType, replyType := probe.EchoTypes(params.dst)
	id := sock.Identifier()
	target := probe.SocketAddress(params.dst)

	var buf [2048]byte
	var lastErr error
	for attempt := 1; attempt <= params.count; attempt++ {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		seq := uint16(attempt) //nolint:gosec // bounded by l3vpnVRFPingMaxCount (65535)
		pkt := probe.BuildICMPEcho(reqType, id, seq, []byte("ze-l3vpn-vrf-ping"))
		deadline := time.Now().Add(params.timeout)
		if derr := sock.SetDeadline(deadline); derr != nil {
			return fmt.Errorf("set ICMP deadline in vrf %s: %w", params.vrf, derr)
		}
		if _, werr := sock.WriteTo(pkt, target); werr != nil {
			lastErr = werr
			continue
		}
		matched, rerr := awaitL3VPNVRFPingReply(sock, buf[:], deadline, params.dst, replyType, id, seq)
		if matched {
			var line textbuf.Buffer
			line.Str("OK: vrf ").Str(params.vrf).Byte(' ').Addr(params.src).Str(" -> ").Addr(params.dst).
				Str(" reply seq=").Uint16(seq).Byte('\n')
			_, _ = os.Stdout.WriteString(line.String())
			return nil
		}
		if rerr != nil {
			lastErr = rerr
		}
	}
	if lastErr != nil {
		return fmt.Errorf("vrf %s ping %s -> %s failed after %d attempt(s): %w", params.vrf, params.src, params.dst, params.count, lastErr)
	}
	return fmt.Errorf("vrf %s ping %s -> %s received no matching echo reply after %d attempt(s)", params.vrf, params.src, params.dst, params.count)
}

func awaitL3VPNVRFPingReply(sock *probe.Socket, buf []byte, deadline time.Time, dst netip.Addr, replyType byte, id, seq uint16) (bool, error) {
	for !time.Now().After(deadline) {
		n, from, rerr := sock.ReadFrom(buf)
		if rerr != nil {
			return false, rerr
		}
		ipAddr, ok := from.(*net.IPAddr)
		if !ok {
			continue
		}
		fromAddr, ok := netip.AddrFromSlice(ipAddr.IP)
		if !ok {
			continue
		}
		if fromAddr.Unmap() != dst {
			continue
		}
		gotID, gotSeq, ok := probe.ParseEchoReply(buf[:n], replyType)
		if !ok {
			continue
		}
		if gotID != id {
			continue
		}
		if gotSeq != seq {
			continue
		}
		return true, nil
	}
	return false, nil
}
