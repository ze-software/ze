// Design: docs/architecture/config/transaction-protocol.md -- restore input operations.
// Related: filter_restore.go -- the restore operation and its private startup marker.

package transaction

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

const filterRestoreTransportBarrier = "meta/restore-transport-barrier"

// FilterRestoreReader reads an original state key through the owner's staged view.
type FilterRestoreReader func(context.Context, string) ([]byte, bool, error)

// StateGet implements the owner store readers' existing read interface.
func (r FilterRestoreReader) StateGet(ctx context.Context, key string) ([]byte, bool, error) {
	return r(ctx, key)
}

// FilterRestoreOwner binds a participant's private preparation, reversible
// publication and whole-transaction completion to the operation journal.
type FilterRestoreOwner struct {
	Prepare  func(context.Context, string, []rpc.ConfigSection, FilterRestoreReader) error
	Apply    func(context.Context, string) error
	Commit   func(context.Context, string) error
	Rollback func(context.Context, string) error
	Complete func(context.Context, rpc.ConfigCompleteInput) error
}

// FilterRestoreGate serializes an owner's publication with bounded cutover.
// The zero value is ready to use.
type FilterRestoreGate struct {
	once sync.Once
	held chan struct{}
}

// Lock acquires publication admission for ordinary publisher work.
func (g *FilterRestoreGate) Lock() {
	g.once.Do(func() { g.held = make(chan struct{}, 1) })
	g.held <- struct{}{}
}

// LockContext acquires publication admission or returns the context error.
func (g *FilterRestoreGate) LockContext(ctx context.Context) error {
	g.once.Do(func() { g.held = make(chan struct{}, 1) })
	select {
	case <-ctx.Done():
		return ctx.Err()
	case g.held <- struct{}{}:
		if err := ctx.Err(); err != nil {
			g.Unlock()
			return err
		}
		return nil
	}
}

// Unlock releases publication admission.
func (g *FilterRestoreGate) Unlock() {
	<-g.held
}

// HasFilterRestoreStartup reports that the engine started this owner privately.
func HasFilterRestoreStartup(sections []rpc.ConfigSection) bool {
	return slices.ContainsFunc(sections, func(section rpc.ConfigSection) bool {
		return section.Root == FilterRestoreStartupSection
	})
}

// FilterRestoreOperations declares the journal operation on one owner root.
func FilterRestoreOperations(root string) []rpc.ConfigOperationDecl {
	return []rpc.ConfigOperationDecl{{Root: root, Operations: []rpc.ConfigOperationType{OperationRestoreFilterInputs}}}
}

// RegisterFilterRestoreOwner installs the restore-only operation callbacks.
func RegisterFilterRestoreOwner(p *sdk.Plugin, owner FilterRestoreOwner) {
	p.OnConfigOperationVerify(func(input rpc.ConfigOperationVerifyInput) error {
		if input.Operation.Type != OperationRestoreFilterInputs {
			return fmt.Errorf("unsupported filter restore operation %q", input.Operation.Type)
		}
		var sections []rpc.ConfigSection
		if err := json.Unmarshal(input.Operation.Params.Config, &sections); err != nil {
			return fmt.Errorf("decode filter restore owner config: %w", err)
		}
		return runFilterRestoreCallback(input.TransactionID, input.DeadlineMS, func(ctx context.Context, id string) error {
			return owner.Prepare(ctx, id, sections, func(ctx context.Context, key string) ([]byte, bool, error) {
				return p.StateGet(ctx, zefs.FilterRestoreViewKey(id, key))
			})
		})
	})
	p.OnConfigOperationApply(func(input rpc.ConfigOperationApplyInput) (*rpc.ConfigOperationApplyOutput, error) {
		if input.Operation.Type != OperationRestoreFilterInputs {
			return nil, fmt.Errorf("unsupported filter restore operation %q", input.Operation.Type)
		}
		err := runFilterRestoreCallback(input.TransactionID, input.DeadlineMS, func(ctx context.Context, id string) error {
			if err := owner.Apply(ctx, id); err != nil {
				return err
			}
			// The captured connection must receive all earlier writes before
			// acknowledging this probe. The server can then drain those writes
			// even when their worker-side callers timed out.
			_, found, err := p.StateGet(ctx, zefs.FilterRestoreViewKey(id, filterRestoreTransportBarrier))
			if err != nil {
				return fmt.Errorf("filter restore state transport barrier: %w", err)
			}
			if found {
				return errors.New("filter restore transport barrier unexpectedly names a saved record")
			}
			return nil
		})
		return nil, err
	})
	p.OnConfigOperationCommit(func(input rpc.ConfigOperationCommitInput) error {
		if owner.Commit == nil {
			return nil
		}
		return runFilterRestoreCallback(input.TransactionID, input.DeadlineMS, owner.Commit)
	})
	p.OnConfigOperationRollback(func(input rpc.ConfigOperationRollbackInput) error {
		return runFilterRestoreCallback(input.TransactionID, input.DeadlineMS, owner.Rollback)
	})
	p.OnConfigComplete(owner.Complete)
}

func runFilterRestoreCallback(id string, deadlineMS int64, call func(context.Context, string) error) error {
	if id == "" {
		return errors.New("filter restore operation requires a transaction")
	}
	if deadlineMS <= 0 {
		return errors.New("filter restore operation requires a deadline")
	}
	ctx, cancel := context.WithDeadline(context.Background(), time.UnixMilli(deadlineMS))
	defer cancel()
	if err := ctx.Err(); err != nil {
		return err
	}
	return call(ctx, id)
}
