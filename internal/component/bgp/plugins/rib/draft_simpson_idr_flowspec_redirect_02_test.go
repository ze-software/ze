// Design: docs/architecture/plugin/rib-storage-design.md -- FlowSpec redirect-to-IP EBGP check and per-session switch.
// RFC: standards/rfc/short/draft-simpson-idr-flowspec-redirect-02.md -- Section 3 EBGP validation and per-session disable.
// Related: rib_flowspec_redirect.go -- flowSpecRedirectRefused, parseFlowSpecRedirectConfig, flowSpecRedirectChecked, stripFlowSpecRedirect.

package rib

import (
	"bytes"
	"net/netip"
	"testing"

	"github.com/ze-software/ze/internal/core/family"
)

const (
	draftSimpsonRedirectCheckKey = "flowspec-redirect-check"
	draftSimpsonEnabledKey       = "enabled"
	draftSimpsonPeerKey          = "peer"
	draftSimpsonConnectionKey    = "connection"
	draftSimpsonRemoteKey        = "remote"
	draftSimpsonGroupName        = "ebgp-peers"
	draftSimpsonPeerOneIP        = "192.0.2.1"
	draftSimpsonPeerTwoIP        = "192.0.2.2"
	draftSimpsonTargetIP         = "198.51.100.1"
	draftSimpsonCoveringPrefix   = "198.51.100.0/24"
	draftSimpsonHostPrefix       = "198.51.100.1/32"
)

// TestDraftSimpsonFlowSpecRedirectEBGPCheckAllowsPeerOrigin checks that the
// default EBGP redirect-to-IP validation check is enabled by default and
// permits the 0x0800 action when the longest prefix match for next hop X is
// originated by the EBGP peer's AS.
//
// VALIDATES: parseFlowSpecRedirectConfig defaults to enabled, and
// flowSpecRedirectRefused returns false when the longest matching unicast
// route for X has lastAS equal to the EBGP peer's AS (including when a more
// specific match overrides a less specific route from another AS).
//
// PREVENTS: False refusal of valid EBGP FlowSpec redirect-to-IP routes whose
// target next hop is originated by the advertising peer's own AS.
//
// RFC requirement: DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-2 positive -- the EBGP redirect-to-IP check is enabled by default and accepts the redirect action when the longest prefix match for next hop X has last AS equal to the EBGP peer AS (internal/component/bgp/plugins/rib/rib_flowspec_redirect.go, flowSpecRedirectRefused).
func TestDraftSimpsonFlowSpecRedirectEBGPCheckAllowsPeerOrigin(t *testing.T) {
	t.Parallel()

	defaultCfg, err := parseFlowSpecRedirectConfig(map[string]any{})
	if err != nil {
		t.Fatalf("parseFlowSpecRedirectConfig(empty) error = %v", err)
	}
	if !defaultCfg.base {
		t.Fatal("default flowspec-redirect-check base = false, want true")
	}

	r := &RIBManager{peerMeta: map[uint64]*peerMetadata{}}
	r.flowSpecRedirectCfg.Store(&defaultCfg)
	r.peerMu.RLock()
	defaultChecked := r.flowSpecRedirectChecked(1, netip.MustParseAddr(draftSimpsonPeerOneIP))
	r.peerMu.RUnlock()
	if !defaultChecked {
		t.Fatal("flowSpecRedirectChecked() = false by default, want true")
	}

	domain := flowSpecDomain{family: family.IPv4Unicast}
	flow := &flowSpecRoute{
		domain:         domain,
		redirectTarget: netip.MustParseAddr(draftSimpsonTargetIP),
		candidate:      &Candidate{PeerASN: 65001},
	}

	tests := []struct {
		name    string
		unicast []flowSpecUnicast
	}{
		{
			name: "covering /24 originated by peer AS",
			unicast: []flowSpecUnicast{
				{
					domain: domain,
					prefix: netip.MustParsePrefix(draftSimpsonCoveringPrefix),
					lastAS: 65001,
				},
			},
		},
		{
			name: "longest /32 match originated by peer AS beats /24 from other AS",
			unicast: []flowSpecUnicast{
				{
					domain: domain,
					prefix: netip.MustParsePrefix(draftSimpsonCoveringPrefix),
					lastAS: 65009,
				},
				{
					domain: domain,
					prefix: netip.MustParsePrefix(draftSimpsonHostPrefix),
					lastAS: 65001,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if flowSpecRedirectRefused(flow, tt.unicast) {
				t.Fatal("flowSpecRedirectRefused() = true, want false when longest match originates in peer AS")
			}
		})
	}
}

// TestDraftSimpsonFlowSpecRedirectEBGPCheckRefusesOtherOrigin checks that the
// EBGP redirect-to-IP check refuses the 0x0800 action whenever the longest
// prefix match for next hop X does not originate in the EBGP peer's AS, and
// that stripFlowSpecRedirect discards 0x0800 while preserving other actions.
//
// VALIDATES: flowSpecRedirectRefused returns true when the longest match has a
// different origin AS, when a more specific /32 overrides a peer-originated
// /24, when no covering route exists, or when lastAS is 0 (AS_SET/empty path),
// and stripFlowSpecRedirect strips 0x0800 communities without dropping sibling
// extended communities.
//
// PREVENTS: Propagating or installing an unverified EBGP redirect-to-IP action
// pointing at a next hop originated outside the advertising peer's AS.
//
// RFC requirement: DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-2 negative -- flowSpecRedirectRefused refuses the redirect-to-IP action when the longest prefix match for X does not have last AS equal to the EBGP peer AS (other origin, more-specific other origin, missing route, or zero lastAS), and stripFlowSpecRedirect discards 0x0800 while retaining sibling communities (internal/component/bgp/plugins/rib/rib_flowspec_redirect.go, flowSpecRedirectRefused).
func TestDraftSimpsonFlowSpecRedirectEBGPCheckRefusesOtherOrigin(t *testing.T) {
	t.Parallel()

	domain := flowSpecDomain{family: family.IPv4Unicast}
	flow := &flowSpecRoute{
		domain:         domain,
		redirectTarget: netip.MustParseAddr(draftSimpsonTargetIP),
		candidate:      &Candidate{PeerASN: 65001},
	}

	tests := []struct {
		name    string
		unicast []flowSpecUnicast
	}{
		{
			name: "covering /24 originated by another AS",
			unicast: []flowSpecUnicast{
				{
					domain: domain,
					prefix: netip.MustParsePrefix(draftSimpsonCoveringPrefix),
					lastAS: 65009,
				},
			},
		},
		{
			name: "longest /32 match from another AS beats peer-originated /24",
			unicast: []flowSpecUnicast{
				{
					domain: domain,
					prefix: netip.MustParsePrefix(draftSimpsonCoveringPrefix),
					lastAS: 65001,
				},
				{
					domain: domain,
					prefix: netip.MustParsePrefix(draftSimpsonHostPrefix),
					lastAS: 65009,
				},
			},
		},
		{
			name:    "no covering unicast route",
			unicast: nil,
		},
		{
			name: "zero lastAS (AS_SET or empty AS_PATH)",
			unicast: []flowSpecUnicast{
				{
					domain: domain,
					prefix: netip.MustParsePrefix(draftSimpsonCoveringPrefix),
					lastAS: 0,
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			if !flowSpecRedirectRefused(flow, tt.unicast) {
				t.Fatal("flowSpecRedirectRefused() = false, want true")
			}
		})
	}

	rate := []byte{0x80, 0x06, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	redirect := []byte{0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00}
	mirror := []byte{0x08, 0x00, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01}
	combined := append(append(bytes.Clone(rate), redirect...), mirror...)
	stripped := stripFlowSpecRedirect(combined)
	if !bytes.Equal(stripped, rate) {
		t.Fatalf("stripFlowSpecRedirect() = %x, want only rate community %x", stripped, rate)
	}
}

// TestDraftSimpsonFlowSpecRedirectPerSessionDisable checks that the additional
// EBGP redirect-to-IP validation check can be disabled on a per-EBGP session
// basis while other sessions retain the default enabled state.
//
// VALIDATES: parseFlowSpecRedirectConfig and flowSpecRedirectChecked allow
// disabling the check on an individual EBGP peer (including overriding a group
// or global true setting) while keeping sibling EBGP peers checked.
//
// PREVENTS: A per-session disable knob that is ignored or cannot override
// group/global defaults.
//
// RFC requirement: DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-3 positive -- setting flowspec-redirect-check enabled false on a specific EBGP peer disables the check for that session (overriding group/global true) while leaving another EBGP peer enabled (internal/component/bgp/plugins/rib/rib_flowspec_redirect.go, parseFlowSpecRedirectConfig).
func TestDraftSimpsonFlowSpecRedirectPerSessionDisable(t *testing.T) {
	t.Parallel()

	cfg, err := parseFlowSpecRedirectConfig(map[string]any{
		"group": map[string]any{
			draftSimpsonGroupName: map[string]any{
				draftSimpsonRedirectCheckKey: map[string]any{draftSimpsonEnabledKey: true},
				draftSimpsonPeerKey: map[string]any{
					"disabled-peer": map[string]any{
						draftSimpsonConnectionKey:    map[string]any{draftSimpsonRemoteKey: map[string]any{"ip": draftSimpsonPeerOneIP}},
						draftSimpsonRedirectCheckKey: map[string]any{draftSimpsonEnabledKey: false},
					},
					"checked-peer": map[string]any{
						draftSimpsonConnectionKey: map[string]any{draftSimpsonRemoteKey: map[string]any{"ip": draftSimpsonPeerTwoIP}},
					},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("parseFlowSpecRedirectConfig() error = %v", err)
	}

	r := &RIBManager{peerMeta: map[uint64]*peerMetadata{}}
	r.flowSpecRedirectCfg.Store(&cfg)

	peerOne := netip.MustParseAddr(draftSimpsonPeerOneIP)
	peerTwo := netip.MustParseAddr(draftSimpsonPeerTwoIP)
	r.peerMu.Lock()
	r.peerMeta[1] = &peerMetadata{Address: peerOne, GroupName: draftSimpsonGroupName}
	r.peerMeta[2] = &peerMetadata{Address: peerTwo, GroupName: draftSimpsonGroupName}
	r.peerMu.Unlock()

	r.peerMu.RLock()
	peerOneChecked := r.flowSpecRedirectChecked(1, peerOne)
	peerTwoChecked := r.flowSpecRedirectChecked(2, peerTwo)
	r.peerMu.RUnlock()

	if peerOneChecked {
		t.Fatal("disabled EBGP peer still had redirect check enabled")
	}
	if !peerTwoChecked {
		t.Fatal("sibling EBGP peer lost redirect check when another peer disabled it")
	}
}

// TestDraftSimpsonFlowSpecRedirectPerSessionDisableRejectsInvalidAndIsolatesPeers
// checks that invalid per-session switch values are refused rather than
// silently disabling the check, and that disabling one EBGP session never
// disables another EBGP session.
//
// VALIDATES: flowSpecRedirectLevel refuses non-boolean values ("maybe", 42,
// "yes") with an error, and peer-scoped disable stays isolated to the
// configured peer.
//
// PREVENTS: Silently treating a malformed config value as disabled, or leaking
// one EBGP session's disable flag onto another session.
//
// RFC requirement: DRAFT-SIMPSON-IDR-FLOWSPEC-REDIRECT-02-3-3 negative -- non-boolean flowspec-redirect-check enabled values are refused with an error by flowSpecRedirectLevel rather than silently disabling validation, and disabling one peer leaves other EBGP sessions enabled (internal/component/bgp/plugins/rib/rib_flowspec_redirect.go, flowSpecRedirectLevel).
func TestDraftSimpsonFlowSpecRedirectPerSessionDisableRejectsInvalidAndIsolatesPeers(t *testing.T) {
	t.Parallel()

	for _, bad := range []any{"maybe", 42, "yes"} {
		_, err := parseFlowSpecRedirectConfig(map[string]any{
			draftSimpsonPeerKey: map[string]any{
				"edge": map[string]any{
					draftSimpsonConnectionKey:    map[string]any{draftSimpsonRemoteKey: map[string]any{"ip": draftSimpsonPeerOneIP}},
					draftSimpsonRedirectCheckKey: map[string]any{draftSimpsonEnabledKey: bad},
				},
			},
		})
		if err == nil {
			t.Errorf("parseFlowSpecRedirectConfig(enabled=%v) succeeded, want error", bad)
		}
	}

	cfg, err := parseFlowSpecRedirectConfig(map[string]any{
		draftSimpsonPeerKey: map[string]any{
			"disabled-peer": map[string]any{
				draftSimpsonConnectionKey:    map[string]any{draftSimpsonRemoteKey: map[string]any{"ip": draftSimpsonPeerOneIP}},
				draftSimpsonRedirectCheckKey: map[string]any{draftSimpsonEnabledKey: "false"},
			},
		},
	})
	if err != nil {
		t.Fatalf("parseFlowSpecRedirectConfig() error = %v", err)
	}

	r := &RIBManager{peerMeta: map[uint64]*peerMetadata{}}
	r.flowSpecRedirectCfg.Store(&cfg)

	otherPeer := netip.MustParseAddr(draftSimpsonPeerTwoIP)
	r.peerMu.Lock()
	r.peerMeta[2] = &peerMetadata{Address: otherPeer}
	r.peerMu.Unlock()

	r.peerMu.RLock()
	otherChecked := r.flowSpecRedirectChecked(2, otherPeer)
	r.peerMu.RUnlock()
	if !otherChecked {
		t.Fatal("disabling redirect check on peer 1 disabled peer 2")
	}
}
