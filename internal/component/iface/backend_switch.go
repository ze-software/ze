// Design: docs/architecture/iface/management.md -- a commit that changes the interface backend
// Related: instance_validate.go -- refuseInstanceBackend, the refusal this settles
// Related: freed_names.go -- verifyPendingOperation, which settles it before the first change
// Related: instance_undo.go -- configUndo.run, which goes back to the backend before
// Related: operation.go -- the plan, which leaves the new devices to the configure operation

package iface

import (
	"errors"
	"fmt"

	tx "github.com/ze-software/ze/internal/component/config/transaction"
)

// comesBack reports whether a reload for origin brings a config from before a commit of r back.
func (r *adoptionRecord) comesBack(origin tx.ReloadOrigin) bool {
	if r == nil {
		return false
	}
	if origin.Cause == tx.ReloadRejected {
		return true
	}
	return origin.Cause == tx.ReloadReverts && origin.Trial != 0 && origin.Trial == r.trial
}

// judgeBackend refuses at the verify of the section what no reload can do. A named instance
// together with another backend is refused to the operator only. The section verify does not learn
// why the reload runs, so once a commit was applied that refusal waits for settleBackend.
func (cfg *ifaceConfig) judgeBackend(running *ifaceConfig) error {
	cfg.backendRefusal = nil
	refusal := cfg.refuseInstanceBackend(running)
	if refusal == nil {
		return nil
	}
	if err := cfg.refuseInstanceBackend(nil); err != nil {
		return err // This backend never holds an instance.
	}
	if adoptions.Load() == nil {
		return refusal
	}
	cfg.backendRefusal = refusal
	return nil
}

// settleBackend answers the refusal that judgeBackend left, now that origin is known.
func (cfg *ifaceConfig) settleBackend(origin tx.ReloadOrigin) error {
	if cfg == nil {
		return nil
	}
	if cfg.backendRefusal == nil {
		return nil
	}
	if adoptions.Load().comesBack(origin) {
		return nil
	}
	return cfg.backendRefusal
}

// changesBackend reports whether cfg runs on another backend than previous, a config that ran.
func (cfg *ifaceConfig) changesBackend(previous *ifaceConfig) bool {
	return previous != nil && previous.Backend != cfg.Backend
}

// backendFor answers the backend that cfg is applied to. It loads the one cfg names when
// previous, the running config or nil, has another. loaded reports that it did.
func backendFor(cfg, previous *ifaceConfig) (b Backend, loaded bool, err error) {
	was := ""
	if previous != nil {
		was = previous.Backend
	}
	if cfg.Backend != was && cfg.Backend != "" {
		if err := LoadBackend(cfg.Backend); err != nil {
			return nil, false, fmt.Errorf("interface backend switch to %q: %w", cfg.Backend, err)
		}
		loaded = true
	}
	b = GetBackend()
	if b == nil {
		return nil, loaded, errInterfaceConfigApplyNoBackendLoaded
	}
	return b, loaded, nil
}

// switchBack is run for a commit that changed the backend. The devices of previous are where the
// commit left them, on the backend before. It lacks only what the operations of the commit took
// there, so the apply of previous makes that again. The undo of each operation is dropped: it
// writes to a backend that is closed.
func (u *configUndo) switchBack(others otherOperations) error {
	u.cards = nil // They are of the backend that goes.
	b, _, err := backendFor(u.previous, u.refused)
	if err != nil {
		return err
	}
	u.backend = b
	if errs := applyAndPublish(u.previous, u.previous, b); len(errs) > 0 {
		return joinApplyErrors("interface rollback", errs)
	}
	others.drop()
	return nil
}

// leaveBackend goes back to the backend of previous after the apply of cfg failed, and answers
// failure with what went wrong on the way. It does nothing when both have one backend.
func leaveBackend(cfg, previous *ifaceConfig, others otherOperations, failure error) error {
	if !cfg.changesBackend(previous) {
		return failure
	}
	return errors.Join(failure, (&configUndo{refused: cfg, previous: previous}).switchBack(others))
}
