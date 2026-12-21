// Design: docs/architecture/flowexport/flow-export-2-flow-records.md -- sampling worker read-failure warning tests

package flowexport

import (
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/plugins/flowexport/sampling"
)

// failingPsampleReader fails its first Read, then blocks until Close. waiting is
// closed when the worker comes back for a second Read.
type failingPsampleReader struct {
	*stubPsampleReader
	err     error
	failed  bool
	waiting chan struct{}
	once    sync.Once
}

func (r *failingPsampleReader) Read() (sampling.SampledPacket, error) {
	if !r.failed {
		r.failed = true
		return sampling.SampledPacket{}, r.err
	}
	r.once.Do(func() { close(r.waiting) })
	return r.stubPsampleReader.Read()
}

// captureWarnings sends the plugin's warnings to the returned buffer for the
// life of the test.
func captureWarnings(t *testing.T) *flowSyncBuf {
	t.Helper()
	orig := loggerPtr.Load()
	t.Cleanup(func() { loggerPtr.Store(orig) })
	buf := &flowSyncBuf{}
	setLogger(slog.New(slog.NewTextHandler(buf, &slog.HandlerOptions{Level: slog.LevelWarn})))
	return buf
}

// VALIDATES: the first psample read that fails is told to the operator, with its
// cause and a fix, and the worker reads on.
// PREVENTS: packet sampling exporting nothing without a word, as it did below
// ten failures in a row.
func TestSamplingWorkerWarnsOfTheFirstFailedRead(t *testing.T) {
	origReader := newPsampleReaderFn
	t.Cleanup(func() { newPsampleReaderFn = origReader })
	reader := &failingPsampleReader{
		stubPsampleReader: newStubPsampleReader(),
		err:               errors.New("odd message"),
		waiting:           make(chan struct{}),
	}
	newPsampleReaderFn = func() (psampleReader, error) { return reader, nil }
	logBuf := captureWarnings(t)

	w := newSamplingWorker(nil, nil)
	w.Start()
	select {
	case <-reader.waiting:
	case <-time.After(10 * time.Second):
		t.Error("the worker did not read again after a failed read")
	}
	w.Stop()

	out := logBuf.String()
	for _, want := range []string{"level=WARN", "failed-reads=1", "odd message", "fix="} {
		if !strings.Contains(out, want) {
			t.Errorf("WARN log missing %q:\n%s", want, out)
		}
	}
	if got := strings.Count(out, "level=WARN"); got != 1 {
		t.Errorf("warnings = %d, want 1:\n%s", got, out)
	}
}

// VALIDATES: failures that last are told again once per psampleWarnInterval,
// with the number of reads that failed since the last warning.
// PREVENTS: a permanent failure told once and then never again, and a warning
// for each failed read.
func TestReadFailuresWarnOncePerInterval(t *testing.T) {
	logBuf := captureWarnings(t)
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cause := errors.New("odd message")

	var f readFailures
	f.add(start, cause)
	f.add(start.Add(time.Second), cause)
	f.add(start.Add(psampleWarnInterval-time.Nanosecond), cause)
	if got := strings.Count(logBuf.String(), "level=WARN"); got != 1 {
		t.Fatalf("warnings inside one interval = %d, want 1:\n%s", got, logBuf.String())
	}

	f.add(start.Add(psampleWarnInterval), cause)
	out := logBuf.String()
	if got := strings.Count(out, "level=WARN"); got != 2 {
		t.Fatalf("warnings after the interval = %d, want 2:\n%s", got, out)
	}
	if !strings.Contains(out, "failed-reads=3") {
		t.Errorf("the second warning does not count the 3 reads since the first:\n%s", out)
	}
}

// scriptedRead is one Read of a scriptedPsampleReader: what it returns, and how
// long it blocks first.
type scriptedRead struct {
	after time.Duration
	pkt   sampling.SampledPacket
	err   error
}

// scriptedPsampleReader returns its reads in order, then blocks until Close.
type scriptedPsampleReader struct {
	*stubPsampleReader
	reads []scriptedRead
}

func (r *scriptedPsampleReader) Read() (sampling.SampledPacket, error) {
	if len(r.reads) == 0 {
		return r.stubPsampleReader.Read()
	}
	read := r.reads[0]
	r.reads = r.reads[1:]
	time.Sleep(read.after)
	return read.pkt, read.err
}

// burstOfFailures is three reads that fail at once, each with its own cause.
func burstOfFailures() []scriptedRead {
	return []scriptedRead{
		{err: errors.New("first cause")},
		{err: errors.New("second cause")},
		{err: errors.New("third cause")},
	}
}

// startScriptedWorker starts a sampling worker over reads, with an exporter that
// has no collector. The caller MUST be inside a synctest bubble, so the worker's
// clock is the bubble's, and MUST call Stop on the worker.
func startScriptedWorker(t *testing.T, issues *issuequeue.Queue, reads []scriptedRead) *samplingWorker {
	t.Helper()
	origReader := newPsampleReaderFn
	t.Cleanup(func() { newPsampleReaderFn = origReader })
	reader := &scriptedPsampleReader{stubPsampleReader: newStubPsampleReader(), reads: reads}
	newPsampleReaderFn = func() (psampleReader, error) { return reader, nil }
	stubLinks(t, sampling.Link{Index: 7, Name: "eth7", Ethernet: true}) // where the scripted samples come from
	w := newSamplingWorker(&exporter{}, nil)
	w.setIssueQueue(issues)
	w.Start()
	return w
}

// warningLines returns the log's warnings, one to a line.
func warningLines(logBuf *flowSyncBuf) []string {
	var lines []string
	for line := range strings.Lines(logBuf.String()) {
		if strings.Contains(line, "level=WARN") {
			lines = append(lines, line)
		}
	}
	return lines
}

// VALIDATES: a burst of failed reads is told whole, with its last cause, by the
// first successful read a psampleWarnInterval after the first warning; and each
// warning reaches the report bus under its doctor code.
// PREVENTS: three failed reads reported as one until a later read fails.
func TestSamplingWorkerTellsABurstAfterASuccessfulRead(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logBuf := captureWarnings(t)
		publisher := &flowStubPublisher{}
		issues := issuequeue.Start(publisher)
		sample := sampling.SampledPacket{IfIndex: 7, Rate: 1, OrigSize: 60}
		w := startScriptedWorker(t, issues, append(burstOfFailures(),
			scriptedRead{after: psampleWarnInterval - time.Second, pkt: sample},
			scriptedRead{after: time.Second, pkt: sample},
		))

		time.Sleep(psampleWarnInterval - time.Nanosecond)
		synctest.Wait()
		if got := warningLines(logBuf); len(got) != 1 {
			t.Errorf("warnings inside the interval = %d, want 1:\n%s", len(got), logBuf.String())
		}

		time.Sleep(time.Nanosecond)
		synctest.Wait()
		got := warningLines(logBuf)
		if len(got) == 2 {
			for _, want := range []string{"failed-reads=2", "third cause", codeDoctorFlowexportSampleReadFailed, "report=queued"} {
				if !strings.Contains(got[1], want) {
					t.Errorf("the second warning misses %q: %s", want, got[1])
				}
			}
		} else {
			t.Errorf("warnings after a successful read = %d, want 2:\n%s", len(got), logBuf.String())
		}

		w.Stop()
		issues.Stop()
		if got := warningLines(logBuf); len(got) != 2 {
			t.Errorf("warnings after the stop = %d, want the same 2:\n%s", len(got), logBuf.String())
		}
		if raised := publisher.raisedByCode(codeDoctorFlowexportSampleReadFailed); len(raised) != 2 {
			t.Errorf("reports raised = %d, want 2", len(raised))
		}
	})
}

// VALIDATES: the failed reads no warning has told yet are told when the worker
// stops, with their last cause, and the read that Stop ends is not one of them.
// PREVENTS: a burst just before a reload or a stop reported as one failed read.
func TestSamplingWorkerTellsTheRestWhenItStops(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		logBuf := captureWarnings(t)
		w := startScriptedWorker(t, nil, burstOfFailures())
		synctest.Wait()
		if got := warningLines(logBuf); len(got) != 1 {
			t.Errorf("warnings before the stop = %d, want 1:\n%s", len(got), logBuf.String())
		}

		w.Stop()
		got := warningLines(logBuf)
		if len(got) != 2 {
			t.Fatalf("warnings after the stop = %d, want 2:\n%s", len(got), logBuf.String())
		}
		for _, want := range []string{"failed-reads=2", "third cause"} {
			if !strings.Contains(got[1], want) {
				t.Errorf("the last warning misses %q: %s", want, got[1])
			}
		}
	})
}
