// Design: docs/architecture/testing/interop.md -- RFC 4271 Section 4.3 same-prefix combined withdraw+announce relay.
// Related: register_rfc4271_combined_withdraw_announce.go -- specialCheckers registry entry.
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
	"strings"
	"time"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	rfc4271CombinedWithdrawAnnounceScenario = "bgp-rfc4271-combined-withdraw-announce-frr"

	combinedReplayPrefix  = "10.0.0.0/24"
	combinedSubjectPrefix = "203.0.113.0/24"
	combinedFencePrefix   = "198.51.101.0/24"
	combinedInitCommunity = "65004:100"
	combinedNextCommunity = "65004:200"
	combinedRSASPath      = "65004"
)

// Proves RFC 4271 Section 4.3 & RFC 7606 Section 5.1 same-prefix combined withdraw+announce relay:
// - Ze accepts ONE received UPDATE that both withdraws and announces 203.0.113.0/24 without tearing down the session or dropping the route.
// - Ze relays that combined same-prefix UPDATE as announce-only (zero withdrawal frame for 203.0.113.0/24 on speaker2's wire capture), and FRR keeps 203.0.113.0/24 installed with the updated community 65004:200.
// - No relayed UPDATE emitted by Ze carries both withdrawn routes and NLRI.
func checkRFC4271CombinedWithdrawAnnounceFRR(ctx context.Context, check *interoplab.CheckContext) error {
	fail := func(assertion int, err error) error {
		return checkerFailure(ctx, check.Lab, rfc4271CombinedWithdrawAnnounceScenario, assertion, err)
	}
	if !check.Network.IPv4.IsValid() {
		return fail(1, errors.New("combined withdraw+announce scenario has no selected IPv4 network"))
	}
	zeAddr := netip.MustParseAddr(networkHostAddress(check.Network, zeHostNumber))
	injectorAddr := netip.MustParseAddr(networkHostAddress(check.Network, partialBitHostInjector))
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

	// Phase 1: confirm replay control and initial 203.0.113.0/24 (65001:100) are
	// present in FRR BGP and installed in FRR's FIB BEFORE releasing Phase 2.
	if err := waitFRRRouteCommunity(ctx, check.Lab, netip.MustParsePrefix(combinedReplayPrefix), injectorAddr, speaker2Addr, combinedRSASPath, "", ""); err != nil {
		return fail(4, err)
	}
	if err := waitFRRInstalledVia(ctx, check.Lab, combinedReplayPrefix, injectorAddr.String()); err != nil {
		return fail(4, err)
	}
	if err := waitFRRRouteCommunity(ctx, check.Lab, netip.MustParsePrefix(combinedSubjectPrefix), injectorAddr, speaker2Addr, combinedRSASPath, combinedInitCommunity, ""); err != nil {
		return fail(5, err)
	}
	if err := waitFRRInstalledVia(ctx, check.Lab, combinedSubjectPrefix, injectorAddr.String()); err != nil {
		return fail(5, err)
	}

	// Release Phase 2: source sends ONE UPDATE withdrawing and announcing
	// 203.0.113.0/24 with updated community 65001:200, followed by fence 198.51.101.0/24.
	command := zeCommand("send bgp " + injectorAddr.String() + " update text origin igp nhop " + zeAddr.String() + " nlri add 192.0.2.0/24")
	if _, err := check.Lab.Query(ctx, "ze", command, queryEnvironment("ze", command)); err != nil {
		return fail(6, err)
	}

	// Phase 2 at FRR: wait for the completion fence and verify 203.0.113.0/24
	// remains installed with the updated community 65001:200 (and without 65001:100).
	if err := waitFRRRouteCommunity(ctx, check.Lab, netip.MustParsePrefix(combinedFencePrefix), injectorAddr, speaker2Addr, combinedRSASPath, "", ""); err != nil {
		return fail(7, err)
	}
	if err := waitFRRInstalledVia(ctx, check.Lab, combinedFencePrefix, injectorAddr.String()); err != nil {
		return fail(7, err)
	}
	if err := waitFRRRouteCommunity(ctx, check.Lab, netip.MustParsePrefix(combinedSubjectPrefix), injectorAddr, speaker2Addr, combinedRSASPath, combinedNextCommunity, combinedInitCommunity); err != nil {
		return fail(8, err)
	}
	if err := waitFRRInstalledVia(ctx, check.Lab, combinedSubjectPrefix, injectorAddr.String()); err != nil {
		return fail(8, err)
	}

	// Complete wire oracle on speaker2: ZERO withdrawal frames emitted for
	// 203.0.113.0/24, two clean announcements (65001:100 then 65001:200),
	// closed by completion fence 198.51.101.0/24.
	var lastAnswer string
	var wireVerdict error
	_, _, err := interoplab.Wait(ctx, interoplab.WaitOptions{
		Timeout:     30 * time.Second,
		Interval:    time.Second,
		Description: "announce-only wire capture through completion fence with zero withdrawals",
	}, func(probe context.Context) (bool, error) {
		answer, queryErr := check.Lab.Query(probe, peerSpeaker2, []string{cmdCat, extendedCaptureBase + "-ze.jsonl"}, nil)
		if queryErr != nil {
			return false, queryErr
		}
		lastAnswer = answer
		wireVerdict = requireCombinedWithdrawAnnounceWire(answer, injectorAddr)
		return wireVerdict == nil, nil
	}, func(done bool) bool { return done })
	if err != nil {
		return fail(9, interoplab.WithLastAnswer(errors.Join(err, wireVerdict), lastAnswer))
	}
	if err := runOperation(ctx, check.Network, check.Lab, &session); err != nil {
		return fail(10, err)
	}
	return nil
}

// requireCombinedWithdrawAnnounceWire inspects the complete byte-transparent
// FIFO capture from Ze toward FRR through the trailing 198.51.101.0/24 fence.
// It fails if any UPDATE carries withdrawn routes (proving zero withdrawal flap
// on same-prefix combined withdraw+announce) or if 203.0.113.0/24 does not
// transition cleanly from 65001:100 to 65001:200 before the fence.
func requireCombinedWithdrawAnnounceWire(capture string, injectorAddr netip.Addr) error {
	if len(capture) > partialBitCaptureMaxBytes {
		return errors.New("combined capture exceeds bounded frame budget")
	}
	if !injectorAddr.Is4() {
		return fmt.Errorf("expected IPv4 injector address, got %s", injectorAddr)
	}
	wantNextHop := injectorAddr.AsSlice()
	wantASPath := []byte{2, 1, 0, 0, 0xfd, 0xec} // [65004]
	initComm := []byte{0xfd, 0xec, 0x00, 0x64}   // 65004:100
	nextComm := []byte{0xfd, 0xec, 0x00, 0xc8}   // 65004:200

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
			return errors.New("combined capture exceeds 256 frames")
		}
		length, err := readExtendedFrame(bytes.NewReader(frame), buffer[:])
		if err != nil {
			return err
		}
		if length != len(frame) {
			return errors.New("combined capture length differs from BGP header")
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
				return errors.New("combined relay recorded Delivered on non-OPEN frame")
			}
			if !bytes.Equal(frame, delivered) {
				return errors.New("combined relay altered an OPEN frame")
			}
		}
		if frame[18] == bgpOpen {
			opens++
			if opens != 1 {
				return errors.New("combined capture has a replacement OPEN")
			}
			if frames != 1 {
				return errors.New("combined OPEN is not the first frame")
			}
			if err := validateSpeakerOpen(frame[19:]); err != nil {
				return err
			}
			continue
		}
		if opens != 1 {
			return errors.New("combined capture lacks an initial valid OPEN")
		}
		switch frame[18] {
		case bgpKeepalive:
			keepalives++
			continue
		case bgpUpdate:
			if keepalives == 0 {
				return errors.New("combined UPDATE precedes establishment")
			}
		default:
			return fmt.Errorf("unexpected BGP message type %d in combined capture", frame[18])
		}
		update, err := parsedEmptyMPUpdate(frame[19:])
		if err != nil {
			return err
		}
		if len(update.withdrawn) != 0 {
			return fmt.Errorf("unexpected withdrawal frame emitted for combined withdraw+announce: %x", frame[19:])
		}
		if len(update.nlri) == 0 {
			if len(update.attributes) != 0 {
				return errors.New("unexpected route-free attributes on combined rail")
			}
			continue
		}
		commValue, hasComm, err := checkCombinedBaseAttrs(update.attributes, wantASPath, wantNextHop)
		if err != nil {
			return err
		}
		for section := update.nlri; len(section) != 0; section = section[4:] {
			if len(section) < 4 {
				return errors.New("truncated IPv4 NLRI on combined rail")
			}
			if section[0] != 24 {
				return fmt.Errorf("unexpected IPv4 prefix length %d on combined rail", section[0])
			}
			prefix := netip.PrefixFrom(netip.AddrFrom4([4]byte{section[1], section[2], section[3], 0}), 24).String()
			switch prefix {
			case combinedReplayPrefix:
				if counts[combinedFencePrefix] != 0 {
					return errors.New("replay control appeared after completion fence")
				}
				if hasComm {
					return errors.New("replay control unexpectedly carried COMMUNITIES")
				}
			case combinedSubjectPrefix:
				if counts[combinedFencePrefix] != 0 {
					return errors.New("subject prefix appeared after completion fence")
				}
				if !hasComm {
					return errors.New("subject prefix announcement missing COMMUNITIES")
				}
				switch counts[combinedSubjectPrefix] {
				case 0:
					if !bytes.Equal(commValue, initComm) {
						return fmt.Errorf("first %s announcement community %x, want 65004:100 (%x)", prefix, commValue, initComm)
					}
				case 1:
					if !bytes.Equal(commValue, nextComm) {
						return fmt.Errorf("updated %s announcement community %x, want 65004:200 (%x)", prefix, commValue, nextComm)
					}
				default:
					return fmt.Errorf("subject prefix %s announced more than twice", prefix)
				}
			case combinedFencePrefix:
				if counts[combinedReplayPrefix] != 1 {
					return errors.New("completion fence preceded replay control")
				}
				if counts[combinedSubjectPrefix] != 2 {
					return fmt.Errorf("completion fence arrived after %d subject announcements, want 2", counts[combinedSubjectPrefix])
				}
				if hasComm {
					return errors.New("completion fence unexpectedly carried COMMUNITIES")
				}
			default:
				return fmt.Errorf("unexpected prefix %s on combined rail", prefix)
			}
			counts[prefix]++
		}
	}
	if counts[combinedReplayPrefix] != 1 {
		return fmt.Errorf("wire count for %s = %d, want 1", combinedReplayPrefix, counts[combinedReplayPrefix])
	}
	if counts[combinedSubjectPrefix] != 2 {
		return fmt.Errorf("wire count for %s = %d, want 2 (initial + announce-only update)", combinedSubjectPrefix, counts[combinedSubjectPrefix])
	}
	if counts[combinedFencePrefix] != 1 {
		return fmt.Errorf("wire count for %s = %d, want 1", combinedFencePrefix, counts[combinedFencePrefix])
	}
	return nil
}

func checkCombinedBaseAttrs(attrs []pathAttribute, wantASPath, wantNextHop []byte) (commValue []byte, hasComm bool, err error) {
	seen := map[byte]bool{}
	for _, attr := range attrs {
		if seen[attr.code] {
			return nil, false, fmt.Errorf("combined announcement repeats attribute %d", attr.code)
		}
		seen[attr.code] = true
		switch attr.code {
		case partialBitAttrOrigin:
			if attr.flags != partialBitFlagsWellKnown {
				return nil, false, fmt.Errorf("ORIGIN flags 0x%02x, want 0x%02x", attr.flags, partialBitFlagsWellKnown)
			}
			if !bytes.Equal(attr.value, []byte{0}) {
				return nil, false, fmt.Errorf("ORIGIN value %x, want 00", attr.value)
			}
		case partialBitAttrASPath:
			if !bytes.Equal(attr.value, wantASPath) {
				return nil, false, fmt.Errorf("AS_PATH %x, want %x", attr.value, wantASPath)
			}
		case partialBitAttrNextHop:
			if !bytes.Equal(attr.value, wantNextHop) {
				return nil, false, fmt.Errorf("NEXT_HOP %x, want %x", attr.value, wantNextHop)
			}
		case partialBitAttrCommunity:
			if attr.flags != partialBitFlagsComplete {
				return nil, false, fmt.Errorf("COMMUNITIES flags 0x%02x, want 0x%02x", attr.flags, partialBitFlagsComplete)
			}
			commValue = attr.value
			hasComm = true
		default:
			return nil, false, fmt.Errorf("unexpected attribute code %d on combined rail", attr.code)
		}
	}
	for _, code := range []byte{partialBitAttrOrigin, partialBitAttrASPath, partialBitAttrNextHop} {
		if !seen[code] {
			return nil, false, fmt.Errorf("combined announcement lacks mandatory attribute %d", code)
		}
	}
	return commValue, hasComm, nil
}
