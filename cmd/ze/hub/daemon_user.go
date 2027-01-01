// Design: docs/architecture/hub-architecture.md -- a root Ze that cannot change to the configured daemon user
//
// A Ze that root starts on its own store opens the store as root, and then cannot
// change user: each later write would fail the ownership check of the store. Such a
// Ze refuses a change that sets `environment daemon user`. A start that finds the
// setting stored ignores it, stays root and reports it, because a router that does
// not start cannot be corrected.
//
// Related: drop_guard.go -- guardLatePrivilegeDrop, the judgment this file acts on
// Related: service_not_started.go -- the report, and the record that ze doctor reads
// Related: register_daemon_user.go -- the verifier that each configuration change passes

package hub

import (
	"os"
	"sync/atomic"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/managed"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/privilege"
	"github.com/ze-software/ze/internal/core/slogutil"
)

// serviceNameDaemonUser names the ignored setting in a report.
const serviceNameDaemonUser = "daemon user"

// daemonUserIgnoredEffect is what a start does with a user it cannot change to.
const daemonUserIgnoredEffect = "the setting is ignored and ze stays root"

// rootStore is a Ze that runs as root on a store on disk.
type rootStore struct {
	// dir is the directory that holds the store.
	dir string
	// ignored is the daemon user of the configuration this start runs, overrides
	// included, which it ignored. Empty when it names none.
	ignored string
	// follows says where a correction of the configuration is committed.
	follows hubFollowed
}

// runningRootStore is nil unless this process serves as root on a store on disk. It
// is set once the start accepted its configuration, so the verifier judges only the
// changes that come later.
var runningRootStore atomic.Pointer[rootStore]

// daemonUserUnusable answers the operator error of a daemon user that a root Ze
// cannot change to. removal is how the operator takes the setting away.
func (s *rootStore) daemonUserUnusable(user, removal string) *opererr.Error {
	return opererr.New(
		"environment daemon user "+user+" cannot take effect: ze runs as root on the configuration store in "+s.dir,
		"ze has to change user before it opens the store, and the store has to belong to that user",
		removal+"; or stop ze, run chown -R "+user+" "+s.dir+" and start ze with ZE_USER="+user,
	)
}

// deleteDaemonUser takes the setting away, in a session that edits it.
const deleteDaemonUser = "delete environment daemon user"

// storedRemoval takes away a setting that the running configuration holds.
func (s *rootStore) storedRemoval() string {
	if s.follows.managed {
		return managed.KeptBlockFix(s.follows.client, deleteDaemonUser)
	}
	return deleteDaemonUser + ", then commit"
}

// rootStartFix is the fix of the warning that ze runs as root. A store on disk that
// root owns must change owner first: the setting alone is refused there.
func rootStartFix(hasDiskStore bool, storeDir string) string {
	if hasDiskStore {
		return "stop ze, run chown -R <user> " + storeDir + " and start ze with ZE_USER=<user>"
	}
	return "set ZE_USER=<user> or configure environment { daemon { user <user>; } }"
}

// settleDaemonUser changes to the user cfg names before any plugin starts, or
// answers why this start must end. A root Ze on a store on disk cannot change user:
// the text of a pushed file is then refused, because the stored configuration is
// there to run, and any other start goes on as root. holdRootStore reports the setting
// then, from the configuration that the start runs in the end.
func settleDaemonUser(cfg privilege.DropConfig, hasDiskStore bool, storeDir string, pushed bool) *opererr.Error {
	dropErr := guardLatePrivilegeDrop(processUID(), cfg, hasDiskStore, storeDir, privilege.Drop)
	if dropErr == nil {
		return nil
	}
	if !hasDiskStore {
		return privilegeDropOperatorError(dropErr)
	}
	if pushed {
		return privilegeDropOperatorError(dropErr)
	}
	return nil
}

// reportIgnored records and announces the ignored user, unless the record already
// holds it.
func (s *rootStore) reportIgnored() {
	for _, down := range servicesNotStartedSnapshot() {
		if down.service == serviceNameDaemonUser {
			return
		}
	}
	reportServiceNotStarted(slogutil.Logger("config"), os.Stderr, serviceNotStarted{
		service: serviceNameDaemonUser,
		effect:  daemonUserIgnoredEffect,
		problem: s.daemonUserUnusable(s.ignored, s.storedRemoval()),
	})
}

// holdRootStore reports the daemon user of tree, which a root Ze on the store in
// storeDir ignores, and makes each later configuration change pass verifyDaemonUser.
// tree MUST hold the config-path overrides: a reload applies them to each candidate, so
// a user that only an override names is in every candidate too. The caller MUST call the
// answer when the daemon stops.
func holdRootStore(tree *zeconfig.Tree, storeDir string, follows hubFollowed) (release func()) {
	held := &rootStore{dir: storeDir, ignored: zeconfig.ExtractEnvironment(tree)["daemon"]["user"], follows: follows}
	if held.ignored != "" {
		held.reportIgnored()
	}
	runningRootStore.Store(held)
	return func() { runningRootStore.Store(nil) }
}

// verifyDaemonUser refuses a candidate that names a daemon user this Ze cannot change
// to. The user that the start ignored passes: it stops no later start, and refusing it
// would block every other change, and the return to the configuration Ze started with.
func verifyDaemonUser(_, candidate map[string]any) error {
	held := runningRootStore.Load()
	// refuse-by-default: guards zeconfig.RunCandidateVerifiers -- a Ze that is not root on a store on disk can use the setting
	if held == nil {
		return nil
	}
	user := daemonUserOf(candidate)
	// refuse-by-default: guards zeconfig.RunCandidateVerifiers -- a configuration that names no user asks for no change of user
	if user == "" {
		return nil
	}
	if user == held.ignored {
		return nil
	}
	return held.daemonUserUnusable(user, held.candidateRemoval())
}

// candidateRemoval takes the setting out of a change that is refused. A device that
// follows a hub gets its changes from there.
func (s *rootStore) candidateRemoval() string {
	if s.follows.managed {
		return s.storedRemoval()
	}
	return deleteDaemonUser
}

// daemonUserOf answers `environment daemon user` of a configuration map, empty when
// it is absent.
func daemonUserOf(candidate map[string]any) string {
	environment, ok := candidate["environment"].(map[string]any)
	// refuse-by-default: guards verifyDaemonUser -- a configuration with no environment block names no user
	if !ok {
		return ""
	}
	daemon, ok := environment["daemon"].(map[string]any)
	// refuse-by-default: guards verifyDaemonUser -- an environment with no daemon block names no user
	if !ok {
		return ""
	}
	user, ok := daemon["user"].(string)
	// refuse-by-default: guards verifyDaemonUser -- a daemon block with no user leaf names no user
	if !ok {
		return ""
	}
	return user
}

// reconcileDaemonUser makes the report of an ignored user follow an accepted reload:
// it ends when tree no longer names the user, and comes back with it.
func reconcileDaemonUser(tree *zeconfig.Tree) {
	held := runningRootStore.Load()
	if held == nil {
		return
	}
	if held.ignored == "" {
		return
	}
	if zeconfig.ExtractEnvironment(tree)["daemon"]["user"] == held.ignored {
		held.reportIgnored()
		return
	}
	clearServiceNotStarted(slogutil.Logger("config"), serviceNameDaemonUser)
}
