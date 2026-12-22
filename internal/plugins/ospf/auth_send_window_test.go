// VALIDATES: an OSPFv2 interface signs with no key before the send-lifetime of the key starts
// (RFC 7474 Section 4), waits for it and starts by itself. Mode none opts out of the chain of
// the area and is refused beside a chain of its own. A chain moves from a password to a
// digest. A virtual link over a transit interface with no usable key exchanges nothing.
// PREVENTS: a key signing before its time, a chain that mode none silently ignores, and a
// rollover that loses the adjacency because the packet was held against the first key only.

package ospf

import (
	"errors"
	"net/netip"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospfspf "github.com/ze-software/ze/internal/plugins/ospf/spf"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const (
	// waitingChain has one key, which may sign 30 seconds after a synctest clock starts.
	waitingChain = `"kc1":{"key":{"1":{"algorithm":"simple","secret":"password","send-lifetime":{"start":"2000-01-01T00:00:30Z"}}}}`
	// noneIface is an interface that turns authentication off.
	noneIface = `,"authentication":{"mode":"none"}`
)

// heldInterfaces names the interfaces of eng that have not started.
func heldInterfaces(eng *engine) []string {
	eng.mu.Lock()
	defer eng.mu.Unlock()
	return slices.Clone(eng.helloHeld)
}

// passwordHello is a Hello that a peer signed with the password of goodSimpleChain.
func passwordHello(t *testing.T) []byte {
	t.Helper()
	peer := newEngine(transport.New(&fakeBackend{}))
	defer peer.shutdown()
	peer.setConfig(uncheckedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, "")))
	wire := peer.signPacket("eth0", plainHello())
	require.NotNil(t, wire)
	return wire
}

// TestModeNoneBesideAKeyChainIsRefused: the commit refuses the contradiction with its fix, and
// an interface that meets it anyway does not run in clear.
func TestModeNoneBesideAKeyChainIsRefused(t *testing.T) {
	cfg := uncheckedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, `,"authentication":{"mode":"none","key-chain":"kc1"}`))
	err := validateConfig(cfg)
	require.ErrorIs(t, err, ErrAuthNoneWithKeyChain)
	refusal, ok := errors.AsType[*opererr.Error](err)
	require.True(t, ok, "the refusal has no operator text: %v", err)
	require.Equal(t, `OSPF interface "eth0" has authentication mode none and the key chain "kc1"`, refusal.Problem())
	require.Equal(t, "delete ospf interfaces interface eth0 authentication key-chain", refusal.Fix())
	require.Contains(t, diagCodes(cfg), codeOSPFAuthNoUsableKey)

	eng := newEngine(transport.New(&fakeBackend{}))
	defer eng.shutdown()
	eng.setConfig(cfg)
	require.Nil(t, eng.signPacket("eth0", plainHello()))
}

// TestModeNoneOptsOutOfTheAreaChain: the interface sends in clear, accepts a packet in clear
// and refuses one that carries the password of the area. With mode inherit it is the reverse.
func TestModeNoneOptsOutOfTheAreaChain(t *testing.T) {
	signed := passwordHello(t)
	peer := ridOf("10.0.0.2")

	off := newEngine(transport.New(&fakeBackend{}))
	defer off.shutdown()
	off.setConfig(parsedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, noneIface)))
	require.Equal(t, plainHello(), off.signPacket("eth0", plainHello()))
	reason, pass := off.auth.verify("eth0", peer, [4]byte{}, plainHello())
	require.True(t, pass, reason)
	reason, pass = off.auth.verify("eth0", peer, [4]byte{}, signed)
	require.False(t, pass)
	require.Equal(t, "autype-mismatch", reason)

	inherits := newEngine(transport.New(&fakeBackend{}))
	defer inherits.shutdown()
	inherits.setConfig(parsedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, "")))
	reason, pass = inherits.auth.verify("eth0", peer, [4]byte{}, signed)
	require.True(t, pass, reason)
	_, pass = inherits.auth.verify("eth0", peer, [4]byte{}, plainHello())
	require.False(t, pass, "an interface that inherits a chain accepted a packet in clear")
}

// TestKeySignsNothingBeforeItsSendLifetime holds one key against three times: before its
// send-lifetime, inside it and after it. Only the first refuses to sign.
func TestKeySignsNothingBeforeItsSendLifetime(t *testing.T) {
	s := newAuthStore()
	s.configure(lifetimeAuthCfg(keyConfig{
		KeyID: 1, Algorithm: packet.AuthHMACSHA256, Secret: "secret",
		SendLifetime: lifetimeConfig{Start: "2026-03-01T00:00:00Z", End: "2026-06-01T00:00:00Z"},
	}))
	tests := []struct {
		name, now string
		signs     bool
	}{
		{name: "one second before the start", now: "2026-02-28T23:59:59Z"},
		{name: "at the start", now: "2026-03-01T00:00:00Z", signs: true},
		{name: "after the end, as the last key", now: "2026-07-01T00:00:00Z", signs: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s.now = func() time.Time { return rfc3339(t, tt.now) }
			_, auType, _, _, ok := s.signKey("eth0")
			require.Equal(t, tt.signs, ok)
			// AuTypeNull here would send the packet in clear (signPacket).
			require.Equal(t, packet.AuTypeCryptographic, auType)
		})
	}
}

// TestInterfaceStartsWhenTheSendLifetimeDoes: the interface sends nothing before its key may
// sign, and starts by itself, with signed Hellos, once it may.
func TestInterfaceStartsWhenTheSendLifetimeDoes(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.setConfig(parsedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, "")))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))
		time.Sleep(29 * time.Second)
		synctest.Wait()
		backend.requireNothingSent(t, "before the send-lifetime of its key", "eth0")

		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.Empty(t, heldInterfaces(eng))
		sent := backend.packets(t, "eth0")
		require.NotEmpty(t, sent, "the interface stayed silent although its key may sign")
		for i := range sent {
			require.Equal(t, packet.AuTypeSimple, sent[i].Header.AuType)
		}
	})
}

// TestReloadToALaterKeyStopsTheInterface: a running interface whose new chain has no key that
// may sign yet stops, and starts again when one may.
func TestReloadToALaterKeyStopsTheInterface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.setConfig(parsedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, "")))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		time.Sleep(3 * bootCountHelloInterval)
		synctest.Wait()
		require.NotEmpty(t, backend.packets(t, "eth0"))

		eng.reconcile(parsedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, "")))
		synctest.Wait()
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))
		before := len(backend.packets(t, "eth0"))
		time.Sleep(10 * time.Second)
		synctest.Wait()
		require.Len(t, backend.packets(t, "eth0"), before, "the interface sent before its key may sign")

		time.Sleep(20 * time.Second)
		synctest.Wait()
		require.Empty(t, heldInterfaces(eng))
		require.Greater(t, len(backend.packets(t, "eth0")), before)
	})
}

// TestDoctorNamesTheTimeAnInterfaceWaitsFor: the finding names the first send-lifetime to
// start, and it goes away when that one starts.
func TestDoctorNamesTheTimeAnInterfaceWaitsFor(t *testing.T) {
	cfg := uncheckedConfig(t, eth0AuthConfig(`"kc1":{"key":{`+
		`"1":{"algorithm":"md5","secret":"one","send-lifetime":{"start":"2026-05-01T00:00:00Z"}},`+
		`"2":{"algorithm":"md5","secret":"two","send-lifetime":{"start":"2026-03-01T00:00:00Z"}}}}`, areaNamesChain, ""))
	diags := authWaitDiagnostics(cfg, rfc3339(t, "2026-01-01T00:00:00Z"))
	require.Len(t, diags, 1)
	require.Equal(t, codeOSPFAuthKeyNotStarted, diags[0].Code)
	require.Contains(t, diags[0].Message, `"eth0"`)
	require.Contains(t, diags[0].Message, "2026-03-01T00:00:00Z")
	require.Empty(t, authWaitDiagnostics(cfg, rfc3339(t, "2026-03-01T00:00:00Z")))
}

// TestPasswordToDigestRollover moves a chain from a simple password to HMAC-SHA-256. Both are
// accepted while both accept-lifetimes are open, the signing key sets the AuType, and the
// password is refused once its accept-lifetime has ended. The order of the keys in the
// config changes nothing.
func TestPasswordToDigestRollover(t *testing.T) {
	password := keyConfig{
		KeyID: 1, Algorithm: packet.AuthSimple, Secret: "password",
		SendLifetime:   lifetimeConfig{End: "2026-06-01T00:00:00Z"},
		AcceptLifetime: lifetimeConfig{End: "2026-07-01T00:00:00Z"},
	}
	digest := keyConfig{
		KeyID: 2, Algorithm: packet.AuthHMACSHA256, Secret: "new",
		SendLifetime: lifetimeConfig{Start: "2026-05-15T00:00:00Z"},
	}
	digestKey := packet.AuthKey{KeyID: 2, Algorithm: packet.AuthHMACSHA256, Secret: []byte("new")}
	withPassword := passwordHello(t)
	tests := []struct {
		name, now      string
		signsWith      packet.AuType
		passwordReason string
	}{
		{name: "before the digest signs", now: "2026-05-01T00:00:00Z", signsWith: packet.AuTypeSimple},
		{name: "while both keys sign", now: "2026-05-20T00:00:00Z", signsWith: packet.AuTypeCryptographic},
		{name: "after the password ended", now: "2026-07-02T00:00:00Z", signsWith: packet.AuTypeCryptographic, passwordReason: "accept-lifetime"},
	}
	orders := map[string][]keyConfig{"password first": {password, digest}, "digest first": {digest, password}}
	for order, keys := range orders {
		for _, tt := range tests {
			t.Run(order+", "+tt.name, func(t *testing.T) {
				cfg := lifetimeAuthCfg(keys...)
				s := newAuthStore()
				s.now = func() time.Time { return rfc3339(t, tt.now) }
				s.configure(cfg)
				_, auType, _, _, ok := s.signKey("eth0")
				require.True(t, ok)
				require.Equal(t, tt.signsWith, auType)

				reason, pass := s.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, withPassword)
				require.Equal(t, tt.passwordReason, reason)
				require.Equal(t, tt.passwordReason == "", pass)
				reason, pass = s.verify("eth0", ridOf("10.0.0.3"), [4]byte{}, signedHelloWith(t, digestKey, 1))
				require.True(t, pass, reason)
				reason, pass = s.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, plainHello())
				require.False(t, pass)
				require.Equal(t, "autype-mismatch", reason)
			})
		}
	}
}

// TestVirtualLinkOverAnInterfaceWithNoUsableKey: a virtual link has no authentication of its
// own, so nothing of it leaves on or is taken from a transit interface that has no usable
// key. The same link over the same interface with a good key sends and receives.
func TestVirtualLinkOverAnInterfaceWithNoUsableKey(t *testing.T) {
	const text = `{"ospf":{"router-id":"10.0.0.1",` +
		`"areas":{"area":{"0":{"area-id":"0"},"0.0.0.1":{"area-id":"0.0.0.1","virtual-link":{"10.0.0.2":{}}}}},"key-chains":{`
	const interfaces = `},"interfaces":{"interface":{` +
		`"eth0":{"area":"0.0.0.1","network-type":"point-to-point","hello-interval":1,"authentication":{"mode":"simple","key-chain":"kc1"}}}}}}`
	tests := []struct {
		name, chain string
		works       bool
	}{
		{name: "no usable key", chain: emptyChain},
		{name: "a good key", chain: goodSimpleChain, works: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				backend := &sentByInterfaceBackend{}
				eng := newEngine(transport.New(backend))
				defer eng.shutdown()
				eng.setConfig(uncheckedConfig(t, text+tt.chain+interfaces))
				addressedTopology(eng)
				require.NoError(t, eng.openInterfaces())
				transit, peer := vlArea(t, "0.0.0.1"), vlRID(t, "10.0.0.2")
				far := netip.MustParseAddr("192.0.2.2")
				eng.onVirtualLinksResolved([]ospfspf.VirtualNeighborResult{{
					TransitArea: transit, Neighbor: peer, Reachable: true, Cost: 10, Address: far,
					NextHops: []ospfspf.NextHop{{Addr: far, Interface: "eth0"}},
				}})
				link := virtualLinkName(virtualLinkKey{transit: transit, neighbor: peer})
				egress, _, _, routed := eng.virtualLinkRoute(link)
				require.True(t, routed, "the virtual link has no route, so this test proves nothing")
				require.Equal(t, "eth0", egress)

				err := eng.sendVirtualLink(link, plainHello())
				target, _, taken := eng.receiveTarget(vlIfindex(t, &backend.fakeBackend, "eth0"),
					Header{RouterID: peer, AreaID: types.BackboneArea})
				if !tt.works {
					require.Error(t, err)
					backend.requireNothingSent(t, "with no usable key", "eth0")
					require.False(t, taken, "a virtual-link packet was taken for %s", target)
					return
				}
				require.NoError(t, err)
				require.True(t, taken)
				require.Equal(t, link, target)
				require.True(t, slices.ContainsFunc(backend.packets(t, "eth0"), func(p packet.Packet) bool {
					return p.Header.AreaID == types.BackboneArea && p.Header.AuType == packet.AuTypeSimple
				}), "the packet of the virtual link did not leave signed")
			})
		})
	}
}
