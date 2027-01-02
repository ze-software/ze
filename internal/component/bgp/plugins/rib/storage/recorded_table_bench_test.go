// Design: docs/architecture/pool-architecture.md -- What it costs: the attribute tables of bgp-rib
// Related: attrparse.go -- ParseAttributes, which fills the tables
// Related: aspathfacts.go -- the table of AS paths

package storage

import (
	"runtime"
	"testing"

	"github.com/ze-software/ze/internal/component/bgp/attrtable"
	"github.com/ze-software/ze/internal/component/bgp/plugins/rib/pool"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/test/storecost"
)

// BenchmarkAttributeTablesRecordedTable stores what bgp-rib keeps of each route of
// a recorded table, which ze.test.mrt.file names: the AS path alone, all
// attributes, and the whole route with its record and prefix. MP_REACH_NLRI and
// MP_UNREACH_NLRI are left out. The references and the route entries of the first
// two are outside their figures.
//
// The times have the locks and the sections of the tables in them, with one
// session that stores. A collection of what the reader of the file left behind
// counts in the processor time. Run one table in a process of its own.
//
// VALIDATES: AC-9 of spec-compact-adj-rib-in-storage: the memory of each table.
// PREVENTS: a table whose sections, index or queues take more than was agreed.
func BenchmarkAttributeTablesRecordedTable(b *testing.B) {
	table := storecost.Open(b)
	for _, row := range []struct {
		name      string
		neighbors int
		measure   func(b *testing.B, table *storecost.Table, neighbors int)
	}{
		{"neighbors=1/as-paths", 1, measureRecordedPaths},
		{"neighbors=10/as-paths", 10, measureRecordedPaths},
		{"neighbors=all/as-paths", table.Neighbors(), measureRecordedPaths},
		{"neighbors=1/attributes", 1, measureRecordedAttributes},
		{"neighbors=10/attributes", 10, measureRecordedAttributes},
		{"neighbors=1/routes", 1, measureRecordedRoutes},
		{"neighbors=10/routes", 10, measureRecordedRoutes},
	} {
		b.Run(row.name, func(b *testing.B) {
			for b.Loop() {
				row.measure(b, table, row.neighbors)
			}
		})
	}
}

// reportRecordedHeap reports what the tables hold now, for each route and in all.
func reportRecordedHeap(b *testing.B, octets int64, routes int) {
	b.Helper()
	storecost.ReportHeap(b, "heap", octets, routes)
	b.ReportMetric(float64(octets)/1e6, "heap-MB")
	b.ReportMetric(float64(routes), "routes")
}

// reportRecordedLeft brings the tables to what they hold at rest, as their worker
// does, and reports the heap that is left. The last released values still wait then.
func reportRecordedLeft(b *testing.B, before int64) {
	b.Helper()
	if !pool.SettleForTest() {
		b.Fatal("released values are held back by a read that did not end")
	}
	storecost.ReportLeft(b, "left", storecost.LiveHeap()-before)
}

// recordedTableFigures returns the figures of the attribute table of that name.
func recordedTableFigures(b *testing.B, name string) attrtable.Figures {
	b.Helper()
	for _, table := range pool.AllNamedPools() {
		if table.Name() == name {
			return table.Figures()
		}
	}
	b.Fatalf("no attribute table has the name %q", name)
	return attrtable.Figures{}
}

func measureRecordedPaths(b *testing.B, table *storecost.Table, neighbors int) {
	held := make([]ASPathRef, 0, table.Routes(neighbors))
	before := storecost.LiveHeap()
	var storing, releasing storecost.Watch
	table.Each(b, neighbors, func(batch []storecost.Route) {
		storing.Time(b, func() {
			for i := range batch {
				_, _, path, found := attribute.AttrFind(batch[i].Attributes, attribute.AttrASPath)
				if !found {
					continue
				}
				ref, err := paths.Store(path)
				if err != nil {
					b.Fatal(err)
				}
				held = append(held, ref)
			}
		})
	})
	storing.Report(b, "store", len(held))
	reportRecordedHeap(b, storecost.LiveHeap()-before, len(held))
	b.ReportMetric(float64(recordedTableFigures(b, "as-path").Live), "nodes-and-cells")
	releasing.Time(b, func() {
		for _, ref := range held {
			if err := paths.Release(ref); err != nil {
				b.Fatal(err)
			}
		}
	})
	releasing.Report(b, "release", len(held))
	reportRecordedLeft(b, before)
	runtime.KeepAlive(held)
}

func measureRecordedAttributes(b *testing.B, table *storecost.Table, neighbors int) {
	entries := make([]RouteEntry, 0, table.Routes(neighbors))
	before := storecost.LiveHeap()
	var storing, reading, releasing storecost.Watch
	table.Each(b, neighbors, func(batch []storecost.Route) {
		storing.Time(b, func() {
			for i := range batch {
				entry, err := ParseAttributes(batch[i].Attributes)
				if err != nil {
					b.Fatal(err)
				}
				entries = append(entries, entry)
			}
		})
	})
	storing.Report(b, "store", len(entries))
	reportRecordedHeap(b, storecost.LiveHeap()-before, len(entries))
	b.ReportMetric(float64(recordedTableFigures(b, "attribute-list").Live), "lists")
	reading.Time(b, func() {
		for i := range entries {
			if _, err := entries[i].ToWireBytes(); err != nil {
				b.Fatal(err)
			}
		}
	})
	reading.Report(b, "read", len(entries))
	releasing.Time(b, func() {
		for i := range entries {
			entries[i].Release()
		}
	})
	releasing.Report(b, "release", len(entries))
	reportRecordedLeft(b, before)
	runtime.KeepAlive(entries)
}

func measureRecordedRoutes(b *testing.B, table *storecost.Table, neighbors int) {
	before := storecost.LiveHeap()
	ribs := make([]*PeerRIB, min(neighbors, table.Neighbors()))
	for i := range ribs {
		ribs[i] = NewPeerRIB("192.0.2.1")
	}
	var storing, releasing storecost.Watch
	table.Each(b, neighbors, func(batch []storecost.Route) {
		storing.Time(b, func() {
			for i := range batch {
				fam := family.IPv4Unicast
				if batch[i].IPv6 {
					fam = family.IPv6Unicast
				}
				ribs[batch[i].Neighbor].Insert(fam, batch[i].Attributes, batch[i].NLRI)
			}
		})
	})
	stored := 0
	for _, rib := range ribs {
		stored += rib.Len()
	}
	if want := table.Routes(neighbors); stored != want {
		b.Fatalf("the received RIBs hold %d routes, want %d", stored, want)
	}
	storing.Report(b, "store", stored)
	reportRecordedHeap(b, storecost.LiveHeap()-before, stored)
	storecost.ReportCollection(b)
	releasing.Time(b, func() {
		for _, rib := range ribs {
			rib.Clear()
		}
	})
	releasing.Report(b, "release", stored)
	reportRecordedLeft(b, before)
	runtime.KeepAlive(ribs)
}
