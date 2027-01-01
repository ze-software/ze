// Related: compact_store.go -- receivedTable, whose index this measures
// Related: compact_records.go -- hashRouteKey, the hash it depends on

package adj_rib_in

import (
	"encoding/binary"
	"math"
	"testing"
	"unique"

	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/core/family"
)

// TestRouteIndexSpreadsSequentialKeys fills an index with keys a peer can send
// in order, and measures how far they cluster. keySeed differs in every process,
// so one run judges one seed.
//
// VALIDATES: sequential prefixes, path IDs and Route Distinguishers spread as
// independent random hashes would.
// PREVENTS: a seed under which an ordinary table makes long probe runs, or
// splits one segment until the directory is large.
//
// Each bound is what a well-mixed hash passes with a chance below 1e-8 for one
// set of keys. At the load a of a segment, always at most 4/5:
//
//   - Directory depth 7. Depth 8 needs more than 1024 of the 100000 keys to
//     share 7 leading bits, where 781 are expected: a chance near 1e-13.
//   - 15 keys with one home slot. The chance of 16 in one slot is at most
//     a^16/16!, near 1e-15, and there are at most 250000 slots.
//   - A probe run of k slots needs an interval of L >= k slots that L keys have
//     their home in, where a*L are expected. By the Chernoff bound that chance
//     is at most exp(-L*(a-1-ln a)). Summed over every interval of the index it
//     passes 1e-9 at probeRunMax slots. Linear probing makes long runs near
//     full load by itself, so this bound is wide there, and the home slot count
//     is the sharper test.
func TestRouteIndexSpreadsSequentialKeys(t *testing.T) {
	const count = 100000
	const (
		depthMax   = 7
		sharedMax  = 15
		runChance  = 1e-9
		loadedMost = 0.8
	)
	vpn := family.Family{AFI: family.AFIIPv4, SAFI: family.SAFIVPN}
	for name, keyOf := range map[string]func(n uint32) compactRouteKey{
		"prefixes": func(n uint32) compactRouteKey { return hostRoute(n).key },
		"path IDs": func(n uint32) compactRouteKey {
			key := hostRoute(0).key
			key.PathID = n
			return key
		},
		"Route Distinguishers": func(n uint32) compactRouteKey {
			identity := append(binary.BigEndian.AppendUint32([]byte{88, 0, 0, 0, 1}, n), 10, 0, 1)
			return compactRouteKey{Fam: vpn, NLRI: unique.Make(string(identity))}
		},
	} {
		t.Run(name, func(t *testing.T) {
			hashes := make([]uint64, count)
			hashOf := func(ref recordRef) uint64 { return hashes[ref-1] }
			var index attrtable.Index[recordRef]
			for n := range hashes {
				key := keyOf(uint32(n))
				hashes[n] = hashRouteKey(&key, identityOf(&key))
				index.Insert(hashes[n], recordRef(n+1), hashOf)
			}

			segments := index.SegmentsForTest()
			slots := 0
			for _, segment := range segments {
				slots += len(segment.Refs)
			}
			stored, runLongest, sharedMost := 0, 0, 0
			for _, segment := range segments {
				held := 0
				for _, ref := range segment.Refs {
					if ref != 0 {
						held++
					}
				}
				load := float64(held) / float64(len(segment.Refs))
				require.LessOrEqual(t, load, loadedMost)
				rate := load - 1 - math.Log(load)
				probeRunMax := math.Log(float64(slots)/(runChance*(1-math.Exp(-rate)))) / rate
				shared := make([]int, len(segment.Refs))
				for slot, ref := range segment.Refs {
					if ref == 0 {
						continue
					}
					stored++
					home := segment.HomeForTest(hashOf(ref))
					shared[home]++
					sharedMost = max(sharedMost, shared[home])
					run := slot - home + 1
					if slot < home {
						run += len(segment.Refs)
					}
					runLongest = max(runLongest, run)
					require.LessOrEqual(t, float64(run), probeRunMax, "probe run at load %.2f", load)
				}
			}
			t.Logf("%d keys, %d slots: depth %d, longest probe run %d, most keys with one home slot %d",
				stored, slots, index.DepthForTest(), runLongest, sharedMost)
			require.Equal(t, count, stored)
			require.LessOrEqual(t, index.DepthForTest(), uint(depthMax))
			require.LessOrEqual(t, sharedMost, sharedMax)
		})
	}
}
