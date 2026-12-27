// Design: docs/functional-tests.md -- real-process RFC 8212 reload drivers (import relaxation and invalidation).
// Related: policy_final.go -- the existing SIGHUP completion and original-session helpers.
package fixture

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

func rfc8212ReloadDriver(scenario func(context.Context, *sdk.Plugin, *rfc8212ReloadWire, *config.Tree, *config.Schema) error) Driver {
	return func(ctx context.Context, args []string) error {
		if len(args) != 0 {
			return errors.New("RFC8212 reload observer takes no arguments")
		}
		wire := newRFC8212ReloadWire()
		wire.snapshot = rfc8212DownstreamFile
		reg := &sdk.Registration{
			Receives: bgpReceiveDecls([]string{eventUpdate, eventState}, nil),
		}
		return observeConfigured(ctx, "rfc8212-reload", reg, func(p *sdk.Plugin) error {
			p.OnEvent(wire.receive)
			p.SetEventFormat("full")
			return nil
		}, func(ctx context.Context, p *sdk.Plugin) error {
			defer wire.reportDiagnostics()
			data, err := os.ReadFile(fileBGPConf)
			if err != nil {
				return err
			}
			schema, err := config.YANGSchema()
			if err != nil {
				return err
			}
			tree, err := config.NewParser(schema).Parse(string(data))
			if err != nil {
				return err
			}
			if !waitPeersEOR03(ctx, p, 3) {
				return errors.New("three original sessions never synchronized")
			}
			if err := rfc8212ReloadTopology(ctx, p); err != nil {
				return err
			}
			if err := quiesce03(ctx, p); err != nil {
				return fmt.Errorf("before reload scenario event barrier: %w", err)
			}
			downStart := wire.markDiagnosticPhase("scenario-start-after-event-barrier")
			if err := rfc8212ReloadDiagnosticPeers(ctx, p, "before-scenario-after-event-barrier"); err != nil {
				return err
			}
			downEnd := downStart
			scenarioErr := scenario(ctx, p, wire, tree, schema)
			wire.markDiagnosticPhase("scenario-returned")
			if scenarioErr == nil {
				if err := quiesce03(ctx, p); err != nil {
					scenarioErr = fmt.Errorf("after reload scenario event barrier: %w", err)
				} else {
					downEnd = wire.markDiagnosticPhase("scenario-complete-after-event-barrier")
				}
			}
			peerErr := rfc8212ReloadDiagnosticPeers(ctx, p, "after-scenario")
			if err := errors.Join(scenarioErr, peerErr); err != nil {
				return err
			}
			return wire.checkDiagnosticDownWindow(downStart, downEnd)
		})
	}
}

// rfc8212ReloadDiagnosticPeers retains the three synthetic fixture peer rows,
// including the session endpoints and counters already used by the assertions.
// The error path captures the same rows without claiming a completed drain.
func rfc8212ReloadDiagnosticPeers(ctx context.Context, p *sdk.Plugin, phase string) error {
	rows, err := peerRows03(ctx, p, "*")
	if err != nil {
		_, _ = fmt.Fprintf(os.Stderr, "RFC8212 peer diagnostic: phase=%s read-error=%v\n", phase, err)
		return err
	}
	if len(rows) != 3 || rows[addrLoopback] == nil || rows[addrLoopbackSecond] == nil || rows[addrLoopbackThird] == nil {
		return fmt.Errorf("RFC8212 peer diagnostic: phase=%s got %d peer rows, want the three fixture addresses", phase, len(rows))
	}
	_, _ = fmt.Fprintf(os.Stderr, "RFC8212 peer diagnostic: phase=%s peers=%v\n", phase, rows)
	return nil
}

// rfc8212ReloadTopology supplies the original wire next hops through real
// terminal Loc-RIB paths. The observer connection owns their disconnect cleanup.
func rfc8212ReloadTopology(ctx context.Context, p *sdk.Plugin) error {
	if err := sysribInstall(ctx, p,
		rpc.RouteInstallEntry{TableID: networkinstance.DefaultTableID, Protocol: protocolStatic, Instance: 8212, AFI: 1, SAFI: 1,
			Prefix: "192.0.2.1/32", Interface: "rfc8212-fixture0", RouteType: 1},
		rpc.RouteInstallEntry{TableID: networkinstance.DefaultTableID, Protocol: protocolStatic, Instance: 8212, AFI: 1, SAFI: 1,
			Prefix: "192.0.2.3/32", Interface: "rfc8212-fixture0", RouteType: 1}); err != nil {
		return err
	}
	addresses := []string{addrTestNet1First, "192.0.2.3"}
	metrics, err := p.RouteMetrics(ctx, rpc.DefaultRouteTableID, addresses)
	if err != nil {
		return err
	}
	if len(metrics.Distances) != len(addresses) {
		return fmt.Errorf("reload topology returned %d metrics, want %d", len(metrics.Distances), len(addresses))
	}
	want := rpc.RouteMetric{Resolved: true}
	for i, address := range addresses {
		if metrics.Distances[i] != want {
			return fmt.Errorf("reload topology next hop %s: got %+v, want %+v", address, metrics.Distances[i], want)
		}
	}
	return nil
}

func rfc8212ReloadPolicy(tree *config.Tree, final string) error {
	bgp := tree.GetContainer(rfc8212RootBGP)
	if bgp == nil {
		return errors.New("fixture omitted bgp")
	}
	peer := bgp.GetList("peer")["peer-1"]
	if peer == nil {
		return errors.New("fixture omitted peer-1")
	}
	filter := peer.GetContainer("filter")
	if filter == nil {
		return errors.New("fixture omitted source export policy")
	}
	if final == rfc8212PolicyAbsent {
		filter.RemoveContainer(rfc8212DirectionImport)
		return nil
	}
	policy := config.NewTree()
	policy.Set("final", final)
	filter.SetContainer(rfc8212DirectionImport, policy)
	return nil
}

func rfc8212ReloadTrigger(ctx context.Context, p *sdk.Plugin, peer, epoch string) error {
	return liveStagesRoute(ctx, p, peer+" update text nhop 192.0.2.1 nlri add 192.168."+epoch+".0/24")
}

func rfc8212ReloadSeed(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, accepted bool) error {
	if err := rfc8212ReloadTrigger(ctx, p, addrLoopbackThird, "1"); err != nil {
		return err
	}
	if err := wire.wait(ctx, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
		return err
	}
	if err := wire.path(ctx, "10.72.2.0/24", true); err != nil {
		return err
	}
	if err := wire.path(ctx, "10.72.3.0/24", true); err != nil {
		return err
	}
	before, err := rfc8212ReloadInput(ctx, p)
	if err != nil {
		return err
	}
	if err := rfc8212ReloadTrigger(ctx, p, addrLoopback, "1"); err != nil {
		return err
	}
	if err := rfc8212ReloadWaitInput(ctx, p, before, 2); err != nil {
		return fmt.Errorf("source initial UPDATEs: %w", err)
	}
	if accepted {
		if err := wire.wait(ctx, prefix72First, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
			return err
		}
		if err := wire.path(ctx, "10.72.3.0/24", false); err != nil {
			return err
		}
		return rfc8212ReloadBest(ctx, p, "10.72.3.0/24", addrLoopback)
	}
	// A later UPDATE on the SAME source socket is counted before the RIB and
	// wire checks. The positive alternate baseline prevents a dead sink passing.
	if err := quiesce03(ctx, p); err != nil {
		return err
	}
	if err := wire.wait(ctx, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
		return err
	}
	return rfc8212ReloadBest(ctx, p, prefix72First, "")
}

// rfc8212ReloadExportPolicy sets or removes peer-1's export policy, creating
// the filter container the fixture starts without.
func rfc8212ReloadExportPolicy(tree *config.Tree, final string) error {
	bgp := tree.GetContainer(rfc8212RootBGP)
	if bgp == nil {
		return errors.New("fixture omitted bgp")
	}
	peer := bgp.GetList("peer")["peer-1"]
	if peer == nil {
		return errors.New("fixture omitted peer-1")
	}
	filter := peer.GetContainer("filter")
	if final == rfc8212PolicyAbsent {
		if filter == nil {
			return errors.New("peer-1 has no filter, so there is no export policy to remove")
		}
		filter.RemoveContainer(directionExport)
		return nil
	}
	if filter == nil {
		filter = config.NewTree()
		peer.SetContainer("filter", filter)
	}
	policy := config.NewTree()
	policy.Set("final", final)
	filter.SetContainer(directionExport, policy)
	return nil
}

// rfc8212ReloadExportStep applies one export transition by live reload, waits
// for the marker the source's script writes when the expected UPDATE reaches
// its ORIGINAL socket, and checks no session moved and no refresh was sent.
func rfc8212ReloadExportStep(ctx context.Context, p *sdk.Plugin, tree *config.Tree, schema *config.Schema, final, marker string) error {
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return fmt.Errorf("%s exists before the export %s reload: the UPDATE was sent early", marker, final)
		}
		return fmt.Errorf("export %s marker %s: %w", final, marker, err)
	}
	before, err := peerRows03(ctx, p, "*")
	if err != nil {
		return err
	}
	if err := rfc8212ReloadExportPolicy(tree, final); err != nil {
		return err
	}
	if err := policyFinalReload(ctx, p, config.Serialize(tree, schema), "applied"); err != nil {
		return err
	}
	if !waitForFile(ctx, marker, 80, liveStagesPollDelay) {
		return fmt.Errorf("export %s reload: the source never wrote %s", final, marker)
	}
	effective := final
	if final == rfc8212PolicyAbsent {
		effective = actionDeny
	}
	if err := rfc8212ReloadFinal(ctx, p, "export-policy", effective); err != nil {
		return err
	}
	return rfc8212ReloadSessions(ctx, p, before, 0)
}

// rfc8212ReloadExport is the AC-6 export and AC-7 stage. peer-1 starts with no
// export policy, so its configured 192.168.0.0/24 is held back (RFC 8212
// Section 3). An explicit accept announces it, removing the only export policy
// withdraws it, and a second accept restores it for the import stage, all on
// the source's original session.
func rfc8212ReloadExport(ctx context.Context, p *sdk.Plugin, tree *config.Tree, schema *config.Schema) error {
	if err := rfc8212ReloadFinal(ctx, p, "export-policy", actionDeny); err != nil {
		return err
	}
	if err := rfc8212ReloadExportStep(ctx, p, tree, schema, actionAccept, "export.announced"); err != nil {
		return err
	}
	if err := rfc8212ReloadExportStep(ctx, p, tree, schema, rfc8212PolicyAbsent, "export.withdrawn"); err != nil {
		return err
	}
	return rfc8212ReloadExportStep(ctx, p, tree, schema, actionAccept, "export.restored")
}

func rfc8212ReloadRecover(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema) error {
	if err := rfc8212ReloadExport(ctx, p, tree, schema); err != nil {
		return err
	}
	if err := rfc8212ReloadSeed(ctx, p, wire, false); err != nil {
		return err
	}
	before, err := peerRows03(ctx, p, "*")
	if err != nil {
		return err
	}
	if err := rfc8212ReloadPolicy(tree, actionAccept); err != nil {
		return err
	}
	if err := policyFinalReload(ctx, p, config.Serialize(tree, schema), "applied"); err != nil {
		return err
	}
	// The source script reannounces ONLY after a Route Refresh on conn=1.
	if err := wire.wait(ctx, prefix72First, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
		return err
	}
	if err := wire.path(ctx, prefix72First, false); err != nil {
		return err
	}
	if err := rfc8212ReloadBest(ctx, p, prefix72First, addrLoopback); err != nil {
		return err
	}
	if err := rfc8212ReloadSessions(ctx, p, before, 1); err != nil {
		return err
	}
	if err := rfc8212ReloadInputDelta(ctx, p, before, 2); err != nil {
		return err
	}
	return rfc8212ReloadRunning(ctx, p, actionAccept)
}

func rfc8212ReloadNoRefresh(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema) error {
	if err := rfc8212ReloadSeed(ctx, p, wire, false); err != nil {
		return err
	}
	before, err := peerRows03(ctx, p, "*")
	if err != nil {
		return err
	}
	prior, err := done03(ctx, p, "show config running")
	if err != nil {
		return err
	}
	active, err := rfc8212ReloadActive()
	if err != nil {
		return err
	}
	if err := rfc8212ReloadPolicy(tree, actionAccept); err != nil {
		return err
	}
	if err := policyFinalReload(ctx, p, config.Serialize(tree, schema), "failed"); err != nil {
		return err
	}
	if _, err := os.Stat("refusal.applied"); !errors.Is(err, os.ErrNotExist) {
		if err == nil {
			return errors.New("no-refresh refusal reached a config apply callback: refusal.applied exists")
		}
		return fmt.Errorf("no-refresh refusal reached a config apply callback: marker: %w", err)
	}
	current, err := done03(ctx, p, "show config running")
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(prior, current) {
		return errors.New("no-refresh refusal published a changed running configuration")
	}
	if err := rfc8212ReloadDurable(active); err != nil {
		return err
	}
	if err := rfc8212ReloadRunning(ctx, p, actionDeny); err != nil {
		return err
	}
	if err := rfc8212ReloadTrigger(ctx, p, addrLoopback, "2"); err != nil {
		return err
	}
	if !waitForFile(ctx, "source.after", 80, liveStagesPollDelay) {
		return errors.New("source export fence never reached original TCP connection")
	}
	if err := rfc8212ReloadInputDelta(ctx, p, before, 1); err != nil {
		return fmt.Errorf("source mixed UPDATE on preserved session: %w", err)
	}
	if err := quiesce03(ctx, p); err != nil {
		return err
	}
	if err := wire.wait(ctx, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
		return err
	}
	if err := rfc8212ReloadInputDelta(ctx, p, before, 1); err != nil {
		return err
	}
	return rfc8212ReloadSessions(ctx, p, before, 0)
}

func rfc8212ReloadInvalidate(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema) error {
	return rfc8212ReloadInvalidateBy(ctx, p, wire, tree, schema, func(tree *config.Tree) error {
		return rfc8212ReloadPolicy(tree, rfc8212PolicyAbsent)
	})
}

// rfc8212ReloadInvalidateRefresh runs the invalidation on sessions that
// negotiated Route Refresh, then proves each one did. Without the capability Ze
// could not send a ROUTE-REFRESH at all, so the zero-refresh check in the
// session comparison would hold whatever invalidation chose to do.
func rfc8212ReloadInvalidateRefresh(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema) error {
	if err := rfc8212ReloadInvalidate(ctx, p, wire, tree, schema); err != nil {
		return err
	}
	rows, err := peerRows03(ctx, p, "*")
	if err != nil {
		return err
	}
	for _, address := range []string{addrLoopback, addrLoopbackSecond, addrLoopbackThird} {
		capabilities, ok := rows[address][columnCapabilities].(map[string]any)
		if !ok {
			return fmt.Errorf("%s detail omitted its capabilities: %v", address, rows[address])
		}
		if capabilities["route-refresh"] != true {
			return fmt.Errorf("%s did not negotiate Route Refresh (capabilities %v), so no ROUTE-REFRESH could have been sent", address, capabilities)
		}
	}
	return nil
}

// rfc8212ReloadInherited removes the import policy peer-1 inherits from its
// group, so the same invalidation must follow a change at the group layer.
func rfc8212ReloadInherited(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema) error {
	return rfc8212ReloadInvalidateBy(ctx, p, wire, tree, schema, rfc8212ReloadGroupImportAbsent)
}

// rfc8212ReloadGroupImportAbsent removes group sources' import policy. The
// group MUST carry one and peer-1 MUST NOT, or the edit changes nothing peer-1
// inherits and the scenario would test the wrong layer.
func rfc8212ReloadGroupImportAbsent(tree *config.Tree) error {
	bgp := tree.GetContainer(rfc8212RootBGP)
	if bgp == nil {
		return errors.New("fixture omitted bgp")
	}
	group := bgp.GetList("group")["sources"]
	if group == nil {
		return errors.New("fixture omitted group sources")
	}
	filter := group.GetContainer("filter")
	if filter == nil {
		return errors.New("fixture omitted the group filter")
	}
	if filter.GetContainer(rfc8212DirectionImport) == nil {
		return errors.New("fixture omitted the group import policy")
	}
	peer := group.GetList("peer")["peer-1"]
	if peer == nil {
		return errors.New("fixture omitted peer-1 inside group sources")
	}
	if own := peer.GetContainer("filter"); own != nil {
		if own.GetContainer(rfc8212DirectionImport) != nil {
			return errors.New("peer-1 carries its own import policy, so the group edit is not inherited")
		}
	}
	filter.RemoveContainer(rfc8212DirectionImport)
	return nil
}

// rfc8212ReloadInvalidateBy seeds the three sessions, applies edit (which
// removes the source's last accepting import layer) through a live reload, and
// checks the downstream withdrawal, the re-election, the unchanged export to
// the source and the preserved session identity.
func rfc8212ReloadInvalidateBy(ctx context.Context, p *sdk.Plugin, wire *rfc8212ReloadWire, tree *config.Tree, schema *config.Schema, edit func(*config.Tree) error) error {
	if err := rfc8212ReloadSeed(ctx, p, wire, true); err != nil {
		return err
	}
	before, err := peerRows03(ctx, p, "*")
	if err != nil {
		return err
	}
	if err := edit(tree); err != nil {
		return err
	}
	if err := policyFinalReload(ctx, p, config.Serialize(tree, schema), "applied"); err != nil {
		return err
	}
	if err := wire.wait(ctx, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
		return err
	}
	if err := rfc8212ReloadBest(ctx, p, prefix72First, ""); err != nil {
		return err
	}
	if err := rfc8212ReloadBest(ctx, p, "10.72.3.0/24", addrLoopbackThird); err != nil {
		return err
	}
	if err := wire.path(ctx, "10.72.3.0/24", true); err != nil {
		return err
	}
	if err := wire.path(ctx, "10.72.2.0/24", true); err != nil {
		return err
	}
	if err := rfc8212ReloadRunning(ctx, p, actionDeny); err != nil {
		return err
	}
	// The script rejects withdrawal of the pre-existing export marker and
	// answers this new export with mixed input: old withdrawal + denied add.
	if err := rfc8212ReloadTrigger(ctx, p, addrLoopback, "2"); err != nil {
		return err
	}
	if !waitForFile(ctx, "source.after", 80, liveStagesPollDelay) {
		return errors.New("source export direction was reset by import invalidation")
	}
	if err := rfc8212ReloadInputDelta(ctx, p, before, 1); err != nil {
		return fmt.Errorf("mixed UPDATE after invalidation: %w", err)
	}
	if err := quiesce03(ctx, p); err != nil {
		return err
	}
	if err := wire.wait(ctx, "10.72.2.0/24", "10.72.3.0/24"); err != nil {
		return err
	}
	if err := rfc8212ReloadInputDelta(ctx, p, before, 1); err != nil {
		return err
	}
	return rfc8212ReloadSessions(ctx, p, before, 0)
}

func rfc8212ReloadRunning(ctx context.Context, p *sdk.Plugin, final string) error {
	return rfc8212ReloadFinal(ctx, p, "import-policy", final)
}

// rfc8212ReloadFinal checks the source's effective final for one direction,
// named by its peer detail key (import-policy or export-policy).
func rfc8212ReloadFinal(ctx context.Context, p *sdk.Plugin, key, final string) error {
	rows, err := peerRows03(ctx, p, addrLoopback)
	if err != nil {
		return err
	}
	policy, ok := rows[addrLoopback][key].(map[string]any)
	if !ok {
		return fmt.Errorf("source detail omitted effective %s: %v", key, rows)
	}
	if policy["final"] != final {
		return fmt.Errorf("source %s final=%v, want %s", key, policy, final)
	}
	return nil
}
