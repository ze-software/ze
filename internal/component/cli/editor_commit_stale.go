// Design: docs/architecture/config/change-file-structural-ops.md -- a commit asks when the configuration moved under its changes.
// Related: editor_commit_questions.go -- commitQuestions, which collects every question.
// Related: editor_commit_pending.go -- askPending, an entry that only a colleague's pending change makes.
// Related: editor_commit_moves.go -- askMoves, a moved entry that has another place now.
// Related: editor_commit_joined.go -- askJoined, the changes of two sessions that a resume joined.
// Related: editor_change_base.go -- the marks that say what a change was typed against.
// Related: conflicts_text.go -- prints the questions.

package cli

import (
	"errors"
	"fmt"
	"io/fs"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/storage"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ownQuestion is a question that costs no colleague a change by itself. forced
// says what a forced commit does, discard is the path to drop, and dropped says
// what that does.
type ownQuestion struct {
	conflict Conflict
	forced   string
	discard  string
	also     []string // More paths to discard, where one would drop too much.
	dropped  string
	noticed  bool // A save tells about it already (SaveNotice).
}

// ownFix answers what ends question. force is that of conflictFix.
func (c SessionCommands) ownFix(question *ownQuestion, force bool) string {
	var fix textbuf.Buffer
	if force {
		fix.Str(c.CommitForce).Byte(' ').Str(question.forced).Str(", or ")
	}
	fix.Str(c.dropOne(question.discard))
	if c.DiscardPath == "" {
		return fix.Str(" drops every change of the session").String()
	}
	for _, path := range question.also {
		fix.Str(" and ").Str(c.dropOne(path))
	}
	return fix.Byte(' ').Str(question.dropped).String()
}

// ownChanges is the changes of the session of one commit, with what they are
// compared with. Build it with askOwnChanges.
type ownChanges struct {
	editor  *Editor
	guard   storage.WriteGuard
	asked   *commitQuestions
	view    *pendingView
	stored  *config.DraftRecord // As the draft has it, without what is not saved.
	entries []config.SessionEntry
	ops     []config.StructuralOp
	current config.TextDigest
	texts   map[string]*config.Tree // By digest. A nil tree cannot be read.
}

// askOwnChanges asks about each entry that the session deletes and that was
// committed again or changed since, each entry that it sets something in and that
// is not in the configuration any more, or not yet, each entry that it moves and
// that has another place now, and each entry that one of two sessions joined by a
// resume removes and the other sets something in. It changes stored. The caller
// MUST hold guard, and MUST have asked about the colleagues and about the changes
// that do not fit first.
//
// It compares with view.committed, which is read as the older texts are. The tree
// that the commit changes can be migrated, and then differs from every older text.
func (e *Editor) askOwnChanges(guard storage.WriteGuard, asked *commitQuestions, view *pendingView, stored *config.DraftRecord, entries []config.SessionEntry, ops []config.StructuralOp) error {
	stored.FollowOwners(view.operations)
	own := &ownChanges{
		editor: e, guard: guard, asked: asked, view: view, stored: stored, entries: entries, ops: ops,
		current: config.DigestText([]byte(view.text)), texts: map[string]*config.Tree{},
	}
	if err := own.askDeletions(); err != nil {
		return err
	}
	if err := own.askMissingEntries(); err != nil {
		return err
	}
	if err := own.askMoves(); err != nil {
		return err
	}
	return own.askJoined()
}

// textOf answers the committed text that digest names, read, and nil when it
// cannot be read any more. The history holds no text for a configuration that was
// not there, whose digest is that of nothing.
func (c *ownChanges) textOf(digest config.TextDigest) *config.Tree {
	if digest == c.current {
		return c.view.committed
	}
	if digest == config.DigestText(nil) {
		return config.NewTree()
	}
	name := digest.String()
	if tree, read := c.texts[name]; read {
		return tree
	}
	tree, err := c.readText(name)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			draftLogger.Warn("an older configuration cannot be read; the commit asks instead of comparing with it",
				"code", diagnostic.CodeDoctorStoreIntegrity, "path", c.editor.originalPath, "error", err)
		}
		tree = nil
	}
	c.texts[name] = tree
	return tree
}

func (c *ownChanges) readText(digest string) (*config.Tree, error) {
	content, err := storage.ReadStoredTextLocked(c.guard, digest)
	if err != nil {
		return nil, err
	}
	tree, _, err := parseEditingConfig(string(content), c.editor.schema)
	return tree, err
}

// ownDeletion is one deletion of the session, by its place in the operations,
// with the address that it takes from the committed configuration.
type ownDeletion struct {
	index int
	at    []string
}

// askDeletions asks about each deletion whose node the committed configuration
// holds differently from the text it was typed over.
func (c *ownChanges) askDeletions() error {
	deletions, err := c.deletions()
	if err != nil {
		return err
	}
	for i := range deletions {
		covered, err := c.coveredByAnother(deletions, i)
		if err != nil {
			return err
		}
		if covered {
			continue
		}
		c.askDeletion(&deletions[i])
	}
	return nil
}

// deletions answers the deletions of the session that act on the committed
// configuration. One of an entry that the session made again, after it renamed the
// committed one away, does not.
func (c *ownChanges) deletions() ([]ownDeletion, error) {
	e := c.editor
	var deletions []ownDeletion
	for i := range c.ops {
		op := &c.ops[i]
		if !deletesNode(*op) {
			continue
		}
		if refuseUnaddressable(e.schema, op) != nil {
			continue // Logged, and it removes nothing.
		}
		present, err := e.recordedAddress(op, op.OldKey)
		if err != nil {
			return nil, err
		}
		at, err := committedPathOf(e.schema, c.ops[:i], present)
		if err != nil {
			return nil, err
		}
		away, err := c.renamedAway(present, at, i)
		if err != nil {
			return nil, err
		}
		if !away {
			deletions = append(deletions, ownDeletion{index: i, at: at})
		}
	}
	return deletions, nil
}

// renamedAway reports whether the session gave the committed entry at or around
// committed another name with one of its first until operations, and present, the
// address that a change names, is one it made at the old name afterward.
func (c *ownChanges) renamedAway(present, committed []string, until int) (bool, error) {
	if !slices.Equal(present, committed) {
		return false, nil // The rename took present along.
	}
	for i := range until {
		if c.ops[i].Type != config.StructuralOpRename {
			continue
		}
		covers, _, err := c.sourceCovers(i, committed)
		if err != nil {
			return false, err
		}
		if covers {
			return true, nil
		}
	}
	return false, nil
}

// sourceCovers reports whether the deletion or the rename at index i takes away
// what the committed configuration has at path. It also answers the committed
// address that the operation acts on.
func (c *ownChanges) sourceCovers(i int, path []string) (covers bool, source []string, err error) {
	e := c.editor
	recorded, err := e.recordedAddress(&c.ops[i], c.ops[i].OldKey)
	if err != nil {
		return false, nil, err
	}
	source, err = committedPathOf(e.schema, c.ops[:i], recorded)
	if err != nil {
		return false, nil, err
	}
	covers, err = e.addressCovers(source, path)
	return covers, source, err
}

// coveredByAnother reports whether another deletion answers for the one at index:
// one of a node around it, or a later one of the same node, which was typed over
// what the operator saw last.
func (c *ownChanges) coveredByAnother(deletions []ownDeletion, index int) (bool, error) {
	for other := range deletions {
		if other == index {
			continue
		}
		covers, err := c.editor.addressCovers(deletions[other].at, deletions[index].at)
		if err != nil {
			return false, err
		}
		if !covers {
			continue
		}
		if len(deletions[other].at) < len(deletions[index].at) {
			return true, nil
		}
		if other > index {
			return true, nil
		}
	}
	return false, nil
}

// deletedNode is what one deletion takes: the node at path, or the whole list of
// that name below it.
type deletedNode struct {
	node config.Node
	path []string
	list string
}

func (c *ownChanges) deletedNode(deletion *ownDeletion) deletedNode {
	schema, path := c.editor.schema, deletion.at
	node := schema.LookupTokenPath(path)
	if c.ops[deletion.index].Type != config.StructuralOpDeleteList {
		return deletedNode{node: node, path: path}
	}
	last := len(path) - 1
	whole := deletedNode{node: schema.LookupTokenPath(path[:last]), path: path[:last], list: path[last]}
	if last == 0 {
		whole.node = config.Container(config.Field(whole.list, node))
	}
	return whole
}

// in answers the node as tree holds it, and nil when tree lacks it.
func (n *deletedNode) in(tree *config.Tree, schema *config.Schema) *config.Tree {
	at := walkPath(tree, schema, n.path)
	if at == nil {
		return nil
	}
	if n.list == "" {
		return at
	}
	if len(at.GetList(n.list)) == 0 {
		return nil
	}
	return at.ListSubtree(n.list)
}

// askDeletion compares the node of one deletion in the two texts.
func (c *ownChanges) askDeletion(deletion *ownDeletion) {
	schema, op := c.editor.schema, &c.ops[deletion.index]
	digest, marked := op.Base.Text()
	if marked && digest == c.current {
		return
	}
	deleted := c.deletedNode(deletion)
	now := deleted.in(c.view.committed, schema)
	if now == nil {
		return // Whoever removed it wanted what this session wants.
	}
	name := op.SourcePath(schema)
	question := ownQuestion{
		conflict: Conflict{Path: name, Type: ConflictStale},
		forced:   "deletes it anyway", discard: name, dropped: "keeps it",
	}
	var problem textbuf.Buffer
	var older *config.Tree
	why := ", because the deletion does not say which configuration it was made in"
	if marked {
		older = c.textOf(digest)
		why = ", because the configuration you deleted it from is not stored any more"
	}
	if older == nil {
		question.conflict.Problem = problem.Str("Ze cannot tell whether ").Str(name).
			Str(" changed since you deleted it").Str(why).String()
		c.asked.own = append(c.asked.own, question)
		return
	}

	before := deleted.in(older, schema)
	verb := " was changed"
	if before == nil {
		verb = " was committed"
		if deleted.list != "" {
			before = config.NewTree() // The entries of the list are new, not what holds it.
		}
	}
	changes, reordered := config.SubtreeDifference(now, before, deleted.node, deleted.path)
	if len(changes)+len(reordered) == 0 {
		return
	}
	problem.Str(name).Str(verb)
	if by := c.authorsOf(changes); by != "" {
		problem.Str(" by ").Str(by)
	}
	problem.Str(" since you deleted it")
	for i := range reordered {
		problem.Str(". The order in ").Str(reordered[i].String()).Str(" changed")
	}
	question.conflict.Changes = c.list(changes, &problem)
	question.conflict.Problem = problem.String()
	c.asked.own = append(c.asked.own, question)
}

// authorsOf answers who committed the settings of changes, as far as the
// committed text names them. Nothing names who removed a setting.
func (c *ownChanges) authorsOf(changes []config.PendingChange) string {
	if c.view.authors == nil {
		return "" // The text names nobody.
	}
	users := make([]string, 0, len(changes))
	for i := range changes {
		path, err := config.ParseEditPath(changes[i].Path)
		if err != nil {
			continue // The list of the changes parses the same path, and says so.
		}
		if len(path) == 0 {
			continue
		}
		last := len(path) - 1
		parent := walkMetaReadOnly(c.view.authors, c.editor.schema, path[:last])
		if parent == nil {
			continue
		}
		users = append(users, parent.Entries()[path[last]].User)
	}
	return c.editor.names(users)
}

// names joins users for a sentence, each once. An empty one names nobody. The
// account of the session stands for another login of it.
func (e *Editor) names(users []string) string {
	named := make([]string, 0, len(users))
	for _, user := range users {
		if user == "" {
			continue
		}
		if user == e.session.User {
			user = "another login of yours"
		}
		named = append(named, user)
	}
	slices.Sort(named)
	return strings.Join(slices.Compact(named), " and ")
}

// list writes changes in the lines of the review, masked. When a change cannot be
// written, it answers nothing and problem says so.
func (c *ownChanges) list(changes []config.PendingChange, problem *textbuf.Buffer) string {
	text, err := RenderPendingChanges(c.editor.schema, contractChanges(changes))
	// refuse-by-default: guards askDeletion and settingsQuestion -- the question is asked all the same, and problem says that the list is missing
	if err != nil {
		draftLogger.Warn("the changes that a commit asks about are not listed",
			"code", diagnostic.CodeDoctorStoreIntegrity, "path", c.editor.originalPath, "error", err)
		problem.Str(". The changes cannot be listed")
		return ""
	}
	// A deleted or created entry has no value, which leaves a space at the end.
	return strings.ReplaceAll(text, " \n", "\n")
}

// typedChange is one change that puts something in an entry. from is the first
// operation that ran after it was recorded: a creation keeps the names of its
// time. A setting and an inserted member have those of now, because a rename
// gives them the new one. implied marks a creation that Ze recorded by itself: it
// puts nothing in the entry, but the commit runs it and publishes the entry.
type typedChange struct {
	path    []string
	base    config.ChangeBase
	from    int
	implied bool
}

// missingEntry is an entry that the session sets something in, or that Ze recorded a
// creation in for it, and that is not in the committed configuration. present is its
// name now, and committed the one before the renames of the session. recorded is the
// name in change.
type missingEntry struct {
	change    *typedChange
	recorded  []string
	present   config.EditTokens
	committed []string
}

// typedChanges answers the changes that say that somebody else made an entry
// around them. A change without a mark was typed in an entry of the session, or
// it has a previous value, which the commit compares (entryStaleConflicts). A
// deletion and a toggle make no entry.
//
// The implied creations come last. The change that one was recorded for has the mark
// as well, and then words the question. But that change can be a deletion, or be gone,
// and the commit still runs the creation.
func (c *ownChanges) typedChanges() ([]typedChange, error) {
	typed := make([]typedChange, 0, len(c.entries))
	var implied []typedChange
	for i := range c.entries {
		line := &c.entries[i].Entry
		if line.Value == "" {
			continue
		}
		if line.Base.IsZero() {
			continue
		}
		typed = append(typed, typedChange{path: c.entries[i].Path, base: line.Base, from: len(c.ops)})
	}
	for i := range c.ops {
		op := &c.ops[i]
		if op.Base.IsZero() {
			continue
		}
		from := i
		if op.Type == config.StructuralOpInsertMember {
			if c.lacksContainer(op) {
				continue
			}
			from = len(c.ops)
		} else if op.Type != config.StructuralOpCreateEntry {
			continue
		}
		path, err := c.editor.recordedAddress(op, "")
		if err != nil {
			return nil, err
		}
		change := typedChange{path: path, base: op.Base, from: from, implied: op.Implied}
		if op.Implied {
			implied = append(implied, change)
			continue
		}
		typed = append(typed, change)
	}
	return append(typed, implied...), nil
}

// lacksContainer reports whether the commit already asks about insert because
// nothing makes the container of its leaf-list. Such an insert publishes no entry,
// so a second question about it would ask twice about one change.
func (c *ownChanges) lacksContainer(insert *config.StructuralOp) bool {
	path := insert.PendingChange(c.editor.schema).Path
	return slices.ContainsFunc(c.asked.unfitting, func(conflict Conflict) bool {
		return conflict.Path == path && conflict.OtherValue == conflictPathRemoved
	})
}

// askMissingEntries asks about each entry that somebody else made, that the
// session sets something in, and that the configuration does not hold: the commit
// would publish it with those settings alone, or with none where only an implied
// creation is left. Each entry is one question. An implied creation adds none to an
// entry that the commit asks about for another change (askedInside).
func (c *ownChanges) askMissingEntries() error {
	typed, err := c.typedChanges()
	if err != nil {
		return err
	}
	asked := make(map[string]bool, len(typed))
	for i := range typed {
		missing, err := c.missingAround(&typed[i])
		if err != nil {
			return err
		}
		if missing == nil {
			continue
		}
		name := missing.present.String()
		if asked[name] {
			continue
		}
		if typed[i].implied {
			inside, err := c.askedInside(missing.present)
			if err != nil {
				return err
			}
			if inside {
				continue
			}
		}
		asked[name] = true
		if err := c.askMissing(missing); err != nil {
			return err
		}
	}
	return nil
}

// askedInside reports whether the commit asks already about a change of the session
// in entry: an insert that does not fit, or a setting whose committed value is gone.
// Once the operator has answered that, the next commit asks about entry.
func (c *ownChanges) askedInside(entry []string) (bool, error) {
	for i := range c.ops {
		op := &c.ops[i]
		if op.Type != config.StructuralOpInsertMember {
			continue
		}
		if !c.lacksContainer(op) {
			continue
		}
		path, err := c.editor.recordedAddress(op, "")
		if err != nil {
			return false, err
		}
		inside, err := c.editor.addressCovers(entry, path)
		if err != nil {
			return false, err
		}
		if inside {
			return true, nil
		}
	}
	for i := range c.asked.contested {
		path, err := config.ParseEditPath(c.asked.contested[i].Path)
		if err != nil {
			return false, fmt.Errorf("setting %s: %w", c.asked.contested[i].Path, err)
		}
		inside, err := c.editor.addressCovers(entry, path)
		if err != nil {
			return false, err
		}
		if inside {
			return true, nil
		}
	}
	return false, nil
}

// missingAround answers the outermost entry around change that the commit has to
// ask about, and nil when there is none. The entry that an implied creation itself
// makes is judged too when the mark says that it was pending, because nothing in it
// can bring the question. A digest speaks for the entries around it only.
func (c *ownChanges) missingAround(change *typedChange) (*missingEntry, error) {
	schema, within := c.editor.schema, change.path
	if _, pending := change.base.PendingList(); pending && change.implied {
		within = append(slices.Clone(within), "") // So the last entry is around it.
	}
	for _, end := range entryEnds(schema, within) {
		recorded := change.path[:end]
		committed, err := committedPathOf(schema, c.ops[:change.from], recorded)
		if err != nil {
			return nil, err
		}
		if walkPath(c.view.committed, schema, committed) != nil {
			continue
		}
		present, err := c.presentName(recorded, change.from)
		if err != nil {
			return nil, err
		}
		entry := &missingEntry{change: change, recorded: recorded, present: present, committed: committed}
		asks, err := c.asksAbout(entry)
		if err != nil {
			return nil, err
		}
		if asks {
			return entry, nil
		}
	}
	return nil, nil //nolint:nilnil // No entry to ask about, which the caller passes over.
}

// presentName answers the name that the renames from the operation at from on give
// to path.
func (c *ownChanges) presentName(path []string, from int) ([]string, error) {
	e := c.editor
	for i := from; i < len(c.ops); i++ {
		op := &c.ops[i]
		if op.Type != config.StructuralOpRename {
			continue
		}
		source, err := e.recordedAddress(op, op.OldKey)
		if err != nil {
			return nil, err
		}
		destination, err := e.recordedAddress(op, op.NewKey)
		if err != nil {
			return nil, err
		}
		path, err = config.RebaseEditTokens(e.schema, path, source, destination)
		if err != nil {
			return nil, err
		}
	}
	return path, nil
}

// asksAbout reports whether somebody else made entry, by the mark of the change
// in it, and this session did not mean to make it again.
func (c *ownChanges) asksAbout(entry *missingEntry) (bool, error) {
	e, base := c.editor, entry.change.base
	digest, onText := base.Text()
	if onText && digest == c.current {
		return false, nil // The configuration is the one it was typed over.
	}
	meant, err := c.tookAway(entry, onText)
	if err != nil {
		return false, err
	}
	if meant {
		return false, nil
	}
	mine := changeMaker{session: e.session.ID, metas: []*config.MetaTree{c.view.saved.meta}, ops: c.ops}
	if onText {
		if older := c.textOf(digest); older != nil {
			return walkPath(older, e.schema, entry.committed) != nil, nil
		}
		// No setting and no inserted member tells which of the entries around it was
		// committed, so only a creation or a copy says that the session made this one.
		mine.metas = nil
		mine.ops = slices.DeleteFunc(slices.Clone(c.ops), isMemberOp)
	} else {
		there, err := e.saysEntryWasThere(base, entry.present)
		if err != nil {
			return false, err
		}
		if !there {
			return false, nil
		}
	}
	made, err := e.sessionMakes(entry.present, c.view.committed, &mine)
	return !made, err
}

// tookAway reports whether the session itself took entry away, so what it set
// there is a new one. A deletion does. A rename does for what was set at the old
// name afterward. A rename of an entry that was committed and is gone does not fit
// any more, which the commit says by itself. onText says that the entry was one.
func (c *ownChanges) tookAway(entry *missingEntry, onText bool) (bool, error) {
	schema := c.editor.schema
	for i := range c.ops {
		op := &c.ops[i]
		deletes := deletesNode(*op)
		if !deletes && op.Type != config.StructuralOpRename {
			continue
		}
		if refuseUnaddressable(schema, op) != nil {
			continue // A deletion that removes nothing.
		}
		covers, source, err := c.sourceCovers(i, entry.committed)
		if err != nil {
			return false, err
		}
		if !covers {
			continue
		}
		if deletes {
			return true, nil
		}
		if onText && walkPath(c.view.committed, schema, source) == nil {
			return true, nil
		}
	}
	return c.renamedAway(entry.recorded, entry.committed, entry.change.from)
}

// askMissing asks about entry, and lists everything that the session sets in it,
// which is nothing where only an implied creation is left.
func (c *ownChanges) askMissing(entry *missingEntry) error {
	settings, err := c.settingsIn(entry.present)
	if err != nil {
		return err
	}
	if len(settings) == 0 {
		// A creation is recorded under the name of its time.
		settings, err = c.settingsIn(entry.recorded)
		if err != nil {
			return err
		}
	}
	digest, onText := entry.change.base.Text()
	if !onText {
		return c.askPending(entry, settings)
	}
	why := " was removed from the configuration while you were editing"
	if c.textOf(digest) == nil {
		why = " is not in the configuration, and Ze cannot tell whether it was removed, " +
			"because the configuration you typed over is not stored any more"
	}
	var problem textbuf.Buffer
	problem.Str(entry.present.String()).Str(why)
	question, err := c.settingsQuestion(ConflictStale, entry.present, settings, problem.String())
	if err != nil {
		return err
	}
	question.noticed = true
	c.asked.own = append(c.asked.own, question)
	return nil
}

// settingsIn answers what the session sets at or below entry. An implied creation
// is not listed: the operator never typed it.
func (c *ownChanges) settingsIn(entry []string) ([]config.PendingChange, error) {
	typed := slices.DeleteFunc(slices.Clone(c.ops), func(op config.StructuralOp) bool { return op.Implied })
	changes := c.editor.changesFrom(c.entries, typed)
	settings := make([]config.PendingChange, 0, len(changes))
	for i := range changes {
		if changes[i].Kind != config.PendingChangeSet {
			continue
		}
		path, err := config.ParseEditPath(changes[i].Path)
		if err != nil {
			return nil, fmt.Errorf("setting %s: %w", changes[i].Path, err)
		}
		inside, err := c.editor.addressCovers(entry, path)
		if err != nil {
			return nil, err
		}
		if inside {
			settings = append(settings, changes[i])
		}
	}
	return settings, nil
}

// settingsQuestion asks about entry, which a forced commit publishes with settings
// alone, or empty without any. why is the problem.
func (c *ownChanges) settingsQuestion(kind ConflictType, entry config.EditTokens, settings []config.PendingChange, why string) (ownQuestion, error) {
	var problem, forced textbuf.Buffer
	problem.Str(why)
	question := ownQuestion{conflict: Conflict{Path: entry.String(), Type: kind}, discard: entry.String()}
	question.conflict.Changes = c.list(settings, &problem)
	question.conflict.Problem = problem.String()
	forced.Str("publishes ").Str(entry.String())
	switch len(settings) {
	case 0:
		dropped, err := c.droppedWith(entry)
		if err != nil {
			return ownQuestion{}, err
		}
		question.forced, question.dropped = forced.Str(" with no settings").String(), dropped
	case 1:
		question.discard = discardPathOf(settings[0])
		question.forced, question.dropped = forced.Str(" with that only").String(), "drops it"
	default:
		question.forced, question.dropped = forced.Str(" with those settings only").String(), "drops them"
	}
	return question, nil
}

// droppedWith says what a discard of entry drops.
func (c *ownChanges) droppedWith(entry []string) (string, error) {
	copied, err := c.copies(entry)
	if err != nil {
		return "", err
	}
	if copied {
		return "drops your changes there and your copies of it", nil
	}
	return "drops your changes there", nil
}

// copies reports whether the session copies entry under the name it has now, so a
// discard of entry takes the copy as well. It leaves one that was recorded under a
// former name.
func (c *ownChanges) copies(entry []string) (bool, error) {
	for i := range c.ops {
		op := &c.ops[i]
		if op.Type != config.StructuralOpCopyEntry {
			continue
		}
		source, err := c.editor.recordedAddress(op, op.OldKey)
		if err != nil {
			return false, err
		}
		if slices.Equal(source, entry) {
			return true, nil
		}
	}
	return false, nil
}
