// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: service_not_started.go -- excludedBlockReport, clearKeptServicesNotStarted
// Related: listener_migrate.go -- migratedServices, the services whose listeners a reload moves

package hub

import (
	"errors"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// listenerFollowsReload reports whether block is one listener entry that an
// accepted reload opens: the service runs with its other entries, and the
// listener migration moves it to the committed list. The report of such an entry
// therefore ends with the reload, and its fix names a commit and no restart.
//
// An entry of any other service keeps its report until a restart. A report that
// outlives its fault costs one restart; a report cleared for a listener that did
// not open hides the fault.
func listenerFollowsReload(block zeconfig.ExcludedBlock) bool {
	return migratesListenersOf(block.ListenerOf)
}

// listenerEntryRefusal answers the operator error of an entry that
// listenerFollowsReload accepts. Its fix ends in a commit.
func listenerEntryRefusal(block zeconfig.ExcludedBlock, path, configPath string) *opererr.Error {
	if _, ok := errors.AsType[*opererr.Error](block.Cause); ok {
		return serviceBlockRefusal(block, path, configPath, "commit it")
	}
	return keptBlockRefusal(block, configPath)
}
