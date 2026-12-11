// VALIDATES: parseKernelLogPipeOps accepts a `| first` count from 1 to 10000
// and refuses any other count and a missing count, answers a level the
// kernel-log-level kind would refuse as an internal fault,
// drainKmsg terminates on BOTH of its exits, and isEAGAIN unwraps wrapped
// syscall.EAGAIN errors.
// PREVENTS: a mis-parsed kernel-log level filter (silently widening/narrowing the
// output), an out-of-range count reaching the reader, or a missed EAGAIN causing a
// non-blocking read to be treated as fatal.

//go:build linux

package cmd

import (
	"errors"
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/component/command"
)

// assertKernelFirstRefusal holds a `| first` refusal to its contract: it names
// the count typed (when one was typed), states the accepted range, and gives
// the default count as a pasteable fix.
func assertKernelFirstRefusal(t *testing.T, typed, refusal string) {
	t.Helper()
	if typed != "" && !strings.Contains(refusal, `"`+typed+`"`) {
		t.Errorf("refusal for %q does not name the count typed: %q", typed, refusal)
	}
	if !strings.Contains(refusal, "from 1 to 10000") {
		t.Errorf("refusal for %q does not state the accepted range: %q", typed, refusal)
	}
	if !strings.Contains(refusal, "show system kernel-log | first 50") {
		t.Errorf("refusal for %q does not carry the fix: %q", typed, refusal)
	}
}

// recordPair returns a non-blocking (reader, writer) descriptor pair that
// preserves MESSAGE BOUNDARIES, because /dev/kmsg does: one read returns exactly
// one record. A pipe would concatenate the writes into a single read and the
// per-record parsing under test would never be exercised.
func recordPair(t *testing.T) (r, w int) {
	t.Helper()
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_DGRAM|syscall.SOCK_NONBLOCK|syscall.SOCK_CLOEXEC, 0)
	if err != nil {
		t.Fatalf("socketpair: %v", err)
	}
	return fds[0], fds[1]
}

// parseKernelLogPipeOps must accept `| first` only in 1..maxKernelLogCount and
// refuse anything else, because the value sizes the slice the handler returns to
// an operator over the wire and a silent fallback to the default would answer a
// typo with a count nobody asked for.
func TestParseKernelLogArgsBounds(t *testing.T) {
	firstOp := func(args ...string) command.PipeOperation {
		return command.PipeOperation{Name: kernelLogPipeFirst, Args: args}
	}
	levelOp := func(lvl string) command.PipeOperation {
		return command.PipeOperation{Name: kernelLogPipeLimit, Args: []string{kernelLogLimitKeyLvl, lvl}}
	}

	for _, tc := range []struct {
		name      string
		ops       []command.PipeOperation
		wantCount int
		wantLevel int
	}{
		{"no args", nil, defaultKernelLogCount, 7},
		{"lower bound", []command.PipeOperation{firstOp("1")}, 1, 7},
		{"upper bound", []command.PipeOperation{firstOp("10000")}, maxKernelLogCount, 7},
		{"smallest count wins", []command.PipeOperation{firstOp("20"), firstOp("5")}, 5, 7},
		{"level name", []command.PipeOperation{levelOp("err")}, defaultKernelLogCount, 3},
		{"count and level", []command.PipeOperation{firstOp("5"), levelOp("warning")}, 5, 4},
	} {
		t.Run(tc.name, func(t *testing.T) {
			count, level, refusal, fault := parseKernelLogPipeOps(tc.ops)
			if refusal != nil {
				t.Fatalf("parseKernelLogPipeOps refused: %v", refusal)
			}
			if fault != nil {
				t.Fatalf("parseKernelLogPipeOps faulted: %v", fault)
			}
			if count != tc.wantCount {
				t.Errorf("count = %d, want %d", count, tc.wantCount)
			}
			if level != tc.wantLevel {
				t.Errorf("maxLevel = %d, want %d", level, tc.wantLevel)
			}
		})
	}

	// `| limit level <word>` with a word the kernel does not define never
	// reaches the handler: the kernel-log-level kind refuses it at the
	// dispatcher (TestKernelLogDispatcherRefusesLevelOutsideKind). A caller
	// that hands one in anyway gets an internal fault, never the widest level
	// and never a second operator refusal.
	for _, tc := range []struct {
		name string
		ops  []command.PipeOperation
	}{
		{"unknown level word", []command.PipeOperation{levelOp("warn")}},
		{"level number above range", []command.PipeOperation{firstOp("5"), levelOp("8")}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, refusal, fault := parseKernelLogPipeOps(tc.ops)
			if refusal != nil {
				t.Fatalf("parseKernelLogPipeOps(%v) refused as an operator error %v, want an internal fault", tc.ops, refusal)
			}
			if fault == nil {
				t.Fatalf("parseKernelLogPipeOps(%v) accepted, want an internal fault", tc.ops)
			}
		})
	}

	// `| first` with a count that is missing, not a number, or outside
	// 1..maxKernelLogCount is refused, never read as the default count,
	// including beside a valid `| first` or `| limit level`.
	for _, tc := range []struct {
		name  string
		ops   []command.PipeOperation
		typed string
	}{
		{"below lower bound", []command.PipeOperation{firstOp("0")}, "0"},
		{"zero after a valid count", []command.PipeOperation{firstOp("5"), firstOp("0")}, "0"},
		{"negative", []command.PipeOperation{firstOp("-1")}, "-1"},
		{"above upper bound", []command.PipeOperation{firstOp("10001")}, "10001"},
		{"non-numeric", []command.PipeOperation{firstOp("many")}, "many"},
		{"non-numeric beside a level", []command.PipeOperation{levelOp("err"), firstOp("5x")}, "5x"},
		{"count with no value", []command.PipeOperation{firstOp()}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, refusal, _ := parseKernelLogPipeOps(tc.ops)
			if refusal == nil {
				t.Fatalf("parseKernelLogPipeOps(%v) accepted, want a refusal", tc.ops)
			}
			assertKernelFirstRefusal(t, tc.typed, refusal.Error())
		})
	}

	// `| limit` with other than one key and one value, or with a key other
	// than level, is refused by the command itself, never skipped.
	limitOp := func(args ...string) command.PipeOperation {
		return command.PipeOperation{Name: kernelLogPipeLimit, Args: args}
	}
	for _, tc := range []struct {
		name        string
		ops         []command.PipeOperation
		wantProblem string
	}{
		{"limit with no words", []command.PipeOperation{limitOp()}, "| limit on show system kernel-log needs one key and one value"},
		{"limit with one word", []command.PipeOperation{limitOp("level")}, "| limit on show system kernel-log needs one key and one value"},
		{"limit with three words", []command.PipeOperation{limitOp("level", "err", "warning")}, "| limit on show system kernel-log needs one key and one value"},
		{"limit with an unknown key", []command.PipeOperation{firstOp("5"), limitOp("facility", "kern")}, `unknown | limit key "facility" for show system kernel-log`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, _, refusal, _ := parseKernelLogPipeOps(tc.ops)
			if refusal == nil {
				t.Fatalf("parseKernelLogPipeOps(%v) accepted, want a refusal", tc.ops)
			}
			if !strings.Contains(refusal.Error(), tc.wantProblem) {
				t.Errorf("refusal %q does not name the problem %q", refusal.Error(), tc.wantProblem)
			}
			if !strings.Contains(refusal.Error(), "show system kernel-log | limit level err") {
				t.Errorf("refusal %q does not carry the fix", refusal.Error())
			}
		})
	}
	// The retired positional spellings (`count <n>`, `level <lvl>`) are judged
	// by the dispatcher (TestKernelLogDispatcherRetiredSpellings), and so is a
	// stray word (TestKernelLogDispatcherRefusesLeftoverWord).
}

// drainKmsg must RETURN once the descriptor has no more records queued.
//
// The reader it replaced used os.OpenFile + (*os.File).Read, which registers the
// descriptor with the runtime netpoller on Linux; a pollable descriptor never
// surfaces EAGAIN, it parks the goroutine until the fd is readable again. On
// /dev/kmsg that is "until the kernel logs a new message", so the drained case
// blocked forever, the ze-host:show-system-kernel-log RPC never answered, and
// test/plugin/system-kernel-log-show.ci timed out on any host privileged enough
// to open the device. Both exits are covered here: a drained non-blocking
// descriptor (EAGAIN) and one whose writer has closed (0, nil).
func TestDrainKmsgTerminates(t *testing.T) {
	for _, tc := range []struct {
		name        string
		closeWriter bool
	}{
		{"drained returns EAGAIN", false},
		{"writer closed returns EOF", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, w := recordPair(t)
			defer syscall.Close(r) //nolint:errcheck // test cleanup

			// Two records the reader must collect before it runs dry.
			if _, err := syscall.Write(w, []byte("6,1,100;first message")); err != nil {
				t.Fatalf("write: %v", err)
			}
			if _, err := syscall.Write(w, []byte("3,2,200;second message")); err != nil {
				t.Fatalf("write: %v", err)
			}
			if tc.closeWriter {
				if err := syscall.Close(w); err != nil {
					t.Fatalf("close writer: %v", err)
				}
			} else {
				defer syscall.Close(w) //nolint:errcheck // test cleanup
			}

			done := make(chan []map[string]any, 1)
			go func() { done <- drainKmsg(r, 10, 7) }()

			select {
			case entries := <-done:
				if len(entries) != 2 {
					t.Fatalf("entries = %d, want 2: %v", len(entries), entries)
				}
				if got := entries[0]["message"]; got != "first message" {
					t.Errorf("entries[0].message = %v, want %q", got, "first message")
				}
				if got := entries[1]["level"]; got != "err" {
					t.Errorf("entries[1].level = %v, want %q", got, "err")
				}
			case <-time.After(5 * time.Second):
				t.Fatal("drainKmsg did not return: the drained-descriptor exit is unreachable again, which hangs `show system kernel-log`")
			}
		})
	}
}

// The newest-N trim must keep the LAST count entries, not the first: an operator
// asking for `count 5` wants the five most recent kernel messages.
func TestDrainKmsgKeepsNewest(t *testing.T) {
	r, w := recordPair(t)
	defer syscall.Close(r) //nolint:errcheck // test cleanup

	for i := 1; i <= 4; i++ {
		rec := fmt.Sprintf("6,%d,%d00;message %d", i, i, i)
		if _, err := syscall.Write(w, []byte(rec)); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	if err := syscall.Close(w); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	entries := drainKmsg(r, 2, 7)
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if got := entries[0]["message"]; got != "message 3" {
		t.Errorf("entries[0].message = %v, want %q", got, "message 3")
	}
	if got := entries[1]["message"]; got != "message 4" {
		t.Errorf("entries[1].message = %v, want %q", got, "message 4")
	}
}

// A level filter must drop records above the requested maximum.
func TestDrainKmsgFiltersByLevel(t *testing.T) {
	r, w := recordPair(t)
	defer syscall.Close(r) //nolint:errcheck // test cleanup

	if _, err := syscall.Write(w, []byte("3,1,100;an error")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if _, err := syscall.Write(w, []byte("7,2,200;a debug line")); err != nil {
		t.Fatalf("write: %v", err)
	}
	if err := syscall.Close(w); err != nil {
		t.Fatalf("close writer: %v", err)
	}

	entries := drainKmsg(r, 10, 3)
	if len(entries) != 1 {
		t.Fatalf("entries = %d, want 1 (debug must be filtered out)", len(entries))
	}
	if got := entries[0]["message"]; got != "an error" {
		t.Errorf("entries[0].message = %v, want %q", got, "an error")
	}
}

func TestIsEAGAIN(t *testing.T) {
	if !isEAGAIN(syscall.EAGAIN) {
		t.Error("isEAGAIN(EAGAIN) = false, want true")
	}
	if !isEAGAIN(fmt.Errorf("read failed: %w", syscall.EAGAIN)) {
		t.Error("isEAGAIN(wrapped EAGAIN) = false, want true")
	}
	if isEAGAIN(nil) {
		t.Error("isEAGAIN(nil) = true, want false")
	}
	if isEAGAIN(errors.New("boom")) {
		t.Error("isEAGAIN(unrelated) = true, want false")
	}
}
