package engine

import (
	"fmt"
	"net"
	"syscall"
	"testing"

	"github.com/ze-software/ze/internal/component/ike/crypto"
	"github.com/ze-software/ze/internal/component/ike/dataplane"
	"github.com/ze-software/ze/internal/component/ike/ipsec"
	"github.com/ze-software/ze/internal/component/ike/transport"
	"github.com/ze-software/ze/internal/core/slogutil"
)

func TestIsXFRMUnsupported(t *testing.T) {
	tests := []struct {
		name string
		err  error
		want bool
	}{
		{"ENOPROTOOPT", syscall.ENOPROTOOPT, true},
		{"EPROTONOSUPPORT", syscall.EPROTONOSUPPORT, true},
		{"EAFNOSUPPORT", syscall.EAFNOSUPPORT, true},
		{"ENOSYS", syscall.ENOSYS, true},
		{"ErrNotSupported", dataplane.ErrNotSupported, true},
		{"wrapped EPROTONOSUPPORT", fmt.Errorf("xfrm: state add spi=1: %w", syscall.EPROTONOSUPPORT), true},
		{"wrapped ErrNotSupported", fmt.Errorf("child-sa: install inbound: %w", dataplane.ErrNotSupported), true},
		{"EPERM", syscall.EPERM, false},
		{"EINVAL", syscall.EINVAL, false},
		{"generic error", fmt.Errorf("something else"), false},
		{"string match", fmt.Errorf("protocol not supported"), true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isXFRMUnsupported(tt.err)
			if got != tt.want {
				t.Errorf("isXFRMUnsupported(%v) = %v, want %v", tt.err, got, tt.want)
			}
		})
	}
}

type mockDP struct {
	sas      []dataplane.SAParams
	policies []dataplane.SPParams
	removed  []uint32
}

func (m *mockDP) RequiresForwardPolicy() bool     { return false }
func (m *mockDP) RequiresPolicyInterface() bool   { return false }
func (m *mockDP) SetPolicyInterface(string) error { return nil }

func (m *mockDP) InstallSA(p dataplane.SAParams) error {
	m.sas = append(m.sas, p)
	return nil
}

func (m *mockDP) RemoveSA(spi uint32, _ net.IP, _ uint8) error {
	m.removed = append(m.removed, spi)
	return nil
}

func (m *mockDP) InstallPolicy(p dataplane.SPParams) error {
	m.policies = append(m.policies, p)
	return nil
}

func (m *mockDP) RemovePolicy(_, _ *net.IPNet, _ dataplane.SADir) error { return nil }
func (m *mockDP) RemovePolicyParams(_ dataplane.SPParams) error         { return nil }
func (m *mockDP) ListSAs(_ uint32) ([]dataplane.SAInfo, error)          { return nil, nil }
func (m *mockDP) ListPolicies() ([]dataplane.PolicyInfo, error)         { return nil, nil }
func (m *mockDP) Close() error                                          { return nil }

// testPeerESPSPI is the ESP SPI the fixture peer allocated, as SAr2 or SAi2 records it.
// createFirstChildSA refuses an SA that holds no peer SPI, because the outbound SPI is
// the peer's number and RFC 4303 Section 2.1 reserves 0.
const testPeerESPSPI = 0x0000c0de

func testSA() *SA {
	return &SA{
		PeerName:         "test-peer",
		ChildOutboundSPI: testPeerESPSPI,
		LocalNonce:       make([]byte, 32),
		RemoteNonce:      make([]byte, 32),
		Proposal: crypto.IKEProposal{
			PRF: crypto.PRFTransform{ID: crypto.PRF_HMAC_SHA2_256, KeyLength: 32, OutputLength: 32},
		},
		SKKeys: &crypto.SKKeys{
			SK_d: make([]byte, 32),
		},
		PeerCfg: ipsec.SiteToSitePeer{
			RemoteAddress: "10.0.0.2",
		},
	}
}

// testESPGroup is the fixture ESP group of the engine tests. Its pfs setting is written
// out because ipsec.PFSEnable is the zero value of ipsec.PFSMode: a literal that named no
// pfs would enable Perfect Forward Secrecy, and a Child SA rekey with it enabled runs a
// Diffie-Hellman exchange (childRekeyDHGroup, rekey.go). Every test that shares this
// fixture judges the non-PFS rekey, so the fixture states that premise.
// pfsESPGroup (rfc7296_child_rekey_pfs_test.go) is the fixture for the other setting.
func testESPGroup() ipsec.ESPGroup {
	return ipsec.ESPGroup{
		Name:     "esp-default",
		Lifetime: 3600,
		PFS:      ipsec.PFSDisable,
		Proposals: []ipsec.ESPProposal{{
			Number:     1,
			Encryption: ipsec.EncryptionAES256,
			Hash:       ipsec.HashSHA256,
		}},
	}
}

func TestChildSAKeyDerivation(t *testing.T) {
	sa := testSA()
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, dp, log)
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	if child.Keys == nil {
		t.Fatal("child SA keys are nil")
	}
	if len(child.Keys.EncryptKeyI) == 0 {
		t.Error("initiator encrypt key is empty")
	}
	if len(child.Keys.EncryptKeyR) == 0 {
		t.Error("responder encrypt key is empty")
	}
	if len(child.Keys.IntegKeyI) == 0 {
		t.Error("initiator integrity key is empty")
	}
	if len(child.Keys.IntegKeyR) == 0 {
		t.Error("responder integrity key is empty")
	}
	child.Clear()
}

func TestChildSAInstallsInDataplane(t *testing.T) {
	sa := testSA()
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 42, dp, log)
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}

	// RFC requirement: RFC4301-4.5-1 positive -- automated (IKE) keying: createFirstChildSA
	// derives ESP KEYMAT from the negotiated IKE SA and installs both Child SAs with no
	// manual key (the manual-keying half is TestIPsecInstallOnInterfaceUp, RFC 4552).
	if len(dp.sas) != 2 {
		t.Fatalf("installed SAs = %d, want 2 (inbound + outbound)", len(dp.sas))
	}
	// RFC requirement: RFC4301-4.4.1-1 positive -- the install populates the SPD: two PROTECT
	// policies (inbound + outbound) are captured for the SA pair (child.go:276,:290).
	if len(dp.policies) != 2 {
		t.Fatalf("installed policies = %d, want 2 (in + out)", len(dp.policies))
	}

	inbound := dp.sas[0]
	if inbound.SPI != child.InboundSPI {
		t.Errorf("inbound SPI = %d, want %d", inbound.SPI, child.InboundSPI)
	}
	if inbound.IfID != 42 {
		t.Errorf("inbound IfID = %d, want 42", inbound.IfID)
	}

	outbound := dp.sas[1]
	if outbound.SPI != child.OutboundSPI {
		t.Errorf("outbound SPI = %d, want %d", outbound.SPI, child.OutboundSPI)
	}

	// RFC requirement: RFC4301-4.1-1 positive -- Ze supports both IPsec modes; this asserts the
	// tunnel-mode half (the transport-mode half is TestIPsecSAIsWildcardWithOSPFSelector).
	// RFC requirement: RFC4301-4.1-3 positive -- an SA to a peer is instantiated in tunnel mode:
	// each installed Child SA carries Mode == modeTunnel (child.go:224,:253).
	// RFC requirement: RFC4301-4.1-4 positive -- the inbound and outbound SA of one IKE-keyed
	// pair use the SAME mode (both modeTunnel), never a transport/tunnel mix.
	for _, s := range []struct {
		label string
		p     dataplane.SAParams
	}{{"inbound", inbound}, {"outbound", outbound}} {
		if s.p.Mode != modeTunnel {
			t.Errorf("%s SA mode = %d, want modeTunnel (%d)", s.label, s.p.Mode, modeTunnel)
		}
	}

	// RFC requirement: RFC4301-4.1-2 positive -- a security gateway supports tunnel mode: the
	// Child SA install emits tunnel-mode PROTECT policies alongside the tunnel-mode SAs
	// (child.go:281,:295).
	// RFC requirement: RFC3948-1-1 positive -- an IPsec tunnel mode client supports tunnel
	// mode: the same install programs the SA pair and both policies in tunnel mode, which is
	// what a peer behind a NAT needs to carry inner traffic over UDP-encapsulated ESP.
	for i, p := range dp.policies {
		if p.Mode != modeTunnel {
			t.Errorf("policy[%d] mode = %d, want modeTunnel (%d)", i, p.Mode, modeTunnel)
		}
	}
}

func TestChildSARemoval(t *testing.T) {
	sa := testSA()
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, dp, log)
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}

	removeChildSA(child, dp, log)
	if len(dp.removed) != 2 {
		t.Errorf("removed SAs = %d, want 2", len(dp.removed))
	}
}

func TestChildSANilDataplane(t *testing.T) {
	sa := testSA()
	log := slogutil.DiscardLogger()

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, nil, log)
	if err != nil {
		t.Fatalf("createFirstChildSA with nil dp: %v", err)
	}
	if child == nil {
		t.Fatal("child SA is nil")
	}
}

func TestChildSANoESPProposals(t *testing.T) {
	sa := testSA()
	log := slogutil.DiscardLogger()

	_, err := createFirstChildSA(sa, ipsec.ESPGroup{}, "10.0.0.1", "10.0.0.2", 1, nil, log)
	if err == nil {
		t.Fatal("expected error with empty ESP proposals")
	}
}

func TestChildSANoIKEKeys(t *testing.T) {
	sa := testSA()
	sa.SKKeys = nil
	log := slogutil.DiscardLogger()

	_, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, nil, log)
	if err == nil {
		t.Fatal("expected error with nil SK keys")
	}
}

// RFC requirement: RFC3948-2.1-1 positive -- GenerateESPSPI (child.go:77 loops until spi != 0)
// yields a valid, non-zero ESP SPI on every call; 100 generated SPIs are all non-zero and
// near-unique, so a compliant SPI is what the generator produces.
// RFC requirement: RFC4303-2.1-1 positive -- same producer, same evidence: GenerateESPSPI
// (child.go:77-88 loops until spi != 0) always returns a non-zero ESP SPI, so the SPI Ze puts on
// the wire is drawn from the 1..2^32-1 range and the reserved value 0 (RFC 4303 S2.1) is never
// what the generator hands back.
func TestGenerateESPSPI(t *testing.T) {
	seen := make(map[uint32]bool)
	for range 100 {
		spi, err := generateESPSPI()
		if err != nil {
			t.Fatalf("GenerateESPSPI: %v", err)
		}
		// RFC requirement: RFC3948-2.1-1 negative -- the generator NEVER emits the forbidden
		// zero SPI (zero is reserved for the Non-ESP Marker that distinguishes IKE from ESP on
		// port 4500, RFC 3948 S2.1); a produced spi == 0 fails the test.
		// RFC requirement: RFC4303-2.1-1 negative -- the same assertion pins RFC 4303 S2.1: SPI 0
		// MUST NOT appear on the wire, and a generated spi == 0 (the reserved value) fails the
		// test, so the forbidden zero SPI is never produced for an ESP SA.
		if spi == 0 {
			t.Fatal("SPI must not be zero (RFC 4303)")
		}
		seen[spi] = true
	}
	if len(seen) < 90 {
		t.Errorf("too many SPI collisions: %d unique out of 100", len(seen))
	}
}

// VALIDATES: with a NAT detected, both installed states encapsulate ESP in UDP on the
// ports the IKE SA uses: the peer's authenticated IKE port and this node's NAT-T socket
// port. The fixture puts both off 4500, so the constant 4500 cannot pass.
// PREVENTS: ESP sent to port 4500 of a peer whose NAT mapped its IKE to another port.
//
// RFC requirement: RFC7296-2.23-2 positive -- when a NAT is detected, installChildSA sets
// UDPEncap on both Child SA states.
// RFC requirement: RFC3948-2.1-2 positive -- at Child SA creation the UDP-encapsulation
// source and destination ports are the ones IKE uses: inbound sport is the peer's
// authenticated IKE port and dport this node's NAT-T socket port, outbound the reverse.
func TestChildSANATTEncapPorts(t *testing.T) {
	sa := testSA()
	sa.NATDetected = true
	sa.floatToNATTPort()
	localPort := encapPath(t, sa, encapTestPeerPort)
	if localPort == transport.NATTPort || encapTestPeerPort == transport.NATTPort {
		t.Fatalf("fixture ports local=%d peer=%d: both must differ from %d or the assertion cannot tell the IKE SA's ports from the constant",
			localPort, encapTestPeerPort, transport.NATTPort)
	}
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	if _, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, dp, log); err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	if len(dp.sas) != 2 {
		t.Fatalf("installed SAs = %d, want 2 (inbound + outbound)", len(dp.sas))
	}
	for _, dir := range []struct {
		label        string
		p            dataplane.SAParams
		sport, dport uint16
	}{
		{"inbound", dp.sas[0], encapTestPeerPort, localPort},
		{"outbound", dp.sas[1], localPort, encapTestPeerPort},
	} {
		if !dir.p.UDPEncap {
			t.Errorf("%s: UDPEncap = false, want true (RFC 3948 UDP encapsulation on NAT)", dir.label)
		}
		if dir.p.UDPEncapSPort != dir.sport {
			t.Errorf("%s: UDPEncapSPort = %d, want %d (the port IKE uses)", dir.label, dir.p.UDPEncapSPort, dir.sport)
		}
		if dir.p.UDPEncapDPort != dir.dport {
			t.Errorf("%s: UDPEncapDPort = %d, want %d (the port IKE uses)", dir.label, dir.p.UDPEncapDPort, dir.dport)
		}
	}
}

// RFC requirement: RFC4303-3.4.3-1 positive -- the production IKE Child SA path
// installs the inbound ESP SA with a 64-packet anti-replay window, which exceeds the
// RFC 4303 Section 3.4.3 minimum supported window of 32 packets, and the outbound ESP
// SA with none, because the window is the receiver's (RFC 4301 Section 4.4.2.1).
// RFC requirement: RFC4303-3.4.3-4 positive -- the production IKE Child SA path uses
// the preferred 64-packet default from RFC 4303 Section 3.4.3 on the inbound SA.
func TestChildSAReplayWindowDefault(t *testing.T) {
	sa := testSA()
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	if _, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, dp, log); err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	if len(dp.sas) != 2 {
		t.Fatalf("installed SAs = %d, want 2 (inbound + outbound)", len(dp.sas))
	}
	inbound, outbound := dp.sas[0], dp.sas[1]
	if inbound.Dir != dataplane.SADirIn || outbound.Dir != dataplane.SADirOut {
		t.Fatalf("SA directions = %d, %d, want inbound (%d) then outbound (%d)",
			inbound.Dir, outbound.Dir, dataplane.SADirIn, dataplane.SADirOut)
	}
	if inbound.ReplayWin != 64 {
		t.Errorf("inbound SA ReplayWin = %d, want 64 (RFC 4303 Section 3.4.3 preferred default; minimum 32)", inbound.ReplayWin)
	}
	// Linux refuses a window on a state flagged XFRM_SA_DIR_OUT, and the XFRM backend
	// refuses it before the kernel, so a window here fails every Child SA install.
	if outbound.ReplayWin != 0 {
		t.Errorf("outbound SA ReplayWin = %d, want 0: the anti-replay window is the receiver's (RFC 4301 Section 4.4.2.1)", outbound.ReplayWin)
	}
}

// RFC requirement: RFC4303-3.4.3-2 positive -- installChildSA sets ReplayWin on
// the same SAParams that carries either AuthAlgo and AuthKey or an AEAD transform.
// Thus, each replay-protected IKE Child SA also has ESP integrity, as required by
// RFC 4303 Section 3.4.3.
func TestChildSAReplayRequiresIntegrity(t *testing.T) {
	sa := testSA()
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	if _, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, dp, log); err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	if len(dp.sas) != 2 {
		t.Fatalf("installed SAs = %d, want 2 (inbound + outbound)", len(dp.sas))
	}
	sawWindow := false
	for _, s := range []struct {
		label string
		p     dataplane.SAParams
	}{{"inbound", dp.sas[0]}, {"outbound", dp.sas[1]}} {
		if s.p.ReplayWin == 0 {
			continue // anti-replay disabled: the MUST NOT does not apply to this SA
		}
		sawWindow = true
		hasIntegrity := s.p.IsAEAD || (s.p.AuthAlgo != "" && len(s.p.AuthKey) > 0)
		if !hasIntegrity {
			t.Errorf("%s SA has ReplayWin=%d but no ESP integrity (AuthAlgo=%q AuthKey=%dB AEAD=%v); "+
				"anti-replay MUST NOT be enabled without ESP integrity (RFC 4303 S3.4.3)",
				s.label, s.p.ReplayWin, s.p.AuthAlgo, len(s.p.AuthKey), s.p.IsAEAD)
		}
	}
	if !sawWindow {
		t.Fatal("no installed ESP SA carried an anti-replay window; the requirement was not exercised")
	}
}

// TestNarrowTS tested narrowTS, a function with NO non-test caller, which
// this change deletes (ai/rules/no-layering.md: delete X before implementing Y). Its
// RFC4301-4.4.2-1 tag claimed the narrowed result reached a Child SA install; no
// production path ever called it, so the tag proved nothing. The obligation is re-bound
// in the SAME change to TestNarrowedSelectorsReachTheInstalledPolicy (ts_narrow_test.go),
// which drives the narrowing engine the responder calls and then asserts the installed
// inbound policy carries its result. Coverage moves onto a live path rather than dropping.

// TestChildSAInboundPolicyUsesNegotiatedTS asserts the inbound SPD/SAD entry is populated
// with the Child SA's negotiated traffic selectors, not the raw tunnel endpoints.
func TestChildSAInboundPolicyUsesNegotiatedTS(t *testing.T) {
	sa := testSA()
	sa.IsInitiator = true
	sa.NegotiatedTSi = &net.IPNet{IP: net.ParseIP("10.1.0.0").To4(), Mask: net.CIDRMask(16, 32)}
	sa.NegotiatedTSr = &net.IPNet{IP: net.ParseIP("10.2.0.0").To4(), Mask: net.CIDRMask(16, 32)}
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 7, dp, log)
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}

	// As initiator, TSi is local and TSr is remote (child.go:155-164), so the negotiated
	// selectors override the raw /32 tunnel endpoints on the Child SA.
	if child.TSLocal.String() != sa.NegotiatedTSi.String() {
		t.Errorf("child TSLocal = %v, want negotiated TSi %v", child.TSLocal, sa.NegotiatedTSi)
	}
	if child.TSRemote.String() != sa.NegotiatedTSr.String() {
		t.Errorf("child TSRemote = %v, want negotiated TSr %v", child.TSRemote, sa.NegotiatedTSr)
	}
	if len(dp.policies) != 2 {
		t.Fatalf("installed policies = %d, want 2 (in + out)", len(dp.policies))
	}

	// RFC requirement: RFC4301-4.4.2-1 positive -- the inbound SAD/SPD entry is populated with
	// the negotiated traffic selectors: the inbound policy (Dir=In) carries Src == negotiated
	// TSr and Dst == negotiated TSi (child.go:276-288 over the narrowed TS from :155-164).
	// RFC requirement: RFC3948-3.1.1-1 positive -- the tunnel mode decapsulation NAT procedure
	// checks the inner source address against the policy defined for the peer. The check runs
	// in the kernel, and the source address space it checks against is this Src selector, so
	// an inner packet from outside the negotiated TSr is dropped rather than accepted from a
	// peer whose outer address a NAT rewrote.
	inPol := dp.policies[0]
	if inPol.Dir != dataplane.SADirIn {
		t.Fatalf("policies[0] Dir = %d, want inbound (%d)", inPol.Dir, dataplane.SADirIn)
	}
	if inPol.Src.String() != sa.NegotiatedTSr.String() {
		t.Errorf("inbound policy Src = %v, want negotiated TSr %v", inPol.Src, sa.NegotiatedTSr)
	}
	if inPol.Dst.String() != sa.NegotiatedTSi.String() {
		t.Errorf("inbound policy Dst = %v, want negotiated TSi %v", inPol.Dst, sa.NegotiatedTSi)
	}
	child.Clear()
}

func TestDeleteNotification(t *testing.T) {
	sa := testSA()
	dp := &mockDP{}
	log := slogutil.DiscardLogger()

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 1, dp, log)
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}

	inSPI := child.InboundSPI
	outSPI := child.OutboundSPI

	removeChildSA(child, dp, log)

	found := map[uint32]bool{inSPI: false, outSPI: false}
	for _, spi := range dp.removed {
		found[spi] = true
	}
	if !found[inSPI] {
		t.Error("inbound SPI not removed")
	}
	if !found[outSPI] {
		t.Error("outbound SPI not removed")
	}
}

// RFC requirement: RFC3948-1-1 positive -- "IPsec tunnel mode clients MUST support tunnel
// mode" (RFC 3948 Section 1). A Child SA that negotiated no transport mode installs in
// TUNNEL mode on the ChildSA, on both dataplane states and on both policies, and each
// policy carries the tunnel endpoints the outer IP header needs
// (child.go:302-304, childPolicies).
func TestTunnelModeIsTheChildSADefault(t *testing.T) {
	sa := testSA()
	sa.IsInitiator = true
	sa.PeerCfg.Mode = dataplane.ModeTunnel

	dp := &mockDP{}
	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", 11, dp, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	defer child.Clear()

	if child.Mode != modeTunnel {
		t.Fatalf("child mode = %d, want tunnel (%d)", child.Mode, modeTunnel)
	}
	if len(dp.sas) != 2 {
		t.Fatalf("installed SAs = %d, want 2; the sweep below would assert nothing", len(dp.sas))
	}
	if len(dp.policies) != 2 {
		t.Fatalf("installed policies = %d, want 2; the sweep below would assert nothing", len(dp.policies))
	}
	for i, s := range dp.sas {
		if s.Mode != modeTunnel {
			t.Errorf("SA[%d] mode = %d, want tunnel (%d)", i, s.Mode, modeTunnel)
		}
	}
	for i, p := range dp.policies {
		if p.Mode != modeTunnel {
			t.Errorf("policy[%d] mode = %d, want tunnel (%d)", i, p.Mode, modeTunnel)
		}
		if len(p.TunnelSrc) == 0 || len(p.TunnelDst) == 0 {
			t.Errorf("tunnel policy[%d] carries no tunnel endpoints src=%v dst=%v; tunnel mode encapsulates under an outer header and the kernel resolves the policy through those addresses",
				i, p.TunnelSrc, p.TunnelDst)
		}
	}

	// RFC requirement: RFC3948-1-1 negative -- the peer cannot talk Ze out of tunnel mode.
	// A peer that asks for USE_TRANSPORT_MODE while the operator configured tunnel leaves
	// UseTransportMode false: the request goes through the production responder,
	// handleAuthRequest, which stores decideResponderTransportMode's answer
	// (transport_mode.go). The Child SA built from that responder SA still installs in
	// tunnel mode with its endpoints, so tunnel-mode support is not conditional on what
	// the peer requested.
	//
	// The control: the same request to a transport-configured peer is accepted, so the
	// responder stores its decision and a false below is a decline, not a missing store.
	if accepted, _ := transportRequestAuth(t, dataplane.ModeTransport); !accepted.UseTransportMode {
		t.Fatal("setup: a transport-mode request to a transport-mode peer left UseTransportMode false; the decline below would prove nothing")
	}
	peerAsks, _ := transportRequestAuth(t, dataplane.ModeTunnel)
	if peerAsks.UseTransportMode {
		t.Fatal("a transport-mode request was accepted against a tunnel-mode configuration; the negative below would assert nothing")
	}

	declined := &mockDP{}
	child2, err := createFirstChildSA(peerAsks, testESPGroup(), "10.0.0.1", "10.0.0.2", 12, declined, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("createFirstChildSA after a declined transport request: %v", err)
	}
	defer child2.Clear()

	if child2.Mode != modeTunnel {
		t.Errorf("child mode after a declined transport-mode request = %d, want tunnel (%d)", child2.Mode, modeTunnel)
	}
	for i, p := range declined.policies {
		if p.Mode != modeTunnel || len(p.TunnelSrc) == 0 || len(p.TunnelDst) == 0 {
			t.Errorf("policy[%d] after a declined transport-mode request: mode=%d src=%v dst=%v, want tunnel (%d) with both endpoints",
				i, p.Mode, p.TunnelSrc, p.TunnelDst, modeTunnel)
		}
	}
}

// TestNarrowedChildInstallsOnlyTheNegotiatedFamily installs the first Child SA of an
// initiator that proposed IPv4 0.0.0.0/0 and IPv6 ::/0 and was answered with the IPv6
// pair alone, bound to an xfrm interface with if_id 7, over IPv4 tunnel endpoints.
//
// VALIDATES: A-2 and AC-3: the install programs one ::/0 === ::/0 policy for each
// direction, every one with the if_id and an IPv4 template, beside the two IPv4-addressed
// states; nothing of the IPv4 half of the proposal reaches the dataplane.
// PREVENTS: R-3: an IPv4 policy on the if_id would pull the CPE's IPv4 traffic into vti0,
// where no SA carries it.
func TestNarrowedChildInstallsOnlyTheNegotiatedFamily(t *testing.T) {
	sa := testSA()
	sa.IsInitiator = true
	sa.ProposedChildPairs = []tsPair{
		{I: sel(t, "0.0.0.0/0"), R: sel(t, "0.0.0.0/0")},
		{I: sel(t, "::/0"), R: sel(t, "::/0")},
	}
	sa.NegotiatedPairs = []tsPair{{I: sel(t, "::/0"), R: sel(t, "::/0")}}
	sa.NegotiatedTSi = sa.NegotiatedPairs[0].I.Net
	sa.NegotiatedTSr = sa.NegotiatedPairs[0].R.Net
	dp := &mockDP{}

	child, err := createFirstChildSA(sa, testESPGroup(), "10.0.0.1", "10.0.0.2", dualFamilyVTIIfID, dp, slogutil.DiscardLogger())
	if err != nil {
		t.Fatalf("createFirstChildSA: %v", err)
	}
	t.Cleanup(child.Clear)

	requireOuterIPv4States(t, dp.sas)
	requireIPv6PoliciesOnly(t, dp.policies, []dataplane.SADir{dataplane.SADirIn, dataplane.SADirOut})
}
