// Design: docs/architecture/core-design.md -- the sysctl section, how a config reaches the store
// Related: register.go -- the plugin whose config callbacks run the applier
// Related: operation.go -- the operation that applies the settings before a network instance
// Related: sysctl.go -- the store the settings are applied to
// Related: absent_settings.go -- the refusal of a setting whose key the kernel does not have

package sysctl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"sync"

	sysctlreg "github.com/ze-software/ze/internal/core/sysctl"
	"github.com/ze-software/ze/pkg/plugin/sdk"
)

var errSysctlConfigJSON = errors.New("sysctl: the config section is not valid JSON")

// configApplier brings the settings and the user profiles to a whole `sysctl` section, at
// startup, at a section apply and at an operation. It never reads the diff of a commit: the
// keys of a diff are paths, and a diff does not name the settings that stay.
//
// Safe for concurrent use.
type configApplier struct {
	store *store
	// started prepares the plugin for its first apply.
	started func()
	// emit tells the subscribers about each value that was written.
	emit func(applied []string)

	mu sync.Mutex
	// candidate is the section of the last accepted verify, nil when there is none.
	// One apply takes it, so it never serves a second commit.
	candidate *string
	// running is the section in effect, empty before the first one.
	running string
	// section undoes the last section apply. The SDK runs its rollback only while the
	// transaction of that apply is open.
	section func() error
	// operations holds the undo of the operation of each open transaction.
	operations map[string]func() error
	// displaced holds each built-in profile that a user profile replaced.
	displaced map[string]sysctlreg.ProfileDef
}

func newConfigApplier(s *store, started func(), emit func([]string)) *configApplier {
	return &configApplier{
		store:      s,
		started:    started,
		emit:       emit,
		operations: map[string]func() error{},
		displaced:  map[string]sysctlreg.ProfileDef{},
	}
}

// configure applies the section delivered at startup. No rollback follows it.
func (a *configApplier) configure(sections []sdk.ConfigSection) error {
	a.started()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.candidate = nil
	for _, section := range sections {
		if section.Root != configRoot {
			continue
		}
		_, err := a.applyCandidate(section.Data, a.store.applyConfigAtStart)
		return err
	}
	return nil
}

// verifySections checks the candidate and keeps it for the apply of the same commit. The
// engine delivers a removed `sysctl` section as an empty object, and leaves out one that did
// not change.
func (a *configApplier) verifySections(sections []sdk.ConfigSection) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.candidate = nil // A commit that stopped after its verify leaves one behind.
	if err := verifySettings(sections, a.store.mayWait); err != nil {
		return err
	}
	for _, section := range sections {
		if section.Root == configRoot {
			a.candidate = &section.Data
		}
	}
	return nil
}

// applySections applies the candidate of the last verify. The diff only says that the section
// changed.
func (a *configApplier) applySections([]sdk.ConfigDiffSection) error {
	a.started()
	a.mu.Lock()
	defer a.mu.Unlock()
	candidate := a.candidate
	a.candidate, a.section = nil, nil
	if candidate == nil {
		return sdk.ErrConfigApplyUnverified
	}
	undo, err := a.applyCandidate(*candidate, a.store.applyConfig)
	a.section = undo
	return err
}

func (a *configApplier) rollbackSections(string) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.candidate = nil
	undo := a.section
	a.section = nil
	// refuse-by-default: guards runSysctlPlugin -- no apply is open, or it undid itself, so nothing is left to undo
	if undo == nil {
		return nil
	}
	if err := undo(); err != nil {
		return err
	}
	a.store.log.Info("sysctl config rolled back")
	return nil
}

// applyCandidate replaces the profiles and the settings by those of candidate, and returns the
// undo of both. apply is the store's apply for this moment.
//
// When it fails it runs that undo itself, because the engine rolls back no apply that failed.
// An undo that fails too is returned beside the error, to be run again: for a section by the
// rollback that sdk.ErrRunningConfigLost asks for, for an operation by complete.
// Caller MUST hold a.mu.
func (a *configApplier) applyCandidate(candidate string, apply func(map[string]string) ([]string, []error)) (func() error, error) {
	if !json.Valid([]byte(candidate)) {
		return nil, errSysctlConfigJSON
	}
	previous, before := a.running, a.store.snapshotConfig()
	undo := func() error {
		a.replaceProfiles(candidate, previous)
		a.running = previous
		return a.store.rollbackConfig(before)
	}

	settings := parseSysctlConfig(candidate)
	a.replaceProfiles(previous, candidate)
	applied, errs := apply(settings)
	if len(errs) > 0 {
		for i, err := range errs {
			if absent, found := errors.AsType[*absentSettings](err); found {
				errs[i] = absent.refusal()
			}
		}
		err := fmt.Errorf("sysctl config: %w", errors.Join(errs...))
		if undoErr := undo(); undoErr != nil {
			return undo, sdk.RunningConfigLost(fmt.Errorf("%w; restoring the running settings: %w", err, undoErr), "", "")
		}
		return nil, err
	}
	a.running = candidate
	a.emit(applied)
	a.store.log.Info("sysctl config applied", "keys", len(settings), "changed", len(applied))
	return undo, nil
}

// replaceProfiles takes out the user profiles that only the section from holds and registers
// those of the section to. A built-in profile that a user profile replaced comes back with the
// end of that user profile. Caller MUST hold a.mu.
func (a *configApplier) replaceProfiles(from, to string) {
	next := parseSysctlProfileConfig(to)
	for _, profile := range parseSysctlProfileConfig(from) {
		if slices.ContainsFunc(next, func(kept sysctlreg.ProfileDef) bool { return kept.Name == profile.Name }) {
			continue
		}
		sysctlreg.DeregisterProfile(profile.Name)
		if builtin, replaced := a.displaced[profile.Name]; replaced {
			sysctlreg.RegisterProfile(builtin)
			delete(a.displaced, profile.Name)
		}
		a.store.log.Info("sysctl: deregistered user profile", "name", profile.Name)
	}
	for _, profile := range next {
		if current, found := sysctlreg.LookupProfile(profile.Name); found && current.Builtin {
			a.displaced[profile.Name] = current
		}
		sysctlreg.RegisterProfile(profile)
		a.store.log.Info("sysctl: registered user profile", "name", profile.Name, "keys", len(profile.Settings))
	}
}

func (a *configApplier) verifyOperation(input sdk.ConfigOperationVerifyInput) error { //nolint:gocritic // hugeParam: the SDK callback fixes the value signature.
	if !appliesSettings(input.Operation.Type) {
		return fmt.Errorf("%w: %s", errSysctlOperation, input.Operation.Type)
	}
	return nil
}

// applyOperation applies the section that the operation carries. It drops the candidate of the
// verify, because no section apply follows in this commit.
func (a *configApplier) applyOperation(input sdk.ConfigOperationApplyInput) (*sdk.ConfigOperationApplyOutput, error) { //nolint:gocritic // hugeParam: the SDK callback fixes the value signature.
	if !appliesSettings(input.Operation.Type) {
		return nil, fmt.Errorf("%w: %s", errSysctlOperation, input.Operation.Type)
	}
	a.started()
	a.mu.Lock()
	defer a.mu.Unlock()
	a.candidate = nil
	undo, err := a.applyCandidate(string(input.Operation.Params.Config), a.store.applyConfig)
	if undo != nil {
		// Beside an error there is an undo only when it ran and failed.
		a.operations[input.TransactionID] = undo
	}
	if err != nil {
		return nil, err
	}
	return &sdk.ConfigOperationApplyOutput{Status: "ok"}, nil
}

func (a *configApplier) rollbackOperation(input sdk.ConfigOperationRollbackInput) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	undo := a.operations[input.TransactionID]
	// refuse-by-default: guards runSysctlPlugin -- the apply of this transaction did not run, or undid itself
	if undo == nil {
		return nil
	}
	if err := undo(); err != nil {
		return err // The undo stays, for complete.
	}
	delete(a.operations, input.TransactionID)
	return nil
}

// commitOperation keeps the undo: a later step of the same reload can still fail.
func (a *configApplier) commitOperation(sdk.ConfigOperationCommitInput) error { return nil }

// complete ends a transaction. The engine sends it once, after the rollback of a refused one.
// Each interface of the config is there then, so a setting that still waits is written or reported.
// An undo that is still here has failed, or never ran: the engine sends no rollback for an
// operation whose answer came too late. So it runs here, for the last time. The entry goes
// whatever that run answers: no later callback names this transaction. After a failure the
// store still says which value the kernel has, so the next commit of the section writes the
// right one.
func (a *configApplier) complete(ctx context.Context, input sdk.ConfigCompleteInput) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	undo := a.operations[input.TransactionID]
	delete(a.operations, input.TransactionID)
	var err error
	if undo != nil && !input.Accepted {
		err = undo()
	}
	a.emit(a.store.allStarted())
	if err != nil {
		return fmt.Errorf("restoring the running sysctl settings at the end of the commit: %w", err)
	}
	return ctx.Err()
}
