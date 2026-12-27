// Design: docs/architecture/meta/role.md -- the state of one run of the plugin
// Related: role.go -- RunRolePlugin and serve, which start a run and end it
// Related: config_tx.go -- the config transaction that installs the filter state
// Related: metrics.go -- the drop window and the first-drop latches
// Related: doctor_runtime.go -- raiseRoleInternalDefect, the user of the issue queue

package role

import (
	"log/slog"
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// roleState holds the per-network-instance filter, learned-role, and upstream
// state. The default instance ("") is embedded directly on roleRun so existing
// single-instance callers and tests continue reading its fields without an
// extra indirection, while named network instances live in roleRun.instances
// with full isolation.
type roleState struct {
	filterPeerConfigs    map[string]*peerRoleConfig    // IP or group selector -> role config (from the config transaction)
	filterRemoteRoles    map[string]remoteRoleState    // filter key -> what the peer's OPEN declared (from OnValidateOpen)
	filterRoleMismatches map[string]roleMismatchRecord // filter key -> last Role Mismatch refusal (AC-59)
	filterNameToIP       map[string]string             // peer name -> IP (for OnValidateOpen name resolution)
	filterPeerKeys       map[string]struct{}           // every configured peer's name and address, every group selector (installed)
	prunedPeerKeys       map[string]struct{}           // filterPeerKeys as the last pruneLearnedRoles saw it

	// upstreamASNs is the set the upstream check compares, swapped whole by
	// publishRoleConfig. nil compares nothing. The evaluator reads one snapshot
	// per route.
	upstreamASNs atomic.Pointer[upstreamSet]
}

// roleRun is one run of the plugin: every value the plugin writes after init,
// but for the counters of the process (roleMetricsPtr) and the logger the host
// hands over (loggerPtr). Two runs in one process share no configuration, no
// learned role, no drop and no report. TestTwoRunsOfRoleShareNoState refuses a
// package variable that is not on its list.
//
// Every callback serve registers is a method of the run, so the connection a
// call arrives on decides which run answers. Safe for concurrent use: filterMu
// guards the filter state, and every other field is written before serve or is
// atomic.
type roleRun struct {
	// log is the logger of the run, set at construction and never nil.
	log *slog.Logger
	// now is the clock of the 1-hour rolling drop window, set at construction.
	now func() time.Time
	// issues is the report queue serve starts at Stage 2. It is nil before that
	// and after serve ended, and issuequeue.Queue then answers ErrNotStarted.
	issues atomic.Pointer[issuequeue.Queue]

	// The filter state. The config transaction (config_tx.go) and
	// OnValidateOpen write it, the filters read it, and filterMu guards it.
	//
	// A configured peer is keyed by its IP address (from remote.ip in config). A
	// dynamic group's template is keyed by configjson.CapabilityGroupKey, which is
	// the group's name behind a "group:" prefix. The peers built from that template
	// carry the group's name and no address the config document holds. No address
	// can carry that prefix, so the two namespaces cannot collide.
	//
	// Embedded roleState holds the default ("") network instance; instances
	// holds every named VRF keyed by canonical non-empty instance name.
	filterMu sync.RWMutex
	roleState
	instances map[string]*roleState

	// dropWarned latches the one-per-reason WARN emitted by recordDrop.
	dropWarned [dropReasonCount]atomic.Bool
	// dropTrackerMu serializes the replacement of dropTracker, which happens
	// only when a (peer, reason) drops for the first time.
	dropTrackerMu sync.Mutex
	dropTracker   atomic.Pointer[dropTable]
	// dropTableFullMinute is the last minute that found every entry of a full
	// table live. New keys of that minute are refused without taking the lock,
	// so a flood of them cannot make each drop scan the table.
	dropTableFullMinute atomic.Int64
}

// normalizeRoleInstance maps wire network-instance names to the canonical
// in-memory map key: "" for default, "<vrf>" for named instances.
func normalizeRoleInstance(inst string) string {
	if inst == "" {
		return ""
	}
	if inst == ni.DefaultName {
		return ""
	}
	return inst
}

// stateForInstanceLocked returns the state for canonical network instance inst,
// or nil when inst is a named instance with no state yet. Never falls back to
// the default instance for a named instance. Caller MUST hold filterMu.
func (r *roleRun) stateForInstanceLocked(inst string) *roleState {
	inst = normalizeRoleInstance(inst)
	if inst == "" {
		return &r.roleState
	}
	return r.instances[inst]
}

// ensureStateForInstanceLocked returns the state for canonical network instance
// inst, creating it if absent. Caller MUST hold filterMu (write lock).
func (r *roleRun) ensureStateForInstanceLocked(inst string) *roleState {
	inst = normalizeRoleInstance(inst)
	if inst == "" {
		return &r.roleState
	}
	if r.instances == nil {
		r.instances = make(map[string]*roleState)
	}
	st, ok := r.instances[inst]
	if !ok {
		st = &roleState{}
		r.instances[inst] = st
	}
	return st
}

// forEachStateLocked visits the default instance ("") followed by all named
// instances in sorted order. Caller MUST hold filterMu.
func (r *roleRun) forEachStateLocked(fn func(inst string, st *roleState)) {
	fn("", &r.roleState)
	if len(r.instances) == 0 {
		return
	}
	names := make([]string, 0, len(r.instances))
	for name := range r.instances {
		names = append(names, name)
	}
	slices.Sort(names)
	for _, name := range names {
		fn(name, r.instances[name])
	}
}

// newRoleRun returns a run that holds no configuration and logs to log, which
// MUST NOT be nil.
func newRoleRun(log *slog.Logger) *roleRun {
	return &roleRun{log: log, now: time.Now}
}

// detachedRun returns a run nothing serves. The checks of a config document
// (`ze config validate`, the config-phase doctor checks) read the document
// through it, because they run with no plugin started: it has no report queue,
// and what it holds goes away with it.
func detachedRun() *roleRun { return newRoleRun(logger()) }

// capabilityExtractor computes the run's capability declaration from both the
// default bgp root and every network/instance/*/bgp root, stamping each
// declaration with its NetworkInstance. serve registers it; the tests drive it
// through the SDK's CandidateCapabilities.
func (r *roleRun) capabilityExtractor() sdk.CapabilityExtractor {
	return func(sections []sdk.ConfigSection) (sdk.CapabilityDeclaration, error) {
		var caps []sdk.CapabilityDecl
		for _, s := range sections {
			switch s.Root {
			case configRootBGP:
				bgpSubtree, ok := configjson.ParseBGPSubtree(s.Data)
				if !ok {
					continue
				}
				caps = append(caps, r.extractRoleCapabilitiesFromSubtree(bgpSubtree, "")...)
			case instanceRootBGP:
				inst, bgpSubtree, present, err := parseRoleInstanceBGPSection(s)
				if err != nil {
					return sdk.CapabilityDeclaration{}, err
				}
				if !present {
					continue
				}
				if bgpSubtree == nil {
					continue
				}
				caps = append(caps, r.extractRoleCapabilitiesFromSubtree(bgpSubtree, inst)...)
			}
		}
		return sdk.CapabilityDeclaration{Capabilities: caps}, nil
	}
}
