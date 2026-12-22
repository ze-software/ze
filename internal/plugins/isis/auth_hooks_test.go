// Design: docs/architecture/isis/isis-10-auth.md -- the verify hooks, and the refusals an operator reads.
// Related: auth_wiring.go -- setKeyStore, verifyFrame, warnNotSent
// Related: auth_warn.go -- authWarnKey
// Related: ish_auth.go -- signISHPDU

package isis

import (
	"bytes"
	"log/slog"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
)

// openChainConfig is oneChainConfig with no key chain at all.
func openChainConfig(t *testing.T) Config {
	t.Helper()
	cfg := oneChainConfig(t)
	cfg.KeyChains = nil
	cfg.Level1AuthKeyChain = ""
	cfg.Interfaces[0].Level1.AuthKeyChain = ""
	return cfg
}

// TestVerifyHooksFollowTheKeyChains commits a config with no key chain, one with a
// cleartext chain, then the first again, and dispatches an unsigned Hello and an
// unsigned ISH after each commit.
//
// VALIDATES: both hooks are on the dispatcher exactly while a chain is configured.
// With them neither PDU reaches its handler, and without them both do.
// PREVENTS: a chain added by a commit that protects nothing until a restart, and a
// removed chain that keeps the verify path in front of every PDU.
func TestVerifyHooksFollowTheKeyChains(t *testing.T) {
	eng, _ := idleEngine(t, openChainConfig(t))
	hellos, ishs := 0, 0
	eng.dispatch.register(packet.PDUTypeL1LANHello, func(transport.RawFrame) { hellos++ })
	eng.dispatch.ish = func(transport.RawFrame) { ishs++ }

	protected := oneChainConfig(t, KeyConfig{KeyID: 1, Algorithm: "cleartext", Secret: firstSecret})
	steps := []struct {
		name      string
		cfg       Config
		attached  bool
		delivered int // PDUs of each type delivered since the start of the test
	}{
		{name: "no chain", cfg: openChainConfig(t), delivered: 1},
		{name: "chain added", cfg: protected, attached: true, delivered: 1},
		{name: "chain removed", cfg: openChainConfig(t), delivered: 2},
	}
	for _, step := range steps {
		eng.setConfig(step.cfg)
		assert.Equal(t, step.attached, eng.dispatch.verify != nil, "%s: IS-IS verify hook", step.name)
		assert.Equal(t, step.attached, eng.dispatch.verifyISH != nil, "%s: ISH verify hook", step.name)

		eng.dispatch.dispatch(transport.RawFrame{IfIndex: 10, PDU: authTestLANHello()})
		eng.dispatch.dispatch(transport.RawFrame{IfIndex: 10, PDU: protocolPeerISH(t, "")})
		assert.Equal(t, step.delivered, hellos, "%s: Hellos delivered", step.name)
		assert.Equal(t, step.delivered, ishs, "%s: ISHs delivered", step.name)
	}
}

// TestHelloAndLevelWarningsHaveSeparateLimits drops an unsigned Level-1 Hello and an
// unsigned Level-1 LSP of one circuit, twice each, inside one limit interval.
//
// VALIDATES: each chain gets its own line, and the second drop of each is silent.
// PREVENTS: the line about the Hello chain hiding the one about the level chain, so
// an operator repairs one of them and still has no LSPs.
func TestHelloAndLevelWarningsHaveSeparateLimits(t *testing.T) {
	for name, tc := range map[string]struct {
		key  KeyConfig
		line string
	}{
		"no valid key": {key: windowedKey(1, firstSecret, "", keyWindowStart), line: "isis: PDU discarded, its key chain has no usable key"},
		"valid key":    {key: windowedKey(1, firstSecret, "", ""), line: "isis: auth verification failed, PDU discarded"},
	} {
		t.Run(name, func(t *testing.T) {
			eng, _ := idleEngine(t, oneChainConfig(t, tc.key))
			var log bytes.Buffer
			eng.log = slog.New(slog.NewTextHandler(&log, nil))
			for range 2 {
				assert.False(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: authTestLANHello()}))
				assert.False(t, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: authTestLSP(levelOne)}))
			}
			lines := warnLines(log.String())
			require.Len(t, lines, 2)
			for i, pt := range []string{"pdu-type=15", "pdu-type=18"} {
				assert.Contains(t, lines[i], tc.line)
				assert.Contains(t, lines[i], pt)
			}
		})
	}

	t.Run("not sent", func(t *testing.T) {
		eng, _ := idleEngine(t, oneChainConfig(t, windowedKey(1, firstSecret, "", keyWindowStart)))
		var log bytes.Buffer
		eng.log = slog.New(slog.NewTextHandler(&log, nil))
		for range 2 {
			assert.Nil(t, eng.signHelloPDU("eth0", adjacency.Level1, authTestLANHello()))
			assert.Nil(t, eng.signLevelPDU(authTestLSP(levelOne)))
		}
		lines := warnLines(log.String())
		require.Len(t, lines, 2)
		assert.Contains(t, lines[0], "interface=eth0")
		assert.Contains(t, lines[1], `interface=""`)
	})
}

// TestISHWithNoValidPasswordIsNotSentAndIsLogged asks for an ISH on a circuit whose
// cleartext password is over.
//
// VALIDATES: nothing is returned to send, and one line names the chain, the
// interface and the reason, and never the password.
// PREVENTS: a point-to-point link that stays down with nothing in the log.
func TestISHWithNoValidPasswordIsNotSentAndIsLogged(t *testing.T) {
	eng, _ := idleEngine(t, oneChainConfig(t, KeyConfig{
		KeyID: 1, Algorithm: "cleartext", Secret: firstSecret, SendEnd: keyWindowStart,
	}))
	var log bytes.Buffer
	eng.log = slog.New(slog.NewTextHandler(&log, nil))

	pdu, err := eng.signISHPDU("eth0", protocolPeerISH(t, ""))
	require.Error(t, err)
	assert.Nil(t, pdu)
	lines := warnLines(log.String())
	require.Len(t, lines, 1)
	for _, want := range []string{"isis: PDU not sent", noPasswordReason, codeNoUsableKey, "key-chain=area", "interface=eth0"} {
		assert.Contains(t, lines[0], want)
	}
	assert.NotContains(t, log.String(), firstSecret)
}

// TestDoctorReportsARefusedChainThatNothingUses gives a chain no level and no
// interface uses a window that ends before it starts.
//
// VALIDATES: it is still one error, because the commit refuses such a key in any
// chain. Only the gap rule and the no-valid-key warnings leave out unused chains.
func TestDoctorReportsARefusedChainThatNothingUses(t *testing.T) {
	now, err := time.Parse(time.RFC3339, keyWindowRoll)
	require.NoError(t, err)
	cfg := oneChainConfig(t, windowedKey(4, firstSecret, keyWindowEnd, keyWindowStart))
	cfg.Level1AuthKeyChain = ""
	cfg.Interfaces = nil
	diags := checkKeyChains(cfg, now)
	require.Len(t, diags, 1)
	assert.Equal(t, codeNoUsableKey, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
}
