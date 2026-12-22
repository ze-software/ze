// Design: docs/architecture/isis/isis-10-auth.md -- a key chain with no usable key.
// Related: auth_wiring.go -- signOrDrop and verifyFrame, the two drop sites
// Related: lsdb_wiring.go -- originate, refreshOwnLSPs and holdOwnLSP

package isis

import (
	"bytes"
	"log/slog"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/circuit"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// The instants the key windows of these tests are written around.
const (
	keyWindowStart = "2026-03-01T00:00:00Z"
	keyWindowRoll  = "2026-04-01T00:00:00Z"
	keyWindowEnd   = "2026-05-01T00:00:00Z"
)

const (
	firstSecret  = "first-secret-value"
	secondSecret = "second-secret-value"
)

// keyClock is the engine clock of a test. The engine goroutines read it while the
// test moves it.
type keyClock struct{ unix atomic.Int64 }

func (c *keyClock) now() time.Time { return time.Unix(c.unix.Load(), 0).UTC() }

// set moves the clock to d after the instant at.
func (c *keyClock) set(t *testing.T, at string, d time.Duration) {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339, at)
	require.NoError(t, err)
	c.unix.Store(parsed.Add(d).Unix())
}

// windowedKey is one key valid from start to end in both directions.
func windowedKey(id uint16, secret, start, end string) KeyConfig {
	return KeyConfig{
		KeyID: id, Algorithm: "hmac-sha-256", Secret: secret,
		SendStart: start, SendEnd: end, AcceptStart: start, AcceptEnd: end,
	}
}

// oneChainConfig protects Level 1 and the Level-1 hellos of eth0 with one chain.
func oneChainConfig(t *testing.T, keys ...KeyConfig) Config {
	t.Helper()
	cfg, err := parseISISConfig(sec(`{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l1"}}`))
	require.NoError(t, err)
	cfg.KeyChains = []KeyChainConfig{{Name: "area", Keys: keys}}
	cfg.Level1AuthKeyChain = "area"
	cfg.Interfaces = []InterfaceConfig{{Name: "eth0", Level1: LevelInterfaceConfig{AuthKeyChain: "area"}}}
	return cfg
}

// idleEngine is an engine with a clock and one broadcast circuit, and no goroutine.
func idleEngine(t *testing.T, cfg Config) (*engine, *keyClock) {
	t.Helper()
	eng := newEngine(transport.New(&fakeBackend{}))
	clock := &keyClock{}
	clock.set(t, keyWindowStart, time.Hour)
	eng.authNow = clock.now
	eng.setConfig(cfg)
	eng.registerTestCircuit(t, "eth0", 10)
	return eng, clock
}

func sha256Key(id uint16, secret string) packet.Key {
	return packet.Key{Algorithm: packet.AuthAlgoHMACSHA256, KeyID: id, Secret: []byte(secret)}
}

func ownLSPID(eng *engine, pnid uint8) types.LSPID {
	return types.NewLSPID(types.NewSourceID(eng.cfg.SystemID, pnid), 0)
}

// holdsStored asks holdOwnLSP about the bytes the Level-1 LSDB stores for id, as the
// flooder does.
func holdsStored(t *testing.T, eng *engine, id types.LSPID) bool {
	t.Helper()
	entry := eng.lsdb.Lookup(lsdb.Level1, id)
	require.NotNil(t, entry)
	return eng.holdOwnLSP(lsdb.Level1, entry.Raw())
}

// TestChainWithNoUsableKeyRejectsEveryPDU sends each PDU class, unsigned and signed
// with the configured secret, through verifyFrame while the chain has no key valid
// now.
//
// VALIDATES: every such PDU is rejected and counted, and the log names the chain and
// the reason.
// PREVENTS: an expired chain read as "no authentication configured", which let any
// neighbor in unsigned.
func TestChainWithNoUsableKeyRejectsEveryPDU(t *testing.T) {
	chains := map[string]KeyConfig{
		"expired":       windowedKey(1, firstSecret, "", keyWindowStart),
		"not yet valid": windowedKey(1, firstSecret, keyWindowEnd, ""),
		"dropped key":   {KeyID: 1, Algorithm: "hmac-sha-256"},
	}
	pdus := map[string][]byte{
		"LAN hello": authTestLANHello(),
		"P2P hello": authTestP2PHello(),
		"LSP":       authTestLSP(levelOne),
		"CSNP":      authTestSNP(levelOne, true),
		"PSNP":      authTestSNP(levelOne, false),
	}
	for chainName, key := range chains {
		for pduName, pdu := range pdus {
			t.Run(chainName+" "+pduName, func(t *testing.T) {
				eng, _ := idleEngine(t, oneChainConfig(t, key))
				failures := &countingVec{counts: map[string]float64{}}
				eng.authFailures = failures
				var log bytes.Buffer
				eng.log = slog.New(slog.NewTextHandler(&log, nil))

				signed, err := packet.SignPDU(pdu, sha256Key(1, firstSecret))
				require.NoError(t, err)
				assert.False(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: pdu}), "unsigned PDU accepted")
				assert.False(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: signed}), "PDU signed with a key that is not valid now accepted")

				total := 0.0
				for _, n := range failures.counts {
					total += n
				}
				assert.InDelta(t, 2.0, total, 0)
				lines := warnLines(log.String())
				require.Len(t, lines, 1, "the second rejection is rate-limited")
				assert.Contains(t, lines[0], "key-chain=area")
				assert.Contains(t, lines[0], noAcceptKeyReason)
				assert.Contains(t, lines[0], codeNoUsableKey)
				assert.NotContains(t, log.String(), firstSecret)
			})
		}
	}
}

// TestP2PHelloNeedsAuthenticationWhenOneLevelHasAChain configures a hello chain at
// one level of a point-to-point circuit.
//
// VALIDATES: an unsigned P2P Hello is rejected, whether that chain has a valid key
// or not, and the Hello Ze sends is signed whichever level is negotiated.
// PREVENTS: a Hello that Ze sends unsigned and a neighbor with the same config
// refuses, so the adjacency never forms.
func TestP2PHelloNeedsAuthenticationWhenOneLevelHasAChain(t *testing.T) {
	cfg := oneChainConfig(t, windowedKey(1, firstSecret, keyWindowStart, keyWindowEnd))
	// The circuit forms both levels: a chain on a level never formed has no effect.
	cfg.Level = LevelL1L2
	cfg.Interfaces[0].Level = LevelL1L2
	cfg.Interfaces[0].Level1.AuthKeyChain = ""
	cfg.Interfaces[0].Level2.AuthKeyChain = "area"
	eng, clock := idleEngine(t, cfg)

	assert.False(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: authTestP2PHello()}))
	for _, level := range []adjacency.Level{adjacency.Level1, adjacency.Level2} {
		signed := eng.signHelloPDU("eth0", level, authTestP2PHello())
		require.NoError(t, packet.VerifyPDU(signed, []packet.Key{sha256Key(1, firstSecret)}))
		assert.True(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: signed}))
	}
	// The LAN Hello of the level with no chain stays unauthenticated.
	assert.True(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: authTestLANHello()}))
	assert.Equal(t, authTestLANHello(), eng.signHelloPDU("eth0", adjacency.Level1, authTestLANHello()))

	clock.set(t, keyWindowEnd, time.Hour)
	assert.False(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: authTestP2PHello()}))
	assert.Nil(t, eng.signHelloPDU("eth0", adjacency.Level1, authTestP2PHello()))
}

// isisPDUs returns the IS-IS PDUs of type pt that went out on capture. An ISO 9542
// ISH is not one.
func isisPDUs(capture *protocolCapture, pt packet.PDUType) [][]byte {
	capture.mu.Lock()
	defer capture.mu.Unlock()
	var out [][]byte
	for _, sent := range capture.sent {
		if len(sent) <= offPDUType || sent[0] == packet.ESISProtocolDiscriminator {
			continue
		}
		if packet.PDUType(sent[offPDUType]&pduTypeMask) == pt {
			out = append(out, bytes.Clone(sent))
		}
	}
	return out
}

// TestNothingIsSentUntilAKeyIsActive runs an engine whose only key starts later, on
// a LAN and on a point-to-point circuit, then moves the clock into the key window.
//
// VALIDATES: no Hello, LSP, CSNP or PSNP goes out while no key is active. Once a key
// is active each one goes out signed, the own LSP included, and the acknowledgement
// owed from before is sent.
// PREVENTS: a fall back to unsigned PDUs, and a node that stays silent after its key
// starts.
func TestNothingIsSentUntilAKeyIsActive(t *testing.T) {
	for circuitType, helloType := range map[string]packet.PDUType{
		"broadcast": packet.PDUTypeL1LANHello, "point-to-point": packet.PDUTypeP2PHello,
	} {
		t.Run(circuitType, func(t *testing.T) {
			window := `{"start":"` + keyWindowRoll + `"}`
			parsed, _, err := parseRuntimeConfig([]sdk.ConfigSection{{Root: configRoot, Data: `{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l1",` +
				`"key-chains":{"area":{"key":{"1":{"algorithm":"hmac-sha-256","secret":"` + firstSecret + `","send-lifetime":` + window + `,"accept-lifetime":` + window + `}}}},` +
				`"level-1":{"key-chain":"area"},` +
				`"interfaces":{"interface":{"eth0":{"level":"l1","circuit-type":"` + circuitType + `","level-1":{"key-chain":"area"}}}}}}`}})
			require.NoError(t, err)
			backend := &protocolBackend{circuits: make(map[string]*protocolCapture)}
			eng := newEngine(transport.New(backend))
			clock := &keyClock{}
			clock.set(t, keyWindowStart, 0)
			eng.authNow = clock.now
			eng.setConfig(parsed.cfg)
			require.NoError(t, eng.openCircuits())
			t.Cleanup(eng.shutdown)
			c := protocolLiveCircuit(t, eng, "eth0")
			capture := protocolCaptureFor(t, backend, "eth0")
			fc, ok := eng.floodCircuitFor("eth0")
			require.True(t, ok)

			// A neighbor's LSP arrives, so this node owes an acknowledgement.
			raw := authTestLSP(levelOne)
			decoded, err := packet.DecodePDU(raw)
			require.NoError(t, err)
			require.True(t, eng.flooder.ReceiveLSP(fc.ID, fc.P2P, decoded.LSP, raw).Stored)

			sendAll := func() error {
				eng.ageOnce()
				eng.originate()
				eng.flooder.FloodTick()
				eng.flooder.SendCSNP(fc, lsdb.Level1, eng.ownSourceID())
				eng.psnpTick()
				return c.SendHello(adjacency.Level1)
			}
			require.ErrorIs(t, sendAll(), circuit.ErrHelloNotSigned)
			classes := []packet.PDUType{helloType, packet.PDUTypeL1LSP, packet.PDUTypeL1CSNP, packet.PDUTypeL1PSNP}
			for _, pt := range classes {
				assert.Empty(t, isisPDUs(capture, pt), "%s sent with no active key", pt)
			}
			assert.Nil(t, eng.lsdb.Lookup(lsdb.Level1, ownLSPID(eng, 0)), "an LSP that could not be signed was stored")
			capture.mu.Lock()
			total := len(capture.sent)
			capture.mu.Unlock()
			assert.Zero(t, total, "a frame, the ISO 9542 ISH included, went out with no active key")

			clock.set(t, keyWindowRoll, time.Hour)
			require.NoError(t, sendAll())
			for _, pt := range classes {
				sent := isisPDUs(capture, pt)
				if assert.NotEmpty(t, sent, "%s not sent once a key is active", pt) {
					assert.NoError(t, packet.VerifyPDU(sent[len(sent)-1], []packet.Key{sha256Key(1, firstSecret)}))
				}
			}
			own := eng.lsdb.Lookup(lsdb.Level1, ownLSPID(eng, 0))
			require.NotNil(t, own)
			assert.NoError(t, packet.VerifyPDU(own.Raw(), []packet.Key{sha256Key(1, firstSecret)}))
		})
	}
}

// TestKeyChangeReoriginatesOwnLSPs changes the signing key by a commit and by a
// timed rollover, and changes nothing else.
//
// VALIDATES: the own LSP and the pseudo-node LSP are signed again with the new key,
// once, at the next periodic pass.
// PREVENTS: LSPs that keep the old signature until the next refresh, which a peer
// that dropped the old key refuses.
func TestKeyChangeReoriginatesOwnLSPs(t *testing.T) {
	first := windowedKey(1, firstSecret, "", keyWindowRoll)
	second := windowedKey(2, secondSecret, keyWindowRoll, "")
	replaced := windowedKey(1, secondSecret, "", keyWindowRoll)
	cases := map[string]struct {
		change func(*testing.T, *engine, *keyClock)
		want   packet.Key
	}{
		"commit": {
			change: func(t *testing.T, eng *engine, _ *keyClock) {
				t.Helper()
				eng.setConfig(oneChainConfig(t, replaced, second))
			},
			want: sha256Key(1, secondSecret),
		},
		"timed rollover": {
			change: func(t *testing.T, _ *engine, clock *keyClock) {
				t.Helper()
				clock.set(t, keyWindowRoll, time.Hour)
			},
			want: sha256Key(2, secondSecret),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			eng, clock := idleEngine(t, oneChainConfig(t, first, second))
			pnid := eng.allocatePseudonodeID("eth0", lsdb.Level1)
			pass := func() {
				eng.refreshOwnLSPs()
				eng.originatePseudonode(eng.circuitByName["eth0"], adjacency.Level1, lsdb.Level1, pnid)
			}
			eng.originate()
			pass()
			ids := []types.LSPID{ownLSPID(eng, 0), ownLSPID(eng, pnid)}
			before := make([]types.SequenceNumber, len(ids))
			for i, id := range ids {
				entry := eng.lsdb.Lookup(lsdb.Level1, id)
				require.NotNil(t, entry)
				require.NoError(t, packet.VerifyPDU(entry.Raw(), []packet.Key{sha256Key(1, firstSecret)}))
				before[i] = entry.Sequence()
			}

			tc.change(t, eng, clock)
			for _, id := range ids {
				assert.True(t, holdsStored(t, eng, id), "an LSP with the old signature may still go out")
			}
			pass()
			pass()
			for i, id := range ids {
				entry := eng.lsdb.Lookup(lsdb.Level1, id)
				assert.NoError(t, packet.VerifyPDU(entry.Raw(), []packet.Key{tc.want}))
				assert.Equal(t, before[i]+1, entry.Sequence(), "want exactly one new LSP")
				assert.False(t, holdsStored(t, eng, id))
			}
		})
	}
}

// TestStoredUnsignedLSPIsHeldWhenAChainIsConfigured commits a chain with no active
// key over an engine that already stores an unsigned own LSP.
//
// VALIDATES: the unsigned LSP is held until it is signed.
// PREVENTS: the flood timer resending an LSP stored before authentication was on.
func TestStoredUnsignedLSPIsHeldWhenAChainIsConfigured(t *testing.T) {
	open := oneChainConfig(t)
	open.KeyChains = nil
	open.Level1AuthKeyChain = ""
	open.Interfaces[0].Level1.AuthKeyChain = ""
	eng, clock := idleEngine(t, open)
	eng.originate()
	id := ownLSPID(eng, 0)
	require.NotNil(t, eng.lsdb.Lookup(lsdb.Level1, id))
	require.False(t, holdsStored(t, eng, id))

	eng.setConfig(oneChainConfig(t, windowedKey(1, firstSecret, keyWindowRoll, "")))
	eng.originate()
	assert.True(t, holdsStored(t, eng, id))

	clock.set(t, keyWindowRoll, time.Hour)
	assert.True(t, holdsStored(t, eng, id), "the stored LSP is still the unsigned one")
	eng.refreshOwnLSPs()
	assert.False(t, holdsStored(t, eng, id))
	assert.NoError(t, packet.VerifyPDU(eng.lsdb.Lookup(lsdb.Level1, id).Raw(), []packet.Key{sha256Key(1, firstSecret)}))
}

// TestPseudonodePurgeWaitsForAKey gives up a pseudo-node while no key is active.
//
// VALIDATES: the purge is not stored unsigned, and the aging tick sends it once a
// key is active.
// PREVENTS: a pseudo-node LSP that peers keep until it ages out.
func TestPseudonodePurgeWaitsForAKey(t *testing.T) {
	eng, clock := idleEngine(t, oneChainConfig(t, windowedKey(1, firstSecret, "", keyWindowRoll)))
	pnid := eng.allocatePseudonodeID("eth0", lsdb.Level1)
	id := ownLSPID(eng, pnid)
	eng.originatePseudonode(eng.circuitByName["eth0"], adjacency.Level1, lsdb.Level1, pnid)
	require.NotNil(t, eng.lsdb.Lookup(lsdb.Level1, id))

	clock.set(t, keyWindowRoll, time.Hour)
	eng.purgeLocalPseudonode(lsdb.Level1, "eth0")
	eng.refreshPseudonodes()
	assert.False(t, eng.lsdb.Lookup(lsdb.Level1, id).IsPurged())
	assert.True(t, holdsStored(t, eng, id))

	clock.set(t, keyWindowStart, time.Hour)
	eng.refreshPseudonodes()
	entry := eng.lsdb.Lookup(lsdb.Level1, id)
	assert.True(t, entry.IsPurged())
	assert.NoError(t, packet.VerifyPDU(entry.Raw(), []packet.Key{sha256Key(1, firstSecret)}))
	assert.False(t, holdsStored(t, eng, id))
}

// TestSigningFailureDropsThePDU gives a cleartext chain a password longer than an
// authentication TLV can hold.
//
// VALIDATES: the PDU is dropped, and the log names the chain and not the password.
func TestSigningFailureDropsThePDU(t *testing.T) {
	long := strings.Repeat("p", 255)
	eng, _ := idleEngine(t, oneChainConfig(t, KeyConfig{KeyID: 1, Algorithm: "cleartext", Secret: long}))
	var log bytes.Buffer
	eng.log = slog.New(slog.NewTextHandler(&log, nil))
	assert.Nil(t, eng.signLevelPDU(authTestLSP(levelOne)))
	require.Len(t, warnLines(log.String()), 1)
	assert.Contains(t, log.String(), "key-chain=area")
	assert.Contains(t, log.String(), noSendKeyReason)
	assert.NotContains(t, log.String(), long)
}

// TestCircuitWithNoUsableKeyIsReportedAuthenticated covers `show isis interface`.
//
// VALIDATES: a circuit whose chain has no usable key is reported authenticated,
// because it sends and accepts no unsigned Hello.
func TestCircuitWithNoUsableKeyIsReportedAuthenticated(t *testing.T) {
	ks := newKeyStore(oneChainConfig(t, KeyConfig{KeyID: 1, Algorithm: "hmac-sha-256"}))
	assert.True(t, ks.circuitAuthenticated("eth0"))
	assert.False(t, ks.circuitAuthenticated("eth1"))
}

// TestDoctorReportsAChainWithNoUsableKey reads the finding from the config alone.
//
// VALIDATES: each direction with no valid key is one finding with its fix, a key with
// no secret is the one error the start refuses it with, and a chain nothing uses gives
// none.
func TestDoctorReportsAChainWithNoUsableKey(t *testing.T) {
	now, err := time.Parse(time.RFC3339, keyWindowRoll)
	require.NoError(t, err)
	key := windowedKey(4, firstSecret, "", keyWindowStart)
	key.AcceptEnd = ""
	cfg := oneChainConfig(t, key)

	diags := checkKeyChains(cfg, now)
	require.Len(t, diags, 1)
	assert.Equal(t, codeNoUsableKey, diags[0].Code)
	assert.Contains(t, diags[0].Message, noSendKeyReason)
	assert.Equal(t, "delete isis key-chains area key 4 send-lifetime", diags[0].Fix)

	noSecret := checkKeyChains(oneChainConfig(t, KeyConfig{KeyID: 4, Algorithm: "hmac-sha-256"}), now)
	require.Len(t, noSecret, 1)
	assert.Equal(t, diagnostic.SeverityError, noSecret[0].Severity)
	assert.Equal(t, "ze config edit", noSecret[0].Fix, "no command can hold the secret, and a placeholder would be stored as the secret")
	assert.Contains(t, noSecret[0].Message, "Set the leaf isis key-chains area key 4 secret")

	assert.Empty(t, checkKeyChains(oneChainConfig(t, windowedKey(4, firstSecret, "", keyWindowEnd)), now))
	cfg.Level1AuthKeyChain = ""
	cfg.Interfaces = nil
	assert.Empty(t, checkKeyChains(cfg, now))
}

// TestSignerEqualComparesTheKeyAndNotTheChainName covers each field on its own.
//
// VALIDATES: any part of the key that reaches the wire makes two signers differ.
func TestSignerEqualComparesTheKeyAndNotTheChainName(t *testing.T) {
	base := pduSigner{state: signingReady, chain: "area", key: sha256Key(1, firstSecret)}
	renamed := base
	renamed.chain = "other"
	assert.True(t, base.equal(renamed))
	sha512 := base
	sha512.key.Algorithm = packet.AuthAlgoHMACSHA512
	for name, other := range map[string]pduSigner{
		"state":     {state: signingBlocked, key: base.key},
		"algorithm": sha512,
		"key-id":    {state: signingReady, key: sha256Key(2, firstSecret)},
		"secret":    {state: signingReady, key: sha256Key(1, secondSecret)},
	} {
		assert.False(t, base.equal(other), name)
	}
}
