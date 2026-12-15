// Design: docs/architecture/config/syntax.md — reactor creation from config tree
// Overview: loader.go — config loading pipeline
// Related: infra_hook.go -- infrastructure setup hook types and callback

package bgpconfig

import (
	"fmt"
	"strconv"
	"time"

	"github.com/ze-software/ze/internal/chaos"
	coreenv "github.com/ze-software/ze/internal/core/env"
	"github.com/ze-software/ze/internal/core/family"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/component/host"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/clock"
	"github.com/ze-software/ze/internal/core/metrics"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// CreateReactorFromTree creates a Reactor directly from a parsed config tree.
func CreateReactorFromTree(tree *config.Tree, configDir, configPath string, plugins []reactor.PluginConfig, store storage.Storage, standalone bool) (*reactor.Reactor, error) {
	// Pruning + env plumbing already happened in the top-level loader
	// (config.ParseTreeWithYANG calls PruneInactive -> ApplyEnvConfig). The
	// BGP reactor consumes the pruned tree directly; no second extraction.
	pruneSchema, err := config.YANGSchema()
	if err != nil {
		return nil, fmt.Errorf("load schema: %w", err)
	}
	_ = pruneSchema // kept available for listener validation below

	// The global router-id and local AS come from the one parser the reload
	// path also uses (reactor.GlobalsFromTree), so startup and reload cannot
	// disagree about the same leaf.
	globals, err := treeGlobals(tree)
	if err != nil {
		return nil, err
	}

	// bgp/session/allow-shared-router-id (YANG boolean, default false): opt out
	// of AS-wide BGP-Identifier uniqueness enforcement. Tree booleans arrive as
	// the string "true"/"false" (config.md), same idiom as resolve.go's
	// rs-client read. Absent leaf keeps the strict default.
	var allowSharedRouterID bool
	if bgpContainer := tree.GetContainer("bgp"); bgpContainer != nil {
		if sessionContainer := bgpContainer.GetContainer("session"); sessionContainer != nil {
			if v, ok := sessionContainer.Get("allow-shared-router-id"); ok {
				allowSharedRouterID = v == configTrue
			}
		}
	}

	// Startup convergence hold (`bgp update-delay`). Read from the tree here
	// because it is a global BGP setting, so no template inheritance applies to
	// it. peersAndDynamicGroups below runs the same parser as a validation
	// gate, which is what makes `ze config validate` refuse what this line
	// would refuse.
	updateDelay, err := ParseUpdateDelay(tree)
	if err != nil {
		return nil, err
	}

	// Record the notation this process writes an AS number in. This is the
	// daemon adopting its FIRST configuration, and no refusal follows it. Every
	// later change is recorded by the reload path's own commit point
	// (SetConfigTree, ../reactor/reactor_api.go).
	if err := applyASNotation(tree); err != nil {
		return nil, err
	}

	// Build peers and dynamic groups from tree (resolves templates, extracts
	// routes and filter chains). Incomplete peers are skipped inside the builder
	// so the daemon can start for config editing with partial configs. Hard
	// validation errors still fail. ONE walk answers both: a dynamic group's
	// template is a peer settings like any other and takes every layer the
	// statically configured peers take.
	peers, dynGroups, err := buildPeerPopulations(tree)
	if err != nil {
		return nil, fmt.Errorf("build peers: %w", err)
	}

	// Validate plugin references
	if err := ValidatePluginReferences(tree, plugins); err != nil {
		return nil, fmt.Errorf("validate plugin references: %w", err)
	}

	// Validate listener port conflicts across all services.
	listeners := config.CollectListeners(tree, pruneSchema)
	if err := config.ValidateListenerConflicts(listeners); err != nil {
		return nil, fmt.Errorf("config validation: %w", err)
	}

	// Derive ConfiguredFamilies from both static peer capabilities and dynamic
	// group templates (AC-36, S22) so families configured only on a dynamic
	// group auto-load their implied endpoints (e.g. FlowSpec).
	configuredFamilies := collectConfiguredFamilies(peers, dynGroups)

	// Extract hub config for TLS plugin transport.
	hubConfig, hubErr := config.ExtractHubConfig(tree)
	if hubErr != nil {
		return nil, fmt.Errorf("hub config: %w", hubErr)
	}
	// Convert to pointer: nil when not configured (no servers).
	var hubPtr *plugin.HubConfig
	if len(hubConfig.Servers) > 0 {
		hubPtr = &hubConfig
	}

	// Build reactor config
	reactorCfg := &reactor.Config{
		// No global ListenAddr -- Ze derives listeners from per-peer connection > local.
		RouterID:            globals.RouterID,
		LocalAS:             globals.LocalAS,
		DrainOnShutdownSec:  globals.DrainOnShutdownSec,
		AllowSharedRouterID: allowSharedRouterID,
		UpdateDelay:         updateDelay,
		ConfigDir:           configDir,
		// Running authority retains list order and inactive member intent.
		// Public plugin delivery projects it back to active-only data.
		ConfigTree:         tree.ToRunningMap(),
		ConfiguredFamilies: configuredFamilies,
		ConfiguredPaths:    config.CollectContainerPaths(tree),
		Plugins:            plugins,
		Hub:                hubPtr,
		RecentUpdateMax:    coreenv.GetInt("ze.bgp.reactor.cache-max", 1000000),
		// Borrow (production) unless the caller requests self-hosting (le chaos run
		// in-process sim, integration harness). See reactor.Config.
		Standalone: standalone,
	}
	if port, ok := reactor.PortOverrideFromEnv(); ok {
		reactorCfg.Port = int(port)
	}

	r := reactor.New(reactorCfg)

	// Every reactor gets the tree pipeline, whatever its config came from: it
	// builds a peer `create bgp peer` adds (createdPeerSettings) and the peers
	// of a tree ApplyConfigDiff is handed, and it reads no file. A daemon
	// started from stdin ("-") or by the chaos in-process run has no file to
	// re-read, but it still builds peers from its running tree.
	r.SetTreeReloadFunc(createTreeReloadFunc())
	r.SetStaticPeersFromTreeFunc(createStaticPeersFromTreeFunc())
	r.SetDoctorConfigFindings(savedBGPDoctorFindings)

	// Start the Prometheus metrics HTTP exporter from the telemetry config block
	// via the always-on metrics.StartExporter seam. The gated exporter
	// (//go:build ze_telemetry) parses the config, creates the shared registry,
	// starts the HTTP listeners + Netdata OS collectors, and returns the
	// registry; the seam is nil (and the exporter dropped from the binary)
	// without ze_telemetry, leaving metric collection always-on but unexposed.
	// The reactor and plugins register their metrics into the returned registry.
	// Host metrics stay here (reactor-path only) and run only when an exporter
	// registry is returned. The closer is intentionally discarded: the exporter
	// runs for the daemon lifetime (as before this seam).
	if metrics.StartExporter != nil {
		if reg, _ := metrics.StartExporter(tree.ToMap(), configLogger()); reg != nil {
			r.SetMetricsRegistry(reg)
			registry.SetMetricsRegistry(reg)
			cd := host.NewCachedDetector(&host.Detector{}, 60*time.Second)
			host.SetGlobalCachedDetector(cd)
			hostMetrics := host.RegisterMetrics(reg, cd)
			hostMetrics.CollectOnce()
			hostMetrics.StartRefresh(30 * time.Second)
		}
	}

	// Validate authorization config (AC-8: reject undefined profile references).
	if err := infra.ValidateAuthzConfig(tree); err != nil {
		return nil, fmt.Errorf("authorization config: %w", err)
	}

	// Extract authz profiles from config (independent of SSH).
	authzStore, err := infra.ExtractAuthzStore(tree)
	if err != nil {
		return nil, fmt.Errorf("authorization config: %w", err)
	}

	// Infrastructure setup: SSH server, authz, CLI wiring.
	// Delegated to the hub-provided hook to avoid bgpconfig importing
	// ssh, cli, and web packages. infra.Run is a no-op when no hub registered
	// a hook (offline CLI loads).
	infra.Run(infra.HookParams{
		Reactor:              r,
		SSHConfig:            infra.ExtractSSHConfig(tree),
		ConfigTree:           tree,
		AuthzStore:           authzStore,
		ConfigDir:            configDir,
		ConfigPath:           configPath,
		Store:                store,
		CollectLoginWarnings: collectPrefixWarnings,
		FormatResponseData:   formatResponseData,
		APIServer:            r.APIServer,
	})

	// Inject chaos wrappers from config environment block.
	// CLI flags (--chaos-seed) override this via SetClock/SetDialer/SetListenerFactory after load.
	if seed := coreenv.GetInt64("ze.bgp.chaos.seed", 0); seed != 0 {
		resolved := chaos.ResolveSeed(seed)
		rate := chaosRateFromEnv()
		chaosLogger := slogutil.Logger("chaos")
		chaosCfg := chaos.ChaosConfig{Seed: resolved, Rate: rate, Logger: chaosLogger}
		clock, dialer, lf := chaos.NewChaosWrappers(clock.RealClock{}, &network.RealDialer{}, network.RealListenerFactory{}, chaosCfg)
		r.SetClock(clock)
		r.SetDialer(dialer)
		r.SetListenerFactory(lf)
		chaosLogger.Info("chaos self-test mode enabled (config)", "seed", resolved, "rate", rate)
	}

	// Add peers
	for _, ps := range peers {
		if err := r.AddPeer(ps); err != nil {
			return nil, fmt.Errorf("add peer %s: %w", ps.Address, err)
		}
	}

	// Configure dynamic peer groups (ip dynamic + range), built by the same walk
	// that built the peers above.
	if len(dynGroups) > 0 {
		r.SetDynamicGroups(dynGroups)
	}

	return r, nil
}

// collectConfiguredFamilies collects every unique AFI/SAFI family string
// declared on static peers and dynamic group templates (AC-36, S22).
func collectConfiguredFamilies(peers []*reactor.PeerSettings, dynGroups []*reactor.DynamicGroupConfig) []string {
	var configured []string
	seen := make(map[string]bool)
	addFrom := func(ps *reactor.PeerSettings) {
		if ps == nil {
			return
		}
		for _, c := range ps.Capabilities {
			if mp, ok := c.(*capability.Multiprotocol); ok {
				id := family.Family{AFI: mp.AFI, SAFI: mp.SAFI}
				fs := id.String()
				// A later startup tier may still hold the registered spelling.
				// Keep the name the peer parser accepted for family auto-load.
				if _, known := ps.PrefixFamilies[fs]; !known {
					for name, parsed := range ps.PrefixFamilies {
						if parsed == id {
							fs = name
							break
						}
					}
				}
				if !seen[fs] {
					seen[fs] = true
					configured = append(configured, fs)
				}
			}
		}
	}
	for _, ps := range peers {
		addFrom(ps)
	}
	for _, dg := range dynGroups {
		if dg != nil {
			addFrom(dg.Settings)
		}
	}
	return configured
}

// chaosRateFromEnv returns ze.bgp.chaos.rate as a float64.
// Falls back to 0.1 (YANG default) when unset or malformed.
func chaosRateFromEnv() float64 {
	const defaultRate = 0.1
	raw := coreenv.Get("ze.bgp.chaos.rate")
	if raw == "" {
		return defaultRate
	}
	v, err := strconv.ParseFloat(raw, 64)
	if err != nil || v < 0 || v > 1 {
		return defaultRate
	}
	return v
}

// createReloadFunc creates a ReloadFunc that parses config files.
// It returns full PeerSettings to ensure reloaded peers are identical to initial load.
// Uses PeersFromConfigTree which resolves templates and extracts routes directly.
//
// Candidates are read before the authority chosen at startup, because
// promotion follows acceptance by the reactor and every plugin.
// CLI selectors retain the optional schemas that accepted the startup file.
//
// It applies nothing, the dynamic groups included: it returns them, and the
// reload's journaled dynamic step installs them (reactor.ReloadFunc). A verify
// or a budget estimate over a candidate therefore changes no dynamic peer.
func createReloadFunc(store storage.Storage, cliPlugins []string) reactor.ReloadFunc {
	return func(configPath string) ([]*reactor.PeerSettings, reactor.Globals, []*reactor.DynamicGroupConfig, error) {
		data, err := storage.ReadReloadConfig(store, configPath)
		if err != nil {
			return nil, reactor.Globals{}, nil, fmt.Errorf("read config %s: %w", configPath, err)
		}

		// Use the daemon loader so hierarchical and set-format candidates take
		// the same path. The web editor stages set commands.
		loaded, err := config.LoadConfig(string(data), configPath, cliPlugins)
		if err != nil {
			return nil, reactor.Globals{}, nil, fmt.Errorf("parse config: %w", err)
		}
		return reloadPeersFromTree(loaded.Tree)
	}
}

// createTreeReloadFunc creates the TreeReloadFunc that ApplyConfigDiff runs
// over the tree the reload coordinator hands it. The
// tree arrives in the ToRunningMap shape (diskConfigLoaders, cmd/ze/hub), so
// it is rebuilt as a config tree and goes through reloadPeersFromTree, the
// pipeline createReloadFunc runs over the file.
//
// It never reads the file: an outer compensation hands ApplyConfigDiff the
// prior tree while the rejected candidate is still staged, and the file route
// answers that candidate (storage.ReadReloadConfig).
func createTreeReloadFunc() reactor.TreeReloadFunc {
	return func(tree map[string]any) ([]*reactor.PeerSettings, reactor.Globals, []*reactor.DynamicGroupConfig, error) {
		rebuilt, err := config.TreeFromPluginMap(tree)
		if err != nil {
			return nil, reactor.Globals{}, nil, fmt.Errorf("rebuild config tree: %w", err)
		}
		return reloadPeersFromTree(rebuilt)
	}
}

func createStaticPeersFromTreeFunc() reactor.StaticPeersFromTreeFunc {
	return func(tree map[string]any) ([]*reactor.PeerSettings, error) {
		rebuilt, err := config.TreeFromPluginMap(tree)
		if err != nil {
			return nil, fmt.Errorf("rebuild config tree: %w", err)
		}
		if rebuilt.GetContainer("bgp") == nil {
			return nil, nil
		}
		parsed, err := peerSettingsFromTree(rebuilt)
		if err != nil {
			return nil, err
		}
		applyPortOverride(parsed.peers)
		return parsed.peers, nil
	}
}

// reloadPeersFromTree is the reload pipeline both loaders share: the peers,
// the global defaults and the dynamic groups of one parsed config tree.
func reloadPeersFromTree(tree *config.Tree) ([]*reactor.PeerSettings, reactor.Globals, []*reactor.DynamicGroupConfig, error) {
	schema, err := config.YANGSchema()
	if err != nil {
		return nil, reactor.Globals{}, nil, fmt.Errorf("YANG schema: %w", err)
	}
	// Prune inactive nodes before ResolveBGPTree so deactivated policy
	// definitions, deactivated address members, and deactivated BGP groups
	// cannot affect dynamic range expansion or peer resolution.
	config.PruneInactive(tree, schema)
	if tree.GetContainer("bgp") == nil {
		return nil, reactor.Globals{}, nil, nil
	}

	resolved, err := ResolveBGPTree(tree)
	if err != nil {
		return nil, reactor.Globals{}, nil, fmt.Errorf("resolve BGP config: %w", err)
	}
	// The global router-id and local AS the reload applies to the reactor
	// (applyGlobalsJournaled, ../reactor/reload_globals.go).
	globals, err := reactor.GlobalsFromTree(resolved)
	if err != nil {
		return nil, reactor.Globals{}, nil, err
	}
	if err := refuseIncompletePeers(schema, resolved); err != nil {
		return nil, reactor.Globals{}, nil, err
	}

	// The builder prunes inactive nodes and resolves the tree, and it returns
	// the dynamic groups from the same walk. The groups are returned even
	// when the config declares none: an empty list is how a removed group's
	// peers are torn down by the reload's dynamic step.
	peers, dynGroups, err := buildPeerPopulations(tree)
	if err != nil {
		return nil, reactor.Globals{}, nil, err
	}

	return peers, globals, dynGroups, nil
}

// treeGlobals returns the global router-id and local AS the `bgp` container
// declares, read by reactor.GlobalsFromTree: the parser the reload path runs
// over its resolved tree (createReloadFunc). The resolved tree's top level is
// the container's own map, so both routes read the same leaves.
//
// A config with no `bgp` container answers the zero Globals: the daemon can
// start without BGP, and 0 is "not configured" to every reader of the two
// fields. The global AS sits at bgp/session/asn/local, the only leaf
// ze-bgp-conf.yang declares for it.
func treeGlobals(tree *config.Tree) (reactor.Globals, error) {
	bgpContainer := tree.GetContainer("bgp")
	if bgpContainer == nil {
		return reactor.Globals{}, nil
	}
	return reactor.GlobalsFromTree(bgpContainer.ToMap())
}
