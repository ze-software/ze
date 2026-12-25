// VALIDATES: the RFC 3623 sec 2/2.2/2.3 restarter state machine -- enter suppresses self-LSA
// origination and route install (AC-7/AC-8) for both families, the three exit triggers
// (all-adjacencies / inconsistent-LSA / grace-expiry, AC-12/13/14) each run the exit actions
// and clear suppression (AC-15), and Grace-LSA origination keeps LS age at 0 without reset on
// retransmit (AC-5).
// PREVENTS: a self-LSA leaking during restart, routes churning, or the grace window never
// closing (a stuck restarter).
package ospf

import (
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ze-software/ze/internal/core/metrics"
	ospflsdb "github.com/ze-software/ze/internal/plugins/ospf/lsdb"
	ospfpacket "github.com/ze-software/ze/internal/plugins/ospf/packet"
	ospftypes "github.com/ze-software/ze/internal/plugins/ospf/types"
)

func TestRestarterSuppressesSelfLSAsV4(t *testing.T) { testRestarterSuppresses(t, false) }
func TestRestarterSuppressesSelfLSAsV6(t *testing.T) { testRestarterSuppresses(t, true) }

// testRestarterSuppresses (AC-7, A-7, R-2): while in restart, originateSelfLSAs is a no-op
// (the shared chokepoint returns early) for both families.
func testRestarterSuppresses(t *testing.T, v6 bool) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, v6, now)
	e.gr.enterRestart(now.Add(120*time.Second), grReasonReload, nil)
	if !e.gr.suppressOrigination() {
		t.Fatalf("v6=%v: origination must be suppressed while in restart", v6)
	}
	// originateSelfLSAs must short-circuit (no panic, no work) while suppressed.
	e.originateSelfLSAs()
	if !e.gr.inRestart() {
		t.Fatalf("v6=%v: still expected to be in restart", v6)
	}
}

// TestRestarterExitAllAdjacencies (AC-12): the restarter exits once every pre-restart
// adjacency re-reaches Full.
func TestRestarterExitAllAdjacencies(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, false, now)
	a := ospftypes.RouterID{10, 0, 0, 2}
	b := ospftypes.RouterID{10, 0, 0, 3}
	e.gr.enterRestart(now.Add(120*time.Second), grReasonReload, []ospftypes.RouterID{a, b})
	e.gr.noteAdjacencyFull(a)
	if !e.gr.inRestart() {
		t.Fatalf("still one adjacency outstanding; must stay in restart")
	}
	e.gr.noteAdjacencyFull(b)
	if e.gr.inRestart() {
		t.Fatalf("all adjacencies Full; must exit restart")
	}
}

// TestRestarterExitInconsistentLSA (AC-13): an inconsistent LSA exits immediately.
func TestRestarterExitInconsistentLSA(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, false, now)
	e.gr.enterRestart(now.Add(120*time.Second), grReasonReload, []ospftypes.RouterID{{10, 0, 0, 2}})
	e.gr.noteInconsistentLSA()
	if e.gr.inRestart() {
		t.Fatalf("inconsistent LSA must exit restart")
	}
}

// TestRestarterExitGraceExpiry (AC-14): the grace timer exits the restart.
func TestRestarterExitGraceExpiry(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, false, now)
	timers := grCaptureTimers(e.gr)
	e.gr.enterRestart(now.Add(120*time.Second), grReasonReload, []ospftypes.RouterID{{10, 0, 0, 2}})
	timers.fire(t, 0)
	if e.gr.inRestart() {
		t.Fatalf("grace expiry must exit restart")
	}
}

// TestRestarterExitsWhenGraceEndAlreadyPassed: the grace period can end between the check of the
// restart fact and the entry into the restart. RFC 3623 Section 2.2 exit 3 still applies, and no
// other exit is certain while an expected neighbor stays away.
func TestRestarterExitsWhenGraceEndAlreadyPassed(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, false, now)
	timers := grCaptureTimers(e.gr)
	e.gr.enterRestart(now.Add(-time.Second), grReasonReload, []ospftypes.RouterID{{10, 0, 0, 2}})
	timers.fire(t, 0)
	if e.gr.inRestart() {
		t.Fatal("a restart entered after its grace end must exit")
	}
}

// TestRestarterStaleGraceTimerKeepsReenteredRestart: enterRestart stops the previous restart
// timer and arms one for the new grace end. A callback of the replaced timer, already running
// when it was stopped, must not end the restart: RFC 3623 Section 2.2 exit 3 is the expiry of
// the grace period in force.
func TestRestarterStaleGraceTimerKeepsReenteredRestart(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, false, now)
	timers := grCaptureTimers(e.gr)
	e.gr.enterRestart(now.Add(60*time.Second), grReasonReload, []ospftypes.RouterID{{10, 0, 0, 2}})
	e.gr.enterRestart(now.Add(600*time.Second), grReasonReload, []ospftypes.RouterID{{10, 0, 0, 2}})

	timers.fire(t, 0) // the 60 s timer's callback, begun before the re-entry stopped it
	if !e.gr.inRestart() {
		t.Fatal("the replaced restart timer ended a restart whose grace end was just moved")
	}
	timers.fire(t, 1)
	if e.gr.inRestart() {
		t.Fatal("the grace expiry in force must exit restart")
	}
}

// TestRestarterExitActions (AC-15): exit clears the in-restart flag and re-enables install.
func TestRestarterExitActions(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, false, now)
	e.gr.enterRestart(now.Add(120*time.Second), grReasonReload, nil)
	if !e.gr.suppressInstall() {
		t.Fatalf("install must be suppressed while in restart")
	}
	e.gr.exitRestart(grExitGraceExpiry)
	if e.gr.suppressInstall() || e.gr.suppressOrigination() {
		t.Fatalf("exit must clear origination + install suppression")
	}
}

// TestGRDisabledPrepareRefused mirrors AC-25 on the restarter path.
func TestGRDisabledPrepareRefused(t *testing.T) {
	e := newEngine(nil)
	if _, err := e.gr.prepareRestart(grReasonReload); err == nil {
		t.Fatalf("prepareRestart must refuse when disabled")
	}
}

// TestGraceLSAv4OriginatedViaCarrier (A-2, AC-3): an IPv4 Grace-LSA originated through the
// ext-1 opaque link-store carrier lands in the link store as an Opaque Type 3 LSA.
func TestGraceLSAv4OriginatedViaCarrier(t *testing.T) {
	e := newEngine(nil)
	router := ospftypes.RouterID{10, 0, 0, 1}
	e.lsdb.SetSelfRouterID(router)
	body := grV4Body(120, grReasonReload, [4]byte{192, 0, 2, 1}, true)
	e.lsdb.OriginateOpaque(ospflsdb.OpaqueOriginateInput{
		Router:     router,
		OpaqueType: ospfpacket.GraceOpaqueType,
		OpaqueID:   0,
		Scope:      ospftypes.LSTypeOpaqueLink,
		Interface:  "eth0",
		Options:    ospftypes.OptionO,
		Body:       body,
	})
	lsas := e.lsdb.LinkLSAs("eth0")
	found := false
	for i := range lsas {
		if lsas[i].OpaqueType() == ospfpacket.GraceOpaqueType {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected an Opaque Type 3 Grace-LSA in the eth0 link store, got %d LSAs", len(lsas))
	}
}

// TestGraceLSAv6Originated (A-12, AC-4): an IPv6 Grace-LSA originates via OriginateLinkSelf
// with LS Type 0x000B (neutral sentinel) and LS ID = Interface ID.
func TestGraceLSAv6Originated(t *testing.T) {
	e := newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	router := ospftypes.RouterID{10, 0, 0, 1}
	e.lsdb.SetSelfRouterID(router)
	info := &ospflsdb.InterfaceInfo{Name: "eth0", InterfaceID: 5}
	if _, ok := e.v6OriginateGraceLSA(router, info, 120, grReasonReload, false); !ok {
		t.Fatalf("v6OriginateGraceLSA returned false")
	}
	lsas := e.lsdb.LinkLSAs("eth0")
	found := false
	for i := range lsas {
		if lsas[i].Header.Type == ospftypes.LSTypeGraceV6 && lsas[i].Header.LinkStateID == v6SummaryLSID(5) {
			found = true
		}
	}
	if !found {
		t.Fatalf("expected a Grace-LSA (LS ID = Interface ID 5) in the eth0 link store, got %d LSAs", len(lsas))
	}
}

// TestGraceLSAAgeNotResetOnRetransmit (AC-5, R-5): re-originating the SAME Grace-LSA body does
// not create a newer instance (LS age is not re-stamped); the LSDB retransmits the original.
func TestGraceLSAAgeNotResetOnRetransmit(t *testing.T) {
	e := newEngineWithCodecAF(nil, v6Codec{}, afIPv6Unicast)
	router := ospftypes.RouterID{10, 0, 0, 1}
	e.lsdb.SetSelfRouterID(router)
	info := &ospflsdb.InterfaceInfo{Name: "eth0", InterfaceID: 5}
	if _, ok := e.v6OriginateGraceLSA(router, info, 120, grReasonReload, false); !ok {
		t.Fatalf("first origination should install a new instance")
	}
	if _, ok := e.v6OriginateGraceLSA(router, info, 120, grReasonReload, false); ok {
		t.Fatalf("re-originating the same Grace-LSA must NOT create a newer instance (no LS-age reset)")
	}
}

// TestRestarterReElectsSelfDR (AC-11, A-14): the restarter keeps its DR role when a
// Waiting-state Hello lists it as DR during restart.
func TestRestarterReElectsSelfDR(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	e := grEnableEngine(t, false, now)
	// Not in restart: no re-election.
	if e.gr.shouldReElectSelfDR(true, true) {
		t.Fatalf("must not re-elect self DR when not in restart")
	}
	e.gr.enterRestart(now.Add(120*time.Second), grReasonReload, nil)
	if !e.gr.shouldReElectSelfDR(true, true) {
		t.Fatalf("in restart + Waiting + Hello lists self as DR -> must re-elect self DR")
	}
	if e.gr.shouldReElectSelfDR(false, true) {
		t.Fatalf("not in Waiting -> no forced re-election")
	}
	if e.gr.shouldReElectSelfDR(true, false) {
		t.Fatalf("Hello does not list self as DR -> no re-election")
	}
}

type grGaugeRegistry struct {
	metrics.NopRegistry
	mu     sync.Mutex
	values map[string]float64
}

func newGRGaugeRegistry() *grGaugeRegistry {
	return &grGaugeRegistry{values: make(map[string]float64)}
}

func (r *grGaugeRegistry) GaugeVec(name, _ string, _ []string) metrics.GaugeVec {
	return grGaugeVec{reg: r, name: name}
}

func (r *grGaugeRegistry) get(name string, labels ...string) float64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.values[name+"|"+strings.Join(labels, ",")]
}

type grGaugeVec struct {
	reg  *grGaugeRegistry
	name string
}

func (v grGaugeVec) With(labels ...string) metrics.Gauge {
	return grGauge{reg: v.reg, key: v.name + "|" + strings.Join(labels, ",")}
}

func (grGaugeVec) Delete(...string) bool { return false }

type grGauge struct {
	reg *grGaugeRegistry
	key string
}

func (g grGauge) Set(val float64) {
	g.reg.mu.Lock()
	g.reg.values[g.key] = val
	g.reg.mu.Unlock()
}

func (g grGauge) Add(delta float64) {
	g.reg.mu.Lock()
	g.reg.values[g.key] += delta
	g.reg.mu.Unlock()
}

func (g grGauge) Inc() { g.Add(1) }
func (g grGauge) Dec() { g.Add(-1) }

// TestGraceOriginationResult validates spec-daemon-drain-before-stop AC-25 (a):
// grOriginateGraceLSAs / prepareRestart returns one graceOriginationResult per
// non-passive named interface walked (including refused originations, excluding
// passive interfaces), installed entries carry the exact LSA header installed in
// the link-scope LSDB, and the graceLSAs metric counts installed entries only.
func TestGraceOriginationResult(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	for _, v6 := range []bool{false, true} {
		name := "v4"
		familyLabel := "ipv4"
		if v6 {
			name = "v6"
			familyLabel = "ipv6"
		}
		t.Run(name, func(t *testing.T) {
			e := grEnableEngine(t, v6, now)
			reg := newGRGaugeRegistry()
			e.gr.setGRMetrics(reg)

			rid := ospftypes.RouterID{10, 0, 0, 1}
			e.mu.Lock()
			e.cfg.RouterID = rid
			e.running["eth0"] = interfaceConfig{Name: "eth0", AreaID: ospftypes.BackboneArea, Enabled: true, NetworkType: ospftypes.NetworkPointToPoint}
			e.running["eth1"] = interfaceConfig{Name: "eth1", AreaID: ospftypes.BackboneArea, Enabled: true, NetworkType: ospftypes.NetworkPointToPoint}
			e.running["lo0"] = interfaceConfig{Name: "lo0", AreaID: ospftypes.BackboneArea, Enabled: true, Passive: true, NetworkType: ospftypes.NetworkLoopback}
			e.mu.Unlock()
			e.lsdb.SetSelfRouterID(rid)
			if v6 {
				e.restoreInterfaceIDs(map[string]uint32{"eth0": 5, "eth1": 6})
			}

			// Pre-originate an identical Grace-LSA on eth0 so prepareRestart's origination
			// on eth0 is refused (unchanged body) while eth1 installs a fresh instance.
			if v6 {
				info := &ospflsdb.InterfaceInfo{Name: "eth0", AreaID: ospftypes.BackboneArea, InterfaceID: 5}
				if _, ok := e.v6OriginateGraceLSA(rid, info, 120, grReasonReload, false); !ok {
					t.Fatalf("pre-originate v6 Grace-LSA on eth0 failed")
				}
			} else {
				body := grV4Body(120, grReasonReload, [4]byte{}, false)
				if _, ok := e.lsdb.OriginateOpaque(ospflsdb.OpaqueOriginateInput{
					Router:     rid,
					OpaqueType: ospfpacket.GraceOpaqueType,
					OpaqueID:   0,
					Scope:      ospftypes.LSTypeOpaqueLink,
					Area:       ospftypes.BackboneArea,
					Interface:  "eth0",
					Options:    ospftypes.OptionO,
					Body:       body,
				}); !ok {
					t.Fatalf("pre-originate v4 Grace-LSA on eth0 failed")
				}
			}

			results, err := e.gr.prepareRestart(grReasonReload)
			if err != nil {
				t.Fatalf("prepareRestart: %v", err)
			}
			if len(results) != 2 {
				t.Fatalf("prepareRestart returned %d results (%+v), want 2 (eth0 refused + eth1 installed, lo0 excluded)", len(results), results)
			}
			byIface := make(map[string]graceOriginationResult, len(results))
			for _, res := range results {
				byIface[res.Interface] = res
			}
			if _, ok := byIface["lo0"]; ok {
				t.Fatalf("passive interface lo0 must not appear in graceOriginationResult")
			}
			eth0, ok := byIface["eth0"]
			if !ok {
				t.Fatalf("refused interface eth0 missing from results: %+v", results)
			}
			if eth0.Installed {
				t.Errorf("eth0.Installed = true, want false (unchanged body refused)")
			}
			eth1, ok := byIface["eth1"]
			if !ok {
				t.Fatalf("installed interface eth1 missing from results: %+v", results)
			}
			if !eth1.Installed {
				t.Fatalf("eth1.Installed = false, want true")
			}
			stored, found := e.lsdb.LookupLink("eth1", eth1.Header.Key())
			if !found {
				t.Fatalf("eth1 Grace-LSA key %+v not found in link LSDB", eth1.Header.Key())
			}
			if !ospflsdb.SameInstance(stored, eth1.Header) {
				t.Errorf("stored Grace-LSA %+v != result header %+v", stored, eth1.Header)
			}
			if got := reg.get("ze_ospf_gr_grace_lsas", familyLabel, "originated", "default"); got != 1 {
				t.Errorf("ze_ospf_gr_grace_lsas{%s,originated,default} = %v, want 1 (installed entries only)", familyLabel, got)
			}
		})
	}
}
