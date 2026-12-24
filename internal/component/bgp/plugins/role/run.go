// Design: docs/architecture/meta/role.md -- the state of one run of the plugin
// Related: role.go -- RunRolePlugin and serve, which start a run and end it
// Related: config_tx.go -- the config transaction that installs the filter state
// Related: metrics.go -- the drop window and the first-drop latches
// Related: doctor_runtime.go -- raiseRoleInternalDefect, the user of the issue queue

package role

import (
	"log/slog"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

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
	filterMu             sync.RWMutex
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

// capabilityExtractor computes the run's capability declaration from the bgp
// root. serve registers it; the tests drive it through the SDK's
// CandidateCapabilities.
func (r *roleRun) capabilityExtractor() sdk.CapabilityExtractor {
	return configjson.BGPCapabilityExtractor(func(data string) ([]sdk.CapabilityDecl, error) {
		return r.extractRoleCapabilities(data), nil
	})
}
