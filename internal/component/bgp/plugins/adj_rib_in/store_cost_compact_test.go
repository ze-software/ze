// Design: docs/architecture/pool-architecture.md -- What it costs: the attribute blocks of bgp-adj-rib-in
// Related: store_cost_bench_test.go -- the benchmarks that ask this of the store
// Related: compact_updates.go -- the arrival chunks counted here

package adj_rib_in

import (
	"net/netip"
	"runtime"
	"strconv"
	"testing"

	"github.com/ze-software/ze/internal/test/storecost"
)

// costStored is how many routes r holds from address.
func costStored(r *AdjRIBInManager, address netip.Addr) int {
	return r.store.table(receivedPeer{address: address}).length()
}

// settleCostStore brings the attribute tables to what they hold at rest, as their
// worker does. The last released values still wait then, as they do in a router. A
// benchmark starts no worker, so its time is in no other figure.
func settleCostStore(b *testing.B, r *AdjRIBInManager) {
	b.Helper()
	if !r.store.shared.group.SettleForTest() {
		b.Fatal("released values are held back by a read that did not end")
	}
}

// arrivalChunks counts the chunks of UPDATE records that table holds.
func arrivalChunks(table *receivedTable) int {
	held := 0
	for _, chunk := range table.updates.chunks {
		if chunk != nil {
			held++
		}
	}
	return held
}

// arrivalChunksMax is how many chunks a peer may hold that had at most peak UPDATE
// records at once. A new chunk is made only while every other one has lost less than
// a quarter of its 256 records, and so has 193 of them at least.
func arrivalChunksMax(peak int) int { return peak/193 + 1 }

// reportCostChunks reports the arrival chunks of address, and fails past the bound.
func reportCostChunks(b *testing.B, r *AdjRIBInManager, address netip.Addr, peak int) {
	b.Helper()
	held := arrivalChunks(r.store.table(receivedPeer{address: address}))
	if held > arrivalChunksMax(peak) {
		b.Fatalf("%d arrival chunks are left of %d UPDATEs, more than %d", held, peak, arrivalChunksMax(peak))
	}
	b.ReportMetric(float64(held), "arrival-chunks")
}

// BenchmarkAttributeTablesRecordedTable stores the attribute block of every route
// of a recorded table, which ze.test.mrt.file names, and nothing else of the route.
// The block is what receive keeps: NEXT_HOP is out of it where the relay can put it
// back. The references are outside the figure.
//
// VALIDATES: AC-9 of spec-compact-adj-rib-in-storage, the blocks of bgp-adj-rib-in.
// PREVENTS: a table whose sections, index or queues take more than was agreed.
func BenchmarkAttributeTablesRecordedTable(b *testing.B) {
	table := storecost.Open(b)
	for _, neighbors := range []int{1, 10} {
		b.Run("neighbors="+strconv.Itoa(neighbors)+"/attribute-blocks", func(b *testing.B) {
			for b.Loop() {
				routes := table.Routes(neighbors)
				held := make([]attributesRef, 0, routes)
				scratch := make([]byte, 1<<16)
				before := storecost.LiveHeap()
				store := benchManager(b).store
				var storing, releasing storecost.Watch
				table.Each(b, neighbors, func(batch []storecost.Route) {
					storing.Time(b, func() {
						for i := range batch {
							octets, _ := splitBaseAttributes(scratch, batch[i].Attributes, store.place)
							ref, err := storeOctets(store.shared.attributes, scratch[:octets])
							if err != nil {
								b.Fatal(err)
							}
							held = append(held, ref)
						}
					})
				})
				octets := storecost.LiveHeap() - before
				storing.Report(b, "store", routes)
				storecost.ReportHeap(b, "heap", octets, routes)
				b.ReportMetric(float64(octets)/1e6, "heap-MB")
				b.ReportMetric(float64(store.shared.attributes.Figures().Live), "blocks")
				releasing.Time(b, func() {
					for _, ref := range held {
						releaseOctets(store.shared.attributes, ref)
					}
				})
				releasing.Report(b, "release", routes)
				if left := store.shared.group.DrainForTest(); left != 0 {
					b.Fatalf("%d released blocks are held back by a read that did not end", left)
				}
				storecost.ReportLeft(b, "left", storecost.LiveHeap()-before)
				runtime.KeepAlive(store)
				runtime.KeepAlive(held)
				runtime.KeepAlive(scratch)
			}
		})
	}
}
