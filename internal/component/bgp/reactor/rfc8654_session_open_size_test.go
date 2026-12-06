// Design: docs/architecture/core-design.md -- RFC 8654 Section 6 4096-octet OPEN ceiling and per-peer startup isolation
// RFC: standards/rfc/short/rfc8654.md -- Section 4 & Section 6 (4096-octet OPEN limit)
// Related: session_negotiate.go -- buildOpenFromSnapshot, buildOpenMessage, ValidatePeerOpenSize
// Related: register_doctor_open_size.go -- CodeDoctorBGPOpenTooLarge, bgpOpenSizeDiagnostics, retryHeldOpenSizePeers
package reactor

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"net/netip"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// capabilitiesForOpenLength returns plugin capabilities (plus ASN4 from
// settings) whose RFC 9072 extended OPEN message has exact total wire length
// targetLen. targetLen must be at least 300 (extended OPEN framing).
//
// Wire layout for extended OPEN with 1 Capabilities Optional Parameter:
// Header (19) + OpenExtendedFixed (13) + ExtendedParamHeader (3) + ASN4 (6) + extraTLVs = 41 + extraTLVs.
func capabilitiesForOpenLength(t *testing.T, targetLen int) []capability.Capability {
	t.Helper()
	const fixedWithASN4 = message.HeaderLen + 13 + 3 + 6 // 41 octets
	remaining := targetLen - fixedWithASN4
	require.GreaterOrEqual(t, remaining, 256, "targetLen must force RFC 9072 extended OPEN framing")

	var caps []capability.Capability
	code := uint8(128)
	for remaining > 257 {
		caps = append(caps, capability.NewPlugin(code, bytes.Repeat([]byte{code}, 255)))
		remaining -= 257
		code++
	}
	if remaining < 2 {
		t.Fatalf("cannot construct exact TLV remainder %d", remaining)
	}
	caps = append(caps, capability.NewPlugin(code, bytes.Repeat([]byte{code}, remaining-2)))
	return caps
}

// TestBuildOpenRefusesOver4096 validates AC-11 at the exact RFC 8654 Section 6
// boundary: 4096 octets succeeds and serializes cleanly, while 4097 octets is
// refused before transmission with an operator error naming the size and
// offending capability set.
//
// RFC requirement: RFC8654-6-1 positive -- OPEN at 4096 octets is built and written.
// RFC requirement: RFC8654-6-1 negative -- OPEN at 4097 octets is refused before transmit.
// RFC requirement: RFC8654-4-2 negative -- capability payload exceeding OPEN limit is rejected.
func TestBuildOpenRefusesOver4096(t *testing.T) {
	t.Run("exact_4096_passes", func(t *testing.T) {
		s, settings := newNoFamilySession(t)
		settings.Name = "boundary-ok"
		settings.Capabilities = capabilitiesForOpenLength(t, message.MaxMsgLen)

		open, err := s.buildOpen(settings, settings.Capabilities)
		require.NoError(t, err)
		require.Equal(t, message.MaxMsgLen, open.Len(nil))

		conn := &recordingConn{}
		s.bufWriter = bufio.NewWriter(conn)
		require.NoError(t, s.sendOpen(conn))
		assert.Len(t, conn.written(), message.MaxMsgLen)
		assert.NoError(t, ValidatePeerOpenSize(settings))
	})

	t.Run("4097_refused_before_transmit", func(t *testing.T) {
		s, settings := newNoFamilySession(t)
		settings.Name = "boundary-over"
		settings.Capabilities = capabilitiesForOpenLength(t, message.MaxMsgLen+1)

		open, err := s.buildOpen(settings, settings.Capabilities)
		require.Nil(t, open)
		require.ErrorIs(t, err, ErrOpenTooLarge)

		tooLarge, ok := errors.AsType[*OpenTooLargeError](err)
		require.True(t, ok, "error must be *OpenTooLargeError")
		assert.Equal(t, message.MaxMsgLen+1, tooLarge.Size)
		assert.Equal(t, message.MaxMsgLen, tooLarge.Limit)
		assert.NotEmpty(t, tooLarge.Capabilities)
		assert.Contains(t, err.Error(), "4097")
		assert.Contains(t, err.Error(), "4096")
		assert.Contains(t, err.Error(), "boundary-over")

		conn := &recordingConn{}
		s.bufWriter = bufio.NewWriter(conn)
		sendErr := s.sendOpen(conn)
		require.ErrorIs(t, sendErr, ErrOpenTooLarge)
		assert.Empty(t, conn.written(), "oversized OPEN must never reach the wire")
		assert.Nil(t, s.proposal, "refused OPEN must not publish a proposal")

		valErr := ValidatePeerOpenSize(settings)
		require.ErrorIs(t, valErr, ErrOpenTooLarge)
	})
}

// TestStartPeersIsolatesOpenOver4096AndCorrectiveCommitRetries proves the
// 2026-12-01 BGP peer failure and commit-retry rulings for AC-11:
//   - At startup, only the peer with OPEN > 4096 stays unstarted and reports
//     CodeDoctorBGPOpenTooLarge while healthy peers start normally.
//   - When a corrective commit shrinks that peer's capabilities to <= 4096,
//     retryHeldOpenSizePeers starts the held peer and clears the doctor finding
//     without restarting the healthy peer.
func TestStartPeersIsolatesOpenOver4096AndCorrectiveCommitRetries(t *testing.T) {
	r := New(&Config{ListenAddr: "127.0.0.1:0"})
	srv := newBorrowedPluginServer(t, r)
	r.SetPluginServer(srv)

	oversized := true
	r.pluginCapabilitySeam = func(selectors ...string) []plugin.InjectedCapability {
		if !oversized {
			return nil
		}
		for _, sel := range selectors {
			if sel == "oversized" || sel == "127.0.0.2" {
				out := make([]plugin.InjectedCapability, 16)
				for i := range out {
					code := uint8(128 + i)
					out[i] = plugin.InjectedCapability{
						Plugin: "cap-bloat",
						Code:   code,
						Value:  bytes.Repeat([]byte{code}, 255),
					}
				}
				return out
			}
		}
		return nil
	}

	healthySettings := NewPeerSettings(netip.MustParseAddr("127.0.0.3"), 65000, 65001, 0x01020304)
	healthySettings.Name = "healthy"
	healthySettings.Connection = ConnectionPassive

	oversizedSettings := NewPeerSettings(netip.MustParseAddr("127.0.0.2"), 65000, 65002, 0x01020304)
	oversizedSettings.Name = "oversized"
	oversizedSettings.Connection = ConnectionPassive

	require.NoError(t, r.AddPeer(healthySettings))
	require.NoError(t, r.AddPeer(oversizedSettings))

	require.NoError(t, r.StartWithContext(context.Background()))
	t.Cleanup(func() { stopAndWait(t, r) })

	// Boot post-startup RebuildRunningPeers (rebuild: true) must NOT abort
	// plugin startup on an oversized OPEN; a live commit/reload (rebuild: false)
	// MUST refuse it with ErrOpenTooLarge.
	require.NoError(t, (&reactorAPIAdapter{r: r, rebuild: true}).reconcilePeersJournaled(
		[]*PeerSettings{healthySettings, oversizedSettings}, Globals{}, dynamicGroupsNotRead, "boot rebuild", noopJournal{}))
	require.ErrorIs(t, (&reactorAPIAdapter{r: r}).reconcilePeersJournaled(
		[]*PeerSettings{healthySettings, oversizedSettings}, Globals{}, dynamicGroupsNotRead, "candidate commit", noopJournal{}),
		ErrOpenTooLarge)

	require.NoError(t, r.StartPeers())

	r.mu.RLock()
	healthyPeer := r.peers[healthySettings.PeerKey()]
	oversizedPeer := r.peers[oversizedSettings.PeerKey()]
	r.mu.RUnlock()

	require.True(t, peerStarted(healthyPeer), "healthy peer must start normally")
	require.False(t, peerStarted(oversizedPeer), "oversized OPEN peer must stay unstarted")
	require.NotNil(t, oversizedPeer.openTooLargeRefusal())

	// Doctor check reports CodeDoctorBGPOpenTooLarge naming the held peer.
	diags := bgpOpenSizeDiagnostics(diagnostic.DoctorCheckContext{})
	require.Len(t, diags, 1)
	assert.Equal(t, CodeDoctorBGPOpenTooLarge, diags[0].Code)
	assert.Equal(t, diagnostic.SeverityError, diags[0].Severity)
	assert.Contains(t, diags[0].Message, "127.0.0.2")
	assert.Contains(t, diags[0].Message, "4096")
	assert.NotEmpty(t, diags[0].Fix)

	// Corrective commit shrinks the plugin capabilities and retries held peers.
	oversized = false
	r.retryHeldOpenSizePeers()

	require.True(t, peerStarted(oversizedPeer), "corrective commit must start the previously held peer")
	require.Nil(t, oversizedPeer.openTooLargeRefusal(), "corrective commit must clear the hold")
	require.Empty(t, bgpOpenSizeDiagnostics(diagnostic.DoctorCheckContext{}), "doctor finding must clear once retried")

	// Unrelated healthy peer is still the exact same started peer instance.
	r.mu.RLock()
	assert.Same(t, healthyPeer, r.peers[healthySettings.PeerKey()])
	r.mu.RUnlock()
	assert.True(t, peerStarted(healthyPeer))
}
