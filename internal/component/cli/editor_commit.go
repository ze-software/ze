// Design: docs/architecture/config/yang-config-design.md — per-session commit, discard, discard session
// Overview: editor_draft.go — write-through draft protocol
// Related: editor_walk.go — schema-aware tree/meta walking used by commit/discard

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/migration"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/sourceaccess"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// CommitSession commits the current session's changes to config.conf.
// First saves (change file → draft), then applies draft to config.conf.
// Returns a CommitResult with conflicts (if any) or the number of applied changes.
func (e *Editor) CommitSession() (*CommitResult, error) {
	return e.commitSession(false, sourceaccess.LocalCommitOrigin())
}

// CommitSessionWithOrigin commits the current session's changes after checking
// the management commit lockout guard for origin before backup or publication.
func (e *Editor) CommitSessionWithOrigin(origin sourceaccess.CommitOrigin) (*CommitResult, error) {
	return e.commitSession(false, origin)
}

// commitSession is CommitSession, and with force CommitSessionForce: a LIVE or
// STALE conflict then applies instead of refusing (AC-32).
//
//nolint:cyclop // commit protocol has inherently many steps
func (e *Editor) commitSession(force bool, origin sourceaccess.CommitOrigin) (*CommitResult, error) {
	if e.session == nil {
		return nil, errNoSessionSet
	}
	if err := e.checkCommitBaseline(); err != nil {
		return nil, err
	}

	// Check for live conflicts before saving (scanning change files).
	overlaps, err := e.liveOverlaps()
	if err != nil {
		return nil, fmt.Errorf("commit conflict check: %w", err)
	}
	if len(overlaps) > 0 && !force {
		return &CommitResult{Conflicts: overlapConflicts(overlaps)}, nil
	}
	if !force {
		conflicts, err := e.structuralPreSaveConflicts()
		if err != nil {
			return nil, fmt.Errorf("commit structural preflight: %w", err)
		}
		if len(conflicts) != 0 {
			return &CommitResult{Conflicts: conflicts}, nil
		}
	}

	// Save: apply change file → draft.
	if err := e.SaveDraft(); err != nil {
		return nil, fmt.Errorf("commit save: %w", err)
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, fmt.Errorf("commit lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths

	// Read and parse config.conf (committed).
	committedData, err := e.readCommittedForCommit(guard)
	if err != nil {
		return nil, err
	}
	committedContent := string(committedData)
	committedTree, existingMeta, err := parseConfigWithFormat(committedContent, e.schema)
	if err != nil {
		return nil, fmt.Errorf("parse config: %w", err)
	}

	// Apply tree structure migrations if the committed config is hierarchical.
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

	// Read and parse draft (created by SaveDraft above).
	draftPath := DraftPath(e.originalPath)
	draftData, err := guard.ReadFile(draftPath)
	if errors.Is(err, fs.ErrNotExist) {
		// No draft means SaveDraft had nothing to save.
		return &CommitResult{Applied: 0}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read draft %s: %w", draftPath, err)
	}
	setParser := config.NewSetParser(e.schema)
	draftTree, draftMeta, err := setParser.ParseWithMeta(string(draftData))
	if err != nil {
		return nil, fmt.Errorf("parse draft: %w", err)
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	_, _, changeOps, err := e.readChangeFile(guard, changePath)
	if err != nil {
		return nil, err
	}

	// Find my changes from the draft metadata and preserved structural ops.
	myEntries := draftMeta.SessionEntriesOrdered(e.schema, e.session.ID, draftTree)
	myOps := filterStructuralOps(changeOps, e.session.ID)
	if len(myEntries) == 0 && len(myOps) == 0 {
		return &CommitResult{Applied: 0}, nil
	}
	myOps = withoutCommittedSources(e.schema, committedTree, myOps)

	// Check for stale conflicts (committed changed since editing).
	conflicts, err := structuralOpConflicts(committedTree, e.schema, myOps)
	if err != nil {
		return nil, fmt.Errorf("commit structural changes: %w", err)
	}
	conflicts = append(conflicts, e.memberOpConflicts(committedTree, myOps, myEntries)...)
	stale, err := e.entryStaleConflicts(committedTree, myOps, myEntries)
	if err != nil {
		return nil, err
	}
	conflicts = append(conflicts, stale...)

	if len(conflicts) > 0 && !force {
		return &CommitResult{Conflicts: conflicts}, nil
	}

	var previousMap map[string]any
	if !origin.LocalVerified && !origin.Confirmed {
		previousMap = config.LockoutMap(committedTree, e.schema)
	}

	// No conflicts, or force overrides them: apply my changes to committed tree.
	applyEntries := func() error {
		_, err := e.applyCommitEntries(committedTree, myEntries)
		return err
	}
	if err := e.applyStructuralOpsAroundEntries(committedTree, myOps, applyEntries, nil); err != nil {
		return nil, err
	}
	applied := len(myEntries) + len(myOps)

	// Fail closed if a secret leaf holds the display placeholder: a masked
	// `show config` pasted back must never clobber the stored secret. The guard
	// reads config.LeafHoldsSecret, so ze:sensitive counts as well as ze:bcrypt.
	if err := config.RejectMaskedSecretLeaves(committedTree, e.schema); err != nil {
		return nil, err
	}

	// Hash any plaintext-password siblings of ze:bcrypt leaves into their
	// canonical form and remove the plaintext. Junos-style one-way commit
	// so the serialized config never carries plaintext. Drop the matching
	// SessionEntries so commit metadata does not record orphan annotations
	// for a leaf that no longer exists in the tree.
	hashed, err := e.applyPasswordHashing(committedTree)
	if err != nil {
		return nil, fmt.Errorf("hash password: %w", err)
	}
	// A weak password is already hashed and set by the time we read this. The
	// commit succeeds and the operator is told, which is the whole contract of
	// the weakness policy.
	warnings = append(warnings, config.PasswordWeaknessWarnings(hashed)...)
	myEntries = dropPlaintextPasswordEntries(myEntries)

	if err := e.validateStagedTree(committedTree); err != nil {
		return nil, err
	}
	if !origin.LocalVerified && !origin.Confirmed {
		if err := sourceaccess.CheckCommitLockout(origin, previousMap, config.LockoutMap(committedTree, e.schema)); err != nil {
			return nil, err
		}
	}

	now := time.Now()
	commitMeta, err := buildCommitMeta(existingMeta, draftMeta, myEntries, myOps, e.session.User, now, e.schema)
	if err != nil {
		return nil, err
	}
	committedText := config.SerializeSetWithMeta(committedTree, commitMeta, e.schema)
	if err := e.refuseEmptyCreation(committedText); err != nil {
		return nil, err
	}

	// Create backup before overwriting config.conf. It runs after the checks
	// above so a refused commit leaves no backup of a config it did not change.
	// A first commit has nothing to back up: its history starts with itself.
	if e.baseline != baselineAbsent {
		if err := e.createBackup(string(committedData), guard); err != nil {
			return nil, fmt.Errorf("backup: %w", err)
		}
	}

	// Write committed tree to config.conf.
	committedOutput := config.FormatSchemaStamp() + committedText
	if err := e.publishCommitted(guard, []byte(committedOutput)); err != nil {
		return nil, fmt.Errorf("write config: %w", err)
	}
	e.markCommitted()

	// Publication already happened: failed cleanup is a warning on that commit.
	if err := e.cleanupSessionFiles(guard); err != nil {
		warnings = append(warnings, sessionCleanupWarning(err).Error())
	}

	// Update in-memory state to the committed config and clear any stale dirty
	// markers or saved edit snapshots from the pre-commit working tree.
	e.originalContent = committedOutput
	e.workingContent = committedOutput
	e.tree = committedTree
	e.meta = commitMeta
	e.dirty.Store(false)
	e.deleteEditFileGuard(guard)

	// A forced commit owes the overridden users their discard (AC-32). The
	// config file is written, so a failure here is a warning on the commit
	// that applied, never a failed commit.
	if err := e.discardOverridden(guard, overlaps); err != nil {
		warnings = append(warnings, overriddenNotDiscarded(err).Error())
	}

	return &CommitResult{Applied: applied, Warnings: warnings}, nil
}

// publishCommitted writes the committed config where the next reader looks
// for it. A config with a recorded active version is read through that
// version, so the commit is recorded as a new active version; the plain file
// is written with it. A config with no recorded version is the plain file
// alone. Writing only the plain file of a versioned config left the next
// session reading the version from before this commit, and its own commit
// then dropped this one. A commit that creates the config records a version
// too, so its history starts with it; the version is durable before the active
// pointer names it, and the plain file follows the pointer.
func (e *Editor) publishCommitted(guard storage.WriteGuard, committed []byte) error {
	versioned, err := storage.HasActiveVersionWithGuard(e.store, guard, e.originalPath)
	if err != nil {
		return err
	}
	record := versioned
	if e.baseline == baselineAbsent {
		record = true
	}
	if record {
		_, err := storage.CommitConfigWithGuard(e.store, guard, e.originalPath, committed)
		return err
	}
	return guard.WriteFile(e.originalPath, committed, 0o600)
}

// CommitSessionCandidate merges the current session's changes into a staged
// candidate version instead of overwriting the active config file. Session
// draft/change files are left intact until MarkCommittedContent confirms the
// daemon promoted the candidate.
func (e *Editor) CommitSessionCandidate(stamp time.Time) (*CommitResult, string, error) {
	return e.commitSessionCandidate(stamp, false, sourceaccess.LocalCommitOrigin())
}

// CommitSessionCandidateWithOrigin merges the current session's changes into a
// staged candidate version after checking the management commit lockout guard
// for origin before writing the candidate.
func (e *Editor) CommitSessionCandidateWithOrigin(stamp time.Time, origin sourceaccess.CommitOrigin) (*CommitResult, string, error) {
	return e.commitSessionCandidate(stamp, false, origin)
}

// commitSessionCandidate is CommitSessionCandidate, and with force
// CommitSessionCandidateForce. The overridden users' entries are discarded only
// when MarkCommittedContent confirms the daemon took the candidate, so a reload
// that fails discards nothing.
//
//nolint:cyclop,funlen // Mirrors CommitSession's conflict and merge protocol.
func (e *Editor) commitSessionCandidate(stamp time.Time, force bool, origin sourceaccess.CommitOrigin) (*CommitResult, string, error) {
	if e.session == nil {
		return nil, "", errNoSessionSet
	}

	// Each candidate commit decides its own overrides: a previous forced
	// candidate whose reload failed must not discard anything later.
	e.overridden = nil
	if err := e.checkCommitBaseline(); err != nil {
		return nil, "", err
	}
	overlaps, err := e.liveOverlaps()
	if err != nil {
		return nil, "", fmt.Errorf("commit conflict check: %w", err)
	}
	if len(overlaps) > 0 && !force {
		return &CommitResult{Conflicts: overlapConflicts(overlaps)}, "", nil
	}
	if !force {
		conflicts, err := e.structuralPreSaveConflicts()
		if err != nil {
			return nil, "", fmt.Errorf("commit structural preflight: %w", err)
		}
		if len(conflicts) != 0 {
			return &CommitResult{Conflicts: conflicts}, "", nil
		}
	}

	if err := e.SaveDraft(); err != nil {
		return nil, "", fmt.Errorf("commit save: %w", err)
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, "", fmt.Errorf("commit lock: %w", err)
	}
	released := false
	defer func() {
		if !released {
			guard.Release() //nolint:errcheck // Best effort unlock on all paths
		}
	}()

	committedData, err := e.readCommittedForCommit(guard)
	if err != nil {
		return nil, "", err
	}
	committedContent := string(committedData)
	committedTree, existingMeta, err := parseConfigWithFormat(committedContent, e.schema)
	if err != nil {
		return nil, "", fmt.Errorf("parse config: %w", err)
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

	draftPath := DraftPath(e.originalPath)
	draftData, err := guard.ReadFile(draftPath)
	if errors.Is(err, fs.ErrNotExist) {
		// No draft means SaveDraft had nothing to save.
		return &CommitResult{Applied: 0}, "", nil
	}
	if err != nil {
		return nil, "", fmt.Errorf("read draft %s: %w", draftPath, err)
	}
	setParser := config.NewSetParser(e.schema)
	draftTree, draftMeta, err := setParser.ParseWithMeta(string(draftData))
	if err != nil {
		return nil, "", fmt.Errorf("parse draft: %w", err)
	}

	changePath := ChangePath(e.originalPath, e.session.User)
	_, _, changeOps, err := e.readChangeFile(guard, changePath)
	if err != nil {
		return nil, "", err
	}

	myEntries := draftMeta.SessionEntriesOrdered(e.schema, e.session.ID, draftTree)
	myOps := filterStructuralOps(changeOps, e.session.ID)
	if len(myEntries) == 0 && len(myOps) == 0 {
		return &CommitResult{Applied: 0}, "", nil
	}
	myOps = withoutCommittedSources(e.schema, committedTree, myOps)

	conflicts, err := structuralOpConflicts(committedTree, e.schema, myOps)
	if err != nil {
		return nil, "", fmt.Errorf("commit structural changes: %w", err)
	}
	conflicts = append(conflicts, e.memberOpConflicts(committedTree, myOps, myEntries)...)
	stale, err := e.entryStaleConflicts(committedTree, myOps, myEntries)
	if err != nil {
		return nil, "", err
	}
	conflicts = append(conflicts, stale...)

	if len(conflicts) > 0 && !force {
		return &CommitResult{Conflicts: conflicts}, "", nil
	}

	var previousMap map[string]any
	if !origin.LocalVerified && !origin.Confirmed {
		previousMap = config.LockoutMap(committedTree, e.schema)
	}

	applyEntries := func() error {
		_, err := e.applyCommitEntries(committedTree, myEntries)
		return err
	}
	if err := e.applyStructuralOpsAroundEntries(committedTree, myOps, applyEntries, nil); err != nil {
		return nil, "", err
	}
	applied := len(myEntries) + len(myOps)

	if err := config.RejectMaskedSecretLeaves(committedTree, e.schema); err != nil {
		return nil, "", err
	}
	hashed, err := e.applyPasswordHashing(committedTree)
	if err != nil {
		return nil, "", fmt.Errorf("hash password: %w", err)
	}
	warnings = append(warnings, config.PasswordWeaknessWarnings(hashed)...)
	myEntries = dropPlaintextPasswordEntries(myEntries)

	if err := e.validateStagedTree(committedTree); err != nil {
		return nil, "", err
	}
	if !origin.LocalVerified && !origin.Confirmed {
		if err := sourceaccess.CheckCommitLockout(origin, previousMap, config.LockoutMap(committedTree, e.schema)); err != nil {
			return nil, "", err
		}
	}

	commitMeta, err := buildCommitMeta(existingMeta, draftMeta, myEntries, myOps, e.session.User, stamp, e.schema)
	if err != nil {
		return nil, "", err
	}
	committedText := config.SerializeSetWithMeta(committedTree, commitMeta, e.schema)
	if err := e.refuseEmptyCreation(committedText); err != nil {
		return nil, "", err
	}
	committedOutput := config.FormatSchemaStamp() + committedText
	if _, err := storage.WriteCandidateVersionWithGuard(e.store, guard, e.originalPath, []byte(committedOutput), stamp); err != nil {
		return nil, "", fmt.Errorf("write candidate: %w", err)
	}

	if err := guard.Release(); err != nil {
		return nil, "", fmt.Errorf("commit unlock: %w", err)
	}
	released = true

	e.overridden = overlaps
	e.dirty.Store(true)

	return &CommitResult{Applied: applied, Warnings: warnings}, committedOutput, nil
}

// applyCommitEntries applies this session's entries to the committed tree and
// returns how many landed. An entry it cannot apply fails the whole commit,
// naming the entry: skipping it would report success over a dropped edit.
func (e *Editor) applyCommitEntries(committedTree *config.Tree, myEntries []config.SessionEntry) (int, error) {
	for _, se := range myEntries {
		pathParts := se.Path
		if len(pathParts) == 0 {
			return 0, errSessionEntryHasNoPath
		}
		leafName := pathParts[len(pathParts)-1]
		parentPath := pathParts[:len(pathParts)-1]
		if err := e.applySessionEntryToTree(committedTree, parentPath, leafName, se.Entry); err != nil {
			return 0, fmt.Errorf("commit apply %s: %w", se.Path, err)
		}
	}
	return len(myEntries), nil
}

// validateStagedTree runs the injected pre-commit validator over the tree the
// commit is about to write. Both CommitSession and CommitSessionCandidate call
// it, immediately before they stage anything.
//
// SaveDraft validates a DIFFERENT tree: the shared draft base plus this
// session's entries. A commit writes the COMMITTED file plus this session's
// entries. The two agree only while no other session holds a saved draft, so
// the draft check can answer about a config that is never written while the
// config that IS written goes unchecked. Validating here makes the checked
// config and the staged config the same tree.
//
// A nil validator is a GUARD, not an empty branch left by accident. The SSH CLI
// editor injects nothing and validates through Model.validator instead
// (internal/component/cli/validator.go, ValidateTransition), so nil means "this
// caller validates elsewhere" and MUST stay a no-op. The web editor injects
// config/cli.ValidateContent (cmd/ze/hub/editor_adapter.go, newEditorFactory),
// which is how the web reaches infra.ValidateBGPPeers. With the BGP engine
// compiled out that seam is nil and the peer pipeline reports nothing, so the
// commit behaves exactly as it did before this check existed.
func (e *Editor) validateStagedTree(tree *config.Tree) error {
	if e.preCommitValidate == nil {
		return nil
	}
	if err := e.preCommitValidate(config.Serialize(tree, e.schema)); err != nil {
		return fmt.Errorf("validation: %w", err)
	}
	return nil
}

var (
	// errVerifyNoValidator refuses VerifySession on an editor given no
	// validator: answering "valid" without checking would be a false answer.
	errVerifyNoValidator = errors.New("commit verify: this editor holds no validator")
	// errVerifyNoTree refuses VerifySession when the working config did not
	// parse, so there is no tree to validate.
	errVerifyNoTree = errors.New("commit verify: the working configuration did not parse")
)

// VerifySession runs the injected validator over the session's view, which is
// the committed config with this session's changes replayed, the tree a
// commit stages while no other commit lands in between, and writes nothing
// (AC-26). The web editor answers `commit verify` with it; the SSH editor
// validates through Model.validator instead (cmdCommitVerify).
func (e *Editor) VerifySession() error {
	if e.preCommitValidate == nil {
		return errVerifyNoValidator
	}
	if !e.treeValid {
		return errVerifyNoTree
	}
	return e.validateStagedTree(e.tree)
}

// LockoutConfigMaps returns the previous committed and current candidate config
// maps for the management commit lockout guard (config.LockoutMapProvider).
func (e *Editor) LockoutConfigMaps() (previous, candidate map[string]any, err error) {
	if !e.treeValid {
		return nil, nil, errVerifyNoTree
	}
	if e.tree == nil {
		return nil, nil, errVerifyNoTree
	}
	candidate = config.LockoutMap(e.tree, e.schema)
	if strings.TrimSpace(e.originalContent) != "" {
		prevTree, _, parseErr := parseConfigWithFormat(e.originalContent, e.schema)
		if parseErr == nil && prevTree != nil {
			previous = config.LockoutMap(prevTree, e.schema)
		}
	}
	return previous, candidate, nil
}

func (e *Editor) cleanupCommittedSession() error {
	if e.session == nil {
		return nil
	}
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("commit applied, but its session cleanup could not lock the config: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort cleanup after successful commit

	cleanupErr := e.cleanupSessionFiles(guard)

	// The daemon took a forced candidate: the overridden users' entries go now.
	// Like the rest of this cleanup it cannot fail the commit, which has landed,
	// so a failure is returned for the caller to report beside the success.
	overlaps := e.overridden
	e.overridden = nil
	if err := e.discardOverridden(guard, overlaps); err != nil {
		cleanupErr = errors.Join(cleanupErr, overriddenNotDiscarded(err))
	}
	if cleanupErr != nil {
		return sessionCleanupWarning(cleanupErr)
	}
	return nil
}

// DiscardSessionPath discards this session's changes at the given path.
// A nil path drops this session's saved and unsaved intent. Other sessions
// retain their ownership in the shared draft and per-account change file.
func (e *Editor) DiscardSessionPath(path []string) error {
	if e.session == nil {
		return errNoSessionSet
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("discard lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths

	changePath := ChangePath(e.originalPath, e.session.User)
	canonical, err := config.CanonicalEditPath(e.schema, path)
	if err != nil {
		return fmt.Errorf("discard address: %w", err)
	}
	pathPrefix := config.FormatEditPath(canonical)
	changeTree, changeMeta, beforeOps, err := e.readChangeFile(guard, changePath)
	if err != nil {
		if pathPrefix != "" {
			return err
		}
		if !errors.Is(err, errChangeFileUnparsable) {
			return err
		}
		// The CLI retains its explicit escape from a corrupt change file.
		// Browser callers refuse the unreadable audit snapshot before this
		// point. Unknown ownership cannot be selectively retained here.
		if _, err := e.discardSavedSessionPath(guard, e.session.ID, pathPrefix, nil); err != nil {
			return fmt.Errorf("discard saved changes: %w", err)
		}
		if err := guard.Remove(changePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return fmt.Errorf("discard remove change: %w", err)
		}
		return e.acceptCommittedView(guard)
	}

	if _, err := e.discardSavedSessionPath(guard, e.session.ID, pathPrefix, beforeOps); err != nil {
		return fmt.Errorf("discard saved changes: %w", err)
	}

	startsOver := pathPrefix == ""
	if startsOver {
		if err := e.dropChangeFileSession(guard, e.session.ID, changePath, changeTree, changeMeta, beforeOps); err != nil {
			return err
		}
	} else {
		// Partial discard: remove matching entries from change file.
		changeOps := beforeOps

		myEntries := changeMeta.SessionEntries(e.schema, e.session.ID)
		for _, se := range myEntries {
			within, err := config.EditPathHasPrefix(e.schema, se.Path.String(), pathPrefix)
			if err != nil {
				return err
			}
			if !within {
				continue
			}
			pathParts := se.Path
			if len(pathParts) == 0 {
				continue
			}
			leafName := pathParts[len(pathParts)-1]
			parentPath := pathParts[:len(pathParts)-1]
			metaTarget := walkOrCreateMeta(changeMeta, e.schema, parentPath)
			metaTarget.RemoveSessionEntry(leafName, e.session.ID)
			// Also remove the value from the change tree so it is not serialized back.
			// Member entries remove only their own member: Delete would wipe the
			// whole leaf-list, dropping other sessions' members from the tree and
			// leaving them to the serializer's orphan-intent fallback (which emits
			// a duplicate line via writeDeleteMetaLines until the next round trip).
			if treeTarget := walkPath(changeTree, e.schema, parentPath); treeTarget != nil {
				if se.Entry.Member == "" {
					treeTarget.Delete(leafName)
				} else {
					treeTarget.RemoveMultiValueMember(leafName, se.Entry.Member)
				}
			}
		}
		filteredOps := make([]config.StructuralOp, 0, len(changeOps))
		for i := range changeOps {
			if changeOps[i].SessionKey() != e.session.ID {
				filteredOps = append(filteredOps, changeOps[i])
				continue
			}
			discard, err := structuralOpUnderDiscard(e.schema, changeOps[i], pathPrefix)
			if err != nil {
				return fmt.Errorf("discard ownership: %w", err)
			}
			if !discard {
				filteredOps = append(filteredOps, changeOps[i])
			}
		}
		changeOps, err = e.dropIdleSources(guard, changeMeta, filteredOps, e.session.ID)
		if err != nil {
			return fmt.Errorf("discard emptied entries: %w", err)
		}
		if err := e.pruneDiscardedCreations(guard, changePath, beforeOps, changeOps, changeMeta); err != nil {
			return fmt.Errorf("discard created entries: %w", err)
		}

		// The changes that are left keep their baseline. The discard of the
		// last one ends it, as a discard of all does.
		tracked := e.baseline != baselineRequired
		if !tracked {
			tracked = changeMeta.Baseline(e.session.ID) != config.ChangeBaselineExisting
		}
		if tracked {
			pending, err := e.sessionPending(guard, changeMeta, changeOps)
			if err != nil {
				return fmt.Errorf("discard: %w", err)
			}
			if !pending {
				changeMeta.DropBaseline(e.session.ID)
				startsOver = true
			}
		}

		// Check if any sessions have remaining entries (not just this session —
		// ChangePath is per-user, so multiple sessions from the same user share a file).
		if changeFileEmpty(changeMeta, changeOps) {
			if err := guard.Remove(changePath); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return fmt.Errorf("discard remove change: %w", err)
			}
		} else {
			output := config.SerializeChangeFile(changeTree, changeMeta, changeOps, e.schema)
			if err := guard.WriteFile(changePath, []byte(output), 0o600); err != nil {
				return fmt.Errorf("discard write change: %w", err)
			}
		}
	}

	if startsOver {
		// No change of this session is left, so it starts over from the
		// configuration as it is now.
		return e.acceptCommittedView(guard)
	}
	return e.reloadSessionView(guard)
}

// reloadSessionView rebuilds the editor's working tree from disk: the base
// (the draft if one exists, else the committed config) with every pending
// change in this user's change file replayed over it. Every edit writes
// through to the change file, so the rebuilt tree loses nothing the user did;
// it drops what the change file no longer holds, which a partial discard or
// another user's forced commit (AC-32) removed. The caller MUST hold guard.
func (e *Editor) reloadSessionView(guard storage.WriteGuard) error {
	changePath := ChangePath(e.originalPath, e.session.User)

	// Cannot use readDraftOrConfig here because its fallback clones e.tree,
	// which still holds what was removed. Read the committed config directly.
	draftPath := DraftPath(e.originalPath)
	var baseTree *config.Tree
	var baseMeta *config.MetaTree
	var err error
	if draftData, draftErr := guard.ReadFile(draftPath); draftErr == nil {
		baseTree, baseMeta, err = config.NewSetParser(e.schema).ParseWithMeta(string(draftData))
		if err != nil {
			return fmt.Errorf("reload parse draft: %w", err)
		}
	} else {
		committedData, readErr := e.readCommitted(guard)
		if readErr != nil {
			return fmt.Errorf("reload read config: %w", readErr)
		}
		baseTree, baseMeta, err = parseEditingConfig(string(committedData), e.schema)
		if err != nil {
			return fmt.Errorf("reload parse config: %w", err)
		}
	}

	// Replay what remains in the change file. A removed file replays nothing.
	changeTree, changeMeta, changeOps, err := e.readChangeFile(guard, changePath)
	if err != nil {
		return err
	}
	replay, err := e.prepareDraftReplay(guard, baseTree, baseMeta, changeOps, e.allSessionEntries(changeMeta))
	if err != nil {
		return fmt.Errorf("reload prepare replay: %w", err)
	}
	applyEntries := func() error {
		for _, se := range replay.entries {
			parent := se.Path[:len(se.Path)-1]
			if err := e.applySessionEntryToTree(baseTree, parent, se.Path[len(se.Path)-1], se.Entry); err != nil {
				return err
			}
		}
		for _, sid := range changeMeta.AllSessions() {
			for _, se := range changeMeta.SessionEntriesOrdered(e.schema, sid, changeTree) {
				pathParts := se.Path
				if len(pathParts) == 0 {
					continue
				}
				leafName := pathParts[len(pathParts)-1]
				parentPath := pathParts[:len(pathParts)-1]
				if err := e.applySessionEntryToTree(baseTree, parentPath, leafName, se.Entry); err != nil {
					return err
				}
				metaTarget := walkOrCreateMeta(baseMeta, e.schema, parentPath)
				metaTarget.SetEntry(leafName, se.Entry)
			}
		}
		return nil
	}
	if err := e.applyReplayOpsAroundEntries(baseTree, replay.ops, applyEntries, true, nil); err != nil {
		return fmt.Errorf("reload %w", err)
	}
	if err := e.positionCreatedEntries(baseTree, replay.positions); err != nil {
		return fmt.Errorf("reload position creations: %w", err)
	}

	// Refresh originalContent from disk to capture external commits.
	committedData, readErr := e.readCommitted(guard)
	if readErr != nil {
		return fmt.Errorf("reload read config: %w", readErr)
	}
	if e.viewScope.isolatesSession() {
		committedTree, _, err := parseEditingConfig(string(committedData), e.schema)
		if err != nil {
			return fmt.Errorf("reload parse committed candidate: %w", err)
		}
		baseTree, err = e.projectSessionTree(committedTree, baseTree, baseMeta, filterStructuralOps(changeOps, e.session.ID))
		if err != nil {
			return err
		}
	}
	e.originalContent = string(committedData)

	e.tree = baseTree
	e.meta = baseMeta
	// Dirty while the change file still holds entries. Use the guard's Has,
	// not e.store.Exists: the latter re-locks the store and deadlocks while
	// this guard holds the write lock (same class as the CommitSession bug).
	// A file that holds only new-config or mixed-config lines holds no entry.
	dirty := guard.Has(changePath)
	if len(changeMeta.BaselineSessions()) != 0 {
		dirty = changeFileHoldsIntent(changeMeta, changeOps)
	}
	e.dirty.Store(dirty)
	return nil
}

// appendStructuralOpConflict appends the stale conflict (if any) for one
// rename op against the freshly parsed committed tree: its source and
// destination keys. Member ops are judged by memberOpConflicts, and other op
// types have no commit-time staleness to detect.
func appendStructuralOpConflict(conflicts []Conflict, committedTree *config.Tree, schema *config.Schema, op config.StructuralOp) []Conflict {
	if op.Type != config.StructuralOpRename {
		return conflicts
	}
	if conflict := renameStaleConflict(committedTree, schema, op); conflict != nil {
		conflicts = append(conflicts, *conflict)
	}
	return conflicts
}

// entryStaleConflicts answers a stale conflict for each whole-leaf entry of
// this session whose committed value moved since the session read it: the
// commit holds neither the value the entry replaced nor the value it sets.
// Leaf-list member entries skip the check, because adding or removing one
// member never contests the whole leaf (AC-7); member ops are judged by
// memberOpConflicts. An entry below a list entry this session renamed lives
// at the new key, which the committed tree does not hold yet, so its
// committed value is read at the path the session's renames started from.
func (e *Editor) entryStaleConflicts(committedTree *config.Tree, ops []config.StructuralOp, entries []config.SessionEntry) ([]Conflict, error) {
	var conflicts []Conflict
	for _, se := range entries {
		if se.Entry.Member != "" {
			continue
		}
		pathParts := se.Path
		myValue := se.Entry.Value

		original, err := committedPathOf(e.schema, ops, pathParts)
		if err != nil {
			return nil, err
		}
		committedValue := getValueAtPath(committedTree, e.schema, original)
		isStale := myValue != committedValue &&
			((se.Entry.Previous != "" && committedValue != se.Entry.Previous) ||
				(se.Entry.Previous == "" && committedValue != ""))
		if !isStale {
			continue
		}
		// Three raw leaf values reach the operator's terminal here: what
		// this session set, what the commit holds, and what was there
		// before. The report still names the path, so the operator learns
		// that the leaf is contested without reading a credential.
		conflicts = append(conflicts, Conflict{
			Path:          se.Path.String(),
			Type:          ConflictStale,
			MyValue:       config.DisplayValueAtPath(e.schema, pathParts, myValue),
			OtherValue:    config.DisplayValueAtPath(e.schema, pathParts, committedValue),
			PreviousValue: config.DisplayValueAtPath(e.schema, pathParts, se.Entry.Previous),
		})
	}
	return conflicts, nil
}

// committedPathOf maps a session-view address back through its renames, keeping
// quoted keys and complete multi-leaf entry identities intact.
func committedPathOf(schema *config.Schema, ops []config.StructuralOp, path []string) ([]string, error) {
	for i := range slices.Backward(ops) {
		op := &ops[i]
		if op.Type != config.StructuralOpRename {
			continue
		}
		target, err := structuralEntryTokens(schema, *op, op.NewKey)
		if err != nil {
			return nil, err
		}
		source, err := structuralEntryTokens(schema, *op, op.OldKey)
		if err != nil {
			return nil, err
		}
		path, err = config.RebaseEditTokens(schema, path, target, source)
		if err != nil {
			return nil, err
		}
	}
	return path, nil
}

// memberOpConflicts replays the session's ops and entries on a copy of
// committedTree, in the order the commit applies them
// (applyStructuralOpsAroundEntries), and answers a stale conflict for each
// member op that finds, at its turn, no member to toggle or no reference to
// insert beside: a concurrent commit removed it. Judging each op on the tree
// it will really meet is what lets a member the session added, by an entry or
// by an earlier insert, count as present. Without this pre-scan the apply
// step would abort the whole commit with a raw `"member" not found` error
// instead of returning a resolvable conflict. A replay that fails for another
// reason stops here, and the commit's own apply reports that error.
func (e *Editor) memberOpConflicts(committedTree *config.Tree, ops []config.StructuralOp, entries []config.SessionEntry) []Conflict {
	if !slices.ContainsFunc(ops, isMemberOp) {
		return nil
	}
	tree := committedTree.Clone()
	var conflicts []Conflict
	// refusedInserts holds the member path of each insert refused so far. A
	// later toggle of that member finds it absent only because its insert was
	// refused, and the insert's fix already drops the toggle with it (one
	// discard path names both), so it reports no second conflict.
	var refusedInserts []string
	check := func(tree *config.Tree, op config.StructuralOp) bool {
		if !isMemberOp(op) {
			return true
		}
		conflict := memberOpStaleConflict(tree, e.schema, op)
		if conflict == nil {
			return true
		}
		if slices.Contains(refusedInserts, op.SourcePath(e.schema)) {
			return false
		}
		if op.Type == config.StructuralOpInsertMember {
			refusedInserts = append(refusedInserts, op.SourcePath(e.schema))
		}
		conflicts = append(conflicts, *conflict)
		return false
	}
	applyEntries := func() error {
		_, err := e.applyCommitEntries(tree, entries)
		return err
	}
	if err := e.applyStructuralOpsAroundEntries(tree, ops, applyEntries, check); err != nil {
		return conflicts
	}
	return conflicts
}

// isMemberOp reports whether op names one leaf-list member.
func isMemberOp(op config.StructuralOp) bool {
	// Only the three member ops name a leaf-list member.
	//exhaustive:ignore
	switch op.Type {
	case config.StructuralOpInsertMember, config.StructuralOpDeactivateMember, config.StructuralOpActivateMember:
		return true
	}
	return false
}

// memberOpStaleConflict answers the stale conflict for one member op about to
// apply to tree, or nil when it applies. A deactivated reference is a member
// that holds its place in the list, so an insert beside it applies, as it does
// in the view. A member already present makes an insert a no-op, so its
// reference does not matter then.
func memberOpStaleConflict(tree *config.Tree, schema *config.Schema, op config.StructuralOp) *Conflict {
	change := op.PendingChange(schema)
	target := walkPath(tree, schema, op.ParentPath)
	if target == nil {
		return &Conflict{
			Path:       change.Path,
			Type:       ConflictStale,
			MyValue:    change.Summary(schema),
			OtherValue: "path removed",
			Fix:        memberOpFix(change.Path, op.NewKey, "drops the change; the commit no longer holds the path"),
		}
	}
	present, _ := target.MultiValueMemberState(op.ListName, op.NewKey)
	if op.Type != config.StructuralOpInsertMember {
		if present {
			return nil
		}
		return &Conflict{
			Path:          change.Path,
			Type:          ConflictStale,
			MyValue:       change.Summary(schema),
			OtherValue:    "member removed",
			PreviousValue: op.NewKey,
			Fix:           memberOpFix(change.Path, op.NewKey, "drops the toggle, or add the member back before you commit"),
		}
	}
	if present {
		return nil
	}
	if op.Position != config.InsertBefore && op.Position != config.InsertAfter {
		return nil
	}
	if refPresent, _ := target.MultiValueMemberState(op.ListName, op.OldKey); refPresent {
		return nil
	}
	return &Conflict{
		Path:          change.Path,
		Type:          ConflictStale,
		MyValue:       insertSummary(change.Path, op),
		OtherValue:    "insert reference removed",
		PreviousValue: op.OldKey,
		Fix:           memberOpFix(change.Path, op.NewKey, "drops the insert and your other changes to that member; then insert it beside one the commit holds"),
	}
}

// insertSummary answers an insert member op as the operator typed it,
// `insert <path> <member> <position> [<reference>]`. The pending-change form
// of an insert is a set of the member, which on a bracket leaf-list reads as
// replacing the whole list, so a conflict on an insert names the insert.
func insertSummary(path string, op config.StructuralOp) string {
	var tb textbuf.Buffer
	tb.Str("insert ").Str(path).Byte(' ').Str(op.NewKey).Byte(' ').Str(op.Position)
	if op.Position == config.InsertBefore || op.Position == config.InsertAfter {
		tb.Byte(' ').Str(op.OldKey)
	}
	return tb.String()
}

// memberOpFix answers the resolution of a stale member op: the discard
// command that drops exactly this op, since a member op's discard path is the
// leaf-list path and the member, followed by what that does.
func memberOpFix(path, member, effect string) string {
	var tb textbuf.Buffer
	return tb.Str("discard ").Str(path).Byte(' ').Str(member).Byte(' ').Str(effect).String()
}

func renameStaleConflict(committedTree *config.Tree, schema *config.Schema, op config.StructuralOp) *Conflict {
	parentPath := op.ParentPath
	target := walkPath(committedTree, schema, parentPath)
	if target == nil {
		return &Conflict{
			Path:       op.SourcePath(schema),
			Type:       ConflictStale,
			MyValue:    op.PendingChange(schema).Summary(schema),
			OtherValue: "rename source path missing",
		}
	}
	entries := target.GetList(op.ListName)
	if entries == nil || entries[op.OldKey] == nil {
		return &Conflict{
			Path:       op.SourcePath(schema),
			Type:       ConflictStale,
			MyValue:    op.PendingChange(schema).Summary(schema),
			OtherValue: "rename source missing",
		}
	}
	if op.OldKey != op.NewKey && entries[op.NewKey] != nil {
		return &Conflict{
			Path:       op.DestinationPath(schema),
			Type:       ConflictStale,
			MyValue:    op.PendingChange(schema).Summary(schema),
			OtherValue: "rename destination already exists",
		}
	}
	return nil
}

// structuralOpUnderDiscard reports whether a `discard <pathPrefix>` drops op:
// only when one of op's own paths lies at or under the prefix. The reverse
// containment does not count: a rename of the entry above the discarded path
// is another change the session still holds, and dropping it would move the
// session's remaining edits back to the old key.
func structuralOpUnderDiscard(schema *config.Schema, op config.StructuralOp, pathPrefix string) (bool, error) {
	within, err := config.EditPathHasPrefix(schema, op.SourcePath(schema), pathPrefix)
	if err != nil || within {
		return within, err
	}
	return config.EditPathHasPrefix(schema, op.DestinationPath(schema), pathPrefix)
}

// dropChangeFileSession removes every leaf and structural operation sessionID
// holds from a parsed change file, then publishes the remainder: the other
// sessions of the same account share the file and keep theirs. The caller
// MUST hold guard, and tree, meta and ops MUST be changePath as read under it.
func (e *Editor) dropChangeFileSession(guard storage.WriteGuard, sessionID, changePath string, tree *config.Tree, meta *config.MetaTree, ops []config.StructuralOp) error {
	if err := e.consumeChangeEntriesOf(tree, meta, sessionID, nil); err != nil {
		return fmt.Errorf("discard session entries: %w", err)
	}
	kept := slices.DeleteFunc(slices.Clone(ops), func(op config.StructuralOp) bool {
		return op.SessionKey() == sessionID
	})
	// Prune while ownership still exists, so a failed write is retryable.
	if err := e.pruneDiscardedCreations(guard, changePath, ops, kept, meta); err != nil {
		return fmt.Errorf("discard created entries: %w", err)
	}
	if err := e.writeChangeFileRemainder(guard, changePath, tree, meta, kept); err != nil {
		return fmt.Errorf("discard remaining changes: %w", err)
	}
	return nil
}

// errDiscardOwnSession refuses `discard session` of the caller's own session:
// it is for another session's changes, and `discard all` drops your own
// while the session stays open.
func errDiscardOwnSession(sessionID string) error {
	var tb textbuf.Buffer
	return opererr.New(tb.Str("cannot discard own session ").Str(sessionID).String(),
		"discard session drops the pending changes of another editing session; your own changes are dropped with discard all",
		cmdDiscard+" "+cmdAll)
}

// errDiscardUnknownSession refuses an id that no editing session holds, so
// a mistyped id never reads as a discard that happened.
func errDiscardUnknownSession(sessionID string) error {
	var tb textbuf.Buffer
	return opererr.New(tb.Str("no editing session ").Str(sessionID).Str(" holds pending changes, so there is nothing to discard").String(),
		"discard session takes a session id exactly as show sessions lists it",
		showSessionsCommand)
}

// DiscardOtherSession answers `discard session <id>`: it drops every pending
// change the editing session sessionID holds, as that session's own
// `discard all` would: its leaves and structural operations in its account's
// change file, and its saved ownership in the draft. It closes no connection.
// Sessions of one account share that change file, so the account's other
// sessions keep their changes. The caller's own session is refused (discard
// all drops its changes), and so is an id that no session holds. A store
// failure is returned, never reported as a discard.
func (e *Editor) DiscardOtherSession(sessionID string) error {
	if e.session == nil {
		return errNoSessionSet
	}
	if sessionID == e.session.ID {
		return errDiscardOwnSession(sessionID)
	}
	// A session id is "user@origin%time" (NewEditSession).
	user, _, found := strings.Cut(sessionID, "@")
	if !found {
		return errDiscardUnknownSession(sessionID)
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("discard session lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort unlock on all paths

	changePath := ChangePath(e.originalPath, user)
	changeTree, changeMeta, ops, err := e.readChangeFile(guard, changePath)
	if err != nil {
		return fmt.Errorf("discard session %s: %w", sessionID, err)
	}
	held := changeMeta.HasSession(sessionID)
	if !held {
		held = slices.ContainsFunc(ops, func(op config.StructuralOp) bool { return op.SessionKey() == sessionID })
	}
	// The draft is read even when the change file holds the session: a session
	// that saved keeps its saved changes there. A false answer wrote nothing.
	saved, err := e.discardSavedSessionPath(guard, sessionID, "", ops)
	if err != nil {
		return fmt.Errorf("discard session %s: %w", sessionID, err)
	}
	if !held {
		if !saved {
			return errDiscardUnknownSession(sessionID)
		}
		if changeMeta.Baseline(sessionID) == config.ChangeBaselineExisting {
			return e.reloadSessionView(guard)
		}
	}
	if err := e.dropChangeFileSession(guard, sessionID, changePath, changeTree, changeMeta, ops); err != nil {
		return fmt.Errorf("discard session %s: %w", sessionID, err)
	}
	return e.reloadSessionView(guard)
}

// plaintextPasswordLeafPrefix is the leaf-name prefix used by the Junos-style
// auto-hash convention; entries targeting these leaves are dropped from the
// commit metadata after ApplyPasswordHashing removes the leaves from the tree.
// Mirror of password_hash.go's plaintextPrefix.
const plaintextPasswordLeafPrefix = "plaintext-"

// dropPlaintextPasswordEntries filters out SessionEntry records whose final
// path segment starts with "plaintext-". Called after ApplyPasswordHashing so
// commit metadata does not annotate a leaf that no longer exists in the tree.
//
// Returns a new slice; the input is not mutated. Callers should expect the
// length to drop by one for each plaintext-* entry; the relative order of
// the remaining entries is preserved.
//
// The "plaintext-" prefix matches the convention enforced by
// config.ApplyPasswordHashing -- a future YANG schema author who names a
// non-bcrypt-companion leaf "plaintext-foo" would have it dropped from
// commit metadata here. No such leaf exists today.
func dropPlaintextPasswordEntries(entries []config.SessionEntry) []config.SessionEntry {
	out := make([]config.SessionEntry, 0, len(entries))
	for _, se := range entries {
		parts := se.Path
		if len(parts) > 0 && strings.HasPrefix(parts[len(parts)-1], plaintextPasswordLeafPrefix) {
			continue
		}
		out = append(out, se)
	}
	return out
}

// buildCommitMeta creates metadata for the committed config.conf.
// Starts from existing committed metadata (preserving prior commit annotations),
// overlays with the committer's entries, and copies non-session metadata from draft.
func buildCommitMeta(existingMeta, draftMeta *config.MetaTree, myEntries []config.SessionEntry, myOps []config.StructuralOp, user string, commitTime time.Time, schema *config.Schema) (*config.MetaTree, error) {
	// Start from existing committed metadata to preserve prior annotations.
	commitMeta := config.NewMetaTree()
	if existingMeta != nil {
		commitMeta = existingMeta.Clone()
	}
	if _, err := applyStructuralOpsToMeta(commitMeta, schema, myOps, true, nil); err != nil {
		return nil, err
	}

	// For each committed entry, record user and time (no session, no previous).
	// This overwrites any prior metadata for leaves this session changed, so
	// the leaf's annotations are removed first: SetEntry replaces only an entry
	// of the same user and time, and an earlier commit's annotation left beside
	// the new one carries the value its line was parsed with, which the
	// serializer then prints as a `set` line of its own before the current one.
	// For whole-leaf deletes (Value="" and no member), nothing is recorded in
	// their place, never a tombstone -- deleted leaves don't need metadata in
	// the committed config. Member operations (add or remove of one leaf-list
	// member) annotate the leaf like a set: the leaf still exists with its
	// remaining members.
	for _, se := range myEntries {
		pathParts := se.Path
		if len(pathParts) == 0 {
			continue
		}
		leafName := pathParts[len(pathParts)-1]
		parentPath := pathParts[:len(pathParts)-1]
		target := walkOrCreateMeta(commitMeta, schema, parentPath)
		target.RemoveEntry(leafName)
		if se.Entry.Value == "" && se.Entry.Member == "" {
			continue
		}
		target.SetEntry(leafName, config.MetaEntry{
			User: user,
			Time: commitTime,
		})
	}

	// Copy metadata from draft for non-session entries (hand-written lines).
	copyNonSessionMeta(commitMeta, draftMeta)

	return commitMeta, nil
}

// copyNonSessionMeta copies entries without session IDs from src to dst.
// Uses AllEntries to iterate all entries per leaf (not just the last),
// preserving any hand-written metadata that might have multiple entries.
func copyNonSessionMeta(dst, src *config.MetaTree) {
	if src == nil {
		return
	}

	for name, entries := range src.AllEntries() {
		for _, entry := range entries {
			if entry.Source == "" {
				if _, exists := dst.GetEntry(name); !exists {
					dst.SetEntry(name, entry)
				}
			}
		}
	}

	for name, child := range src.Containers() {
		dstChild := dst.GetOrCreateContainer(name)
		copyNonSessionMeta(dstChild, child)
	}

	for key, child := range src.Lists() {
		dstChild := dst.GetOrCreateListEntry(key)
		copyNonSessionMeta(dstChild, child)
	}
}
