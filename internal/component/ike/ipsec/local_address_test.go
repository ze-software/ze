// Design: docs/architecture/ike/ipsec-3-data-model.md -- three-state local-address
// Related: config.go -- parseSiteToSitePeerWithGroups, localAddressFormError
// Related: register_interface_use.go -- init, config.RegisterSourceAddress
// Related: types.go -- SiteToSitePeer.LocalSource, SiteToSitePeer.SetLocalSource

package ipsec

import (
	"errors"
	"strings"
	"testing"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: AC-10 -- the registered source-address entry check and ParseIPsecConfig
// accept IP literals and auto, refuse unspecified addresses (0.0.0.0, ::, ::0, ::ffff:0:0)
// via the entry check while keeping them as SourceUnstated in ParseIPsecConfig so ze start
// holds only that peer, refuse absent local-address on initiating peers, and refuse
// listener, interface names, hostnames, and keywords such as any without advising deletion.
// PREVENTS: unspecified addresses or listener slipping into IPsec local-address, and
// regressions back to the old advice to delete the leaf.
func TestLocalAddressForms(t *testing.T) {
	accepted := []struct {
		local  string
		remote string
	}{
		{local: "192.0.2.1", remote: "198.51.100.1"},
		{local: "2001:db8::1", remote: "2001:db8::9"},
		{local: "auto", remote: "198.51.100.1"},
	}
	for _, tc := range accepted {
		tree := makePeerTree("p", peerOpts{
			ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
			authMode: "pre-shared-secret", psk: "k", localAddr: tc.local, remoteAddr: tc.remote,
		})
		if _, err := config.ValidateCustomSections(tree); err != nil {
			t.Errorf("ValidateCustomSections(%q) refused: %v", tc.local, err)
		}
		if _, err := ParseIPsecConfig(tree); err != nil {
			t.Errorf("ParseIPsecConfig(%q) refused: %v", tc.local, err)
		}
	}

	refusedUnspecified := []string{"0.0.0.0", "::", "::0", "::ffff:0:0"}
	for _, value := range refusedUnspecified {
		tree := makePeerTree("p", peerOpts{
			ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
			authMode: "pre-shared-secret", psk: "k", localAddr: value, remoteAddr: "198.51.100.1",
		})
		if _, err := config.ValidateCustomSections(tree); err == nil {
			t.Errorf("ValidateCustomSections(%q) accepted unspecified address", value)
		}

		// Parser keeps unspecified addresses as SourceUnstated rather than aborting the block.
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

	emptyTree := makePeerTree("p", peerOpts{
		ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
		authMode: "pre-shared-secret", psk: "k", remoteAddr: "198.51.100.1",
	})
	if _, err := config.ValidateCustomSections(emptyTree); err == nil {
		t.Errorf("ValidateCustomSections(\"\") accepted absent local-address on initiate peer")
	}

	refusedForms := []string{"any", "eth0", "vpn.example.net", "listener"}
	for _, value := range refusedForms {
		tree := makePeerTree("p", peerOpts{
			ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
			authMode: "pre-shared-secret", psk: "k", localAddr: value, remoteAddr: "198.51.100.1",
		})
		if _, err := config.ValidateCustomSections(tree); err == nil {
			t.Errorf("ValidateCustomSections(%q) was accepted", value)
		}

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

// VALIDATES: AC-1, AC-2, AC-10 (Assumption A-3) -- the registered entry check refuses
// an initiating peer (both default omitted connection-type and explicit initiate) with
// no local-address using the exact opererr text of config.RegisterSourceAddress, accepts
// a respond peer with no local-address, and refuses unspecified addresses (0.0.0.0, ::,
// ::0, ::ffff:0:0) on both initiate and respond peers.
// PREVENTS: an initiating peer dialing from an unstated or unspecified local address.
func TestLocalAddressRequiredWhenInitiating(t *testing.T) {
	refuseMissing := []struct {
		name     string
		connType string
	}{
		{name: "default initiate", connType: ""},
		{name: "explicit initiate", connType: "initiate"},
	}
	for _, tc := range refuseMissing {
		t.Run(tc.name+" missing", func(t *testing.T) {
			tree := makePeerTree("hq", peerOpts{
				ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
				authMode: "pre-shared-secret", psk: "k",
				connType: tc.connType, remoteAddr: "198.51.100.9",
			})
			_, err := config.ValidateCustomSections(tree)
			if err == nil {
				t.Fatalf("ValidateCustomSections accepted %s with missing local-address", tc.name)
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want *opererr.Error, got %T: %v", err, err)
			}
			if want := "vpn ipsec site-to-site peer hq: local-address is not set"; refusal.Problem() != want {
				t.Errorf("problem = %q, want %q", refusal.Problem(), want)
			}
			if want := "Ze opens this connection, so the configuration states the address it sends from"; refusal.Why() != want {
				t.Errorf("why = %q, want %q", refusal.Why(), want)
			}
			if want := "set vpn ipsec site-to-site peer hq local-address auto"; refusal.Fix() != want {
				t.Errorf("fix = %q, want %q", refusal.Fix(), want)
			}
		})
	}

	t.Run("respond missing accepted", func(t *testing.T) {
		tree := makePeerTree("branch", peerOpts{
			ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
			authMode: "pre-shared-secret", psk: "k",
			connType: "respond", remoteAddr: "198.51.100.30",
		})
		found, err := config.ValidateCustomSections(tree)
		if err != nil {
			t.Fatalf("ValidateCustomSections refused respond peer without local-address: %v", err)
		}
		if len(found) != 0 {
			t.Fatalf("ValidateCustomSections returned section errors for respond peer: %+v", found)
		}
	})

	unspecified := []string{"0.0.0.0", "::", "::0", "::ffff:0:0"}
	for _, connType := range []string{"initiate", "respond"} {
		for _, addr := range unspecified {
			t.Run(connType+" "+addr, func(t *testing.T) {
				tree := makePeerTree("hq", peerOpts{
					ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
					authMode: "pre-shared-secret", psk: "k",
					connType: connType, localAddr: addr, remoteAddr: "198.51.100.9",
				})
				_, err := config.ValidateCustomSections(tree)
				if err == nil {
					t.Fatalf("ValidateCustomSections accepted %s with local-address %q", connType, addr)
				}
				refusal, ok := errors.AsType[*opererr.Error](err)
				if !ok {
					t.Fatalf("want *opererr.Error, got %T: %v", err, err)
				}
				if !strings.Contains(refusal.Problem(), addr) {
					t.Errorf("problem %q does not name %q", refusal.Problem(), addr)
				}
				if !strings.Contains(refusal.Fix(), "set vpn ipsec site-to-site peer hq local-address auto") {
					t.Errorf("fix %q does not suggest auto", refusal.Fix())
				}
			})
		}
	}
}

// VALIDATES: AC-9 -- the registered entry check refuses mismatched IP address families
// between local-address and remote-address (IPv4+IPv6 and IPv6+IPv4), naming both
// addresses, and accepts IPv4+DNS, IPv6+DNS, IPv4+IPv4, and IPv6+IPv6.
// PREVENTS: committing a peer whose local and remote addresses cannot communicate.
func TestLocalAddressFamily(t *testing.T) {
	refused := []struct {
		name   string
		local  string
		remote string
	}{
		{name: "v4 local v6 remote", local: "192.0.2.1", remote: "2001:db8::1"},
		{name: "v6 local v4 remote", local: "2001:db8::1", remote: "192.0.2.1"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			tree := makePeerTree("hq", peerOpts{
				ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
				authMode: "pre-shared-secret", psk: "k",
				localAddr: tc.local, remoteAddr: tc.remote,
			})
			_, err := config.ValidateCustomSections(tree)
			if err == nil {
				t.Fatalf("ValidateCustomSections accepted %s (%s -> %s)", tc.name, tc.local, tc.remote)
			}
			refusal, ok := errors.AsType[*opererr.Error](err)
			if !ok {
				t.Fatalf("want *opererr.Error, got %T: %v", err, err)
			}
			if !strings.Contains(refusal.Problem(), tc.local) || !strings.Contains(refusal.Problem(), tc.remote) {
				t.Errorf("problem %q does not name both %q and %q", refusal.Problem(), tc.local, tc.remote)
			}
		})
	}

	accepted := []struct {
		name   string
		local  string
		remote string
	}{
		{name: "v4 local dns remote", local: "192.0.2.1", remote: "vpn.example.net"},
		{name: "v6 local dns remote", local: "2001:db8::1", remote: "vpn.example.net"},
		{name: "v4 local v4 remote", local: "192.0.2.1", remote: "198.51.100.9"},
		{name: "v6 local v6 remote", local: "2001:db8::1", remote: "2001:db8::9"},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			tree := makePeerTree("hq", peerOpts{
				ikeGroupName: "IKE", espGroupName: "ESP", ikeGroup: "IKE", espGroup: "ESP",
				authMode: "pre-shared-secret", psk: "k",
				localAddr: tc.local, remoteAddr: tc.remote,
			})
			found, err := config.ValidateCustomSections(tree)
			if err != nil {
				t.Fatalf("ValidateCustomSections refused %s: %v", tc.name, err)
			}
			if len(found) != 0 {
				t.Fatalf("ValidateCustomSections returned section errors for %s: %+v", tc.name, found)
			}
		})
	}
}
