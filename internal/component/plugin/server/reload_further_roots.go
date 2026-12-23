// Design: docs/architecture/config/apply-ordering.md -- a decomposer that plans from further roots
// Related: reload_tx.go -- the planner, which asks a reader and hands it the sides
// Related: reload.go -- reloadConfig, which starts a transaction for a reader alone

package server

import (
	"context"
	"slices"

	"github.com/ze-software/ze/internal/component/config/transaction"
)

// furtherRoots is what one decomposer gets of the further roots it named when
// it registered: both sides of each, and whether any of them changed.
type furtherRoots struct {
	sides   map[string]transaction.RootSides
	changed bool
}

// readFurtherRoots answers, for each registered decomposer that named further
// roots, both sides of them, keyed by the root it decomposes.
//
// A further root changed when its two sides differ. The comparison is over the
// bytes the decomposer reads, so it is asked when it can see a difference and
// not otherwise. The diff map of the transaction does not answer this: it is
// grouped by the roots the participants declared, and nobody has to declare a
// further root.
func readFurtherRoots(running, candidate map[string]any) (map[string]furtherRoots, error) {
	registered := transaction.OperationDecomposerFurtherRoots()
	read := make(map[string]furtherRoots, len(registered))
	for reader, roots := range registered {
		further := furtherRoots{sides: make(map[string]transaction.RootSides, len(roots))}
		for _, root := range roots {
			active, err := marshalOperationRoot(running, root)
			if err != nil {
				return nil, err
			}
			next, err := marshalOperationRoot(candidate, root)
			if err != nil {
				return nil, err
			}
			further.sides[root] = transaction.RootSides{Active: active, Candidate: next}
			if active != next {
				further.changed = true
			}
		}
		read[reader] = further
	}
	return read, nil
}

// planWithoutParticipants plans a commit that changes a further root while no plugin takes
// part in it. There is then no transaction, so nobody else asks the decomposers. One that
// answers an operation has no running plugin to apply it, and the planner refuses the
// commit as it does when an unrelated plugin takes part.
func planWithoutParticipants(ctx context.Context, running, candidate map[string]any) error {
	_, err := operationPlannerFromTrees(nil, running, candidate, nil)(ctx, transaction.OperationPlanRequest{})
	return err
}

// readersOfChangedRoots returns, sorted, the root of each decomposer that has a
// further root this commit changes.
func readersOfChangedRoots(further map[string]furtherRoots) []string {
	readers := make([]string, 0, len(further))
	for root, read := range further {
		if read.changed {
			readers = append(readers, root)
		}
	}
	slices.Sort(readers)
	return readers
}
