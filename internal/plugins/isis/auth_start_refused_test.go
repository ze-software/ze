// Design: docs/architecture/isis/isis-10-auth.md -- the faults a start refuses, and the clock at 1970.
// Related: config_tx.go -- configParser, verifyISISConfig
// Related: auth_keystore.go -- validateKeyChain, refuseUnusableKey, refuseSendGap

package isis

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/circuit"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// keyArea1 is the path of key 1 of the chain chainSection builds.
const keyArea1 = "isis key-chains area key 1"

// keyChainFault is one invalid chain, with the problem and the fix every route names.
type keyChainFault struct {
	keys    string
	problem string
	fix     string
}

// keyChainFaults returns every fault of a chain in use whose answer does not depend on
// the clock.
func keyChainFaults() map[string]keyChainFault {
	faults := map[string]keyChainFault{
		"no key": {
			keys: "", problem: "isis key-chains area has no key", fix: "ze config edit",
		},
		"no secret": {
			keys: `"1":{"algorithm":"hmac-sha-256"}`, problem: keyArea1 + " has no secret", fix: "ze config edit",
		},
		"damaged secret": {
			keys:    `"1":{"algorithm":"hmac-sha-256","secret":"$9$"}`,
			problem: keyArea1 + " secret starts with $9$ and cannot be decoded",
			fix:     "delete " + keyArea1 + " secret",
		},
		"unknown algorithm": {
			keys:    `"1":{"algorithm":"rot13","secret":"` + firstSecret + `"}`,
			problem: keyArea1 + " algorithm rot13 is not an algorithm Ze knows",
			fix:     "set " + keyArea1 + " algorithm hmac-sha-256",
		},
		"password too long": {
			keys:    `"1":{"algorithm":"cleartext","secret":"` + strings.Repeat("p", 255) + `"}`,
			problem: keyArea1 + " secret is longer than 254 octets",
			fix:     "delete " + keyArea1 + " secret",
		},
	}
	for _, window := range []string{sendLifetimeLeaf, acceptLifetimeLeaf} {
		path := keyArea1 + " " + window
		faults[window+" start that cannot be read"] = keyChainFault{
			keys:    windowKey("1", window, "2026-13-01T00:00:00Z", ""),
			problem: path + " start is not a date and time in RFC 3339 format",
			fix:     "delete " + path + " start",
		}
		faults[window+" end that cannot be read"] = keyChainFault{
			keys:    windowKey("1", window, "", "never"),
			problem: path + " end is not a date and time in RFC 3339 format",
			fix:     "delete " + path + " end",
		}
		for name, start := range map[string]string{"before": keyWindowEnd, "equal to": keyWindowRoll} {
			faults[window+" end "+name+" its start"] = keyChainFault{
				keys:    windowKey("1", window, start, keyWindowRoll),
				problem: path + " end " + keyWindowRoll + " is not after " + path + " start " + start,
				fix:     "delete " + path + " end",
			}
		}
	}
	return faults
}

// interfaceChainSection is chainSection with the chain on an interface and on no level.
func interfaceChainSection(keys string) []sdk.ConfigSection {
	return []sdk.ConfigSection{{Root: configRoot, Data: `{"isis":{"net":"49.0001.0000.0000.0001.00",` +
		`"interfaces":{"interface":{"eth0":{"level-1":{"key-chain":"area"}}}},` +
		`"key-chains":{"area":{"key":{` + keys + `}}}}}`}}
}

// TestEveryRouteRefusesTheSameKeyChainFaults gives each fault to the verifier of
// `ze config validate`, to the parser of a commit and a reload, to the parser of a start,
// and to the verify callback of a running plugin.
//
// VALIDATES: each route refuses each fault with the same text, whether a level or an
// interface uses the chain. The text names the problem and the fix, and no secret.
// PREVENTS: a start that accepts a configuration a commit refuses, and then runs with a
// chain that signs nothing.
func TestEveryRouteRefusesTheSameKeyChainFaults(t *testing.T) {
	useOnLinkBackend(t)
	valid := `"1":{"algorithm":"hmac-sha-256","secret":"` + firstSecret + `"}`
	_, call := startISISRuntimeRollbackPluginWithBackend(t, false, chainSection(valid)[0].Data, &fakeBackend{})
	verify := func(sections []sdk.ConfigSection) error {
		return call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
			Sections: []rpc.ConfigSection{{Root: configRoot, Data: sections[0].Data}},
		})
	}
	parser := &configParser{now: time.Now}
	parse := func(sections []sdk.ConfigSection) error {
		_, _, err := parser.parse(sections)
		return err
	}

	for user, section := range map[string]func(string) []sdk.ConfigSection{
		"level": chainSection, "interface": interfaceChainSection,
	} {
		require.NoError(t, verifyISISConfig(section(valid)), "the valid chain of a %s", user)
		require.NoError(t, parser.start(parse, section(valid)), "the valid chain of a %s", user)
		for name, fault := range keyChainFaults() {
			t.Run(user+" "+name, func(t *testing.T) {
				sections := section(fault.keys)
				refusal := verifyISISConfig(sections)
				require.ErrorContains(t, refusal, fault.problem)
				require.ErrorContains(t, refusal, fault.fix)
				assert.NotContains(t, refusal.Error(), firstSecret)
				assert.NotContains(t, refusal.Error(), strings.Repeat("p", 255))

				want := refusal.Error()
				require.EqualError(t, parse(sections), want, "commit and reload")
				require.EqualError(t, parser.start(parse, sections), want, "start")
				require.ErrorContains(t, verify(sections), want, "verify callback")
			})
		}
	}
}

// TestStartIn1970SignsOnceTheClockIsSet starts with a valid configuration on a device
// whose clock reads 1970, before its only key is valid. It then sets the clock.
//
// VALIDATES: the start accepts the configuration and warns about nothing. No frame goes
// out in 1970. Once the clock is inside the key window each PDU goes out signed.
// PREVENTS: a device with no battery clock that refuses its own configuration, or that
// sends unsigned PDUs until the clock is set.
func TestStartIn1970SignsOnceTheClockIsSet(t *testing.T) {
	logged := captureISISLogger(t)
	clock := &keyClock{}
	require.Equal(t, 1970, clock.now().Year())
	window := `{"start":"` + keyWindowRoll + `"}`
	sections := []sdk.ConfigSection{{Root: configRoot, Data: `{"isis":{"net":"49.0001.0000.0000.0001.00","level":"l1",` +
		`"key-chains":{"area":{"key":{"1":{"algorithm":"hmac-sha-256","secret":"` + firstSecret + `","send-lifetime":` + window + `,"accept-lifetime":` + window + `}}}},` +
		`"level-1":{"key-chain":"area"},` +
		`"interfaces":{"interface":{"eth0":{"level":"l1","level-1":{"key-chain":"area"}}}}}}`}}
	parser := &configParser{now: clock.now}
	var started runtimeConfig
	require.NoError(t, parser.start(func(sections []sdk.ConfigSection) error {
		var err error
		started, _, err = parser.parse(sections)
		return err
	}, sections))
	assert.Empty(t, warnLines(logged.String()))

	backend := &protocolBackend{circuits: make(map[string]*protocolCapture)}
	eng := newEngine(transport.New(backend))
	eng.authNow = clock.now
	eng.setConfig(started.cfg)
	require.NoError(t, eng.openCircuits())
	t.Cleanup(eng.shutdown)
	c := protocolLiveCircuit(t, eng, "eth0")
	capture := protocolCaptureFor(t, backend, "eth0")
	fc, ok := eng.floodCircuitFor("eth0")
	require.True(t, ok)
	sendAll := func() error {
		eng.ageOnce()
		eng.originate()
		eng.flooder.FloodTick()
		eng.flooder.SendCSNP(fc, lsdb.Level1, eng.ownSourceID())
		return c.SendHello(adjacency.Level1)
	}

	require.ErrorIs(t, sendAll(), circuit.ErrHelloNotSigned)
	capture.mu.Lock()
	sentIn1970 := len(capture.sent)
	capture.mu.Unlock()
	assert.Zero(t, sentIn1970, "a frame went out before the key is valid")

	clock.set(t, keyWindowRoll, time.Hour)
	require.NoError(t, sendAll())
	for _, pt := range []packet.PDUType{packet.PDUTypeL1LANHello, packet.PDUTypeL1LSP, packet.PDUTypeL1CSNP} {
		sent := isisPDUs(capture, pt)
		require.NotEmpty(t, sent, "%s not sent once the clock is set", pt)
		for _, pdu := range sent {
			assert.NoError(t, packet.VerifyPDU(pdu, []packet.Key{sha256Key(1, firstSecret)}), "%s", pt)
		}
	}
}

// TestStartIn1970LogsAGapThatIsOver gives the parser a gap that ended in 2020, first with
// the clock at 1970, where it looks like a gap to come, then in 2026.
//
// VALIDATES: the start in 1970 accepts the configuration and logs the gap once, with its
// fix. A commit in 1970 refuses it. A commit and a start in 2026 accept it and log nothing.
// PREVENTS: a device with no battery clock that refuses at boot a configuration a commit
// accepted.
func TestStartIn1970LogsAGapThatIsOver(t *testing.T) {
	logged := captureISISLogger(t)
	clock := &keyClock{}
	parser := &configParser{now: clock.now}
	parse := func(sections []sdk.ConfigSection) error {
		_, _, err := parser.parse(sections)
		return err
	}
	const (
		oldEnd   = "2020-02-01T00:00:00Z"
		newStart = "2020-03-01T00:00:00Z"
		gapText  = "isis key-chains area key 2 send-lifetime start " + newStart + " is after " + keyArea1 + " send-lifetime end " + oldEnd
	)
	sections := chainSection(windowKey("1", sendLifetimeLeaf, "", oldEnd) + "," + windowKey("2", sendLifetimeLeaf, newStart, ""))

	require.NoError(t, parser.start(parse, sections))
	lines := warnLines(logged.String())
	require.Len(t, lines, 1)
	assert.Contains(t, lines[0], codeNoUsableKey)
	assert.Contains(t, lines[0], gapText)
	assert.Contains(t, lines[0], "set isis key-chains area key 2 send-lifetime start "+oldEnd)
	require.ErrorContains(t, parse(sections), gapText)

	clock.set(t, keyWindowStart, 0)
	require.NoError(t, parse(sections))
	require.NoError(t, parser.start(parse, sections))
	assert.Len(t, warnLines(logged.String()), 1, "a gap that is over was logged again")
}
