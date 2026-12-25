// Design: docs/architecture/core-design.md -- BGP plugin registration with ConfigRoots
//
// Package plugin provides the BGP plugin registration for config-driven loading.
// This package imports neither bgp/config, bgp/reactor, nor plugin/server,
// avoiding all import cycles. It accesses the reactor and server through
// interfaces and closures stored in the Coordinator.
//
// The reactor factory it calls at OnConfigure is registered by bgp/config's
// init(); that package is linked from the gated CLI composition root
// cmd/ze/dispatch_bgp.go, NOT from here -- bgp/config's own tests import
// plugin/all, so an import edge from this package back into it is an import
// cycle in test (spec-feature-gate-10-bgp).

package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"slices"
	"sync"

	bfdapi "github.com/ze-software/ze/internal/component/bfd/api"
	"github.com/ze-software/ze/internal/component/bgp/transaction"
	bgpyang "github.com/ze-software/ze/internal/component/bgp/yang"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/process"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/busparticipant"
	"github.com/ze-software/ze/internal/core/bgp/configop"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/capture"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/locatororigin"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	"github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/ze"
)

var (
	errBgpNoPluginServerAvailable    = errors.New("bgp: no plugin server available")
	errBgpServerReactorIsNotA        = errors.New("bgp: server reactor is not a Coordinator")
	errBgpNoReactorFactoryRegistered = errors.New("bgp: no reactor factory registered")
	errBgpNoDistanceKeyResolver      = errors.New("bgp: no routing distance key resolver registered")
	errBgpApplyNoReactorAvailable    = errors.New("bgp apply: no reactor available")
)

var (
	bgpMu       sync.Mutex
	bgpEventBus ze.EventBus
	bgpServer   registry.PluginServerAccessor
)

// pluginNameBGP is the name the BGP daemon registers under, and the owner it
// stamps on the config operations it decomposes (operation.go).
const pluginNameBGP = "bgp"

func bgpDirTags() []rpc.MessageTagDecl {
	return []rpc.MessageTagDecl{{
		Name:   events.TagDirection,
		Values: []string{events.DirectionReceived, events.DirectionSent},
	}}
}

func bgpBusSends() []rpc.MessageSendDecl {
	return []rpc.MessageSendDecl{
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdate, Tags: bgpDirTags()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdateFiltered, Tags: bgpDirTags()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdatePrePolicyOut, Tags: bgpDirTags()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventOpen, Tags: bgpDirTags()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventNotification, Tags: bgpDirTags()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventKeepalive, Tags: bgpDirTags()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventRefresh, Tags: bgpDirTags()},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventState},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventNegotiated},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventEOR},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventCongested},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventResumed},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventListenerReady},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventUpdateNotification},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventConnected},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventFSM},
		{Message: bgpevents.Namespace + ":" + bgpevents.EventSignal},
		{Message: locatororigin.Namespace + ":" + locatororigin.EventSnapshotRequest},
	}
}

func bgpBusReceives() []rpc.MessageReceiveDecl {
	return []rpc.MessageReceiveDecl{
		{Message: bgpevents.Namespace + ":" + bgpevents.SendUpdate},
		{Message: bgpevents.Namespace + ":" + bgpevents.SendRefresh},
		{Message: bgpevents.Namespace + ":" + bgpevents.SendRaw},
		{Message: locatororigin.Namespace + ":" + locatororigin.EventSnapshot},
		// A filter plugin tells the reactor an export definition changed
		// (reactor_filter_events.go).
		{Message: bgpevents.Namespace + ":" + bgpevents.EventFilterDefinitionChanged},
		// A filter plugin tells the reactor a waiting peer may start
		// (reactor_filter_events.go).
		{Message: bgpevents.Namespace + ":" + bgpevents.EventPeerReadinessChanged},
	}
}

func init() {
	// Register BGP engine logging subsystems at init() under the ze_bgp build
	// gate so catalog validation, completion, and `show log levels` know every
	// BGP subsystem before lazy loggers fire.
	slogutil.RegisterSubsystem("bgp", "BGP protocol event loop and peer management")
	slogutil.RegisterSubsystem("bgp.cache", "BGP UPDATE cache gap-based eviction")
	slogutil.RegisterSubsystem("bgp.capture", "BGP protocol event capture and replay")
	slogutil.RegisterSubsystem("bgp.config", "BGP configuration parsing and loading")
	slogutil.RegisterSubsystem("bgp.filter", "BGP route filtering and policy statements")
	slogutil.RegisterSubsystem("bgp.forward", "BGP per-peer forward worker pool")
	slogutil.RegisterSubsystem("bgp.gr", "BGP graceful restart marker handling")
	slogutil.RegisterSubsystem("bgp.peer", "BGP peer lifecycle and FSM transitions")
	slogutil.RegisterSubsystem("bgp.plugin", "BGP plugin lifecycle coordinator")
	slogutil.RegisterSubsystem("bgp.routes", "BGP route processing and announcements")
	slogutil.RegisterSubsystem("bgp.server", "BGP TCP server and connection handling")
	slogutil.RegisterSubsystem("bgp.session", "BGP session wire protocol handling")
	slogutil.RegisterSubsystem("chaos", "Chaos fault injection orchestration")

	// The "bgp import" and "bgp export" filter attachments are declared by
	// internal/component/bgp/config/register.go, beside the check that reads
	// them (validateChainNames).

	// The `bgp` health row is registered by the reactor, which raises the
	// three session codes it reads (reactor/register_diagnostic.go).

	_ = events.RegisterNamespace(bgpevents.Namespace,
		bgpevents.EventUpdate, bgpevents.EventUpdateFiltered, bgpevents.EventUpdatePrePolicyOut,
		bgpevents.EventOpen, bgpevents.EventNotification,
		bgpevents.EventKeepalive, bgpevents.EventRefresh, bgpevents.EventState,
		bgpevents.EventNegotiated, bgpevents.EventEOR, bgpevents.EventCongested,
		bgpevents.EventResumed, bgpevents.EventRPKI, bgpevents.EventListenerReady,
		bgpevents.EventUpdateNotification, bgpevents.EventConnected, bgpevents.EventFSM,
		bgpevents.EventSignal, bgpevents.SendRaw, bgpevents.EventFilterDefinitionChanged,
		bgpevents.EventPeerReadinessChanged,
	)

	dirTag := events.DirectionTagDef()
	for _, msg := range []string{
		bgpevents.EventUpdate,
		bgpevents.EventRefresh,
		bgpevents.EventOpen,
		bgpevents.EventNotification,
		bgpevents.EventKeepalive,
		bgpevents.EventUpdateFiltered,
		bgpevents.EventUpdatePrePolicyOut,
		bgpevents.EventRPKI,
	} {
		if err := events.RegisterMessage(bgpevents.Namespace, msg, dirTag); err != nil {
			panic("BUG: bgp: register message " + msg + ": " + err.Error())
		}
	}
	for _, msg := range []string{
		bgpevents.EventState,
		bgpevents.EventNegotiated,
		bgpevents.EventEOR,
		bgpevents.EventCongested,
		bgpevents.EventResumed,
		bgpevents.EventListenerReady,
		bgpevents.EventUpdateNotification,
		bgpevents.EventConnected,
		bgpevents.EventFSM,
		bgpevents.EventSignal,
		bgpevents.SendRaw,
		// Tagless: a filter plugin names refs, not a peer or a direction.
		bgpevents.EventFilterDefinitionChanged,
		bgpevents.EventPeerReadinessChanged,
	} {
		if err := events.RegisterMessage(bgpevents.Namespace, msg); err != nil {
			panic("BUG: bgp: register message " + msg + ": " + err.Error())
		}
	}

	reg := registry.Registration{
		Name:             pluginNameBGP,
		Description:      "BGP routing daemon",
		Features:         "yang",
		YANG:             bgpyang.ZeBGPConf,
		ConfigRoots:      []string{configRootBGP},
		ParticipantNodes: busparticipant.Peers(),
		Sends:            bgpBusSends(),
		Receives:         bgpBusReceives(),
		// A peer's `connection bfd { profile ... }` names a profile under the
		// bfd root, so commit hands BGP the candidate bfd section to check it
		// against (reactor.VerifyPeerBFDProfiles). Dynamic group ranges and
		// blackhole prefixes also resolve address groups under the policy root.
		// A read never auto-loads BGP.
		ConfigReads: []string{bfdapi.ConfigRoot, policy.RootName},
		// Protect global bgp/blackhole without setting HoldsBoot on the whole
		// bgp root so VPP startup pruning of kernel-only bgp/.../connection/ttl
		// continues to work.
		BootHoldRoots: []string{"bgp/blackhole"},
		// policy is a hard dependency of every protocol with a filter attachment:
		// the filter instances its chains name live under the policy root.
		Dependencies: []string{policy.PluginName},
		// A selected interface provider completes its startup handshake first.
		// Synchronous kernel apply creates our listener's devices and addresses;
		// deferred VPP work is not settled by this edge. BGP-only boot is unchanged.
		//
		// A selected firewall plugin completes its handshake first too. Configure
		// publishes the GTSM filter before it opens the listeners, and
		// firewall.ApplyAll would load the OS default backend while the
		// configured one is not chosen yet. The same edge makes BGP stop before
		// the firewall removes Ze's tables, so no publication follows that.
		StartAfter:         []string{"interface", "firewall"},
		RoutingDistance:    registry.RoutingDistanceDecl{ResolveKey: resolveBGPDistanceKey},
		FatalOnConfigError: true,
		RunEngine:          runBGPEngine,
		ConfigureEngineLogger: func(loggerName string) {
			_ = loggerName // BGP uses its own lazy loggers
		},
		ConfigureEventBus: func(eb ze.EventBus) {
			bgpMu.Lock()
			bgpEventBus = eb
			bgpMu.Unlock()
		},
		ConfigurePluginServer: func(server registry.PluginServerAccessor) {
			bgpMu.Lock()
			bgpServer = server
			bgpMu.Unlock()
			server.SetCommitManager(transaction.NewCommitManager())
		},
		// The engine is the reactor and the plugin server of the daemon itself
		// (ConfigurePluginServer above).
		RunsInProcessOnly: true,
	}
	if err := registry.Register(reg); err != nil {
		panic("BUG: bgp: registration failed: " + err.Error())
	}
	if err := config.RegisterServiceBlock("bgp/peer[*]", "BGP peer"); err != nil {
		panic("BUG: bgp: peer service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock("bgp/group[*]", "BGP group"); err != nil {
		panic("BUG: bgp: group service block registration: " + err.Error())
	}
	if err := config.RegisterServiceBlock("bgp/group[*]/peer[*]", "BGP group peer"); err != nil {
		panic("BUG: bgp: group peer service block registration: " + err.Error())
	}
}

// parseBGPSection answers the tree the reactor parsers read from a delivered
// bgp section. It is the ONE parser of that shape: the config verify
// (OnConfigVerify below) and the operation decomposer (decomposeBGPOperations)
// both receive a section the server built with config.ExtractConfigSubtree,
// which wraps the contents in the root key, so the data is {"bgp": {...}}.
// Handed the wrapper, PeersFromTree finds no `peer` key and answers no peers,
// so every check over the peers passes.
//
// "{}" is a deleted or absent root (marshalOperationRoot and the reload
// delivery both write it), which is an empty tree. Every other shape is
// refused, never read as empty: an empty tree reaches the peer reconcile as
// "no peers" and removes every peer, so a non-empty object without the bgp
// key, a bgp value that is not an object, and a JSON null are errors.
func parseBGPSection(data string) (map[string]any, error) {
	var section map[string]any
	if err := json.Unmarshal([]byte(data), &section); err != nil {
		return nil, fmt.Errorf("bgp section: unmarshal: %w", err)
	}
	if section == nil {
		return nil, errors.New("bgp section: null is not an object")
	}
	inner, present := section[configRootBGP]
	if !present {
		if len(section) == 0 {
			return map[string]any{}, nil
		}
		return nil, fmt.Errorf("bgp section: the delivered object has no bgp key (%d other keys)", len(section))
	}
	bgpTree, ok := inner.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("bgp section: the bgp value holds %T, not an object", inner)
	}
	return bgpTree, nil
}

// parseBGPPolicyLookup decodes the delivered policy section from one
// transaction's sections. It distinguishes three states so a missing policy
// delivery can never silently turn into an empty policy root:
//   - no policy section in sections -> zero Lookup{} (Delivered() == false),
//     which refuses any @group reference as undelivered;
//   - a delivered "{}" policy section (the policy root removed or empty) ->
//     empty delivered Lookup (Delivered() == true), which refuses @group as an
//     unknown address group;
//   - a delivered {"policy": {...}} section -> Lookup over those definitions.
func parseBGPPolicyLookup(sections []sdk.ConfigSection) (policygroup.Lookup, error) {
	for _, s := range sections {
		if s.Root != policy.RootName {
			continue
		}
		var section map[string]any
		if err := json.Unmarshal([]byte(s.Data), &section); err != nil {
			return policygroup.Lookup{}, fmt.Errorf("policy section: unmarshal: %w", err)
		}
		if section == nil {
			return policygroup.Lookup{}, errors.New("policy section: null is not an object")
		}
		inner, present := section[policy.RootName]
		if !present {
			if len(section) == 0 {
				return policygroup.FromSection(map[string]any{}), nil
			}
			return policygroup.Lookup{}, fmt.Errorf("policy section: the delivered object has no policy key (%d other keys)", len(section))
		}
		policyMap, ok := inner.(map[string]any)
		if !ok {
			return policygroup.Lookup{}, fmt.Errorf("policy section: the policy value holds %T, not an object", inner)
		}
		return policygroup.FromSection(policyMap), nil
	}
	return policygroup.Lookup{}, nil
}

// verifyBGPDynamicGroupRanges validates every dynamic group's remote range
// leaf-list in bgpTree against the candidate policy lookup, using the shared
// config.BGPRemoteRanges reader.
func verifyBGPDynamicGroupRanges(bgpTree map[string]any, groups policygroup.Lookup) error {
	raw, present := bgpTree["group"]
	// refuse-by-default: guards runBGPEngine -- a bgp section with no group container has no dynamic groups to verify.
	if !present {
		return nil
	}
	rawGroups, ok := raw.(map[string]any)
	if !ok {
		return errors.New("bgp/group is not a container")
	}
	names := make([]string, 0, len(rawGroups))
	for name := range rawGroups {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, groupName := range names {
		group, isMap := rawGroups[groupName].(map[string]any)
		if !isMap {
			continue
		}
		if !config.IsDynamicBGPGroup(group) {
			continue
		}
		remote, ok := config.BGPRemote(group)
		if !ok {
			return fmt.Errorf("bgp/group %s: missing connection/remote block", groupName)
		}
		rangeRes, err := config.BGPRemoteRanges(groupName, remote, groups)
		if err != nil {
			return fmt.Errorf("bgp/group %s: %w", groupName, err)
		}
		if !rangeRes.Present {
			return fmt.Errorf("bgp/group %s: ip dynamic requires at least one range", groupName)
		}
		if len(rangeRes.Ranges) == 0 && !rangeRes.Dormant() {
			return fmt.Errorf("bgp/group %s: ip dynamic requires at least one valid range", groupName)
		}
	}
	return nil
}

// verifyStartupPeerBFDProfiles runs the commit's peer bfd-profile check
// (BGPReactorHandle.VerifyPeerBFDProfiles) over the startup delivery: the bgp
// section and the bfd section this plugin reads (registry ConfigReads). A
// startup delivery without a bgp section has no peer to check.
func verifyStartupPeerBFDProfiles(h registry.BGPReactorHandle, sections []sdk.ConfigSection) error {
	var bfdData string
	for _, s := range sections {
		if s.Root == bfdapi.ConfigRoot {
			bfdData = s.Data
		}
	}
	for _, s := range sections {
		if s.Root != configRootBGP {
			continue
		}
		bgpTree, err := parseBGPSection(s.Data)
		if err != nil {
			return fmt.Errorf("bgp configure: %w", err)
		}
		if err := h.VerifyPeerBFDProfiles(bgpTree, bfdData); err != nil {
			return fmt.Errorf("bgp configure: %w", err)
		}
	}
	return nil
}

// runBGPEngine is the engine-mode entry point for the BGP plugin.
func runBGPEngine(conn net.Conn) (result int) {
	log := slogutil.Logger("bgp.plugin")
	log.Debug("bgp plugin starting")

	p := sdk.NewWithConn(pluginNameBGP, conn)
	defer func() { _ = p.Close() }()

	var bgpReactor registry.BGPReactorHandle
	initialPeers := &initialPeerConfig{}
	var reactorMu sync.RWMutex
	var attachedCoord registry.CoordinatorAccessor
	var attachment any
	defer func() {
		// Cleanup also runs when Stage 2 or a later startup stage refuses.
		// An attachment MUST survive Stop and Wait, then detach by its exact identity.
		// Only a successfully attached owner installed the insertion listener.
		if attachment != nil {
			registry.SetPeerDeclarationsChanged(nil)
		}
		if bgpReactor != nil {
			bgpReactor.Stop()
			if err := bgpReactor.Wait(context.Background()); err != nil {
				log.Error("bgp reactor cleanup failed", "code", process.CodeDoctorPluginStopCleanupLate, "error", err)
				result = 1
			}
			withdrawStoppedKernelState(bgpReactor)
		}
		if attachment != nil {
			if err := attachedCoord.DetachReactor(attachment); err != nil {
				log.Error("bgp reactor detachment failed", "code", process.CodeDoctorPluginStopCleanupLate, "error", err)
				result = 1
			}
		}
	}()

	var activeTreeMu sync.RWMutex
	var activeTree map[string]any

	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		bgpMu.Lock()
		server := bgpServer
		bgpMu.Unlock()

		if server == nil {
			return errBgpNoPluginServerAvailable
		}

		coord, ok := server.ReactorAny().(registry.CoordinatorAccessor)
		if !ok {
			return errBgpServerReactorIsNotA
		}

		// Create reactor using the factory registered by bgp/config.
		factoryFn := registry.GetReactorFactory()
		if factoryFn == nil {
			return errBgpNoReactorFactoryRegistered
		}

		selected, err := server.ConfigurationFor(conn)
		if err != nil {
			return fmt.Errorf("bgp: select Configure authority: %w", err)
		}
		createdReactor, err := factoryFn(coord, selected)
		if err != nil {
			return fmt.Errorf("bgp: create reactor: %w", err)
		}
		reactorMu.Lock()
		bgpReactor = createdReactor
		initialPeers = &initialPeerConfig{}
		reactorMu.Unlock()
		if initialBGP, ok := selected[configRootBGP].(map[string]any); ok {
			activeTreeMu.Lock()
			activeTree = initialBGP
			activeTreeMu.Unlock()
		}

		// The startup config gets the bfd-profile check a commit gets, before
		// anything starts: a peer naming an undefined profile cannot boot,
		// rather than boot and then have every later commit that reaches bgp
		// (a bfd-only edit included, bfd being a root bgp reads) refused for a
		// profile the commit never touched.
		if err := verifyStartupPeerBFDProfiles(bgpReactor, sections); err != nil {
			return err
		}

		// Wire reactor to hub-owned infrastructure.
		bgpMu.Lock()
		eb := bgpEventBus
		bgpMu.Unlock()

		if eb != nil {
			bgpReactor.SetEventBusAny(eb)
		}

		// Pass plugin server to reactor for EventDispatcher wiring.
		if serverAny := registry.GetPluginServer(); serverAny != nil {
			bgpReactor.SetPluginServerAny(serverAny)
		}

		// Update server with BGP-specific auto-load config.
		families := bgpReactor.ConfiguredAutoLoad()
		server.UpdateProtocolConfig(families)

		// Register reactor with coordinator for ReactorLifecycle delegation.
		// A successful attachment MUST retain this identity through Stop and Wait
		// so deferred cleanup can detach only the lifetime this owner installed.
		owner := bgpReactor.ReactorLifecycleAdapter()
		if restore, ok := server.(interface{ JoinRestoreImports(any) error }); ok {
			if err := restore.JoinRestoreImports(owner); err != nil {
				return fmt.Errorf("bgp: join configuration restore admission: %w", err)
			}
		}
		if err := coord.AttachReactor(owner); err != nil {
			return fmt.Errorf("bgp: register reactor: %w", err)
		}
		attachedCoord, attachment = coord, owner

		// Start reactor (listeners, wiring). Peers are deferred: the externalServer
		// flag skips peer startup in StartWithContext to avoid validate-open
		// callbacks arriving before tier 1+ plugins complete their handshake.
		// The listeners do open here, and a peer they or AddPeer create in
		// that window is held too, until StartPeers (Reactor.peersStarted).
		if err := bgpReactor.StartWithContext(context.Background()); err != nil {
			return fmt.Errorf("bgp: start reactor: %w", err)
		}
		log.Info("bgp reactor started (peers deferred)")

		// A plugin that respawns with different peer declarations, or that
		// a reload stops, changes the members its insertions place, and only a
		// rebuild of the running config moves them on the peers. The plugin
		// server calls this holding its config transaction lock
		// (registry.SetPeerDeclarationsChanged).
		registry.SetPeerDeclarationsChanged(func() error {
			return bgpReactor.RebuildRunningPeers()
		})

		return nil
	})

	// Activate BGP peers when the hub dispatches Stage 3 routing-activate
	// in administrative-distance order (after management services and all
	// lower-distance routing protocols have applied).
	p.OnRoutingActivate(func(_ context.Context) error {
		reactorMu.RLock()
		r := bgpReactor
		peers := initialPeers
		reactorMu.RUnlock()
		if r == nil {
			return errBgpApplyNoReactorAvailable
		}
		// A third-party plugin's filter insertions arrive at its Stage 1,
		// and a compiled-in plugin's apply only once it runs, which may be
		// after the peers were built from the config, so the peers are
		// rebuilt once before they start (spec-filter-wire-6-stage-filters
		// A-12). A config whose filter list names, moves or deactivates a
		// required insertion is refused here, and the error is the
		// daemon's startup error: ze exits with the refusal `ze config
		// validate` prints for the same config, never runs on with no
		// peer started.
		// Runtime dissemination declarations require this gate even when
		// no plugin inserts filters. A reload's auto-load uses its candidate
		// later, in ApplyConfigDiff; applying its declaration to the old map
		// here could refuse grants that the same candidate completes.
		if rebuildErr := peers.resolve(r.RebuildRunningPeers); rebuildErr != nil {
			return rebuildErr
		}
		// The daemon keeps running when StartPeers refuses (a configured
		// family with no decoder): each held peer is named in an error
		// log (docs/architecture/api/process-protocol.md).
		// refuse-by-default: guards runBGPEngine -- held peers remain down with a doctor warning rather than crashing the daemon.
		if peerErr := r.StartPeers(); peerErr != nil {
			log.Error("bgp: start peers failed", "code", configop.CodeDoctorBGPPeersNotStarted, "fix", "ze show doctor", "error", peerErr)
			return nil
		}
		return nil
	})

	// Transaction protocol: verify, apply with journal, rollback.
	var pendingTree map[string]any
	var activeJournal *sdk.Journal
	operationJournals := make(map[string]*bgpOperationJournal)
	var operationMu sync.Mutex

	p.OnConfigVerifyWithContext(func(sections []sdk.ConfigSection, origin *rpc.VerifyOrigin) ([]rpc.VerifyWarning, error) {
		var bfdData string
		for _, s := range sections {
			if s.Root == bfdapi.ConfigRoot {
				bfdData = s.Data
			}
		}
		policyLookup, err := parseBGPPolicyLookup(sections)
		if err != nil {
			return nil, wrapBGPVerifyErr(err)
		}
		activeTreeMu.RLock()
		runningTree := activeTree
		activeTreeMu.RUnlock()
		var warnings []rpc.VerifyWarning
		for _, s := range sections {
			if s.Root != configRootBGP {
				continue
			}
			bgpTree, err := parseBGPSection(s.Data)
			if err != nil {
				return nil, wrapBGPVerifyErr(err)
			}
			if err := verifyBGPDrainOnShutdown(bgpTree); err != nil {
				return nil, wrapBGPVerifyErr(err)
			}
			if err := verifyBGPDynamicGroupRanges(bgpTree, policyLookup); err != nil {
				return nil, wrapBGPVerifyErr(err)
			}
			// Validate via reactor (checks peer field constraints).
			if bgpReactor != nil {
				if _, err := bgpReactor.PeerDiffCount(bgpTree); err != nil {
					return nil, wrapBGPVerifyErr(err)
				}
				if err := bgpReactor.VerifyPeerBFDProfiles(bgpTree, bfdData); err != nil {
					return nil, wrapBGPVerifyErr(err)
				}
			}
			warnings = append(warnings, checkBGPRiskWarnings(runningTree, bgpTree, origin)...)
			pendingTree = bgpTree
		}
		return warnings, nil
	})

	p.OnConfigApply(func(_ []sdk.ConfigDiffSection) error {
		tree := pendingTree
		pendingTree = nil
		if tree == nil {
			return nil
		}
		if bgpReactor == nil {
			return errBgpApplyNoReactorAvailable
		}
		j := sdk.NewJournal()
		if err := bgpReactor.ReconcilePeersWithJournal(tree, j); err != nil {
			if rollbackErrs := j.Rollback(); len(rollbackErrs) > 0 {
				recordBGPRollbackFailure(bgpReactor)
				log.Error("bgp apply: rollback errors", "code", configop.CodeDoctorBGPConfigNotInEffect, "fix", "ze show config diff", "count", len(rollbackErrs))
			}
			completeBGPExportReconcileSection(bgpReactor, false)
			return fmt.Errorf("bgp apply: %w", err)
		}
		activeTreeMu.Lock()
		activeTree = tree
		activeTreeMu.Unlock()
		activeJournal = j
		log.Info("bgp config applied via transaction")
		return nil
	})

	p.OnConfigRollback(func(_ string) error {
		pendingTree = nil
		j := activeJournal
		activeJournal = nil
		completeBGPExportReconcileSection(bgpReactor, false)
		if j == nil {
			return nil
		}
		if errs := j.Rollback(); len(errs) > 0 {
			recordBGPRollbackFailure(bgpReactor)
			return fmt.Errorf("bgp rollback: %d errors", len(errs))
		}
		log.Info("bgp config rolled back")
		return nil
	})

	p.OnConfigCommitted(func(_ string) error {
		activeJournal = nil
		completeBGPExportReconcileSection(bgpReactor, true)
		return nil
	})

	p.OnConfigOperationDecompose(func(input sdk.ConfigOperationDecomposeInput) (*sdk.ConfigOperationDecomposeOutput, error) {
		return decomposeBGPOperationInput(context.Background(), input)
	})

	p.OnConfigOperationVerify(func(input sdk.ConfigOperationVerifyInput) error {
		captureBGPConfigEvent(bgpReactor, capture.OpVerify, input.TransactionID, &input.Operation)
		return verifyBGPOperation(input.TransactionID, &input.Operation, bgpReactor)
	})

	p.OnConfigOperationApply(func(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) {
		captureBGPConfigEvent(bgpReactor, captureOperationPhase(input.Operation.Type), input.TransactionID, &input.Operation)
		j := newBGPOperationJournal(input.TransactionID, input.DeadlineMS)
		j.rollbackOwner = bgpReactor
		out, err := applyBGPOperation(&input.Operation, bgpReactor, j)
		if err != nil {
			return nil, errors.Join(err, errors.Join(j.Rollback()...))
		}
		operationMu.Lock()
		operationJournals[operationJournalKey(input.TransactionID, input.Operation.ID)] = j
		operationMu.Unlock()
		return out, nil
	})

	p.OnConfigOperationRollback(func(input sdk.ConfigOperationRollbackInput) error {
		captureBGPConfigEvent(bgpReactor, capture.OpRollback, input.TransactionID, input.Operations)
		operationMu.Lock()
		defer operationMu.Unlock()
		var result error
		for i := range input.Operations {
			op := &input.Operations[i]
			key := operationJournalKey(input.TransactionID, op.ID)
			j := operationJournals[key]
			delete(operationJournals, key)
			if j == nil {
				continue
			}
			if errs := j.Rollback(); len(errs) > 0 {
				result = errors.Join(result, fmt.Errorf("bgp operation rollback %s: %w", op.ID, errors.Join(errs...)))
			}
		}
		return result
	})

	p.OnConfigOperationCommit(func(input sdk.ConfigOperationCommitInput) error {
		if pendingTree != nil {
			activeTreeMu.Lock()
			activeTree = pendingTree
			activeTreeMu.Unlock()
		}
		pendingTree = nil
		if err := handleBGPOperationCommit(input.TransactionID, bgpReactor); err != nil {
			return err
		}
		log.Info("bgp config operation journal committed")
		return nil
	})

	p.OnConfigComplete(func(ctx context.Context, input sdk.ConfigCompleteInput) error {
		operationMu.Lock()
		defer operationMu.Unlock()
		var complete func(context.Context, string, bool) error
		if bgpReactor != nil {
			complete = func(ctx context.Context, txID string, accepted bool) error {
				return completeBGPSourcePolicy(ctx, txID, accepted, bgpReactor)
			}
		}
		return completeBGPTransaction(ctx, input.TransactionID, input.Accepted, operationJournals, complete)
	})

	p.OnDrain(func(ctx context.Context, input rpc.DrainInput) error {
		reactorMu.RLock()
		h := bgpReactor
		reactorMu.RUnlock()
		return handleBGPDrain(ctx, input, h)
	})

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	if err := p.Run(ctx, &sdk.Registration{
		WantsConfig:      []string{configRootBGP},
		ParticipantNodes: busparticipant.Peers(),
		Sends:            bgpBusSends(),
		Receives:         bgpBusReceives(),
		ConfigOperations: []sdk.ConfigOperationDecl{{
			Root:      configRootBGP,
			Decompose: true,
			Operations: []sdk.ConfigOperationType{
				configop.AddPeer,
				configop.RemovePeer,
				configop.ModifyPeer,
				configop.ReconcilePeers,
			},
		}},
		VerifyBudget: 5,
		ApplyBudget:  30,
		DrainBudget:  bgpDrainBudgetSeconds,
	}); err != nil {
		log.Error("bgp plugin failed", "error", err)
		return 1
	}

	return 0
}

// resolveBGPDistanceKey delegates to the distance-key resolver registered by
// internal/component/bgp/config's init(), keeping bgp/plugin free of a bgp/config
// import cycle.
func resolveBGPDistanceKey(tree map[string]any) (string, error) {
	resolver := registry.GetRoutingDistanceResolver(pluginNameBGP)
	if resolver == nil {
		return "", errBgpNoDistanceKeyResolver
	}
	return resolver(tree)
}

// recordBGPRollbackFailure publishes the verdict at the journal owner. The
// reactor has no access to a completed rollback's errors after the callback.
func recordBGPRollbackFailure(handle registry.BGPReactorHandle) {
	if recorder, ok := handle.(interface{ RecordRollbackFailure() }); ok {
		recorder.RecordRollbackFailure()
	}
}

// withdrawStoppedKernelState takes back what the peers of a stopped reactor hold
// in the kernel beyond their sockets: the GTSM host routes and rules. Every stop
// of `bgp` in a daemon that keeps running owes it: a reload that removes it, one
// that fails before `bgp` runs, and a restart of the plugin. The engine is told
// of the first alone, so the question goes to the plugin server. A stop of the
// daemon leaves them to the next start, and closes the publications: the firewall
// plugin stops after `bgp` and removes the rules, and a command that outlived the
// stop would write them again.
func withdrawStoppedKernelState(handle registry.BGPReactorHandle) {
	if registry.DaemonStopping() {
		if holder, ok := handle.(interface{ CloseGTSMPublications() }); ok {
			holder.CloseGTSMPublications()
		}
		return
	}
	if holder, ok := handle.(interface{ WithdrawGTSMKernelState() }); ok {
		holder.WithdrawGTSMKernelState()
	}
}

// wrapBGPVerifyErr passes an operator error from BGP config verification
// through unchanged and wraps any plain validation error as an opererr.Error.
func wrapBGPVerifyErr(err error) *opererr.Error {
	if opErr, ok := errors.AsType[*opererr.Error](err); ok {
		return opErr
	}
	return opererr.Wrap(err, "BGP configuration verification failed",
		"The candidate BGP configuration could not be validated.",
		"show configuration bgp")
}
