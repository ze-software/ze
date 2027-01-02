// Design: docs/architecture/pool-architecture.md -- What it costs: the figures these measure
// Related: recorded.go -- the routes they are measured on

package storecost

import (
	"runtime"
	"syscall"
	"testing"
	"time"
)

// LiveHeap returns the octets in use after two collections. The second one frees
// what the first one only finished with.
func LiveHeap() int64 {
	runtime.GC()
	runtime.GC()
	var memory runtime.MemStats
	runtime.ReadMemStats(&memory)
	return int64(memory.HeapAlloc) //nolint:gosec // a heap is below 2^63 octets
}

// ReportHeap reports octets as a share of each of n routes.
func ReportHeap(b *testing.B, name string, octets int64, n int) {
	b.Helper()
	if n == 0 {
		b.Fatalf("%s: no route to share %d octets of heap", name, octets)
	}
	b.ReportMetric(float64(octets)/float64(n), name+"-B/route")
}

// ReportLeft reports the heap that is left of what was stored, in octets.
func ReportLeft(b *testing.B, name string, octets int64) {
	b.Helper()
	b.ReportMetric(float64(octets), name+"-B")
}

// Watch adds up the time of one kind of step. Wall is what the clock shows.
// Processor is what every thread of this process used, the collector included,
// and other work on the machine does not count in it. The zero value is ready.
type Watch struct {
	Wall, Processor time.Duration
}

// Time runs step and adds what it took.
func (w *Watch) Time(tb testing.TB, step func()) {
	tb.Helper()
	wall, processor := time.Now(), processorTime(tb)
	step()
	w.Wall += time.Since(wall)
	w.Processor += processorTime(tb) - processor
}

// Report reports the time for each of n routes.
func (w *Watch) Report(b *testing.B, name string, n int) {
	b.Helper()
	if n == 0 {
		b.Fatalf("%s: no route to share the time", name)
	}
	b.ReportMetric(float64(w.Wall)/float64(n), name+"-ns/route")
	b.ReportMetric(float64(w.Processor)/float64(n), name+"-cpu-ns/route")
}

// ReportCollection reports one collection of what is live now: how long it took,
// its processor time, and how long it stopped the program. The caller MUST keep
// what it measures reachable until the call has returned.
func ReportCollection(b *testing.B) {
	b.Helper()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	var collection Watch
	collection.Time(b, runtime.GC)
	runtime.ReadMemStats(&after)
	b.ReportMetric(float64(collection.Wall)/float64(time.Millisecond), "gc-ms")
	b.ReportMetric(float64(collection.Processor)/float64(time.Millisecond), "gc-cpu-ms")
	b.ReportMetric(float64(after.PauseTotalNs-before.PauseTotalNs)/float64(time.Microsecond), "gc-pause-us")
}

func processorTime(tb testing.TB) time.Duration {
	tb.Helper()
	var used syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &used); err != nil {
		tb.Fatalf("read the processor time of this process: %v", err)
	}
	return time.Duration(used.Utime.Nano() + used.Stime.Nano())
}
