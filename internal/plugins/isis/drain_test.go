// Design: docs/architecture/isis/isis-6-lsdb.md -- IS-IS shutdown drain unit tests.
// Related: drain.go -- engine.drain handler and budget constant
// Related: lsdb_wiring.go -- LSP 0 overload bit and Q-8 drain prefix metrics
//
// VALIDATES: spec-daemon-drain-before-stop AC-12 (LSP 0 overload bit set and
// reflected in show isis database), AC-22 (overload bit and raised prefix
// metrics survive later regenerations during the drain wait), AC-25 (c)
// (restart kind drains identically to stop), and AC-33 / Q-8 (wide IPv4/IPv6
// prefixes raised to 0x7f000000 and narrow entries to 63 across connected,
// redistributed, and leaked sources without mutating stored sets, and
// originationUnchanged sees the first drain regeneration as a change).
// PREVENTS: shutdown teardown dropping IS-IS adjacencies without flooding an
// overloaded LSP 0, mutating configured prefix metrics in place, skipping
// drain on restart, or losing drain state on a later regeneration.

package isis

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/spf"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
	"github.com/ze-software/ze/internal/plugins/isis/types"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

const (
	drainTestConfigL1L2 = `{"isis":{"net":"49.0001.0000.0000.0001.00","drain-on-shutdown":"5","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","metric":"10","hello-interval":"3600","address-family":{"ipv4-unicast":{"af":"ipv4-unicast"},"ipv6-unicast":{"af":"ipv6-unicast"}}}}}}}`
	drainTestConfigZero = `{"isis":{"net":"49.0001.0000.0000.0001.00","drain-on-shutdown":"0","interfaces":{"interface":{"eth0":{"circuit-type":"point-to-point","metric":"10","hello-interval":"3600"}}}}}`
	drainTestPrefixV4   = "198.51.100.0/24"
)

// drainCaptureBackend records every raw PDU transmitted on opened circuits so
// tests can prove drain floods the overloaded LSP immediately instead of
// waiting for the periodic 5 s flood ticker.
type drainCaptureBackend struct {
	mu   sync.Mutex
	sent [][]byte
}

func (b *drainCaptureBackend) OpenCircuit(name string) (transport.CircuitHandle, error) {
	return &drainCaptureCircuit{
		name:    name,
		recv:    make(chan transport.RawFrame),
		backend: b,
	}, nil
}

func (b *drainCaptureBackend) record(pdu []byte) {
	cp := append([]byte(nil), pdu...)
	b.mu.Lock()
	b.sent = append(b.sent, cp)
	b.mu.Unlock()
}

func (b *drainCaptureBackend) sentOverloadedLSPs() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	count := 0
	for _, raw := range b.sent {
		pdu, err := packet.DecodePDU(raw)
		if err != nil || pdu.LSP == nil {
			continue
		}
		overloaded := pdu.LSP.TypeBlock&packet.LSPFlagOverload != 0 && pdu.LSP.LSPID.LSPNumber() == 0
		packet.ReleaseTLVs(pdu.LSP.TLVs)
		if overloaded {
			count++
		}
	}
	return count
}

type drainCaptureCircuit struct {
	name    string
	recv    chan transport.RawFrame
	once    sync.Once
	backend *drainCaptureBackend
}

func (c *drainCaptureCircuit) IfIndex() int                   { return 1 }
func (c *drainCaptureCircuit) HWAddr() [transport.MACLen]byte { return [transport.MACLen]byte{} }
func (c *drainCaptureCircuit) MTU() int                       { return 1500 }
func (c *drainCaptureCircuit) Recv() <-chan transport.RawFrame {
	return c.recv
}

func (c *drainCaptureCircuit) Send(_, _ [transport.MACLen]byte, pdu []byte) error {
	c.backend.record(pdu)
	return nil
}

func (c *drainCaptureCircuit) Close() error {
	c.once.Do(func() { close(c.recv) })
	return nil
}

func startedDrainEngine(t *testing.T, cfgJSON string) (*engine, *drainCaptureBackend) {
	t.Helper()
	cfg, err := parseISISConfig(sec(cfgJSON))
	if err != nil {
		t.Fatalf("parseISISConfig: %v", err)
	}
	backend := &drainCaptureBackend{}
	eng := newEngine(transport.New(backend))
	eng.setConfig(cfg)
	if err := eng.openCircuits(); err != nil {
		t.Fatalf("openCircuits: %v", err)
	}
	t.Cleanup(eng.shutdown)
	return eng, backend
}

// snapshotOwnOverload decodes databaseSnapshot (`show isis database`) and
// returns the `overload` field of this node's own fragment 0 at level.
func snapshotOwnOverload(t *testing.T, eng *engine, node types.SystemID, level lsdb.Level) bool {
	t.Helper()
	wantID := types.NewLSPID(types.NewSourceID(node, 0), 0).String()
	wantLevel := level.String()
	blob, err := json.Marshal(eng.databaseSnapshot())
	if err != nil {
		t.Fatalf("marshal databaseSnapshot: %v", err)
	}
	var rows []struct {
		Level    string `json:"level"`
		LSPID    string `json:"lsp-id"`
		Overload bool   `json:"overload"`
		Own      bool   `json:"own"`
	}
	if err := json.Unmarshal(blob, &rows); err != nil {
		t.Fatalf("unmarshal databaseSnapshot: %v", err)
	}
	for _, r := range rows {
		if r.Level == wantLevel && r.LSPID == wantID {
			if !r.Own {
				t.Errorf("databaseSnapshot row %s %s has own=false, want true", wantLevel, wantID)
			}
			return r.Overload
		}
	}
	t.Fatalf("databaseSnapshot missing own LSP %s at %s", wantID, wantLevel)
	return false
}

// TestISISDrainSetsOverloadLSP0 proves AC-12: a stop drain with a non-zero
// `drain-on-shutdown` sets the RFC 3787 overload bit on own LSP 0 across active
// levels, floods it immediately, reflects it in `show isis database`, and is
// reachable through the SDK OnDrain callback. A zero wait returns at once with
// no overload change, and context cancellation ends the wait promptly.
func TestISISDrainSetsOverloadLSP0(t *testing.T) {
	t.Run("stop sets overload and floods immediately", func(t *testing.T) {
		eng, backend := startedDrainEngine(t, drainTestConfigL1L2)
		node := eng.cfg.SystemID

		for _, level := range []lsdb.Level{lsdb.Level1, lsdb.Level2} {
			lsp := mustFrag0(t, eng, node, level)
			if lsp.TypeBlock&packet.LSPFlagOverload != 0 {
				t.Fatalf("%s LSP 0 already overloaded before drain", level)
			}
			packet.ReleaseTLVs(lsp.TLVs)
			if snapshotOwnOverload(t, eng, node, level) {
				t.Fatalf("show isis database reports %s LSP 0 overloaded before drain", level)
			}
		}

		seqBeforeL1 := ownSeq(eng, node, lsdb.Level1)
		seqBeforeL2 := ownSeq(eng, node, lsdb.Level2)

		err := eng.drain(t.Context(), rpc.DrainInput{
			Kind:     rpc.DrainKindStop,
			Deadline: time.Now().Add(30 * time.Millisecond),
		})
		if err != nil {
			t.Fatalf("drain returned error: %v", err)
		}

		for _, tc := range []struct {
			level  lsdb.Level
			before types.SequenceNumber
		}{
			{lsdb.Level1, seqBeforeL1},
			{lsdb.Level2, seqBeforeL2},
		} {
			if got := ownSeq(eng, node, tc.level); got <= tc.before {
				t.Errorf("%s sequence did not bump on drain: before=%d after=%d", tc.level, tc.before, got)
			}
			lsp := mustFrag0(t, eng, node, tc.level)
			if lsp.TypeBlock&packet.LSPFlagOverload == 0 {
				t.Errorf("%s LSP 0 overload bit clear after drain", tc.level)
			}
			if !lsp.VerifyChecksum() {
				t.Errorf("%s LSP 0 checksum invalid after drain", tc.level)
			}
			packet.ReleaseTLVs(lsp.TLVs)
			if !snapshotOwnOverload(t, eng, node, tc.level) {
				t.Errorf("show isis database reports %s LSP 0 overload=false during drain", tc.level)
			}
		}

		if sent := backend.sentOverloadedLSPs(); sent < 2 {
			t.Errorf("overloaded LSP 0 PDUs flooded immediately = %d, want >= 2 (L1 and L2)", sent)
		}
	})

	t.Run("zero wait replies at once without setting overload", func(t *testing.T) {
		eng, _ := startedDrainEngine(t, drainTestConfigZero)
		node := eng.cfg.SystemID
		seqL1 := ownSeq(eng, node, lsdb.Level1)
		seqL2 := ownSeq(eng, node, lsdb.Level2)

		err := eng.drain(t.Context(), rpc.DrainInput{
			Kind:     rpc.DrainKindStop,
			Deadline: time.Now().Add(time.Second),
		})
		if err != nil {
			t.Fatalf("drain(zero wait) returned error: %v", err)
		}
		if ownSeq(eng, node, lsdb.Level1) != seqL1 || ownSeq(eng, node, lsdb.Level2) != seqL2 {
			t.Errorf("zero-wait drain bumped sequences: L1 %d->%d, L2 %d->%d",
				seqL1, ownSeq(eng, node, lsdb.Level1), seqL2, ownSeq(eng, node, lsdb.Level2))
		}
		if snapshotOwnOverload(t, eng, node, lsdb.Level1) || snapshotOwnOverload(t, eng, node, lsdb.Level2) {
			t.Error("zero-wait drain set overload bit on LSP 0")
		}
	})

	t.Run("context cancel ends wait promptly while keeping overload", func(t *testing.T) {
		eng, _ := startedDrainEngine(t, drainTestConfigL1L2)
		node := eng.cfg.SystemID
		ctx, cancel := context.WithCancel(t.Context())
		go func() {
			time.Sleep(25 * time.Millisecond)
			cancel()
		}()
		start := time.Now()
		err := eng.drain(ctx, rpc.DrainInput{
			Kind:     rpc.DrainKindStop,
			Deadline: time.Now().Add(5 * time.Second),
		})
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("drain with canceled ctx = %v, want context.Canceled", err)
		}
		if elapsed := time.Since(start); elapsed > time.Second {
			t.Errorf("canceled drain waited %v, want prompt return", elapsed)
		}
		if !snapshotOwnOverload(t, eng, node, lsdb.Level1) {
			t.Error("L1 LSP 0 lost overload bit after canceled drain")
		}
	})

	t.Run("SDK OnDrain callback reaches engine drain", func(t *testing.T) {
		eng, call := startISISRuntimeRollbackPlugin(t, true, drainTestConfigL1L2)
		node := eng.cfg.SystemID
		if snapshotOwnOverload(t, eng, node, lsdb.Level1) {
			t.Fatal("L1 LSP 0 overloaded before SDK drain RPC")
		}
		call(rpc.MethodDrain, rpc.DrainInput{
			Kind:     rpc.DrainKindStop,
			Deadline: time.Now().Add(30 * time.Millisecond),
		})
		if !snapshotOwnOverload(t, eng, node, lsdb.Level1) || !snapshotOwnOverload(t, eng, node, lsdb.Level2) {
			t.Error("SDK MethodDrain did not set overload bit on own L1/L2 LSP 0")
		}
	})
}

// TestISISDrainSurvivesRegeneration proves AC-22: any LSP regeneration during
// the drain wait (periodic refresh, new adjacency reaching Up, or a newly
// redistributed prefix) keeps both the overload bit in LSP 0 and the Q-8
// raised prefix metrics.
func TestISISDrainSurvivesRegeneration(t *testing.T) {
	eng, _ := startedDrainEngine(t, drainTestConfigL1L2)
	node := eng.cfg.SystemID
	area := eng.cfg.NETs[0].AreaID()

	connV4 := netip.MustParsePrefix(drainTestPrefixV4)
	connV6 := netip.MustParsePrefix("2001:db8:1::/64")
	eng.setPrefixes(lsdb.Level1, []lsdb.PrefixInfo{{Prefix: connV4, Metric: types.NewPrefixMetric(10)}})
	eng.setPrefixesV6(lsdb.Level1, []lsdb.PrefixInfoV6{{Prefix: connV6, Metric: types.NewPrefixMetric(10)}})
	eng.originate()

	if err := eng.drain(t.Context(), rpc.DrainInput{
		Kind:     rpc.DrainKindStop,
		Deadline: time.Now().Add(20 * time.Millisecond),
	}); err != nil {
		t.Fatalf("drain: %v", err)
	}

	assertDrainedL1 := func(stage string, wantRedist netip.Prefix) {
		t.Helper()
		lsp := mustFrag0(t, eng, node, lsdb.Level1)
		defer packet.ReleaseTLVs(lsp.TLVs)
		if lsp.TypeBlock&packet.LSPFlagOverload == 0 {
			t.Errorf("%s: L1 LSP 0 lost overload bit", stage)
		}
		v4, v6, _ := collectDecodedPrefixes(t, eng, node, lsdb.Level1)
		if got, ok := v4[connV4]; !ok || got != drainWidePrefixMetric {
			t.Errorf("%s: connected IPv4 %s metric = (%v, %#x), want %#x", stage, connV4, ok, got, drainWidePrefixMetric)
		}
		if got, ok := v6[connV6]; !ok || got != drainWidePrefixMetric {
			t.Errorf("%s: connected IPv6 %s metric = (%v, %#x), want %#x", stage, connV6, ok, got, drainWidePrefixMetric)
		}
		if wantRedist.IsValid() {
			if got, ok := v4[wantRedist]; !ok || got != drainWidePrefixMetric {
				t.Errorf("%s: redistributed IPv4 %s metric = (%v, %#x), want %#x", stage, wantRedist, ok, got, drainWidePrefixMetric)
			}
		}
	}

	// 1. Periodic refresh during the drain wait.
	beforeRefresh := ownSeq(eng, node, lsdb.Level1)
	setLastOrigAtPast(eng, lsdb.Level1)
	eng.refreshOwnLSPs()
	if got := ownSeq(eng, node, lsdb.Level1); got <= beforeRefresh {
		t.Fatalf("refresh during drain did not bump L1 sequence: %d -> %d", beforeRefresh, got)
	}
	assertDrainedL1("after periodic refresh", netip.Prefix{})

	// 2. Adjacency reaching Up during the drain wait.
	beforeAdj := ownSeq(eng, node, lsdb.Level1)
	eng.circuitsMu.RLock()
	c := eng.circuitByName["eth0"]
	eng.circuitsMu.RUnlock()
	if c == nil {
		t.Fatal("eth0 circuit missing")
	}
	tr := c.Receive(adjacency.SNPA{}, p2pHelloPDU(t, types.SystemID{0, 0, 0, 0, 0, 2}, area))
	if !tr.SessionUp {
		t.Fatalf("adjacency did not reach Up during drain: %+v", tr)
	}
	if got := ownSeq(eng, node, lsdb.Level1); got <= beforeAdj {
		t.Fatalf("adjacency Up during drain did not bump L1 sequence: %d -> %d", beforeAdj, got)
	}
	assertDrainedL1("after adjacency Up", netip.Prefix{})

	// 3. New redistributed prefix injected during the drain wait.
	newRedist := netip.MustParsePrefix("203.0.113.0/24")
	beforeRedist := ownSeq(eng, node, lsdb.Level1)
	eng.SetRedistPrefix(lsdb.Level1, lsdb.PrefixInfo{
		Prefix: newRedist,
		Metric: types.NewPrefixMetric(25),
	})
	if err := eng.Originate(); err != nil {
		t.Fatalf("Originate after redist inject: %v", err)
	}
	if got := ownSeq(eng, node, lsdb.Level1); got <= beforeRedist {
		t.Fatalf("redist inject during drain did not bump L1 sequence: %d -> %d", beforeRedist, got)
	}
	assertDrainedL1("after redist inject", newRedist)
}

// TestISISDrainRestartKindDrains proves AC-25 (c): IS-IS has no graceful
// restart in Ze, so a drain with kind `restart` (both in-place and reboot
// causes) drains identically to `stop` — setting overload in LSP 0, raising
// prefix metrics, and waiting until the deadline.
func TestISISDrainRestartKindDrains(t *testing.T) {
	causes := []rpc.DrainRestartCause{rpc.DrainRestartInPlace, rpc.DrainRestartReboot}
	for _, cause := range causes {
		t.Run(string(cause), func(t *testing.T) {
			eng, _ := startedDrainEngine(t, drainTestConfigL1L2)
			node := eng.cfg.SystemID
			connV4 := netip.MustParsePrefix(drainTestPrefixV4)
			eng.setPrefixes(lsdb.Level1, []lsdb.PrefixInfo{{Prefix: connV4, Metric: types.NewPrefixMetric(10)}})
			eng.originate()

			const waitWindow = 30 * time.Millisecond
			start := time.Now()
			err := eng.drain(t.Context(), rpc.DrainInput{
				Kind:         rpc.DrainKindRestart,
				RestartCause: cause,
				Deadline:     start.Add(waitWindow),
			})
			if err != nil {
				t.Fatalf("drain(restart/%s): %v", cause, err)
			}
			if elapsed := time.Since(start); elapsed < waitWindow/2 {
				t.Errorf("drain(restart/%s) returned in %v without waiting for drain window", cause, elapsed)
			}
			for _, level := range []lsdb.Level{lsdb.Level1, lsdb.Level2} {
				if !snapshotOwnOverload(t, eng, node, level) {
					t.Errorf("drain(restart/%s): %s LSP 0 overload bit not set", cause, level)
				}
			}
			v4, _, _ := collectDecodedPrefixes(t, eng, node, lsdb.Level1)
			if got, ok := v4[connV4]; !ok || got != drainWidePrefixMetric {
				t.Errorf("drain(restart/%s): %s metric = (%v, %#x), want %#x", cause, connV4, ok, got, drainWidePrefixMetric)
			}
		})
	}

	t.Run("unspecified kind refused", func(t *testing.T) {
		eng, _ := startedDrainEngine(t, drainTestConfigL1L2)
		if err := eng.drain(t.Context(), rpc.DrainInput{Kind: rpc.DrainKindUnspecified}); err == nil {
			t.Error("drain accepted DrainKindUnspecified, want refusal")
		}
	})
}

// TestISISDrainPrefixMetrics proves AC-33 and AC-22 for Q-8 injected prefixes:
// wide IPv4 (TLV 135) and IPv6 (TLV 236) prefixes from connected, redistributed
// and leaked sources take 0x7f000000, narrow leaked entries (TLV 128 and TLV
// 130) take 63, none exceeds those bounds, stored engine prefix sets keep
// their configured metrics untouched, originationUnchanged reports the first
// drain regeneration as a change even when NodeInfo.Overload is already true,
// and a later regeneration during the wait keeps the raised values.
func TestISISDrainPrefixMetrics(t *testing.T) {
	eng, _ := startedDrainEngine(t, drainTestConfigL1L2)
	// Stop the debounced SPF computer so an asynchronous empty SPF run cannot
	// overwrite the leaked prefix fixtures planted directly via applyLeak.
	eng.spf.Stop()
	node := eng.cfg.SystemID

	connV4 := netip.MustParsePrefix(drainTestPrefixV4)
	redistV4 := netip.MustParsePrefix("203.0.113.0/24")
	leakedWideV4 := netip.MustParsePrefix("10.2.0.0/24")
	leakedNarrowInt := netip.MustParsePrefix("10.3.0.0/24")
	leakedNarrowExt := netip.MustParsePrefix("10.4.0.0/24")

	connV6 := netip.MustParsePrefix("2001:db8:1::/64")
	redistV6 := netip.MustParsePrefix("2001:db8:2::/64")
	leakedV6 := netip.MustParsePrefix("2001:db8:3::/64")

	eng.setPrefixes(lsdb.Level1, []lsdb.PrefixInfo{{Prefix: connV4, Metric: types.NewPrefixMetric(10)}})
	eng.SetRedistPrefix(lsdb.Level1, lsdb.PrefixInfo{Prefix: redistV4, Metric: types.NewPrefixMetric(20)})
	eng.setPrefixesV6(lsdb.Level1, []lsdb.PrefixInfoV6{{Prefix: connV6, Metric: types.NewPrefixMetric(10)}})
	eng.SetRedistPrefixV6(lsdb.Level1, lsdb.PrefixInfoV6{Prefix: redistV6, Metric: types.NewPrefixMetric(20), External: true})
	eng.applyLeak(spf.LeakResult{
		IntoL1: []spf.LeakedPrefix{
			{Prefix: leakedWideV4, Metric: 15, UpDown: true, Narrow: false},
			{Prefix: leakedNarrowInt, Metric: 12, UpDown: true, Narrow: true, External: false},
			{Prefix: leakedNarrowExt, Metric: 14, UpDown: true, Narrow: true, External: true},
		},
		IntoL1V6: []spf.LeakedPrefix{
			{Prefix: leakedV6, Metric: 15, UpDown: true},
		},
	})
	eng.originate()

	// Before drain, originationUnchanged reports no change for the undrained
	// input, and reports a change for the drained LevelState EVEN when NodeInfo
	// is identical (proving the raised metrics alone trigger re-origination).
	eng.mu.Lock()
	cfg := eng.cfg
	eng.mu.Unlock()
	eng.origMu.Lock()
	sameNode := eng.nodeInfo(cfg, false)
	if !eng.originationUnchanged(lsdb.Level1, sameNode, eng.levelState(lsdb.Level1, false), cfg) {
		eng.origMu.Unlock()
		t.Fatal("originationUnchanged(undrained) = false immediately after originate, want true")
	}
	if eng.originationUnchanged(lsdb.Level1, sameNode, eng.levelState(lsdb.Level1, true), cfg) {
		eng.origMu.Unlock()
		t.Fatal("originationUnchanged(drained metrics) = true, want false so drain re-originates and floods")
	}
	eng.origMu.Unlock()

	if err := eng.drain(t.Context(), rpc.DrainInput{
		Kind:     rpc.DrainKindStop,
		Deadline: time.Now().Add(20 * time.Millisecond),
	}); err != nil {
		t.Fatalf("drain: %v", err)
	}

	assertRaised := func(stage string) {
		t.Helper()
		v4, v6, narrow := collectDecodedPrefixes(t, eng, node, lsdb.Level1)

		for _, pfx := range []netip.Prefix{connV4, redistV4, leakedWideV4} {
			got, ok := v4[pfx]
			if !ok {
				t.Errorf("%s: wide IPv4 %s missing from TLV 135", stage, pfx)
				continue
			}
			if got != drainWidePrefixMetric {
				t.Errorf("%s: wide IPv4 %s metric = %#x, want %#x", stage, pfx, got, drainWidePrefixMetric)
			}
		}
		for pfx, got := range v4 {
			if got > drainWidePrefixMetric {
				t.Errorf("%s: wide IPv4 %s metric %#x exceeds drain ceiling %#x", stage, pfx, got, drainWidePrefixMetric)
			}
		}

		for _, pfx := range []netip.Prefix{connV6, redistV6, leakedV6} {
			got, ok := v6[pfx]
			if !ok {
				t.Errorf("%s: wide IPv6 %s missing from TLV 236", stage, pfx)
				continue
			}
			if got != drainWidePrefixMetric {
				t.Errorf("%s: wide IPv6 %s metric = %#x, want %#x", stage, pfx, got, drainWidePrefixMetric)
			}
		}
		for pfx, got := range v6 {
			if got > drainWidePrefixMetric {
				t.Errorf("%s: wide IPv6 %s metric %#x exceeds drain ceiling %#x", stage, pfx, got, drainWidePrefixMetric)
			}
		}

		for _, pfx := range []netip.Prefix{leakedNarrowInt, leakedNarrowExt} {
			got, ok := narrow[pfx]
			if !ok {
				t.Errorf("%s: narrow IPv4 %s missing from TLV 128/130", stage, pfx)
				continue
			}
			if uint32(got) != drainNarrowPrefixMetric {
				t.Errorf("%s: narrow IPv4 %s metric = %d, want %d", stage, pfx, got, drainNarrowPrefixMetric)
			}
		}
		for pfx, got := range narrow {
			if uint32(got) > drainNarrowPrefixMetric {
				t.Errorf("%s: narrow IPv4 %s metric %d exceeds %d", stage, pfx, got, drainNarrowPrefixMetric)
			}
		}
	}

	assertRaised("after drain entry")

	// Stored prefix sets MUST retain their configured metrics (never mutated in place).
	eng.mu.Lock()
	if got := eng.prefixes[lsdb.Level1][0].Metric.Value(); got != 10 {
		t.Errorf("stored e.prefixes mutated to %d, want 10", got)
	}
	if got := eng.redistPrefixes[lsdb.Level1][redistV4].Metric.Value(); got != 20 {
		t.Errorf("stored e.redistPrefixes mutated to %d, want 20", got)
	}
	for _, lp := range eng.leakedPrefixes[lsdb.Level1] {
		if lp.Metric.Value() >= drainNarrowPrefixMetric {
			t.Errorf("stored e.leakedPrefixes entry %s mutated to %d", lp.Prefix, lp.Metric.Value())
		}
	}
	if got := eng.prefixesV6[lsdb.Level1][0].Metric.Value(); got != 10 {
		t.Errorf("stored e.prefixesV6 mutated to %d, want 10", got)
	}
	if got := eng.redistPrefixesV6[lsdb.Level1][redistV6].Metric.Value(); got != 20 {
		t.Errorf("stored e.redistPrefixesV6 mutated to %d, want 20", got)
	}
	if got := eng.leakedPrefixesV6[lsdb.Level1][0].Metric.Value(); got != 15 {
		t.Errorf("stored e.leakedPrefixesV6 mutated to %d, want 15", got)
	}
	eng.mu.Unlock()

	// Later regeneration during the wait keeps the raised metrics (AC-22).
	before := ownSeq(eng, node, lsdb.Level1)
	setLastOrigAtPast(eng, lsdb.Level1)
	eng.refreshOwnLSPs()
	if got := ownSeq(eng, node, lsdb.Level1); got <= before {
		t.Fatalf("refresh during drain did not re-originate: %d -> %d", before, got)
	}
	assertRaised("after regeneration during wait")
}

// collectDecodedPrefixes scans every own LSP fragment at level and returns the
// decoded TLV 135 (wide IPv4), TLV 236 (wide IPv6), and TLV 128/130 (narrow
// IPv4) prefix metrics.
func collectDecodedPrefixes(t *testing.T, eng *engine, node types.SystemID, level lsdb.Level) (wideV4, wideV6 map[netip.Prefix]uint32, narrowV4 map[netip.Prefix]uint8) {
	t.Helper()
	wideV4 = make(map[netip.Prefix]uint32)
	wideV6 = make(map[netip.Prefix]uint32)
	narrowV4 = make(map[netip.Prefix]uint8)

	for _, id := range eng.lsdb.LSPIDs(level) {
		if id.SystemID() != node || id.PseudonodeID() != 0 {
			continue
		}
		entry := eng.lsdb.Lookup(level, id)
		if entry == nil || entry.IsPurged() {
			continue
		}
		lsp, err := entry.Decode()
		if err != nil {
			t.Fatalf("decode %s: %v", id, err)
		}
		for _, tlv := range lsp.TLVs {
			switch tlv.Type {
			case packet.TLVExtendedIPReach:
				ext, err := packet.DecodeExtendedIPReachTLV(tlv.Value)
				if err != nil {
					t.Fatalf("decode TLV 135: %v", err)
				}
				for _, e := range ext.Entries {
					wideV4[e.Prefix] = e.Metric.Value()
				}
			case packet.TLVIPv6Reachability:
				ext, err := packet.DecodeIPv6ReachabilityTLV(tlv.Value)
				if err != nil {
					t.Fatalf("decode TLV 236: %v", err)
				}
				for _, e := range ext.Entries {
					wideV6[e.Prefix] = e.Metric.Value()
				}
			case packet.TLVIPInternalReachability, packet.TLVIPExternalReachability:
				ext, err := packet.DecodeNarrowIPReachTLV(tlv.Value, tlv.Type == packet.TLVIPExternalReachability)
				if err != nil {
					t.Fatalf("decode narrow TLV %d: %v", tlv.Type, err)
				}
				for _, e := range ext.Entries {
					narrowV4[e.Prefix] = e.DefaultMetricValue
				}
			}
		}
		packet.ReleaseTLVs(lsp.TLVs)
	}
	return wideV4, wideV6, narrowV4
}
