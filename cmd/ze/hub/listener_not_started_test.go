// Design: docs/architecture/core-design.md -- Plugin failure decisions
// Related: listener_not_started.go -- listenerFollowsReload, listenerEntryRefusal

package hub

import (
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	zeconfig "github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
)

// VALIDATES: the report of one listener entry left out at a start ends in a
// commit, and an accepted reload clears it, because the running service opens
// the corrected entry. The report of a whole service, and of an entry of a
// service that opens its sockets at the start only, names a restart and stays.
// PREVENTS: a finding of `ze doctor` about a listener that answers, and a cleared
// finding of one that does not.
//
// MUTATION: in excludedBlockReport drop the branch of listenerFollowsReload, and
// the SSH record stays. Make listenerFollowsReload answer true for every block
// that names a ListenerOf, and the record of the service the migrator does
// not know goes.
func TestCorrectedListenerEntryClearsItsReport(t *testing.T) {
	resetServicesNotStarted()
	t.Cleanup(resetServicesNotStarted)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	refusal := opererr.New("the entry cannot be served", "a reason", "delete the leaf")

	entry := excludedBlockReport(zeconfig.ExcludedBlock{
		Service: "SSH server listener oob", Path: blockPathSSH + "/server[oob]", ListenerOf: blockPathSSH, Cause: refusal,
	}, "ze.conf", hubFollowed{})
	require.Equal(t, "the SSH server listener oob is not started"+keepsRunning, entry.effect)
	require.Contains(t, entry.problem.Fix(), "delete the leaf")
	require.Contains(t, entry.problem.Why(), "then commit it")
	require.NotContains(t, entry.problem.Why(), "restart ze")
	reportServiceNotStarted(log, io.Discard, entry)

	plain := excludedBlockReport(zeconfig.ExcludedBlock{
		Service: "web server listener oob", Path: blockPathWeb + "/server[oob]", ListenerOf: blockPathWeb, Cause: errors.New("a value is refused"),
	}, "ze.conf", hubFollowed{})
	require.Contains(t, plain.problem.Fix(), "then commit.")
	reportServiceNotStarted(log, io.Discard, plain)

	gnmi := excludedBlockReport(zeconfig.ExcludedBlock{
		Service: "gNMI server listener oob", Path: blockPathGNMI + "/server[oob]", ListenerOf: blockPathGNMI, Cause: refusal,
	}, "ze.conf", hubFollowed{})
	require.Contains(t, gnmi.problem.Fix(), "delete the leaf")
	require.Contains(t, gnmi.problem.Why(), "then commit it")
	require.NotContains(t, gnmi.problem.Why(), "restart ze")
	reportServiceNotStarted(log, io.Discard, gnmi)

	for _, block := range []zeconfig.ExcludedBlock{
		{Service: serviceNameSSH, Path: blockPathSSH, Cause: refusal},
		{Service: "unknown service listener oob", Path: "service/unknown/server[oob]", ListenerOf: "service/unknown", Cause: refusal},
	} {
		down := excludedBlockReport(block, "ze.conf", hubFollowed{})
		require.Contains(t, down.problem.Why()+down.problem.Fix(), "then restart ze")
		reportServiceNotStarted(log, io.Discard, down)
	}

	clearKeptServicesNotStarted(log)

	remaining := servicesNotStartedSnapshot()
	require.Len(t, remaining, 2)
	require.Equal(t, serviceNameSSH, remaining[0].service)
	require.Equal(t, "unknown service listener oob", remaining[1].service)
}

// VALIDATES: the block each migrated service carries is the block the service is
// configured in, so a report that listenerFollowsReload clears is one whose
// listeners the migration really moves.
// PREVENTS: a service whose report clears under one block while the reload reads
// its addresses from another.
//
// MUTATION: swap the block of two entries of migratedServices, and the case of
// each answers no change.
func TestEveryMigratedServiceMovesTheListenersOfItsBlock(t *testing.T) {
	for _, service := range migratedServices {
		t.Run(service.name, func(t *testing.T) {
			m := newListenerMigrator()
			running := &recordingReconfigurable{addrs: []string{"127.0.0.1:9998"}}
			m.web, m.lg, m.mcp, m.rest, m.grpc = running, running, running, running, running
			m.setSSH(running)
			m.setGNMIReconfigurable(running)
			m.setPrometheus(running)

			steps := strings.Split(service.block, "/")
			tree := zeconfig.NewTree()
			parent := tree
			for _, step := range steps[:len(steps)-1] {
				parent = parent.GetOrCreateContainer(step)
			}
			parent.SetContainer(steps[len(steps)-1], listenerServiceTree("9999"))

			changes, err := m.buildChanges(tree)
			require.NoError(t, err)
			var moved []serviceChange
			for _, change := range changes {
				if len(change.newAddr) > 0 {
					moved = append(moved, change)
				}
			}
			require.Len(t, moved, 1)
			require.Equal(t, service.name, moved[0].name)
		})
	}
}
