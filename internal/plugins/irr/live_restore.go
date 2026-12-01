// Design: docs/architecture/irr-owner.md -- fencing the live publisher during configuration restore.
// Related: owner.go -- all state writes go through the one scheduled worker.

package irr

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config/transaction"
	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/pkg/plugin/rpc"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
	"github.com/ze-software/ze/pkg/zefs"
)

var errRestoreHoldingIRR = errors.New("irr: the configuration restore holds publication")

type ownerRestore struct {
	id            string
	cfg           ownerConfig
	applying      bool
	savedSets     map[string]store.StoredSet
	savedBindings map[uint32]store.Binding
}

func (r *ownerRestore) matches(id string) bool {
	return r != nil && r.id == id
}

func (o *owner) registerRestore(p *sdk.Plugin, cfgTx *sdk.ConfigTx[ownerConfig]) {
	var preparedID string
	var preparedSections []rpc.ConfigSection
	transaction.RegisterFilterRestoreOwner(p, transaction.FilterRestoreOwner{
		Prepare: func(ctx context.Context, id string, sections []rpc.ConfigSection, read transaction.FilterRestoreReader) error {
			cfg, found, err := parseOwnerConfig(sections)
			if err != nil {
				return err
			}
			prepared, err := readRestoreScope(ctx, read, func(ctx context.Context, page int) ([]byte, bool, error) {
				return p.StateGet(ctx, zefs.FilterRestoreKeysPage(id, page))
			})
			if err != nil {
				return err
			}
			prepared.id, prepared.cfg = id, cfg
			o.mu.Lock()
			defer o.mu.Unlock()
			if err := ctx.Err(); err != nil {
				return err
			}
			if o.restore != nil {
				if o.restore.applying {
					return errRestoreHoldingIRR
				}
			}
			if !found {
				sections = []rpc.ConfigSection{{Root: configRootSystem, Data: "{}"}}
			}
			o.restore = prepared
			preparedID, preparedSections = id, sections
			return nil
		},
		Apply: o.fenceRestore,
		// The worker retains its prior source and schedule until durable
		// acceptance, so rollback has no tentative pointer to undo.
		Rollback: func(_ context.Context, _ string) error { return nil },
		Complete: func(ctx context.Context, input rpc.ConfigCompleteInput) error {
			if preparedID == input.TransactionID {
				if input.Accepted {
					if err := cfgTx.Configure(preparedSections); err != nil {
						return err
					}
				}
			}
			if err := o.completeRestore(ctx, input.TransactionID, input.Accepted); err != nil {
				return err
			}
			if preparedID == input.TransactionID {
				preparedID, preparedSections = "", nil
			}
			return nil
		},
	})
}

func readRestoreScope(ctx context.Context, read transaction.FilterRestoreReader, keysPage func(context.Context, int) ([]byte, bool, error)) (*ownerRestore, error) {
	prepared := &ownerRestore{savedSets: make(map[string]store.StoredSet), savedBindings: make(map[uint32]store.Binding)}
	for page := 0; ; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		data, found, err := keysPage(ctx, page)
		if err != nil {
			return nil, fmt.Errorf("read staged IRR key inventory: %w", err)
		}
		if !found {
			break
		}
		var keys []string
		if err := json.Unmarshal(data, &keys); err != nil {
			return nil, fmt.Errorf("decode staged IRR key inventory: %w", err)
		}
		for _, key := range keys {
			if err := prepared.readCapturedKey(ctx, key, read); err != nil {
				return nil, fmt.Errorf("prepare IRR input %s: %w", key, err)
			}
		}
	}
	if len(prepared.savedSets) == 0 {
		return nil, errors.New("staged IRR publisher has no AS-SET pointers")
	}
	for asn, binding := range prepared.savedBindings {
		if _, found := prepared.savedSets[binding.ASSet]; !found {
			return nil, fmt.Errorf("staged IRR binding AS%d has no staged pointer for %s", asn, binding.ASSet)
		}
	}
	return prepared, nil
}

func (r *ownerRestore) readCapturedKey(ctx context.Context, key string, read transaction.FilterRestoreReader) error {
	if name, found := strings.CutPrefix(key, store.PointerPrefix); found {
		stored, err := store.ReadSet(ctx, read, name)
		if err != nil {
			return err
		}
		r.savedSets[name] = stored
	}
	if number, found := strings.CutPrefix(key, store.BindingPrefix); found {
		asn, valid := parseASNSegment(number)
		if !valid {
			return fmt.Errorf("invalid ASN %q", number)
		}
		binding, err := store.ReadBinding(ctx, read, asn)
		if err != nil {
			return err
		}
		r.savedBindings[asn] = binding
	}
	return nil
}

func (o *owner) restoreHeld() bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	return o.restoreHeldLocked()
}

func (o *owner) restoreHeldLocked() bool {
	return o.privateStart || (o.restore != nil && o.restore.applying)
}

// sourceContext only cancels a remote query. Any already-admitted local
// writes must finish and acknowledge before the worker grants the barrier.
func (o *owner) sourceContext(ctx context.Context) (context.Context, context.CancelFunc) {
	lookup, cancel := context.WithCancel(ctx)
	o.mu.Lock()
	if o.restoreHeldLocked() {
		cancel()
	} else {
		o.cancelSource = cancel
	}
	o.mu.Unlock()
	return lookup, func() {
		o.mu.Lock()
		o.cancelSource = nil
		o.mu.Unlock()
		cancel()
	}
}

func (o *owner) fenceRestore(ctx context.Context, id string) error {
	o.mu.Lock()
	if err := ctx.Err(); err != nil {
		o.mu.Unlock()
		return err
	}
	if !o.restore.matches(id) {
		o.mu.Unlock()
		return errors.New("irr: this configuration restore has no prepared publisher")
	}
	if !o.restore.applying {
		o.restore.applying = true
		o.publishEpoch++
		if o.cancelSource != nil {
			o.cancelSource()
		}
	}
	o.mu.Unlock()
	o.poke()
	return o.request(ctx, ownerRequest{cutover: true, run: func(ctx context.Context) commandAnswer {
		return commandAnswer{err: ctx.Err()}
	}}).err
}

func (o *owner) completeRestore(ctx context.Context, id string, accepted bool) error {
	o.mu.Lock()
	prepared := o.restore
	if !prepared.matches(id) {
		o.mu.Unlock()
		return nil
	}
	if accepted {
		if !prepared.applying {
			o.mu.Unlock()
			return errors.New("irr: accepted restore has no publisher hold")
		}
	}
	o.mu.Unlock()
	return o.request(ctx, ownerRequest{cutover: true, run: func(ctx context.Context) commandAnswer {
		if err := ctx.Err(); err != nil {
			return commandAnswer{err: err}
		}
		o.mu.Lock()
		current := o.restore == prepared
		o.mu.Unlock()
		if !current {
			return commandAnswer{}
		}
		if accepted {
			if err := o.adoptRestoredState(ctx, prepared); err != nil {
				return commandAnswer{err: err}
			}
		}
		o.mu.Lock()
		if o.restore == prepared {
			o.restore = nil
			if accepted {
				o.privateStart = false
				o.pendingConfig = nil
				o.interestDirty = true
			}
		}
		o.mu.Unlock()
		return commandAnswer{}
	}}).err
}

// adoptRestoredState seeds the publisher from the accepted native records
// before ordinary work can write over them. Keep the running maps and merge
// base intact if the store connection fails during this read.
func (o *owner) adoptRestoredState(ctx context.Context, prepared *ownerRestore) error {
	selected := make(map[string]store.Pointer, len(prepared.savedSets))
	for _, name := range slices.Sorted(maps.Keys(prepared.savedSets)) {
		pointer, err := store.ReadPointer(ctx, o.state, name)
		if err != nil {
			return fmt.Errorf("read rebased IRR pointer for %s: %w", name, err)
		}
		saved := prepared.savedSets[name].Pointer
		if pointer.DatasetKey(name) != saved.DatasetKey(name) {
			return fmt.Errorf("rebased IRR pointer for %s selects a different saved dataset", name)
		}
		selected[name] = pointer
	}
	for _, asn := range slices.Sorted(maps.Keys(prepared.savedBindings)) {
		binding, err := store.ReadBinding(ctx, o.state, asn)
		if err != nil {
			return fmt.Errorf("read accepted IRR binding for AS%d: %w", asn, err)
		}
		if binding != prepared.savedBindings[asn] {
			return fmt.Errorf("accepted IRR binding for AS%d differs from the staged binding", asn)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	install := o.res == nil || o.cfg != prepared.cfg
	if install {
		o.installConfig(ctx, prepared.cfg)
	}
	for name, pointer := range selected {
		dataset := prepared.savedSets[name].Dataset
		if dataset.Server() == o.serverKey {
			if err := o.res.seed(entryOf(dataset)); err != nil {
				return fmt.Errorf("seed restored IRR dataset for %s: %w", name, err)
			}
		} else {
			o.res.forget(name)
		}
		o.pointers[name], o.datasets[name] = pointer, infoOf(dataset)
		delete(o.heldSets, name)
		delete(o.retryAt, name)
		delete(o.answeredAt, name)
		delete(o.unannounced, name)
		o.resolve(store.PointerKey(name), codeIRRDatasetUnreadable)
		o.resolve(pointer.DatasetKey(name), codeIRRDatasetUnreadable)
	}
	for asn, binding := range prepared.savedBindings {
		o.bindings[asn] = binding
		delete(o.heldASNs, asn)
		delete(o.movingTo, asn)
		delete(o.discoverDue, asn)
		o.resolve(store.BindingKey(asn), codeIRRDatasetUnreadable)
	}
	o.plan()
	return nil
}
