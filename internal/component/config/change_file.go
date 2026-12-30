// Design: docs/architecture/config/change-file-structural-ops.md -- dedicated per-user change-file structural ops
// Related: meta.go -- leaf-level metadata (MetaTree)
// Related: serialize_set.go -- set-format serialization (tree + meta)
// Related: setparser.go -- set-format parser
// Detail: change_file_new_config.go -- the lines that say what pending changes were made over
// Detail: change_file_merge.go -- when two renames become one
// Related: change_base.go -- what an operation was typed against
// Related: draft_record.go -- the copies of these lines that the draft keeps

package config

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// ChangeFileCreateEntryToken identifies a list-entry creation structural op line.
	ChangeFileCreateEntryToken = "create-entry"
	// ChangeFileCreateSourceToken identifies the creation line the editor adds for
	// something the operator did not ask for by itself (StructuralOp.Implied).
	ChangeFileCreateSourceToken = "create-source"
	// ChangeFileRenameToken identifies a rename structural op line.
	ChangeFileRenameToken = "rename"
	// ChangeFileToToken separates the old and new keys in a rename line.
	ChangeFileToToken = "to"
	// ChangeFileDeleteEntryToken identifies a list-entry delete structural op line.
	ChangeFileDeleteEntryToken = "delete-entry"
	// ChangeFileDeleteContainerToken identifies a container delete structural op line.
	ChangeFileDeleteContainerToken = "delete-container"
	// ChangeFileInsertMemberToken identifies a leaf-list positional insert op line.
	ChangeFileInsertMemberToken = "insert-member"
	// ChangeFileDeactivateMemberToken identifies a leaf-list member deactivation op line.
	ChangeFileDeactivateMemberToken = "deactivate-member"
	// ChangeFileActivateMemberToken identifies a leaf-list member activation op line.
	ChangeFileActivateMemberToken = "activate-member"
	// ChangeFileDeleteListToken identifies a whole-list delete structural op line.
	ChangeFileDeleteListToken = "delete-list"
	// ChangeFileCopyEntryToken identifies a list-entry copy structural op line.
	ChangeFileCopyEntryToken = "copy-entry"
	// ChangeFileInsertEntryToken identifies a list-entry move structural op line.
	ChangeFileInsertEntryToken = "insert-entry"
	// ChangeFileDeactivateLeafToken identifies a leaf deactivation op line.
	ChangeFileDeactivateLeafToken = "deactivate-leaf"
	// ChangeFileActivateLeafToken identifies a leaf activation op line.
	ChangeFileActivateLeafToken = "activate-leaf"
	// ChangeFileDeactivatePathToken identifies a container or list-entry deactivation op line.
	ChangeFileDeactivatePathToken = "deactivate-path"
	// ChangeFileActivatePathToken identifies a container or list-entry activation op line.
	ChangeFileActivatePathToken = "activate-path"
)

// StructuralOpType identifies the kind of structural op stored in a change file.
type StructuralOpType string

const (
	// StructuralOpCreateEntry ensures the entry at ParentPath plus ListName exists.
	// The whole token path is retained so schema-aware replay handles nested and
	// multi-key lists without treating an entry address as a leaf.
	StructuralOpCreateEntry StructuralOpType = ChangeFileCreateEntryToken
	// StructuralOpRename renames a single keyed list entry.
	StructuralOpRename StructuralOpType = ChangeFileRenameToken
	// StructuralOpDeleteEntry removes a keyed list entry.
	StructuralOpDeleteEntry StructuralOpType = ChangeFileDeleteEntryToken
	// StructuralOpDeleteContainer removes a container.
	StructuralOpDeleteContainer StructuralOpType = ChangeFileDeleteContainerToken
	// StructuralOpInsertMember inserts a leaf-list member at a position
	// (first/last/before/after). Recorded as a structural op — not a plain
	// add-member metadata entry — so the position is applied exactly at
	// commit time instead of degrading to append.
	StructuralOpInsertMember StructuralOpType = ChangeFileInsertMemberToken
	// StructuralOpDeactivateMember marks one leaf-list member inactive in place.
	StructuralOpDeactivateMember StructuralOpType = ChangeFileDeactivateMemberToken
	// StructuralOpActivateMember clears a member's inactive marker in place.
	StructuralOpActivateMember StructuralOpType = ChangeFileActivateMemberToken
	// StructuralOpDeleteList removes an entire list (all entries).
	StructuralOpDeleteList StructuralOpType = ChangeFileDeleteListToken
	// StructuralOpCopyEntry clones a keyed list entry under a new key. One op,
	// not synthetic set entries, so the operator's intent stays one change.
	StructuralOpCopyEntry StructuralOpType = ChangeFileCopyEntryToken
	// StructuralOpInsertEntry moves a list entry directly before or after another
	// entry of its list. It makes no entry and removes none.
	StructuralOpInsertEntry StructuralOpType = ChangeFileInsertEntryToken
	// StructuralOpDeactivateLeaf marks a leaf inactive; ListName is the leaf.
	StructuralOpDeactivateLeaf StructuralOpType = ChangeFileDeactivateLeafToken
	// StructuralOpActivateLeaf clears a leaf's inactive marker; ListName is the leaf.
	StructuralOpActivateLeaf StructuralOpType = ChangeFileActivateLeafToken
	// StructuralOpDeactivatePath marks the container or list entry at
	// ParentPath plus ListName inactive.
	StructuralOpDeactivatePath StructuralOpType = ChangeFileDeactivatePathToken
	// StructuralOpActivatePath clears the inactive marker of the container or
	// list entry at ParentPath plus ListName.
	StructuralOpActivatePath StructuralOpType = ChangeFileActivatePathToken
)

// PendingChangeKind identifies the operator-visible type of a pending change.
type PendingChangeKind string

// enumeration: exempt (these are the pending-change kinds a change file records, not the CLI verb vocabulary)
const (
	PendingChangeSet        PendingChangeKind = "set"
	PendingChangeDelete     PendingChangeKind = "delete"
	PendingChangeRename     PendingChangeKind = "rename"
	PendingChangeDeactivate PendingChangeKind = "deactivate"
	PendingChangeActivate   PendingChangeKind = "activate"
	PendingChangeCopy       PendingChangeKind = "copy"
	PendingChangeInsert     PendingChangeKind = "insert"
)

// PendingChange is the unified pending-change view used by session diff/count code.
// Producers MUST encode Path, OldPath and NewPath with FormatEditPath's quote
// codec. Consumers MUST use ParseEditPath to recover their token boundaries.
// Leaf changes use Path/Previous/Value. Renames and copies use OldPath/NewPath.
// An insert has the moved entry in Path, and in Value the place it goes to as
// the operator types it: `before` or `after` and the address of the reference.
// Member is set for leaf-list member operations (add when Value non-empty,
// remove when Value empty); members of the same leaf-list are independent
// changes, not contested values.
type PendingChange struct {
	// User is the exact metadata owner; consumers MUST NOT infer it from SessionID.
	User      string
	SessionID string
	Kind      PendingChangeKind
	Path      string
	Previous  string
	Value     string
	OldPath   string
	NewPath   string
	Member    string
}

// StructuralOp records a structural change in a per-user change file.
// Field use by type: rename and copy-entry use ListName/OldKey/NewKey;
// create-entry uses ParentPath plus ListName as its full token path;
// delete-entry and delete-container use ListName/OldKey; the leaf and path
// toggles use ListName as the last path element; the leaf-list member ops use
// ListName (leaf name) and NewKey (member), with insert-member also using
// Position and OldKey (the before/after reference member); insert-entry uses
// ListName, OldKey (the moved entry), Position (before or after) and NewKey (the
// reference entry).
type StructuralOp struct {
	Type       StructuralOpType
	User       string
	Source     string
	Time       time.Time
	ParentPath EditTokens
	ListName   string
	OldKey     string
	NewKey     string
	Position   string
	// Implied marks a create-entry the operator did not ask for: the editor added
	// it so a rename or copy finds its source, or an inserted leaf-list member the
	// container or entry that holds it. It has its own word on the line
	// (ChangeFileCreateSourceToken) and is the same change to every other reader.
	Implied bool
	// Base says what the operation was typed against. Only a deletion, a creation,
	// an inserted member and a moved entry have one (takesBase); on any other it
	// is not written.
	Base ChangeBase
}

// SessionKey returns the stable per-session identifier for the op.
func (op StructuralOp) SessionKey() string {
	entry := MetaEntry{User: op.User, Source: op.Source, Time: op.Time}
	return entry.SessionKey()
}

// isMemberOp reports whether the op targets one leaf-list member.
func (op StructuralOp) isMemberOp() bool {
	// Only classifies leaf-list member operations for path construction.
	//exhaustive:ignore
	switch op.Type {
	case StructuralOpInsertMember, StructuralOpDeactivateMember, StructuralOpActivateMember:
		return true
	case StructuralOpRename, StructuralOpDeleteEntry, StructuralOpDeleteContainer, StructuralOpDeleteList,
		StructuralOpCopyEntry, StructuralOpInsertEntry, StructuralOpDeactivateLeaf, StructuralOpActivateLeaf,
		StructuralOpDeactivatePath, StructuralOpActivatePath:
		return false
	}
	return false
}

// isToggleOp reports whether the op deactivates or activates one leaf or path.
func (op StructuralOp) isToggleOp() bool {
	// Only classifies the leaf and path toggles for path construction.
	//exhaustive:ignore
	switch op.Type {
	case StructuralOpDeactivateLeaf, StructuralOpActivateLeaf, StructuralOpDeactivatePath, StructuralOpActivatePath:
		return true
	}
	return false
}

// SourcePath returns the full YANG path to the original list entry.
func (op StructuralOp) SourcePath(schema *Schema) string {
	key := op.OldKey
	if op.isMemberOp() {
		key = op.NewKey
	}
	return op.targetPath(schema, key)
}

// DestinationPath returns the full YANG path to the renamed or copied list
// entry. Every other operation leaves its entry where it is, a move included:
// the order of a list is in no path.
func (op StructuralOp) DestinationPath(schema *Schema) string {
	if op.Type == StructuralOpRename || op.Type == StructuralOpCopyEntry || op.Type == "" {
		return op.targetPath(schema, op.NewKey)
	}
	return op.SourcePath(schema)
}

func (op StructuralOp) targetPath(schema *Schema, key string) string {
	var b textbuf.Buffer
	writeListAddress(&b, op.ParentPath)
	if len(op.ParentPath) != 0 {
		b.Byte(' ')
	}
	b.Str(QuoteIfNeeded(op.ListName))
	if op.Type == StructuralOpCreateEntry || op.Type == StructuralOpDeleteContainer ||
		op.Type == StructuralOpDeleteList || op.isToggleOp() {
		return b.String()
	}
	b.Byte(' ')
	if !op.isMemberOp() {
		// The schema expands stored multi-leaf map keys. An unresolved node
		// still renders its stored key intact; path validation, not rendering,
		// is responsible for refusing unknown ownership addresses.
		var parent ChildProvider = schema
		if len(op.ParentPath) != 0 {
			parent, _ = schema.LookupTokenPath(op.ParentPath).(ChildProvider)
		}
		var node *ListNode
		if parent != nil && schema != nil {
			node, _ = parent.Get(op.ListName).(*ListNode)
		}
		if node != nil && node.HasMultiLeafKey() {
			writeListAddress(&b, ListKeyTokens(node, key))
			return b.String()
		}
	}
	b.Str(QuoteIfNeeded(key))
	return b.String()
}

// placeText answers where an insert-entry puts its entry, as the operator types
// it: the position and the address of the reference in the list.
func (op StructuralOp) placeText(schema *Schema) string {
	list := StructuralOp{Type: StructuralOpDeleteList, ParentPath: op.ParentPath, ListName: op.ListName}
	reference := strings.TrimPrefix(op.targetPath(schema, op.NewKey), list.SourcePath(schema)+" ")
	var b textbuf.Buffer
	return b.Str(op.Position).Byte(' ').Str(reference).String()
}

// PendingChange converts the structural op into the unified pending-change form.
func (op StructuralOp) PendingChange(schema *Schema) PendingChange {
	switch op.Type {
	case StructuralOpCreateEntry:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeSet,
			Path:      op.SourcePath(schema),
		}
	case StructuralOpDeleteEntry, StructuralOpDeleteContainer, StructuralOpDeleteList:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeDelete,
			Path:      op.SourcePath(schema),
		}
	case StructuralOpInsertMember:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeSet,
			Path:      joinChangePath(op.ParentPath.String(), op.ListName),
			Value:     op.NewKey,
			Member:    op.NewKey,
		}
	case StructuralOpDeactivateMember:
		// Value stays empty: a deactivation conflicts with a concurrent set
		// or activation of the same member (which carry Value=member).
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeDeactivate,
			Path:      joinChangePath(op.ParentPath.String(), op.ListName),
			Member:    op.NewKey,
		}
	case StructuralOpActivateMember:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeActivate,
			Path:      joinChangePath(op.ParentPath.String(), op.ListName),
			Value:     op.NewKey,
			Member:    op.NewKey,
		}
	case StructuralOpCopyEntry:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeCopy,
			Path:      op.DestinationPath(schema),
			OldPath:   op.SourcePath(schema),
			NewPath:   op.DestinationPath(schema),
		}
	case StructuralOpInsertEntry:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeInsert,
			Path:      op.SourcePath(schema),
			Value:     op.placeText(schema),
		}
	case StructuralOpDeactivateLeaf, StructuralOpDeactivatePath:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeDeactivate,
			Path:      op.SourcePath(schema),
		}
	case StructuralOpActivateLeaf, StructuralOpActivatePath:
		return PendingChange{
			User:      op.User,
			SessionID: op.SessionKey(),
			Kind:      PendingChangeActivate,
			Path:      op.SourcePath(schema),
		}
	case "", StructuralOpRename:
	default:
		panic("BUG: invalid structural operation")
	}
	return PendingChange{
		User:      op.User,
		SessionID: op.SessionKey(),
		Kind:      PendingChangeRename,
		Path:      op.DestinationPath(schema),
		OldPath:   op.SourcePath(schema),
		NewPath:   op.DestinationPath(schema),
	}
}

// ConflictPaths returns the paths that should participate in overlap checks.
func (pc PendingChange) ConflictPaths() []string {
	switch pc.Kind {
	case PendingChangeRename, PendingChangeCopy:
		return []string{pc.OldPath, pc.NewPath}
	case "", PendingChangeSet, PendingChangeDelete, PendingChangeDeactivate, PendingChangeActivate, PendingChangeInsert:
	default:
		panic("BUG: invalid pending change kind")
	}
	if pc.Path == "" {
		return nil
	}
	return []string{pc.Path}
}

// Summary returns a concise human-readable form of the pending change.
//
// It takes the schema because set-style summaries echo Value, which is what
// the operator typed at Path. A schema that marks that leaf ze:sensitive or
// ze:bcrypt makes the summary a display path for a credential, and the
// resume offer of the session editor writes one line of it per change. A nil
// schema masks every value, because it cannot tell a credential from a timer.
func (pc PendingChange) Summary(schema *Schema) string {
	var tb textbuf.Buffer
	switch pc.Kind {
	case PendingChangeDelete:
		tb.Str("delete ").Str(pc.Path)
		if pc.Member != "" {
			tb.Byte(' ').Str(pc.Member)
		}
		return tb.String()
	case PendingChangeRename:
		return tb.Str("rename ").Str(pc.OldPath).Str(" to ").Str(pc.NewPath).String()
	case PendingChangeCopy:
		return tb.Str("copy ").Str(pc.OldPath).Str(" to ").Str(pc.NewPath).String()
	case PendingChangeInsert:
		// Value holds a position and a key, which are no leaf value to mask.
		return tb.Str("insert ").Str(pc.Path).Byte(' ').Str(pc.Value).String()
	case PendingChangeDeactivate, PendingChangeActivate:
		tb.Str(string(pc.Kind)).Byte(' ').Str(pc.Path)
		if pc.Member == "" {
			// A leaf or path toggle carries no value: the path is the change.
			return tb.String()
		}
		// A member toggle names the member it flips. A deactivation carries
		// no Value, so the set form below would print an empty one.
		path, err := ParseEditPath(pc.Path)
		if err != nil {
			return "invalid pending-change path: " + err.Error()
		}
		member := DisplayValueAtPath(schema, path, pc.Member)
		return tb.Byte(' ').Str(member).String()
	case "", PendingChangeSet:
	default:
		panic("BUG: invalid pending change kind")
	}
	if pc.Value == "" {
		return tb.Str("set ").Str(pc.Path).String()
	}
	path, err := ParseEditPath(pc.Path)
	if err != nil {
		return "invalid pending-change path: " + err.Error()
	}
	value := DisplayValueAtPath(schema, path, pc.Value)
	return tb.Str("set ").Str(pc.Path).Byte(' ').Str(value).String()
}

// PendingChangeFromSessionEntry converts a leaf-level metadata entry into the
// unified pending-change representation.
func PendingChangeFromSessionEntry(se SessionEntry) PendingChange {
	kind := PendingChangeSet
	if se.Entry.Value == "" {
		kind = PendingChangeDelete
	}
	return PendingChange{
		User:      se.Entry.User,
		SessionID: se.Entry.SessionKey(),
		Kind:      kind,
		Path:      se.Path.String(),
		Previous:  se.Entry.Previous,
		Value:     se.Entry.Value,
		Member:    se.Entry.Member,
	}
}

// SortPendingChanges orders pending changes for stable diffs and tests.
func SortPendingChanges(changes []PendingChange) {
	sort.Slice(changes, func(i, j int) bool {
		if changes[i].SessionID != changes[j].SessionID {
			return changes[i].SessionID < changes[j].SessionID
		}
		if changes[i].Kind != changes[j].Kind {
			return changes[i].Kind < changes[j].Kind
		}
		if changes[i].OldPath != changes[j].OldPath {
			return changes[i].OldPath < changes[j].OldPath
		}
		if changes[i].NewPath != changes[j].NewPath {
			return changes[i].NewPath < changes[j].NewPath
		}
		return changes[i].Path < changes[j].Path
	})
}

// ParseCandidateChangeFile restores an unvalidated per-user candidate. Leaf
// values and leaf-list members remain available for correction after commit
// refuses them. Paths, list keys, token counts and structural syntax still
// have to parse. Callers MUST validate the candidate before publishing it.
// Normal file loading MUST use ParseChangeFile or the ordinary config parsers.
func ParseCandidateChangeFile(content string, schema *Schema) (*Tree, *MetaTree, []StructuralOp, error) {
	parser := NewSetParser(schema)
	parser.candidateValues = true
	return ParseChangeFile(content, parser)
}

// ParseChangeFile parses a per-user change file into tree, meta, and structural ops.
// Rename directives are validated strictly; malformed rename lines return an error.
func ParseChangeFile(content string, parser *SetParser) (*Tree, *MetaTree, []StructuralOp, error) {
	var (
		ops         []StructuralOp
		configLines []string
	)
	var baselines []sessionBaseline // Kept until the body is parsed into meta.

	lineNum := 0
	for line := range strings.SplitSeq(content, "\n") {
		lineNum++
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			configLines = append(configLines, line)
			continue
		}

		entry, cmdLine, err := extractMeta(trimmed)
		if err != nil {
			return nil, nil, nil, newLineError(lineNum, err)
		}
		if baseline, matched, err := parseBaselineLine(lineNum, entry, cmdLine); matched {
			if err != nil {
				return nil, nil, nil, err
			}
			baselines = append(baselines, baseline)
			configLines = append(configLines, "") // Keeps the line numbers of the body.
			continue
		}
		if op, matched, err := readStructuralOp(parser.schema, lineNum, entry, cmdLine); matched {
			if err != nil {
				return nil, nil, nil, err
			}
			ops = append(ops, op)
			configLines = append(configLines, "")
			continue
		}

		configLines = append(configLines, line)
	}

	tree, meta, err := parser.ParseWithMeta(textbuf.Join(configLines, "\n"))
	if err != nil {
		return nil, nil, nil, err
	}
	if err := materializeMetaPaths(tree, meta, parser.schema); err != nil {
		return nil, nil, nil, err
	}
	for i := range baselines {
		meta.SetBaseline(baselines[i].owner, baselines[i].baseline)
	}
	return tree, meta, ops, nil
}

// materializeMetaPaths creates in the sparse change tree every container and
// list entry that leads to a metadata entry. A delete line removes a value and
// creates no node, while the serializer reaches metadata only by walking the
// tree, so without these nodes the next write-through would drop every pending
// delete under a path no pending set shares. The empty nodes serialize to
// nothing, as the ones writeThroughDelete creates at the first write do.
//
// The schema is walked beside the meta: a list entry is created through the
// codec's one creator with the key leaf pairs its key names, so an entry
// materialized from a multi-leaf key alone holds `interface zbl1` like one
// any other route created. A nil schema (a name the schema does not know)
// creates the entry with no pairs.
//
// Every address is built with Tokens == 0: the keys are read back as stored,
// judged when they were written, "default" for an edit under an anonymous
// entry among them, so the creator judges none (EnsureListEntry) and every
// stored change file reads back. The creator's error is still answered,
// never dropped.
//
// A metadata branch that holds no entry creates no node. The recursion is bounded by the YANG schema
// depth the trees mirror.
func materializeMetaPaths(tree *Tree, meta *MetaTree, schema ChildProvider) error {
	for name, child := range meta.Containers() {
		childSchema := schemaChild(schema, name)
		if lists := child.Lists(); len(lists) > 0 {
			listNode, _ := childSchema.(*ListNode) // A name that is not a list creates entries with no pairs.
			for key, entryMeta := range lists {
				if !metaHoldsEntry(entryMeta) {
					continue
				}
				addr := ListAddress{Key: key}
				if listNode != nil {
					addr.First, addr.Pairs = SplitListKey(listNode, key)
				}
				entry, err := EnsureListEntry(tree, []string{name}, listNode, addr)
				if err != nil {
					return err
				}
				if err := materializeMetaPaths(entry, entryMeta, providerOf(listNode)); err != nil {
					return err
				}
			}
			continue
		}
		if !metaHoldsEntry(child) {
			continue
		}
		if err := materializeMetaPaths(tree.GetOrCreateContainer(name), child, providerOf(childSchema)); err != nil {
			return err
		}
	}
	return nil
}

// schemaChild returns the schema node name names under schema, nil when the
// schema is nil or does not know it.
func schemaChild(schema ChildProvider, name string) Node {
	if schema == nil {
		return nil
	}
	return schema.Get(name)
}

// providerOf returns node as a ChildProvider, nil when it holds no children
// (or is nil): the walk below it then creates nodes with no pairs.
func providerOf(node Node) ChildProvider {
	provider, ok := node.(ChildProvider)
	if !ok {
		return nil
	}
	if listNode, isList := node.(*ListNode); isList && listNode == nil {
		return nil
	}
	return provider
}

// metaHoldsEntry reports whether meta holds an entry at or below it. The
// recursion is bounded by the YANG schema depth the tree mirrors.
func metaHoldsEntry(meta *MetaTree) bool {
	if len(meta.Entries()) > 0 {
		return true
	}
	for _, child := range meta.Containers() {
		if metaHoldsEntry(child) {
			return true
		}
	}
	for _, child := range meta.Lists() {
		if metaHoldsEntry(child) {
			return true
		}
	}
	return false
}

// SerializeChangeFile renders tree, meta, and structural ops into a per-user
// change file. New-config, mixed-config and structural op lines are emitted
// before the set/delete body.
func SerializeChangeFile(tree *Tree, meta *MetaTree, ops []StructuralOp, schema *Schema) string {
	var b textbuf.Buffer
	writeBaselineLines(&b, meta)
	for i := range ops {
		b.Str(formatStructuralLine(ops[i]))
		b.Byte('\n')
	}
	body := SerializeSetWithMeta(tree, meta, schema)
	if body != "" {
		b.Str(body)
	}
	return b.String()
}

// parseKeyMoveLine parses a rename or copy-entry line, the two ops that take
// one keyed list entry to a new key.
// Form: <token> <parent-path> <list-name> <old-key> to <new-key>, each a
// token split by splitQuotedTokens, so a key holding spaces (a multi-leaf
// address) is one quoted token. `to` is read at its fixed place, second to
// last, so a key spelled `to` reads back exact. A record written raw before
// keys were quoted loads as it did.
func parseKeyMoveLine(lineNum int, entry MetaEntry, cmdLine string, opType StructuralOpType) (StructuralOp, error) {
	token := string(opType)
	tokens, err := splitQuotedTokens(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: %s: %w", lineNum, token, err)
	}
	if len(tokens) < 5 {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires <parent-path> <list-name> <old-key> to <new-key>", lineNum, token)
	}
	if tokens[0] != token {
		return StructuralOp{}, fmt.Errorf("line %d: not a %s line", lineNum, token)
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires #user metadata", lineNum, token)
	}

	toIdx := len(tokens) - 2
	if tokens[toIdx] != ChangeFileToToken {
		return StructuralOp{}, fmt.Errorf("line %d: %s must end with 'to <new-key>'", lineNum, token)
	}
	if toIdx < 3 {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires list-name and old-key", lineNum, token)
	}

	oldKey := tokens[toIdx-1]
	listName := tokens[toIdx-2]
	newKey := tokens[toIdx+1]
	parentPath := tokens[1 : toIdx-2]
	if newKey == "" { // An empty key arrives only as a quoted `""`.
		return StructuralOp{}, fmt.Errorf("line %d: %s requires a new key", lineNum, token)
	}

	return StructuralOp{
		Type:       opType,
		User:       entry.User,
		Source:     entry.Source,
		Time:       entry.Time,
		ParentPath: parentPath,
		ListName:   listName,
		OldKey:     oldKey,
		NewKey:     newKey,
	}, nil
}

// formatKeyMoveLine serializes a rename or copy-entry op. The zero Type is a
// rename, as it always was for change files written before the type existed.
func formatKeyMoveLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	if op.Type == StructuralOpCopyEntry {
		b.Str(ChangeFileCopyEntryToken)
	} else {
		b.Str(ChangeFileRenameToken)
	}
	b.Byte(' ')
	// Each token goes through QuoteIfNeeded, so parseKeyMoveLine splits the
	// record back exactly (splitQuotedTokens is its inverse).
	for _, parent := range op.ParentPath {
		b.Str(QuoteIfNeeded(parent))
		b.Byte(' ')
	}
	b.Str(QuoteIfNeeded(op.ListName))
	b.Byte(' ')
	b.Str(QuoteIfNeeded(op.OldKey))
	b.Byte(' ')
	b.Str(ChangeFileToToken)
	b.Byte(' ')
	b.Str(QuoteIfNeeded(op.NewKey))
	return b.String()
}

// parseToggleLine parses a creation or leaf/path deactivate/activate op line.
// Form: <token> <parent-path...> <name>, where name is the leaf for leaf
// toggles and the last path element for creation and path toggles.
func parseToggleLine(lineNum int, entry MetaEntry, cmdLine string, opType StructuralOpType) (StructuralOp, error) {
	tokens, err := ParseEditPath(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: %w", lineNum, err)
	}
	if len(tokens) < 2 {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires a path", lineNum, opType)
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires #user metadata", lineNum, opType)
	}
	parentPath := tokens[1 : len(tokens)-1]
	return StructuralOp{
		Type:       opType,
		User:       entry.User,
		Source:     entry.Source,
		Time:       entry.Time,
		ParentPath: parentPath,
		ListName:   tokens[len(tokens)-1],
	}, nil
}

// formatToggleLine serializes a creation or leaf/path deactivate/activate op.
// The op type is its own change-file token, except on an implied creation.
func formatToggleLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	token := string(op.Type)
	if op.Implied {
		token = ChangeFileCreateSourceToken
	}
	b.Str(token)
	b.Byte(' ')
	if len(op.ParentPath) != 0 {
		writeListAddress(&b, op.ParentPath)
		b.Byte(' ')
	}
	b.Str(QuoteIfNeeded(op.ListName))
	return b.String()
}

// readStructuralOp reads an operation line with its base. matched is false for
// every other line.
func readStructuralOp(schema *Schema, lineNum int, entry MetaEntry, cmdLine string) (op StructuralOp, matched bool, err error) {
	op, err, matched = parseStructuralOp(lineNum, entry, cmdLine)
	if err != nil {
		return StructuralOp{}, matched, err
	}
	if !matched {
		return StructuralOp{}, false, nil // Any other line of the file.
	}
	if err := refuseOperationBase(schema, entry, op); err != nil {
		return StructuralOp{}, true, newLineError(lineNum, err)
	}
	op.Base = entry.Base
	return op, true, nil
}

// parseStructuralOp dispatches structural op parsing by the first token. It
// leaves the base of the line to readStructuralOp.
// Returns (op, nil, true) on success, (_, err, true) on parse error,
// or (_, nil, false) if the line is not a structural op.
func parseStructuralOp(lineNum int, entry MetaEntry, cmdLine string) (StructuralOp, error, bool) {
	token, _, found := strings.Cut(cmdLine, " ")
	if !found {
		return StructuralOp{}, nil, false
	}
	switch token {
	case ChangeFileCreateEntryToken:
		op, err := parseToggleLine(lineNum, entry, cmdLine, StructuralOpCreateEntry)
		return op, err, true
	case ChangeFileCreateSourceToken:
		op, err := parseToggleLine(lineNum, entry, cmdLine, StructuralOpCreateEntry)
		op.Implied = err == nil
		return op, err, true
	case ChangeFileRenameToken:
		op, err := parseKeyMoveLine(lineNum, entry, cmdLine, StructuralOpRename)
		return op, err, true
	case ChangeFileDeleteEntryToken:
		op, err := parseDeleteEntryLine(lineNum, entry, cmdLine)
		return op, err, true
	case ChangeFileDeleteContainerToken:
		op, err := parseDeleteContainerLine(lineNum, entry, cmdLine)
		return op, err, true
	case ChangeFileDeleteListToken:
		op, err := parseDeleteListLine(lineNum, entry, cmdLine)
		return op, err, true
	case ChangeFileInsertMemberToken:
		op, err := parseInsertMemberLine(lineNum, entry, cmdLine)
		return op, err, true
	case ChangeFileDeactivateMemberToken:
		op, err := parseMemberToggleLine(lineNum, entry, cmdLine, StructuralOpDeactivateMember)
		return op, err, true
	case ChangeFileActivateMemberToken:
		op, err := parseMemberToggleLine(lineNum, entry, cmdLine, StructuralOpActivateMember)
		return op, err, true
	case ChangeFileCopyEntryToken:
		op, err := parseKeyMoveLine(lineNum, entry, cmdLine, StructuralOpCopyEntry)
		return op, err, true
	case ChangeFileInsertEntryToken:
		op, err := parseInsertEntryLine(lineNum, entry, cmdLine)
		return op, err, true
	case ChangeFileDeactivateLeafToken:
		op, err := parseToggleLine(lineNum, entry, cmdLine, StructuralOpDeactivateLeaf)
		return op, err, true
	case ChangeFileActivateLeafToken:
		op, err := parseToggleLine(lineNum, entry, cmdLine, StructuralOpActivateLeaf)
		return op, err, true
	case ChangeFileDeactivatePathToken:
		op, err := parseToggleLine(lineNum, entry, cmdLine, StructuralOpDeactivatePath)
		return op, err, true
	case ChangeFileActivatePathToken:
		op, err := parseToggleLine(lineNum, entry, cmdLine, StructuralOpActivatePath)
		return op, err, true
	}
	return StructuralOp{}, nil, false
}

// formatStructuralLine serializes a structural op into its change-file line.
func formatStructuralLine(op StructuralOp) string {
	switch op.Type {
	case StructuralOpCreateEntry:
		return formatToggleLine(op)
	case StructuralOpDeleteEntry:
		return formatDeleteEntryLine(op)
	case StructuralOpDeleteContainer:
		return formatDeleteContainerLine(op)
	case StructuralOpDeleteList:
		return formatDeleteListLine(op)
	case StructuralOpInsertMember:
		return formatInsertMemberLine(op)
	case StructuralOpInsertEntry:
		return formatInsertEntryLine(op)
	case StructuralOpDeactivateMember, StructuralOpActivateMember:
		return formatMemberToggleLine(op)
	case StructuralOpDeactivateLeaf, StructuralOpActivateLeaf, StructuralOpDeactivatePath, StructuralOpActivatePath:
		return formatToggleLine(op)
	case "", StructuralOpRename, StructuralOpCopyEntry:
		return formatKeyMoveLine(op)
	default:
		panic("BUG: invalid structural operation")
	}
}

// parseInsertMemberLine parses a positional leaf-list insert op line.
// Form: insert-member <parent-path> <leaf> <member> first|last
// or:   insert-member <parent-path> <leaf> <member> before|after <ref>
// A quoted `first` or `last` is a reference of that name, never a position.
func parseInsertMemberLine(lineNum int, entry MetaEntry, cmdLine string) (StructuralOp, error) {
	tokens, quoted, err := ParseEditWords(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: insert-member: %w", lineNum, err)
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires #user metadata", lineNum, ChangeFileInsertMemberToken)
	}

	op := StructuralOp{
		Type:   StructuralOpInsertMember,
		User:   entry.User,
		Source: entry.Source,
		Time:   entry.Time,
	}
	var rest []string
	last := tokens[len(tokens)-1]
	switch {
	case len(tokens) >= 4 && isListEnd(last) && !quoted[len(tokens)-1]:
		op.Position = last
		rest = tokens[1 : len(tokens)-1]
	case len(tokens) >= 5 && (tokens[len(tokens)-2] == InsertBefore || tokens[len(tokens)-2] == InsertAfter):
		op.Position = tokens[len(tokens)-2]
		op.OldKey = last
		rest = tokens[1 : len(tokens)-2]
	default:
		return StructuralOp{}, fmt.Errorf("line %d: %s requires <parent-path> <leaf> <member> first|last|before <ref>|after <ref>", lineNum, ChangeFileInsertMemberToken)
	}
	if len(rest) < 2 {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires a leaf name and a member", lineNum, ChangeFileInsertMemberToken)
	}
	op.NewKey = rest[len(rest)-1]
	op.ListName = rest[len(rest)-2]
	op.ParentPath = rest[:len(rest)-2]
	return op, nil
}

// parseInsertEntryLine parses a list entry move op line.
// Form: insert-entry <parent-path...> <list> <entry> before|after <reference>
// Each key is one token, quoted when it holds spaces. The position is read at
// its fixed place, second to last, so an entry named `before` reads back exact.
func parseInsertEntryLine(lineNum int, entry MetaEntry, cmdLine string) (StructuralOp, error) {
	tokens, err := ParseEditPath(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: %s: %w", lineNum, ChangeFileInsertEntryToken, err)
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires #user metadata", lineNum, ChangeFileInsertEntryToken)
	}
	if len(tokens) < 5 {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires <list> <entry> before|after <reference>", lineNum, ChangeFileInsertEntryToken)
	}
	reference, position := tokens[len(tokens)-1], tokens[len(tokens)-2]
	if position != InsertBefore && position != InsertAfter {
		return StructuralOp{}, fmt.Errorf("line %d: %s must end with 'before <reference>' or 'after <reference>'", lineNum, ChangeFileInsertEntryToken)
	}
	return StructuralOp{
		Type:       StructuralOpInsertEntry,
		User:       entry.User,
		Source:     entry.Source,
		Time:       entry.Time,
		ParentPath: tokens[1 : len(tokens)-4],
		ListName:   tokens[len(tokens)-4],
		OldKey:     tokens[len(tokens)-3],
		NewKey:     reference,
		Position:   position,
	}, nil
}

func formatInsertEntryLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	b.Str(ChangeFileInsertEntryToken)
	b.Byte(' ')
	if len(op.ParentPath) != 0 {
		writeListAddress(&b, op.ParentPath)
		b.Byte(' ')
	}
	b.Str(QuoteIfNeeded(op.ListName))
	b.Byte(' ')
	b.Str(QuoteIfNeeded(op.OldKey))
	b.Byte(' ')
	b.Str(op.Position)
	b.Byte(' ')
	b.Str(QuoteIfNeeded(op.NewKey))
	return b.String()
}

// parseMemberToggleLine parses a deactivate-member or activate-member op line.
// Form: <token> <parent-path> <leaf> <member>.
func parseMemberToggleLine(lineNum int, entry MetaEntry, cmdLine string, opType StructuralOpType) (StructuralOp, error) {
	tokens, err := ParseEditPath(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: %s: %w", lineNum, opType, err)
	}
	if len(tokens) < 3 {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires <leaf> <member>", lineNum, tokens[0])
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: %s requires #user metadata", lineNum, tokens[0])
	}
	return StructuralOp{
		Type:       opType,
		User:       entry.User,
		Source:     entry.Source,
		Time:       entry.Time,
		ParentPath: tokens[1 : len(tokens)-2],
		ListName:   tokens[len(tokens)-2],
		NewKey:     tokens[len(tokens)-1],
	}, nil
}

func formatInsertMemberLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	b.Str(ChangeFileInsertMemberToken)
	b.Byte(' ')
	if len(op.ParentPath) != 0 {
		writeListAddress(&b, op.ParentPath)
		b.Byte(' ')
	}
	b.Str(op.ListName)
	b.Byte(' ')
	b.Str(QuoteIfNeeded(op.NewKey))
	b.Byte(' ')
	b.Str(op.Position)
	switch {
	case op.OldKey == "":
	case isListEnd(op.OldKey):
		b.Str(` "`).Str(op.OldKey).Byte('"') // Bare, it would read as the position.
	default:
		b.Byte(' ').Str(QuoteIfNeeded(op.OldKey))
	}
	return b.String()
}

// isListEnd reports whether word is a position that needs no reference member.
func isListEnd(word string) bool { return word == InsertFirst || word == InsertLast }

func formatMemberToggleLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	if op.Type == StructuralOpActivateMember {
		b.Str(ChangeFileActivateMemberToken)
	} else {
		b.Str(ChangeFileDeactivateMemberToken)
	}
	b.Byte(' ')
	if len(op.ParentPath) != 0 {
		writeListAddress(&b, op.ParentPath)
		b.Byte(' ')
	}
	b.Str(op.ListName)
	b.Byte(' ')
	b.Str(QuoteIfNeeded(op.NewKey))
	return b.String()
}

// parseDeleteEntryLine parses a delete-entry structural op line.
func parseDeleteEntryLine(lineNum int, entry MetaEntry, cmdLine string) (StructuralOp, error) {
	tokens, err := ParseEditPath(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: delete-entry: %w", lineNum, err)
	}
	if len(tokens) < 3 {
		return StructuralOp{}, fmt.Errorf("line %d: delete-entry requires <list-name> <key>", lineNum)
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: delete-entry requires #user metadata", lineNum)
	}
	key := tokens[len(tokens)-1]
	listName := tokens[len(tokens)-2]
	parentPath := tokens[1 : len(tokens)-2]
	return StructuralOp{
		Type:       StructuralOpDeleteEntry,
		User:       entry.User,
		Source:     entry.Source,
		Time:       entry.Time,
		ParentPath: parentPath,
		ListName:   listName,
		OldKey:     key,
	}, nil
}

// parseDeleteContainerLine parses a delete-container structural op line.
func parseDeleteContainerLine(lineNum int, entry MetaEntry, cmdLine string) (StructuralOp, error) {
	tokens, err := ParseEditPath(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: delete-container: %w", lineNum, err)
	}
	if len(tokens) < 2 {
		return StructuralOp{}, fmt.Errorf("line %d: delete-container requires <container-name>", lineNum)
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: delete-container requires #user metadata", lineNum)
	}
	containerName := tokens[len(tokens)-1]
	parentPath := tokens[1 : len(tokens)-1]
	return StructuralOp{
		Type:       StructuralOpDeleteContainer,
		User:       entry.User,
		Source:     entry.Source,
		Time:       entry.Time,
		ParentPath: parentPath,
		ListName:   containerName,
	}, nil
}

func formatDeleteEntryLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	b.Str(ChangeFileDeleteEntryToken)
	b.Byte(' ')
	if len(op.ParentPath) != 0 {
		writeListAddress(&b, op.ParentPath)
		b.Byte(' ')
	}
	b.Str(op.ListName)
	b.Byte(' ')
	b.Str(QuoteIfNeeded(op.OldKey))
	return b.String()
}

func formatDeleteContainerLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	b.Str(ChangeFileDeleteContainerToken)
	b.Byte(' ')
	if len(op.ParentPath) != 0 {
		writeListAddress(&b, op.ParentPath)
		b.Byte(' ')
	}
	b.Str(op.ListName)
	return b.String()
}

func parseDeleteListLine(lineNum int, entry MetaEntry, cmdLine string) (StructuralOp, error) {
	tokens, err := ParseEditPath(cmdLine)
	if err != nil {
		return StructuralOp{}, fmt.Errorf("line %d: delete-list: %w", lineNum, err)
	}
	if len(tokens) < 2 {
		return StructuralOp{}, fmt.Errorf("line %d: delete-list requires <list-name>", lineNum)
	}
	if entry.User == "" {
		return StructuralOp{}, fmt.Errorf("line %d: delete-list requires #user metadata", lineNum)
	}
	listName := tokens[len(tokens)-1]
	parentPath := tokens[1 : len(tokens)-1]
	return StructuralOp{
		Type:       StructuralOpDeleteList,
		User:       entry.User,
		Source:     entry.Source,
		Time:       entry.Time,
		ParentPath: parentPath,
		ListName:   listName,
	}, nil
}

func formatDeleteListLine(op StructuralOp) string {
	var b textbuf.Buffer
	writeOperationPrefix(&b, op)
	b.Str(ChangeFileDeleteListToken)
	b.Byte(' ')
	if len(op.ParentPath) != 0 {
		writeListAddress(&b, op.ParentPath)
		b.Byte(' ')
	}
	b.Str(op.ListName)
	return b.String()
}

func joinChangePath(parentPath string, elems ...string) string {
	parts := make([]string, 0, len(elems)+1)
	if parentPath != "" {
		parts = append(parts, parentPath)
	}
	for _, elem := range elems {
		if elem != "" {
			parts = append(parts, QuoteIfNeeded(elem))
		}
	}
	return textbuf.Join(parts, " ")
}
