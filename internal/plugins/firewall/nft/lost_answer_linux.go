// Design: docs/architecture/firewall/table-ownership-and-shutdown-flush.md -- the tables and sets of a batch whose answer is lost
// Related: backend_linux.go -- backend.Apply and findSurvivingStatefulSets, which read what is noted here
// Related: restore_linux.go -- PrepareTableRestore, which reads setsKnownBeforeRestore

//go:build linux

package firewallnft

import (
	"reflect"
	"slices"

	"github.com/ze-software/ze/internal/component/firewall"
)

// noteLostBatch records a batch that was sent and whose answer is lost, so the kernel can
// hold what it held before or what desired says. Its tables count as applied, so a later
// reconcile without them deletes them. Its sets count beside the ones from before: a set
// that Ze itself changed must not look like one that another program made. The next Apply
// that is confirmed forgets both.
func (b *backend) noteLostBatch(desired []firewall.Table) {
	b.appliedTables = nil
	for name := range tableNameSet(desired) {
		b.applied[name] = struct{}{}
	}
	for key, sets := range indexTableSetsByKey(desired) {
		for i := range sets {
			set := sets[i]
			set.Elements = nil // Only the attributes are compared.
			known := func(other firewall.Set) bool {
				other.Elements = nil
				return reflect.DeepEqual(other, set)
			}
			if !slices.ContainsFunc(b.appliedSets[key], known) {
				b.appliedSets[key] = append(b.appliedSets[key], set)
			}
		}
	}
}

// setsKnownBeforeRestore answers the sets that Ze itself can have given the table key in
// the kernel: those of previous, its table in the last confirmed apply (nil when it had
// none), and those of a batch whose answer was lost (noteLostBatch).
func (b *backend) setsKnownBeforeRestore(key tableKey, previous *firewall.Table) []firewall.Set {
	if previous == nil {
		return b.appliedSets[key]
	}
	return slices.Concat(b.appliedSets[key], previous.Sets)
}
