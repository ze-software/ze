// Design: docs/architecture/testing/interop.md -- RFC 4271 Section 5 Partial bit preservation across eBGP re-encoding.
// Related: register_rfc4271_partial_bit.go -- specialCheckers registry entry.
// Upstream: FRR 10.7.1 bgpd/bgp_route.c::route_vty_out_detail, per-prefix JSON.
// https://github.com/FRRouting/frr/blob/frr-10.7.1/bgpd/bgp_route.c
package bgp

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/netip"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	rfc4271PartialBitScenario = "bgp-rfc4271-partial-bit-frr"

	partialBitRoutePrefix     = "203.0.113.0/24"
	partialBitControlPrefix   = "198.51.100.0/24"
	partialBitRouteCommunity  = "65001:100"
	partialBitCtrlCommunity   = "65001:200"
	partialBitExpectedASPath  = "65001 65004"
	partialBitShowIPRouteJSON = "show ip route bgp json"
	partialBitBGPProtocol     = "bgp"
	partialBitBGPPrefixCmd    = "show bgp ipv4 unicast "
	partialBitJSONSuffix      = " json"
	partialBitAttrOrigin      = 1
	partialBitAttrASPath      = 2
	partialBitAttrNextHop     = 3
	partialBitAttrCommunity   = 8
	partialBitFlagsWellKnown  = 0x40
	partialBitFlagsComplete   = 0xC0
	partialBitFlagsPartial    = 0xE0
	partialBitHostInjector    = 9
	partialBitHostSpeaker2    = 11
	partialBitCaptureMaxBytes = 34 * 1024 * 1024
	partialBitCaptureMaxFrame = 256
)

// Proves RFC 4271 Section 5 Partial bit preservation across eBGP re-encoding:
// - Positive: a received known optional-transitive attribute (COMMUNITIES 65001:100) with Partial=1 (0xE0) survives eBGP attribute re-encoding through Ze with 0xE0 intact on the wire captured by speaker2, while FRR installs the route with community 65001:100.
// - Negative: a complete COMMUNITIES 65001:200 control route received with Partial=0 (0xC0) in the same session leaves Ze with 0xC0 rather than blindly setting Partial.
func checkRFC4271PartialBitFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, err error) error {
		return checkerFailure(ctx, check.Lab, rfc4271PartialBitScenario, assertion, err)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("partial-bit scenario has no selected IPv4 network"))
	}
	zeAddr := netip.MustParseAddr(networkHostAddress(check.Network, zeHostNumber))
	speaker2Addr := netip.MustParseAddr(networkHostAddress(check.Network, partialBitHostSpeaker2))

	session := operation{kind: opFRRSession, argument: speaker2Addr.String()}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(2, err)
	}
	for _, host := range []uint8{partialBitHostInjector, partialBitHostSpeaker2} {
		if err := waitZePeerState(ctx, check.Lab, networkHostAddress(check.Network, host), 60*time.Second); err != nil {
			return fail(3, err)
		}
	}

	type routeExpectation struct {
		prefix    netip.Prefix
		community string
	}
	expectations := []routeExpectation{
		{prefix: netip.MustParsePrefix(partialBitRoutePrefix), community: partialBitRouteCommunity},
		{prefix: netip.MustParsePrefix(partialBitControlPrefix), community: partialBitCtrlCommunity},
	}
	for _, want := range expectations {
		if err := waitFRRRouteCommunity(ctx, check.Lab, want.prefix, zeAddr, speaker2Addr, partialBitExpectedASPath, want.community, ""); err != nil {
			return fail(4, err)
		}
		if err := waitFRRInstalledVia(ctx, check.Lab, want.prefix.String(), zeAddr.String()); err != nil {
			return fail(5, err)
		}
	}

	var lastAnswer string
	var wireVerdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     30 * time.Second,
		Interval:    time.Second,
		Description: "Partial=1 (0xE0) and Partial=0 (0xC0) wire capture across eBGP re-encoding",
	}, func(probe context.Context) (bool, error) {
		answer, queryErr := check.Lab.Query(probe, peerSpeaker2, []string{cmdCat, extendedCaptureBase + "-ze.jsonl"}, nil)
		if queryErr != nil {
			return false, queryErr
		}
		lastAnswer = answer
		wireVerdict = requirePartialBitWire(answer, zeAddr)
		return wireVerdict == nil, nil
	}, func(done bool) bool { return done })
	if err != nil {
		return fail(6, interoplab.WithLastAnswer(errors.Join(err, wireVerdict), lastAnswer))
	}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(7, err)
	}
	return nil
}

func waitFRRRouteCommunity(
	ctx context.Context,
	lab interoplab.CheckerLab,
	prefix netip.Prefix,
	nextHop, peer netip.Addr,
	asPath, wantCommunity, forbidCommunity string,
) error {
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     60 * time.Second,
		Interval:    time.Second,
		Description: "FRR BGP route " + prefix.String() + " with community " + wantCommunity,
	}, func(probe context.Context) (string, error) {
		return lab.Query(probe, peerFRR, []string{cmdVtysh, "-c", partialBitBGPPrefixCmd + prefix.String() + partialBitJSONSuffix}, nil)
	}, func(output string) bool {
		verdict = requireFRRRouteCommunity(output, prefix, nextHop, peer, asPath, wantCommunity, forbidCommunity)
		return verdict == nil
	})
	if err != nil {
		return errors.Join(err, verdict)
	}
	return nil
}

func waitFRRInstalledVia(ctx context.Context, lab interoplab.CheckerLab, prefix, nextHop string) error {
	var verdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     60 * time.Second,
		Interval:    time.Second,
		Description: "FRR installs " + prefix + " via " + nextHop,
	}, func(probe context.Context) (string, error) {
		return lab.Query(probe, peerFRR, []string{cmdVtysh, "-c", partialBitShowIPRouteJSON}, nil)
	}, func(output string) bool {
		verdict = requireRouteInstalledVia(output, prefix, nextHop, partialBitBGPProtocol)
		return verdict == nil
	})
	if err != nil {
		return errors.Join(err, verdict)
	}
	return nil
}

// requireFRRRouteCommunity decodes FRR's per-prefix JSON and verifies validity,
// best-path selection, AS_PATH, advertising peer, accessible next hop, and
// community membership.
func requireFRRRouteCommunity(
	output string,
	prefix netip.Prefix,
	nextHop, peer netip.Addr,
	asPath, wantCommunity, forbidCommunity string,
) error {
	var document struct {
		Prefix string `json:"prefix"`
		Paths  []struct {
			Valid    bool `json:"valid"`
			BestPath struct {
				Overall bool `json:"overall"`
			} `json:"bestpath"`
			ASPath struct {
				String string `json:"string"`
			} `json:"aspath"`
			Community struct {
				String string   `json:"string"`
				List   []string `json:"list"`
			} `json:"community"`
			Peer struct {
				ID string `json:"peerId"`
			} `json:"peer"`
			NextHops []struct {
				IP         string `json:"ip"`
				Accessible bool   `json:"accessible"`
			} `json:"nexthops"`
		} `json:"paths"`
	}
	if err := json.Unmarshal([]byte(output), &document); err != nil {
		return fmt.Errorf("decode FRR route %s: %w", prefix, err)
	}
	gotPrefix, err := netip.ParsePrefix(document.Prefix)
	if err != nil {
		return fmt.Errorf("FRR prefix: %w", err)
	}
	if gotPrefix != prefix {
		return fmt.Errorf("FRR prefix %s, want %s", gotPrefix, prefix)
	}
	if len(document.Paths) != 1 {
		return fmt.Errorf("FRR route %s has %d paths, want 1", prefix, len(document.Paths))
	}
	path := document.Paths[0]
	if !path.Valid {
		return fmt.Errorf("FRR route %s is not valid", prefix)
	}
	if !path.BestPath.Overall {
		return fmt.Errorf("FRR route %s is not selected", prefix)
	}
	if strings.Join(strings.Fields(path.ASPath.String), " ") != asPath {
		return fmt.Errorf("FRR route %s AS_PATH %q, want %q", prefix, path.ASPath.String, asPath)
	}
	gotPeer, err := netip.ParseAddr(path.Peer.ID)
	if err != nil {
		return fmt.Errorf("FRR route %s peerId: %w", prefix, err)
	}
	if gotPeer != peer {
		return fmt.Errorf("FRR route %s peerId %s, want %s", prefix, gotPeer, peer)
	}
	if len(path.NextHops) != 1 {
		return fmt.Errorf("FRR route %s has %d next hops, want 1", prefix, len(path.NextHops))
	}
	if !path.NextHops[0].Accessible {
		return fmt.Errorf("FRR route %s next hop is inaccessible", prefix)
	}
	gotHop, err := netip.ParseAddr(path.NextHops[0].IP)
	if err != nil {
		return fmt.Errorf("FRR route %s next hop: %w", prefix, err)
	}
	if gotHop != nextHop {
		return fmt.Errorf("FRR route %s next hop %s, want %s", prefix, gotHop, nextHop)
	}
	if wantCommunity != "" {
		if !frrPathHasCommunity(path.Community.List, path.Community.String, wantCommunity) {
			return fmt.Errorf("FRR route %s missing community %s (got list=%v string=%q)", prefix, wantCommunity, path.Community.List, path.Community.String)
		}
	}
	if forbidCommunity != "" {
		if frrPathHasCommunity(path.Community.List, path.Community.String, forbidCommunity) {
			return fmt.Errorf("FRR route %s still carries forbidden community %s (got list=%v string=%q)", prefix, forbidCommunity, path.Community.List, path.Community.String)
		}
	}
	return nil
}

func frrPathHasCommunity(list []string, raw, target string) bool {
	if slices.Contains(list, target) {
		return true
	}
	return slices.Contains(strings.Fields(raw), target)
}

// requirePartialBitWire verifies Ze's exact transmitted wire frames captured by
// speaker2: eBGP re-encoding prepends AS 65001 and rewrites NEXT_HOP to zeAddr
// on both routes, preserves COMMUNITIES 65001:100 with Partial=1 (0xE0) on
// 203.0.113.0/24, and preserves COMMUNITIES 65001:200 with Partial=0 (0xC0) on
// the 198.51.100.0/24 control route.
func requirePartialBitWire(capture string, zeAddr netip.Addr) error {
	if len(capture) > partialBitCaptureMaxBytes {
		return errors.New("partial-bit capture exceeds bounded frame budget")
	}
	if !zeAddr.Is4() {
		return fmt.Errorf("expected IPv4 Ze address, got %s", zeAddr)
	}
	wantNextHop := zeAddr.AsSlice()
	// 4-octet AS_SEQUENCE [65001 (0xFDE9), 65004 (0xFDEC)].
	wantASPath := []byte{2, 2, 0, 0, 0xfd, 0xe9, 0, 0, 0xfd, 0xec}
	wantPartialComm := []byte{0xfd, 0xe9, 0x00, 0x64}  // 65001:100
	wantCompleteComm := []byte{0xfd, 0xe9, 0x00, 0xc8} // 65001:200

	decoder := json.NewDecoder(strings.NewReader(capture))
	counts := map[string]int{}
	opens, keepalives, frames := 0, 0, 0
	var buffer [65535]byte
	for {
		var row extendedRelayFrame
		if err := decoder.Decode(&row); err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return err
		}
		frame, err := hex.DecodeString(row.Original)
		if err != nil {
			return err
		}
		frames++
		if frames > partialBitCaptureMaxFrame {
			return errors.New("partial-bit capture exceeds 256 frames")
		}
		length, err := readExtendedFrame(bytes.NewReader(frame), buffer[:])
		if err != nil {
			return err
		}
		if length != len(frame) {
			return errors.New("partial-bit capture length differs from BGP header")
		}
		if _, err := validateSpeakerMessageHeader(frame[:19]); err != nil {
			return err
		}
		if row.Delivered != "" {
			delivered, err := hex.DecodeString(row.Delivered)
			if err != nil {
				return err
			}
			if frame[18] != bgpOpen {
				return errors.New("partial-bit relay recorded Delivered on non-OPEN frame")
			}
			if !bytes.Equal(frame, delivered) {
				return errors.New("partial-bit relay altered an OPEN frame")
			}
		}
		if frame[18] == bgpOpen {
			opens++
			if opens != 1 {
				return errors.New("partial-bit capture has a replacement OPEN")
			}
			if frames != 1 {
				return errors.New("partial-bit OPEN is not the first frame")
			}
			if err := validateSpeakerOpen(frame[19:]); err != nil {
				return err
			}
			continue
		}
		if opens != 1 {
			return errors.New("partial-bit capture lacks an initial valid OPEN")
		}
		switch frame[18] {
		case bgpKeepalive:
			keepalives++
			continue
		case bgpUpdate:
			if keepalives == 0 {
				return errors.New("partial-bit UPDATE precedes establishment")
			}
		default:
			return fmt.Errorf("unexpected BGP message type %d in partial-bit capture", frame[18])
		}
		update, err := parsedEmptyMPUpdate(frame[19:])
		if err != nil {
			return err
		}
		if len(update.withdrawn) != 0 {
			return fmt.Errorf("unexpected withdrawal on partial-bit rail: %x", update.withdrawn)
		}
		if len(update.nlri) == 0 {
			if len(update.attributes) != 0 {
				return errors.New("unexpected route-free attributes on partial-bit rail")
			}
			continue
		}
		if len(update.nlri) != 4 {
			return fmt.Errorf("expected single /24 NLRI per UPDATE, got %d bytes", len(update.nlri))
		}
		if update.nlri[0] != 24 {
			return fmt.Errorf("unexpected IPv4 prefix length %d", update.nlri[0])
		}
		prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{update.nlri[1], update.nlri[2], update.nlri[3], 0}), 24).String()
		var wantCommFlags byte
		var wantCommVal []byte
		switch prefix {
		case partialBitRoutePrefix:
			wantCommFlags = partialBitFlagsPartial
			wantCommVal = wantPartialComm
		case partialBitControlPrefix:
			wantCommFlags = partialBitFlagsComplete
			wantCommVal = wantCompleteComm
		default:
			return fmt.Errorf("unexpected prefix %s on partial-bit rail", prefix)
		}
		if err := requirePartialBitAttrs(update.attributes, prefix, wantASPath, wantNextHop, wantCommFlags, wantCommVal); err != nil {
			return err
		}
		counts[prefix]++
	}
	for _, prefix := range []string{partialBitRoutePrefix, partialBitControlPrefix} {
		if counts[prefix] != 1 {
			return fmt.Errorf("wire count for %s = %d, want 1", prefix, counts[prefix])
		}
	}
	return nil
}

func requirePartialBitAttrs(
	attrs []pathAttribute,
	prefix string,
	wantASPath, wantNextHop []byte,
	wantCommFlags byte,
	wantCommVal []byte,
) error {
	seen := map[byte]bool{}
	for _, attr := range attrs {
		if seen[attr.code] {
			return fmt.Errorf("%s announcement repeats attribute %d", prefix, attr.code)
		}
		seen[attr.code] = true
		switch attr.code {
		case partialBitAttrOrigin:
			if attr.flags != partialBitFlagsWellKnown {
				return fmt.Errorf("%s ORIGIN flags 0x%02x, want 0x%02x", prefix, attr.flags, partialBitFlagsWellKnown)
			}
			if !bytes.Equal(attr.value, []byte{0}) {
				return fmt.Errorf("%s ORIGIN value %x, want 00", prefix, attr.value)
			}
		case partialBitAttrASPath:
			if attr.flags != partialBitFlagsWellKnown {
				return fmt.Errorf("%s AS_PATH flags 0x%02x, want 0x%02x", prefix, attr.flags, partialBitFlagsWellKnown)
			}
			if !bytes.Equal(attr.value, wantASPath) {
				return fmt.Errorf("%s AS_PATH %x, want eBGP-prepended %x (must re-encode, not passthrough)", prefix, attr.value, wantASPath)
			}
		case partialBitAttrNextHop:
			if attr.flags != partialBitFlagsWellKnown {
				return fmt.Errorf("%s NEXT_HOP flags 0x%02x, want 0x%02x", prefix, attr.flags, partialBitFlagsWellKnown)
			}
			if !bytes.Equal(attr.value, wantNextHop) {
				return fmt.Errorf("%s NEXT_HOP %x, want Ze eBGP address %x", prefix, attr.value, wantNextHop)
			}
		case partialBitAttrCommunity:
			if attr.flags != wantCommFlags {
				return fmt.Errorf("%s COMMUNITIES flags 0x%02x, want 0x%02x", prefix, attr.flags, wantCommFlags)
			}
			if !bytes.Equal(attr.value, wantCommVal) {
				return fmt.Errorf("%s COMMUNITIES value %x, want %x", prefix, attr.value, wantCommVal)
			}
		default:
			return fmt.Errorf("%s carries unexpected attribute code %d (flags 0x%02x)", prefix, attr.code, attr.flags)
		}
	}
	for _, code := range []byte{partialBitAttrOrigin, partialBitAttrASPath, partialBitAttrNextHop, partialBitAttrCommunity} {
		if !seen[code] {
			return fmt.Errorf("%s announcement missing required attribute %d", prefix, code)
		}
	}
	return nil
}
