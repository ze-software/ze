// Design: docs/architecture/isis/isis-10-auth.md -- windows, refusals and warnings of a key chain.
// Related: auth_keystore.go -- lifetime, refuseSendGap, withFormedChains, keyPath
// Related: config_tx.go -- configParser
// Related: ish_auth.go -- signISHPDU

package isis

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

// TestRolloverAtMidnightLeavesNoGap ends one key at 23:59:59 and starts the next at
// 00:00:00, then one second later.
//
// VALIDATES: the first is accepted and the second is refused, and a window holds the
// whole second it ends in, so a key signs at every instant of the rollover.
// PREVENTS: a commit refused for the most common way to write a rollover, and half a
// second in which no key signs.
func TestRolloverAtMidnightLeavesNoGap(t *testing.T) {
	const lastSecond = "2026-03-31T23:59:59Z"
	commit := func(start string) error {
		now, err := time.Parse(time.RFC3339, keyWindowStart)
		require.NoError(t, err)
		_, _, err = parseRuntimeConfigAt(chainSection(
			windowKey("1", sendLifetimeLeaf, "", lastSecond)+","+windowKey("2", sendLifetimeLeaf, start, "")), now)
		return err
	}
	require.NoError(t, commit(keyWindowRoll))
	require.ErrorContains(t, commit("2026-04-01T00:00:01Z"), "send-lifetime end "+lastSecond)

	chain := resolveChain(KeyChainConfig{Name: "area", Keys: []KeyConfig{
		windowedKey(1, firstSecret, "", lastSecond), windowedKey(2, secondSecret, keyWindowRoll, ""),
	}})
	roll, err := time.Parse(time.RFC3339, keyWindowRoll)
	require.NoError(t, err)
	for _, at := range []struct {
		time time.Time
		key  uint16
	}{
		{roll.Add(-time.Second), 1},
		{roll.Add(-time.Second / 2), 1},
		{roll.Add(-time.Nanosecond), 1},
		{roll, 2},
	} {
		key, ok := chain.activeKey(at.time)
		require.True(t, ok, "no key signs at %s", at.time)
		assert.Equal(t, at.key, key.KeyID, "at %s", at.time)
		accepted := chain.acceptKeys(at.time)
		require.Len(t, accepted, 1, "at %s", at.time)
		assert.Equal(t, at.key, accepted[0].KeyID, "at %s", at.time)
	}
}

// TestFractionalEndIsJudgedAsTheWindowHoldsIt ends one key half way through a second and
// starts the next at the second after it, then a little later.
//
// VALIDATES: the first is accepted and the second is refused, and the signing keys agree:
// a window holds the second it ends in and nothing of the next one. The refusal prints
// both times with their fraction.
// PREVENTS: a commit that accepts a part of a second in which no key signs.
func TestFractionalEndIsJudgedAsTheWindowHoldsIt(t *testing.T) {
	const (
		end   = "2026-03-31T23:59:59.5Z"
		later = "2026-04-01T00:00:00.4Z"
	)
	now, err := time.Parse(time.RFC3339, keyWindowStart)
	require.NoError(t, err)
	roll, err := time.Parse(time.RFC3339, keyWindowRoll)
	require.NoError(t, err)
	for start, gap := range map[string]bool{keyWindowRoll: false, later: true} {
		t.Run(start, func(t *testing.T) {
			_, _, err := parseRuntimeConfigAt(chainSection(
				windowKey("1", sendLifetimeLeaf, "", end)+","+windowKey("2", sendLifetimeLeaf, start, "")), now)
			chain := resolveChain(KeyChainConfig{Name: "area", Keys: []KeyConfig{
				windowedKey(1, firstSecret, "", end), windowedKey(2, secondSecret, start, ""),
			}})
			_, before := chain.activeKey(roll.Add(-time.Nanosecond))
			assert.True(t, before, "no key signs at the end of the second the first key ends in")
			_, signs := chain.activeKey(roll.Add(200 * time.Millisecond))
			assert.Equal(t, !gap, signs)
			if !gap {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, "send-lifetime start "+later+" is after")
			require.ErrorContains(t, err, "send-lifetime end "+end)
			require.ErrorContains(t, err, "set isis key-chains area key 2 send-lifetime start "+end)
		})
	}
}

// futureGapKeys are two keys with a year between their send windows. The year is far
// enough away that the answer is the same on any day the test runs.
func futureGapKeys() string {
	return windowKey("1", sendLifetimeLeaf, "", "2098-01-01T00:00:00Z") + "," +
		windowKey("2", sendLifetimeLeaf, "2099-01-01T00:00:00Z", "")
}

const futureGapText = "isis key-chains area key 2 send-lifetime start 2099-01-01T00:00:00Z is after " +
	"isis key-chains area key 1 send-lifetime end 2098-01-01T00:00:00Z"

// TestSendWindowGapIsLoggedAtStartAndRefusedByAReload runs the plugin through its real
// startup with a saved config that has a future gap. It then asks the running plugin to
// verify the same chain with another hostname, as a commit or a reload that changes a
// running IS-IS does first. A SIGHUP reload that adds IS-IS is not in this test: it
// starts the plugin, so it gets the answer of the start.
//
// VALIDATES: IS-IS starts and logs the gap once with its fix. The running plugin refuses
// the verify callback, and so does verifyISISConfig, which `ze config validate` calls.
// PREVENTS: a router whose clock is wrong at boot refusing the config it ran before.
func TestSendWindowGapIsLoggedAtStartAndRefusedByAReload(t *testing.T) {
	useOnLinkBackend(t)
	logged := captureISISLogger(t)
	saved := chainSection(futureGapKeys())[0].Data
	eng, call := startISISRuntimeRollbackPluginWithBackend(t, false, saved, &fakeBackend{})

	eng.mu.Lock()
	started := eng.cfg.Present()
	eng.mu.Unlock()
	assert.True(t, started, "IS-IS did not start with its saved config")
	var gaps []string
	for _, line := range warnLines(logged.String()) {
		if strings.Contains(line, codeNoUsableKey) {
			gaps = append(gaps, line)
		}
	}
	require.Len(t, gaps, 1)
	assert.Contains(t, gaps[0], futureGapText)
	assert.Contains(t, gaps[0], "set isis key-chains area key 2 send-lifetime start 2098-01-01T00:00:00Z")

	reloaded := strings.Replace(saved, `"isis":{`, `"isis":{"hostname":"changed",`, 1)
	require.NotEqual(t, saved, reloaded)
	err := call("ze-plugin-callback:config-verify", rpc.ConfigVerifyInput{
		Sections: []rpc.ConfigSection{{Root: configRoot, Data: reloaded}},
	})
	require.ErrorContains(t, err, futureGapText)
	require.ErrorContains(t, verifyISISConfig(chainSection(futureGapKeys())), futureGapText)
}

// TestStartRefusesWhatIsWrongAtAnyTime gives the startup parser a window that ends
// before it starts, and then a gap outside the startup.
//
// VALIDATES: only the gap is tolerated, and only during the startup callback.
func TestStartRefusesWhatIsWrongAtAnyTime(t *testing.T) {
	parser := &configParser{now: time.Now}
	configure := func(sections []sdk.ConfigSection) error {
		_, _, err := parser.parse(sections)
		return err
	}
	inverted := chainSection(windowKey("1", sendLifetimeLeaf, keyWindowEnd, keyWindowStart))
	require.ErrorContains(t, parser.start(configure, inverted), "is not after")
	require.NoError(t, parser.start(configure, chainSection(futureGapKeys())))
	require.ErrorContains(t, configure(chainSection(futureGapKeys())), futureGapText)
}

// TestKeyChainFixesCanBeTyped gives each problem the doctor check reports to a chain
// whose name the command line cannot take without quotes: one with a space, one with a
// pipe, and one with a backslash.
//
// VALIDATES: each fix is a whole command with the name in quotes, and the command line
// reader gets the name back from it. When only the operator knows the value, the fix
// opens the editor and the message names the leaf.
// PREVENTS: a fix the CLI reads as another chain, and one that stores its placeholder
// as the secret.
func TestKeyChainFixesCanBeTyped(t *testing.T) {
	for chain, quoted := range map[string]string{
		"area key": `"area key"`,
		"a|b":      `"a|b"`,
		`a\b`:      `"a\\b"`,
	} {
		t.Run(chain, func(t *testing.T) { checkFixesCanBeTyped(t, chain, "isis key-chains "+quoted+" key 4") })
	}
}

// checkFixesCanBeTyped is TestKeyChainFixesCanBeTyped for one chain name. key4 is the
// path of key 4 as the operator types it.
func checkFixesCanBeTyped(t *testing.T, chain, key4 string) {
	t.Helper()
	now, err := time.Parse(time.RFC3339, keyWindowRoll)
	require.NoError(t, err)
	for name, tc := range map[string]struct {
		keys []KeyConfig
		fix  string
	}{
		"end that cannot be read":  {keys: []KeyConfig{windowedKey(4, firstSecret, "", "never")}, fix: "delete " + key4 + " send-lifetime end"},
		"end before the start":     {keys: []KeyConfig{windowedKey(4, firstSecret, keyWindowEnd, keyWindowStart)}, fix: "delete " + key4 + " send-lifetime end"},
		"password too long":        {keys: []KeyConfig{{KeyID: 4, Algorithm: "cleartext", Secret: strings.Repeat("p", 255)}}, fix: "delete " + key4 + " secret"},
		"no key valid now":         {keys: []KeyConfig{windowedKey(4, firstSecret, "", keyWindowStart)}, fix: "delete " + key4 + " send-lifetime"},
		"secret that is not there": {keys: []KeyConfig{{KeyID: 4, Algorithm: "hmac-sha-256"}}, fix: editConfigFix},
		"secret that is damaged":   {keys: []KeyConfig{{KeyID: 4, Algorithm: "hmac-sha-256", Secret: "$9$"}}, fix: "delete " + key4 + " secret"},
		"algorithm":                {keys: []KeyConfig{{KeyID: 4, Algorithm: "rot13", Secret: firstSecret}}, fix: "set " + key4 + " algorithm hmac-sha-256"},
		"gap": {
			keys: []KeyConfig{windowedKey(3, firstSecret, "", keyWindowRoll), windowedKey(4, secondSecret, keyWindowEnd, "")},
			fix:  "set " + key4 + " send-lifetime start " + keyWindowRoll,
		},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := oneChainConfig(t, tc.keys...)
			cfg.KeyChains[0].Name = chain
			cfg.Level1AuthKeyChain = chain
			cfg.Interfaces[0].Level1.AuthKeyChain = chain
			diags := checkKeyChains(cfg, now)
			require.NotEmpty(t, diags)
			assert.Equal(t, tc.fix, diags[0].Fix)
			if tc.fix == editConfigFix {
				assert.Contains(t, diags[0].Message, key4+" secret", "the message must name the leaf to set")
			} else {
				words, pipeAt, err := command.ScanExecution(diags[0].Fix)
				require.NoError(t, err)
				assert.Negative(t, pipeAt, "the reader finds a pipe in %s", diags[0].Fix)
				require.Greater(t, len(words), 3)
				assert.Equal(t, []string{"isis", "key-chains", chain}, words[1:4])
			}
			for _, finding := range diags {
				assert.NotContains(t, finding.Fix, "<")
				assert.NotContains(t, finding.Message, "<")
			}
		})
	}
}

// TestDoctorWarnsAboutAGapTheStartAccepts reads the finding from the config alone.
//
// VALIDATES: the gap is one warning, because IS-IS starts with it.
func TestDoctorWarnsAboutAGapTheStartAccepts(t *testing.T) {
	now, err := time.Parse(time.RFC3339, keyWindowStart)
	require.NoError(t, err)
	diags := checkKeyChains(oneChainConfig(t,
		windowedKey(1, firstSecret, "", keyWindowRoll), windowedKey(2, secondSecret, keyWindowEnd, "")), now)
	require.Len(t, diags, 1)
	assert.Equal(t, codeNoUsableKey, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityWarning, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "is after isis key-chains area key 1 send-lifetime end")
}

// TestChainOnALevelNeverFormedHasNoEffect puts a chain with no valid key and a gap on
// Level 2, where the instance or the circuit forms Level 1 only, and then where both
// form Level 2.
//
// VALIDATES: in the first two cases the chain signs nothing, refuses no Hello, and is
// neither refused nor reported. The third is the control, where it does all of that.
// The stored config keeps the reference in every case.
// PREVENTS: a leftover Level 2 chain that keeps a Level 1 adjacency down.
func TestChainOnALevelNeverFormedHasNoEffect(t *testing.T) {
	for name, tc := range map[string]struct {
		instance, circuit Level
		levelChain        bool // whether the chain also protects the LSPs of Level 2
		formed            bool
	}{
		"instance is Level 1": {instance: LevelL1, circuit: LevelL1L2, levelChain: true},
		"circuit is Level 1":  {instance: LevelL1L2, circuit: LevelL1},
		"both form Level 2":   {instance: LevelL1L2, circuit: LevelL1L2, levelChain: true, formed: true},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := oneChainConfig(t,
				windowedKey(1, firstSecret, "", keyWindowStart), windowedKey(2, secondSecret, keyWindowEnd, ""))
			cfg.Level = tc.instance
			cfg.Level1AuthKeyChain = ""
			if tc.levelChain {
				cfg.Level2AuthKeyChain = "area"
			}
			cfg.Interfaces[0].Level = tc.circuit
			cfg.Interfaces[0].Level1.AuthKeyChain = ""
			cfg.Interfaces[0].Level2.AuthKeyChain = "area"
			eng, clock := idleEngine(t, cfg)

			hello := eng.signHelloPDU("eth0", adjacency.Level1, authTestP2PHello())
			if tc.formed {
				assert.Equal(t, signingBlocked, eng.levelSigner(levelTwo).state)
				assert.Nil(t, hello)
				assert.Len(t, sendGaps(cfg, clock.now()), 1)
				assert.NotEmpty(t, checkKeyChains(cfg, clock.now()))
			} else {
				assert.Equal(t, signingOff, eng.levelSigner(levelTwo).state)
				assert.Equal(t, authTestP2PHello(), hello)
				assert.Empty(t, sendGaps(cfg, clock.now()))
				assert.Empty(t, checkKeyChains(cfg, clock.now()))
			}
			assert.Equal(t, !tc.formed, eng.verifyFrame(transport.RawFrame{IfIndex: 10, PDU: authTestP2PHello()}))
			assert.Equal(t, tc.formed, eng.keystore.circuitAuthenticated("eth0"))
			assert.Equal(t, "area", eng.cfg.Interfaces[0].Level2.AuthKeyChain, "the stored config was changed")
		})
	}
}

// TestISHWarnsOnlyWhenNoLevelHasAPassword gives the two levels of a circuit one
// cleartext chain each, and lets the password of either level, then of both, end.
//
// VALIDATES: the password of the other level signs the ISH and nothing is logged. With
// none left the ISH is not sent, and the log names both chains.
// PREVENTS: a warning that an ISH was not sent, every time one is sent.
func TestISHWarnsOnlyWhenNoLevelHasAPassword(t *testing.T) {
	valid := KeyConfig{KeyID: 1, Algorithm: "cleartext", Secret: firstSecret}
	ended := KeyConfig{KeyID: 1, Algorithm: "cleartext", Secret: secondSecret, SendEnd: keyWindowStart}
	for name, tc := range map[string]struct {
		level1, level2 KeyConfig
		sent           bool
	}{
		"Level 1 ended": {level1: ended, level2: valid, sent: true},
		"Level 2 ended": {level1: valid, level2: ended, sent: true},
		"both ended":    {level1: ended, level2: ended},
	} {
		t.Run(name, func(t *testing.T) {
			cfg := oneChainConfig(t, tc.level1)
			cfg.Level = LevelL1L2
			cfg.KeyChains = append(cfg.KeyChains, KeyChainConfig{Name: "backbone", Keys: []KeyConfig{tc.level2}})
			cfg.Interfaces[0].Level = LevelL1L2
			cfg.Interfaces[0].Level2.AuthKeyChain = "backbone"
			eng, _ := idleEngine(t, cfg)
			var log bytes.Buffer
			eng.log = slog.New(slog.NewTextHandler(&log, nil))

			ish, err := eng.signISHPDU("eth0", protocolPeerISH(t, ""))
			lines := warnLines(log.String())
			if tc.sent {
				require.NoError(t, err)
				require.NoError(t, packet.VerifyISH(ish, cleartextKey(firstSecret)))
				assert.Empty(t, lines)
				return
			}
			require.Error(t, err)
			require.Len(t, lines, 2)
			assert.Contains(t, lines[0], "key-chain=area")
			assert.Contains(t, lines[1], "key-chain=backbone")
		})
	}
}
