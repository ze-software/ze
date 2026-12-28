//go:build linux

// Design: docs/architecture/doctor-and-health-checks.md -- the kernel capability tier
// Related: probe_next_table_linux.go -- NextTable and nextTableProbeEncap

package kernelcap

import (
	"errors"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

// VALIDATES: the next-table probe classifies nil -> StatePresent, EOPNOTSUPP and
// EINVAL -> StateAbsent naming CONFIG_LWTUNNEL_NEXT_TABLE and "run Ze on Ze's
// own kernel (-ze)", and other errnos -> StateUnknown, while nextTableProbeEncap
// encodes/decodes LWT_NEXT_TABLE_ID cleanly.
// PREVENTS: a stock kernel without patch 0016 read as present, or an EPERM
// permission failure read as absent.
func TestNextTableProbeClassificationAndEncap(t *testing.T) {
	t.Run("classification", func(t *testing.T) {
		present := classifyNextTableRouteAddError(nil)
		if present.State != StatePresent || present.Reason != nil {
			t.Fatalf("nil err -> (%v, %v), want (present, nil)", present.State, present.Reason)
		}

		for _, absentErr := range []error{unix.EOPNOTSUPP, unix.EINVAL} {
			res := classifyNextTableRouteAddError(absentErr)
			if res.State != StateAbsent {
				t.Fatalf("%v -> %v, want absent", absentErr, res.State)
			}
			if !errors.Is(res.Reason, absentErr) {
				t.Errorf("reason %v does not wrap %v", res.Reason, absentErr)
			}
			for _, want := range []string{"CONFIG_LWTUNNEL_NEXT_TABLE", "run Ze on Ze's own kernel (-ze)"} {
				if !strings.Contains(res.Reason.Error(), want) {
					t.Errorf("reason %q does not mention %q", res.Reason, want)
				}
			}
		}

		unk := classifyNextTableRouteAddError(unix.EPERM)
		if unk.State != StateUnknown {
			t.Fatalf("EPERM -> %v, want unknown", unk.State)
		}
		if !errors.Is(unk.Reason, unix.EPERM) {
			t.Errorf("reason %v does not wrap EPERM", unk.Reason)
		}
	})

	t.Run("encap encode decode equality", func(t *testing.T) {
		enc := &nextTableProbeEncap{tableID: 254}
		if enc.Type() != lwtunnelEncapNextTable {
			t.Fatalf("Type() = %d, want %d", enc.Type(), lwtunnelEncapNextTable)
		}
		raw, err := enc.Encode()
		if err != nil {
			t.Fatalf("Encode: %v", err)
		}
		var dec nextTableProbeEncap
		if err := dec.Decode(raw); err != nil {
			t.Fatalf("Decode: %v", err)
		}
		if !enc.Equal(&dec) {
			t.Errorf("decoded encap %v != %v", &dec, enc)
		}
		if enc.Equal(&nextTableProbeEncap{tableID: 1001}) {
			t.Error("different table IDs compared equal")
		}
		if err := (&nextTableProbeEncap{tableID: 0}).Decode(nil); err == nil {
			t.Error("empty buffer decoded without error")
		}
		if _, err := (&nextTableProbeEncap{}).Encode(); err == nil {
			t.Error("zero tableID encoded without error")
		}
	})
}

// VALIDATES: NextTable memoizes the first definitive StatePresent or
// StateAbsent verdict for the process life, and never memoizes StateUnknown or
// StateDenied.
// PREVENTS: spawning a throwaway network namespace on every doctor/start/reload
// call, or permanently caching a transient unknown/denied verdict.
func TestNextTableProbeMemoization(t *testing.T) {
	t.Run("definitive verdicts memoize", func(t *testing.T) {
		for _, want := range []Result{
			{State: StatePresent},
			nextTableAbsentResult(unix.EOPNOTSUPP),
		} {
			orig := nextTableProbeRunner
			t.Cleanup(func() {
				nextTableProbeRunner = orig
				resetNextTableProbeMemo()
			})
			resetNextTableProbeMemo()

			runs := 0
			nextTableProbeRunner = func() Result {
				runs++
				return want
			}
			got1 := NextTable()
			got2 := NextTable()
			if got1.State != want.State || got2.State != want.State {
				t.Fatalf("got (%v, %v), want %v", got1.State, got2.State, want.State)
			}
			if runs != 1 {
				t.Errorf("runs = %d, want 1", runs)
			}
		}
	})

	t.Run("non-definitive verdicts do not memoize", func(t *testing.T) {
		for _, nonDef := range []Result{
			{State: StateUnknown, Reason: errors.New("cap needed")},
			{State: StateDenied, Reason: errors.New("denied")},
		} {
			orig := nextTableProbeRunner
			t.Cleanup(func() {
				nextTableProbeRunner = orig
				resetNextTableProbeMemo()
			})
			resetNextTableProbeMemo()

			runs := 0
			nextTableProbeRunner = func() Result {
				runs++
				if runs < 2 {
					return nonDef
				}
				return Result{State: StatePresent}
			}
			got1 := NextTable()
			got2 := NextTable()
			got3 := NextTable()
			if got1.State != nonDef.State {
				t.Fatalf("call 1 = %v, want %v", got1.State, nonDef.State)
			}
			if got2.State != StatePresent || got3.State != StatePresent {
				t.Fatalf("calls 2,3 = (%v, %v), want present", got2.State, got3.State)
			}
			if runs != 2 {
				t.Errorf("runs = %d, want 2", runs)
			}
		}
	})
}
