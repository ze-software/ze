// Design: docs/architecture/ike/ipsec-3-data-model.md -- three-state local-address
// Related: config.go -- parseSiteToSitePeerWithGroups, ValidateLocalAddressValue
// Related: types.go -- SiteToSitePeer.LocalSource, SiteToSitePeer.SetLocalSource

package ipsec

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/core/network"
)

// VALIDATES: AC-10 -- ValidateLocalAddressValue accepts IP literals and auto, and refuses
// unspecified addresses (0.0.0.0, ::, ::0, ::ffff:0:0), listener, interface names,
// hostnames, empty text, and keywords such as any. ParseSiteToSitePeer keeps unspecified
// addresses as SourceUnstated so ze start can hold just that peer in Phase 2, and refuses
// listener and non-address keywords without advising deletion of the leaf.
// PREVENTS: unspecified addresses or listener slipping into IPsec local-address, and
// regressions back to the old advice to delete the leaf.
func TestLocalAddressForms(t *testing.T) {
	accepted := []string{"192.0.2.1", "2001:db8::1", "auto"}
	for _, value := range accepted {
		if err := ValidateLocalAddressValue(value); err != nil {
			t.Errorf("ValidateLocalAddressValue(%q) refused: %v", value, err)
		}
	}

	refusedUnspecified := []string{"0.0.0.0", "::", "::0", "::ffff:0:0"}
	for _, value := range refusedUnspecified {
		err := ValidateLocalAddressValue(value)
		if !errors.Is(err, network.ErrUnspecifiedSource) {
			t.Errorf("ValidateLocalAddressValue(%q) = %v, want ErrUnspecifiedSource", value, err)
		}

		// Parser keeps unspecified addresses as SourceUnstated rather than aborting the block.
		tree := makePeerTree("p", peerOpts{
			ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
			authMode: "pre-shared-secret", psk: "k", localAddr: value, remoteAddr: "198.51.100.1",
		})
		cfg, err := ParseIPsecConfig(tree)
		if err != nil {
			t.Fatalf("ParseIPsecConfig with unspecified local-address %q aborted block: %v", value, err)
		}
		peer := cfg.Peers["p"]
		if peer.LocalAddressKind != network.SourceUnstated || peer.LocalAddress != "" {
			t.Errorf("peer(%q) = (kind=%d, addr=%q), want (SourceUnstated, \"\")",
				value, peer.LocalAddressKind, peer.LocalAddress)
		}
		if peer.LocalSource().IsStated() {
			t.Errorf("peer(%q).LocalSource().IsStated() = true, want false", value)
		}
	}

	if err := ValidateLocalAddressValue(""); !errors.Is(err, network.ErrUnstatedSource) {
		t.Errorf("ValidateLocalAddressValue(\"\") = %v, want ErrUnstatedSource", err)
	}

	refusedForms := []string{"any", "eth0", "vpn.example.net", "listener"}
	for _, value := range refusedForms {
		if err := ValidateLocalAddressValue(value); err == nil {
			t.Errorf("ValidateLocalAddressValue(%q) was accepted", value)
		}

		tree := makePeerTree("p", peerOpts{
			ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
			authMode: "pre-shared-secret", psk: "k", localAddr: value, remoteAddr: "198.51.100.1",
		})
		_, err := ParseIPsecConfig(tree)
		if err == nil {
			t.Fatalf("ParseIPsecConfig accepted local-address %q", value)
		}
		if strings.Contains(err.Error(), "delete") {
			t.Errorf("ParseIPsecConfig(%q) error still advises deleting leaf: %v", value, err)
		}
		if !strings.Contains(err.Error(), "auto") {
			t.Errorf("ParseIPsecConfig(%q) error does not mention auto: %v", value, err)
		}
	}
}

// VALIDATES: AC-17 (Assumption A-4) -- on a respond peer, leaving local-address absent
// parses to the exact same SiteToSitePeer value as writing local-address auto, so adding
// auto later produces an Equal peer and restarts no tunnel. An initiating peer with no
// local-address stays SourceUnstated.
// PREVENTS: an unnecessary tunnel restart when an operator makes local-address auto
// explicit on an existing respond peer.
func TestRespondAutoEqualsAbsent(t *testing.T) {
	absentTree := makePeerTree("branch", peerOpts{
		ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
		authMode: "pre-shared-secret", psk: "k", connType: "respond", remoteAddr: "198.51.100.9",
	})
	autoTree := makePeerTree("branch", peerOpts{
		ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
		authMode: "pre-shared-secret", psk: "k", connType: "respond", localAddr: "auto", remoteAddr: "198.51.100.9",
	})

	absentCfg, err := ParseIPsecConfig(absentTree)
	if err != nil {
		t.Fatalf("ParseIPsecConfig(respond absent): %v", err)
	}
	autoCfg, err := ParseIPsecConfig(autoTree)
	if err != nil {
		t.Fatalf("ParseIPsecConfig(respond auto): %v", err)
	}

	absentPeer := absentCfg.Peers["branch"]
	autoPeer := autoCfg.Peers["branch"]
	if !absentPeer.Equal(autoPeer) {
		t.Fatalf("respond absent (%+v) != respond auto (%+v)", absentPeer, autoPeer)
	}
	if !absentPeer.LocalSource().IsAuto() || absentPeer.LocalAddress != "" {
		t.Fatalf("respond absent LocalSource = %v (addr=%q), want auto (\"\")",
			absentPeer.LocalSource(), absentPeer.LocalAddress)
	}

	initAbsentTree := makePeerTree("hq", peerOpts{
		ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
		authMode: "pre-shared-secret", psk: "k", remoteAddr: "198.51.100.9",
	})
	initCfg, err := ParseIPsecConfig(initAbsentTree)
	if err != nil {
		t.Fatalf("ParseIPsecConfig(initiate absent): %v", err)
	}
	initPeer := initCfg.Peers["hq"]
	if initPeer.LocalAddressKind != network.SourceUnstated || initPeer.LocalAddress != "" {
		t.Fatalf("initiate absent = (kind=%d, addr=%q), want (SourceUnstated, \"\")",
			initPeer.LocalAddressKind, initPeer.LocalAddress)
	}
}

// VALIDATES: LocalSource handles literal-only structs (zero kind, non-empty address),
// invalid literals (returns SourceUnstated without panicking), and SetLocalSource keeps
// both fields consistent.
// PREVENTS: panics on malformed test structs or mismatched kind/address pairs.
func TestLocalSourceAccessors(t *testing.T) {
	var p SiteToSitePeer
	p.LocalAddress = "203.0.113.5"
	if got := p.LocalSource(); !got.IsAddr() || got.Addr().String() != "203.0.113.5" {
		t.Fatalf("literal-only LocalSource = %v, want 203.0.113.5", got)
	}

	p.LocalAddress = "not-an-address"
	if got := p.LocalSource(); got.IsStated() {
		t.Fatalf("invalid literal LocalSource = %v, want unstated", got)
	}

	p.SetLocalSource(network.SourceAddressAuto())
	if p.LocalAddressKind != network.SourceAuto || p.LocalAddress != "" || !p.LocalSource().IsAuto() {
		t.Fatalf("after SetLocalSource(auto): kind=%d addr=%q src=%v",
			p.LocalAddressKind, p.LocalAddress, p.LocalSource())
	}

	p.SetLocalSource(network.SourceAddressListener())
	if p.LocalAddressKind != network.SourceUnstated || p.LocalAddress != "" {
		t.Fatalf("after SetLocalSource(listener): kind=%d addr=%q, want unstated",
			p.LocalAddressKind, p.LocalAddress)
	}
}
