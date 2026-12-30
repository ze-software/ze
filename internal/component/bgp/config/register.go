// Design: docs/architecture/config/syntax.md -- BGP config registration hooks

package bgpconfig

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/grmarker"
	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/bgp/retainedroutes"
	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/config/storage"
	configyang "github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/bgp/busparticipant"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/rib/locrib"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// attachmentOwnerBGP is the registration name of the BGP daemon plugin
// (pluginNameBGP in internal/component/bgp/plugin/register.go), whose config
// holds the peer chains. policy's attachment-owner test refuses an owner that
// is not a registered plugin depending on policy, so the two cannot drift.
const attachmentOwnerBGP = "bgp"

// attachmentImportBGP names the BGP import policy attachment.
const attachmentImportBGP = "bgp import"

// The config path elements init spells its retired-leaf and misplaced-block
// paths with: the bgp root, its group and peer lists, and the bus, rib and
// session blocks a peer's config may hold.
const (
	configRootBGP      = "bgp"
	configListGroup    = "group"
	configListPeer     = "peer"
	configBlockBus     = "bus"
	configBlockRIB     = "rib"
	configBlockSession = "session"
)

// reportSourceBGP is the source BGP raises its report-bus issues under, and
// the one collectPrefixWarnings reads back.
const reportSourceBGP = "bgp"

// directionImport and directionExport name the two BGP policy chain directions.
const (
	directionImport = "import"
	directionExport = "export"
)

func init() {
	for _, node := range busparticipant.Peers() {
		configyang.RegisterBusParticipantTarget(node.SchemaPath)
	}

	// The filter attachment points a BGP peer's config holds, with the route
	// fields their routes carry and a filter there may set (the route field
	// vocabulary, internal/component/policy/fields.go). They are declared here,
	// in the package whose validateChainNames checks a chain against them, so
	// every binary that links the check links the declaration too. A BGP route
	// carries every field the BGP view reads, the session facts included, so
	// the carried set is the view's reader registry (policyview.Fields) and
	// never a second list (spec-filter-wire-6-stage-filters D-9). Both sets
	// are derived when a chain is checked, not here: a field an owner this
	// package does not import registers from its own init(), which may run
	// after this one. metric is not carried: BGP names that fact med, one
	// name per fact, and the synonym makes a chain reading metric here name
	// med in its refusal. The settable set is the fields the chain's sets
	// write (policychain.SettableFields), for the same reason.
	// Each attachment's chains sit at `bgp ... filter <direction> filters`,
	// global, group and peer alike. The editor completes a chain, and commit
	// judges it, with the check a peer's chain passes at load.
	// A filter at bgp import may also set the route metadata fields
	// (policyview.MetadataFields): the ingress pass's map is one per received
	// UPDATE, so a set reaches later steps and the received event. An export
	// rail reads the received route's map, which every destination shares,
	// so no export filter sets one. Both attachments let a filter set the
	// attribute numbers their owners registered (policyview.AttributeNumber,
	// otc by bgp-role); the chain lets only the owner's filters do so.
	settableAt := map[string]func() []policy.Field{
		attachmentImportBGP: importSettable,
		attachmentExport:    exportSettable,
	}
	for _, attachment := range []string{attachmentImportBGP, attachmentExport} {
		policy.MustRegisterDerivedAttachment(attachmentOwnerBGP, attachment, policyview.Fields, settableAt[attachment])
		policy.MustRegisterFieldSynonym(attachment, policy.FieldMetric, policy.FieldMED)
		direction := strings.TrimPrefix(attachment, attachmentOwnerBGP+" ")
		policy.MustRegisterChainLeaf(attachmentOwnerBGP, direction, attachment, func(reg *policy.Registry, member, context string) error {
			// The editor cannot tell a dynamic group's chain from a peer's
			// here; the load judges a templated member against its owner.
			// Read-only: editor completion and candidate checks must never leak
			// pending references into daemon startup Stage 1 state.
			return nameChainPath(validateChainNamesCollected(reg, []policy.Ref{{Name: member}}, true, attachment, context, nil), context)
		})
		policy.MustRegisterChainNames(attachmentOwnerBGP, direction, defaultFilterPlugins)
	}
	policy.MustRegisterChainBuiltins(
		attachmentOwnerBGP,
		directionExport,
		policychain.BuiltinNextHopSelf,
		policychain.BuiltinNextHopUnchanged,
		policychain.BuiltinNextHopAuto,
	)
	for _, path := range [][]string{
		{configRootBGP, configBlockSession},
		{configRootBGP, configListGroup, configBlockSession},
		{configRootBGP, configListPeer, configBlockSession},
		{configRootBGP, configListGroup, configListPeer, configBlockSession},
	} {
		zeconfig.MustRegisterRetiredLeaf(path, "next-hop", nil,
			"export policy (filter { export { filters [ next-hop:self | next-hop:unchanged ]; } } or policy { statement <name> { rule <name> { set { next-hop ...; } action ...; } } })")
	}
	const ribMisplacedHint = "bus { participant <path> { rib { to disable; } } }"
	for _, path := range [][]string{
		{configRootBGP, configListPeer, configBlockBus},
		{configRootBGP, configListGroup, configBlockBus},
		{configRootBGP, configListGroup, configListPeer, configBlockBus},
	} {
		zeconfig.MustRegisterMisplacedBlock(path, configBlockRIB, ribMisplacedHint)
	}
	for _, path := range [][]string{
		{configRootBGP, configBlockRIB},
		{configRootBGP, configListPeer, configBlockRIB},
		{configRootBGP, configListGroup, configBlockRIB},
		{configRootBGP, configListGroup, configListPeer, configBlockRIB},
	} {
		zeconfig.MustRegisterMisplacedBlock(path, "to", ribMisplacedHint)
		zeconfig.MustRegisterMisplacedBlock(path, "from", ribMisplacedHint)
	}

	if err := zeconfig.RegisterTreeValidator("bgp-filter-policy", validateFilterPolicies); err != nil {
		panic("BUG: BGP filter policy validator registration failed: " + err.Error())
	}
	if err := zeconfig.RegisterTreeValidator("bgp-network-instance", validateInstanceBGPBlocks); err != nil {
		panic("BUG: BGP network-instance validator registration failed: " + err.Error())
	}
	if err := zeconfig.RegisterTreeValidator("bgp-vpp-cross-connect", validateBGPVPPCrossConnect); err != nil {
		panic("BUG: BGP VPP cross-connect validator registration failed: " + err.Error())
	}
	zeconfig.RegisterBusSecondaryPathResolver(zeconfig.BusSecondaryPathResolver{
		Prefix:  bgpSecondaryIPPrefix,
		Resolve: resolveBGPSecondaryIPPath,
	})
	zeconfig.RegisterBusRequirementValidator("bgp-features", validateBGPBusRequirements)
	zeconfig.RegisterImpliedFilterProvider(attachmentOwnerBGP, collectBGPImpliedFilters)
	registry.RegisterReactorFactory(createReactorFromCoordinator)
	registry.RegisterRoutingDistanceResolver(attachmentOwnerBGP, ResolveBGPDistanceKey)

	// Fill the always-on infra seams (internal/component/config/infra) so
	// `ze config dump|diff|validate` and the daemon reboot path reach BGP
	// behavior without importing this package. With ze_bgp off these stay
	// nil and every caller takes its no-BGP branch.
	infra.SetBGPTreeResolver(resolveBGPTreeForInfra)
	infra.SetBGPPeerValidator(validatePeersFromTree)
	infra.SetBGPPolicyValidator(policyAbsencesFromTree)
	infra.SetBGPPeerSummarizer(peerSummariesFromTree)
	infra.SetGRMarkerHooks(infra.GRMarkerHooks{Reserve: reserveGRMarker, Prepare: prepareGRMarker})

	// A peer that asks for BFD strict mode in a configuration with no BFD
	// engine never establishes at all, and nothing on its own surface says why.
	// bfd_strict_doctor.go reports that arrangement before the daemon starts.
	for _, meta := range bfdStrictDiagnosticCodes {
		_ = diagnostic.Register(meta)
	}
	if err := diagnostic.RegisterDoctorCheck(bfdStrictDoctorCheck); err != nil {
		doctorRegistrationFailed("bfd strict", err)
	}

	// A filter chain naming a policy nothing defines leaves the peer with a
	// shorter chain than the operator wrote. filter_reference_doctor.go reports
	// it from the tree, against the one filterInstanceName this package holds.
	if err := diagnostic.RegisterDoctorCheck(filterReferenceDoctorCheck); err != nil {
		doctorRegistrationFailed("filter reference", err)
	}

	// A BGP daemon that cannot read the kernel neighbor table sends every RFC
	// 2545 next hop naming another router without that router's link-local
	// (neighbor_table_doctor.go).
	for _, meta := range neighborTableDiagnosticCodes {
		_ = diagnostic.Register(meta)
	}
	if err := diagnostic.RegisterDoctorCheck(neighborTableDoctorCheck); err != nil {
		doctorRegistrationFailed("neighbor table", err)
	}

	// The peer resolution, TCP MD5, RFC 9234 role and capture directory checks
	// read BGP configuration, so this package owns them (doctor_checks.go).
	registerBGPDoctorChecks()
}

// doctorRegistrationFailed panics on a refused registration. Every refusal is a
// programmer error in the table beside the call -- a duplicate name, an unknown
// phase, a code without the doctor prefix -- so the daemon must not start one
// readiness check short of what it declares.
func doctorRegistrationFailed(check string, err error) {
	panic("BUG: bgp: " + check + " doctor check registration failed: " + err.Error())
}

// resolveBGPTreeForInfra wraps ResolveBGPTree for the always-on infra seam
// (diff and dump), stripping the internal left-out keys so external map
// walkers never observe a synthetic key. When only named-instance bgp blocks
// are present (no top-level bgp), each instance block is still resolved to
// surface any structural error and an empty top-level map is returned.
func resolveBGPTreeForInfra(tree *zeconfig.Tree) (map[string]any, error) {
	blocks := zeconfig.BGPBlocks(tree)
	if len(blocks) == 0 {
		return map[string]any{}, nil
	}
	topResolved := map[string]any{}
	for _, block := range blocks {
		if block.Instance == "" {
			resolved, err := ResolveBGPTree(tree)
			if err != nil {
				return nil, err
			}
			dropLeftOutKeys(resolved)
			delete(resolved, heldPeersKey)
			topResolved = resolved
			continue
		}
		if _, err := ResolveBGPTree(scopedTreeForBlock(tree, block)); err != nil {
			return nil, fmt.Errorf("%s: %w", block.OperatorPath, err)
		}
	}
	return topResolved, nil
}

// validatePeersFromTree adapts PeersFromConfigTree to the infra.BGPPeerValidator
// seam: callers use it purely as a gate, and the built []*reactor.PeerSettings
// is a BGP type the always-on side must not name.
func validatePeersFromTree(tree *zeconfig.Tree) error {
	if err := validateInstanceBGPBlocks(tree); err != nil {
		return err
	}
	if err := refuseLeftOutPeersInTree(tree); err != nil {
		return err
	}
	for _, block := range zeconfig.BGPBlocks(tree) {
		if block.Instance == "" {
			if _, _, err := peersAndDynamicGroupsCollected(tree, nil); err != nil {
				return err
			}
			continue
		}
		if _, _, _, err := buildPeerPopulationsCollectedInInstance(scopedTreeForBlock(tree, block), block.Instance, nil); err != nil {
			return fmt.Errorf("%s: %w", block.OperatorPath, err)
		}
	}
	return nil
}

// policyAbsencesFromTree adapts peersAndDynamicGroups to the
// infra.BGPPolicyValidator seam: the same walk validatePeersFromTree gates on,
// plus each policy absence on the peers and dynamic groups it built, worded
// by reactor.PolicyAbsences exactly as the establishment warning words it.
// The validated graph supplies the owner for the same configured process.
//
// A dynamic group with no remote AS is not judged: its members are EBGP or
// IBGP by the AS each OPEN carries, so only the session can tell, and the
// reactor warns then. The zero PeerAS is that "decided by the OPEN" case, not
// a missing answer.
func policyAbsencesFromTree(tree *zeconfig.Tree) ([]infra.BGPPolicyAbsence, error) {
	if err := validateInstanceBGPBlocks(tree); err != nil {
		return nil, err
	}
	if err := refuseLeftOutPeersInTree(tree); err != nil {
		return nil, err
	}
	var absences []infra.BGPPolicyAbsence
	for _, block := range zeconfig.BGPBlocks(tree) {
		var peers []*reactor.PeerSettings
		var groups []*reactor.DynamicGroupConfig
		var err error
		if block.Instance == "" {
			peers, groups, err = peersAndDynamicGroupsCollected(tree, nil)
		} else {
			peers, groups, _, err = buildPeerPopulationsCollectedInInstance(scopedTreeForBlock(tree, block), block.Instance, nil)
		}
		if err != nil {
			if block.Instance != "" {
				return nil, fmt.Errorf("%s: %w", block.OperatorPath, err)
			}
			return nil, err
		}
		for _, ps := range peers {
			owner := "peer " + ps.Name
			if block.Instance != "" {
				owner = block.OperatorPath + " peer " + ps.Name
			}
			absences = appendPolicyAbsences(absences, owner, block.OperatorPath, ps)
		}
		for _, group := range groups {
			if group.Settings.PeerAS == 0 {
				continue
			}
			owner := "group " + group.GroupName
			if block.Instance != "" {
				owner = block.OperatorPath + " group " + group.GroupName
			}
			absences = appendPolicyAbsences(absences, owner, block.OperatorPath, group.Settings)
		}
	}
	return absences, nil
}

// peerSummariesFromTree adapts the daemon's peer build to the
// infra.BGPPeerSummarizer seam. It reads the peers peerSettingsFromTree builds,
// the parser boot uses, so a group's remote AS and the schema defaults reach
// the summary exactly as they reach the session; a second reader of the
// resolved leaves would print what it guessed. A peer that parser skips as
// incomplete is answered in Incomplete with the parser's own reason, never
// given zero fields. It works on a clone, because the build prunes inactive
// nodes in place.
func peerSummariesFromTree(tree *zeconfig.Tree) (infra.BGPPeerSummaries, error) {
	var summaries infra.BGPPeerSummaries
	blocks := zeconfig.BGPBlocks(tree)
	if len(blocks) == 0 {
		return summaries, nil
	}
	for _, block := range blocks {
		parsed, err := peerSettingsFromTree(scopedTreeForBlock(tree, block), block.Instance)
		if err != nil {
			if block.Instance != "" {
				return summaries, fmt.Errorf("%s: %w", block.OperatorPath, err)
			}
			return summaries, err
		}
		for _, ps := range parsed.peers {
			summaries.Peers = append(summaries.Peers, infra.BGPPeerSummary{
				Instance: block.Instance,
				Name:     ps.Name,
				Group:    ps.GroupName,
				Address:  ps.Address.String(),
				PeerAS:   ps.PeerAS,
				LocalAS:  ps.LocalAS,
				Connect:  ps.Connection.Connect,
				Accept:   ps.Connection.Accept,
			})
		}
		for _, skipped := range parsed.skipped {
			summaries.Incomplete = append(summaries.Incomplete, infra.BGPIncompletePeer{
				Instance: block.Instance,
				Name:     skipped.Name,
				Reason:   skipped.Reason,
			})
		}
		for _, gap := range requiredFieldGaps(parsed.schema, parsed.resolved) {
			summaries.Refused = append(summaries.Refused, infra.BGPMissingSetting{
				Peer:    block.OperatorPath + " peer " + gap.peer,
				Setting: strings.Join(gap.path, " "),
				Fix:     gap.fix(block.OperatorPath),
			})
		}
		// The reactor accepts a commit that corrects a peer it does not run only
		// when this list names it (runningPeerSettings, ../reactor/operation.go).
		for _, hold := range resolvedPeerHolds(parsed.resolved) {
			summaries.Incomplete = append(summaries.Incomplete, infra.BGPIncompletePeer{
				Instance: block.Instance,
				Name:     hold.Peer,
				Reason:   hold.Reason,
			})
		}
	}
	return summaries, nil
}

// appendPolicyAbsences appends the policy absences of one resolved session template.
func appendPolicyAbsences(absences []infra.BGPPolicyAbsence, owner, opPath string, ps *reactor.PeerSettings) []infra.BGPPolicyAbsence {
	for _, a := range reactor.PolicyAbsences(ps, ps.DisseminationOwner) {
		fix := a.Fix
		if opPath != configRootBGP {
			fix = strings.Replace(fix, "set bgp ", "set "+opPath+" ", 1)
		}
		absences = append(absences, infra.BGPPolicyAbsence{Owner: owner, Direction: a.Direction, Message: a.Message, Fix: fix, Code: a.Code})
	}
	return absences
}

const grReservationSubject = "GR marker reservation"

// reserveGRMarker follows the accepted capability declarations at startup
// and reload. A lost reservation leaves BGP serving and visible to doctor.
func reserveGRMarker(caps []plugin.InjectedCapability, store storage.Storage) {
	_, declaration := grmarker.RestartWindow(caps)
	if declaration == nil {
		report.ClearWarning(reportSourceBGP, reactor.CodeDoctorBGPGRMarker, grReservationSubject)
		return
	}
	owner, err := storage.RestartMarkerFor(store)
	if err == nil {
		err = owner.ReserveRestartMarker()
	}
	if err != nil {
		fix := grReservationFix(declaration)
		message := "BGP could not reserve its local graceful restart marker: " + err.Error() + ". Correct the filesystem failure, then restart the capability provider to retry the reservation."
		slogutil.Logger("bgp.gr").Warn(message, "code", reactor.CodeDoctorBGPGRMarker, "fix", fix)
		report.RaiseWarningFix(reportSourceBGP, reactor.CodeDoctorBGPGRMarker, grReservationSubject, report.FitMessage(message), fix)
		return
	}
	report.ClearWarning(reportSourceBGP, reactor.CodeDoctorBGPGRMarker, grReservationSubject)
}

// prepareGRMarker uses the accepted capabilities across the default instance
// and every configured network instance, publishing per-table ZGR3 deadlines
// through PrepareRestartMarkerTables. It records the restart whenever a peer
// declares graceful restart, whatever its Restart Time: the next start owes that
// peer the Restart State bit. With no such peer there is nothing to record, and
// the restart is accepted.
//
// With a window go the routes BGP won and the forwarding plane holds. Routes
// that cannot be recorded are reported, and the restart goes on without them,
// because RFC 4724 asks for their retention "if possible".
func prepareGRMarker(caps []plugin.InjectedCapability, store storage.Storage, recoveryID string) error {
	tables, declaration, err := grRestartTables(caps)
	if err != nil {
		return err
	}
	if declaration == nil {
		return nil
	}
	owner, err := storage.RestartMarkerFor(store)
	var routesFailure error
	if err == nil {
		var routes []byte
		var recordErr error
		if len(tables) > 0 {
			routes, recordErr = recordRunningRoutes()
		}
		routesFailure, err = owner.PrepareRestartMarkerTables(time.Now(), tables, routes, recoveryID)
		routesFailure = errors.Join(recordErr, routesFailure)
	}
	if err != nil {
		fix := grReservationFix(declaration)
		retainedroutes.ReportMarkerFailure(retainedroutes.OperationPrepare, err, fix)
		return fmt.Errorf("BGP could not prepare its graceful restart marker: %w. Correct the filesystem failure, run %s to retry the reservation, then repeat the requested operation", err, fix)
	}
	if routesFailure != nil {
		retainedroutes.ReportRoutesFailure(routesFailure)
	}
	return nil
}

// runningReactor is the reactor the daemon built last. A planned restart reads
// the running configuration from it, which a reload may have changed since the
// start. Nil until the first one is built.
var runningReactor atomic.Pointer[reactor.Reactor]

// recordRunningRoutes answers the record of the routes the running BGP retains,
// nil when no BGP runs or the running configuration keeps no route. It is nil too
// while BGP still selects its routes after the restart before. The routes which
// that restart kept, and the ones it lost, are not among the selected ones yet. A
// record would leave them out, and the next start would tell the peers that nothing
// is missing.
func recordRunningRoutes() ([]byte, error) {
	running := runningReactor.Load()
	if running == nil {
		return nil, nil
	}
	if running.SelectsAfterRestart() {
		slogutil.Logger("bgp.gr").Info("BGP records no route for this restart, so neighbors are told that no forwarding state was preserved, except where the configuration sets the Forwarding State bit: it has not finished its route selection after the last restart")
		return nil, nil
	}
	return retainedroutes.Record(running.RunningTree(), locrib.DefaultTables())
}

// grRestartTables computes the longest restart window (in seconds, RFC 4724 and
// RFC 9494, grmarker.RestartWindow) per routing table from caps: table 254 for
// default-instance capabilities, and each named network instance's configured
// table ID from networkinstance.GetRegistry. A table whose every Restart Time and
// Long-Lived Stale Time is zero is left out. The declaration answered is nil only
// when no capability declares graceful restart.
func grRestartTables(caps []plugin.InjectedCapability) (map[uint32]uint32, *plugin.InjectedCapability, error) {
	byInstance := make(map[string][]plugin.InjectedCapability)
	for _, ic := range caps {
		inst := ic.NetworkInstance
		if inst == networkinstance.DefaultName {
			inst = ""
		}
		byInstance[inst] = append(byInstance[inst], ic)
	}
	var (
		tables      map[uint32]uint32
		declaration *plugin.InjectedCapability
		bestWindow  int
	)
	for inst, group := range byInstance {
		window, decl := grmarker.RestartWindow(group)
		if decl == nil {
			continue
		}
		if declaration == nil || window > bestWindow {
			bestWindow = window
			declaration = decl
		}
		if window == 0 {
			continue
		}
		tableID, err := grTableForInstance(inst)
		if err != nil {
			return nil, declaration, err
		}
		if tables == nil {
			tables = make(map[uint32]uint32)
		}
		tables[tableID] = uint32(window) //nolint:gosec // RestartWindow adds a 12-bit and a 24-bit field (0..16781310)
	}
	return tables, declaration, nil
}

func grTableForInstance(instance string) (uint32, error) {
	if instance == "" {
		return networkinstance.DefaultTableID, nil
	}
	reg := networkinstance.GetRegistry()
	if reg != nil {
		for _, entry := range reg.Named() {
			if entry.Name == instance {
				return entry.TableID, nil
			}
		}
	}
	return 0, fmt.Errorf("BGP could not resolve routing table for network instance %q when preparing its graceful restart marker", instance)
}

// The declaration originates at a named live endpoint. Restarting that endpoint
// republishes its accepted Stage 3 capabilities and retries the reservation.
func grReservationFix(declaration *plugin.InjectedCapability) string {
	return "ze request plugin restart " + declaration.Plugin
}

// bgpCaptureHandle is the method set the BGP config-transaction callbacks reach
// through a type assertion on the handle this factory returns
// (internal/component/bgp/plugin, captureBGPConfigEvent). That assertion FAILS
// OPEN: a handle that does not satisfy it records nothing and says nothing.
//
// The assertion below makes the failure a BUILD error here instead. It is the
// only place both types are visible: bgp/plugin cannot import bgp/reactor, and
// the interface there is unexported. Without it, wrapping the returned reactor
// would silently kill config event capture (spec improve-3, AC-6).
type bgpCaptureHandle interface {
	CapturesOpen() bool
	CaptureConfigEvent(op, txID string, payload []byte)
}

var _ bgpCaptureHandle = (*reactor.Reactor)(nil)

// bgpDrainHandle is the method set the BGP plugin's OnDrain callback reaches
// through a type assertion on the handle this factory returns
// (internal/component/bgp/plugin/drain.go, bgpDrainReactor). Making it a
// compile-time check here ensures reactor.Reactor never silently drifts out of
// sync with the plugin's drain interface.
type bgpDrainHandle interface {
	DrainOnShutdown() time.Duration
	RunStopDrain(ctx context.Context, generation uint64, waitDuration time.Duration, deadline time.Time) error
}

var _ bgpDrainHandle = (*reactor.Reactor)(nil)

// bgpInstanceReconcilerHandle enforces at compile time that *reactor.Reactor
// satisfies the named-instance reconciliation and removal methods bgp/plugin
// reaches through optional type assertions (internal/component/bgp/plugin/register.go).
type bgpInstanceReconcilerHandle interface {
	ReconcileInstanceWithJournal(instance string, tableID uint32, vrfDevice string, members []string, bgpTree map[string]any, j registry.ConfigJournal) error
	RemoveInstance(instance string) error
	BeginRunningLoad() (end func())
}

var _ bgpInstanceReconcilerHandle = (*reactor.Reactor)(nil)

// bgpRestartHandle enforces at compile time that *reactor.Reactor satisfies the
// restart methods bgp/plugin reaches through optional type assertions when it
// applies the restart window of each named network instance
// (internal/component/bgp/plugin/register.go, applyStartupGRMarkers).
type bgpRestartHandle interface {
	RestartStart() *retainedroutes.Start
	SetInstanceRestartMarker(instance string, until time.Time, forwardingPreserved bool)
}

var _ bgpRestartHandle = (*reactor.Reactor)(nil)

// createReactorFromCoordinator builds the whole reactor from the exact selected
// Configure map. Bootstrap contains infrastructure/schema selectors, not a
// competing configuration authority.
func createReactorFromCoordinator(coord registry.CoordinatorAccessor, selected map[string]any) (registry.BGPReactorHandle, error) {
	bs := coord.Bootstrap()
	configPath := bs.ConfigPath
	cliPlugins := bs.CLIPlugins
	store := bs.Store

	// Set YANG validator for runtime attribute validation (origin enum, med/local-pref ranges).
	// It is the process-wide one: every internal plugin's module is registered
	// by init(), so a plugin named on the command line adds none.
	validator, err := zeconfig.YANGValidator()
	if err != nil {
		return nil, err
	}
	plugin.SetYANGValidator(validator)

	result, err := zeconfig.LoadRunningConfig(selected, configPath, cliPlugins)
	if err != nil {
		return nil, fmt.Errorf("load running config for reactor: %w", err)
	}

	// Production: borrow the hub-owned plugin server (standalone == false). The
	// hub injects it via SetPluginServerAny before StartWithContext.
	r, err := CreateReactor(result, configPath, store, false)
	if err != nil {
		return nil, err
	}

	// Chaos injection from hub-stored config.
	injectChaos(r, coord)

	// GR marker from storage (RFC 4724 Section 4.1).
	readGRMarker(r, store)
	r.SetRouteTables(locrib.DefaultTables())
	runningReactor.Store(r)

	if cb := bs.HealthPeerCallback; cb != nil {
		r.AddPeerLifecycleCallback(cb)
	}

	// MRT bridges come from the registry seam (MRT self-registers them from its
	// init()), not from BGPBootstrap -- that is what keeps cmd/ze/hub free of an
	// internal/plugins/mrt import so //go:build ze_bgp can drop MRT. nil when MRT
	// is compiled out.
	if mcb := registry.GetMRTMessageCallback(); mcb != nil {
		r.AddMessageCallback(mcb)
	}
	if pcb := registry.GetMRTPeerCallback(); pcb != nil {
		r.AddPeerLifecycleCallback(pcb)
	}

	return r, nil
}

// importSettable answers what a filter at bgp import may set: the chain's
// set kinds, the route metadata fields and the attribute numbers their
// owners registered.
func importSettable() []policy.Field {
	return slices.Concat(policychain.SettableFields(), policyview.MetadataFields(), policyview.AttributeNumberFields())
}

// exportSettable answers what a filter at bgp export may set: the chain's
// set kinds, the attribute numbers their owners registered and the
// forwarding treatments (policyview.TreatmentFields), which are per
// destination where the route metadata is not.
func exportSettable() []policy.Field {
	return slices.Concat(policychain.SettableFields(), policyview.AttributeNumberFields(), policyview.TreatmentFields())
}
