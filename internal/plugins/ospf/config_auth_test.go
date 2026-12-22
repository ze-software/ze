// VALIDATES: a config whose key can never be used, or that leaves an OSPFv2 interface with
// authentication configured and no key, is refused with its fix. An interface that meets
// such a config anyway sends nothing, accepts nothing and starts once a config gives it a key.
// PREVENTS: an interface that the operator configured with authentication running without it.

package ospf

import (
	"bytes"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

const (
	goodSimpleChain = `"kc1":{"key":{"1":{"algorithm":"simple","secret":"password"}}}`
	goodMD5Chain    = `"kc1":{"key":{"1":{"algorithm":"md5","secret":"goodsecret"}}}`
	emptyChain      = `"kc1":{}`
	areaNamesChain  = `,"authentication":{"key-chain":"kc1"}`
)

// eth0AuthConfig is a config with the key chains chains and one interface, eth0. area and
// iface are what the area and the interface hold beside their own basics.
func eth0AuthConfig(chains, area, iface string) string {
	return `{"ospf":{"router-id":"10.0.0.1","key-chains":{` + chains + `},` +
		`"areas":{"area":{"0.0.0.0":{"area-id":"0.0.0.0"` + area + `}}},` +
		`"interfaces":{"interface":{"eth0":{"area":"0.0.0.0","network-type":"point-to-point","hello-interval":1` + iface + `}}}}}`
}

// uncheckedConfig parses text and does not validate it, as a config that reached the engine
// past the commit.
func uncheckedConfig(t *testing.T, text string) ospfConfig {
	t.Helper()
	cfg, err := parseOSPFConfig(ospfSec(text), nil)
	require.NoError(t, err)
	return cfg
}

// keyWithLifetime is the chain kc1 with one good key that holds the lifetime leaf.
func keyWithLifetime(leaf, start, end string) string {
	return `"kc1":{"key":{"7":{"algorithm":"md5","secret":"goodsecret","` + leaf + `":{"start":"` + start + `","end":"` + end + `"}}}}`
}

func TestUnusableAuthConfigIsRefused(t *testing.T) {
	const early, late = "2026-01-01T00:00:00Z", "2026-06-01T00:00:00Z"
	tests := []struct {
		name                string
		chains, area, iface string
		want                error
		says                []string
		fix                 string
	}{
		{
			name: "send lifetime ends before it starts", chains: keyWithLifetime("send-lifetime", late, early),
			want: ErrKeyLifetimeInverted, says: []string{`"kc1"`, "key 7", "send-lifetime", late, early},
			fix: "set ospf key-chains kc1 key 7 send-lifetime end 2027-06-01T00:00:00Z",
		},
		{
			name: "send lifetime ends when it starts", chains: keyWithLifetime("send-lifetime", early, early),
			want: ErrKeyLifetimeInverted, says: []string{`"kc1"`, "key 7", early},
			fix: "set ospf key-chains kc1 key 7 send-lifetime end 2027-01-01T00:00:00Z",
		},
		{
			name: "accept lifetime ends before it starts", chains: keyWithLifetime("accept-lifetime", late, early),
			want: ErrKeyLifetimeInverted, says: []string{`"kc1"`, "key 7", "accept-lifetime", late, early},
			fix: "set ospf key-chains kc1 key 7 accept-lifetime end 2027-06-01T00:00:00Z",
		},
		{
			name: "accept lifetime ends when it starts", chains: keyWithLifetime("accept-lifetime", early, early),
			want: ErrKeyLifetimeInverted, says: []string{`"kc1"`, "key 7", early},
			fix: "set ospf key-chains kc1 key 7 accept-lifetime end 2027-01-01T00:00:00Z",
		},
		{
			name: "key without a secret", chains: `"kc1":{"key":{"1":{"algorithm":"md5"}}}`,
			want: ErrKeySecretMissing, says: []string{`"kc1"`, "key 1"},
			fix: "set ospf key-chains kc1 key 1 secret <secret>",
		},
		{
			name: "a digest mode with a password", chains: goodSimpleChain,
			iface: `,"authentication":{"mode":"hmac-sha-256","key-chain":"kc1"}`,
			want:  ErrAuthNoUsableKey, says: []string{`"eth0"`, `"kc1"`, "hmac-sha-256", "in clear"},
			fix: "set ospf key-chains kc1 key 1 algorithm hmac-sha-256",
		},
		{
			name: "the area names a chain with no key", chains: emptyChain, area: areaNamesChain,
			want: ErrAuthNoUsableKey, says: []string{`"eth0"`, `"kc1" has no key`},
			fix: "set ospf key-chains kc1 key 1 secret <secret>",
		},
		{
			name: "the interface names a chain with no key", chains: emptyChain, iface: `,"authentication":{"mode":"md5","key-chain":"kc1"}`,
			want: ErrAuthNoUsableKey, says: []string{`"eth0"`, `"kc1" has no key`},
			fix: "set ospf key-chains kc1 key 1 secret <secret>",
		},
		{
			name: "the chain does not exist", chains: goodMD5Chain, area: `,"authentication":{"key-chain":"other"}`,
			want: ErrAuthNoUsableKey, says: []string{`"eth0"`, `"other" does not exist`},
			fix: "set ospf key-chains other key 1 secret <secret>",
		},
		{
			name: "the interface names a chain that inherit mode does not read", chains: goodSimpleChain,
			iface: `,"authentication":{"key-chain":"kc1"}`,
			want:  ErrAuthNoUsableKey, says: []string{`"eth0"`, "inherit", `"kc1"`},
			fix: "set ospf interfaces interface eth0 authentication mode simple",
		},
		{
			name: "a mode with no chain", iface: `,"authentication":{"mode":"hmac-sha-256"}`,
			want: ErrAuthNoUsableKey, says: []string{`"eth0"`, "hmac-sha-256"},
			fix: "set ospf interfaces interface eth0 authentication key-chain <name>",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			area := tt.area
			if tt.area+tt.iface == "" {
				// A commit judges the chains that are used, so the area uses this one.
				area = areaNamesChain
			}
			err := validateConfig(uncheckedConfig(t, eth0AuthConfig(tt.chains, area, tt.iface)))
			require.ErrorIs(t, err, tt.want)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "the refusal has no operator text: %v", err)
			text := refusal.Problem() + "\n" + refusal.Why()
			for _, want := range tt.says {
				require.Contains(t, text, want)
			}
			require.Equal(t, tt.fix, refusal.Fix())
		})
	}
}

func TestUsableAuthConfigIsAccepted(t *testing.T) {
	const early, late = "2026-01-01T00:00:00Z", "2026-06-01T00:00:00Z"
	tests := []struct{ name, chains, area, iface string }{
		{name: "no authentication"},
		{name: "mode none and no chain", iface: `,"authentication":{"mode":"none"}`},
		{name: "a chain with no key that nothing names", chains: emptyChain},
		{name: "a passive interface whose chain has no key", chains: emptyChain, area: areaNamesChain, iface: `,"passive":true`},
		{name: "a digest mode with a digest of another algorithm", chains: `"kc1":{"key":{"1":{"algorithm":"hmac-sha-256","secret":"goodsecret"}}}`, iface: `,"authentication":{"mode":"md5","key-chain":"kc1"}`},
		{name: "md5 secret of 17 octets, as before", chains: longMD5Chain, area: areaNamesChain},
		{name: "inherited chain", chains: goodMD5Chain, area: areaNamesChain, iface: `,"authentication":{"mode":"inherit"}`},
		{name: "own chain", chains: goodMD5Chain, iface: `,"authentication":{"mode":"md5","key-chain":"kc1"}`},
		{name: "send lifetime", chains: keyWithLifetime("send-lifetime", early, late), area: areaNamesChain},
		{name: "accept lifetime", chains: keyWithLifetime("accept-lifetime", early, late), area: areaNamesChain},
		{name: "md5 secret of 16 octets", chains: `"kc1":{"key":{"1":{"algorithm":"md5","secret":"1234567890123456"}}}`, area: areaNamesChain},
		{name: "hmac secret of 20 octets", chains: `"kc1":{"key":{"1":{"algorithm":"hmac-sha-256","secret":"12345678901234567890"}}}`, area: areaNamesChain},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.NoError(t, validateConfig(uncheckedConfig(t, eth0AuthConfig(tt.chains, tt.area, tt.iface))))
		})
	}
}

// TestShortKeyInsideALongOneOpensNoGap: key 1 signs from January to October, so key 2, which
// stops in March, leaves nothing uncovered before key 3 starts in August. With key 1 stopping
// in June there is a real gap, and it is refused.
func TestShortKeyInsideALongOneOpensNoGap(t *testing.T) {
	chain := func(firstStops string) string {
		return `"kc1":{"key":{` +
			`"1":{"secret":"one","send-lifetime":{"start":"2026-01-01T00:00:00Z","end":"` + firstStops + `"}},` +
			`"2":{"secret":"two","send-lifetime":{"start":"2026-02-01T00:00:00Z","end":"2026-03-01T00:00:00Z"}},` +
			`"3":{"secret":"three","send-lifetime":{"start":"2026-08-01T00:00:00Z","end":"2026-12-01T00:00:00Z"}}}}`
	}
	require.NoError(t, validateConfig(uncheckedConfig(t, eth0AuthConfig(chain("2026-10-01T00:00:00Z"), areaNamesChain, ""))))
	require.ErrorIs(t, validateConfig(uncheckedConfig(t, eth0AuthConfig(chain("2026-06-01T00:00:00Z"), areaNamesChain, ""))), ErrKeyRolloverGap)
}

// plainHello is an encoded Hello with no authentication (AuType 0).
func plainHello() []byte {
	p := packet.Packet{
		Header: packet.Header{Type: packet.PacketTypeHello, RouterID: ridOf("10.0.0.2"), AreaID: types.BackboneArea},
		Hello:  &packet.Hello{NetworkMask: [4]byte{255, 255, 255, 0}, HelloInterval: 1, DeadInterval: 40},
	}
	buf := make([]byte, p.EncodedLen())
	return buf[:p.WriteTo(buf, 0)]
}

// TestInterfaceWithNoUsableKeySignsAndAcceptsNothing drives the engine's sign and verify
// with configs the commit refuses. A virtual link signs and verifies with its transit
// interface's name, so the same two calls answer for it.
func TestInterfaceWithNoUsableKeySignsAndAcceptsNothing(t *testing.T) {
	tests := []struct{ name, chains, area, iface string }{
		{name: "chain with no key", chains: emptyChain, area: areaNamesChain},
		{name: "chain that does not exist", area: areaNamesChain},
		{name: "chain with one key and no secret", chains: `"kc1":{"key":{"1":{"algorithm":"md5"}}}`, area: areaNamesChain},
		{name: "own chain under inherit", chains: goodMD5Chain, iface: `,"authentication":{"key-chain":"kc1"}`},
		{name: "mode with no chain", iface: `,"authentication":{"mode":"md5"}`},
	}
	signed := signedHelloWith(t, packet.AuthKey{KeyID: 1, Algorithm: packet.AuthMD5, Secret: []byte("goodsecret")}, 1)
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			eng := newEngine(transport.New(&fakeBackend{}))
			defer eng.shutdown()
			eng.setConfig(uncheckedConfig(t, eth0AuthConfig(tt.chains, tt.area, tt.iface)))
			require.Nil(t, eng.signPacket("eth0", plainHello()))
			for _, wire := range [][]byte{plainHello(), signed} {
				reason, pass := eng.auth.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, wire)
				require.False(t, pass)
				require.Equal(t, "no-usable-key", reason)
			}
		})
	}
}

// TestInterfaceWithUsableKeySignsAndAccepts is the control of the test above: the same calls
// sign and accept with a good key, and send in clear with no authentication configured.
func TestInterfaceWithUsableKeySignsAndAccepts(t *testing.T) {
	keyed := newEngine(transport.New(&fakeBackend{}))
	defer keyed.shutdown()
	keyed.setConfig(uncheckedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, "")))
	wire := keyed.signPacket("eth0", plainHello())
	require.NotNil(t, wire)
	require.Equal(t, byte(packet.AuTypeSimple), wire[15])
	reason, pass := keyed.auth.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, wire)
	require.True(t, pass, reason)
	_, pass = keyed.auth.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, plainHello())
	require.False(t, pass, "a keyed interface accepted a packet with no authentication")

	open := newEngine(transport.New(&fakeBackend{}))
	defer open.shutdown()
	open.setConfig(uncheckedConfig(t, eth0AuthConfig("", "", "")))
	require.Equal(t, plainHello(), open.signPacket("eth0", plainHello()))
	reason, pass = open.auth.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, plainHello())
	require.True(t, pass, reason)
}

// TestInterfaceStartsOnceItHasAKey: an interface with no usable key does not start, and it
// starts and sends authenticated Hellos when a reload gives its chain a key.
func TestInterfaceStartsOnceItHasAKey(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.setConfig(uncheckedConfig(t, eth0AuthConfig(emptyChain, areaNamesChain, "")))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		eng.mu.Lock()
		held := slices.Clone(eng.helloHeld)
		eng.mu.Unlock()
		require.Equal(t, []string{"eth0"}, held)
		time.Sleep(3 * bootCountHelloInterval)
		synctest.Wait()
		backend.requireNothingSent(t, "with no usable key", "eth0")

		eng.reconcile(parsedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, "")))
		time.Sleep(3 * bootCountHelloInterval)
		synctest.Wait()
		sent := backend.packets(t, "eth0")
		require.NotEmpty(t, sent, "the interface stayed silent although it has a key")
		for i := range sent {
			require.Equal(t, packet.AuTypeSimple, sent[i].Header.AuType)
		}
	})
}

// TestNoUsableKeyIsReportedByDoctor: `ze doctor config` names the fault of a file that no way
// in accepts. The key store logs only an interface that waits for a send-lifetime, and names
// the time it waits for.
func TestNoUsableKeyIsReportedByDoctor(t *testing.T) {
	bad := uncheckedConfig(t, eth0AuthConfig(emptyChain, areaNamesChain, ""))
	require.Contains(t, diagCodes(bad), codeOSPFAuthNoUsableKey)
	good := uncheckedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, ""))
	require.NotContains(t, diagCodes(good), codeOSPFAuthNoUsableKey)

	previous := logger()
	t.Cleanup(func() { setLogger(previous) })
	var out bytes.Buffer
	setLogger(slog.New(slog.NewJSONHandler(&out, nil)))
	newAuthStore().configure(good)
	require.Empty(t, out.String())
	s := newAuthStore()
	s.now = func() time.Time { return rfc3339(t, "2000-01-01T00:00:00Z") }
	s.configure(uncheckedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, "")))
	line := out.String()
	require.Equal(t, 1, strings.Count(line, "\n"), "want one log line: %s", line)
	require.Contains(t, line, "eth0")
	require.Contains(t, line, "2000-01-01T00:00:30Z")
}
