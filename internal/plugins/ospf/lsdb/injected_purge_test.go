// Related: injected.go -- inject and keepInjected
// Related: injected_test.go -- newInjectionRecord

package lsdb

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

// TestReinjectionSurvivesThePurgeOfTheWithdrawnLSA withdraws an LSA while a neighbor still has to
// acknowledge the flush, and injects it again. The encoder runs after the injection recorded the
// key and before it installs the LSA, so the acknowledgment and the aging tick go there.
//
// VALIDATES: the new LSA is in the record, is counted once, and stays through the sweeps.
// PREVENTS: the purge of the flushed copy taking the record of the new LSA with it, so that the
// next pass flushes that LSA and the operator cannot withdraw it.
func TestReinjectionSurvivesThePurgeOfTheWithdrawnLSA(t *testing.T) {
	for _, name := range []string{"link scope", "AS scope"} {
		onLink := name == "link scope"
		t.Run(name, func(t *testing.T) {
			r := newInjectionRecord(t)
			key := r.wide
			if onLink {
				key = r.link
			}
			lookup := func() (packet.LSAHeader, bool) {
				if onLink {
					return r.db.LookupLink("eth0", key)
				}
				return r.db.Lookup(types.BackboneArea, key)
			}
			unacknowledged := NeighborKey{Interface: "eth0", RouterID: rid("2.2.2.2")}
			r.db.retransmit[unacknowledged] = map[types.LSAKey]*retransmitEntry{key: {key: key}}
			require.Equal(t, 1, r.db.WithdrawInjected(key))
			flushed, ok := lookup()
			require.True(t, ok, "the case needs the flushed copy in the database")
			require.True(t, flushed.Age.IsMaxAge())
			require.InDelta(t, 1, r.held, 0)

			r.now = r.now.Add(10 * time.Second)
			purged := false
			enc := func(seq types.LSSequenceNumber, purge bool) packet.LSA {
				delete(r.db.retransmit, unacknowledged)
				r.db.Tick(r.now)
				_, held := lookup()
				purged = !held
				return opaqueEncoder(key, 0, r.body)(seq, purge)
			}
			if onLink {
				_, ok = r.db.InjectLinkSelf("eth0", types.BackboneArea, key, r.body, enc)
			} else {
				_, ok = r.db.InjectSelf(types.BackboneArea, key, r.body, enc)
			}
			require.True(t, ok)
			require.True(t, purged, "the flushed copy did not leave between the two steps")

			assert.InDelta(t, 2, r.held, 0)
			assert.Zero(t, r.db.FlushStaleLinkSelfLSAs(key.AdvertisingRouter, nil))
			assert.Zero(t, r.db.FlushStaleSelfLSAs(key.AdvertisingRouter, map[types.LSType]struct{}{types.LSTypeOpaqueAS: {}}, nil))
			again, ok := lookup()
			require.True(t, ok)
			assert.False(t, again.Age.IsMaxAge(), "a sweep flushed the injected LSA")
			assert.Equal(t, 1, r.db.WithdrawInjected(key))
			assert.InDelta(t, 1, r.held, 0)
		})
	}
}
