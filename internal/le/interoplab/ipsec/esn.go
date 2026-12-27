// Design: docs/architecture/testing/interop.md -- strongSwan 6.1.0 ESN negotiation and XFRM readback checks.
// Related: checkers.go -- scenarioCheckers registers the ESN scenarios beside esn-both-offered and esn-extended-only-refused.
// Related: helpers.go -- zeDataplaneSA, zeIKESAs, and verifyTunnelTraffic.
// Related: vtiipv6.go -- parseXFRMBlocks and blockHasFlag.
// RFC: standards/rfc/short/rfc7296.md -- Transform Type 5 (ESN) negotiation (Sections 2.7, 3.3.2).
// RFC: standards/rfc/short/rfc4303.md -- 64-bit Extended Sequence Numbers (Section 3.3.3).
package ipsec

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/le/interoplab"
)

const (
	xfrmFlagESN     = "esn"
	xfrmProtoKey    = "proto"
	xfrmProtoESP    = "esp"
	swanTokenESN    = "ESN"
	swanInstalled   = "INSTALLED"
	jsonKeyChildSA  = "child-sa"
	jsonKeyPeerName = "peer-name"
)

// checkESNRequiredStrongSwan proves Ze configured with `esn required` negotiates
// Extended Sequence Numbers (Transform Type 5 value 1) against strongSwan 6.1.0
// (`aes256gcm16-esn`), installs `flag esn` on both inbound and outbound XFRM SAs
// on both peers, reports `esn: true` through Ze's CLI readback, and carries
// bidirectional encrypted ESP traffic (spec-ipsec-12-esn AC-11).
func checkESNRequiredStrongSwan(ctx context.Context, lab *scenarioLab) error {
	return checkESNNegotiated(ctx, lab, true, "no ESP traffic after negotiating required ESN")
}

// checkESNOptionalFallback proves Ze configured with `esn optional` (offering
// both Transform Type 5 values 0 and 1) explicitly negotiates non-extended
// sequence numbers against strongSwan 6.1.0 (`aes256gcm16-noesn`), installs no
// `esn` flag on either direction of XFRM state, reports `esn: false` through
// Ze's CLI readback, and carries bidirectional encrypted ESP traffic
// (spec-ipsec-12-esn AC-5, AC-11).
func checkESNOptionalFallback(ctx context.Context, lab *scenarioLab) error {
	return checkESNNegotiated(ctx, lab, false, "no ESP traffic after optional ESN fallback to non-extended sequence numbers")
}

// checkESNOptionalPreferStrongSwan proves Ze configured with `esn optional` as
// responder prefers Extended Sequence Numbers (value 1) when strongSwan 6.1.0
// offers both values (`aes256gcm16-esn-noesn`), installs `flag esn` on both
// inbound and outbound XFRM SAs, reports `ESN` on strongSwan and `esn: true`
// through Ze's CLI readback, and carries bidirectional encrypted ESP traffic
// (spec-ipsec-12-esn AC-7, AC-11).
func checkESNOptionalPreferStrongSwan(ctx context.Context, lab *scenarioLab) error {
	return checkESNNegotiated(ctx, lab, true, "no ESP traffic after Ze optional policy preferred ESN")
}

func checkESNNegotiated(ctx context.Context, lab *scenarioLab, wantESN bool, trafficMsg string) error {
	if err := establish(ctx, lab); err != nil {
		return err
	}
	zeState, err := lab.waitBidirectionalXFRM(ctx, zePeer)
	if err != nil {
		return err
	}
	if err := requireXFRMESN(zePeer, zeState, wantESN); err != nil {
		return err
	}
	swanState, err := lab.waitBidirectionalXFRM(ctx, swanPeer)
	if err != nil {
		return err
	}
	if err := requireXFRMESN(swanPeer, swanState, wantESN); err != nil {
		return err
	}
	sas, err := lab.listSAs(ctx)
	if err != nil {
		return err
	}
	if err := requireSwanESN(sas, wantESN); err != nil {
		return err
	}
	if err := lab.verifyTunnelTraffic(ctx, trafficMsg); err != nil {
		return err
	}
	records, answer, err := lab.zeIKESAs(ctx)
	if err != nil {
		return err
	}
	if err := requireZeChildESN(records, answer, wantESN); err != nil {
		return err
	}
	dpSAs, dpAnswer, err := lab.dataplaneSAs(ctx)
	if err != nil {
		return err
	}
	return requireZeDataplaneESN(dpSAs, dpAnswer, wantESN)
}

func (l *scenarioLab) waitBidirectionalXFRM(ctx context.Context, peer string) (string, error) {
	return l.waitOutput(ctx, peer, []string{"ip", xfrmCommand, ipWordState}, xfrmWaitTimeout,
		peer+" bidirectional XFRM ESP state", hasBidirectionalESPState)
}

func hasBidirectionalESPState(output string) bool {
	var hasZeToSwan, hasSwanToZe bool
	blocks := parseXFRMBlocks(output)
	for i := range blocks {
		block := &blocks[i]
		proto, ok := block.field(xfrmProtoKey)
		if !ok {
			continue
		}
		if proto != xfrmProtoESP {
			continue
		}
		if block.source == zeIP && block.target == swanIP {
			hasZeToSwan = true
		}
		if block.source == swanIP && block.target == zeIP {
			hasSwanToZe = true
		}
	}
	return hasZeToSwan && hasSwanToZe
}

// requireXFRMESN refuses unless peer's `ip xfrm state` output carries at least
// one ESP state in each direction between zeIP and swanIP, and every such state
// matches wantESN on its `flag esn` entry.
func requireXFRMESN(peer, state string, wantESN bool) error {
	zeToSwan := 0
	swanToZe := 0
	blocks := parseXFRMBlocks(state)
	for i := range blocks {
		block := &blocks[i]
		proto, ok := block.field(xfrmProtoKey)
		if !ok {
			continue
		}
		if proto != xfrmProtoESP {
			continue
		}
		var direction string
		switch {
		case block.source == zeIP && block.target == swanIP:
			zeToSwan++
			direction = "ze->strongswan"
		case block.source == swanIP && block.target == zeIP:
			swanToZe++
			direction = "strongswan->ze"
		default:
			continue
		}
		hasESN := blockHasFlag(block, xfrmFlagESN)
		if wantESN && !hasESN {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"%s %s XFRM state (%s -> %s) lacks flag %s",
				peer, direction, block.source, block.target, xfrmFlagESN), state)
		}
		if !wantESN && hasESN {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"%s %s XFRM state (%s -> %s) unexpectedly carries flag %s",
				peer, direction, block.source, block.target, xfrmFlagESN), state)
		}
	}
	if zeToSwan == 0 {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"%s carries no ESP XFRM state for %s -> %s", peer, zeIP, swanIP), state)
	}
	if swanToZe == 0 {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"%s carries no ESP XFRM state for %s -> %s", peer, swanIP, zeIP), state)
	}
	return nil
}

// requireSwanESN refuses unless strongSwan's `swanctl --list-sas` output lists
// at least one INSTALLED Child SA and every installed Child SA line matches
// wantESN on its ESN token.
func requireSwanESN(sas string, wantESN bool) error {
	installed := 0
	for line := range strings.SplitSeq(sas, "\n") {
		tokens := swanSATokens(line)
		if !slices.Contains(tokens, swanInstalled) {
			continue
		}
		installed++
		hasESN := slices.Contains(tokens, swanTokenESN)
		if wantESN && !hasESN {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"strongSwan installed Child SA does not report %s", swanTokenESN), sas)
		}
		if !wantESN && hasESN {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"strongSwan installed Child SA unexpectedly reports %s", swanTokenESN), sas)
		}
	}
	if installed == 0 {
		return interoplab.WithSearchedOutput(
			errors.New("strongSwan reports no INSTALLED Child SA"), sas)
	}
	return nil
}

func swanSATokens(line string) []string {
	return strings.FieldsFunc(line, func(r rune) bool {
		switch r {
		case ' ', '\t', ',', '/', ':':
			return true
		default:
			return false
		}
	})
}

// requireZeChildESN refuses unless `show vpn ipsec | json` reports an IKE SA
// for swanConfigPeer whose child-sa carries a boolean `esn` field equal to
// wantESN. An absent or non-boolean `esn` key is always refused.
func requireZeChildESN(records []map[string]any, answer string, wantESN bool) error {
	matched := 0
	for _, record := range records {
		if record[jsonKeyPeerName] != swanConfigPeer {
			continue
		}
		child, ok := record[jsonKeyChildSA].(map[string]any)
		if !ok {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"show vpn ipsec for peer %s reports no %s", swanConfigPeer, jsonKeyChildSA), answer)
		}
		got, ok := child[xfrmFlagESN].(bool)
		if !ok {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"show vpn ipsec for peer %s %s carries no boolean %s key", swanConfigPeer, jsonKeyChildSA, xfrmFlagESN), answer)
		}
		if got != wantESN {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"show vpn ipsec for peer %s reports %s=%v, want %v", swanConfigPeer, xfrmFlagESN, got, wantESN), answer)
		}
		matched++
	}
	if matched == 0 {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"show vpn ipsec reports no SA for peer %s", swanConfigPeer), answer)
	}
	return nil
}

// requireZeDataplaneESN refuses unless `show vpn ipsec dataplane sa | json`
// reports at least one outbound (ze -> strongSwan) and one inbound
// (strongSwan -> ze) SA and every SA in both directions carries a non-null
// boolean `esn` equal to wantESN.
func requireZeDataplaneESN(records []zeDataplaneSA, answer string, wantESN bool) error {
	outbound := 0
	inbound := 0
	for i := range records {
		record := &records[i]
		var direction string
		switch {
		case record.Src == zeIP && record.Dst == swanIP:
			outbound++
			direction = "outbound"
		case record.Src == swanIP && record.Dst == zeIP:
			inbound++
			direction = "inbound"
		default:
			continue
		}
		if record.ESN == nil {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"show vpn ipsec dataplane sa %s SA (%s -> %s) carries no boolean %s key",
				direction, record.Src, record.Dst, xfrmFlagESN), answer)
		}
		if *record.ESN != wantESN {
			return interoplab.WithSearchedOutput(fmt.Errorf(
				"show vpn ipsec dataplane sa %s SA (%s -> %s) reports %s=%v, want %v",
				direction, record.Src, record.Dst, xfrmFlagESN, *record.ESN, wantESN), answer)
		}
	}
	if outbound == 0 {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"show vpn ipsec dataplane sa reports no outbound SA (%s -> %s)", zeIP, swanIP), answer)
	}
	if inbound == 0 {
		return interoplab.WithSearchedOutput(fmt.Errorf(
			"show vpn ipsec dataplane sa reports no inbound SA (%s -> %s)", swanIP, zeIP), answer)
	}
	return nil
}
