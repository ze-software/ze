// VALIDATES: every way a configuration comes in refuses the same authentication faults with the
// same text and a fix that can be typed, and a valid one is accepted whatever the clock says.
// A password beside a signing digest is accepted only inside an accept-lifetime with an end,
// and signs under no digest mode. The last key is the one whose send-lifetime ends last, for
// the signer and the verifier. A clock that steps back stops an interface, and one released
// during an unplanned restart sends its Grace-LSA first.
// PREVENTS: a start that runs what a commit refuses, or refuses what a commit accepted because
// its clock is wrong, a captured password accepted for ever, and an expired chain whose two
// sides use different keys.

package ospf

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// longMD5Chain has an md5 secret one octet longer than the 16 that sign.
const longMD5Chain = `"kc1":{"key":{"1":{"algorithm":"md5","secret":"12345678901234567"}}}`

// findingsOf answers the findings of diags that carry code.
func findingsOf(diags []diagnostic.Diagnostic, code string) []diagnostic.Diagnostic {
	return slices.DeleteFunc(slices.Clone(diags), func(d diagnostic.Diagnostic) bool { return d.Code != code })
}

// setAuthClock moves the wall clock of the key store of eng by offset.
func setAuthClock(eng *engine, offset time.Duration) {
	eng.auth.mu.Lock()
	defer eng.auth.mu.Unlock()
	eng.auth.now = func() time.Time { return time.Now().Add(offset) }
}

// ospfSections is the delivery of the config text to the plugin.
func ospfSections(text string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: Namespace, Data: text}}
}

// TestEveryWayInRefusesTheSameFaults hands each fault to the callback of a commit and a reload,
// to the one of a start (a reload that adds ospf is one too), and to the check that `ze config
// validate` runs.
func TestEveryWayInRefusesTheSameFaults(t *testing.T) {
	const early, late = "2001-01-01T00:00:00Z", "2002-01-01T00:00:00Z"
	const digestMode = `,"authentication":{"mode":"hmac-sha-256","key-chain":"kc1"}`
	tests := []struct {
		name, chains, area, iface string
		want                      error
	}{
		{name: "no secret", chains: `"kc1":{"key":{"1":{"algorithm":"md5"}}}`, area: areaNamesChain, want: ErrKeySecretMissing},
		{
			name: "one good key and one with no secret", area: areaNamesChain, want: ErrKeySecretMissing,
			chains: `"kc1":{"key":{"1":{"algorithm":"md5","secret":"goodsecret"},"2":{"algorithm":"md5"}}}`,
		},
		{name: "inverted send-lifetime", chains: keyWithLifetime(leafSendLifetime, late, early), area: areaNamesChain, want: ErrKeyLifetimeInverted},
		{name: "inverted accept-lifetime", chains: keyWithLifetime(leafAcceptLifetime, late, early), area: areaNamesChain, want: ErrKeyLifetimeInverted},
		{name: "unreadable date", chains: keyWithLifetime(leafSendLifetime, "yesterday", late), area: areaNamesChain, want: ErrKeyLifetimeFormat},
		{name: "unknown algorithm", chains: `"kc1":{"key":{"1":{"algorithm":"sha3","secret":"goodsecret"}}}`, area: areaNamesChain, want: ErrKeyAlgorithm},
		{name: "password of 9 octets", chains: `"kc1":{"key":{"1":{"algorithm":"simple","secret":"123456789"}}}`, area: areaNamesChain, want: ErrSimplePasswordLen},
		{
			name: "extended-sequence with md5", area: areaNamesChain, want: ErrESNRequiresHMAC,
			chains: `"kc1":{"extended-sequence":true,"key":{"1":{"algorithm":"md5","secret":"goodsecret"}}}`,
		},
		{name: "key ID over one octet", chains: `"kc1":{"key":{"300":{"algorithm":"md5","secret":"goodsecret"}}}`, area: areaNamesChain, want: ErrKeyIDTooWide},
		{
			name: "a gap that is over", area: areaNamesChain, want: ErrKeyRolloverGap,
			chains: `"kc1":{"key":{"1":{"secret":"one","send-lifetime":{"end":"` + early + `"}},` +
				`"2":{"secret":"two","send-lifetime":{"start":"` + late + `"}}}}`,
		},
		{name: "a digest mode with a password", chains: goodSimpleChain, iface: digestMode, want: ErrAuthNoUsableKey},
		{
			name: "a digest mode with a password that signs first", iface: digestMode, want: ErrAuthNoUsableKey,
			chains: `"kc1":{"key":{"1":{"algorithm":"simple","secret":"password"},` +
				`"2":{"algorithm":"hmac-sha-256","secret":"new","send-lifetime":{"start":"` + early + `"}}}}`,
		},
		{
			name: "a digest mode with a password that signs after the digest", iface: digestMode, want: ErrAuthNoUsableKey,
			chains: `"kc1":{"key":{"1":{"algorithm":"hmac-sha-256","secret":"new","send-lifetime":{"end":"` + late + `"}},` +
				`"2":{"algorithm":"simple","secret":"password"}}}`,
		},
		{name: "a chain with no key", chains: emptyChain, area: areaNamesChain, want: ErrAuthNoUsableKey},
		{name: "a chain that does not exist", chains: goodMD5Chain, area: `,"authentication":{"key-chain":"other"}`, want: ErrAuthNoUsableKey},
		{name: "own chain under inherit", chains: goodMD5Chain, iface: `,"authentication":{"key-chain":"kc1"}`, want: ErrAuthNoUsableKey},
		{name: "a mode with no chain", iface: `,"authentication":{"mode":"md5"}`, want: ErrAuthNoUsableKey},
		{name: "mode none beside a chain", chains: goodMD5Chain, iface: `,"authentication":{"mode":"none","key-chain":"kc1"}`, want: ErrAuthNoneWithKeyChain},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			sections := ospfSections(eth0AuthConfig(tt.chains, tt.area, tt.iface))
			tx := sdk.NewConfigTx(ospfTransactionConfig{}, parseOSPFTransactionSections, func(ospfTransactionConfig) error {
				t.Error("a refused configuration was installed")
				return nil
			})
			expected := validateConfig(uncheckedConfig(t, sections[0].Data))
			require.ErrorIs(t, expected, tt.want)
			ways := map[string]func([]sdk.ConfigSection) error{
				"commit and reload":  tx.Verify,
				"start":              tx.Configure,
				"ze config validate": verifyOSPFConfigSections,
			}
			for way, check := range ways {
				err := check(sections)
				require.ErrorIs(t, err, tt.want, way)
				require.Equal(t, expected.Error(), err.Error(), way)
				refusal, ok := errors.AsType[*opererr.Error](err)
				require.True(t, ok, "%s: the refusal has no operator text: %v", way, err)
				verb, _, _ := strings.Cut(refusal.Fix(), " ")
				require.Contains(t, []string{"set", "delete", "rename"}, verb, "%s: %q cannot be typed", way, refusal.Fix())
			}
		})
	}
}

// TestValidConfigStartsWithAWrongClock: the clock of the router is at 1970, so every key of the
// chain seems to start later. The start accepts the configuration, holds the interface, and
// starts it when the clock is set.
func TestValidConfigStartsWithAWrongClock(t *testing.T) {
	const chain = `"kc1":{"key":{` +
		`"1":{"algorithm":"hmac-sha-256","secret":"old","send-lifetime":{"start":"1999-01-01T00:00:00Z","end":"1999-07-01T00:00:00Z"}},` +
		`"2":{"algorithm":"hmac-sha-256","secret":"new","send-lifetime":{"start":"1999-06-01T00:00:00Z"}}}}`
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		setAuthClock(eng, time.Until(time.Unix(0, 0)))
		tx := sdk.NewConfigTx(ospfTransactionConfig{}, parseOSPFTransactionSections, func(next ospfTransactionConfig) error {
			eng.setConfig(next.cfg)
			return nil
		})
		require.NoError(t, tx.Configure(ospfSections(eth0AuthConfig(chain, areaNamesChain, ""))))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))
		time.Sleep(5 * time.Second)
		synctest.Wait()
		backend.requireNothingSent(t, "while its clock was at 1970", "eth0")

		setAuthClock(eng, 0)
		time.Sleep(3 * time.Second)
		synctest.Wait()
		require.Empty(t, heldInterfaces(eng))
		sent := backend.packets(t, "eth0")
		require.NotEmpty(t, sent, "the interface stayed silent after the clock was set")
		for i := range sent {
			id, named := packet.AuthKeyID(sent[i].Header)
			require.True(t, named)
			require.Equal(t, uint32(2), id)
		}
	})
}

// TestUnfinishedUnusedChainHasNoGap: no interface uses kc2, and its middle key, which covers the
// time between the two others, has no secret yet.
func TestUnfinishedUnusedChainHasNoGap(t *testing.T) {
	chains := func(middleSecret string) string {
		return goodMD5Chain + `,"kc2":{"key":{` +
			`"1":{"secret":"one","send-lifetime":{"end":"2026-02-01T00:00:00Z"}},` +
			`"2":{` + middleSecret + `"send-lifetime":{"start":"2026-02-01T00:00:00Z","end":"2026-06-01T00:00:00Z"}},` +
			`"3":{"secret":"three","send-lifetime":{"start":"2026-06-01T00:00:00Z"}}}}`
	}
	for _, middleSecret := range []string{"", `"secret":"two",`} {
		cfg := uncheckedConfig(t, eth0AuthConfig(chains(middleSecret), areaNamesChain, ""))
		require.NoError(t, validateConfig(cfg), "middle key: %q", middleSecret)
	}
}

// TestPasswordWithNoEndIsRefusedBesideADigest: the password has no accept-lifetime. It is
// accepted while it signs, and refused as a wrong AuType once the digest does. The digest is
// accepted at both times.
func TestPasswordWithNoEndIsRefusedBesideADigest(t *testing.T) {
	s := newAuthStore()
	s.configure(lifetimeAuthCfg(
		keyConfig{KeyID: 1, Algorithm: packet.AuthSimple, Secret: "password"},
		keyConfig{KeyID: 2, Algorithm: packet.AuthHMACSHA256, Secret: "new", SendLifetime: lifetimeConfig{Start: "2026-05-15T00:00:00Z"}},
	))
	digest := signedHelloWith(t, packet.AuthKey{KeyID: 2, Algorithm: packet.AuthHMACSHA256, Secret: []byte("new")}, 1)
	for now, want := range map[string]string{"2026-05-01T00:00:00Z": "", "2026-05-20T00:00:00Z": "autype-mismatch"} {
		s.now = func() time.Time { return rfc3339(t, now) }
		reason, pass := s.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, passwordHello(t))
		require.Equal(t, want, reason, now)
		require.Equal(t, want == "", pass, now)
		reason, pass = s.verify("eth0", ridOf("10.0.0.3"), [4]byte{}, digest)
		require.True(t, pass, "%s: %s", now, reason)
	}
}

func TestDoctorNamesTheEndOfAnAcceptedPassword(t *testing.T) {
	cfg := uncheckedConfig(t, eth0AuthConfig(`"kc1":{"key":{`+
		`"1":{"algorithm":"simple","secret":"password","accept-lifetime":{"end":"2026-07-01T00:00:00Z"}},`+
		`"2":{"algorithm":"hmac-sha-256","secret":"new","send-lifetime":{"start":"2026-05-15T00:00:00Z"}}}}`, areaNamesChain, ""))
	at := func(now string) []diagnostic.Diagnostic {
		return findingsOf(keyChainDiagnostics(&cfg, rfc3339(t, now)), codeOSPFAuthPasswordAccepted)
	}
	require.Empty(t, at("2026-05-01T00:00:00Z"), "the password signs, so no digest is beside it")
	found := at("2026-06-01T00:00:00Z")
	require.Len(t, found, 1)
	require.Contains(t, found[0].Message, "2026-07-01T00:00:00Z")
	require.Equal(t, "delete ospf key-chains kc1 key 1", found[0].Fix)
	require.Empty(t, at("2026-07-01T00:00:00Z"))
}

// TestLastKeyIsTheOneThatStopsLast: every send-lifetime is over, and the key that started
// last stopped long before the other one. Its accept-lifetime is still open. The signer uses
// the key that stopped last, and the verifier accepts that key.
func TestLastKeyIsTheOneThatStopsLast(t *testing.T) {
	long := keyConfig{
		KeyID: 1, Algorithm: packet.AuthHMACSHA256, Secret: "long",
		SendLifetime:   lifetimeConfig{Start: "2026-01-01T00:00:00Z", End: "2026-10-01T00:00:00Z"},
		AcceptLifetime: lifetimeConfig{Start: "2026-01-01T00:00:00Z", End: "2026-10-01T00:00:00Z"},
	}
	short := lifetimeConfig{Start: "2026-02-01T00:00:00Z", End: "2026-03-01T00:00:00Z"}
	open := lifetimeConfig{Start: "2026-02-01T00:00:00Z", End: "2027-06-01T00:00:00Z"}
	tests := map[string]keyConfig{
		"a short digest inside":   {KeyID: 2, Algorithm: packet.AuthMD5, Secret: "short", SendLifetime: short, AcceptLifetime: open},
		"a short password inside": {KeyID: 2, Algorithm: packet.AuthSimple, Secret: "password", SendLifetime: short, AcceptLifetime: open},
	}
	for name, nested := range tests {
		t.Run(name, func(t *testing.T) {
			s := newAuthStore()
			s.now = func() time.Time { return rfc3339(t, "2026-12-01T00:00:00Z") }
			s.configure(lifetimeAuthCfg(long, nested))
			key, auType, _, _, ok := s.signKey("eth0")
			require.True(t, ok)
			require.Equal(t, packet.AuTypeCryptographic, auType)
			require.Equal(t, uint32(1), key.KeyID)
			reason, pass := s.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, signedHelloWith(t, key, 1))
			require.True(t, pass, reason)
		})
	}
}

func TestDoctorReportsKeyChainsThatDoNotWorkAsWritten(t *testing.T) {
	const unused = `"kc2":{"key":{"1":{"algorithm":"md5"}}}`
	const other = `"kc2":{"key":{"1":{"algorithm":"md5","secret":"other"}}}`
	tests := []struct{ name, chains, iface, says, fix string }{
		{name: "a long md5 secret", chains: longMD5Chain, says: "17 octets", fix: "set ospf key-chains kc1 key 1 algorithm hmac-sha-256"},
		{name: "a faulty chain that nothing uses", chains: goodMD5Chain + "," + unused, says: "has no secret", fix: "set ospf key-chains kc2 key 1 secret <secret>"},
		{
			name: "an own chain that inherit does not read", chains: goodMD5Chain + "," + other,
			iface: `,"authentication":{"mode":"inherit","key-chain":"kc2"}`, says: `signs with the key chain "kc1"`,
			fix: "set ospf interfaces interface eth0 authentication mode md5",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := uncheckedConfig(t, eth0AuthConfig(tt.chains, areaNamesChain, tt.iface))
			require.NoError(t, validateConfig(cfg))
			found := findingsOf(keyChainDiagnostics(&cfg, time.Now()), codeOSPFAuthKeyChain)
			require.Len(t, found, 1)
			require.Contains(t, found[0].Message, tt.says)
			require.Equal(t, tt.fix, found[0].Fix)
		})
	}
	good := uncheckedConfig(t, eth0AuthConfig(goodMD5Chain, areaNamesChain, ""))
	require.Empty(t, keyChainDiagnostics(&good, time.Now()))
}

func TestDoctorWaitNamesTheWayOutOfAWrongClock(t *testing.T) {
	cfg := uncheckedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, ""))
	diags := authWaitDiagnostics(cfg, rfc3339(t, "1999-01-01T00:00:00Z"))
	require.Len(t, diags, 1)
	require.Contains(t, diags[0].Message, "NTP server")
	require.Equal(t, "delete ospf key-chains kc1 key 1 send-lifetime start", diags[0].Fix)
}

// TestClockStepsStopAndStartAnInterface: a clock that goes back before the key stops the
// running interface, and one step forward starts it again.
func TestClockStepsStopAndStartAnInterface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.setConfig(parsedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, "")))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		setAuthClock(eng, time.Hour)
		time.Sleep(3 * bootCountHelloInterval)
		synctest.Wait()
		require.Empty(t, heldInterfaces(eng), "one step forward did not start the interface")
		require.NotEmpty(t, backend.packets(t, "eth0"))

		setAuthClock(eng, -time.Hour)
		time.Sleep(3 * bootCountHelloInterval)
		synctest.Wait()
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))
		require.Empty(t, eng.holdInterfacesWithNoOpenKey(), "the interface would be logged again")
		before := len(backend.packets(t, "eth0"))

		setAuthClock(eng, time.Hour)
		time.Sleep(3 * bootCountHelloInterval)
		synctest.Wait()
		require.Empty(t, heldInterfaces(eng))
		require.Greater(t, len(backend.packets(t, "eth0")), before)
	})
}

// TestLateInterfaceSendsItsGraceLSABeforeAHello: the key opens while the router is in an
// unplanned restart.
//
// RFC 3623 Section 5: "The grace-LSAs must be originated and be sent *before* the
// restarted router sends any OSPF Hello Packets."
func TestLateInterfaceSendsItsGraceLSABeforeAHello(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.setConfig(parsedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, "")))
		gr := grTestConfig()
		gr.RestarterSupport = grSupportPlannedAndUnplanned
		eng.gr.configure(gr)
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		time.Sleep(35 * time.Second)
		synctest.Wait()
		sent := backend.packets(t, "eth0")
		grace := slices.IndexFunc(sent, carriesGraceLSA)
		hello := slices.IndexFunc(sent, func(p packet.Packet) bool { return p.Header.Type == packet.PacketTypeHello })
		require.NotEqual(t, -1, grace, "no Grace-LSA left")
		require.NotEqual(t, -1, hello, "no Hello left")
		require.Less(t, grace, hello)
	})
}

// TestRemovedInterfaceSignsNothing: between a new config that ends OSPF on the interface, and
// drops its authentication in the same change, and the stop of the interface, the signer
// refuses it and never answers "no authentication" (AuTypeNull).
func TestRemovedInterfaceSignsNothing(t *testing.T) {
	without := func(iface string) ospfConfig { return parsedConfig(t, eth0AuthConfig("", "", iface)) }
	removed := without("")
	removed.Interfaces = nil
	loopback := without("")
	loopback.Interfaces[0].NetworkType = types.NetworkLoopback
	tests := map[string]ospfConfig{
		"removed":  removed,
		"passive":  without(`,"passive":true`),
		"disabled": without(`,"enabled":false`),
		"loopback": loopback,
	}
	for name, next := range tests {
		t.Run(name, func(t *testing.T) {
			require.Empty(t, next.activeInterfaces())
			s := newAuthStore()
			s.configure(parsedConfig(t, eth0AuthConfig(goodSimpleChain, areaNamesChain, "")))
			s.configure(next)
			_, auType, _, _, ok := s.signKey("eth0")
			require.False(t, ok)
			require.NotEqual(t, packet.AuTypeNull, auType)
			reason, pass := s.verify("eth0", ridOf("10.0.0.2"), [4]byte{}, plainHello())
			require.False(t, pass)
			require.Equal(t, "no-usable-key", reason)
		})
	}
}

// TestDigestKeyWaitsForItsLifetimeAndTheBootCount: the interface is held until both came, in
// either order.
func TestDigestKeyWaitsForItsLifetimeAndTheBootCount(t *testing.T) {
	const before, after = "2000-01-01T00:00:00Z", "2000-01-01T00:01:00Z"
	cfg := parsedConfig(t, eth0AuthConfig(strings.Replace(waitingChain, "simple", "md5", 1), areaNamesChain, ""))
	for _, countFirst := range []bool{true, false} {
		s := newAuthStore()
		s.awaitBootCount()
		s.now = func() time.Time { return rfc3339(t, before) }
		s.configure(cfg)
		require.True(t, s.holdsInterface("eth0"))
		if countFirst {
			s.setBootCount(1, nil)
		} else {
			s.now = func() time.Time { return rfc3339(t, after) }
		}
		require.True(t, s.holdsInterface("eth0"), "started with one of the two, count first: %v", countFirst)
		s.setBootCount(1, nil)
		s.now = func() time.Time { return rfc3339(t, after) }
		require.False(t, s.holdsInterface("eth0"))
	}
}

// TestHeldInterfaceThroughLinkReloadAndRemoval: a held interface is on the waiting list once
// after its link went down and up and after a reload, and leaves it when it is removed.
func TestHeldInterfaceThroughLinkReloadAndRemoval(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		cfg := parsedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, ""))
		eng.setConfig(cfg)
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		ifindex := vlIfindex(t, &backend.fakeBackend, "eth0")
		eng.onInterfaceDown(ifindex, "eth0")
		eng.onInterfaceUp(ifindex, "eth0")
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))
		eng.reconcile(cfg)
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))
		cfg.Interfaces = nil
		eng.reconcile(cfg)
		require.Empty(t, heldInterfaces(eng))
		time.Sleep(35 * time.Second)
		synctest.Wait()
		backend.requireNothingSent(t, "after it was removed while held", "eth0")
	})
}
