// Design: docs/architecture/ospf/ospf-8-spf-rib.md -- SPF waits until the engine starts.
// Related: spf_wiring.go -- holdSPF and releaseSPF, the code these tests drive.
// Related: multi_instance.go -- instanceManager.setConfig, start and reconcile.
// Related: register_multiaf.go -- v6EngineSet.configure and start.
//
// VALIDATES: a configured engine runs no SPF until it starts, and runs it then.
// PREVENTS: a label entry applied while the forwarding writer is still starting, which
// logs a refusal at every boot for an entry that the writer accepts a moment later.
package ospf

import (
	"net/netip"
	"testing"
	"testing/synctest"
	"time"

	ospfredistribute "github.com/ze-software/ze/internal/plugins/ospf/redistribute"
)

// spfHoldSettle is longer than every SPF and origination timer, on the bubble's clock.
const spfHoldSettle = time.Minute

// TestOSPFv3ProgramsNoLabelBeforeStart proves the pop of an own Prefix-SID waits for the
// start of its engine. Method: configure Segment Routing and the engine set from one config
// text, as OnConfigure does, offer a redistributed route, which changes the LSDB, and let
// every timer pass: the bus must be empty. Then start the set as OnRoutingActivate does and
// require the pop.
func TestOSPFv3ProgramsNoLabelBeforeStart(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		bus := &srCaptureBus{}
		e := ownSIDEngineV6(t, bus)
		fec := netip.MustParsePrefix("2001:db8:cafe::2/128")
		sections := ospfSec(`{"ospf":{"router-id":"10.0.0.1","address-family":{"ipv6":{"instance-id":0,` +
			`"segment-routing":{"enable":true,"srgb":{"lower-bound":16000,"upper-bound":16999},` +
			`"prefix-sid":{"` + fec.String() + `":{"index":200,"no-php":true}}},` +
			`"areas":{"area":{"0":{"area-id":"0"}}}}}}}`)
		cfg, err := parseOSPFConfig(sections, nil)
		if err != nil {
			t.Fatalf("parseOSPFConfig: %v", err)
		}
		applySRConfig(sections, cfg) // before the engines are configured, as installSegmentRouting does
		families := cfg.v6Families()
		set := newV6EngineSet()
		set.engines[afIPv6Unicast] = e

		set.configure(families, false)
		offered := ospfredistribute.External{Metric: 20, Type2: true}
		if err := (v6InjectorAF{set: set, af: afIPv6Unicast}).InjectExternal(netip.MustParsePrefix("2001:db8:5::/64"), "static", offered); err != nil {
			t.Fatalf("offer a redistributed route: %v", err)
		}
		time.Sleep(spfHoldSettle)
		synctest.Wait()
		if len(bus.entries) != 0 {
			t.Fatalf("the engine applied %+v before it started", bus.entries)
		}

		if err := set.start(families, false); err != nil {
			t.Fatalf("start: %v", err)
		}
		time.Sleep(spfHoldSettle)
		synctest.Wait()
		if len(bus.entries) == 0 {
			t.Fatal("the started engine never applied the pop of its own Prefix-SID")
		}
		requireOwnPop(t, bus.entries[0], 16200, fec)
	})
}

// TestOSPFv2RunsSPFOnlyOnceStarted proves both ways an OSPFv2 engine goes live release
// SPF: the start of a configured plugin, and the reload that configures OSPF after the
// plugin started without it. Method: record the time of each completed run. Stage the first
// configuration, let every timer pass and require no run. Then go live, and require the first
// run spf-delay-ms later, as the configuration the engine went live with sets it.
func TestOSPFv2RunsSPFOnlyOnceStarted(t *testing.T) {
	const delay = 2 * time.Second // the default is 50 ms
	cfg, err := parseOSPFConfig(ospfSec(`{"ospf":{"router-id":"10.0.0.1","timers":{"spf-delay-ms":"2000"},"areas":{"area":{"0":{"area-id":"0"}}}}}`), nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig: %v", err)
	}
	none, err := parseOSPFConfig(nil, nil)
	if err != nil {
		t.Fatalf("parseOSPFConfig with no OSPF section: %v", err)
	}
	rows := []struct {
		name   string
		first  ospfConfig // what OnConfigure stages
		goLive func(m *instanceManager) error
	}{
		{"start", cfg, func(m *instanceManager) error { return m.start(cfg) }},
		{"reload after an idle start", none, func(m *instanceManager) error {
			m.mu.Lock()
			m.started = true
			m.mu.Unlock()
			return m.reconcile(cfg)
		}},
	}
	for i := range rows {
		row := &rows[i]
		t.Run(row.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				mgr := newTestInstanceManager()
				t.Cleanup(mgr.shutdownAll)
				base, ok := mgr.engineFor(0)
				if !ok {
					t.Fatal("the manager holds no base engine")
				}
				var runs []time.Time
				base.spf.SetPostRun(func() { runs = append(runs, time.Now()) })

				mgr.setConfig(row.first)
				time.Sleep(spfHoldSettle)
				synctest.Wait()
				if len(runs) != 0 {
					t.Fatal("SPF ran on an engine that was configured and not started")
				}

				live := time.Now()
				if err := row.goLive(mgr); err != nil {
					t.Fatalf("go live: %v", err)
				}
				time.Sleep(spfHoldSettle)
				synctest.Wait()
				if len(runs) == 0 {
					t.Fatal("SPF never ran on the started engine")
				}
				if waited := runs[0].Sub(live); waited != delay {
					t.Errorf("the first run came %s after the engine went live, want its spf-delay-ms, %s", waited, delay)
				}
			})
		})
	}
}
