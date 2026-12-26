// VPP FIB register: init() side-effects. The package init() (register.go) must
// register the "fib-vpp" plugin into the shared plugin registry with its config
// root and dependencies, so the composition root discovers it.
package fibvpp

import (
	"net/netip"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"go.fd.io/govpp/binapi/ip_types"
	"go.fd.io/govpp/binapi/mpls"
	"go.fd.io/govpp/binapi/sr"

	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/routeaction"
	"github.com/ze-software/ze/internal/core/mplsfib"
	"github.com/ze-software/ze/internal/core/replay"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

func TestFibVPPRegistered(t *testing.T) {
	// VALIDATES: init() (register.go) wires "fib-vpp" into the plugin registry.
	// PREVENTS: a silently-unregistered backend that the composition root cannot find.
	reg := registry.Lookup("fib-vpp")
	if reg == nil {
		t.Fatal("fib-vpp not registered; init() did not run registry.Register")
	}
	if reg.Name != "fib-vpp" {
		t.Errorf("Name = %q, want fib-vpp", reg.Name)
	}
	if !slices.Contains(reg.ConfigRoots, "fib/vpp") {
		t.Errorf("ConfigRoots = %v, want to contain %q", reg.ConfigRoots, "fib/vpp")
	}
	for _, dep := range []string{"rib", "vpp"} {
		if !slices.Contains(reg.Dependencies, dep) {
			t.Errorf("Dependencies = %v, want to contain %q", reg.Dependencies, dep)
		}
	}
}

// TestSRv6SubscriptionResolvesCurrentWriter delivers a callback copied before
// replacement and requires it to use the newly published backend.
// MUTATION: capture *current at subscription time instead of resolving it under
// mu; the callback reaches the retired writer and leaves live steering behind.
func TestSRv6SubscriptionResolvesCurrentWriter(t *testing.T) {
	channel := &srModelChannel{policies: make(map[ip_types.IP6Address]sr.SrPolicyAdd)}
	store := newSRv6TestStore(t)
	old := newFibVPP(&mockBackend{})
	old.srv6Backend = newGovppSRv6Backend(channel, 0, store, defaultTestSRv6Locators())
	prefix := netip.MustParsePrefix("192.0.2.0/24")
	old.processEvent(&incomingBatch{Changes: []incomingChange{{
		Action: routeaction.Add, TableID: testMainTable, Prefix: prefix, SRv6SID: netip.MustParseAddr("2001:db8:1::a"),
	}}})
	if len(channel.steers) != 1 {
		t.Fatal("fixture did not install the service route")
	}

	var mu sync.Mutex
	current := old
	bus := &fibSubscriptionBus{}
	mu.Lock()
	unsub := subscribeFibVPP(bus, &mu, &current)
	defer unsub()
	// The bus may have copied this callback before restart. It MUST resolve
	// the replacement after the lifecycle lock, not retain the old writer.
	deliver := bus.handler
	old.retired = true
	current = newFibVPP(&mockBackend{})
	current.srv6Backend = newGovppSRv6Backend(channel, 0, store, defaultTestSRv6Locators())
	if err := current.restoreSRv6(); err != nil {
		mu.Unlock()
		t.Fatal(err)
	}
	started := make(chan struct{})
	done := make(chan struct{})
	// Cleanup MUST join delivery before the store's earlier cleanup closes it.
	t.Cleanup(func() { <-done })
	go func() {
		close(started)
		deliver(&incomingBatch{Changes: []incomingChange{{
			Action: routeaction.Withdraw, TableID: testMainTable, Prefix: prefix,
		}}})
		// Delivery MUST signal completion after its final store access.
		close(done)
	}()
	<-started
	mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("withdrawal did not finish after ownership restore")
	}
	if len(channel.steers) != 0 {
		t.Fatal("withdrawal during replacement left stale steering")
	}
	if len(channel.policies) != 0 {
		t.Fatal("last withdrawal during replacement left an owned policy")
	}
}

// TestSRv6SubscriptionWaitsForPublication holds replacement unpublished while
// delivering an actual withdrawal, then restores ownership before publishing.
// MUTATION: remove the callback's lifecycle lock; delivery finishes against the
// retired writer before publication and leaves the restored steering behind.
func TestSRv6SubscriptionWaitsForPublication(t *testing.T) {
	channel := &srModelChannel{policies: make(map[ip_types.IP6Address]sr.SrPolicyAdd)}
	store := newSRv6TestStore(t)
	old := newFibVPP(&mockBackend{})
	old.srv6Backend = newGovppSRv6Backend(channel, 0, store, defaultTestSRv6Locators())
	prefix := netip.MustParsePrefix("192.0.2.0/24")
	old.processEvent(&incomingBatch{Changes: []incomingChange{{
		Action: routeaction.Add, TableID: testMainTable, Prefix: prefix, SRv6SID: netip.MustParseAddr("2001:db8:1::a"),
	}}})
	if len(channel.steers) != 1 {
		t.Fatal("fixture did not install the service route")
	}
	var mu sync.Mutex
	current := old
	bus := &fibSubscriptionBus{}
	mu.Lock()
	unsub := subscribeFibVPP(bus, &mu, &current)
	defer unsub()
	old.retired = true
	deliver := bus.handler
	started := make(chan struct{})
	done := make(chan struct{})
	// Cleanup MUST join delivery before the store's earlier cleanup closes it.
	t.Cleanup(func() { <-done })
	go func() {
		close(started)
		deliver(&incomingBatch{Changes: []incomingChange{{
			Action: routeaction.Withdraw, TableID: testMainTable, Prefix: prefix,
		}}})
		// Delivery MUST signal completion after its final store access.
		close(done)
	}()
	<-started
	// This is a negative concurrency assertion, not a readiness sleep: a
	// callback MUST NOT finish while the replacement is unpublished.
	select {
	case <-done:
		mu.Unlock()
		t.Fatal("withdrawal bypassed the lifecycle lock before publication")
	case <-time.After(100 * time.Millisecond):
	}
	next := newFibVPP(&mockBackend{})
	next.srv6Backend = newGovppSRv6Backend(channel, 0, store, defaultTestSRv6Locators())
	if err := next.restoreSRv6(); err != nil {
		mu.Unlock()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("withdrawal did not finish after failed restore")
		}
		t.Fatal(err)
	}
	current = next
	mu.Unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("withdrawal did not finish after publication")
	}
	if len(channel.steers) != 0 {
		t.Fatal("withdrawal during restore left stale steering")
	}
	if len(channel.policies) != 0 {
		t.Fatal("withdrawal during restore left the last-reference policy")
	}
}

// fibSubscriptionBus retains the actual typed subscription callback so the test
// can deliver a previously copied handler across the lifecycle lock.
type fibSubscriptionBus struct {
	handler func(any)
}

func (b *fibSubscriptionBus) Subscribe(_, _ string, handler func(any)) func() {
	b.handler = handler
	return func() { b.handler = nil }
}

func (*fibSubscriptionBus) Emit(_, _ string, _ any) (int, error) {
	return 0, nil
}

// TestFIBVPPReplaysLabelsOnWriterStopped proves that (mpls-fib, writer-stopped)
// causes fib-vpp to emit one targeted (mpls-fib, replay-request) carrying the
// open writer's token without holding fibMu across the emit and without
// re-running markStaleLabelsLocked, and emits nothing when no writer is open
// or the writer is retired.
//
// VALIDATES: spec-fib-dummy AC-24, R-15 -- post-stop targeted label replay
// recovers reload-window live adds without deadlocking on fibMu or re-dumping
// MPLS table 0.
func TestFIBVPPReplaysLabelsOnWriterStopped(t *testing.T) {
	w := newLabelWriter(t, 0)
	t.Cleanup(subscribeFibVPPWriterStopped(w.bus, &w.mu, &w.fib))

	var seenTokens []uint64
	var replayErr error
	t.Cleanup(mplsfib.ReplayRequest.Subscribe(w.bus, func(req *replay.Request) {
		if req == nil {
			return
		}
		seenTokens = append(seenTokens, req.ReplayID)
		// Synchronously invoking ApplyReplay reaches subscribeFibVPPLabels,
		// which locks w.mu; returning without deadlock proves fibMu was
		// released before ReplayRequest.Emit.
		replayErr = mplsfib.ApplyReplay(w.bus, req.ReplayID, []mplsfib.Entry{
			swapEntry(205, []uint32{206}),
		})
	}))

	dumpsBefore := 0
	for _, m := range w.ch.requests {
		if _, ok := m.(*mpls.MplsRouteDump); ok {
			dumpsBefore++
		}
	}

	if _, err := mplsfib.WriterStopped.Emit(w.bus); err != nil {
		t.Fatalf("WriterStopped.Emit: %v", err)
	}
	if len(seenTokens) != 1 {
		t.Fatalf("replay requests emitted = %d, want 1", len(seenTokens))
	}
	if seenTokens[0] != w.fib.labelReplayToken {
		t.Fatalf("replay token = %d, want %d", seenTokens[0], w.fib.labelReplayToken)
	}
	if replayErr != nil {
		t.Fatalf("synchronous ApplyReplay on WriterStopped failed: %v", replayErr)
	}

	dumpsAfter := 0
	for _, m := range w.ch.requests {
		if _, ok := m.(*mpls.MplsRouteDump); ok {
			dumpsAfter++
		}
	}
	if dumpsAfter != dumpsBefore {
		t.Fatalf("WriterStopped triggered %d MplsRouteDump calls (markStaleLabelsLocked must not re-run)", dumpsAfter-dumpsBefore)
	}

	// Retired writer emits nothing.
	w.mu.Lock()
	w.fib.mu.Lock()
	w.fib.retired = true
	w.fib.mu.Unlock()
	w.mu.Unlock()
	if _, err := mplsfib.WriterStopped.Emit(w.bus); err != nil {
		t.Fatalf("WriterStopped.Emit after retire: %v", err)
	}
	if len(seenTokens) != 1 {
		t.Fatalf("retired writer emitted replay request (total %d, want 1)", len(seenTokens))
	}

	// Nil writer emits nothing.
	w.mu.Lock()
	w.fib = nil
	w.mu.Unlock()
	if _, err := mplsfib.WriterStopped.Emit(w.bus); err != nil {
		t.Fatalf("WriterStopped.Emit with nil writer: %v", err)
	}
	if len(seenTokens) != 1 {
		t.Fatalf("nil writer emitted replay request (total %d, want 1)", len(seenTokens))
	}
}

// TestFibVPPConfigHoldsNoEnabledSwitch proves that the plugin refuses an
// `enabled` value rather than accepting and ignoring it.
//
// VALIDATES: the vpp container is the switch, and `enabled false` never reads
// as "stopped" while routes are programmed into VPP.
// METHOD: the wrapped section the engine delivers, with and without the key.
func TestFibVPPConfigHoldsNoEnabledSwitch(t *testing.T) {
	if _, err := parseFibVPPConfigSection(`{"fib":{"vpp":{"enabled":"false"}}}`); err == nil {
		t.Fatal("fib-vpp accepted `enabled`, which it does not act on")
	}
	cfg, err := parseFibVPPConfigSection(`{"fib":{"vpp":{"table-id":"7"}}}`)
	if err != nil {
		t.Fatalf("a section with table-id alone was refused: %v", err)
	}
	if cfg.tableID != 7 {
		t.Fatalf("tableID = %d, want 7", cfg.tableID)
	}
}

// TestFibVPPSRv6LocatorConfigAndConfigReads verifies that fib-vpp declares
// segment-routing/srv6 in ConfigReads (not ConfigRoots) and parses the optional
// fib vpp srv6 locator selector while refusing unknown keys under srv6.
//
// VALIDATES: spec-vpp-srv6-service-policy Phase 1 -- ConfigReads wiring and
// fib/vpp/srv6/locator verification parity.
// PREVENTS: fib-vpp rejecting valid fib vpp srv6 locator sections or missing
// segment-routing/srv6 ConfigReads delivery.
func TestFibVPPSRv6LocatorConfigAndConfigReads(t *testing.T) {
	reg := registry.Lookup("fib-vpp")
	if reg == nil {
		t.Fatal("fib-vpp is not registered")
	}
	if !slices.Contains(reg.ConfigReads, "segment-routing/srv6") {
		t.Errorf("fib-vpp ConfigReads = %v, want segment-routing/srv6", reg.ConfigReads)
	}
	if slices.Contains(reg.ConfigRoots, "segment-routing/srv6") || slices.Contains(reg.ConfigRoots, "segment-routing") {
		t.Errorf("fib-vpp ConfigRoots = %v must not own segment-routing", reg.ConfigRoots)
	}

	cfg, err := parseFibVPPConfigSection(`{"fib":{"vpp":{"srv6":{"locator":"local"}}}}`)
	if err != nil {
		t.Fatalf("parseFibVPPConfigSection(srv6 locator) failed: %v", err)
	}
	if cfg.srv6Locator != "local" {
		t.Fatalf("srv6Locator = %q, want local", cfg.srv6Locator)
	}
	if _, err := parseFibVPPConfigSection(`{"fib":{"vpp":{"srv6":{"unknown":"x"}}}}`); err == nil {
		t.Fatal("unknown key under fib vpp srv6 was accepted, want error")
	}
}

// TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange drives the verifier
// that `ze config validate` calls and the parser the plugin starts with across
// valid batch-size and batch-interval-ms boundaries, defaults, and invalid
// inputs.
//
// VALIDATES: AC-3 -- valid batch-size (1..65535) and batch-interval-ms
// (1..60000) values are accepted identically by validate and start, omitted or
// removed blocks resolve to defaults (256, 10), and out-of-range or non-numeric
// values are refused with identical opererr messages naming the leaf and fix.
// PREVENTS: divergence between ze config validate and fib-vpp startup parsing,
// or silent zero defaults when leaves are omitted.
func TestFibVPPValidationAcceptsBatchingAndRefusesOutOfRange(t *testing.T) {
	reg := registry.Lookup("fib-vpp")
	if reg == nil || reg.InProcessConfigVerifier == nil {
		t.Fatal("fib-vpp registers no in-process config verifier")
	}
	section := func(data string) []sdk.ConfigSection {
		return []sdk.ConfigSection{{Root: configRoot, Data: data}}
	}

	for _, tc := range []struct {
		name         string
		data         string
		wantSize     uint16
		wantInterval uint16
	}{
		{"empty container defaults", `{"fib":{"vpp":{}}}`, 256, 10},
		{"removed block defaults", `{}`, 256, 10},
		{"table-id alone defaults", `{"fib":{"vpp":{"table-id":"7"}}}`, 256, 10},
		{"min bounds", `{"fib":{"vpp":{"batch-size":"1","batch-interval-ms":"1"}}}`, 1, 1},
		{"mid values", `{"fib":{"vpp":{"batch-size":"256","batch-interval-ms":"10"}}}`, 256, 10},
		{"max bounds", `{"fib":{"vpp":{"batch-size":"65535","batch-interval-ms":"60000"}}}`, 65535, 60000},
		{"unquoted JSON numbers", `{"fib":{"vpp":{"batch-size":64,"batch-interval-ms":25}}}`, 64, 25},
	} {
		t.Run(tc.name, func(t *testing.T) {
			sections := section(tc.data)
			if err := reg.InProcessConfigVerifier(sections); err != nil {
				t.Fatalf("validation refused %s: %v", tc.data, err)
			}
			cfg, present, err := parseFibVPPSections(sections)
			if err != nil {
				t.Fatalf("parseFibVPPSections refused %s: %v", tc.data, err)
			}
			if !present {
				t.Fatalf("present = false for %s", tc.data)
			}
			if cfg.batchSize != tc.wantSize || cfg.batchIntervalMs != tc.wantInterval {
				t.Fatalf("parsed (%d, %d), want (%d, %d)",
					cfg.batchSize, cfg.batchIntervalMs, tc.wantSize, tc.wantInterval)
			}
		})
	}

	for _, tc := range []struct {
		leaf, val, wantRange, wantFix string
	}{
		{"batch-size", `"0"`, "1..65535", "set fib vpp batch-size 256"},
		{"batch-size", `"65536"`, "1..65535", "set fib vpp batch-size 256"},
		{"batch-size", `"abc"`, "1..65535", "set fib vpp batch-size 256"},
		{"batch-interval-ms", `"0"`, "1..60000", "set fib vpp batch-interval-ms 10"},
		{"batch-interval-ms", `"60001"`, "1..60000", "set fib vpp batch-interval-ms 10"},
		{"batch-interval-ms", `"-5"`, "1..60000", "set fib vpp batch-interval-ms 10"},
	} {
		sections := section(`{"fib":{"vpp":{"` + tc.leaf + `":` + tc.val + `}}}`)
		err := reg.InProcessConfigVerifier(sections)
		if err == nil {
			t.Errorf("validation accepted %s=%s", tc.leaf, tc.val)
			continue
		}
		for _, want := range []string{tc.leaf, tc.wantRange, tc.wantFix} {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("refusal of %s=%s = %q, want it to contain %q", tc.leaf, tc.val, err, want)
			}
		}
		if _, _, startErr := parseFibVPPSections(sections); startErr == nil || startErr.Error() != err.Error() {
			t.Errorf("start refuses %s=%s with %v, validation with %v", tc.leaf, tc.val, startErr, err)
		}
	}
}
