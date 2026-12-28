// Design: docs/architecture/config/apply-ordering.md -- operation ack waiters and owner aggregation
// Related: executor.go -- executes ordered config operations using these helpers

package transaction

import (
	"context"
	"fmt"
)

func waitVerifyAck(ctx context.Context, opID string, okCh, failedCh <-chan ConfigOperationVerifyAck) (ConfigOperationVerifyAck, error) {
	for {
		select {
		case ack := <-okCh:
			if ack.OperationID != opID {
				continue
			}
			if ack.Status != CodeOK {
				return ack, fmt.Errorf("operation %s verify failed: %s", opID, ack.Error)
			}
			return ack, nil
		case ack := <-failedCh:
			if ack.OperationID != opID {
				continue
			}
			return ack, fmt.Errorf("operation %s verify failed: %s", opID, ack.Error)
		case <-ctx.Done():
			return ConfigOperationVerifyAck{}, ctx.Err()
		}
	}
}

func waitRollbackAck(ctx context.Context, opID string, okCh, failedCh <-chan ConfigOperationRollbackAck) error {
	for {
		select {
		case ack := <-okCh:
			if ack.OperationID != opID {
				continue
			}
			if ack.Status != CodeOK {
				return fmt.Errorf("operation %s rollback failed: %s", opID, ack.Error)
			}
			return nil
		case ack := <-failedCh:
			if ack.OperationID != opID {
				continue
			}
			return fmt.Errorf("operation %s rollback failed: %s", opID, ack.Error)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

func waitCommitAck(ctx context.Context, owner string, okCh, failedCh <-chan ConfigOperationCommitAck) error {
	for {
		select {
		case ack := <-okCh:
			if ack.Plugin != owner {
				continue
			}
			if ack.Status != CodeOK {
				return fmt.Errorf("operation commit for %s failed: %s", owner, ack.Error)
			}
			return nil
		case ack := <-failedCh:
			if ack.Plugin != owner {
				continue
			}
			return fmt.Errorf("operation commit for %s failed: %s", owner, ack.Error)
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// owners returns the plugins that must acknowledge operation commit, in first
// appearance order. A coarse node's owner is not one of them: it journals
// through the section apply, and the broadcast `committed` event the
// orchestrator publishes is what tells it to discard that journal.
func owners(ops []ConfigOperation) []string {
	seen := make(map[string]struct{}, len(ops))
	owners := make([]string, 0, len(ops))
	for i := range ops {
		op := &ops[i]
		if IsSectionApply(op) {
			continue
		}
		if IsSectionRetire(op) {
			continue
		}
		if op.Owner == "" {
			continue
		}
		if _, ok := seen[op.Owner]; ok {
			continue
		}
		seen[op.Owner] = struct{}{}
		owners = append(owners, op.Owner)
	}
	return owners
}

func unsubscribeAll(unsubs []func()) {
	for _, unsub := range unsubs {
		unsub()
	}
}
