// Design: docs/architecture/config/yang-config-design.md -- API session in-memory delta tracking and commit
// Overview: editor.go -- editor state and lifecycle
// Detail: editor_delta_conflicts.go -- stale conflict detection for API delta commits
// Detail: editor_delta_record.go -- in-memory mutation recorders for API delta mode
// Related: editor_commit.go -- shared stale conflict detection, replay, and candidate staging helpers
// Related: editor_draft.go -- structural operation replay and write-through semantics
package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/migration"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// deltaSessionUser and deltaSessionSource identify in-memory API session
	// delta records without writing any per-user change files on disk.
	deltaSessionUser   = "api"
	deltaSessionSource = "delta"

	deltaConflictModified  = "modified since session start"
	deltaConflictPresent   = "present"
	deltaConflictDelete    = "delete"
	deltaConflictCreated   = "entry created concurrently"
	deltaConflictCreateReq = "create entry"
)

var (
	deltaSessionID = (config.MetaEntry{User: deltaSessionUser, Source: deltaSessionSource}).SessionKey()

	errDeltaTrackingNotEnabled = errors.New("delta tracking is not enabled on this editor")
)

type deltaCommitPlan struct {
	committedContent string
	mergedContent    string
	mergedTree       *config.Tree
	mergedMeta       *config.MetaTree
	warnings         []string
	noOp             bool
}

// EnableDeltaTracking switches the editor into in-memory delta-tracking mode
// for API config sessions (REST, gRPC, and gNMI). It snapshots the opening
// configuration tree and tracks all subsequent edits in memory without writing
// any per-user change files to storage.
func (e *Editor) EnableDeltaTracking() {
	e.deltaTracking = true
	e.resetDeltaState()
}

// resetDeltaState re-initializes the opening tree snapshot and clears any
// recorded in-memory leaf deltas and structural operations.
func (e *Editor) resetDeltaState() {
	if e.tree != nil {
		e.deltaBaseTree = e.tree.Clone()
	} else {
		e.deltaBaseTree = config.NewTree()
	}
	e.deltaMeta = config.NewMetaTree()
	e.deltaOps = nil
	e.deltaSecrets = nil
}

// ClearCandidate removes any staged candidate revision from storage.
// When the editor has no backing store, it is a no-op and returns nil.
func (e *Editor) ClearCandidate() error {
	if e.store == nil {
		return nil
	}
	return storage.ClearCandidate(e.store, e.originalPath)
}

// StageDeltaCandidate reloads the latest committed configuration inside the
// storage lock, checks for STALE conflicts against this session's recorded
// delta (ignoring LIVE uncommitted drafts and never allowing origin.Force to
// bypass stale conflicts), replays the delta onto the latest committed tree,
// rejects masked secret placeholders, hashes plaintext passwords, runs
// validate and the management commit lockout guard against the actual merged
// candidate, and stages the merged candidate revision.
//
// When any conflict, validation error, lockout refusal, or storage error
// occurs, nothing is staged and the session's recorded delta remains intact.
func (e *Editor) StageDeltaCandidate(
	stamp time.Time,
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (content, version string, warnings []string, err error) {
	if e.session != nil {
		return "", "", nil, errSaveNotAllowedWithActiveSession
	}
	if !e.deltaTracking {
		return "", "", nil, errDeltaTrackingNotEnabled
	}
	if e.baseline != baselineRequired {
		return "", "", nil, errCreationNeedsSession
	}
	if e.store != nil && !e.looseFile {
		return e.stageDeltaCandidateStored(stamp, origin, validate)
	}
	committedContent, err := e.readDeltaCommittedContentStoreless()
	if err != nil {
		return "", "", nil, err
	}
	plan, err := e.prepareDeltaCommit(committedContent, origin, stamp, validate)
	if err != nil {
		return "", "", nil, err
	}
	return plan.mergedContent, stamp.UTC().Format(time.RFC3339Nano), plan.warnings, nil
}

func (e *Editor) stageDeltaCandidateStored(
	stamp time.Time,
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (content, version string, warnings []string, err error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return "", "", nil, fmt.Errorf("commit lock: %w", err)
	}
	released := false
	defer func() {
		if !released {
			guard.Release() //nolint:errcheck // Best effort unlock on all paths
		}
	}()

	committedData, err := storage.ReadActiveConfigWithGuard(e.store, guard, e.originalPath)
	if err != nil {
		return "", "", nil, fmt.Errorf("read config: %w", err)
	}
	plan, err := e.prepareDeltaCommit(string(committedData), origin, stamp, validate)
	if err != nil {
		return "", "", nil, err
	}
	stampStr, err := storage.WriteCandidateVersionWithGuard(e.store, guard, e.originalPath, []byte(plan.mergedContent), stamp)
	if err != nil {
		return "", "", nil, fmt.Errorf("failed to write candidate: %w", err)
	}
	if err := guard.Release(); err != nil {
		return "", "", nil, fmt.Errorf("commit unlock: %w", err)
	}
	released = true
	return plan.mergedContent, stampStr, plan.warnings, nil
}

// CommitDelta reloads the latest committed configuration, checks for STALE
// conflicts against this session's recorded delta (never bypassed by
// origin.Force), replays the delta onto the latest committed tree, rejects
// masked secret placeholders, hashes plaintext passwords, validates and checks
// the management commit lockout guard against the actual merged candidate, and
// publishes the merged result directly (used when no daemon reload hook is
// installed).
//
// On any refusal or error, nothing is persisted and the session's recorded
// delta remains intact.
func (e *Editor) CommitDelta(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) ([]string, error) {
	if e.session != nil {
		return nil, errSaveNotAllowedWithActiveSession
	}
	if !e.deltaTracking {
		return nil, errDeltaTrackingNotEnabled
	}
	if e.baseline != baselineRequired {
		return nil, errCreationNeedsSession
	}
	now := e.now()
	if e.store != nil && !e.looseFile {
		return e.commitDeltaStored(now, origin, validate)
	}
	committedContent, err := e.readDeltaCommittedContentStoreless()
	if err != nil {
		return nil, err
	}
	plan, err := e.prepareDeltaCommit(committedContent, origin, now, validate)
	if err != nil {
		return nil, err
	}
	if !plan.noOp {
		if e.commitWriter != nil {
			if err := e.commitWriter([]byte(plan.committedContent), []byte(plan.mergedContent)); err != nil {
				return nil, err
			}
		} else {
			hasFile, err := e.hasDeltaBackingFile()
			if err != nil {
				return nil, fmt.Errorf("stat config: %w", err)
			}
			if hasFile {
				if err := e.createBackup(plan.committedContent, nil); err != nil {
					return nil, fmt.Errorf("failed to create backup: %w", err)
				}
				if err := e.writeFile(e.originalPath, []byte(plan.mergedContent)); err != nil {
					return nil, fmt.Errorf("failed to write config: %w", err)
				}
			}
		}
	}
	if err := e.MarkCommittedContent(plan.mergedContent); err != nil {
		plan.warnings = append(plan.warnings, err.Error())
	}
	return plan.warnings, nil
}

func (e *Editor) commitDeltaStored(
	now time.Time,
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) ([]string, error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, fmt.Errorf("commit lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths

	committedData, err := storage.ReadActiveConfigWithGuard(e.store, guard, e.originalPath)
	if err != nil {
		return nil, fmt.Errorf("read config: %w", err)
	}
	plan, err := e.prepareDeltaCommit(string(committedData), origin, now, validate)
	if err != nil {
		return nil, err
	}
	if !plan.noOp {
		if err := e.createBackup(plan.committedContent, guard); err != nil {
			return nil, fmt.Errorf("backup: %w", err)
		}
		if err := e.publishCommitted(guard, []byte(plan.mergedContent)); err != nil {
			return nil, fmt.Errorf("write config: %w", err)
		}
	}

	e.originalContent = plan.mergedContent
	e.workingContent = plan.mergedContent
	e.tree = plan.mergedTree
	e.meta = plan.mergedMeta
	e.unknownLines = nil
	e.treeValid = true
	e.dirty.Store(false)
	e.deleteEditFileGuard(guard)
	e.resetDeltaState()
	return plan.warnings, nil
}

// VerifyDelta runs every check of StageDeltaCandidate and CommitDelta over the
// configuration that is committed now, and writes nothing. It answers that
// configuration and the one that the commit would publish. A refusal is the one
// the commit would give, a stale conflict (*contract.ConflictError) among them.
// WorkingContent MUST NOT be judged in its place: it lacks what another session
// committed since this one opened.
func (e *Editor) VerifyDelta(
	origin sourceaccess.CommitOrigin,
	validate func(previous, candidate string) error,
) (previous, candidate string, err error) {
	if e.session != nil {
		return "", "", errSaveNotAllowedWithActiveSession
	}
	if !e.deltaTracking {
		return "", "", errDeltaTrackingNotEnabled
	}
	if e.baseline != baselineRequired {
		return "", "", errCreationNeedsSession
	}
	var committed string
	if e.store != nil && !e.looseFile {
		committed, err = e.liveCommittedContent()
	} else {
		committed, err = e.readDeltaCommittedContentStoreless()
	}
	if err != nil {
		return "", "", err
	}
	plan, err := e.prepareDeltaCommit(committed, origin, e.now(), validate)
	if err != nil {
		return "", "", err
	}
	return plan.committedContent, plan.mergedContent, nil
}

func (e *Editor) readDeltaCommittedContentStoreless() (string, error) {
	hasFile, err := e.hasDeltaBackingFile()
	if err != nil {
		return "", fmt.Errorf("stat config: %w", err)
	}
	if !hasFile {
		return e.originalContent, nil
	}
	data, err := e.readFile(e.originalPath)
	if errors.Is(err, fs.ErrNotExist) {
		return e.originalContent, nil
	}
	if err != nil {
		return "", fmt.Errorf("read config: %w", err)
	}
	return string(data), nil
}

func (e *Editor) hasDeltaBackingFile() (bool, error) {
	if e.originalPath == "" {
		return false, nil
	}
	if e.originalPath == "-" {
		return false, nil
	}
	if e.looseFile {
		return true, nil
	}
	_, err := os.Stat(e.originalPath)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

// prepareDeltaCommit runs the complete conflict-check, merge, secret-guard,
// password-hashing, validation, and lockout-guard pipeline against the latest
// committed configuration without mutating editor state or storage.
func (e *Editor) prepareDeltaCommit(
	committedContent string,
	origin sourceaccess.CommitOrigin,
	stamp time.Time,
	validate func(previous, candidate string) error,
) (deltaCommitPlan, error) {
	if e.schema == nil {
		return deltaCommitPlan{}, errSchemaNotAvailable
	}

	committedTree, existingMeta, err := parseConfigWithFormat(committedContent, e.schema)
	if err != nil {
		if refusal := e.sessionLinesRefusal(committedContent); refusal != nil {
			return deltaCommitPlan{}, refusal
		}
		return deltaCommitPlan{}, fmt.Errorf("parse config: %w", err)
	}

	var warnings []string
	if config.DetectFormat(committedContent) == config.FormatHierarchical {
		if migration.NeedsMigration(committedTree) {
			result, migrateErr := migration.Migrate(committedTree)
			if migrateErr == nil {
				committedTree = result.Tree
			} else {
				var skipped textbuf.Buffer
				warnings = append(warnings, skipped.Str("tree migration skipped: ").Str(migrateErr.Error()).String())
			}
		}
	}

	var myEntries []config.SessionEntry
	if e.deltaMeta != nil {
		myEntries = e.deltaMeta.SessionEntriesOrdered(e.schema, deltaSessionID, e.tree)
	}
	myOps := filterStructuralOps(e.deltaOps, deltaSessionID)

	// Stale conflict detection runs unconditionally: origin.Force covers
	// non-lockout risk warnings only and never bypasses stale commit conflicts.
	conflicts, err := e.deltaStaleConflicts(committedTree, myOps, myEntries)
	if err != nil {
		return deltaCommitPlan{}, err
	}
	if len(conflicts) > 0 {
		return deltaCommitPlan{}, &contract.ConflictError{Conflicts: conflicts}
	}

	var previousMap map[string]any
	if !origin.LocalVerified && !origin.Confirmed {
		previousMap = config.LockoutMap(committedTree, e.schema)
	}

	mergedTree := committedTree.Clone()
	noOp := len(myEntries) == 0 && len(myOps) == 0
	if !noOp {
		applyEntries := func() error {
			if _, err := e.applyCommitEntries(mergedTree, myEntries); err != nil {
				return err
			}
			e.applyDeltaStoredSecrets(mergedTree, myEntries)
			return nil
		}
		if err := e.applyStructuralOpsAroundEntries(mergedTree, myOps, nil, applyEntries, nil); err != nil {
			return deltaCommitPlan{}, err
		}
	}

	if err := config.RejectMaskedEdit(mergedTree, e.schema); err != nil {
		return deltaCommitPlan{}, err
	}
	hashed, err := e.applyPasswordHashing(mergedTree)
	if err != nil {
		return deltaCommitPlan{}, fmt.Errorf("hash password: %w", err)
	}
	warnings = append(warnings, config.PasswordWeaknessWarnings(hashed)...)
	myEntries = dropPlaintextPasswordEntries(myEntries)

	rtChanged, err := e.expandRouteTargetBoth(mergedTree)
	if err != nil {
		return deltaCommitPlan{}, fmt.Errorf("expand route-target both: %w", err)
	}
	myEntries = dropEphemeralRouteTargetBothEntries(myEntries, e.schema)

	if len(hashed) > 0 {
		noOp = false
	}
	if rtChanged {
		noOp = false
	}

	mergedMeta := existingMeta
	var mergedContent string
	switch {
	case noOp:
		mergedContent = committedContent
	case config.DetectFormat(committedContent) == config.FormatSetMeta:
		commitMeta, err := buildCommitMeta(existingMeta, nil, deletionsOfLists(mergedTree, e.schema, myEntries), myOps, deltaSessionUser, stamp, e.schema)
		if err != nil {
			return deltaCommitPlan{}, err
		}
		mergedMeta = commitMeta
		mergedContent = config.FormatSchemaStamp() + config.SerializeSetWithMeta(mergedTree, commitMeta, e.schema)
	default:
		mergedContent = config.SerializeStamped(mergedTree, e.schema)
	}

	if validate != nil {
		if err := validate(committedContent, mergedContent); err != nil {
			return deltaCommitPlan{}, err
		}
	}
	if err := e.validateStagedTree(mergedTree); err != nil {
		return deltaCommitPlan{}, err
	}
	if !origin.LocalVerified && !origin.Confirmed {
		if err := sourceaccess.CheckCommitLockout(origin, previousMap, config.LockoutMap(mergedTree, e.schema)); err != nil {
			return deltaCommitPlan{}, err
		}
	}

	return deltaCommitPlan{
		committedContent: committedContent,
		mergedContent:    mergedContent,
		mergedTree:       mergedTree,
		mergedMeta:       mergedMeta,
		warnings:         warnings,
		noOp:             noOp,
	}, nil
}

// applyDeltaStoredSecrets re-attaches $9$ encoded secret text recorded during
// deltaSet so replayed secret leaves serialize byte-for-byte.
func (e *Editor) applyDeltaStoredSecrets(tree *config.Tree, entries []config.SessionEntry) {
	if len(e.deltaSecrets) == 0 {
		return
	}
	for _, se := range entries {
		if se.Entry.Member != "" {
			continue
		}
		if se.Entry.Value == "" {
			continue
		}
		if len(se.Path) == 0 {
			continue
		}
		stored, ok := e.deltaSecrets[se.Path.String()]
		if !ok {
			continue
		}
		if stored == "" {
			continue
		}
		parentPath := se.Path[:len(se.Path)-1]
		leafName := se.Path[len(se.Path)-1]
		if target := walkPath(tree, e.schema, parentPath); target != nil {
			keepStoredSecret(target, leafName, stored)
		}
	}
}
