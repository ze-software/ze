// Design: docs/architecture/config/syntax.md -- Set-command parser with metadata annotations
// Related: setparser.go -- base set/delete/inactive parsing
// Related: change_base.go -- a digest or ^pending: in the ^ field

package config

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// A per-member draft cannot express no members or the empty token. Its
// empty Member field denotes the whole leaf and an empty Value deletes it.
func needsWholeAssignment(node *ValueOrArrayNode, members []string) bool {
	if !node.rejectsEmpty {
		return false
	}
	return len(members) == 0 || slices.Contains(members, "")
}

// LeafListAssignment spells a whole list for draft metadata. A present empty
// restriction needs a value because an empty metadata string deletes the leaf.
func LeafListAssignment(node Node, members []string) string {
	if len(members) == 0 {
		if RejectsEmptyList(node) {
			return EmptyLeafList
		}
	}
	return JoinLeafListMembers(members)
}

// sessionMemberCopies answers which members of items the `set` line of one
// session adds to the leaf-list name. A `ze:ordered` list keeps repeats, so
// two lines for one member can mean two things. Lines of one session are
// copies the list holds. The first line of a session for a member that the
// list already holds says only that this session set it too, and adds no copy
// (writeLeafListMemberLines writes one line per owner).
func sessionMemberCopies(tree *Tree, meta *MetaTree, name string, session MetaEntry, items []string) []string {
	copies := make([]string, 0, len(items))
	for _, item := range items {
		held, _ := tree.MultiValueMemberState(name, item)
		// The entries are read only for a held member: a draft has few of them.
		if held && !slices.ContainsFunc(meta.GetAllEntries(name), func(e MetaEntry) bool {
			return e.Value != "" && e.Member == item && e.SessionKey() == session.SessionKey()
		}) {
			continue
		}
		copies = append(copies, item)
	}
	return copies
}

// ParseWithMeta parses set-format input with optional metadata prefixes.
// Returns both the config Tree and a MetaTree with authorship information.
//
// Metadata tokens are consumed before the set/delete command:
//   - #user -> MetaEntry.User
//   - @source -> MetaEntry.Source (connection origin)
//   - %ISO8601 -> MetaEntry.Time (session start time)
//   - ^value -> MetaEntry.Previous, or MetaEntry.Base for a digest or ^pending:
//   - "# text" (hash + space) -> comment, line skipped
func (p *SetParser) ParseWithMeta(input string) (*Tree, *MetaTree, error) {
	tree := NewTree()
	meta := NewMetaTree()
	p.repeats = nil

	lineNum := 0

	for raw := range strings.SplitSeq(input, "\n") {
		lineNum++
		line := trimTokenSpace(raw)

		if line == "" {
			continue
		}

		// "#" or "# text" (hash + space) is a comment
		if line == "#" {
			continue
		}
		if strings.HasPrefix(line, "# ") {
			continue
		}

		// Extract metadata tokens and the remaining command
		entry, cmdLine, err := extractMeta(line)
		if err != nil {
			return nil, nil, newLineError(lineNum, err)
		}

		// After stripping metadata, we may have an empty line
		if cmdLine == "" {
			continue
		}

		if err := p.parseLineWithMeta(tree, meta, cmdLine, entry, lineNum); err != nil {
			if p.collectLineRefusal(err) {
				continue
			}
			return nil, nil, err
		}
	}

	// A repeat is judged once the text is read: a later line can deactivate
	// either of the two entries written under its key.
	if err := p.refuseUnadmittedRepeats(); err != nil {
		if !p.collectLineRefusal(err) {
			return nil, nil, err
		}
	}

	return tree, meta, nil
}

// maxMetaFieldLen caps the user and the source of a line, which are names.
const maxMetaFieldLen = 256

// capMetaField truncates a user or a source to maxMetaFieldLen bytes. A previous
// value is never cut: a cut secret does not decode, so nobody can read the file,
// and any other cut value reads as one that somebody changed. It is part of a
// line that is in memory already, so it needs no limit of its own.
func capMetaField(s string) string {
	if len(s) > maxMetaFieldLen {
		return s[:maxMetaFieldLen]
	}
	return s
}

// extractMeta consumes metadata tokens from the beginning of a line.
// Returns the MetaEntry and the remaining command string. An unquoted ^ field
// that opens as a digest or ^pending: does is a base, and a damaged one is an
// error: read as a previous value, it would go unnoticed.
func extractMeta(line string) (MetaEntry, string, error) {
	var entry MetaEntry
	remaining := line

	for remaining != "" {
		if remaining[0] == '#' && len(remaining) > 1 && remaining[1] != ' ' {
			// User metadata: #user (capped at 256 bytes to prevent abuse)
			// Legacy detection: #user@origin contains '@' -- split into User + Source.
			end := strings.IndexByte(remaining, ' ')
			var raw string
			if end == -1 {
				raw = remaining[1:]
				remaining = ""
			} else {
				raw = remaining[1:end]
				remaining = trimTokenSpace(remaining[end+1:])
			}
			if at := strings.IndexByte(raw, '@'); at > 0 && entry.Source == "" {
				entry.User = capMetaField(raw[:at])
				entry.Source = capMetaField(raw[at+1:])
			} else {
				entry.User = capMetaField(raw)
			}
			continue
		}

		if remaining[0] == '@' {
			// Source metadata: @origin (e.g., "local", "192.168.1.5") (capped at 256 bytes)
			// Legacy: if Source already set (from #user@origin split) and value looks
			// like ISO 8601, treat as Time instead of overwriting Source.
			end := strings.IndexByte(remaining, ' ')
			var val string
			if end == -1 {
				val = remaining[1:]
				remaining = ""
			} else {
				val = remaining[1:end]
				remaining = trimTokenSpace(remaining[end+1:])
			}
			if entry.Source == "" {
				entry.Source = capMetaField(val)
			} else {
				// Source already populated (legacy #user@origin split).
				// Try parsing as time -- old format used @ISO8601 for timestamp.
				if t, err := time.Parse(time.RFC3339, val); err == nil {
					entry.Time = t
				} else if t, err := time.Parse("2006-01-02T15:04:05Z", val); err == nil {
					entry.Time = t
				}
				// If not parseable as time, discard (don't overwrite Source).
			}
			continue
		}

		if remaining[0] == '%' {
			// Time metadata: %ISO8601 (session start time)
			end := strings.IndexByte(remaining, ' ')
			var timeStr string
			if end == -1 {
				timeStr = remaining[1:]
				remaining = ""
			} else {
				timeStr = remaining[1:end]
				remaining = trimTokenSpace(remaining[end+1:])
			}
			if t, err := time.Parse(time.RFC3339, timeStr); err == nil {
				entry.Time = t
			} else if t, err := time.Parse("2006-01-02T15:04:05Z", timeStr); err == nil {
				entry.Time = t
			} else if t, err := time.Parse("2006-01-02T15:04:05", timeStr); err == nil {
				entry.Time = t
			}
			continue
		}

		if remaining[0] == '^' {
			// Previous value metadata: ^value or ^"multi word value".
			// Quoted form supports backslash escapes: \", \\, \n, \r, \t.
			if len(remaining) > 2 && remaining[1] == '"' {
				// Quoted: find unescaped closing quote.
				var prev textbuf.Buffer
				i := 2
				for i < len(remaining) {
					if remaining[i] == '\\' && i+1 < len(remaining) {
						switch remaining[i+1] {
						case '"', '\\':
							prev.Byte(remaining[i+1])
							i += 2
							continue
						case 'n':
							prev.Byte('\n')
							i += 2
							continue
						case 'r':
							prev.Byte('\r')
							i += 2
							continue
						case 't':
							prev.Byte('\t')
							i += 2
							continue
						}
					}
					if remaining[i] == '"' {
						break
					}
					prev.Byte(remaining[i])
					i++
				}
				entry.Previous = prev.String()
				if !entry.Base.IsZero() {
					return MetaEntry{}, "", errBaseTwice
				}
				if i < len(remaining) {
					remaining = trimTokenSpace(remaining[i+1:])
				} else {
					remaining = ""
				}
			} else {
				// Unquoted: ^value, ^sha256:<digest> or ^pending:<list>.
				raw, rest, _ := strings.Cut(remaining[1:], " ")
				remaining = trimTokenSpace(rest)
				if !entry.Base.IsZero() {
					return MetaEntry{}, "", errBaseTwice
				}
				if !looksLikeChangeBase(raw) {
					entry.Previous = raw
					continue
				}
				if entry.Previous != "" {
					return MetaEntry{}, "", errBaseTwice
				}
				base, err := parseChangeBase(raw)
				if err != nil {
					return MetaEntry{}, "", err
				}
				entry.Base = base
			}
			continue
		}

		// Not a metadata token, stop consuming
		break
	}

	return entry, remaining, nil
}

// parseLineWithMeta parses a set/delete command and records metadata.
func (p *SetParser) parseLineWithMeta(tree *Tree, meta *MetaTree, line string, entry MetaEntry, lineNum int) error {
	var quoted *[]bool
	if p.candidateValues {
		p.quotedTokens = p.quotedTokens[:0]
		quoted = &p.quotedTokens
	}
	tokens, err := splitQuotedTokensMarked(line, quoted)
	if err != nil {
		return newLineError(lineNum, err)
	}
	if len(tokens) == 0 {
		return nil
	}

	cmd := tokens[0]
	tokens = tokens[1:]
	p.lineTokens = tokens

	if p.skipsLine(cmd, tokens, true) {
		return nil
	}
	if err := refuseSettingBase(p.schema, entry, cmd, tokens); err != nil {
		return newLineError(lineNum, err)
	}

	switch cmd {
	case cmdSet:
		return p.parseSetWithMeta(tree, meta, entry, tokens, lineNum)
	case cmdReplaceMembers:
		if entry.Source == "" {
			return lineErrorf(lineNum, "replace-members requires session source metadata")
		}
		if !p.candidateValues {
			// This explicit assignment judges delimiter completeness too.
			// Keep the canonical lexer's quote provenance for literal brackets.
			p.quotedTokens = p.quotedTokens[:0]
			tokens, err = splitQuotedTokensMarked(line, &p.quotedTokens)
			if err != nil {
				return newLineError(lineNum, err)
			}
			tokens = tokens[1:]
			p.lineTokens = tokens
		}
		p.replaceMembersLine = true
		err := p.parseSetWithMeta(tree, meta, entry, tokens, lineNum)
		p.replaceMembersLine = false
		return err
	case cmdNop:
		p.nopLine = true
		err := p.parseSetWithMeta(tree, meta, entry, tokens, lineNum)
		p.nopLine = false
		if err != nil {
			return err
		}
		p.markNopInactive(tree, p.schema.root, tokens)
		return nil
	case cmdDelete:
		if err := p.parseDelete(tree, tokens, lineNum); err != nil {
			return err
		}
		if err := p.recordDeleteMeta(tree, meta, entry, tokens); err != nil {
			return newLineError(lineNum, err)
		}
		return nil
	case cmdInactive:
		return p.parseInactive(tree, tokens, lineNum)
	case cmdComment:
		return p.parseComment(tree, tokens, lineNum)
	}

	return lineErrorf(lineNum, "unknown command: %s (expected set/nop/delete/inactive/comment)", cmd)
}

// parseSetWithMeta handles: set <path...> <value> and records metadata along the path.
// Tolerates structural-only commands (incomplete config) like parseSet.
func (p *SetParser) parseSetWithMeta(tree *Tree, meta *MetaTree, entry MetaEntry, tokens []string, lineNum int) error {
	if len(tokens) < 1 {
		return lineErrorf(lineNum, "set requires at least a path")
	}

	return p.setSyntaxRefusal(tokens, p.walkAndSetWithMeta(tree, meta, p.schema.root, entry, tokens, lineNum))
}

// walkAndSetWithMeta walks the path, sets the value, and records metadata at the leaf.
//
//nolint:cyclop // schema node dispatch mirrors walkAndSet
func (p *SetParser) walkAndSetWithMeta(tree *Tree, meta *MetaTree, parent Node, entry MetaEntry, tokens []string, lineNum int) error {
	if len(tokens) == 0 {
		if p.replaceMembersLine {
			return lineErrorf(lineNum, "replace-members requires a leaf-list and its values")
		}
		return nil // structural-only: container/entry exists, no leaf to set
	}

	name := tokens[0]
	tokens = tokens[1:]

	node := resolveSchemaNode(p.schema, parent, name)
	if node == nil {
		if p.preMigration {
			p.skipUnknownField(lineNum, name)
			return nil
		}
		return p.unknownField(lineNum, name, parent, tokens)
	}
	if p.replaceMembersLine {
		switch node.(type) {
		case *ContainerNode, *ListNode, *InlineListNode, *FlexNode, *ValueOrArrayNode:
			// Containers and entry codecs keep walking to the leaf-list.
		default:
			return lineErrorf(lineNum, "replace-members requires a plain leaf-list, not %s", name)
		}
	}

	hasMetadata := entry.User != "" || !entry.Time.IsZero() || entry.Source != ""

	// setLeafMeta records metadata and sets the value for a leaf-like node.
	setLeafMeta := func(value string) {
		tree.Set(name, value)
		if hasMetadata {
			entry.Value = value
			meta.SetEntry(name, entry)
		}
	}

	if leaf, ok := node.(*LeafNode); ok {
		if leaf.Type == TypeEmpty {
			if len(tokens) != 0 {
				return lineErrorf(lineNum, "leaf %s is a flag and takes no value", name)
			}
			setLeafMeta(configTrue)
			return nil
		}
		if len(tokens) != 1 {
			return lineErrorf(lineNum, "leaf %s expects exactly one value", name)
		}
		// A $9$ key decodes as it does in the hierarchical form (parseLeaf).
		// The session entry holds the decoded key too, as the tree does: the
		// editor replays and compares entries against tree values.
		value, err := decodeSecretLeaf(tree, name, leaf, tokens[0])
		if err != nil {
			return newLineError(lineNum, err)
		}
		// The ^previous key is written in the $9$ form too (encodeSecretMeta),
		// and the editor compares it with the committed key.
		entry.Previous, _, err = DecodeSecretText(name, leaf, entry.Previous)
		if err != nil {
			return lineErrorf(lineNum, "previous value: %w", err)
		}
		if !p.candidateValues {
			if err := ValidateLeafValue(leaf, p.lineAt(tokens), value); err != nil {
				return p.valueLineRefusal(lineNum, name, tokens, err)
			}
		}
		setLeafMeta(NormalizeLeafNodeValue(leaf, value))
		return nil
	}

	if multi, ok := node.(*MultiLeafNode); ok {
		if len(tokens) < 1 {
			return lineErrorf(lineNum, "multi-leaf %s expects at least one value", name)
		}
		value := textbuf.Join(tokens, " ")
		if !p.candidateValues {
			if err := ValidateLeafValue(multi.memberLeaf(), p.lineAt(tokens), value); err != nil {
				return p.valueLineRefusal(lineNum, name, tokens, err)
			}
		}
		tree.SetSlice(name, tokens)
		if hasMetadata {
			entry.Value = JoinLeafListMembers(tokens)
			meta.SetEntry(name, entry)
		}
		return nil
	}

	if bracket, ok := node.(*BracketLeafListNode); ok {
		if len(tokens) == 0 {
			return nil // structural-only: no value to set
		}
		// A member deactivation is not a value of the leaf: no metadata.
		if bracket.rejectsEmpty {
			tree.KeepEmptyList(name)
		}
		if handled, err := p.nopBracketMember(tree, bracket, name, tokens); handled {
			return err
		}
		// Each token is one member, a quoted one included, as walkAndSet
		// reads it. A contested entry's line spells its value in brackets
		// (bracketValue), so it reads back as members too.
		items, err := bracketMembers(bracket, p.lineAt(tokens), tokens)
		if p.candidateValues {
			candidateItems, complete := p.candidateMembers(tokens)
			if complete {
				// A lone legacy joined value keeps the old interpretation
				// when it passes. Other complete forms retain their decoded
				// member boundaries, including quoted literal brackets.
				if len(tokens) != 1 {
					items = candidateItems
				}
				if err != nil {
					items = candidateItems
				}
				// Leaf constraints are deferred only for a complete value.
				err = nil
			}
		}
		if err != nil {
			return p.valueLineRefusal(lineNum, name, tokens, err)
		}
		items = normalizeLeafListMembers(bracket, items)
		// Members plus the scalar mirror, as walkAndSet stores them. A later
		// line for the same leaf replaces an earlier one: a committed file
		// carries a leaf's earlier value as its own line, before the current.
		if err := setBracketLine(tree, name, items); err != nil {
			return lineErrorf(lineNum, "%s: %w", name, err)
		}
		if hasMetadata {
			entry.Value = LeafListAssignment(bracket, items)
			meta.SetEntry(name, entry)
		}
		return nil
	}

	if valueOrArray, ok := node.(*ValueOrArrayNode); ok {
		if len(tokens) == 0 {
			if p.replaceMembersLine {
				return lineErrorf(lineNum, "replace-members requires values for %s", name)
			}
			return nil // structural-only: no value to set
		}
		items := bracketItems(tokens)
		validate := !p.candidateValues
		if p.candidateValues || p.replaceMembersLine {
			candidateItems, complete := p.candidateMembers(tokens)
			if p.replaceMembersLine && !complete {
				return lineErrorf(lineNum, "replace-members has incomplete or unexpected brackets for %s", name)
			}
			if complete {
				items = candidateItems
			}
			if !complete {
				validate = true
			}
		}
		clean, deactivated := stripInactiveMemberPrefix(items)
		if validate {
			if err := p.validateValueOrArrayItems(valueOrArray, name, tokens, clean, lineNum); err != nil {
				return err
			}
		}
		if valueOrArray.rejectsEmpty {
			tree.KeepEmptyList(name)
		}
		clean = normalizeLeafListMembers(valueOrArray, clean)
		deactivated = normalizeLeafListMembers(valueOrArray, deactivated)
		whole := p.replaceMembersLine
		switch {
		case whole:
			tree.SetLeafListMembers(name, clean)
		case p.wholeLeafListNop(tokens):
			// Activation scope is independent of metadata ownership: a bracket
			// nop carries the full sequence but does not become replace-members.
			p.storeWholeLeafListNop(tree, valueOrArray, name, clean)
		case entry.Source != "":
			copies := sessionMemberCopies(tree, meta, name, entry, clean)
			p.storeValueOrArrayMembers(tree, valueOrArray, name, copies)
		default:
			p.storeValueOrArrayMembers(tree, valueOrArray, name, clean)
		}
		for _, member := range deactivated {
			_ = tree.DeactivateMultiValue(name, member)
		}
		if hasMetadata {
			switch {
			case entry.Source == "":
				// Committed annotation (no @source): one entry for the leaf,
				// matching the bracket-form line buildCommitMeta writes. No
				// Value: the tree's member list is the source of truth, and a
				// joined Value would be re-emitted as one quoted token by the
				// contested-leaf serializer when annotations accumulate.
				meta.SetEntry(name, entry)
			case whole, needsWholeAssignment(valueOrArray, clean):
				entry.Value = LeafListAssignment(valueOrArray, clean)
				meta.SetEntry(name, entry)
			default:
				// Session line: one entry per member so concurrent sessions
				// can add/remove independent members without contesting the
				// whole leaf.
				for _, item := range clean {
					memberEntry := entry
					memberEntry.Member = item
					memberEntry.Value = item
					meta.SetEntry(name, memberEntry)
				}
			}
		}
		return nil
	}

	if container, ok := node.(*ContainerNode); ok {
		if value, holds := p.presenceValue(container, tokens); holds {
			setLeafMeta(value)
			return nil
		}
		child := tree.GetContainer(name)
		if child == nil {
			child = NewTree()
			tree.SetContainer(name, child)
		}
		childMeta := meta.GetOrCreateContainer(name)
		return p.walkAndSetWithMeta(child, childMeta, container, entry, tokens, lineNum)
	}

	if list, ok := node.(*ListNode); ok {
		if len(tokens) == 0 {
			if p.replaceMembersLine {
				return lineErrorf(lineNum, "replace-members requires a leaf-list below %s", name)
			}
			return nil // structural-only: list node declared, no entries
		}
		// The record line of a repeat files the entry under its storage key.
		if handled, err := p.listKeyRecord(tree, list, name, tokens, lineNum); handled {
			return err
		}
		if err := p.lineKeyRefusal(tree, lineNum, list, name, tokens); err != nil {
			return err
		}
		addr, err := parseListAddressForTree(tree, name, list, tokens)
		if err != nil {
			return p.addressLineRefusal(lineNum, tokens, err)
		}
		if p.replaceMembersLine {
			if len(tokens) == addr.Tokens {
				return lineErrorf(lineNum, "replace-members requires a leaf-list below the %s entry", name)
			}
		}
		// The creator judges the first key value as typed, `default` and
		// `x#3` included.
		treeEntry, err := p.lineEntry(tree, list, tokens, addr)
		if err != nil {
			return p.keyLineRefusal(lineNum, name, tokens, err)
		}
		if len(tokens) == addr.Tokens {
			// Address only: create the entry (incomplete config tolerance).
			return nil
		}
		listMeta := meta.GetOrCreateContainer(name)
		entryMeta := listMeta.GetOrCreateListEntry(addr.Key)
		return p.walkAndSetWithMeta(treeEntry, entryMeta, list, entry, tokens[addr.Tokens:], lineNum)
	}

	if _, ok := node.(*FreeformNode); ok {
		if len(tokens) == 0 {
			return nil // structural-only: no key to set
		}
		if err := setFreeformValue(tree, name, tokens, lineNum); err != nil {
			return err
		}
		if hasMetadata && len(tokens) > 0 {
			childMeta := meta.GetOrCreateContainer(name)
			entry.Value, _ = tree.GetContainer(name).Get(tokens[0])
			childMeta.SetEntry(tokens[0], entry)
		}
		return nil
	}

	if flex, ok := node.(*FlexNode); ok {
		if len(tokens) == 0 && p.nopLine {
			if _, hasVal := tree.Get(name); !hasVal && len(tree.GetMultiValues(name)) == 0 && tree.GetContainer(name) != nil {
				return nil
			}
		}
		// If first token matches a child, recurse into container form before
		// checking flexListKeyRecord so `set flex child "!list-key"` stays a leaf value.
		if len(tokens) > 0 && flex.Get(tokens[0]) != nil {
			child := tree.GetOrCreateContainer(name)
			childMeta := meta.GetOrCreateContainer(name)
			return p.walkAndSetWithMeta(child, childMeta, flex, entry, tokens, lineNum)
		}
		// The record line of a repeat files the named entry under its storage key.
		if handled, err := p.flexListKeyRecord(tree, flex, name, tokens, lineNum); handled {
			return err
		}
		if p.nopLine && len(tokens) == 1 && tree.GetList(name)[tokens[0]] != nil {
			return nil
		}
		// A named block entry, as walkAndSet reads it (setFlexValue).
		if isFlexListEntry(flex, tokens) {
			key := tokens[0]
			entryMeta := meta.GetOrCreateContainer(name).GetOrCreateListEntry(key)
			return p.walkAndSetWithMeta(ensureFlexListEntry(tree, name, key), entryMeta, flex, entry, tokens[1:], lineNum)
		}
		if p.replaceMembersLine {
			return lineErrorf(lineNum, "replace-members requires a leaf-list below %s", name)
		}
		value := configTrue
		if len(tokens) > 0 {
			value = textbuf.Join(tokens, " ")
		}
		if hasMetadata {
			entry.Value = value
			meta.SetEntry(name, entry)
		}
		// Different owners assign this whole leaf; they are not simultaneous
		// occurrences. Keep the last assignment in the tree and every owner's
		// value in metadata, as scalar leaves do.
		meta.mu.RLock()
		contested := len(meta.entries[name]) > 1
		meta.mu.RUnlock()
		if contested {
			tree.ReplaceFlexValue(name, value)
			return nil
		}
		if len(tokens) == 0 {
			tree.Set(name, value)
			return nil
		}
		appendSetFlexValue(tree, name, value)
		return nil
	}

	if il, ok := node.(*InlineListNode); ok {
		if len(tokens) == 0 {
			if p.replaceMembersLine {
				return lineErrorf(lineNum, "replace-members requires a leaf-list below %s", name)
			}
			return nil // structural-only: inline-list declared, no entries
		}
		// The record line of a repeat files the entry under its storage key.
		if handled, err := p.inlineListKeyRecord(tree, il, name, tokens, lineNum); handled {
			return err
		}
		if len(tokens) == 1 {
			if p.replaceMembersLine {
				return lineErrorf(lineNum, "replace-members requires a leaf-list below the %s entry", name)
			}
			// Key-only: create empty inline-list entry (incomplete config tolerance).
			key := tokens[0]
			entries := tree.GetList(name)
			if entries == nil || entries[key] == nil {
				if err := p.validateInlineListKey(tree, lineNum, il, name, key, tokens); err != nil {
					return err
				}
				tree.AddListEntry(name, key, NewTree())
			}
			return nil
		}
		key := tokens[0]
		entries := tree.GetList(name)
		var treeEntry *Tree
		if entries != nil {
			treeEntry = entries[key]
		}
		if treeEntry == nil {
			if err := p.validateInlineListKey(tree, lineNum, il, name, key, tokens); err != nil {
				return err
			}
			treeEntry = NewTree()
			tree.AddListEntry(name, key, treeEntry)
		}
		listMeta := meta.GetOrCreateContainer(name)
		entryMeta := listMeta.GetOrCreateListEntry(key)
		return p.walkAndSetWithMeta(treeEntry, entryMeta, il, entry, tokens[1:], lineNum)
	}

	return lineErrorf(lineNum, "unknown node type %T for %s", node, name)
}

// recordDeleteMeta walks the meta tree along the same path as a delete command
// and records metadata at the leaf. Called after parseDelete has already applied
// the deletion to the tree.
//
// It refuses a ^previous field in the $9$ form that does not decode, and a
// list address the codec refuses.
func (p *SetParser) recordDeleteMeta(tree *Tree, meta *MetaTree, entry MetaEntry, tokens []string) error {
	hasMetadata := entry.User != "" || !entry.Time.IsZero() || entry.Source != ""
	if !hasMetadata || len(tokens) == 0 {
		return nil
	}
	return p.walkAndRecordDeleteMeta(tree, meta, p.schema.root, entry, tokens)
}

// walkAndRecordDeleteMeta navigates the meta tree in parallel with the schema
// to find the correct position for recording delete metadata. A field the
// schema does not hold records nothing, because parseDelete refused it; a
// list address the codec refuses is an error.
//
//nolint:cyclop // exhaustive node type dispatch mirrors walkAndSetWithMeta
func (p *SetParser) walkAndRecordDeleteMeta(tree *Tree, meta *MetaTree, parent Node, entry MetaEntry, tokens []string) error {
	if len(tokens) == 0 {
		return nil
	}

	name := tokens[0]
	tokens = tokens[1:]

	node := resolveSchemaNode(p.schema, parent, name)
	// refuse-by-default: guards parseDelete -- it refused an unknown field before this walk
	if node == nil {
		return nil
	}

	// Leaf-list member delete: record which member the delete targets, so a
	// replay removes that member and never the whole leaf.
	if isMemberLeafList(node) && len(tokens) == 1 {
		entry.Member = NormalizeLeafListMember(node, tokens[0])
		meta.SetEntry(name, entry)
		return nil
	}

	// Leaf-like types: record metadata at this position. The ^previous key
	// of a ze:sensitive leaf is written in the $9$ form (encodeSecretMeta),
	// and the editor compares it with the committed key.
	if _, freeform := node.(*FreeformNode); freeform {
		if len(tokens) == 1 {
			meta.GetOrCreateContainer(name).SetEntry(tokens[0], entry)
		}
		return nil
	}
	if isLeafLike(node) {
		leaf, _ := node.(*LeafNode) // A leaf-like node that is no LeafNode holds no secret.
		previous, _, err := DecodeSecretText(name, leaf, entry.Previous)
		if err != nil {
			return fmt.Errorf("previous value: %w", err)
		}
		entry.Previous = previous
		meta.SetEntry(name, entry)
		return nil
	}

	// Container: navigate into child.
	if container, ok := node.(*ContainerNode); ok {
		if len(tokens) == 0 {
			return nil // Container-level delete, no leaf metadata to record.
		}
		var childTree *Tree
		if tree != nil {
			childTree = tree.GetContainer(name)
		}
		childMeta := meta.GetOrCreateContainer(name)
		return p.walkAndRecordDeleteMeta(childTree, childMeta, container, entry, tokens)
	}

	// List: navigate to specific entry.
	if list, ok := node.(*ListNode); ok {
		if len(tokens) == 0 {
			return nil // List-level delete, no leaf metadata.
		}
		// parseDelete stops at a container the tree does not hold, before
		// it reaches this address, so the walk is the first to parse it: an
		// address the codec refuses would drop the session's delete record.
		addr, err := parseListAddressForTree(tree, name, list, tokens)
		if err != nil {
			if p.deletedRepeatKey != "" {
				if raw, rawErr := parseListAddress(name, list, tokens, false); rawErr == nil && raw.Key == p.deletedRepeatKey && len(tokens) == raw.Tokens {
					return nil
				}
			}
			return fmt.Errorf("delete metadata for %s: %w", name, err)
		}
		if len(tokens) == addr.Tokens {
			return nil // Entry-level delete, no leaf metadata.
		}
		var entryTree *Tree
		if tree != nil {
			entryTree = tree.GetList(name)[addr.Key]
		}
		listMeta := meta.GetOrCreateContainer(name)
		entryMeta := listMeta.GetOrCreateListEntry(addr.Key)
		return p.walkAndRecordDeleteMeta(entryTree, entryMeta, list, entry, tokens[addr.Tokens:])
	}

	// Flex: navigate into child.
	if flex, ok := node.(*FlexNode); ok {
		if len(tokens) == 0 {
			return nil
		}
		var childTree *Tree
		if tree != nil {
			childTree = tree.GetContainer(name)
		}
		childMeta := meta.GetOrCreateContainer(name)
		return p.walkAndRecordDeleteMeta(childTree, childMeta, flex, entry, tokens)
	}

	// InlineList: navigate to specific entry.
	if il, ok := node.(*InlineListNode); ok {
		if len(tokens) < 2 {
			return nil
		}
		key := tokens[0]
		tokens = tokens[1:]
		var entryTree *Tree
		if tree != nil {
			entryTree = tree.GetList(name)[key]
		}
		listMeta := meta.GetOrCreateContainer(name)
		entryMeta := listMeta.GetOrCreateListEntry(key)
		return p.walkAndRecordDeleteMeta(entryTree, entryMeta, il, entry, tokens)
	}
	return nil
}
