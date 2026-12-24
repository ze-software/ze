package detect

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/trafficstat"
	"github.com/ze-software/ze/internal/core/ddosevent"
	"github.com/ze-software/ze/internal/core/stats"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

type dtestBus struct {
	mu   sync.Mutex
	subs map[string][]func(any)
}

func newDTestBus() *dtestBus {
	return &dtestBus{subs: make(map[string][]func(any))}
}

func (b *dtestBus) Emit(namespace, eventType string, payload any) (int, error) {
	key := namespace + "/" + eventType
	b.mu.Lock()
	handlers := make([]func(any), len(b.subs[key]))
	copy(handlers, b.subs[key])
	b.mu.Unlock()
	for _, h := range handlers {
		h(payload)
	}
	return 0, nil
}

func (b *dtestBus) Subscribe(namespace, eventType string, handler func(any)) func() {
	key := namespace + "/" + eventType
	b.mu.Lock()
	b.subs[key] = append(b.subs[key], handler)
	b.mu.Unlock()
	return func() {}
}

var _ ze.EventBus = (*dtestBus)(nil)

// rateTick delivers one trafficstat feed sample: pps received packets a second
// on interface xe0, and no bytes.
func rateTick(d *detector, pps float64) {
	d.onRates([]trafficstat.InterfaceEntry{{Name: "xe0", RxPps: pps}})
}

// VALIDATES: a sustained flood above the adaptive threshold drives the state
// machine to active and emits AttackDetected for the hottest interface.
// PREVENTS: regression where the detector stops firing on real volumetric floods.
func TestDetectorEmitsOnFlood(t *testing.T) {
	bus := newDTestBus()
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.ConfirmDuration = 1
	cfg.AbsoluteFloor = 100
	cfg.BaselineWindow = 10
	cfg.StartupGrace = 0

	d := newDetector(cfg, bus, nil)

	var detected *ddosevent.AttackDetected
	ddosevent.Detected.Subscribe(bus, func(e *ddosevent.AttackDetected) {
		detected = e
	})

	// Feed normal traffic to build baseline (50 pps)
	for range 20 {
		rateTick(d, 50)
	}

	// Spike above threshold (100000 pps per tick)
	for range 5 {
		rateTick(d, 100000)
	}

	d.wg.Wait()

	if detected == nil {
		t.Fatal("AttackDetected not emitted after flood")
	}
	if detected.Interface != "xe0" {
		t.Errorf("Interface: got %q, want xe0", detected.Interface)
	}
	if !detected.Observable {
		t.Error("Observable should be true")
	}
}

// VALIDATES: detector triggers correctly when consuming pre-computed rates from
// the trafficstat service instead of raw iface counters (AC-8).
// PREVENTS: regression after the Depth-1 refactor that swaps the data source.
func TestDetectorConsumesTrafficstat(t *testing.T) {
	bus := newDTestBus()
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.ConfirmDuration = 1
	cfg.AbsoluteFloor = 100
	cfg.BaselineWindow = 10
	cfg.StartupGrace = 0

	d := newDetector(cfg, bus, nil)

	var detected *ddosevent.AttackDetected
	ddosevent.Detected.Subscribe(bus, func(e *ddosevent.AttackDetected) {
		detected = e
	})

	// Feed normal traffic via onRates (pre-computed, as trafficstat delivers)
	for range 20 {
		d.onRates([]trafficstat.InterfaceEntry{
			{Name: "xe0", RxPps: 50, RxBps: 5000},
		})
	}

	// Spike above threshold
	for range 5 {
		d.onRates([]trafficstat.InterfaceEntry{
			{Name: "xe0", RxPps: 100000, RxBps: 10000000},
		})
	}

	d.wg.Wait()

	if detected == nil {
		t.Fatal("AttackDetected not emitted via onRates path")
	}
	if detected.Interface != "xe0" {
		t.Errorf("Interface: got %q, want xe0", detected.Interface)
	}
}

// bpsWarmAndAttack drives a detector through baseline warm-up then an attack burst,
// all at a fixed low RxPps so the PPS path (with a huge AbsoluteFloor) never fires,
// isolating the bandwidth trigger. Returns the captured AttackDetected (or nil).
func bpsWarmAndAttack(cfg *Config, warmBps, attackBps float64) *ddosevent.AttackDetected {
	bus := newDTestBus()
	d := newDetector(cfg, bus, nil)
	var detected *ddosevent.AttackDetected
	ddosevent.Detected.Subscribe(bus, func(e *ddosevent.AttackDetected) { detected = e })
	for range cfg.BaselineWindow + 5 {
		d.onRates([]trafficstat.InterfaceEntry{{Name: "xe0", RxPps: 50, RxBps: warmBps}})
	}
	for range 3 {
		d.onRates([]trafficstat.InterfaceEntry{{Name: "xe0", RxPps: 50, RxBps: attackBps}})
	}
	d.wg.Wait()
	return detected
}

func bpsTestConfig() *Config {
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.ConfirmDuration = 1
	cfg.BaselineWindow = 10
	cfg.StartupGrace = 0
	cfg.AbsoluteFloor = 1e9 // huge PPS floor: the PPS path can never fire at RxPps=50
	cfg.BpsTriggerEnable = true
	cfg.BpsThresholdMultiplier = 3.0
	cfg.BpsFloor = 8000 // 1000 bytes/s floor: low, so the p99 multiplier governs
	return cfg
}

// VALIDATES: AC-1 -- a low-PPS / high-bandwidth flow (amplification) trips the BPS
// trigger even though PPS stays far below its threshold.
// PREVENTS: amplification floods (NTP/memcached/CLDAP) going undetected.
func TestApplyTick_BpsTriggerFiresBelowPpsThreshold(t *testing.T) {
	// warm bps ~10000 B/s -> bps threshold ~30000 B/s; attack 500000 B/s (=4 Mbps) trips it.
	detected := bpsWarmAndAttack(bpsTestConfig(), 10000, 500000)
	if detected == nil {
		t.Fatal("BPS trigger did not fire on high-bandwidth low-PPS flow")
	}
	if detected.Interface != "xe0" {
		t.Errorf("Interface: got %q, want xe0", detected.Interface)
	}
}

// VALIDATES: AC-3b -- with bps-trigger-enable=false the bandwidth path never fires.
func TestApplyTick_BpsTriggerDisabled(t *testing.T) {
	cfg := bpsTestConfig()
	cfg.BpsTriggerEnable = false
	if detected := bpsWarmAndAttack(cfg, 10000, 500000); detected != nil {
		t.Fatal("BPS trigger fired while bps-trigger-enable=false")
	}
}

// VALIDATES: AC-3 -- traffic below the bps-floor never trips the BPS trigger,
// regardless of the baseline (a busy-but-legitimate low-bandwidth node).
func TestApplyTick_BpsBelowFloorInert(t *testing.T) {
	cfg := bpsTestConfig()
	cfg.BpsFloor = 50_000_000 // 50 Mbps => 6.25 MB/s floor
	// attack 500000 B/s = 4 Mbps, below the 50 Mbps floor -> inert
	if detected := bpsWarmAndAttack(cfg, 10000, 500000); detected != nil {
		t.Fatal("BPS trigger fired for traffic below the bps-floor")
	}
}

// VALIDATES: AC-1 (multi-interface) -- an amplification flood on a NON-top-PPS
// interface trips the BPS trigger and is attributed to the amplified interface.
// PREVENTS: on a multi-interface router, binding maxBps to the max-PPS interface
// blinded the bandwidth trigger, so a high-Gbps/low-PPS amplification on the
// uplink went undetected whenever a LAN port carried more packets/s.
func TestApplyTick_BpsTriggerFiresOnNonTopPpsInterface(t *testing.T) {
	cfg := bpsTestConfig()
	bus := newDTestBus()
	d := newDetector(cfg, bus, nil)
	var detected *ddosevent.AttackDetected
	ddosevent.Detected.Subscribe(bus, func(e *ddosevent.AttackDetected) { detected = e })

	// Warm-up: "lan" is always the top-PPS interface (5000 pps) but low bandwidth;
	// "uplink" is quiet. Both ~10000 B/s so the BPS threshold settles ~30000 B/s.
	// The huge AbsoluteFloor keeps the PPS path from ever firing (isolates BPS).
	for range cfg.BaselineWindow + 5 {
		d.onRates([]trafficstat.InterfaceEntry{
			{Name: "lan", RxPps: 5000, RxBps: 10000},
			{Name: "uplink", RxPps: 50, RxBps: 10000},
		})
	}
	// Attack: "lan" unchanged (still top PPS); "uplink" gets a low-PPS, high-
	// bandwidth amplification flood (=4 Mbps) only the BPS path can see.
	for range 3 {
		d.onRates([]trafficstat.InterfaceEntry{
			{Name: "lan", RxPps: 5000, RxBps: 10000},
			{Name: "uplink", RxPps: 50, RxBps: 500000},
		})
	}
	d.wg.Wait()

	if detected == nil {
		t.Fatal("BPS trigger did not fire for amplification on a non-top-PPS interface")
	}
	if detected.Interface != "uplink" {
		t.Errorf("attack attributed to %q, want uplink (the amplified interface)", detected.Interface)
	}
}

// VALIDATES: AC-5 -- a restart with a valid persisted baseline restores it (both
// series Ready, PPS p99 preserved) so the window re-warm is skipped.
func TestDetectorRestoresBaselineFromDisk(t *testing.T) {
	store := useBaselineStore(t)
	pps := baselineState{Samples: makeSamples(300, 1000), Count: 300, P99Cache: 1000}
	bps := baselineState{Samples: makeSamples(300, 20000), Count: 300, P99Cache: 20000}
	if err := saveBaselines(context.Background(), store, pps, bps); err != nil {
		t.Fatal(err)
	}
	cfg := DefaultConfig()
	cfg.Enabled = true
	d := newDetectorWithState(cfg, newDTestBus(), nil, store)
	d.restore()
	if !d.baseline.Ready() || !d.baselineBps.Ready() {
		t.Error("both baselines should be Ready after restore (no warm-up)")
	}
	if d.baseline.P99() != 1000 {
		t.Errorf("restored PPS p99 = %v, want 1000", d.baseline.P99())
	}
}

// VALIDATES: Stop persists a loadable baseline (save-on-shutdown/reconfigure), so the
// next construct + restore resumes without a re-warm.
func TestDetectorSavesBaselineOnStop(t *testing.T) {
	store := useBaselineStore(t)
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.BaselineWindow = 10
	cfg.StartupGrace = 0
	d := newDetectorWithState(cfg, newDTestBus(), nil, store)
	for range 15 {
		d.onRates([]trafficstat.InterfaceEntry{{Name: "xe0", RxPps: 100, RxBps: 20000}})
	}
	d.Stop()
	if _, ok := loadBaselines(context.Background(), store); !ok {
		t.Error("Stop should have persisted a loadable baseline")
	}
}

// VALIDATES: when the detector is disabled no AttackDetected is emitted regardless
// of traffic level.
// PREVENTS: the opt-in detector acting (and mitigating) without being configured on.
func TestDetectorNoEventWhenDisabled(t *testing.T) {
	bus := newDTestBus()
	cfg := DefaultConfig()
	cfg.Enabled = false

	d := newDetector(cfg, bus, nil)

	var detected bool
	ddosevent.Detected.Subscribe(bus, func(_ *ddosevent.AttackDetected) {
		detected = true
	})

	for range 50 {
		rateTick(d, 100000)
	}

	if detected {
		t.Error("should not emit AttackDetected when disabled")
	}
}

// adaptTestConfig warms under the default 5000 pps absolute floor, so ordinary
// traffic is quiet and any lasting level above the floor drives the detector
// active. The BPS path is off, which isolates the packet-rate baseline.
func adaptTestConfig() *Config {
	cfg := DefaultConfig()
	cfg.Enabled = true
	cfg.ConfirmDuration = 1
	cfg.ClearConsecutive = 2
	cfg.StartupGrace = 0
	cfg.BpsTriggerEnable = false
	return cfg
}

// warmAtNormalLoad runs one full window of ordinary traffic, so the packet-rate
// baseline is full and its p99 settles at normalPps. It waits for the periodic
// save the last tick spawns, so the caller can read the baseline off the lock.
func warmAtNormalLoad(d *detector, cfg *Config, normalPps float64) {
	for range cfg.BaselineWindow {
		d.onRates([]trafficstat.InterfaceEntry{{Name: "xe0", RxPps: normalPps}})
	}
	d.wg.Wait()
}

// VALIDATES: a permanent step change in offered load raises the baseline, so the
// detector leaves the attack state instead of latching in it.
// PREVENTS: (*baseline).Add refusing every above-threshold sample with no way
// back. A new customer, a migrated service, or any lasting traffic shift held p99
// down, kept the threshold under the new level, and left the detector active for
// good against traffic that is not an attack.
func TestDetectorAdaptsToASustainedLoadIncrease(t *testing.T) {
	cfg := adaptTestConfig()
	d := newDetector(cfg, newDTestBus(), nil)
	warmAtNormalLoad(d, cfg, 1000)

	before := d.baseline.Threshold()
	step := []trafficstat.InterfaceEntry{{Name: "xe0", RxPps: 20000}}
	d.onRates(step)
	if d.sm.State() != stats.HysteresisActive {
		t.Fatalf("state on the step change: got %v, want active (threshold %v)", d.sm.State(), before)
	}

	// The window p99 needs 4 admitted samples to follow the new level, and recalc
	// runs on every 10th admitted sample, so 13 admissions is the worst case. The
	// state machine then needs its clear-consecutive ticks to leave the attack.
	bound := 13*slowAdaptSamples + cfg.ClearConsecutive + 1
	adaptedAt := 0
	for tick := 2; tick <= bound; tick++ {
		d.onRates(step)
		if d.sm.State() == stats.HysteresisIdle {
			adaptedAt = tick
			break
		}
	}
	d.wg.Wait()

	if adaptedAt == 0 {
		t.Fatalf("detector never left the attack state over %d ticks at a sustained 20000 pps: threshold %v, was %v",
			bound, d.baseline.Threshold(), before)
	}
	if d.baseline.Threshold() <= 20000 {
		t.Errorf("threshold after the adapt: got %v, want above the sustained 20000 pps", d.baseline.Threshold())
	}
	t.Logf("baseline followed a sustained 20000 pps after %d ticks: threshold %v -> %v", adaptedAt, before, d.baseline.Threshold())
}

// VALIDATES: a sustained ATTACK leaves the threshold where it was, so a flood
// cannot use the slow-adapt path to raise the bar that detects it.
// PREVENTS: repairing the latch by simply admitting above-threshold samples. That
// passes the adapt test above and lets an attack train its own baseline within
// one recalc cadence.
func TestDetectorHoldsTheThresholdThroughASustainedAttack(t *testing.T) {
	cfg := adaptTestConfig()
	d := newDetector(cfg, newDTestBus(), nil)
	warmAtNormalLoad(d, cfg, 1000)

	before := d.baseline.Threshold()
	// Two hours of unbroken flood at the default 1-second check-interval. That is
	// two slow-adapt admissions, and the window p99 needs four to move.
	attack := []trafficstat.InterfaceEntry{{Name: "xe0", RxPps: 500000}}
	for range 2 * slowAdaptSamples {
		d.onRates(attack)
	}
	d.wg.Wait()

	if got := d.baseline.Threshold(); got != before {
		t.Errorf("threshold after a sustained attack: got %v, want %v unchanged", got, before)
	}
	if d.sm.State() != stats.HysteresisActive {
		t.Errorf("state during a sustained attack: got %v, want active", d.sm.State())
	}
}

// VALIDATES: an armed bandwidth trigger fires inside the startup-grace window, so
// an amplification flood is detected on a restart that restored a warm BPS
// baseline.
// PREVENTS: applyTick computing bpsAbove AFTER the grace return. Grace discarded
// every tick whose packet rate was below AbsoluteFloor*5, which is exactly the
// low-PPS shape amplification has, so a restored and Ready BPS baseline was
// ignored for the whole grace window.
func TestApplyTick_BpsTriggerFiresDuringStartupGrace(t *testing.T) {
	store := useBaselineStore(t)
	cfg := bpsTestConfig()
	cfg.StartupGrace = 90 // the default: the whole test runs inside the grace window

	// The restart: a persisted bandwidth baseline at 10000 B/s restores Ready at
	// tick 1, so its threshold is ~30000 B/s before grace has expired.
	pps := baselineState{Samples: makeSamples(cfg.BaselineWindow, 50), Count: cfg.BaselineWindow, P99Cache: 50}
	bps := baselineState{Samples: makeSamples(cfg.BaselineWindow, 10000), Count: cfg.BaselineWindow, P99Cache: 10000}
	if err := saveBaselines(context.Background(), store, pps, bps); err != nil {
		t.Fatal(err)
	}

	bus := newDTestBus()
	d := newDetectorWithState(cfg, bus, nil, store)
	d.restore()
	if !d.baselineBps.Ready() {
		t.Fatal("restored BPS baseline is not Ready")
	}

	var detected *ddosevent.AttackDetected
	ddosevent.Detected.Subscribe(bus, func(e *ddosevent.AttackDetected) { detected = e })

	// Amplification: 50 pps, far below AbsoluteFloor*5, so the packet-rate escape
	// from grace stays shut; 500000 B/s (4 Mbps), above the restored BPS threshold.
	for range 3 {
		d.onRates([]trafficstat.InterfaceEntry{{Name: "xe0", RxPps: 50, RxBps: 500000}})
	}
	d.wg.Wait()

	if detected == nil {
		t.Fatal("BPS trigger did not fire inside the startup-grace window")
	}
	if d.tickNum > cfg.StartupGrace {
		t.Fatalf("test ran past the grace window: tickNum %d, startup-grace %d", d.tickNum, cfg.StartupGrace)
	}
}

type detectStubPublisher struct {
	mu     sync.Mutex
	raises []sdk.Issue
}

func (p *detectStubPublisher) RaiseIssue(_ context.Context, issue sdk.Issue) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.raises = append(p.raises, issue)
	return nil
}

func (p *detectStubPublisher) ClearIssue(context.Context, string, string) error {
	return nil
}

func (p *detectStubPublisher) raisedByCode(code string) []sdk.Issue {
	p.mu.Lock()
	defer p.mu.Unlock()
	var out []sdk.Issue
	for _, r := range p.raises {
		if r.Code == code {
			out = append(out, r)
		}
	}
	return out
}

type detectErrStateClient struct {
	getErr error
	putErr error
}

func (c *detectErrStateClient) StateGet(context.Context, string) ([]byte, bool, error) {
	return nil, false, c.getErr
}

func (c *detectErrStateClient) StatePut(context.Context, string, []byte) error {
	return c.putErr
}

// TestDDoSDetectPersistenceAndDirectionErrorsAreWarnedAndRaised verifies AC-2
// and AC-3 for ddos/detect: baseline save failure, baseline load failure (with
// rpc.StateUnavailable suppressed), and classifyDirection AddressIsLocal
// failure each log at WARN with registered doctor code and issuequeue.Outcome
// and enqueue RaiseError on the plugin queue.
//
// VALIDATES: spec-dropped-error-4-system-plugins AC-2, AC-3 (ddos/detect).
// PREVENTS: baseline load/save and victim direction lookup errors dropping
// below WARN with no report-bus visibility.
func TestDDoSDetectPersistenceAndDirectionErrorsAreWarnedAndRaised(t *testing.T) {
	origLogger := loggerPtr.Load()
	t.Cleanup(func() { loggerPtr.Store(origLogger) })

	var logBuf bytes.Buffer
	setLogger(slog.New(slog.NewTextHandler(&logBuf, &slog.HandlerOptions{Level: slog.LevelWarn})))

	pub := &detectStubPublisher{}
	q := issuequeue.Start(pub)
	t.Cleanup(q.Stop)

	// Storeless daemon (rpc.StateUnavailable) stays silent on both load and save.
	unavail := &detectErrStateClient{
		getErr: &rpc.StateError{Status: rpc.StateUnavailable, Message: "no store"},
		putErr: &rpc.StateError{Status: rpc.StateUnavailable, Message: "no store"},
	}
	dUnavail := newDetectorWithState(DefaultConfig(), newDTestBus(), nil, unavail)
	dUnavail.setIssueQueue(q)
	dUnavail.restoreContext(t.Context())
	dUnavail.saveBaselineContext(t.Context())
	q.Flush()
	if logBuf.Len() != 0 {
		t.Fatalf("rpc.StateUnavailable must not warn, got: %s", logBuf.String())
	}
	if len(pub.raises) != 0 {
		t.Fatalf("rpc.StateUnavailable must not raise, got: %+v", pub.raises)
	}

	// Real store errors on load and save, plus AddressIsLocal error on direction.
	failStore := &detectErrStateClient{
		getErr: errors.New("corrupt zefs store"),
		putErr: errors.New("read-only store"),
	}
	d := newDetectorWithState(DefaultConfig(), newDTestBus(), nil, failStore)
	d.setIssueQueue(q)
	d.restoreContext(t.Context())
	d.saveBaselineContext(t.Context())
	victim := netip.MustParsePrefix("203.0.113.10/32")
	if got, _ := d.classifyDirection("", victim); got != ddosevent.DirectionRemote {
		t.Fatalf("classifyDirection fallback = %q, want remote", got)
	}
	q.Flush()

	warnOut := logBuf.String()
	const queuedAttr = "report=queued"
	cases := []struct {
		code    string
		subject string
	}{
		{codeDoctorDDoSDetectBaselineLoadFailed, "baseline"},
		{codeDoctorDDoSDetectBaselineSaveFailed, "baseline"},
		{codeDoctorDDoSDetectDirectionFallback, victim.String()},
	}
	for _, tc := range cases {
		if !strings.Contains(warnOut, tc.code) {
			t.Errorf("WARN log missing doctor code %q:\n%s", tc.code, warnOut)
		}
		if !strings.Contains(warnOut, queuedAttr) {
			t.Errorf("WARN log missing %q:\n%s", queuedAttr, warnOut)
		}
		raised := pub.raisedByCode(tc.code)
		if len(raised) != 1 {
			t.Errorf("code %q: raised %d issues, want 1", tc.code, len(raised))
			continue
		}
		if raised[0].Severity != rpc.ReportError {
			t.Errorf("code %q: severity = %q, want %q", tc.code, raised[0].Severity, rpc.ReportError)
		}
		if raised[0].Subject != tc.subject {
			t.Errorf("code %q: subject = %q, want %q", tc.code, raised[0].Subject, tc.subject)
		}
		if raised[0].Fix == "" {
			t.Errorf("code %q: empty Fix", tc.code)
		}
	}
}
