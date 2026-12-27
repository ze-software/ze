// Design: docs/architecture/config/yang-config-design.md — config tree mutation commands
// Overview: model_commands.go — command dispatch

package cli

import (
	"errors"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const errReadOnlyPathFormat = "path %s is read-only (config false)"

var (
	errUsageSetPathValue                      = errors.New("usage: set <path> <value>")
	errUsageDeletePath                        = errors.New("usage: delete <path>")
	errUsageInsertPathValueFirstlastbeforeRef = errors.New("usage: insert <leaf-list path> <value> first|last|before <ref>|after <ref>, or insert <list path> <entry> before|after <entry>")
	errUsageRenamePathOldNameTo               = errors.New("usage: rename <path> <old-name> to <new-name>")
	errUsageCopyPathSourceToDestination       = errors.New("usage: copy <path> <source> to <destination>")
)

func (m *Model) cmdSet(args []string) (commandResult, error) {
	if len(args) < 1 {
		return commandResult{}, errUsageSetPathValue
	}

	// tokenizeCommand already handles quotes, so args are clean tokens.
	// Schema flags end at the path; ordinary settings end with a value.
	fullPath := make([]string, 0, len(m.contextPath)+len(args))
	fullPath = append(fullPath, m.contextPath...)
	fullPath = append(fullPath, args...)

	// The address parse runs over every token before the value is split
	// off: a path ending at a keyed list entry (`... subnet 192.168.3.0/24`
	// or `... fe80::b interface zbl1`) creates that entry rather than
	// splitting the key off as a leaf value, and a key leaf given twice is
	// refused before anything changes. A path ending at a list's own key leaf
	// keyword with no value (`... redistribute source`) falls through so it
	// is refused as a missing key rather than creating an entry named after
	// the key leaf.
	entry, address, isEntry, err := m.editor.ListEntryCreateTarget(fullPath)
	if err != nil {
		if refusal, isValue := valueRefusal(err); isValue {
			// The address walker judges a non-first key's value. Its path
			// ends at that key's keyword, immediately before the refused word.
			// A later credential remains part of the correction, masked by
			// its declaration before any complete command is rendered.
			displayArgs := slices.Clone(args)
			value := args[len(args)-1]
			displayArgs[len(args)-1] = m.editor.DisplayValueAtPath(fullPath[:len(fullPath)-1], value)
			var placeholders []int
			if displayArgs[len(args)-1] != value {
				placeholders = append(placeholders, len(args)-1)
			}
			return commandResult{}, FramedWordRefusal(err, cmdSet, m.contextPath, displayArgs, len(refusal.Segments())-len(m.contextPath), m.operatorPosition(), placeholders...)
		}
		return commandResult{}, fmt.Errorf("set failed: %w", err)
	}
	if isEntry {
		return m.createListEntry(entry, fullPath, address, args)
	}

	// A presence container or an empty leaf is complete at its final keyword.
	// Resolve it before splitting a value, including a single word in edit mode.
	if node := m.editor.schema.LookupTokenPath(fullPath); node != nil {
		flag := false
		switch n := node.(type) {
		case *config.ContainerNode:
			flag = n.Presence
		case *config.LeafNode:
			flag = n.Type == config.TypeEmpty
		}
		if flag {
			if err := m.completer.validateTokenPath(fullPath); err != nil {
				return commandResult{}, err
			}
			if m.completer.isConfigFalse(fullPath) {
				return commandResult{}, fmt.Errorf(errReadOnlyPathFormat, config.FormatEditPath(fullPath))
			}
			if err := m.editor.SetValue(fullPath[:len(fullPath)-1], fullPath[len(fullPath)-1], "true"); err != nil {
				return commandResult{}, fmt.Errorf("set failed: %w", err)
			}
			m.refreshActiveBackends()
			var tb textbuf.Buffer
			tb.Str((CommandWords{tokens: slices.Concat([]string{cmdSet}, fullPath)}).String())
			m.editor.appendConflictStatus(&tb)
			return commandResult{statusMessage: tb.String(), refreshConfig: true, revalidate: true}, nil
		}
	}

	value := fullPath[len(fullPath)-1]
	path := fullPath[:len(fullPath)-1]

	if len(path) < 1 {
		return commandResult{}, errUsageSetPathValue
	}

	key := path[len(path)-1]
	containerPath := path[:len(path)-1]

	// When the path ends at a list's key leaf keyword (e.g., "next-hop address"),
	// the value is the key for a new list entry. Check BEFORE validateTokenPath
	// because the keyword at end-of-path would be rejected as "missing key value".
	isListKey := m.editor.isListKeyLeafPath(path)
	if isListKey {
		listName := containerPath[len(containerPath)-1]
		listParent := containerPath[:len(containerPath)-1]
		if len(listParent) > 0 {
			if err := m.completer.validateTokenPath(listParent); err != nil {
				return commandResult{}, err
			}
		}
		if m.completer.isConfigFalse(path) {
			return commandResult{}, fmt.Errorf(errReadOnlyPathFormat, config.FormatEditPath(path))
		}
		if err := m.editor.ensureListEntry(listParent, listName, []string{value}); err != nil {
			// The destination key is the last word typed (AC-33), but the
			// creator can refuse an ancestor key first (AC-30).
			if refusal, isValue := valueRefusal(err); isValue {
				if len(refusal.Segments()) <= len(containerPath) {
					return commandResult{}, FramedKeyRefusal(err, cmdSet, m.contextPath, args, m.operatorPosition())
				}
				return commandResult{}, FramedSetRefusal(err, m.contextPath, args, m.operatorPosition())
			}
			return commandResult{}, fmt.Errorf("set failed: %w", err)
		}
	} else {
		// A path ending at an entry's own key leaf would store the key as a
		// second value; only rename changes an entry's key (AC-33, AC-34).
		if err := InEntryKeyLeafRefusal(m.editor.schema, path, m.contextPath, m.operatorPosition()); err != nil {
			return commandResult{}, err
		}
		// Validate the full token path (with list keys) against schema.
		if err := m.completer.validateTokenPath(path); err != nil {
			return commandResult{}, err
		}
		if leaf, ok := m.editor.schema.LookupTokenPath(path).(*config.LeafNode); ok && leaf.Type == config.TypeEmpty {
			command := (CommandWords{tokens: slices.Concat([]string{cmdSet}, path)}).String()
			return commandResult{}, fmt.Errorf("%s is a flag and takes no value; run %s", key, command)
		}
		// Validate value against YANG type before applying. A value refusal
		// is the schema's operator error, masked on a secret leaf where it is
		// built, and its fix is this `set` as typed here, corrected; any other
		// refusal names what it refused, so it is masked here.
		if err := m.completer.ValidateValueAtPath(path, value); err != nil {
			if _, isValue := valueRefusal(err); isValue {
				return commandResult{}, FramedSetRefusal(err, m.contextPath, args, m.operatorPosition())
			}
			return commandResult{}, errors.New(m.editor.DisplayMessageAtPath(path, err.Error(), value))
		}
		if err := m.editor.SetValue(containerPath, key, value); err != nil {
			// The creator refused a new entry's key on the way (AC-25,
			// AC-30): the fix is this `set` with that key corrected.
			if _, isValue := valueRefusal(err); isValue {
				displayArgs := slices.Clone(args)
				displayArgs[len(args)-1] = m.editor.DisplayValueAtPath(path, value)
				var placeholders []int
				if displayArgs[len(args)-1] != value {
					placeholders = append(placeholders, len(args)-1)
				}
				return commandResult{}, FramedKeyRefusal(err, cmdSet, m.contextPath, displayArgs, m.operatorPosition(), placeholders...)
			}
			return commandResult{}, fmt.Errorf("set failed: %w", err)
		}
	}

	// Update completer with mutated tree
	m.refreshActiveBackends()

	var tb textbuf.Buffer
	if isListKey {
		// A list key names an entry rather than holding a value, so no schema
		// leaf can mark it as a secret.
		tb.Str("created ").Str(containerPath[len(containerPath)-1]).Byte(' ').Str(value)
	} else {
		displayPath := append(append([]string{}, containerPath...), key)
		// The status line echoes what the operator typed. A credential typed
		// here would sit in the scrollback of a shared terminal.
		tb.Str("set ").Join(displayPath, " ").Byte(' ').Str(m.editor.DisplayValueAtPath(path, value))
	}

	// Detect conflicts with other users' change files after each edit.
	m.editor.appendConflictStatus(&tb)
	msg := tb.String()

	return commandResult{
		statusMessage: msg,
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// createListEntry creates the entry a `set` path names by its full address
// (a single key or a multi-leaf key's first value and pairs) and reports it.
// args are the words typed after `set`, for the fix of a refused key.
func (m *Model) createListEntry(entry config.ListEntryTarget, fullPath, address, args []string) (commandResult, error) {
	if err := m.completer.validateTokenPath(fullPath); err != nil {
		return commandResult{}, err
	}
	if m.completer.isConfigFalse(fullPath) {
		return commandResult{}, fmt.Errorf(errReadOnlyPathFormat, config.FormatEditPath(fullPath))
	}
	if err := m.editor.ensureListEntry(entry.ParentPath, entry.ListName, address); err != nil {
		if _, isValue := valueRefusal(err); isValue {
			return commandResult{}, FramedKeyRefusal(err, cmdSet, m.contextPath, args, m.operatorPosition())
		}
		return commandResult{}, fmt.Errorf("set failed: %w", err)
	}
	m.refreshActiveBackends()
	var tb textbuf.Buffer
	tb.Str("created ").Str(entry.ListName).Byte(' ').Join(address, " ")
	m.editor.appendConflictStatus(&tb)
	return commandResult{
		statusMessage: tb.String(),
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

func (m *Model) cmdDelete(args []string) (commandResult, error) {
	if len(args) < 1 {
		return commandResult{}, errUsageDeletePath
	}

	// Build full path with context
	fullPath := make([]string, 0, len(m.contextPath)+len(args))
	fullPath = append(fullPath, m.contextPath...)
	fullPath = append(fullPath, args...)

	// Use schema-aware delete to handle leaf values, containers, and list entries.
	if err := m.editor.DeleteByPath(fullPath); err != nil {
		return commandResult{}, fmt.Errorf("delete failed: %w", err)
	}

	// Update completer with mutated tree
	m.refreshActiveBackends()

	var tb textbuf.Buffer
	tb.Str("Deleted ").Join(fullPath, " ")

	// Detect conflicts with other users' change files after each edit.
	m.editor.appendConflictStatus(&tb)
	msg := tb.String()

	return commandResult{
		statusMessage: msg,
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// cmdDeactivate marks a config node as inactive.
func (m *Model) cmdDeactivate(args []string) (commandResult, error) {
	return m.runActivation(args, false)
}

// cmdActivate clears the inactive flag from a config node.
func (m *Model) cmdActivate(args []string) (commandResult, error) {
	return m.runActivation(args, true)
}

// runActivation backs both cmdDeactivate (activate=false) and cmdActivate
// (activate=true). The schema check and the operator's context are the
// model's; the dispatch and the wording are Editor.ApplyActivation, which the
// web terminal runs too.
func (m *Model) runActivation(args []string, activate bool) (commandResult, error) {
	verb := "deactivate"
	if activate {
		verb = "activate"
	}
	if len(args) < 1 {
		return commandResult{}, fmt.Errorf("usage: %s <path>", verb)
	}

	fullPath := make([]string, 0, len(m.contextPath)+len(args))
	fullPath = append(fullPath, m.contextPath...)
	fullPath = append(fullPath, args...)

	// A leaf-list value is no schema node, so only the other paths are checked.
	if _, _, isLeafList := m.resolveLeafListValue(fullPath); !isLeafList {
		if err := m.completer.validateTokenPath(fullPath); err != nil {
			return commandResult{}, err
		}
	}
	msg, err := m.editor.ApplyActivation(fullPath, activate)
	if err != nil {
		return commandResult{}, m.activationRefusal(err, verb, args)
	}
	m.refreshActiveBackends()
	var tb textbuf.Buffer
	tb.Str(msg)
	m.editor.appendConflictStatus(&tb)
	return commandResult{
		statusMessage: tb.String(),
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// activationRefusal answers the error ApplyActivation gave for verb (activate
// or deactivate) and args, the words the operator typed after it. A key the
// list refuses (a session write-through that would create the entry) answers
// the shared key refusal, with the line typed as its fix and the key
// corrected (FramedKeyRefusal, AC-31), as the web terminal answers it; any
// other error is answered as it is.
func (m *Model) activationRefusal(err error, verb string, args []string) error {
	if _, refused := valueRefusal(err); refused {
		return FramedKeyRefusal(err, verb, m.contextPath, args, m.operatorPosition())
	}
	return err
}

// resolveLeafListValue is a thin wrapper around Editor.ResolveLeafListValue.
// Kept for the existing call sites; new code should use the Editor method
// directly.
func (m *Model) resolveLeafListValue(fullPath []string) (parentPath []string, leafListName string, ok bool) {
	if m.editor == nil {
		return nil, "", false
	}
	return m.editor.ResolveLeafListValue(fullPath)
}

// cmdInsert places a leaf-list value, or moves a list entry. The schema picks
// the form: a path that names an entry of a list is a move (cmdInsertEntry),
// and every other path takes the leaf-list form.
//
//	insert <leaf-list path> <value> first|last|before <ref>|after <ref>
//	insert <list path> <entry> before|after <entry>
//
// Limitation of the leaf-list form: its position is read from the end of the
// line, so a reference spelled `first` or `last` reads as the position.
func (m *Model) cmdInsert(args []string) (commandResult, error) {
	typedPath := slices.Concat(m.contextPath, args)
	entry, isEntry, walkErr := config.WalkListEntryPath(m.editor.schema, typedPath)
	if isEntry {
		return m.cmdInsertEntry(args, typedPath, entry)
	}

	pathAndValue, position, ref := splitMemberInsert(args)
	if len(pathAndValue) < 2 {
		// No position stands where the leaf-list form reads one. A line that
		// reaches a leaf-list lacks its value or its position; in any other, a
		// word of the path or an entry address is at fault.
		if _, node := m.knownInsertWords(typedPath); walkErr == nil && isLeafListNode(node) {
			return commandResult{}, errUsageInsertPathValueFirstlastbeforeRef
		}
		return commandResult{}, m.insertPathRefusal(args, typedPath, walkErr)
	}

	value := pathAndValue[len(pathAndValue)-1]
	pathTokens := pathAndValue[:len(pathAndValue)-1]

	// Build full path to the leaf-list: context + path tokens
	fullPath := make([]string, 0, len(m.contextPath)+len(pathTokens))
	fullPath = append(fullPath, m.contextPath...)
	fullPath = append(fullPath, pathTokens...)

	// Validate the target is a leaf-list using schema-aware path walk.
	// Append a dummy value so resolveLeafListValue sees the leaf-list as second-to-last.
	probePath := make([]string, len(fullPath)+1)
	copy(probePath, fullPath)
	probePath[len(fullPath)] = "__probe__"
	containerPath, leafListName, isLeafList := m.resolveLeafListValue(probePath)
	if !isLeafList {
		return commandResult{}, m.insertPathRefusal(args, typedPath, walkErr)
	}

	// Validate value against the leaf-list's YANG type before applying,
	// the same gate cmdSet applies to scalar leaves.
	// A value refusal's fix is this `insert` as typed here, the value
	// corrected.
	if err := m.completer.ValidateValueAtPath(fullPath, value); err != nil {
		refusal, isValue := valueRefusal(err)
		if !isValue {
			return commandResult{}, errors.New(m.editor.DisplayMessageAtPath(fullPath, err.Error(), value))
		}
		fixArgs := append(append(slices.Clone(pathTokens), value), args[len(pathAndValue):]...)
		fix := correctionFix(cmdInsert, m.contextPath, fixArgs, len(pathTokens), refusal)
		return commandResult{}, refusal.WithFix(FrameFix(fix, m.operatorPosition()))
	}

	if err := m.editor.InsertLeafListValue(containerPath, leafListName, value, position, ref); err != nil {
		// The creator refused a new entry's key on the way (AC-29): the fix
		// is this insert with that key corrected.
		if _, isValue := valueRefusal(err); isValue {
			return commandResult{}, FramedKeyRefusal(err, cmdInsert, m.contextPath, args, m.operatorPosition())
		}
		return commandResult{}, fmt.Errorf("insert failed: %w", err)
	}

	m.refreshActiveBackends()
	m.searchCache = ""

	var tb textbuf.Buffer
	tb.Str("Inserted ").Str(m.editor.DisplayValueAtPath(fullPath, value)).Str(" into ").Str(leafListName).Byte(' ').Str(position)
	if ref != "" {
		tb.Byte(' ').Str(ref)
	}

	m.editor.appendConflictStatus(&tb)
	msg := tb.String()

	return commandResult{
		statusMessage: msg,
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// cmdRename renames a list entry key, preserving its subtree and position.
// JunOS syntax: rename <list> <old-key> to <new-key>
// Works relative to current context.
//
//nolint:dupl // shares structure with cmdCopy but different operations (rename vs copy)
func (m *Model) cmdRename(args []string) (commandResult, error) {
	return m.listEntryMove(args, listEntryMoveRename)
}

// cmdCopy clones a list entry under a new key, preserving the source.
// JunOS syntax: copy <list> <old-key> to <new-key>
// Works relative to current context.
func (m *Model) cmdCopy(args []string) (commandResult, error) {
	return m.listEntryMove(args, listEntryMoveCopy)
}

// listEntryMoveVerb is what differs between rename and copy.
type listEntryMoveVerb struct {
	name  string // the command, in a refusal
	done  string // the status line's verb
	usage error
	apply func(e *Editor, parentPath []string, listName, key string, dst []string) error
}

var (
	listEntryMoveRename = listEntryMoveVerb{
		name: "rename", done: "Renamed", usage: errUsageRenamePathOldNameTo,
		apply: (*Editor).RenameListEntry,
	}
	listEntryMoveCopy = listEntryMoveVerb{
		name: "copy", done: "Copied", usage: errUsageCopyPathSourceToDestination,
		apply: (*Editor).CopyListEntry,
	}
)

// listEntryMove runs `rename` or `copy`: <path...> <source address> to
// <destination address>. The source address is read by the codec's one
// target walk, which reports where it ends; `to` must stand there, and the
// tokens after it are the destination address. Reading `to` at the end of
// the source, never by searching for it, keeps a key spelled `to` exact.
func (m *Model) listEntryMove(args []string, verb listEntryMoveVerb) (commandResult, error) {
	fullPath := make([]string, 0, len(m.contextPath)+len(args))
	fullPath = append(fullPath, m.contextPath...)
	fullPath = append(fullPath, args...)

	target, err := m.editor.resolveListTarget(verb.name, fullPath)
	if err != nil {
		return commandResult{}, err
	}
	if target.End+1 >= len(fullPath) {
		return commandResult{}, verb.usage
	}
	if fullPath[target.End] != "to" {
		return commandResult{}, verb.usage
	}
	dst := fullPath[target.End+1:]

	// Validate the destination against the YANG schema (same validation as
	// set paths).
	newPath := make([]string, 0, len(target.ParentPath)+1+len(dst))
	newPath = append(newPath, target.ParentPath...)
	newPath = append(newPath, target.ListName)
	newPath = append(newPath, dst...)
	if err := m.completer.validateTokenPath(newPath); err != nil {
		return commandResult{}, fmt.Errorf("invalid destination: %w", err)
	}

	if err := verb.apply(m.editor, target.ParentPath, target.ListName, target.Address.Key, dst); err != nil {
		// The destination key refused (ListEntryDestination): the fix is
		// this rename or copy with that key corrected (AC-26).
		if _, isValue := valueRefusal(err); isValue {
			return commandResult{}, FramedWordRefusal(err, verb.name, m.contextPath, args,
				target.End+1-len(m.contextPath), m.operatorPosition())
		}
		return commandResult{}, fmt.Errorf("%s failed: %w", verb.name, err)
	}

	m.refreshActiveBackends()
	m.searchCache = "" // tree changed, invalidate cached set-view

	var tb textbuf.Buffer
	tb.Str(verb.done).Byte(' ').Str(target.ListName).Byte(' ').
		Join(fullPath[len(target.ParentPath)+1:target.End], " ").Str(" to ").Join(dst, " ")
	m.editor.appendConflictStatus(&tb)
	return commandResult{
		statusMessage: tb.String(),
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// appendConflictStatus reports an inconclusive check separately from a real
// conflict. The edit already succeeded; neither outcome undoes that mutation.
func (e *Editor) appendConflictStatus(tb *textbuf.Buffer) {
	conflicts, err := e.detectConflicts()
	if err != nil {
		tb.Str(" (conflict check failed: ").Str(err.Error()).Byte(')')
		return
	}
	if len(conflicts) != 0 {
		tb.Str(" (conflict with ").Str(conflicts[0].OtherUser).Str(" on ").Str(conflicts[0].Path).Byte(')')
	}
}
