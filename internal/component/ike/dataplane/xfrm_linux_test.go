// VALIDATES: the XFRM translation helpers — xfrmPolicyFromParams maps SPParams
// onto a netlink.XfrmPolicy (direction offset, upper-proto and interface
// selectors, and the single transform template), and the algorithm-name mappers
// (xfrmEncName / xfrmAEADName / xfrmAuthName) return the kernel transform names
// and truncation lengths, and refuse a word no table holds.
// PREVENTS: an install/delete selector mismatch (kernel identifies a policy by
// its whole selector) or a wrong cipher/auth transform string reaching the kernel.

//go:build linux

package dataplane

import (
	"errors"
	"net"
	"reflect"
	"strings"
	"testing"

	"github.com/vishvananda/netlink"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/test/userns"
)

func TestXfrmPolicyFromParams(t *testing.T) {
	_, src, _ := net.ParseCIDR("192.0.2.0/24")
	_, dst, _ := net.ParseCIDR("198.51.100.0/24")

	// A tunnel-mode policy MUST name its tunnel endpoints. This test formerly built
	// one without them and accepted the result. It asserted the defect. The template
	// reached the kernel as 0.0.0.0 and matched no state.
	tunSrc := net.ParseIP("172.28.0.2")
	tunDst := net.ParseIP("172.28.0.3")

	p := SPParams{
		Src:        src,
		Dst:        dst,
		Dir:        SADirOut, // 2
		Proto:      50,       // ESP
		Mode:       ModeTunnel,
		IfID:       5,
		ReqID:      100,
		UpperProto: 89, // OSPF
		IfIndex:    3,
		TunnelSrc:  tunSrc,
		TunnelDst:  tunDst,
	}

	pol, err := xfrmPolicyFromParams(p)
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams: %v", err)
	}
	if pol.Src != src || pol.Dst != dst {
		t.Errorf("Src/Dst not threaded through: %v/%v", pol.Src, pol.Dst)
	}
	if int(pol.Dir) != int(p.Dir)-1 {
		t.Errorf("Dir = %d, want %d (p.Dir-1)", int(pol.Dir), int(p.Dir)-1)
	}
	if pol.Proto != netlink.Proto(89) {
		t.Errorf("Proto = %d, want 89 (upper-proto selector)", pol.Proto)
	}
	if pol.Ifindex != 3 {
		t.Errorf("Ifindex = %d, want 3", pol.Ifindex)
	}
	if pol.Ifid != 5 {
		t.Errorf("Ifid = %d, want 5", pol.Ifid)
	}
	if len(pol.Tmpls) != 1 {
		t.Fatalf("Tmpls len = %d, want 1", len(pol.Tmpls))
	}
	tmpl := pol.Tmpls[0]
	// The template mode MUST be the kernel number, not the Ze constant. ModeTunnel
	// is 2 in Ze's vocabulary and XFRM_MODE_TUNNEL is 1 on the wire. Asserting the
	// Ze value here is what let the off-by-one reach the kernel unnoticed.
	if tmpl.Proto != netlink.Proto(50) || tmpl.Mode != netlink.XFRM_MODE_TUNNEL || tmpl.Reqid != 100 {
		t.Errorf("Tmpl = proto %d mode %d reqid %d, want 50/%d/100",
			tmpl.Proto, tmpl.Mode, tmpl.Reqid, netlink.XFRM_MODE_TUNNEL)
	}
	if !tmpl.Src.Equal(tunSrc) || !tmpl.Dst.Equal(tunDst) {
		t.Errorf("Tmpl endpoints = %v/%v, want %v/%v", tmpl.Src, tmpl.Dst, tunSrc, tunDst)
	}
}

// VALIDATES: a tunnel-mode policy template carries the tunnel endpoints, the outer
// IP header addresses of the encapsulated packet (RFC 4301 Section 4.4.1.2). The
// kernel resolves a policy to a state through these addresses.
// PREVENTS: the silent 0.0.0.0 template. It resolves to no state, so the policy
// protects nothing, no packet enters the tunnel, and the SA byte counters stay 0.
func TestXfrmPolicyTunnelEndpoints(t *testing.T) {
	_, selLocal, _ := net.ParseCIDR("192.0.2.0/24")
	_, selRemote, _ := net.ParseCIDR("198.51.100.0/24")
	local := net.ParseIP("172.28.0.2")
	remote := net.ParseIP("172.28.0.3")

	pol, err := xfrmPolicyFromParams(SPParams{
		Src:       selLocal,
		Dst:       selRemote,
		Dir:       SADirOut,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		ReqID:     1,
		TunnelSrc: local,
		TunnelDst: remote,
	})
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams: %v", err)
	}
	tmpl := pol.Tmpls[0]
	if !tmpl.Src.Equal(local) {
		t.Errorf("Tmpl.Src = %v, want %v (tunnel endpoint, not 0.0.0.0)", tmpl.Src, local)
	}
	if !tmpl.Dst.Equal(remote) {
		t.Errorf("Tmpl.Dst = %v, want %v (tunnel endpoint, not 0.0.0.0)", tmpl.Dst, remote)
	}
	// The endpoints are the outer addresses. The selector stays the inner traffic.
	if tmpl.Src.Equal(selLocal.IP) || tmpl.Dst.Equal(selRemote.IP) {
		t.Errorf("template carries the selector %v/%v, want the tunnel endpoints",
			selLocal.IP, selRemote.IP)
	}
	if pol.Src != selLocal || pol.Dst != selRemote {
		t.Errorf("selector = %v/%v, want %v/%v", pol.Src, pol.Dst, selLocal, selRemote)
	}
}

// VALIDATES: xfrmPolicyFromParams translates each Ze mode to the kernel XFRM mode
// number, and rejects a mode it does not know instead of defaulting.
// PREVENTS: a policy template whose mode disagrees with the state it resolves to,
// and the zero-value trap where an unset Mode field reaches the kernel as a valid
// XFRM_MODE_TRANSPORT.
func TestXfrmPolicyFromParamsMode(t *testing.T) {
	_, src, _ := net.ParseCIDR("192.0.2.0/24")
	_, dst, _ := net.ParseCIDR("198.51.100.0/24")

	for _, tc := range []struct {
		name    string
		mode    uint8
		want    netlink.Mode
		wantErr bool
	}{
		{"transport", ModeTransport, netlink.XFRM_MODE_TRANSPORT, false},
		{"tunnel", ModeTunnel, netlink.XFRM_MODE_TUNNEL, false},
		{"unset zero value", 0, 0, true},
		{"kernel routeoptimization leaking through", 3, 0, true},
		{"out of range", 255, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := SPParams{
				Src: src, Dst: dst, Dir: SADirOut, Proto: 50, Mode: tc.mode, ReqID: 1,
			}
			// Only tunnel mode carries endpoints. RFC 4301 Section 4.4.1.2 leaves a
			// transport-mode template's addresses unused, and the guard rejects them.
			if tc.mode == ModeTunnel {
				p.TunnelSrc = net.ParseIP("172.28.0.2")
				p.TunnelDst = net.ParseIP("172.28.0.3")
			}
			pol, err := xfrmPolicyFromParams(p)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("mode %d accepted, want rejection", tc.mode)
				}
				return
			}
			if err != nil {
				t.Fatalf("mode %d: %v", tc.mode, err)
			}
			if pol.Tmpls[0].Mode != tc.want {
				t.Errorf("mode %d -> kernel %d, want %d", tc.mode, pol.Tmpls[0].Mode, tc.want)
			}
		})
	}
}

// VALIDATES: InstallSA refuses an SA whose mode it cannot translate, before it
// reaches the kernel.
// PREVENTS: a silent install in the wrong IPsec mode.
func TestXFRMInstallSARejectsUnknownMode(t *testing.T) {
	b := &xfrmBackend{}
	err := b.InstallSA(SAParams{
		SPI:   0x1000,
		Src:   net.ParseIP("192.0.2.1"),
		Dst:   net.ParseIP("198.51.100.1"),
		Proto: ProtoESP,
		Mode:  0, // unset
	})
	if err == nil {
		t.Fatal("InstallSA accepted an unset mode, want rejection")
	}
}

// VALIDATES: InstallSA refuses a UDP-encapsulated SA with IPv6 outer addresses that asks
// to receive both ESP wire forms, with the operator error that names the gap and the
// IPv4 fix, and installs nothing: no state reaches the kernel, and the ESP form receiver
// watches no SPI and opens neither its socket nor ze-espform.
// PREVENTS: an IPv6 dual-form SA installed anyway, which would receive one ESP form and
// drop the other (RFC 7296 Section 2.23), while the receiver, which serves IPv4 only,
// stays silent.
// METHOD: run in the test's own user and network namespace, where the test is root, so
// a state the refusal failed to stop would really be added, and the SAD dump of that
// namespace proves none was. The host's SAD is never reachable from the test.
func TestXFRMInstallSARefusesIPv6DualFormSA(t *testing.T) {
	if !userns.Enter(t) {
		return
	}
	const spi = 0x2000
	b := &xfrmBackend{espForms: newESPFormReceiver(slogutil.DiscardLogger())}
	t.Cleanup(func() {
		if err := b.espForms.Close(); err != nil {
			t.Errorf("close the ESP form receiver: %v", err)
		}
	})

	err := b.InstallSA(SAParams{
		SPI:                spi,
		Src:                net.ParseIP("2001:db8::1"),
		Dst:                net.ParseIP("2001:db8::2"),
		Proto:              ProtoESP,
		Mode:               ModeTunnel,
		EncAlgo:            "aes256",
		EncKey:             make([]byte, 32),
		AuthAlgo:           "sha256",
		AuthKey:            make([]byte, 32),
		UDPEncap:           true,
		UDPEncapSPort:      4500,
		UDPEncapDPort:      4500,
		AcceptBothESPForms: true,
	})
	refusal, isOperErr := errors.AsType[*opererr.Error](err)
	if !isOperErr {
		t.Fatalf("InstallSA answered %v, want the operator error refusing an IPv6 dual-form SA", err)
	}
	if want := "asks to receive both ESP wire forms over IPv6"; !strings.Contains(refusal.Problem(), want) {
		t.Errorf("refusal problem %q, want it to contain %q", refusal.Problem(), want)
	}
	if want := "Ze has no IPv6 IKE transport yet"; !strings.Contains(refusal.Why(), want) {
		t.Errorf("refusal reason %q, want it to contain %q", refusal.Why(), want)
	}
	if want := "remote-address <IPv4 address>"; !strings.Contains(refusal.Fix(), want) {
		t.Errorf("refusal fix %q, want it to contain %q", refusal.Fix(), want)
	}

	states, err := netlink.XfrmStateList(netlink.FAMILY_ALL)
	if err != nil {
		t.Fatalf("dump the namespace's SAD: %v", err)
	}
	if len(states) != 0 {
		t.Errorf("the refused install left %d state(s) in the SAD, first spi=%#x, want none", len(states), states[0].Spi)
	}
	if b.espForms.reg.watching(spi) {
		t.Errorf("the refused SPI %#x is watched by the ESP form receiver, want it unknown", spi)
	}
	if b.espForms.running() {
		t.Error("the ESP form receiver opened its socket and device for a refused SA")
	}
	espFormWantNoTUN(t, "the refused install")
}

// TestXfrmEncName proves each cipher word maps to its kernel transform and that a word
// no table holds is refused rather than installed as AES-CBC.
func TestXfrmEncName(t *testing.T) {
	for _, tc := range []struct{ algo, want string }{
		{"aes128", "cbc(aes)"},
		{"aes256", "cbc(aes)"},
		{"3des", "cbc(des3_ede)"},
		{"null", "ecb(cipher_null)"},
	} {
		got, err := xfrmEncName(tc.algo)
		if err != nil {
			t.Fatalf("xfrmEncName(%q): %v", tc.algo, err)
		}
		if got != tc.want {
			t.Errorf("xfrmEncName(%q) = %q, want %q", tc.algo, got, tc.want)
		}
	}
	if _, err := xfrmEncName("unknown"); !errors.Is(err, ErrNotSupported) {
		t.Errorf("xfrmEncName(unknown) err = %v, want ErrNotSupported: an unknown cipher installed as AES-CBC encrypts with a cipher the peer did not negotiate", err)
	}
}

// TestXfrmAEADName proves each combined-mode word maps to its kernel transform, and
// that a word no table holds is refused rather than installed as AES-GCM.
func TestXfrmAEADName(t *testing.T) {
	for _, tc := range []struct{ algo, want string }{
		{"aes128gcm", "rfc4106(gcm(aes))"},
		{"aes256gcm", "rfc4106(gcm(aes))"},
		{"chacha20poly1305", "rfc7539esp(chacha20,poly1305)"},
	} {
		got, err := xfrmAEADName(tc.algo)
		if err != nil {
			t.Fatalf("xfrmAEADName(%q): %v", tc.algo, err)
		}
		if got != tc.want {
			t.Errorf("xfrmAEADName(%q) = %q, want %q", tc.algo, got, tc.want)
		}
	}
	if _, err := xfrmAEADName("unknown"); !errors.Is(err, ErrNotSupported) {
		t.Errorf("xfrmAEADName(unknown) err = %v, want ErrNotSupported", err)
	}
}

// TestXfrmAuthName proves each integrity word maps to its kernel transform and ICV
// length, and that a word no table holds is refused rather than installed as SHA-256.
func TestXfrmAuthName(t *testing.T) {
	for _, tc := range []struct {
		algo string
		want xfrmAuthTransform
	}{
		{"sha256", xfrmAuthTransform{name: "hmac(sha256)", truncLen: 128}},
		{"sha384", xfrmAuthTransform{name: "hmac(sha384)", truncLen: 192}},
		{"sha512", xfrmAuthTransform{name: "hmac(sha512)", truncLen: 256}},
		{"sha1", xfrmAuthTransform{name: "hmac(sha1)", truncLen: 96}},
	} {
		got, err := xfrmAuthName(tc.algo)
		if err != nil {
			t.Fatalf("xfrmAuthName(%q): %v", tc.algo, err)
		}
		if got != tc.want {
			t.Errorf("xfrmAuthName(%q) = %+v, want %+v", tc.algo, got, tc.want)
		}
	}
	if _, err := xfrmAuthName("unknown"); !errors.Is(err, ErrNotSupported) {
		t.Errorf("xfrmAuthName(unknown) err = %v, want ErrNotSupported", err)
	}
}

// TestXFRMStateRefusesUnknownAlgorithm drives the refusal through the entry point the
// SA install uses, so the guard is proven where the kernel would have been reached
// (ai/rules/evidence.md).
func TestXFRMStateRefusesUnknownAlgorithm(t *testing.T) {
	base := SAParams{
		SPI:      0x1000,
		Src:      net.ParseIP("192.0.2.1"),
		Dst:      net.ParseIP("198.51.100.1"),
		Proto:    ProtoESP,
		Mode:     ModeTunnel,
		EncAlgo:  "aes256",
		AuthAlgo: "sha256",
	}
	cases := []struct {
		what string
		p    SAParams
	}{
		{what: "an unknown cipher", p: func() SAParams { p := base; p.EncAlgo = "unknown"; return p }()},
		{what: "an unknown integrity algorithm", p: func() SAParams { p := base; p.AuthAlgo = "unknown"; return p }()},
		{what: "an unknown AEAD cipher", p: func() SAParams { p := base; p.EncAlgo = "unknown"; p.IsAEAD = true; return p }()},
	}
	for _, tc := range cases {
		if _, err := xfrmStateFromParams(tc.p); !errors.Is(err, ErrNotSupported) {
			t.Errorf("%s: xfrmStateFromParams err = %v, want ErrNotSupported", tc.what, err)
		}
	}
	if _, err := xfrmStateFromParams(base); err != nil {
		t.Errorf("the known pair: xfrmStateFromParams err = %v, want a state", err)
	}
}

// TestXFRMStateFlagsForTunnelWithoutSelector proves the builder asks for
// XFRM_STATE_AF_UNSPEC exactly where the kernel would otherwise narrow the state
// to the outer family: tunnel mode with no selector. Transport mode, and any state
// that hands an explicit selector (the OSPF RFC 4552 installer, a transport-mode
// IKE Child SA), keep the selector they give and carry no flag.
// METHOD: build the netlink library state for each mode and selector combination and read
// the field the vendored writer turns into xfrm_usersa_info.flags. The kernel side
// is TestXFRMTunnelStateIsInstalledAFUnspec.
func TestXFRMStateFlagsForTunnelWithoutSelector(t *testing.T) {
	sel := &SASelector{
		Src: &net.IPNet{IP: net.ParseIP("192.0.2.1").To4(), Mask: net.CIDRMask(32, 32)},
		Dst: &net.IPNet{IP: net.ParseIP("198.51.100.1").To4(), Mask: net.CIDRMask(32, 32)},
	}
	cases := []struct {
		what   string
		mode   uint8
		sel    *SASelector
		unspec bool
	}{
		{what: "tunnel mode with no selector", mode: ModeTunnel, sel: nil, unspec: true},
		{what: "tunnel mode with an explicit selector", mode: ModeTunnel, sel: sel, unspec: false},
		{what: "transport mode with an explicit selector", mode: ModeTransport, sel: sel, unspec: false},
		{what: "transport mode with no selector", mode: ModeTransport, sel: nil, unspec: false},
	}
	for _, tc := range cases {
		state, err := xfrmStateFromParams(SAParams{
			SPI: 0x2000, Src: net.ParseIP("192.0.2.1"), Dst: net.ParseIP("198.51.100.1"),
			Proto: ProtoESP, Mode: tc.mode, Sel: tc.sel,
			EncAlgo: "aes256", EncKey: make([]byte, 32),
			AuthAlgo: "sha256", AuthKey: make([]byte, 32),
		})
		if err != nil {
			t.Fatalf("%s: xfrmStateFromParams: %v", tc.what, err)
		}
		if state.AFUnspec != tc.unspec {
			t.Errorf("%s: AFUnspec = %t, want %t", tc.what, state.AFUnspec, tc.unspec)
		}
		if (tc.sel == nil) != (state.Selector == nil) {
			t.Errorf("%s: selector present = %t, want %t; the flag must not replace or invent a selector",
				tc.what, state.Selector != nil, tc.sel != nil)
		}
	}
}

// VALIDATES: spec-ipsec-vpp-policy-interface AC-2 on Linux -- xfrmPolicyFromParams
// produces byte-identical netlink.XfrmPolicy structs with Ifindex == 0 for Child SA
// and operator SPD entries before and after SetPolicyInterface, while preserving
// non-zero kernel Ifindex values for OSPF RFC 4552 and xfrmInterfaceExemptions.
func TestXFRMPolicyFromParamsKeepsInterfaceIndexZero(t *testing.T) {
	_, localNet, _ := net.ParseCIDR("192.0.2.0/24")
	_, remoteNet, _ := net.ParseCIDR("198.51.100.0/24")

	childParams := SPParams{
		Src: localNet, Dst: remoteNet, Dir: SADirOut, Proto: ProtoESP,
		Mode: ModeTunnel, ReqID: 1, Action: SPActionProtect, Priority: PriorityChildSA,
		TunnelSrc: net.ParseIP("192.0.2.1"), TunnelDst: net.ParseIP("198.51.100.1"),
	}
	operatorParams := SPParams{
		Src: localNet, Dst: remoteNet, Dir: SADirIn, Action: SPActionDiscard,
		Role: PolicyRoleOperator, Priority: 100,
	}

	beforeChild, err := xfrmPolicyFromParams(childParams)
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams(child) before SetPolicyInterface: %v", err)
	}
	beforeOperator, err := xfrmPolicyFromParams(operatorParams)
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams(operator) before SetPolicyInterface: %v", err)
	}

	b := &xfrmBackend{}
	if err := b.SetPolicyInterface("wan0"); err != nil {
		t.Fatalf("xfrmBackend.SetPolicyInterface(wan0): %v", err)
	}

	afterChild, err := xfrmPolicyFromParams(childParams)
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams(child) after SetPolicyInterface: %v", err)
	}
	afterOperator, err := xfrmPolicyFromParams(operatorParams)
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams(operator) after SetPolicyInterface: %v", err)
	}

	if afterChild.Ifindex != 0 || !reflect.DeepEqual(beforeChild, afterChild) {
		t.Errorf("Child SA XFRM policy changed or non-zero Ifindex: before=%+v after=%+v", beforeChild, afterChild)
	}
	if afterOperator.Ifindex != 0 || !reflect.DeepEqual(beforeOperator, afterOperator) {
		t.Errorf("operator XFRM policy changed or non-zero Ifindex: before=%+v after=%+v", beforeOperator, afterOperator)
	}

	ospfPol, err := xfrmPolicyFromParams(SPParams{
		Src: localNet, Dst: remoteNet, Dir: SADirOut, Proto: ProtoESP,
		Mode: ModeTransport, ReqID: 100, UpperProto: 89, IfIndex: 7,
	})
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams(ospf): %v", err)
	}
	if ospfPol.Ifindex != 7 {
		t.Errorf("OSPF XFRM policy Ifindex = %d, want 7", ospfPol.Ifindex)
	}

	exemptionPol, err := xfrmPolicyFromParams(SPParams{
		Src: localNet, Dst: remoteNet, Dir: SADirOut, Action: SPActionBypass,
		Priority: PriorityUnmatchedXFRMInterface, IfIndex: 11,
	})
	if err != nil {
		t.Fatalf("xfrmPolicyFromParams(xfrmInterfaceExemptions): %v", err)
	}
	if exemptionPol.Ifindex != 11 {
		t.Errorf("xfrmInterfaceExemptions XFRM policy Ifindex = %d, want 11", exemptionPol.Ifindex)
	}
}

// VALIDATES: xfrmStateFromParams threads SAParams.ESN onto netlink.XfrmState.ESN
// for both inbound (with ReplayWin 64) and outbound (with ReplayWin 0) SAs while
// keeping default ESN: false unchanged (RFC 4303 Section 3.3.3).
// PREVENTS: negotiated ESN being dropped before netlink state creation or
// outbound ESN requiring a non-zero replay window that Linux 6.10+ rejects.
func TestXFRMStateFromParamsESN(t *testing.T) {
	cases := []struct {
		name      string
		dir       SADir
		replayWin uint8
		esn       bool
		wantDir   netlink.SADir
	}{
		{"inbound ESN enabled", SADirIn, 64, true, netlink.XFRM_SA_DIR_IN},
		{"outbound ESN enabled zero window", SADirOut, 0, true, netlink.XFRM_SA_DIR_OUT},
		{"inbound ESN disabled default", SADirIn, 64, false, netlink.XFRM_SA_DIR_IN},
		{"outbound ESN disabled default", SADirOut, 0, false, netlink.XFRM_SA_DIR_OUT},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state, err := xfrmStateFromParams(SAParams{
				SPI:       0x3001,
				Src:       net.ParseIP("192.0.2.1"),
				Dst:       net.ParseIP("198.51.100.1"),
				Dir:       tc.dir,
				Proto:     ProtoESP,
				Mode:      ModeTunnel,
				ReplayWin: tc.replayWin,
				EncAlgo:   "aes256",
				EncKey:    make([]byte, 32),
				AuthAlgo:  "sha256",
				AuthKey:   make([]byte, 32),
				ESN:       tc.esn,
			})
			if err != nil {
				t.Fatalf("xfrmStateFromParams: %v", err)
			}
			if state.ESN != tc.esn {
				t.Errorf("state.ESN = %v, want %v", state.ESN, tc.esn)
			}
			if state.SADir != tc.wantDir {
				t.Errorf("state.SADir = %d, want %d", state.SADir, tc.wantDir)
			}
			if state.ReplayWindow != int(tc.replayWin) {
				t.Errorf("state.ReplayWindow = %d, want %d", state.ReplayWindow, tc.replayWin)
			}
		})
	}
}
