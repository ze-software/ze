// VALIDATES: the four VPP IPsec messages this backend sends are the GENERATED binapi
// messages. Each one resolves through the same name+"_"+crc key GoVPP uses against
// VPP's message table. Each also carries the values SAParams and SPParams asked for.
// Those values are ESP or AH from p.Proto, and 3DES at 11. They are also the SPD
// selector as an address RANGE, and the SA id a protect policy names. The last two
// are the tunnel flag and the AEAD key split from its salt.
// PREVENTS: the message identity regressing to a hand-rolled struct GoVPP cannot
// resolve, where every request fails with UnknownMsgError before the encoder runs.
// Also prevents a resolvable message that programs a different cipher, a different
// protocol, a one-address selector, or an SA the policy never names.

//go:build ze_vpp

package dataplane

import (
	"encoding/binary"
	"errors"
	"math"
	"net"
	"net/netip"
	"path"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"go.fd.io/govpp/api"
	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/ipsec"
	"go.fd.io/govpp/binapi/ipsec_types"
	"go.fd.io/govpp/binapi/tunnel_types"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// capturingChannel is an api.Channel that records what the backend sent and leaves
// every reply at its zero value, which is Retval 0.
//
// A dump answers with the ids in spds and sads, so a test can put VPP's existing
// databases in front of the backend. Empty is a VPP holding neither.
//
// refuse makes VPP answer the named message with a non-zero retval, which is how a
// real VPP declines a request it received and understood. A test uses it to drive the
// paths where the backend has already recorded state for a request VPP then refuses.
// refuseIf does the same for the one request it answers true for, where the name alone
// would also refuse the requests around it.
type capturingChannel struct {
	sent  []api.Message
	dumps []api.Message

	spds       []uint32
	sads       []uint32
	spdEntries []ipsec_types.IpsecSpdEntryV2

	// keepSAD, when non-nil and returning true for a sadID, simulates VPP
	// returning retval 0 for IpsecSadEntryAddDelV3 delete while keeping the SA
	// in its SAD (for example while an SPD entry still holds a reference).
	keepSAD func(uint32) bool

	// dumpErr, when non-nil, makes SendMultiRequest return that error on
	// ReceiveReply for the matching dump message name.
	dumpErr map[string]error

	refuse   map[string]int32
	refuseIf func(api.Message) bool
}

func (c *capturingChannel) SendRequest(msg api.Message) api.RequestCtx {
	c.sent = append(c.sent, msg)
	retval := c.refuse[msg.GetMessageName()]
	if c.refuseIf != nil && c.refuseIf(msg) {
		retval = -1
	}
	if retval == 0 {
		c.applyRequest(msg)
	}
	return capturedRequest{retval: retval}
}

func (c *capturingChannel) applyRequest(msg api.Message) {
	switch m := msg.(type) {
	case *ipsec.IpsecSpdAddDel:
		if m.IsAdd {
			c.spds = append(c.spds, m.SpdID)
		} else if i := slices.Index(c.spds, m.SpdID); i >= 0 {
			c.spds = slices.Delete(c.spds, i, i+1)
		}
	case *ipsec.IpsecSpdEntryAddDelV2:
		if m.IsAdd {
			c.spdEntries = append(c.spdEntries, m.Entry)
		} else if i := slices.Index(c.spdEntries, m.Entry); i >= 0 {
			c.spdEntries = slices.Delete(c.spdEntries, i, i+1)
		}
	case *ipsec.IpsecSadEntryAddDelV3:
		if m.IsAdd {
			if !slices.Contains(c.sads, m.Entry.SadID) {
				c.sads = append(c.sads, m.Entry.SadID)
			}
		} else if c.keepSAD == nil || !c.keepSAD(m.Entry.SadID) {
			if i := slices.Index(c.sads, m.Entry.SadID); i >= 0 {
				c.sads = slices.Delete(c.sads, i, i+1)
			}
		}
	}
}

func (c *capturingChannel) SendMultiRequest(msg api.Message) api.MultiRequestCtx {
	c.dumps = append(c.dumps, msg)
	if err := c.dumpErr[msg.GetMessageName()]; err != nil {
		return &capturedMulti{err: err}
	}
	var fills []func(api.Message)
	switch m := msg.(type) {
	case *ipsec.IpsecSpdsDump:
		for _, id := range c.spds {
			fills = append(fills, func(reply api.Message) {
				details, ok := reply.(*ipsec.IpsecSpdsDetails)
				if !ok {
					panic("an ipsec_spds_dump reply must be ipsec_spds_details")
				}
				details.SpdID = id
			})
		}
	case *ipsec.IpsecSaV3Dump:
		for _, id := range c.sads {
			fills = append(fills, func(reply api.Message) {
				details, ok := reply.(*ipsec.IpsecSaV3Details)
				if !ok {
					panic("an ipsec_sa_v3_dump reply must be ipsec_sa_v3_details")
				}
				details.Entry.SadID = id
			})
		}
	case *ipsec.IpsecSpdDump:
		for _, entry := range c.spdEntries {
			if entry.SpdID != m.SpdID {
				continue
			}
			if m.SaID != math.MaxUint32 && entry.SaID != m.SaID {
				continue
			}
			e := entry
			fills = append(fills, func(reply api.Message) {
				details, ok := reply.(*ipsec.IpsecSpdDetails)
				if !ok {
					panic("an ipsec_spd_dump reply must be ipsec_spd_details")
				}
				details.Entry = ipsec_types.IpsecSpdEntry(e)
			})
		}
	default:
		panic("unexpected multi-request " + msg.GetMessageName())
	}
	return &capturedMulti{fills: fills}
}

// capturedMulti replays canned details messages, then reports the end of the dump the
// way GoVPP does: a final ReceiveReply with lastReplyReceived true.
type capturedMulti struct {
	fills []func(api.Message)
	next  int
	err   error
}

func (m *capturedMulti) ReceiveReply(msg api.Message) (bool, error) {
	if m.err != nil {
		return false, m.err
	}
	if m.next >= len(m.fills) {
		return true, nil
	}
	m.fills[m.next](msg)
	m.next++
	return false, nil
}

func (c *capturingChannel) SubscribeNotification(chan api.Message, api.Message) (api.SubscriptionCtx, error) {
	panic("the vpp ipsec backend subscribes to no notifications")
}

func (c *capturingChannel) SetReplyTimeout(time.Duration)          {}
func (c *capturingChannel) CheckCompatiblity(...api.Message) error { return nil }
func (c *capturingChannel) Close()                                 {}

type capturedRequest struct{ retval int32 }

func (r capturedRequest) ReceiveReply(reply api.Message) error {
	if r.retval == 0 {
		return nil
	}
	switch msg := reply.(type) {
	case *ipsec.IpsecSadEntryAddDelV3Reply:
		msg.Retval = r.retval
	case *ipsec.IpsecSpdEntryAddDelV2Reply:
		msg.Retval = r.retval
	case *ipsec.IpsecSpdAddDelReply:
		msg.Retval = r.retval
	case *ipsec.IpsecInterfaceAddDelSpdReply:
		msg.Retval = r.retval
	default:
		panic("no retval to set on " + reply.GetMessageName())
	}
	return nil
}

func newCapturingBackend() (*vppBackend, *capturingChannel) {
	ch := &capturingChannel{}
	return &vppBackend{ch: ch}, ch
}

// requireResolvable asserts that GoVPP can turn this message into a numeric VPP
// message id.
//
// It applies the SAME key GoVPP applies. api.RegisterMessage stores every generated
// message under name+"_"+crc within its binapi path
// (vendor/go.fd.io/govpp/api/binapi.go). The socket client then looks a request up
// with that literal string against the table VPP sends at connect
// (vendor/go.fd.io/govpp/adapter/socketclient/socketclient.go, GetMsgID). A miss is
// UnknownMsgError, returned from SendRequest before EncodeMsg runs
// (vendor/go.fd.io/govpp/core/request_handler.go).
func requireResolvable(t *testing.T, msg api.Message) {
	t.Helper()
	key := msg.GetMessageName() + "_" + msg.GetCrcString()
	binapiPath := path.Dir(reflect.TypeOf(msg).Elem().PkgPath())
	got, ok := api.GetRegisteredMessages()[binapiPath][key]
	if !ok {
		t.Fatalf("message %q does not resolve: GoVPP keys its table on name+\"_\"+crc, and nothing in %q is registered under that key", key, binapiPath)
	}
	if reflect.TypeOf(got) != reflect.TypeOf(msg) {
		t.Fatalf("key %q resolves to %T, want %T", key, got, msg)
	}
}

// The CRCs GoVPP registers for the four messages this backend sends. Each one stood
// at "00000000" in a hand-rolled struct until 2026-08-10, so every request failed
// identifier resolution and no SA was ever installed.
func TestVPPMessageCRCs(t *testing.T) {
	tests := []struct {
		msg  api.Message
		want string
	}{
		{&ipsec.IpsecSadEntryAddDelV3{}, "c77ebd92"},
		{&ipsec.IpsecSadEntryAddDelV3Reply{}, "9ffac24b"},
		{&ipsec.IpsecSpdEntryAddDelV2{}, "7bfe69fc"},
		{&ipsec.IpsecSpdEntryAddDelV2Reply{}, "9ffac24b"},
	}
	for _, tt := range tests {
		if got := tt.msg.GetCrcString(); got != tt.want {
			t.Errorf("%s crc = %q, want %q", tt.msg.GetMessageName(), got, tt.want)
		}
		requireResolvable(t, tt.msg)
	}
}

func testSAParams() SAParams {
	return SAParams{
		SPI:       0x11223344,
		Src:       net.ParseIP("192.0.2.1"),
		Dst:       net.ParseIP("198.51.100.1"),
		Dir:       SADirOut,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		ReplayWin: 32,
		EncAlgo:   "aes256",
		EncKey:    make([]byte, 32),
		AuthAlgo:  "sha256",
		AuthKey:   make([]byte, 32),
	}
}

// configureTestWAN injects a deterministic WAN interface resolver ("wan0" ->
// sw_if_index 3, no WAN addresses) and records policyIface = "wan0" without
// binding yet, so tests exercising lazy SPD creation and rollback on the first
// InstallPolicy observe the full create -> bind -> entry sequence.
func configureTestWAN(b *vppBackend) {
	b.resolveVPPIndex = func(name string) (uint32, error) {
		if name == "wan0" {
			return 3, nil
		}
		return 0, errors.New("test interface not found: " + name)
	}
	b.resolveInterfaceAddrs = func(string) ([]netip.Addr, error) {
		return nil, nil
	}
	b.policyIface = "wan0"
}

// bindTestWAN resolves and binds "wan0" -> sw_if_index 3 via SetPolicyInterface
// and clears the channel so the calling test observes only its own messages.
func bindTestWAN(t *testing.T, b *vppBackend, ch *capturingChannel) {
	t.Helper()
	configureTestWAN(b)
	if err := b.SetPolicyInterface("wan0"); err != nil {
		t.Fatalf("SetPolicyInterface(wan0): %v", err)
	}
	ch.sent = nil
	ch.dumps = nil
}

// testSPParams is the OUTBOUND policy of the SA testSAParams installs: the tunnel
// endpoints and SAID match that SA, so the backend can resolve the SAD id it
// allocated (spdEntry, vpp_policy.go). IfIndex stays 0 so VPP routes the policy to
// the WAN SPD bound via SetPolicyInterface (vppPolicyInterface).
func testSPParams() SPParams {
	_, src, _ := net.ParseCIDR("192.0.2.0/24")
	_, dst, _ := net.ParseCIDR("198.51.100.0/24")
	return SPParams{
		Src:       src,
		Dst:       dst,
		Dir:       SADirOut,
		Proto:     ProtoESP,
		Mode:      ModeTunnel,
		IfIndex:   0,
		Action:    SPActionProtect,
		Priority:  PriorityChildSA,
		TunnelSrc: net.ParseIP("192.0.2.1"),
		TunnelDst: net.ParseIP("198.51.100.1"),
		SAID:      0x11223344,
	}
}

// installedPolicyBackend returns a backend that has already installed testSAParams
// and bound its WAN SPD to "wan0" (sw_if_index 3) via SetPolicyInterface, so a
// PROTECT policy over it resolves and installs cleanly. It leaves the channel
// empty so a test reads only the messages ITS policy call sent.
func installedPolicyBackend(t *testing.T) (*vppBackend, *capturingChannel) {
	t.Helper()
	b, ch := newCapturingBackend()
	if err := b.InstallSA(testSAParams()); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	bindTestWAN(t, b, ch)
	return b, ch
}

// installedLazyPolicyBackend installs testSAParams and records the WAN leaf
// ("wan0" -> sw_if_index 3) without creating or binding the SPD yet, for tests
// that assert SPD creation, rollback, or no-SPD refusal on InstallPolicy or
// RemovePolicyParams. The final entries are known, as after the engine's first bind,
// because the backend binds no SPD without them.
func installedLazyPolicyBackend(t *testing.T) (*vppBackend, *capturingChannel) {
	t.Helper()
	b, ch := newCapturingBackend()
	if err := b.InstallSA(testSAParams()); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	configureTestWAN(b)
	b.desiredFinals = testFinals(t, SPActionDiscard)
	ch.sent = nil
	ch.dumps = nil
	return b, ch
}

func sentSAD(t *testing.T, ch *capturingChannel) *ipsec.IpsecSadEntryAddDelV3 {
	t.Helper()
	if len(ch.sent) != 1 {
		t.Fatalf("sent %d messages, want 1", len(ch.sent))
	}
	requireResolvable(t, ch.sent[0])
	req, ok := ch.sent[0].(*ipsec.IpsecSadEntryAddDelV3)
	if !ok {
		t.Fatalf("sent %T, want *ipsec.IpsecSadEntryAddDelV3", ch.sent[0])
	}
	return req
}

// sentSPD returns the one SPD ENTRY message of the CALLER'S policy in what the backend
// sent. The SPD creation and the interface binding travel with the first policy, and
// TestVPPInstallPolicyCreatesAndBindsSPD is what asserts that chain. The IKE BYPASS
// entries a PROTECT entry brings and takes with it are this backend's own, at a rank no
// caller's policy reaches (vppIKEBypassPriority), so they are not the caller's policy:
// vpp_ike_bypass_test.go asserts them.
func sentSPD(t *testing.T, ch *capturingChannel) *ipsec.IpsecSpdEntryAddDelV2 {
	t.Helper()
	var found *ipsec.IpsecSpdEntryAddDelV2
	for _, msg := range ch.sent {
		requireResolvable(t, msg)
		req, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
		if !ok {
			continue
		}
		if req.Entry.Priority == vppIKEBypassPriority {
			continue
		}
		if isTestFinal(&req.Entry) {
			continue
		}
		if found != nil {
			t.Fatalf("sent %d SPD entry messages, want 1", len(ch.sent))
		}
		found = req
	}
	if found == nil {
		t.Fatalf("sent %d messages and none is an *ipsec.IpsecSpdEntryAddDelV2", len(ch.sent))
	}
	return found
}

func TestVPPInstallSASendsResolvableMessage(t *testing.T) {
	b, ch := newCapturingBackend()
	if err := b.InstallSA(testSAParams()); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	req := sentSAD(t, ch)

	if !req.IsAdd {
		t.Error("IsAdd = false, want true")
	}
	// The SPI is what goes on the wire. The SAD id is this backend's own handle for
	// the SA, allocated above the ids of Ze's range that VPP already holds (allocSadID,
	// vpp.go), and it is the first of the range here because this VPP holds none.
	if req.Entry.Spi != 0x11223344 {
		t.Errorf("Spi = %d, want 0x11223344", req.Entry.Spi)
	}
	if req.Entry.SadID != VPPSADIDFirst {
		t.Errorf("SadID = %d, want %d", req.Entry.SadID, VPPSADIDFirst)
	}
	if req.Entry.Tunnel.Src.Un.GetIP4() != (ip_types.IP4Address{192, 0, 2, 1}) {
		t.Errorf("Tunnel.Src = %v, want 192.0.2.1", req.Entry.Tunnel.Src.Un.GetIP4())
	}
	if req.Entry.Tunnel.Dst.Un.GetIP4() != (ip_types.IP4Address{198, 51, 100, 1}) {
		t.Errorf("Tunnel.Dst = %v, want 198.51.100.1", req.Entry.Tunnel.Dst.Un.GetIP4())
	}
	if req.Entry.CryptoAlgorithm != ipsec_types.IPSEC_API_CRYPTO_ALG_AES_CBC_256 {
		t.Errorf("CryptoAlgorithm = %v, want AES_CBC_256", req.Entry.CryptoAlgorithm)
	}
	if req.Entry.IntegrityAlgorithm != ipsec_types.IPSEC_API_INTEG_ALG_SHA_256_128 {
		t.Errorf("IntegrityAlgorithm = %v, want SHA_256_128", req.Entry.IntegrityAlgorithm)
	}
	// Tunnel mode and anti-replay are FLAGS. The struct this replaced had no flags
	// field, so both were off and the tunnel endpoints above were decoration.
	if req.Entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL == 0 {
		t.Errorf("Flags = %d, want IS_TUNNEL set", req.Entry.Flags)
	}
	if req.Entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_USE_ANTI_REPLAY == 0 {
		t.Errorf("Flags = %d, want USE_ANTI_REPLAY set for ReplayWin 32", req.Entry.Flags)
	}
	if req.Entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL_V6 != 0 {
		t.Errorf("Flags = %d, want IS_TUNNEL_V6 clear for an IPv4 tunnel", req.Entry.Flags)
	}
}

// AC-3: the protocol comes from p.Proto, so ESP is 50 rather than the literal 1 that
// stood here, and AH is reachable at all.
func TestVPPInstallSAProtocol(t *testing.T) {
	for _, tt := range []struct {
		proto uint8
		want  ipsec_types.IpsecProto
	}{
		{ProtoESP, ipsec_types.IPSEC_API_PROTO_ESP},
		{ProtoAH, ipsec_types.IPSEC_API_PROTO_AH},
	} {
		b, ch := newCapturingBackend()
		p := testSAParams()
		p.Proto = tt.proto
		if err := b.InstallSA(p); err != nil {
			t.Fatalf("InstallSA proto %d: %v", tt.proto, err)
		}
		if got := sentSAD(t, ch).Entry.Protocol; got != tt.want {
			t.Errorf("Protocol for p.Proto %d = %d, want %d", tt.proto, got, tt.want)
		}
	}

	b, _ := newCapturingBackend()
	p := testSAParams()
	p.Proto = 47
	if err := b.InstallSA(p); !errors.Is(err, ErrNotSupported) {
		t.Errorf("InstallSA with protocol 47 error = %v, want ErrNotSupported", err)
	}
}

// AC-11: an AEAD cipher key and its salt reach VPP in their own fields. EncKey holds
// the key FOLLOWED BY the salt, and all 36 octets used to go into a key field VPP
// sizes at 32 while Salt stayed 0.
func TestVPPInstallSAAEADSaltSplit(t *testing.T) {
	b, ch := newCapturingBackend()
	p := testSAParams()
	p.IsAEAD = true
	p.EncAlgo = "aes256gcm"
	p.EncKey = make([]byte, 36)
	for i := range p.EncKey {
		p.EncKey[i] = byte(i)
	}
	if err := b.InstallSA(p); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	req := sentSAD(t, ch)

	if req.Entry.CryptoKey.Length != 32 {
		t.Errorf("CryptoKey.Length = %d, want 32 (the cipher key alone)", req.Entry.CryptoKey.Length)
	}
	if len(req.Entry.CryptoKey.Data) != 32 {
		t.Errorf("CryptoKey.Data = %d octets, want 32", len(req.Entry.CryptoKey.Data))
	}
	// The four KEYMAT octets after the key, in KEYMAT order on the wire.
	if want := binary.BigEndian.Uint32(p.EncKey[32:]); req.Entry.Salt != want {
		t.Errorf("Salt = %#08x, want %#08x", req.Entry.Salt, want)
	}
	if req.Entry.Salt == 0 {
		t.Error("Salt = 0, which is the hardcoded value this test exists to refuse")
	}
	if req.Entry.IntegrityAlgorithm != ipsec_types.IPSEC_API_INTEG_ALG_NONE {
		t.Errorf("IntegrityAlgorithm = %v, want NONE for an AEAD cipher", req.Entry.IntegrityAlgorithm)
	}
}

// An AEAD cipher whose salt length this backend does not know is REFUSED rather than
// keyed at a guessed offset.
func TestVPPInstallSAUnknownAEADRefused(t *testing.T) {
	b, _ := newCapturingBackend()
	p := testSAParams()
	p.IsAEAD = true
	p.EncAlgo = "no-such-aead"
	p.EncKey = make([]byte, 36)
	if err := b.InstallSA(p); !errors.Is(err, ErrNotSupported) {
		t.Errorf("InstallSA error = %v, want ErrNotSupported", err)
	}
}

// An SA whose parameters this backend cannot express is REFUSED, never installed in
// a shape that reports success.
func TestVPPInstallSARefusals(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*SAParams)
	}{
		{"transport mode", func(p *SAParams) { p.Mode = ModeTransport }},
		{"state selector", func(p *SAParams) { p.Sel = &SASelector{} }},
		{"xfrm interface id", func(p *SAParams) { p.IfID = 7 }},
		{"unset direction", func(p *SAParams) { p.Dir = 0 }},
		{"forward direction", func(p *SAParams) { p.Dir = SADirFwd }},
	}
	for _, tt := range tests {
		b, ch := newCapturingBackend()
		p := testSAParams()
		tt.mutate(&p)
		if err := b.InstallSA(p); !errors.Is(err, ErrNotSupported) {
			t.Errorf("%s: error = %v, want ErrNotSupported", tt.name, err)
		}
		if len(ch.sent) != 0 {
			t.Errorf("%s: sent %d messages, want none", tt.name, len(ch.sent))
		}
	}
}

// A tunnel-mode SA with a missing or mixed-family endpoint is REFUSED. A nil address
// reaches VPP as the unspecified address, which matches no traffic.
func TestVPPInstallSAEndpointsRefused(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*SAParams)
	}{
		{"no source", func(p *SAParams) { p.Src = nil }},
		{"no destination", func(p *SAParams) { p.Dst = nil }},
		{"unspecified source", func(p *SAParams) { p.Src = net.IPv4zero }},
		{"mixed families", func(p *SAParams) { p.Dst = net.ParseIP("2001:db8::1") }},
	}
	for _, tt := range tests {
		b, ch := newCapturingBackend()
		p := testSAParams()
		tt.mutate(&p)
		if err := b.InstallSA(p); err == nil {
			t.Errorf("%s: InstallSA returned no error", tt.name)
		}
		if len(ch.sent) != 0 {
			t.Errorf("%s: sent %d messages, want none", tt.name, len(ch.sent))
		}
	}
}

// An inbound SA carries IS_INBOUND and an outbound one does not.
//
// VPP selects an SA for inbound processing by that flag alone. An inbound SA sent
// without it decrypts nothing, and the tunnel carries no traffic. The flag comes from
// SAParams.Dir (vppSAFlags, vpp.go). The engine sets it on each of the two states it
// installs (installChildSA, ike/engine/child.go).
//
// It DISCRIMINATES in both directions: dropping the IS_INBOUND assignment fails the
// first case, and setting the flag unconditionally fails the second.
func TestVPPInstallSAInboundFlag(t *testing.T) {
	for _, tt := range []struct {
		name string
		dir  SADir
		want bool
	}{
		{"inbound", SADirIn, true},
		{"outbound", SADirOut, false},
	} {
		b, ch := newCapturingBackend()
		p := testSAParams()
		p.Dir = tt.dir
		if err := b.InstallSA(p); err != nil {
			t.Fatalf("%s: InstallSA: %v", tt.name, err)
		}
		flags := sentSAD(t, ch).Entry.Flags
		if got := flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_INBOUND != 0; got != tt.want {
			t.Errorf("%s: Flags = %d, IS_INBOUND set = %v, want %v", tt.name, flags, got, tt.want)
		}
	}
}

// An IPv6 tunnel carries IS_TUNNEL_V6 beside IS_TUNNEL.
func TestVPPInstallSAIPv6TunnelFlag(t *testing.T) {
	b, ch := newCapturingBackend()
	p := testSAParams()
	p.Src = net.ParseIP("2001:db8::1")
	p.Dst = net.ParseIP("2001:db8::2")
	if err := b.InstallSA(p); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	flags := sentSAD(t, ch).Entry.Flags
	if flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL_V6 == 0 {
		t.Errorf("Flags = %d, want IS_TUNNEL_V6 set", flags)
	}
}

func TestVPPRemoveSA(t *testing.T) {
	b, ch := newCapturingBackend()
	p := testSAParams()
	if err := b.InstallSA(p); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	installed := sentSAD(t, ch).Entry.SadID

	ch.sent = nil
	if err := b.RemoveSA(p.SPI, p.Dst, p.Proto); err != nil {
		t.Fatalf("RemoveSA: %v", err)
	}
	req := sentSAD(t, ch)
	if req.IsAdd {
		t.Error("IsAdd = true, want false")
	}
	if req.Entry.SadID != installed {
		t.Errorf("SadID = %d, want %d (the id the install allocated)", req.Entry.SadID, installed)
	}
}

// An SA this backend never installed cannot be deleted, because VPP deletes by the id
// this backend allocated and there is none. The SPI used to be sent as the id, which
// deleted whatever SA held that number.
func TestVPPRemoveSAUnknownRefused(t *testing.T) {
	b, ch := newCapturingBackend()
	p := testSAParams()
	if err := b.RemoveSA(p.SPI, p.Dst, p.Proto); !errors.Is(err, ErrNotSupported) {
		t.Errorf("RemoveSA of an SA never installed: error = %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages, want none", len(ch.sent))
	}
}

// AC-8, and the collision ISSUE-5 named: two peers that chose the SAME outbound SPI
// get DIFFERENT VPP SAD ids, and each policy names its own SA.
//
// RFC 7296 Section 2.8 has the receiver choose the SPI, so an outbound SPI is the
// peer's number and two peers can pick one value. The SPI was the SAD id, so the
// second InstallSA overwrote the first and both policies then resolved to the
// survivor. It DISCRIMINATES: restoring SadID = p.SPI makes the two ids equal.
func TestVPPInstallSASameSPIDifferentPeers(t *testing.T) {
	b, ch := newCapturingBackend()

	first := testSAParams()
	first.Dst = net.ParseIP("198.51.100.1")
	if err := b.InstallSA(first); err != nil {
		t.Fatalf("InstallSA first peer: %v", err)
	}
	firstID := sentSAD(t, ch).Entry.SadID

	ch.sent = nil
	second := testSAParams()
	second.Dst = net.ParseIP("203.0.113.9") // the same SPI, a different peer
	if err := b.InstallSA(second); err != nil {
		t.Fatalf("InstallSA second peer: %v", err)
	}
	secondID := sentSAD(t, ch).Entry.SadID

	if firstID == secondID {
		t.Fatalf("both peers got SAD id %d, so the second SA overwrote the first", firstID)
	}
	bindTestWAN(t, b, ch)

	// Each peer's policy names ITS OWN SA (distinct inner destinations so outbound
	// C-3 (a) upsert does not supersede the first peer's selector).
	for _, tt := range []struct {
		name     string
		dst      net.IP
		innerDst *net.IPNet
		want     uint32
	}{
		{"first peer", first.Dst, &net.IPNet{IP: net.IPv4(198, 51, 100, 0).To4(), Mask: net.CIDRMask(24, 32)}, firstID},
		{"second peer", second.Dst, &net.IPNet{IP: net.IPv4(203, 0, 113, 0).To4(), Mask: net.CIDRMask(24, 32)}, secondID},
	} {
		ch.sent = nil
		p := testSPParams()
		p.TunnelDst = tt.dst
		p.Dst = tt.innerDst
		if err := b.InstallPolicy(p); err != nil {
			t.Fatalf("%s: InstallPolicy: %v", tt.name, err)
		}
		if got := sentSPD(t, ch).Entry.SaID; got != tt.want {
			t.Errorf("%s: SaID = %d, want %d", tt.name, got, tt.want)
		}
	}
	if len(b.spdEntries) != 2 {
		t.Errorf("recorded entries = %d, want 2 (both peers' policies coexist)", len(b.spdEntries))
	}
}

// A rekey that re-installs the SAME SA keeps its id, so VPP updates one entry rather
// than growing a second beside it.
func TestVPPInstallSAReinstallKeepsID(t *testing.T) {
	b, ch := newCapturingBackend()
	if err := b.InstallSA(testSAParams()); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	first := sentSAD(t, ch).Entry.SadID

	ch.sent = nil
	if err := b.InstallSA(testSAParams()); err != nil {
		t.Fatalf("InstallSA again: %v", err)
	}
	if got := sentSAD(t, ch).Entry.SadID; got != first {
		t.Errorf("re-install SadID = %d, want %d", got, first)
	}
}

// The SAD id starts ABOVE what VPP already holds of Ze's range, read from VPP. Starting
// at the first of the range would meet an SA left by an earlier run of this process.
func TestVPPInstallSASkipsSADIDsVPPHolds(t *testing.T) {
	b, ch := newCapturingBackend()
	ch.sads = []uint32{VPPSADIDFirst, VPPSADIDFirst + 6, VPPSADIDFirst + 3}
	if err := b.InstallSA(testSAParams()); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	if got := sentSAD(t, ch).Entry.SadID; got != VPPSADIDFirst+7 {
		t.Errorf("SadID = %d, want %d (one past the highest id VPP holds)", got, VPPSADIDFirst+7)
	}
}

// AC-5 and AC-8: the SPD entry carries the selector as an address RANGE and names
// the SA it protects with.
func TestVPPInstallPolicy(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	p := testSPParams()
	p.UpperProto = 89 // OSPF, RFC 4552
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	req := sentSPD(t, ch)

	if !req.IsAdd || !req.Entry.IsOutbound {
		t.Errorf("IsAdd/IsOutbound = %v/%v, want true/true", req.IsAdd, req.Entry.IsOutbound)
	}
	if req.Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		t.Errorf("Policy = %v, want PROTECT", req.Entry.Policy)
	}
	// The SAD id the InstallSA above allocated, NOT the SPI SPParams.SAID carries.
	if req.Entry.SaID != VPPSADIDFirst {
		t.Errorf("SaID = %d, want %d (the id allocated for the SA this policy names)", req.Entry.SaID, VPPSADIDFirst)
	}
	if req.Entry.SpdID == 0 {
		t.Error("SpdID = 0, and VPP creates no SPD of its own, so entry 0 lands in no database")
	}
	if req.Entry.LocalAddressStart.Un.GetIP4() != (ip_types.IP4Address{192, 0, 2, 0}) ||
		req.Entry.LocalAddressStop.Un.GetIP4() != (ip_types.IP4Address{192, 0, 2, 255}) {
		t.Errorf("local range = %v..%v, want 192.0.2.0..192.0.2.255",
			req.Entry.LocalAddressStart.Un.GetIP4(), req.Entry.LocalAddressStop.Un.GetIP4())
	}
	if req.Entry.RemoteAddressStart.Un.GetIP4() != (ip_types.IP4Address{198, 51, 100, 0}) ||
		req.Entry.RemoteAddressStop.Un.GetIP4() != (ip_types.IP4Address{198, 51, 100, 255}) {
		t.Errorf("remote range = %v..%v, want 198.51.100.0..198.51.100.255",
			req.Entry.RemoteAddressStart.Un.GetIP4(), req.Entry.RemoteAddressStop.Un.GetIP4())
	}
	// The SPD protocol names the UPPER-LAYER protocol of the matched traffic. ESP (50)
	// stood here, which matched ESP-in-ESP and nothing an operator asked for.
	if req.Entry.Protocol != 89 {
		t.Errorf("Protocol = %d, want 89 (the upper-layer selector)", req.Entry.Protocol)
	}
	// Any port is the whole range. A zero pair matches port 0 alone.
	if req.Entry.LocalPortStart != 0 || req.Entry.LocalPortStop != 65535 ||
		req.Entry.RemotePortStart != 0 || req.Entry.RemotePortStop != 65535 {
		t.Errorf("port ranges = %d..%d / %d..%d, want 0..65535 on both sides",
			req.Entry.LocalPortStart, req.Entry.LocalPortStop,
			req.Entry.RemotePortStart, req.Entry.RemotePortStop)
	}
	// Ze ranks lower first and VPP ranks higher first, so PriorityChildSA (2000) must
	// not outrank a bypass ranked ahead of it (testOperatorOrder, 100) once translated.
	if req.Entry.Priority != -PriorityChildSA {
		t.Errorf("Priority = %d, want %d", req.Entry.Priority, -PriorityChildSA)
	}
	if vppPriority(testOperatorOrder) <= vppPriority(PriorityChildSA) {
		t.Errorf("vppPriority inverts the ranking: bypass %d, child SA %d",
			vppPriority(testOperatorOrder), vppPriority(PriorityChildSA))
	}
}

// TestVPPInstallPolicyInboundSides: method: install an INBOUND UDP discard written the
// way the engine writes one (childPairPolicy, ike/engine/child.go: Src and SrcPort are
// the remote side), read the entry sent, the vppctl delete command PolicyDeleteCommand
// names and the delete RemovePolicyParams sends; then install the same selector
// OUTBOUND on a fresh backend as the control. The inbound entry's local range and port
// must be the policy's Dst and DstPort and its remote side Src and SrcPort, while the
// outbound entry keeps Src local.
// PREVENTS: every inbound SPD entry installed address-reversed. VPP's inbound lookup
// compares a packet's destination with the local range, which the cleartext probe
// measured on VPP v26.06 (vppevidencecleartext.go): with Src written local for both
// directions, an inbound DISCARD matched ESP from the local subnet toward the remote
// range and missed ESP from the remote range, the traffic it was written for.
// It DISCRIMINATES: the old mapping writes 198.51.100.0/24 and port 5000 local for the
// inbound entry and fails the first assertions and the command; mapping both
// directions the inbound way fails the outbound control.
func TestVPPInstallPolicyInboundSides(t *testing.T) {
	_, remote, _ := net.ParseCIDR("198.51.100.0/24")
	_, local, _ := net.ParseCIDR("192.0.2.0/24")
	discard := func(dir SADir) SPParams {
		return SPParams{
			Src: remote, Dst: local, Dir: dir, IfIndex: 0,
			Action: SPActionDiscard, Priority: testOperatorOrder, UpperProto: 17,
			SrcPort: ExactPortMatch(5000), DstPort: ExactPortMatch(53),
		}
	}
	type sides struct {
		local, remote         [2]ip_types.IP4Address
		localPort, remotePort [2]uint16
	}
	sidesOf := func(e *ipsec_types.IpsecSpdEntryV2) sides {
		return sides{
			local:      [2]ip_types.IP4Address{e.LocalAddressStart.Un.GetIP4(), e.LocalAddressStop.Un.GetIP4()},
			remote:     [2]ip_types.IP4Address{e.RemoteAddressStart.Un.GetIP4(), e.RemoteAddressStop.Un.GetIP4()},
			localPort:  [2]uint16{e.LocalPortStart, e.LocalPortStop},
			remotePort: [2]uint16{e.RemotePortStart, e.RemotePortStop},
		}
	}
	dstSide := [2]ip_types.IP4Address{{192, 0, 2, 0}, {192, 0, 2, 255}}
	srcSide := [2]ip_types.IP4Address{{198, 51, 100, 0}, {198, 51, 100, 255}}

	b, ch := newCapturingBackend()
	bindTestWAN(t, b, ch)
	p := discard(SADirIn)
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("InstallPolicy inbound: %v", err)
	}
	added := sentSPD(t, ch).Entry
	if added.IsOutbound {
		t.Fatal("the inbound policy reached VPP as outbound")
	}
	want := sides{local: dstSide, remote: srcSide, localPort: [2]uint16{53, 53}, remotePort: [2]uint16{5000, 5000}}
	if got := sidesOf(&added); got != want {
		t.Errorf("inbound entry sides = %+v, want local = Dst %v port 53, remote = Src %v port 5000", got, dstSide, srcSide)
	}

	command, err := b.PolicyDeleteCommand(p)
	if err != nil {
		t.Fatalf("PolicyDeleteCommand: %v", err)
	}
	var wantCommand textbuf.Buffer
	wantCommand.Str("vppctl ipsec policy del spd ").Uint32(b.spdID).Str(" priority -100 inbound action discard").
		Str(" protocol 17 local-ip-range 192.0.2.0 - 192.0.2.255 remote-ip-range 198.51.100.0 - 198.51.100.255").
		Str(" local-port-range 53 - 53 remote-port-range 5000 - 5000")
	if command != string(wantCommand.Bytes()) {
		t.Errorf("delete command\n got %q\nwant %q", command, string(wantCommand.Bytes()))
	}

	ch.sent = nil
	if err := b.RemovePolicyParams(p); err != nil {
		t.Fatalf("RemovePolicyParams inbound: %v", err)
	}
	if req := sentSPD(t, ch); req.IsAdd || req.Entry != added {
		t.Errorf("removal sent add=%v entry %+v, want the delete of the entry the add sent %+v", req.IsAdd, req.Entry, added)
	}
	if len(b.spdEntries) != 0 {
		t.Errorf("the backend still records %d SPD entries after removing the only one", len(b.spdEntries))
	}

	b, ch = newCapturingBackend()
	bindTestWAN(t, b, ch)
	if err := b.InstallPolicy(discard(SADirOut)); err != nil {
		t.Fatalf("InstallPolicy outbound: %v", err)
	}
	outbound := sentSPD(t, ch).Entry
	wantOut := sides{local: srcSide, remote: dstSide, localPort: [2]uint16{5000, 5000}, remotePort: [2]uint16{53, 53}}
	if got := sidesOf(&outbound); got != wantOut {
		t.Errorf("outbound entry sides = %+v, want local = Src %v port 5000, remote = Dst %v port 53", got, srcSide, dstSide)
	}
}

// Ze's "every protocol" is 0 and VPP's is 255. MEASURED on VPP v26.06: a policy sent
// with protocol 0 is printed by `show ipsec spd` as
// "protocol IP6_HOP_BY_HOP_OPTIONS", and one sent with 255 as "protocol any", which
// is also what VPP's own CLI produces when no protocol is given.
//
// The zero used to be passed through, so every IKE Child SA policy would have matched
// IPv6 hop-by-hop options and protected no traffic while VPP reported it installed.
// It DISCRIMINATES: passing p.UpperProto straight through fails the first case.
func TestVPPInstallPolicyAnyProtocol(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	p := testSPParams()
	p.UpperProto = 0
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	if got := sentSPD(t, ch).Entry.Protocol; got != 255 {
		t.Errorf("Protocol for Ze's any-protocol 0 = %d, want 255 (VPP's any)", got)
	}

	// 255 as an INPUT is refused: IANA reserves it, and passing it through would be
	// indistinguishable from the every-protocol selector above.
	b, ch = installedPolicyBackend(t)
	p = testSPParams()
	p.UpperProto = 255
	if err := b.InstallPolicy(p); !errors.Is(err, ErrNotSupported) {
		t.Errorf("InstallPolicy with upper protocol 255: error = %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages, want none", len(ch.sent))
	}
}

// AC-8: a protect policy that names no SA is REFUSED. Zero is a valid VPP SAD id, so
// sending it protects with whatever holds that id, or with nothing. So is a policy
// naming an SA this backend never installed: it would resolve to an id it did not
// allocate.
func TestVPPInstallPolicyProtectWithoutSARefused(t *testing.T) {
	for _, tt := range []struct {
		name   string
		mutate func(*SPParams)
	}{
		{"no SA named", func(p *SPParams) { p.SAID = 0 }},
		{"an SA that was never installed", func(p *SPParams) { p.SAID = 0x99999999 }},
		{"an SA installed toward a different peer", func(p *SPParams) { p.TunnelDst = net.ParseIP("203.0.113.9") }},
	} {
		b, ch := installedPolicyBackend(t)
		p := testSPParams()
		tt.mutate(&p)
		if err := b.InstallPolicy(p); !errors.Is(err, ErrNotSupported) {
			t.Errorf("%s: InstallPolicy error = %v, want ErrNotSupported", tt.name, err)
		}
		if len(ch.sent) != 0 {
			t.Errorf("%s: sent %d messages, want none", tt.name, len(ch.sent))
		}
	}
}

// ISSUE-4: a policy whose direction names neither inbound nor outbound is REFUSED, as
// vppUnsupportedSA refuses the same thing for an SA.
//
// ipsec_spd_entry_v2 carries one boolean, is_outbound, so SADirFwd and an unset Dir
// both reached VPP as INBOUND. plugins/ospf/ipsec_install.go produces SADirFwd
// (buildIPsecPolicies), and it was refused only because that policy is also transport
// mode and the mode check ran first. It DISCRIMINATES: this fixture is tunnel mode
// and BYPASS, so no other check in spdEntry reaches it.
func TestVPPInstallPolicyDirectionRefused(t *testing.T) {
	for _, tt := range []struct {
		name string
		dir  SADir
	}{
		{"forward", SADirFwd},
		{"unset", 0},
	} {
		b, ch := installedPolicyBackend(t)
		p := testSPParams()
		p.Action = SPActionBypass
		p.SAID = 0
		p.Dir = tt.dir
		if err := b.InstallPolicy(p); !errors.Is(err, ErrNotSupported) {
			t.Errorf("%s direction: InstallPolicy error = %v, want ErrNotSupported", tt.name, err)
		}
		if len(ch.sent) != 0 {
			t.Errorf("%s direction: sent %d messages, want none", tt.name, len(ch.sent))
		}
	}
}

// BLOCKER-2: the first policy CREATES an SPD and BINDS it to its interface, and the
// entry names that SPD.
//
// VPP creates no SPD of its own and has no node-wide one. The entry used to carry a
// hardcoded spd_id 0, and nothing in the tree ever sent ipsec_spd_add_del or
// ipsec_interface_add_del_spd, so every entry landed in a database nobody made.
//
// The id is Ze's own number, whatever other SPDs VPP holds: each of those belongs to
// whoever created it, and adding entries to it would put these policies in another
// client's database.
func TestVPPInstallPolicyCreatesAndBindsSPD(t *testing.T) {
	b, ch := installedLazyPolicyBackend(t)
	ch.spds = []uint32{1, 2} // two SPDs another API client already owns
	p := testSPParams()
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	// The four final entries go in before the bind. The four IKE BYPASS entries of the
	// policy's local endpoint plus the outbound tunnel ESP encap BYPASS travel between the
	// bind and the PROTECT entry.
	if len(ch.sent) != 12 {
		t.Fatalf("sent %d messages, want 12 (spd add, four final entries, interface bind, four IKE bypass entries, outbound encap bypass, entry add)", len(ch.sent))
	}
	if last, ok := ch.sent[11].(*ipsec.IpsecSpdEntryAddDelV2); !ok || last.Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_PROTECT {
		t.Fatalf("the last message is %T, want the PROTECT entry add", ch.sent[11])
	}
	for i, msg := range ch.sent[1:5] {
		if final, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); !ok || !final.IsAdd || !isTestFinal(&final.Entry) || final.Entry.SpdID != VPPSPDID {
			t.Errorf("message %d is %+v, want the add of a final entry to SPD %d", i+1, msg, VPPSPDID)
		}
	}

	add, ok := ch.sent[0].(*ipsec.IpsecSpdAddDel)
	if !ok {
		t.Fatalf("first message is %T, want *ipsec.IpsecSpdAddDel", ch.sent[0])
	}
	requireResolvable(t, add)
	if !add.IsAdd || add.SpdID != VPPSPDID {
		t.Errorf("spd add = {IsAdd:%v SpdID:%d}, want {true %d}", add.IsAdd, add.SpdID, VPPSPDID)
	}

	bind, ok := ch.sent[5].(*ipsec.IpsecInterfaceAddDelSpd)
	if !ok {
		t.Fatalf("message 5 is %T, want *ipsec.IpsecInterfaceAddDelSpd", ch.sent[5])
	}
	requireResolvable(t, bind)
	if !bind.IsAdd || bind.SpdID != add.SpdID || bind.SwIfIndex != 3 {
		t.Errorf("spd bind = {IsAdd:%v SpdID:%d SwIfIndex:%d}, want {true %d 3}",
			bind.IsAdd, bind.SpdID, bind.SwIfIndex, add.SpdID)
	}
	if got := sentSPD(t, ch).Entry.SpdID; got != add.SpdID {
		t.Errorf("entry SpdID = %d, want the SPD that was just created (%d)", got, add.SpdID)
	}

	// Re-installing the identical outbound policy is an idempotent no-op (C-3 (a):
	// no duplicate VPP SPD entry).
	ch.sent = nil
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("identical InstallPolicy: %v", err)
	}
	if len(ch.sent) != 0 {
		t.Fatalf("identical policy sent %d messages, want 0 (idempotent no-op)", len(ch.sent))
	}
	if len(b.spdEntries) != 5 {
		t.Fatalf("recorded entries = %d after identical install, want 5 (four final ones and the policy)", len(b.spdEntries))
	}

	// A SECOND distinct policy on the same interface reuses both the SPD and binding.
	// An SPD created twice is a second database, and the entries would split between them.
	p2 := testSPParams()
	p2.Dst = &net.IPNet{IP: net.IPv4(198, 51, 101, 0).To4(), Mask: net.CIDRMask(24, 32)}
	ch.sent = nil
	if err := b.InstallPolicy(p2); err != nil {
		t.Fatalf("second InstallPolicy: %v", err)
	}
	if len(ch.sent) != 1 {
		t.Fatalf("second policy sent %d messages, want 1 (the entry alone)", len(ch.sent))
	}
}

// A policy with IfIndex 0 is REFUSED when no WAN interface is configured via
// SetPolicyInterface (returning an opererr wrapping ErrPolicyInterfaceUnresolvable,
// never ErrNotSupported), and a non-zero kernel IfIndex (from OSPF RFC 4552 or
// xfrmInterfaceExemptions) is ALWAYS refused with ErrNotSupported so VPP never
// interprets a kernel index as a VPP sw_if_index.
func TestVPPInstallPolicyWithoutInterfaceRefused(t *testing.T) {
	t.Run("zero IfIndex without bound WAN interface refuses with ErrPolicyInterfaceUnresolvable", func(t *testing.T) {
		b, ch := newCapturingBackend()
		if err := b.InstallSA(testSAParams()); err != nil {
			t.Fatalf("InstallSA: %v", err)
		}
		ch.sent = nil
		p := testSPParams()
		p.IfIndex = 0
		err := b.InstallPolicy(p)
		if !errors.Is(err, ErrPolicyInterfaceUnresolvable) {
			t.Errorf("InstallPolicy error = %v, want ErrPolicyInterfaceUnresolvable", err)
		}
		if errors.Is(err, ErrNotSupported) {
			t.Errorf("InstallPolicy error = %v, must not wrap ErrNotSupported", err)
		}
		opErr, ok := errors.AsType[*opererr.Error](err)
		if !ok {
			t.Fatalf("InstallPolicy error %T is not *opererr.Error: %v", err, err)
		}
		if !strings.Contains(opErr.Fix(), "set vpn ipsec interface") {
			t.Errorf("fix = %q, want set vpn ipsec interface <name>", opErr.Fix())
		}
		if len(ch.sent) != 0 {
			t.Errorf("sent %d messages, want none", len(ch.sent))
		}
	})

	t.Run("non-zero kernel IfIndex refuses with ErrNotSupported even when WAN is bound", func(t *testing.T) {
		b, ch := installedPolicyBackend(t)
		p := testSPParams()
		p.IfIndex = 3
		if err := b.InstallPolicy(p); !errors.Is(err, ErrNotSupported) {
			t.Errorf("InstallPolicy(IfIndex=3) error = %v, want ErrNotSupported", err)
		}
		if err := b.RemovePolicyParams(p); !errors.Is(err, ErrNotSupported) {
			t.Errorf("RemovePolicyParams(IfIndex=3) error = %v, want ErrNotSupported", err)
		}
		if _, err := b.PolicyDeleteCommand(p); !errors.Is(err, ErrNotSupported) {
			t.Errorf("PolicyDeleteCommand(IfIndex=3) error = %v, want ErrNotSupported", err)
		}
		if len(ch.sent) != 0 {
			t.Errorf("sent %d messages, want none", len(ch.sent))
		}
	})
}

// A bypass policy reaches VPP as BYPASS. PROTECT was hardcoded, so a bypass was
// silently downgraded to a protect policy and black-holed the traffic it was meant
// to let through.
//
// The policy is an operator BYPASS entry at an operator order, for UDP to one exact
// destination port (500 here only as a sample port): no mode, no SA. Ze installs no SPD
// bypass for its own IKE traffic any more; that traffic is exempt on its sockets
// (BypassIKESocket). A bypass carries no template, so it needs no mode (SPActionBypass,
// dataplane.go).
func TestVPPInstallPolicyBypass(t *testing.T) {
	b, ch := newCapturingBackend()
	bindTestWAN(t, b, ch)
	p := testSPParams()
	p.TunnelSrc, p.TunnelDst = nil, nil
	p.Action = SPActionBypass
	p.SAID = 0
	p.Mode = 0
	p.Priority = testOperatorOrder
	p.UpperProto = 17 // UDP
	p.SrcPort = AnyPortMatch()
	p.DstPort = ExactPortMatch(500)
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	req := sentSPD(t, ch)
	if req.Entry.Policy != ipsec_types.IPSEC_API_SPD_ACTION_BYPASS {
		t.Errorf("Policy = %v, want BYPASS", req.Entry.Policy)
	}
	if req.Entry.SaID != 0 {
		t.Errorf("SaID = %d, want 0 for a bypass", req.Entry.SaID)
	}
	if req.Entry.RemotePortStart != 500 || req.Entry.RemotePortStop != 500 {
		t.Errorf("remote port range = %d..%d, want 500..500",
			req.Entry.RemotePortStart, req.Entry.RemotePortStop)
	}
	if req.Entry.LocalPortStart != 0 || req.Entry.LocalPortStop != 65535 {
		t.Errorf("local port range = %d..%d, want 0..65535",
			req.Entry.LocalPortStart, req.Entry.LocalPortStop)
	}
	if req.Entry.Priority != -testOperatorOrder {
		t.Errorf("Priority = %d, want %d", req.Entry.Priority, -testOperatorOrder)
	}
}

// A port selector that is neither every port nor exactly one is REFUSED, because an
// SPD entry carries a contiguous range.
//
// The policy names UDP because VPP's SPD compares ports only for TCP, UDP and SCTP:
// under any other protocol a constrained port is refused earlier, by
// vppICMPSelectorError, and the range conversion this test proves is never reached
// (TestVPPInstallPolicyAnyProtocolPortRefused covers that input).
func TestVPPInstallPolicyPartialPortMaskRefused(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	p := testSPParams()
	p.UpperProto = 17 // UDP
	p.DstPort = PortMatch{Port: 500, Mask: 0xff00}
	if err := b.InstallPolicy(p); !errors.Is(err, ErrNotSupported) {
		t.Errorf("InstallPolicy error = %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages, want none", len(ch.sent))
	}
}

// VALIDATES: a policy for every protocol (UpperProto 0) that constrains a port, by a
// partial mask or by one exact port, is REFUSED with ErrSAOptionRefused and never
// ErrNotSupported, and nothing is sent to VPP.
// PREVENTS: an entry that VPP would match on every packet of every protocol, because
// its SPD compares ports only for TCP, UDP and SCTP (vppICMPSelectorError), and a
// refusal the engine would read as a platform without IPsec (isXFRMUnsupported).
// Method: each selector on each side, through InstallPolicy on a backend holding the SA.
func TestVPPInstallPolicyAnyProtocolPortRefused(t *testing.T) {
	selectors := []struct {
		name string
		port PortMatch
	}{
		{"partial mask", PortMatch{Port: 500, Mask: 0xff00}},
		{"exact port", ExactPortMatch(500)},
	}
	for _, sel := range selectors {
		for _, remote := range []bool{false, true} {
			b, ch := installedPolicyBackend(t)
			p := testSPParams()
			p.UpperProto = 0
			p.SrcPort = sel.port
			if remote {
				p.SrcPort, p.DstPort = AnyPortMatch(), sel.port
			}
			err := b.InstallPolicy(p)
			if !errors.Is(err, ErrSAOptionRefused) {
				t.Errorf("%s remote=%v: InstallPolicy error = %v, want ErrSAOptionRefused", sel.name, remote, err)
			}
			if errors.Is(err, ErrNotSupported) {
				t.Errorf("%s remote=%v: refusal looks like a platform without IPsec: %v", sel.name, remote, err)
			}
			if _, ok := errors.AsType[*opererr.Error](err); !ok {
				t.Errorf("%s remote=%v: refusal %T lacks an operator repair", sel.name, remote, err)
			}
			if len(ch.sent) != 0 {
				t.Errorf("%s remote=%v: sent %d messages, want none", sel.name, remote, len(ch.sent))
			}
		}
	}
}

// AC-9: p.Mode is read for a PROTECT policy, so a transport-mode policy and a
// tunnel-mode policy do not reach VPP as the same request. ipsec_spd_entry_v2 has no
// mode field at all, so the only honest answer for transport mode is a refusal.
func TestVPPInstallPolicyModeIsRead(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	p := testSPParams()
	p.Mode = ModeTransport
	if err := b.InstallPolicy(p); !errors.Is(err, ErrNotSupported) {
		t.Errorf("transport-mode InstallPolicy error = %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages for a transport-mode policy, want none", len(ch.sent))
	}
}

// The delete carries the same entry the add carried, because VPP matches an SPD entry
// by its whole content rather than by a key.
func TestVPPRemovePolicyParams(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	p := testSPParams()
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	added := sentSPD(t, ch).Entry

	ch.sent = nil
	if err := b.RemovePolicyParams(p); err != nil {
		t.Fatalf("RemovePolicyParams: %v", err)
	}
	req := sentSPD(t, ch)
	if req.IsAdd {
		t.Error("IsAdd = true, want false")
	}
	if !reflect.DeepEqual(req.Entry, added) {
		t.Errorf("delete entry = %+v, want the entry the add sent %+v", req.Entry, added)
	}
	// The last outbound PROTECT entry of a local endpoint takes that endpoint's
	// four IKE BYPASS entries and its outbound tunnel encap BYPASS entry with it
	// (releaseProtectIKEBypass + releaseProtectEncapBypass), so six entry deletes.
	if len(ch.sent) != 6 {
		t.Errorf("the delete sent %d messages, want 6 (the entry, four IKE bypass entries, and outbound encap bypass): it must not create an SPD", len(ch.sent))
	}
	for i, msg := range ch.sent {
		if del, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); !ok || del.IsAdd {
			t.Errorf("message %d of the delete is %T, want an SPD entry delete: it must not create an SPD", i, msg)
		}
	}
}

// VALIDATES: removing an entry whose install the selector check refuses (an ICMP type
// selector) answers ErrNotSupported, the "never installed" answer the engine's SPD
// ledger accepts as gone (policyGone), and never ErrSAOptionRefused, which the ledger
// reads as an entry left behind. Method: an SPD exists (one entry installed), then the
// removal of an ICMP type 3 entry, which reaches recordedEntry; nothing is sent.
func TestVPPRemoveRefusedICMPSelectorIsNeverInstalled(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	if err := b.InstallPolicy(testSPParams()); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	ch.sent = nil
	p := testSPParams()
	p.UpperProto, p.SrcPort, p.DstPort = UpperProtoICMP, ExactPortMatch(3), AnyPortMatch()
	err := b.RemovePolicyParams(p)
	if !errors.Is(err, ErrNotSupported) || errors.Is(err, ErrSAOptionRefused) {
		t.Fatalf("RemovePolicyParams of a refused ICMP type entry: err = %v, want ErrNotSupported and not ErrSAOptionRefused", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages, want none", len(ch.sent))
	}
}

// A delete before any install is REFUSED. This backend has created no SPD, so there
// is no database to delete from, and creating one would report success over an empty
// one.
func TestVPPRemovePolicyParamsWithoutSPDRefused(t *testing.T) {
	b, ch := installedLazyPolicyBackend(t)
	if err := b.RemovePolicyParams(testSPParams()); !errors.Is(err, ErrNotSupported) {
		t.Errorf("RemovePolicyParams error = %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages, want none", len(ch.sent))
	}
}

// VALIDATES: the SAD entry ze builds for a tunnel-mode Child SA asks VPP to copy the
// ECN congestion indication in BOTH directions. VPP copies neither unless it is
// asked: TUNNEL_API_ENCAP_DECAP_FLAG_NONE is zero, so an unset EncapDecapFlags is a
// tunnel that discards the indication on decapsulation.
//
// PREVENTS: the flags field going back to its zero value. This is the question the
// spec was opened to answer (owner ruling OR-F of the RFC 7296 pilot): whether this
// backend can copy the ECN bits at all. It could not, because it could not program an
// SA at all.
//
// RFC requirement: RFC7296-2.24-1 positive -- RFC 7296 Section 2.24: "tunnel
// encapsulators and decapsulators for all tunnel mode SAs created by IKEv2 MUST
// support the ECN full-functionality option for tunnels". This drives InstallSA, the
// whole of the SAParams-to-VPP mapping, and reads the message it sends.
// RFC requirement: RFC7296-2.24-2 positive -- the same section: an implementation
// "MUST implement the tunnel encapsulation and decapsulation processing specified in
// [IPSECARCH] to prevent discarding of ECN congestion indications". DECAP_COPY_ECN is
// the decapsulation half, and it is what stops the indication being discarded.
func TestVPPInstallSACopiesECN(t *testing.T) {
	b, ch := newCapturingBackend()
	if err := b.InstallSA(testSAParams()); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	got := sentSAD(t, ch).Entry.Tunnel.EncapDecapFlags
	if got&tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_ENCAP_COPY_ECN == 0 {
		t.Errorf("EncapDecapFlags = %d, which does not carry ENCAP_COPY_ECN: the outer header would not "+
			"carry the inner congestion indication", got)
	}
	if got&tunnel_types.TUNNEL_API_ENCAP_DECAP_FLAG_DECAP_COPY_ECN == 0 {
		t.Errorf("EncapDecapFlags = %d, which does not carry DECAP_COPY_ECN: a congestion indication set "+
			"in the tunnel would be discarded at the far end", got)
	}
}

// RFC requirement: RFC7296-2.24-1 negative -- the assertion above is not vacuous. The
// flags are read off the message the production path SENT, that message is the SA ze
// was asked to install, and Section 2.24 binds TUNNEL mode, so the entry must be a
// tunnel-mode entry for either row to hold over it.
// RFC requirement: RFC7296-2.24-2 negative -- an SA this backend REFUSES sends
// nothing, so the flags cannot be read off a message that was never built. Without
// this the positive rows would hold over a request VPP never saw.
func TestVPPInstallSAECNIsOnTheSAZeInstalls(t *testing.T) {
	b, ch := newCapturingBackend()
	p := testSAParams()
	if err := b.InstallSA(p); err != nil {
		t.Fatalf("InstallSA: %v", err)
	}
	entry := sentSAD(t, ch).Entry
	if entry.Spi != p.SPI {
		t.Errorf("the message carries SPI %#x, want %#x: the flags were read off an SA ze did not build",
			entry.Spi, p.SPI)
	}
	if entry.Flags&ipsec_types.IPSEC_API_SAD_FLAG_IS_TUNNEL == 0 {
		t.Error("the entry is not flagged IS_TUNNEL, and Section 2.24 binds tunnel mode, " +
			"so an ECN assertion over it would prove nothing")
	}

	// A mode this backend cannot express is refused rather than sent as a tunnel, so
	// no unflagged default reaches VPP wearing the ECN flags.
	b, ch = newCapturingBackend()
	p.Mode = ModeTransport
	if err := b.InstallSA(p); !errors.Is(err, ErrNotSupported) {
		t.Errorf("transport-mode InstallSA error = %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages for a mode this backend cannot express, want none", len(ch.sent))
	}
}

// An SA whose add VPP REFUSES is not recorded as installed. The SAD id map is what
// spdEntry's protect guard reads, so an identity left behind by a refused add would
// let a policy protect with an id VPP never gave out.
func TestVPPInstallSARefusedForgetsItsSADID(t *testing.T) {
	b, ch := newCapturingBackend()
	ch.refuse = map[string]int32{(&ipsec.IpsecSadEntryAddDelV3{}).GetMessageName(): -1}

	p := testSAParams()
	if err := b.InstallSA(p); err == nil {
		t.Fatal("InstallSA reported success for an add VPP refused")
	}
	if len(b.sadIDs) != 0 {
		t.Errorf("the backend records %d installed SAs after a refused add, want 0", len(b.sadIDs))
	}

	// The guard downstream of the map must now be closed for that SA.
	ch.sent = nil
	if err := b.InstallPolicy(testSPParams()); !errors.Is(err, ErrNotSupported) {
		t.Errorf("a protect policy over the refused SA gave error %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("the policy sent %d messages, want none: it names an SA VPP does not hold", len(ch.sent))
	}
}

// A re-install VPP refuses keeps the id of the EARLIER successful add. The refusal did
// not remove the SA VPP already holds, so forgetting it would strand that entry and
// close the protect guard over an SA that is really there.
func TestVPPInstallSARefusedReinstallKeepsTheEarlierID(t *testing.T) {
	b, ch := newCapturingBackend()
	p := testSAParams()
	if err := b.InstallSA(p); err != nil {
		t.Fatalf("first InstallSA: %v", err)
	}
	identity, err := saIdentityOf(p.SPI, p.Dst, p.Proto)
	if err != nil {
		t.Fatalf("saIdentityOf: %v", err)
	}
	want := b.sadIDs[identity]

	ch.refuse = map[string]int32{(&ipsec.IpsecSadEntryAddDelV3{}).GetMessageName(): -1}
	if err := b.InstallSA(p); err == nil {
		t.Fatal("the re-install reported success for an add VPP refused")
	}
	if got, ok := b.sadIDs[identity]; !ok || got != want {
		t.Errorf("sad id after a refused re-install = %d (present %v), want %d: the earlier add succeeded",
			got, ok, want)
	}
}

// A policy whose ENTRY ADD is refused leaves no SPD bound to the interface.
//
// The pre-send refusals hold that invariant by ordering alone: spdEntry runs before
// ensureSPD and vppPolicyInterface runs before the lock, so nothing reaches VPP. This
// is the path that does not: the SPD is created and BOUND before the entry is sent,
// and a refused entry used to leave it bound with nothing in it.
func TestVPPInstallPolicyEntryRefusedRemovesTheSPDItCreated(t *testing.T) {
	b, ch := installedLazyPolicyBackend(t)
	ch.refuseIf = func(msg api.Message) bool {
		req, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2)
		return ok && !isTestFinal(&req.Entry)
	}

	if err := b.InstallPolicy(testSPParams()); err == nil {
		t.Fatal("InstallPolicy reported success for an entry VPP refused")
	}
	if b.spdID != 0 {
		t.Errorf("the backend still holds SPD %d after the entry was refused", b.spdID)
	}
	if len(b.spdBound) != 0 {
		t.Errorf("the backend still holds %d interface bindings, want 0", len(b.spdBound))
	}

	// spd add, four final entries, interface bind, entry add, interface unbind, the four
	// final entries, spd del. The refused entry add is the first one after the bind, an IKE
	// BYPASS entry of the policy's local endpoint; TestVPPProtectRefusedTakesItsIKEBypassBack
	// refuses the PROTECT entry alone.
	unbind, ok := ch.sent[len(ch.sent)-6].(*ipsec.IpsecInterfaceAddDelSpd)
	if !ok {
		t.Fatalf("the message after the refused entry is %T, want *ipsec.IpsecInterfaceAddDelSpd", ch.sent[len(ch.sent)-6])
	}
	if len(ch.spdEntries) != 0 {
		t.Errorf("VPP still holds %d entries", len(ch.spdEntries))
	}
	requireResolvable(t, unbind)
	if unbind.IsAdd || unbind.SwIfIndex != 3 {
		t.Errorf("unbind = {IsAdd:%v SwIfIndex:%d}, want {false 3}", unbind.IsAdd, unbind.SwIfIndex)
	}
	del, ok := ch.sent[len(ch.sent)-1].(*ipsec.IpsecSpdAddDel)
	if !ok {
		t.Fatalf("the last message is %T, want *ipsec.IpsecSpdAddDel", ch.sent[len(ch.sent)-1])
	}
	requireResolvable(t, del)
	if del.IsAdd || del.SpdID != unbind.SpdID {
		t.Errorf("spd del = {IsAdd:%v SpdID:%d}, want {false %d}", del.IsAdd, del.SpdID, unbind.SpdID)
	}
}

// A policy whose entry add is refused in an SPD this backend ALREADY had leaves that
// SPD alone. Only what the failed call created is undone: the earlier policies live in
// that database, and deleting it would remove them.
func TestVPPInstallPolicyEntryRefusedKeepsAnSPDItDidNotCreate(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	if err := b.InstallPolicy(testSPParams()); err != nil {
		t.Fatalf("first InstallPolicy: %v", err)
	}
	spdID := b.spdID

	second := testSPParams()
	second.Dst = &net.IPNet{IP: net.IPv4(198, 51, 101, 0).To4(), Mask: net.CIDRMask(24, 32)}
	ch.sent = nil
	ch.refuse = map[string]int32{(&ipsec.IpsecSpdEntryAddDelV2{}).GetMessageName(): -1}
	if err := b.InstallPolicy(second); err == nil {
		t.Fatal("InstallPolicy reported success for an entry VPP refused")
	}
	if b.spdID != spdID {
		t.Errorf("spdID = %d after a refused entry, want the SPD the earlier policy lives in (%d)", b.spdID, spdID)
	}
	if !b.spdBound[3] {
		t.Error("the interface was unbound, and the earlier policy needs that binding to act")
	}
	if len(ch.sent) != 1 {
		t.Errorf("sent %d messages, want 1 (the refused entry alone)", len(ch.sent))
	}
	if len(b.spdEntries) != 1 {
		t.Errorf("recorded entries = %d after refused second entry, want 1 (earlier entry kept)", len(b.spdEntries))
	}
}

// Close REMOVES what this backend installed, policy first, then closes the channel.
//
// Nothing in VPP expires an SA or an SPD, and neither carries a name or an owner, so
// the only moment this backend can tell its own state from another API client's is
// while it still holds the maps that record it.
func TestVPPCloseRemovesWhatItInstalled(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	if err := b.InstallPolicy(testSPParams()); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	spdID := b.spdID
	installed := sentSPD(t, ch).Entry

	ch.sent = nil
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(ch.sent) != 9 {
		t.Fatalf("Close sent %d messages, want 9 (interface unbind, spd entry del, four IKE bypass entry dels, outbound encap bypass del, spd del, sa del)", len(ch.sent))
	}
	// The IKE BYPASS and outbound tunnel encap BYPASS entries go back AFTER the
	// PROTECT entry and before the SPD that holds them.
	for i := 2; i < 7; i++ {
		bypassDel, isEntry := ch.sent[i].(*ipsec.IpsecSpdEntryAddDelV2)
		if !isEntry || bypassDel.IsAdd || bypassDel.Entry.Priority != vppIKEBypassPriority {
			t.Fatalf("message %d is %T, want the delete of a bypass entry", i, ch.sent[i])
		}
	}

	unbind, ok := ch.sent[0].(*ipsec.IpsecInterfaceAddDelSpd)
	if !ok {
		t.Fatalf("first message is %T, want *ipsec.IpsecInterfaceAddDelSpd", ch.sent[0])
	}
	requireResolvable(t, unbind)
	if unbind.IsAdd || unbind.SpdID != spdID || unbind.SwIfIndex != 3 {
		t.Errorf("unbind = {IsAdd:%v SpdID:%d SwIfIndex:%d}, want {false %d 3}",
			unbind.IsAdd, unbind.SpdID, unbind.SwIfIndex, spdID)
	}
	// The ENTRY goes back before the SPD does. MEASURED on VPP v26.06: deleting the
	// SPD alone left the SA of its PROTECT entry installed, and reported success.
	entryDel, ok := ch.sent[1].(*ipsec.IpsecSpdEntryAddDelV2)
	if !ok {
		t.Fatalf("second message is %T, want *ipsec.IpsecSpdEntryAddDelV2", ch.sent[1])
	}
	requireResolvable(t, entryDel)
	if entryDel.IsAdd || !reflect.DeepEqual(entryDel.Entry, installed) {
		t.Errorf("spd entry del = {IsAdd:%v Entry:%+v}, want {false, the entry the add sent}",
			entryDel.IsAdd, entryDel.Entry)
	}
	del, ok := ch.sent[7].(*ipsec.IpsecSpdAddDel)
	if !ok {
		t.Fatalf("eighth message is %T, want *ipsec.IpsecSpdAddDel", ch.sent[7])
	}
	if del.IsAdd || del.SpdID != spdID {
		t.Errorf("spd del = {IsAdd:%v SpdID:%d}, want {false %d}", del.IsAdd, del.SpdID, spdID)
	}
	saDel, ok := ch.sent[8].(*ipsec.IpsecSadEntryAddDelV3)
	if !ok {
		t.Fatalf("ninth message is %T, want *ipsec.IpsecSadEntryAddDelV3", ch.sent[8])
	}
	requireResolvable(t, saDel)
	if saDel.IsAdd || saDel.Entry.SadID == 0 {
		t.Errorf("sa del = {IsAdd:%v SadID:%d}, want {false, the id InstallSA allocated}",
			saDel.IsAdd, saDel.Entry.SadID)
	}
	if len(b.sadIDs) != 0 || b.spdID != 0 || len(b.spdBound) != 0 {
		t.Errorf("after Close the backend still records %d SAs, spd %d and %d bindings, want none",
			len(b.sadIDs), b.spdID, len(b.spdBound))
	}
}

// A removal VPP refuses does not strand the removals after it, and Close reports the
// refusal rather than swallowing it. One SA that will not delete must not leave the
// SPD bound to the interface.
func TestVPPCloseReportsARefusedRemovalAndContinues(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	if err := b.InstallPolicy(testSPParams()); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}

	ch.sent = nil
	ch.refuse = map[string]int32{(&ipsec.IpsecSadEntryAddDelV3{}).GetMessageName(): -1}
	if err := b.Close(); err == nil {
		t.Fatal("Close reported success while VPP refused the SA delete")
	}
	if len(ch.sent) != 9 {
		t.Errorf("Close sent %d messages, want 9 (the four IKE bypass and outbound encap bypass entry dels included): the refusal must not stop the rest", len(ch.sent))
	}
	if b.spdID != 0 || len(b.spdBound) != 0 {
		t.Errorf("the SPD (%d) or its %d bindings survived a refusal on a different message",
			b.spdID, len(b.spdBound))
	}
	if len(b.sadIDs) != 1 {
		t.Errorf("the backend forgot the SA VPP refused to delete: %d recorded, want 1", len(b.sadIDs))
	}
}

// A policy already removed through RemovePolicyParams is not sent back at Close. The
// record of what this backend installed must shrink when a policy goes, or the close
// would delete an entry VPP no longer holds and report the refusal as an error.
func TestVPPCloseSkipsAPolicyAlreadyRemoved(t *testing.T) {
	b, ch := installedPolicyBackend(t)
	p := testSPParams()
	if err := b.InstallPolicy(p); err != nil {
		t.Fatalf("InstallPolicy: %v", err)
	}
	if err := b.RemovePolicyParams(p); err != nil {
		t.Fatalf("RemovePolicyParams: %v", err)
	}

	ch.sent = nil
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	for _, msg := range ch.sent {
		if _, ok := msg.(*ipsec.IpsecSpdEntryAddDelV2); ok {
			t.Error("Close sent an SPD entry delete for a policy RemovePolicyParams had already removed")
		}
	}
}

// A backend that installed nothing sends nothing on Close, so closing a session that
// never programmed VPP cannot delete another client's SPD 0 or SAD 0.
func TestVPPCloseWithoutInstallsSendsNothing(t *testing.T) {
	b, ch := newCapturingBackend()
	if err := b.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("Close sent %d messages for a backend that installed nothing, want none", len(ch.sent))
	}
	if err := b.Close(); err != nil {
		t.Errorf("the second Close returned %v, want nil", err)
	}
}

// RemovePolicy by address and direction alone is REFUSED. Those three cannot name a
// VPP SPD entry, so the delete would miss or remove a different policy.
func TestVPPRemovePolicyRefused(t *testing.T) {
	b, ch := newCapturingBackend()
	_, src, _ := net.ParseCIDR("192.0.2.0/24")
	_, dst, _ := net.ParseCIDR("198.51.100.0/24")
	if err := b.RemovePolicy(src, dst, SADirOut); !errors.Is(err, ErrNotSupported) {
		t.Errorf("RemovePolicy error = %v, want ErrNotSupported", err)
	}
	if len(ch.sent) != 0 {
		t.Errorf("sent %d messages, want none", len(ch.sent))
	}
}
