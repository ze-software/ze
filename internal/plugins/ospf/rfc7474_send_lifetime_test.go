// Design: docs/architecture/ospf/ospf-12-auth.md -- when a key may sign, and what a held interface does.
//
// VALIDATES: a key signs from the start of its send-lifetime to the end of it and at no other
// time while a successor is there (RFC 7474 Section 4), a clock that steps back is logged once
// for each step with the time the key may sign and the command to run, a shutdown leaves
// nothing that starts a held interface, an interface released inside MinLSInterval or while the
// Grace-LSA pass of a restart ends sends its Grace-LSA first, and a printed fix quotes a name
// for the command line.
// PREVENTS: a log line each second while an interface waits, a Hello after a shutdown, a
// neighbor that sees a restarting router with no Grace-LSA, and a fix command that the command
// line cuts at a pipe.
package ospf

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/transport"
)

// successorChain has two hmac keys. Key 1 may sign from 30 to 90 seconds after a synctest clock
// starts, and key 2 may sign from the end of key 1 on.
const successorChain = `"kc1":{"key":{` +
	`"1":{"algorithm":"hmac-sha-256","secret":"firstsecret","send-lifetime":{"start":"2000-01-01T00:00:30Z","end":"2000-01-01T00:01:30Z"}},` +
	`"2":{"algorithm":"hmac-sha-256","secret":"secondsecret","send-lifetime":{"start":"2000-01-01T00:01:30Z"}}}}`

// signingKeyIDs answers the Key ID of each packet of sent. It fails on a packet that names none.
func signingKeyIDs(t *testing.T, sent []packet.Packet) []uint32 {
	t.Helper()
	ids := make([]uint32, 0, len(sent))
	for i := range sent {
		id, ok := packet.AuthKeyID(sent[i].Header)
		require.True(t, ok, "packet %d names no key", i)
		ids = append(ids, id)
	}
	return ids
}

// requireGraceLSABeforeHello fails unless a Grace-LSA and a Hello are in sent, in that order.
func requireGraceLSABeforeHello(t *testing.T, sent []packet.Packet) {
	t.Helper()
	grace := slices.IndexFunc(sent, carriesGraceLSA)
	hello := slices.IndexFunc(sent, func(p packet.Packet) bool { return p.Header.Type == packet.PacketTypeHello })
	require.NotEqual(t, -1, grace, "no Grace-LSA left")
	require.NotEqual(t, -1, hello, "no Hello left")
	require.Less(t, grace, hello)
}

func TestNoPacketLeavesBeforeTheSendLifetimeStarts(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.setConfig(parsedConfig(t, eth0AuthConfig(successorChain, areaNamesChain, "")))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())

		// No key of the chain may sign yet.
		time.Sleep(10 * time.Second)
		synctest.Wait()
		require.Empty(t, backend.packets(t, "eth0"))
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))

		// RFC requirement: RFC7474-4-2 positive -- key 1 signs every packet that leaves from its SendLifetimeStart until one second before its SendLifetimeEnd, so the interval that includes the current time is what admits a key for transmission (selectSendKey, auth_keystore.go).
		time.Sleep(79 * time.Second)
		synctest.Wait()
		first := signingKeyIDs(t, backend.packets(t, "eth0"))
		require.NotEmpty(t, first)
		require.Equal(t, []uint32{1}, slices.Compact(slices.Clone(first)))
		require.Empty(t, heldInterfaces(eng))

		time.Sleep(2 * time.Second)
		synctest.Wait()
		atTheEnd := len(backend.packets(t, "eth0"))

		// RFC requirement: RFC7474-4-2 negative -- no packet leaves 20 seconds before the SendLifetimeStart of key 1, and none that leaves later than one second after its SendLifetimeEnd is signed with key 1, because key 2 signs them all: a key is not used for transmission outside its validity interval while another key may sign (selectSendKey, auth_keystore.go).
		time.Sleep(5 * time.Second)
		synctest.Wait()
		later := signingKeyIDs(t, backend.packets(t, "eth0"))[atTheEnd:]
		require.NotEmpty(t, later)
		require.Equal(t, []uint32{2}, slices.Compact(later))
	})
}

func TestClockStepBackIsLoggedOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		eng := newEngine(transport.New(&sentByInterfaceBackend{}))
		defer eng.shutdown()
		log := attachDrainLog(eng)
		eng.setConfig(parsedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, "")))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())

		for _, step := range []string{"first", "second"} {
			setAuthClock(eng, time.Hour)
			time.Sleep(3 * time.Second)
			synctest.Wait()
			require.Empty(t, heldInterfaces(eng), "%s step: the interface did not start", step)
			require.NotContains(t, log.String(), "the interface stops", "%s step", step)

			setAuthClock(eng, -time.Hour)
			time.Sleep(5 * time.Second)
			synctest.Wait()
			require.Equal(t, []string{"eth0"}, heldInterfaces(eng), "%s step", step)
			var stops []string
			for line := range strings.Lines(log.String()) {
				if strings.Contains(line, "the interface stops") {
					stops = append(stops, line)
				}
			}
			require.Len(t, stops, 1, "%s step", step)
			require.Contains(t, stops[0], "level=WARN")
			require.Contains(t, stops[0], "code="+codeOSPFAuthKeyNotStarted)
			require.Contains(t, stops[0], "interface=eth0")
			require.Contains(t, stops[0], "starts=2000-01-01T00:00:30Z")
			require.Contains(t, stops[0], `fix="ze show doctor"`)
			log.Reset()
		}
	})
}

func TestShutdownForgetsAHeldInterface(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		eng.setConfig(parsedConfig(t, eth0AuthConfig(waitingChain, areaNamesChain, "")))
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))

		eng.shutdown()
		require.Empty(t, heldInterfaces(eng))

		// The key opens, and one last pass of the maintenance ticker comes after the shutdown.
		setAuthClock(eng, time.Hour)
		eng.startInterfacesWithOpenKey()
		time.Sleep(5 * time.Second)
		synctest.Wait()
		require.Empty(t, backend.packets(t, "eth0"))
	})
}

func TestInterfaceReleasedInsideMinLSIntervalSendsItsGraceLSAFirst(t *testing.T) {
	const opensAfter = 2 * time.Second
	chain := strings.Replace(waitingChain, "2000-01-01T00:00:30Z", "2000-01-01T00:00:02Z", 1)
	require.NotEqual(t, waitingChain, chain)
	synctest.Test(t, func(t *testing.T) {
		backend := &sentByInterfaceBackend{}
		eng := newEngine(transport.New(backend))
		defer eng.shutdown()
		eng.setConfig(parsedConfig(t, eth0AuthConfig(chain, areaNamesChain, "")))
		gr := grTestConfig()
		gr.RestarterSupport = grSupportPlannedAndUnplanned
		eng.gr.configure(gr)
		addressedTopology(eng)
		require.NoError(t, eng.openInterfaces())
		// A Grace-LSA stored before the key opens would make the LSDB refuse the one that can leave.
		require.Greater(t, eng.lsdb.MinLSInterval(), opensAfter)
		time.Sleep(opensAfter + 2*time.Second)
		synctest.Wait()
		requireGraceLSABeforeHello(t, backend.packets(t, "eth0"))
	})
}

// TestKeyThatOpensDuringTheGracePassSendsItsGraceLSAFirst: the Grace-LSA pass skips an interface
// whose key may not sign, and the key opens before the pass releases the Hellos. The order in
// which the pass visits the interfaces is random, so the test puts the engine back into the hold
// after a pass that skipped eth0, instead of opening the key from inside the send of another one.
func TestKeyThatOpensDuringTheGracePassSendsItsGraceLSAFirst(t *testing.T) {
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
		require.True(t, eng.gr.inRestart())
		require.Equal(t, []string{"eth0"}, heldInterfaces(eng))
		require.Empty(t, backend.packets(t, "eth0"))

		eng.mu.Lock()
		eng.helloHold = true
		eng.mu.Unlock()
		setAuthClock(eng, time.Hour)
		eng.releaseHelloHold()
		require.Empty(t, heldInterfaces(eng), "the end of the hold did not start the interface")
		time.Sleep(3 * time.Second)
		synctest.Wait()
		requireGraceLSABeforeHello(t, backend.packets(t, "eth0"))
	})
}

// TestFixQuotesNamesForTheCommandLine proves that a printed fix can be typed as it stands: the
// command line ends an unquoted word at a pipe, and the configuration file does not.
func TestFixQuotesNamesForTheCommandLine(t *testing.T) {
	emptyPipeChain := eth0AuthConfig(`"a|b":{}`, `,"authentication":{"key-chain":"a|b"}`, "")
	noChain := eth0AuthConfig("", "", `,"authentication":{"mode":"hmac-sha-256"}`)
	tests := []struct{ name, text, fix string }{
		{name: "key chain", text: emptyPipeChain, fix: `set ospf key-chains "a|b" key 1 secret <secret>`},
		{name: "interface", text: strings.ReplaceAll(noChain, "eth0", "a|b"), fix: `set ospf interfaces interface "a|b" authentication key-chain <name>`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := validateConfig(uncheckedConfig(t, tt.text))
			require.ErrorIs(t, err, ErrAuthNoUsableKey)
			refusal, ok := errors.AsType[*opererr.Error](err)
			require.True(t, ok, "the refusal has no operator text: %v", err)
			require.Equal(t, tt.fix, refusal.Fix())
		})
	}
}
