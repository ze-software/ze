// Design: docs/architecture/config/transaction-protocol.md -- restore input operations.

package transaction

import (
	"errors"
	"fmt"
	"sync"
)

// OperationRestoreFilterInputs journals the preparation of captured owner
// inputs for a candidate configuration, including an input-only restore.
const OperationRestoreFilterInputs ConfigOperationType = "restore-filter-inputs"

// FilterRestoreStartupSection marks a configuration delivered to a newly
// enrolled owner before the restore transaction can capture its connection.
const FilterRestoreStartupSection = "ze-internal/filter-restore"

var filterRestoreRoots = struct {
	sync.RWMutex
	byOwner map[string]FilterRestoreParticipant
}{byOwner: make(map[string]FilterRestoreParticipant)}

// FilterRestoreParticipant declares the Stage 1 operation root and any live
// admission the owner needs while a restored snapshot is selected.
type FilterRestoreParticipant struct {
	Root string
	// EnrollOnRootChange includes a running owner when its root changes,
	// even if the candidate removed every saved input that owner consumed.
	EnrollOnRootChange bool
	// HoldBGPImports holds the endpoint's affected BGP import evaluations
	// until the restore settles.
	HoldBGPImports bool
}

// RegisterFilterRestoreConfigRoot binds a compiled owner to the restore
// section it declares at Stage 1. Config autoload may use a narrower root.
func RegisterFilterRestoreConfigRoot(owner, root string) error {
	return RegisterFilterRestoreParticipant(owner, FilterRestoreParticipant{Root: root})
}

// RegisterFilterRestoreParticipant binds a compiled owner's restore operation
// and cutover requirements to its registration identity.
func RegisterFilterRestoreParticipant(owner string, participant FilterRestoreParticipant) error {
	if owner == "" {
		return errors.New("filter restore configuration needs an owner")
	}
	if participant.Root == "" {
		return fmt.Errorf("filter restore owner %q needs a configuration root", owner)
	}
	filterRestoreRoots.Lock()
	defer filterRestoreRoots.Unlock()
	if _, exists := filterRestoreRoots.byOwner[owner]; exists {
		return fmt.Errorf("filter restore configuration already registered for %q", owner)
	}
	filterRestoreRoots.byOwner[owner] = participant
	return nil
}

// FilterRestoreParticipantFor returns a compiled owner's restore declaration.
func FilterRestoreParticipantFor(owner string) (FilterRestoreParticipant, bool) {
	filterRestoreRoots.RLock()
	defer filterRestoreRoots.RUnlock()
	participant, ok := filterRestoreRoots.byOwner[owner]
	return participant, ok
}
