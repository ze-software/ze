// Design: docs/architecture/update-building.md — write-time drain provenance classification
// Related: drain.go — peerIsIBGPLockFree, Session.drainProvenance
// Related: forward_rs.go — route-server fast-path forwarding

package reactor

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"net/netip"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/drainverdict"
	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	bgpctx "github.com/ze-software/ze/internal/core/bgp/context"
	"github.com/ze-software/ze/internal/core/bgp/wire"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// TestForwardRSDrainProvenanceFromIsIBGP verifies that forwarded-route drain
// provenance uses PeerSettings.isIBGPWith (not raw LocalAS == PeerAS) so a
// migration-AS source is classed as iBGP, and that an unresolved/nil source
// yields ProvenanceNone and is left untagged with a warning.
//
// VALIDATES: round 3 N-1 / AC-9: migration-AS source peers are classed iBGP
// (reflected copy toward iBGP stays untouched during drain), and unresolved
// provenance is never guessed as originated or eBGP-learned.
// PREVENTS: a migration-AS iBGP peer being misclassified as eBGP during drain
// (setting LOCAL_PREF 0 on reflected paths) or a missing source silently
// getting tagged.
func TestForwardRSDrainProvenanceFromIsIBGP(t *testing.T) {
	r := New(&Config{LocalAS: 65000})
	r.setDrainScope(drainverdict.Scope{
		Router: true,
		Epoch:  drainverdict.Epoch{Counter: 1},
	})

	// Source peer uses RFC 7705 AS migration: LocalAS (65000) != PeerAS (65001),
	// yet MigrationAS == PeerAS (65001) makes this an iBGP session.
	migrationSource := NewPeer(&PeerSettings{
		Name:        "migration-src",
		Address:     netip.MustParseAddr("192.0.2.10"),
		LocalAS:     65000,
		MigrationAS: 65001,
		PeerAS:      65001,
	})
	migrationSource.SetReactor(r)
	migrationSource.state.Store(int32(PeerStateEstablished))
	migrationSource.forwardGeneration.Store(1)
	migrationSource.advanceSourcePolicyEpoch()
	srcSess := NewSession(migrationSource.settings)
	srcSess.doctorPeer = migrationSource
	migrationSource.establishedSession.Store(srcSess)

	// Minimal valid IPv4 unicast UPDATE body: ORIGIN=IGP, AS_PATH=empty,
	// NEXT_HOP=192.0.2.10, LOCAL_PREF=100, NLRI=10.10.0.0/24.
	attrs := []byte{
		0x40, 0x01, 0x01, 0x00, // ORIGIN IGP
		0x40, 0x02, 0x00, // AS_PATH empty
		0x40, 0x03, 0x04, 192, 0, 2, 10, // NEXT_HOP 192.0.2.10
		0x40, 0x05, 0x04, 0x00, 0x00, 0x00, 0x64, // LOCAL_PREF 100
	}
	var bodyBuf []byte
	bodyBuf = binary.BigEndian.AppendUint16(bodyBuf, 0)
	bodyBuf = binary.BigEndian.AppendUint16(bodyBuf, uint16(len(attrs)))
	bodyBuf = append(bodyBuf, attrs...)
	bodyBuf = append(bodyBuf, 24, 10, 10, 0)

	ctxID, err := bgpctx.Registry.Register(bgpctx.EncodingContextForASN4(true))
	require.NoError(t, err)

	t.Run("migration-AS source classed iBGP stays untouched toward iBGP destination", func(t *testing.T) {
		destPeer := NewPeer(&PeerSettings{
			Name:    "ibgp-dst",
			Address: netip.MustParseAddr("192.0.2.20"),
			LocalAS: 65000,
			PeerAS:  65000,
		})
		destPeer.SetReactor(r)

		var wireOut bytes.Buffer
		destSess := NewSession(destPeer.settings)
		destSess.doctorPeer = destPeer
		destSess.adjOut = &destPeer.adjOut
		destSess.sendCtxID = ctxID
		destSess.bufWriter = bufio.NewWriter(&wireOut)
		destPeer.establishedSession.Store(destSess)

		item := &fwdItem{
			peer:               destPeer,
			session:            destSess,
			authority:          adjOutForwarded,
			originated:         false,
			receivedPeer:       migrationSource,
			receivedGeneration: 1,
			sourcePolicyEpoch:  migrationSource.sourcePolicyEpoch.Load(),
		}
		destSess.writeMu.Lock()
		destSess.sentForward = item
		_, writeErr := destSess.writeUpdateBody(bodyBuf, false)
		if writeErr == nil {
			writeErr = destSess.flushWrites()
		}
		destSess.sentForward = nil
		destSess.writeMu.Unlock()
		require.NoError(t, writeErr)

		require.Greater(t, wireOut.Len(), message.HeaderLen)
		sentBody := wireOut.Bytes()[message.HeaderLen:]
		sec, parseErr := wire.ParseUpdateSections(sentBody)
		require.NoError(t, parseErr)
		sentAttrs := sec.Attrs(sentBody)

		_, _, _, hasComm := attribute.AttrFind(sentAttrs, attribute.AttrCommunity)
		assert.False(t, hasComm, "reflected path from migration-AS iBGP source must not receive GRACEFUL_SHUTDOWN")

		_, _, lpVal, hasLP := attribute.AttrFind(sentAttrs, attribute.AttrLocalPref)
		require.True(t, hasLP, "LOCAL_PREF must remain present")
		assert.Equal(t, uint32(100), binary.BigEndian.Uint32(lpVal),
			"reflected path from migration-AS iBGP source must keep original LOCAL_PREF 100")
	})

	t.Run("unresolved nil source is ProvenanceNone untagged with warning", func(t *testing.T) {
		destPeer := NewPeer(&PeerSettings{
			Name:    "ebgp-dst",
			Address: netip.MustParseAddr("192.0.2.30"),
			LocalAS: 65000,
			PeerAS:  65100,
		})
		destPeer.SetReactor(r)

		var wireOut bytes.Buffer
		destSess := NewSession(destPeer.settings)
		destSess.doctorPeer = destPeer
		destSess.adjOut = &destPeer.adjOut
		destSess.sendCtxID = ctxID
		destSess.bufWriter = bufio.NewWriter(&wireOut)
		destPeer.establishedSession.Store(destSess)

		since := time.Now()

		// An adjOutExpected receipt with no matching Adj-RIB-Out entry resolves to
		// ProvenanceNone (never guessed as originated or eBGP-learned).
		receiptItem := &fwdItem{
			peer:            destPeer,
			session:         destSess,
			authority:       adjOutExpected,
			originated:      true,
			expectedMessage: 99999,
		}
		destSess.writeMu.Lock()
		destSess.sentForward = receiptItem
		ownership, beginErr := destSess.beginAdjOut(false)
		require.NoError(t, beginErr)
		prov := destSess.drainProvenance(ownership, bodyBuf)
		ownership.release()
		assert.Equal(t, drainverdict.ProvenanceNone, prov, "unmatched receipt must resolve to ProvenanceNone")

		// A non-originated forward item with nil source also yields ProvenanceNone.
		nilSrcItem := &fwdItem{
			peer:         destPeer,
			session:      destSess,
			authority:    adjOutForwarded,
			originated:   false,
			receivedPeer: nil,
		}
		destSess.sentForward = nilSrcItem
		ownership, beginErr = destSess.beginAdjOut(false)
		require.NoError(t, beginErr)
		provNilSrc := destSess.drainProvenance(ownership, bodyBuf)
		ownership.release()
		assert.Equal(t, drainverdict.ProvenanceNone, provNilSrc, "forward item with nil source must resolve to ProvenanceNone")

		// Driving writeUpdateBody with the unmatched receipt logs the warning and
		// leaves both wire output and drain counters untouched.
		destSess.sentForward = receiptItem
		_, writeErr := destSess.writeUpdateBody(bodyBuf, false)
		destSess.sentForward = nil
		destSess.writeMu.Unlock()
		require.NoError(t, writeErr)

		assert.Zero(t, wireOut.Len(), "unmatched receipt must emit nothing")
		foundWarn := false
		for _, entry := range slogutil.GlobalLogRing().Recent(0) {
			if !entry.Timestamp.Before(since) && strings.Contains(entry.Message, "unknown provenance") {
				attrs, attrErr := entry.Attributes()
				if attrErr == nil && attrs["peer"] == "ebgp-dst" {
					foundWarn = true
					break
				}
			}
		}
		assert.True(t, foundWarn, "ProvenanceNone must log a warning naming the peer")
		assert.Zero(t, destPeer.drainReadvertised.Load(), "ProvenanceNone must not increment drainReadvertised")
		assert.Zero(t, destPeer.drainWithheld.Load(), "ProvenanceNone must not increment drainWithheld")
	})
}
