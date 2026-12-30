// Design: docs/architecture/config/yang-config-design.md — per-session commit, discard, discard session
// Overview: editor_draft.go — write-through draft protocol
// Related: editor_commit_questions.go -- what a commit asks before it saves, and again under its lock
// Related: editor_walk.go — schema-aware tree/meta walking used by commit/discard

package cli

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/cli/contract"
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
// STALE conflict then applies instead of refusing (AC-32), except over a change
// that does not fit the committed configuration (AC-33).
//
//nolint:cyclop // commit protocol has inherently many steps
func (e *Editor) commitSession(force bool, origin sourceaccess.CommitOrigin) (*CommitResult, error) {
	if e.session == nil {
		return nil, errNoSessionSet
	}
	conflicts, err := e.askBeforeCommit(force, false)
	if err != nil {
		return nil, err
	}
	if len(conflicts) != 0 {
		return &CommitResult{Conflicts: conflicts}, nil
	}

	// Save: apply change file → draft.
	if err := e.SaveDraft(); err != nil {
		return nil, fmt.Errorf("commit save: %w", err)
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return nil, fmt.Errorf("commit lock: %w", err)
	}
	defer guard.Release() //nolint:errcheck // For the refusals; a commit that was published has released it by then
	earlier, err := e.settleForCommit(guard, force)
	if err != nil {
		return nil, err
	}

	// Read and parse config.conf (committed).
	committedData, err := e.readCommittedForCommit(guard)
	if err != nil {
		return nil, err
	}
	committedTree, existingMeta, warnings, err := e.parseForCommit(string(committedData))
	if err != nil {
		return nil, err
	}

	// Read and parse draft (created by SaveDraft above).
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return nil, fmt.Errorf("commit: %w", err)
	}
	if !saved.present {
		// No draft means SaveDraft had nothing to save.
		return &CommitResult{Applied: 0}, nil
	}
	draftTree, draftMeta := saved.tree, saved.meta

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

	// Ask again: anybody can have changed something since the first look.
	asked, err := e.commitQuestions(guard, &commitMerge{tree: committedTree, entries: myEntries, ops: myOps})
	if err != nil {
		return nil, err
	}
	conflicts, err = e.refusedQuestions(asked, force, earlier)
	if err != nil {
		return nil, err
	}
	if len(conflicts) != 0 {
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
	if err := e.applyStructuralOpsAroundEntries(committedTree, myOps, &typedChanges{entries: myEntries, guard: guard}, applyEntries, nil); err != nil {
		return nil, e.unfitAfter(earlier, err)
	}
	applied := len(myEntries) + len(myOps)

	// Fail closed if a secret leaf holds the display placeholder: a masked
	// `show config` pasted back must never clobber the stored secret. The guard
	// reads config.LeafHoldsSecret, so ze:sensitive counts as well as ze:bcrypt.
	if err := config.RejectMaskedEdit(committedTree, e.schema); err != nil {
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

	if _, err := e.expandRouteTargetBoth(committedTree); err != nil {
		return nil, fmt.Errorf("expand route-target both: %w", err)
	}
	myEntries = dropEphemeralRouteTargetBothEntries(myEntries, e.schema)

	if err := e.validateStagedTree(committedTree); err != nil {
		return nil, err
	}
	if !origin.LocalVerified && !origin.Confirmed {
		if err := sourceaccess.CheckCommitLockout(origin, previousMap, config.LockoutMap(committedTree, e.schema)); err != nil {
			return nil, err
		}
	}

	now := time.Now()
	commitMeta, err := buildCommitMeta(existingMeta, draftMeta, deletionsOfLists(committedTree, e.schema, myEntries), myOps, e.session.User, now, e.schema)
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
	note, err := e.notePublication(guard, []byte(committedOutput), asked.overlaps)
	if err != nil {
		return nil, err
	}
	if err := e.publishCommitted(guard, []byte(committedOutput)); err != nil {
		warning, err := e.resolveFailedCommit(guard, note, fmt.Errorf("write config: %w", err), nil)
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, warning)
	}

	// Publication already happened, so what fails here is a warning on a commit
	// that applied. A forced one takes what it overrode from its owners (AC-32).
	cleanupErr, overriddenErr := e.cleanupCommit(guard, asked.overlaps)
	if cleanupErr != nil {
		warnings = append(warnings, e.sessionCleanupWarning(cleanupErr).Error())
	}
	if overriddenErr != nil {
		warnings = append(warnings, overriddenErr.Error())
	}
	e.deleteEditFileGuard(guard)

	// The release can be what writes all of the above to the disk. When it fails,
	// what is stored says whether the commit happened.
	if releaseErr := guard.Release(); releaseErr != nil {
		warning, err := e.settleStaged(note, fmt.Errorf("commit unlock: %w", releaseErr))
		if err != nil {
			return nil, err
		}
		warnings = append(warnings, warning)
	}
	e.markCommitted()

	// Update in-memory state to the committed config and clear any stale dirty
	// markers from the pre-commit working tree.
	e.originalContent = committedOutput
	e.workingContent = committedOutput
	e.tree = committedTree
	e.meta = commitMeta
	e.dirty.Store(false)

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

	conflicts, err := e.askBeforeCommit(force, true)
	if err != nil {
		return nil, "", err
	}
	if len(conflicts) != 0 {
		return &CommitResult{Conflicts: conflicts}, "", nil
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
	earlier, err := e.settleForCommit(guard, force)
	if err != nil {
		return nil, "", err
	}

	committedData, err := e.readCommittedForCommit(guard)
	if err != nil {
		return nil, "", err
	}
	committedTree, existingMeta, warnings, err := e.parseForCommit(string(committedData))
	if err != nil {
		return nil, "", err
	}

	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return nil, "", fmt.Errorf("commit: %w", err)
	}
	if !saved.present {
		// No draft means SaveDraft had nothing to save.
		return &CommitResult{Applied: 0}, "", nil
	}
	draftTree, draftMeta := saved.tree, saved.meta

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

	asked, err := e.commitQuestions(guard, &commitMerge{tree: committedTree, entries: myEntries, ops: myOps})
	if err != nil {
		return nil, "", err
	}
	conflicts, err = e.refusedQuestions(asked, force, earlier)
	if err != nil {
		return nil, "", err
	}
	if len(conflicts) != 0 {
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
	if err := e.applyStructuralOpsAroundEntries(committedTree, myOps, &typedChanges{entries: myEntries, guard: guard}, applyEntries, nil); err != nil {
		return nil, "", e.unfitAfter(earlier, err)
	}
	applied := len(myEntries) + len(myOps)

	if err := config.RejectMaskedEdit(committedTree, e.schema); err != nil {
		return nil, "", err
	}
	hashed, err := e.applyPasswordHashing(committedTree)
	if err != nil {
		return nil, "", fmt.Errorf("hash password: %w", err)
	}
	warnings = append(warnings, config.PasswordWeaknessWarnings(hashed)...)
	myEntries = dropPlaintextPasswordEntries(myEntries)

	if _, err := e.expandRouteTargetBoth(committedTree); err != nil {
		return nil, "", fmt.Errorf("expand route-target both: %w", err)
	}
	myEntries = dropEphemeralRouteTargetBothEntries(myEntries, e.schema)

	if err := e.validateStagedTree(committedTree); err != nil {
		return nil, "", err
	}
	if !origin.LocalVerified && !origin.Confirmed {
		if err := sourceaccess.CheckCommitLockout(origin, previousMap, config.LockoutMap(committedTree, e.schema)); err != nil {
			return nil, "", err
		}
	}

	commitMeta, err := buildCommitMeta(existingMeta, draftMeta, deletionsOfLists(committedTree, e.schema, myEntries), myOps, e.session.User, stamp, e.schema)
	if err != nil {
		return nil, "", err
	}
	committedText := config.SerializeSetWithMeta(committedTree, commitMeta, e.schema)
	if err := e.refuseEmptyCreation(committedText); err != nil {
		return nil, "", err
	}
	committedOutput := config.FormatSchemaStamp() + committedText
	if err := e.clearLeftCandidate(guard); err != nil {
		return nil, "", err
	}
	note, err := e.notePublication(guard, []byte(committedOutput), asked.overlaps)
	if err != nil {
		return nil, "", err
	}
	if _, err := storage.WriteCandidateVersionWithGuard(e.store, guard, e.originalPath, []byte(committedOutput), stamp); err != nil {
		warning, err := e.resolveFailedCommit(guard, note, fmt.Errorf("write candidate: %w", err), nil)
		if err != nil {
			return nil, "", err
		}
		warnings = append(warnings, warning)
	}

	// Release frees the lock whatever it answers. What it could not write can
	// still count as staged for this process, so the commit is settled like one
	// that the daemon refused: nobody else would clear its candidate.
	releaseErr := guard.Release()
	released = true
	if releaseErr != nil {
		warning, err := e.settleStaged(note, fmt.Errorf("commit unlock: %w", releaseErr))
		if err != nil {
			return nil, "", err
		}
		warnings = append(warnings, warning)
	}

	e.overridden, e.staged = asked.overlaps, &note
	e.dirty.Store(true)

	return &CommitResult{Applied: applied, Warnings: warnings}, committedOutput, nil
}

// parseForCommit parses the committed text strictly, and migrates a hierarchical
// one. A migration that fails is a warning, and the tree is then as it was read.
func (e *Editor) parseForCommit(content string) (*config.Tree, *config.MetaTree, []string, error) {
	tree, meta, err := parseConfigWithFormat(content, e.schema)
	if err != nil {
		if refusal := e.sessionLinesRefusal(content); refusal != nil {
			return nil, nil, nil, refusal
		}
		return nil, nil, nil, fmt.Errorf("parse config: %w", err)
	}
	if config.DetectFormat(content) != config.FormatHierarchical {
		return tree, meta, nil, nil
	}
	if !migration.NeedsMigration(tree) {
		return tree, meta, nil, nil
	}
	result, err := migration.Migrate(tree)
	if err != nil {
		var skipped textbuf.Buffer
		return tree, meta, []string{skipped.Str("tree migration skipped: ").Str(err.Error()).String()}, nil
	}
	return result.Tree, meta, nil, nil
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
// SaveDraft validates a DIFFERENT tree, although it too is the committed
// configuration with this session's changes alone: a save leaves out a change
// that does not fit, and a commit refuses it. Validating here makes the checked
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

// VerifySession runs the injected validator over the tree that a commit of this
// session would stage now, and writes no configuration (AC-26). It takes the text
// of CommitCandidate, never the view: the view can be older than the commit of a
// colleague. It then prepares the tree as commitSession does before it validates.
// The web editor runs it in `commit verify`; the SSH editor validates through
// Model.validator instead (cmdCommitVerify).
//
// Like the commit it refuses beside an earlier one that still runs or did not
// finish, and it answers the questions of the commit (CommitCandidate).
func (e *Editor) VerifySession() error {
	if e.preCommitValidate == nil {
		return errVerifyNoValidator
	}
	if !e.treeValid {
		return errVerifyNoTree
	}
	content, err := e.CommitCandidate(false)
	if err != nil {
		return err
	}
	tree, _, _, err := e.parseForCommit(content)
	if err != nil {
		return err
	}
	if err := config.RejectMaskedEdit(tree, e.schema); err != nil {
		return err
	}
	if _, err := e.applyPasswordHashing(tree); err != nil {
		return fmt.Errorf("hash password: %w", err)
	}
	if _, err := e.expandRouteTargetBoth(tree); err != nil {
		return fmt.Errorf("expand route-target both: %w", err)
	}
	return e.validateStagedTree(tree)
}

// LockoutConfigMaps returns the maps that the management commit lockout guard
// compares (config.LockoutMapProvider): the configuration that is committed now,
// and the one that this commit would publish. In a session that is the text of
// CommitCandidate, never the view: a list that a colleague committed since can
// lock this session out, and the view does not have it. It refuses as the commit
// would. Without a session the commit writes the view.
//
// Each session commit and each API commit runs the guard itself, under the lock
// that it publishes with. An editor that tracks a delta MUST NOT use this: only
// prepareDeltaCommit knows what its commit publishes.
func (e *Editor) LockoutConfigMaps() (previous, candidate map[string]any, err error) {
	if !e.treeValid {
		return nil, nil, errVerifyNoTree
	}
	if e.tree == nil {
		return nil, nil, errVerifyNoTree
	}
	published := e.tree
	if e.session != nil {
		var content string
		if content, err = e.CommitCandidate(false); err != nil {
			return nil, nil, err
		}
		if published, _, _, err = e.parseForCommit(content); err != nil {
			return nil, nil, err
		}
	}
	candidate = config.LockoutMap(published, e.schema)
	committed, err := e.liveCommittedContent()
	if err != nil {
		return nil, nil, err
	}
	if strings.TrimSpace(committed) != "" {
		prevTree, _, parseErr := parseConfigWithFormat(committed, e.schema)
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
	e.staged = nil
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return fmt.Errorf("commit applied, but its session cleanup could not lock the config: %w", err)
	}
	defer guard.Release() //nolint:errcheck // Best effort cleanup after successful commit

	// The daemon took a forced candidate: what it overrode goes now. Like the rest
	// of this cleanup it cannot fail the commit, which has landed, so a failure is
	// returned for the caller to report beside the success.
	overlaps := e.overridden
	e.overridden = nil
	cleanupErr, overriddenErr := e.cleanupCommit(guard, overlaps)
	if cleanupErr != nil {
		cleanupErr = e.sessionCleanupWarning(cleanupErr)
	}
	return errors.Join(cleanupErr, overriddenErr)
}

// DiscardPending runs one discard command. A discard that would take pending
// changes from another session, with an entry that a rename or a copy of the
// discarded session made, answers a *contract.DiscardQuestion and changes
// nothing. A request with Force confirms it: the changes go, and their owners
// are told.
//
// warning is empty, or what the discard could not finish. The discard then
// happened all the same, and the next command of the owner finishes it.
//
// A path that takes nothing answers contract.ErrNothingDiscarded, also when the
// discard finished an earlier command of the account first. The number of pending
// changes does not tell it: a discarded deletion can bring as many settings back.
//
// A request with Saved removes a saved draft that nobody can read (discardSaved).
// What TakeDiscardAudit then answers is for the audit log.
func (e *Editor) DiscardPending(request contract.DiscardRequest) (warning string, err error) {
	if e.session == nil {
		return "", errNoSessionSet
	}
	e.discardAudit = ""
	switch {
	case request.Saved:
		warning, err = e.discardSaved(request)
	case request.Session != "":
		warning, err = e.discardOther(request)
	default:
		warning, err = e.discardOwn(request)
	}
	if err != nil {
		e.discardAudit = "" // A row is only for a discard that is reported as done.
	}
	return warning, err
}

// DiscardSessionPath is DiscardPending for this session's changes at or under
// path, or all of them for a nil path. It confirms nothing, so it can answer the
// question. A path that has no change is no error: none is there afterward either.
func (e *Editor) DiscardSessionPath(path []string) error {
	_, err := e.DiscardPending(contract.DiscardRequest{Path: path})
	if errors.Is(err, contract.ErrNothingDiscarded) {
		return nil
	}
	return err
}

// discardOwn drops this session's saved and unsaved changes at the path of
// request, or all of them. Other sessions keep theirs in the shared draft and in
// the change file of the account, but for what a confirmed request takes.
//
// It is also the way out of a change file that nobody can read. Without a path it
// drops every unsaved change in it, whichever session of the account made it, and
// what the other sessions saved is written back from the draft (savedChanges).
func (e *Editor) discardOwn(request contract.DiscardRequest) (warning string, err error) {
	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return "", fmt.Errorf("discard lock: %w", err)
	}
	defer func() { warning, err = e.releaseDiscard(guard, warning, err) }()

	canonical, err := config.CanonicalEditPath(e.schema, request.Path)
	if err != nil {
		return "", fmt.Errorf("discard address: %w", err)
	}
	if last := len(canonical) - 1; last > 0 {
		// A member is stored in one spelling, and typed in any.
		canonical[last] = e.normalizeLeafListMember(canonical[:last-1], canonical[last-1], canonical[last])
	}
	pathPrefix := config.FormatEditPath(canonical)
	if _, err := e.settle(guard); err != nil {
		if !errors.Is(err, errChangeFileUnparsable) {
			return "", fmt.Errorf("discard saved changes: %w", e.discardSavedFailure(err))
		}
		if pathPrefix != "" {
			return "", err
		}
	}
	damaged := false
	files := resumeFiles{path: ChangePath(e.originalPath, e.session.User)}
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if err != nil {
		if pathPrefix != "" {
			return "", err
		}
		if !errors.Is(err, errChangeFileUnparsable) {
			return "", err
		}
		damaged = true
	}
	files.saved, err = e.readSavedDraft(guard)
	if err != nil {
		return "", fmt.Errorf("discard saved changes: %w", e.discardSavedFailure(err))
	}
	if damaged {
		// Browser callers refuse the unreadable audit snapshot before this point.
		files.tree = config.NewTree()
		files.meta, files.ops, err = e.savedChanges(files.saved, e.session.User)
		if err != nil {
			return "", fmt.Errorf("discard saved changes: %w", e.discardSavedFailure(err))
		}
	}
	if files.saved.stateOf(e.session.ID) == noteRunning {
		return "", refuseWhileCommitRuns("")
	}

	startsOver := pathPrefix == ""
	run := newDiscardRun(request, &files, e.session.ID)
	var taken takenOut
	if startsOver {
		taken, err = e.takeOutSession(&files, e.session.ID)
	} else {
		taken, err = e.takeOut(guard, &files, e.session.ID, e.takeOutPath(pathPrefix))
	}
	if err != nil {
		return "", fmt.Errorf("discard: %w", err)
	}
	tookNothing := !startsOver && !taken.draft && !taken.file
	if e.dropGoneLines(&files, e.session.ID) {
		taken.draft = true
	}
	lines, err := e.askDiscard(guard, &files, run)
	if err != nil {
		return "", err
	}
	// The changes that are left keep their baseline. The discard of the last one
	// ends it, as a discard of all does.
	if !startsOver && !files.holds(e.session.ID) {
		tracked := e.baseline != baselineRequired
		if !tracked {
			tracked = files.meta.Baseline(e.session.ID) != config.ChangeBaselineExisting
		}
		if tracked {
			files.meta.DropBaseline(e.session.ID)
			startsOver = true
		}
	}
	warning, err = e.writeDiscard(guard, &files, taken, lines)
	if err != nil {
		return "", err
	}

	if startsOver {
		// No change of this session is left, so it starts over from the
		// configuration as it is now.
		warning = e.warnUnshown(e.acceptCommittedView(guard), warning)
	} else {
		warning = e.showAfterDiscard(guard, warning)
	}
	if tookNothing && warning == "" {
		return "", contract.ErrNothingDiscarded
	}
	return warning, nil
}

// reloadSessionView rebuilds the editor's view from disk (showPending). Every
// edit writes through to the change file, so the view loses nothing the user
// did; it drops what the files no longer hold, which a partial discard or
// another user's forced commit (AC-32) removed. The caller MUST hold guard.
func (e *Editor) reloadSessionView(guard storage.WriteGuard) error {
	// A draft that is there and does not read is an error: the committed config
	// in its place would show the saved changes as gone.
	saved, err := e.readSavedDraft(guard)
	if err != nil {
		return fmt.Errorf("reload: %w", err)
	}
	hidden := !e.takenBy(guard, saved).none()
	view, err := e.showPending(guard, saved, e.session.User)
	if err != nil {
		return fmt.Errorf("reload: %w", err)
	}
	e.sawDraft(saved.present, time.Now())
	// Dirty while the change file still holds entries. Use the guard's Has,
	// not e.store.Exists: the latter re-locks the store and deadlocks while
	// this guard holds the write lock (same class as the CommitSession bug).
	// A file that holds only new-config or mixed-config lines holds no entry.
	// The view leaves out the entries that are pending for nobody.
	dirty := guard.Has(ChangePath(e.originalPath, e.session.User))
	if len(view.changes.BaselineSessions()) != 0 || hidden {
		dirty = changeFileHoldsIntent(view.changes, view.operations)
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
	if err := e.applyStructuralOpsAroundEntries(tree, ops, nil, applyEntries, check); err != nil {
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
			OtherValue: conflictPathRemoved,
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

// DiscardOtherSession is DiscardPending for every change of the session
// sessionID. It confirms nothing, so it can answer the question.
func (e *Editor) DiscardOtherSession(sessionID string) error {
	// An empty id would read as a discard of everything of this session.
	if sessionID == "" {
		return errDiscardUnknownSession(sessionID)
	}
	_, err := e.DiscardPending(contract.DiscardRequest{Session: sessionID})
	return err
}

// discardOther answers `discard session <id>`: it drops every pending
// change the editing session of request holds, as that session's own
// `discard all` would: its leaves and structural operations in its account's
// change file, and its saved ownership in the draft. It closes no connection.
// Sessions of one account share that change file, so the account's other
// sessions keep their changes, but for what a confirmed request takes. The
// caller's own session is refused (discard all drops its changes), and so is an
// id that no session holds. A store failure is returned, never reported as a
// discard.
func (e *Editor) discardOther(request contract.DiscardRequest) (warning string, err error) {
	sessionID := request.Session
	if sessionID == e.session.ID {
		return "", errDiscardOwnSession(sessionID)
	}
	// A session id is "user@origin%time" (NewEditSession).
	user, _, found := strings.Cut(sessionID, "@")
	if !found {
		return "", errDiscardUnknownSession(sessionID)
	}

	guard, err := e.store.AcquireLock(e.originalPath)
	if err != nil {
		return "", fmt.Errorf("discard session lock: %w", err)
	}
	defer func() { warning, err = e.releaseDiscard(guard, warning, err) }()

	files := resumeFiles{path: ChangePath(e.originalPath, user)}
	files.tree, files.meta, files.ops, err = e.readChangeFile(guard, files.path)
	if err != nil {
		return "", fmt.Errorf("discard session %s: %w", sessionID, err)
	}
	files.saved, err = e.readSavedDraft(guard)
	if err != nil {
		return "", fmt.Errorf("discard session %s: %w", sessionID, e.discardSavedFailure(err))
	}
	// A resume that stopped can leave a saved operation under the session it was
	// taken from. The operation belongs to the session that the change file names.
	files.saved.record.FollowOwners(files.ops)
	switch files.saved.stateOf(sessionID) {
	case noteNone, noteNeither:
	case noteRunning:
		return "", refuseWhileCommitRuns(sessionID)
	case noteHappened:
		// Its changes are the configuration, so there is nothing to tell its owner.
		if err := e.cleanupSessionFiles(guard, sessionID); err != nil {
			return "", fmt.Errorf("discard session %s: %w", sessionID, err)
		}
		e.discardAudit = sessionAudit(sessionID, "")
		return e.showAfterDiscard(guard, ""), nil
	default:
		panic("BUG: unknown state of a commit note")
	}
	if !files.holds(sessionID) && files.saved.record.Baseline(sessionID) == config.ChangeBaselineExisting {
		return "", errDiscardUnknownSession(sessionID)
	}
	run := newDiscardRun(request, &files, sessionID)
	dropped := e.listLosses(e.changesOfSession(&files, sessionID))
	taken, err := e.takeOutSession(&files, sessionID)
	if err != nil {
		return "", fmt.Errorf("discard session %s: %w", sessionID, err)
	}
	if e.dropGoneLines(&files, sessionID) {
		taken.draft = true
	}
	lines, err := e.askDiscard(guard, &files, run)
	if err != nil {
		return "", err
	}
	warning, err = e.writeDiscard(guard, &files, taken, lines)
	if err != nil {
		return "", fmt.Errorf("discard session %s: %w", sessionID, err)
	}
	e.discardAudit = WithDiscardAudit(sessionAudit(sessionID, dropped), e.discardAudit)
	return e.showAfterDiscard(guard, warning), nil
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

// deletionsOfLists answers entries with each member change of a leaf-list that
// published does not hold as a deletion of that list, for buildCommitMeta: the last
// member is gone, and the list with it. An annotation of the list would be written as
// a delete line, and a list entry with nothing but that line is lost, because the
// writer takes the line for a child that keeps the entry.
func deletionsOfLists(published *config.Tree, schema *config.Schema, entries []config.SessionEntry) []config.SessionEntry {
	entries = slices.Clone(entries)
	for i := range entries {
		change := &entries[i]
		if change.Entry.Member == "" {
			continue
		}
		last := len(change.Path) - 1
		parent := walkPath(published, schema, change.Path[:last])
		if parent != nil && parent.GetMultiValuesState(change.Path[last]) != nil {
			continue
		}
		change.Entry.Member, change.Entry.Value = "", ""
	}
	return entries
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
	if err := applyStructuralOpsToMeta(commitMeta, schema, myOps); err != nil {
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
	// remaining members. Where it does not, the caller passes a whole-leaf
	// delete (deletionsOfLists).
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
