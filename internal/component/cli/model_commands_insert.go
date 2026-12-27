// Design: docs/architecture/config/yang-config-design.md -- config tree mutation commands
// Overview: model_commands_edit.go -- cmdInsert picks the leaf-list form or the list entry form
// Detail: model_commands_insert_path.go -- the refusals that name a wrong or missing word
// Related: editor_commands.go -- Editor.InsertListEntry
// Related: fix_frame.go -- FrameFix, the one framer of editor fix lines

package cli

import (
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/suggest"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// insertEitherSide holds the place of a position the line does not state.
const insertEitherSide = "<before|after>"

// insertWord is one word of a proposed insert line. A holder is correction
// syntax the operator replaces (`<name>`), never a key.
type insertWord struct {
	text   string
	holder bool
}

// insertEntryPlace is the list an `insert` of a list entry acts on: the target
// the codec's walk read, and the tree that holds the list (nil when no such
// path is configured).
type insertEntryPlace struct {
	target config.ListEntryTarget
	holder *config.Tree
}

// cmdInsertEntry runs `insert <list path> <entry> before|after <reference>`,
// which moves an existing list entry beside another entry of its list. target
// is the entry the walk of fullPath read, and it reports where the address
// ends: the position stands there and the reference address follows it. Reading
// the position there, never by searching for it, keeps a key spelled `before`
// exact, as listEntryMove keeps one spelled `to`.
//
// Every refusal comes before anything changes, and its fix is the line to type.
func (m *Model) cmdInsertEntry(args, fullPath []string, target config.ListEntryTarget) (commandResult, error) {
	if target.Keyless != "" {
		return commandResult{}, m.keylessInsertRefusal(fullPath, target)
	}
	place := m.insertPlace(target)
	moved := target.Address.Key
	movedWords := fullPath[len(target.ParentPath)+1 : target.End]
	movedName := place.name(movedWords)
	movedFix := place.fixAddress(moved, movedWords, "")
	rest := fullPath[target.End:]

	if len(rest) == 0 {
		beside := place.otherEntry(movedFix, false)
		if len(args) == 0 {
			// The position in the tree names the entry, and nothing was typed.
			beside = place.addressForm("")
		}
		return commandResult{}, opererr.New(
			"insert does not say where "+movedName+" goes.",
			"An entry of "+target.ListName+" is placed before or after another entry of the same list.",
			m.insertEntryFix(place, movedFix, config.InsertBefore, beside))
	}
	position, reference := rest[0], rest[1:]
	switch position {
	case config.InsertBefore, config.InsertAfter:
	case config.InsertFirst, config.InsertLast:
		// D-8: only a leaf-list member takes first and last. The fix names the
		// entry that holds the place asked for.
		side, last := config.InsertBefore, position == config.InsertLast
		if last {
			side = config.InsertAfter
		}
		return commandResult{}, opererr.New(
			position+" does not place an entry of "+target.ListName+".",
			"A list entry is placed before or after another entry of the same list; first and last place a leaf-list member.",
			m.insertEntryFix(place, movedFix, side, place.otherEntry(movedFix, last)))
	default:
		return commandResult{}, m.insertPositionRefusal(fullPath, place, movedFix)
	}

	if len(reference) == 0 {
		return commandResult{}, opererr.New(
			"insert does not name the entry "+movedName+" goes "+position+".",
			place.addressRule(),
			m.insertEntryFix(place, movedFix, position, place.otherEntry(movedFix, false)))
	}
	ref, err := config.ParseListAddress(target.ListName, target.Node, reference)
	if err != nil {
		return commandResult{}, m.insertAddressRefusal(err, args, target.End+1-len(m.contextPath), func() string {
			return m.insertEntryFix(place, movedFix, position, place.addressForm(reference[0]))
		}, place)
	}
	refWords := reference[:ref.Tokens]
	if extra := reference[ref.Tokens:]; len(extra) > 0 {
		return commandResult{}, opererr.New(
			quotedWord(extra[0])+" follows the address of "+place.name(refWords)+" and is no part of it.",
			place.addressRule(),
			m.insertEntryFix(place, place.fixAddress(moved, movedWords, ref.Key), position, place.fixAddress(ref.Key, refWords, moved)))
	}

	if !place.holds(moved) {
		return commandResult{}, opererr.New(
			movedName+" is not in the configuration.",
			"insert moves an entry the configuration holds. "+place.addressRule(),
			m.insertEntryFix(place, place.fixAddress(moved, movedWords, ref.Key), position, place.fixAddress(ref.Key, refWords, moved)))
	}
	if !place.holds(ref.Key) {
		return commandResult{}, opererr.New(
			place.name(refWords)+" is not in the configuration.",
			"insert places an entry beside one the configuration holds. "+place.addressRule(),
			m.insertEntryFix(place, place.fixAddress(moved, movedWords, ref.Key), position, place.fixAddress(ref.Key, refWords, moved)))
	}
	if moved == ref.Key {
		return commandResult{}, opererr.New(
			"insert names "+movedName+" twice.",
			"An entry is placed beside another entry of its list, never beside itself.",
			m.insertEntryFix(place, movedFix, position, place.otherEntry(movedFix, false)))
	}

	if err := m.editor.InsertListEntry(target.ParentPath, target.ListName, moved, position, ref.Key); err != nil {
		return commandResult{}, err
	}
	m.refreshActiveBackends()
	m.searchCache = "" // tree changed, invalidate cached set-view

	var tb textbuf.Buffer
	tb.Str("Moved ").Str(target.ListName).Byte(' ').Join(config.ListKeyTokens(target.Node, moved), " ").
		Byte(' ').Str(position).Byte(' ').Join(config.ListKeyTokens(target.Node, ref.Key), " ")
	m.editor.appendConflictStatus(&tb)
	return commandResult{
		statusMessage: tb.String(),
		refreshConfig: true,
		revalidate:    true,
	}, nil
}

// insertPositionRefusal answers a line whose word behind an entry is neither a
// child of the entry nor a position. That word can be a misspelled child, so
// the fix moves the entry in front of it only when the word is close to a
// position, or another entry of the same list follows it. Every other fix
// corrects the word, or holds a placeholder.
func (m *Model) insertPositionRefusal(fullPath []string, place insertEntryPlace, movedFix []insertWord) error {
	target := place.target
	movedWords, rest := fullPath[len(target.ParentPath)+1:target.End], fullPath[target.End:]
	movedName := place.name(movedWords)
	if refusal := m.insertResolvedRefusal(fullPath, target.End); refusal != nil {
		return refusal
	}

	if ref, held := place.held(rest); held && ref.Tokens == len(rest) && ref.Key != target.Address.Key {
		refFix := place.address(ref.Key)
		if isInsertSide(movedWords[0]) && !place.holds(target.Address.Key) {
			return opererr.New(
				"insert does not name the entry of "+target.ListName+" that goes "+movedWords[0]+" "+place.name(rest)+".",
				place.addressRule(),
				m.insertEntryFix(place, place.addressForm(""), movedWords[0], refFix))
		}
		return opererr.New(
			"insert does not say whether "+movedName+" goes before or after "+place.name(rest)+".",
			"An entry of "+target.ListName+" is placed before or after another entry of the same list.",
			m.insertEntryFix(place, movedFix, insertEitherSide, refFix))
	}

	word, reference := rest[0], rest[1:]
	side := suggest.Correction(word, []string{config.InsertBefore, config.InsertAfter, config.InsertFirst, config.InsertLast})
	ref, held := place.held(reference)
	if side == "" && (!held || ref.Tokens < len(reference)) {
		return m.insertUnknownWordRefusal(fullPath, target.End, m.insertLastWordFix(place, movedFix, rest))
	}
	last := side == config.InsertLast
	refFix := place.otherEntry(movedFix, last)
	if !last && side != config.InsertFirst && len(reference) > 0 {
		refFix = place.referenceFix(reference, movedFix)
	}
	switch side {
	case config.InsertLast:
		side = config.InsertAfter
	case config.InsertAfter:
	default:
		side = config.InsertBefore
	}
	return opererr.New(
		quotedWord(word)+" stands where before or after belongs, behind "+movedName+".",
		place.addressRule(),
		m.insertEntryFix(place, movedFix, side, refFix))
}

// insertLastWordFix is the move form of the entry of place when the unknown
// word is all that stands behind it, and empty when more words follow.
func (m *Model) insertLastWordFix(place insertEntryPlace, movedFix []insertWord, rest []string) string {
	if len(rest) > 1 {
		return ""
	}
	return m.insertEntryFix(place, movedFix, config.InsertBefore, place.addressForm(""))
}

// insertPlace answers the place target names in the configuration.
func (m *Model) insertPlace(target config.ListEntryTarget) insertEntryPlace {
	place := insertEntryPlace{target: target, holder: m.editor.tree}
	if len(target.ParentPath) > 0 {
		place.holder = m.editor.WalkPath(target.ParentPath)
	}
	return place
}

// insertWalkRefusal answers an entry address the walk refused: a key value its
// leaf does not take, or a key leaf named twice. The list is the one the
// longest readable part of the line ends in, because an address is refused only
// after its first word was read.
func (m *Model) insertWalkRefusal(err error, args, fullPath []string) error {
	place := insertEntryPlace{}
	for end := len(fullPath) - 1; end > 0; end-- {
		target, ok, walkErr := config.WalkListEntryPath(m.editor.schema, fullPath[:end])
		if walkErr != nil {
			continue
		}
		if ok {
			place.target = target
			break
		}
	}
	if place.target.Node == nil {
		return err
	}
	place = m.insertPlace(place.target)
	first := len(place.target.ParentPath) + 1
	return m.insertAddressRefusal(err, args, first-len(m.contextPath), func() string {
		return m.insertEntryFix(place, place.addressForm(fullPath[first]), config.InsertBefore, place.addressForm(""))
	}, place)
}

// insertAddressRefusal answers err, the refusal of the address that starts at
// args[start]. A value its key leaf refuses is answered with the line as typed
// and that word corrected; any other refusal names the whole address, with the
// line form answers as its fix.
func (m *Model) insertAddressRefusal(err error, args []string, start int, form func() string, place insertEntryPlace) error {
	refusal, isValue := valueRefusal(err)
	if !isValue {
		return opererr.New("insert failed: "+err.Error()+".", place.addressRule(), form())
	}
	// The refusal's path ends at the key leaf, and the refused word follows it.
	// The path starts at the list, or at the root when the walk wrote it.
	segments := refusal.Segments()
	depth := len(segments)
	if parent := place.target.ParentPath; len(parent) > 0 && len(segments) > len(parent) && slices.Equal(segments[:len(parent)], parent) {
		depth -= len(parent)
	}
	return FramedWordRefusal(err, cmdInsert, m.contextPath, args, start+depth-1, m.operatorPosition())
}

// keylessInsertRefusal refuses an entry of a keyless list, or under one, naming
// both lists: neither entry has an address the operator can type.
func (m *Model) keylessInsertRefusal(fullPath []string, target config.ListEntryTarget) error {
	// The list name is the last such word up to the target's list: an earlier
	// one can be a key spelled like it.
	index := len(target.ParentPath)
	for index > 0 && fullPath[index] != target.Keyless {
		index--
	}
	path := fullPath[:index+1]
	reason := target.Keyless + " has no key"
	if target.ListName == target.Keyless {
		// The word read as an address can be a child of the list, misspelled. A
		// keyed list there is no correction: its entries cannot move either.
		at := len(target.ParentPath) + 1
		if name := suggest.Correction(fullPath[at], insertTargets(target.Node)); name != "" {
			if _, isList := target.Node.Get(name).(*config.ListNode); !isList {
				return m.insertUnknownWordRefusal(fullPath, at, "")
			}
		}
		return m.unaddressedListRefusal(path, reason)
	}
	return m.unaddressedRefusal(target.ListName, path, reason)
}

// unaddressedListRefusal refuses a move in the list at path itself.
func (m *Model) unaddressedListRefusal(path []string, reason string) error {
	return m.unaddressedRefusal(path[len(path)-1], path, reason)
}

// unaddressedRefusal refuses a move in list name because of the list at path,
// for reason. The fix is the only way such entries change place: they are
// deleted and entered again.
func (m *Model) unaddressedRefusal(name string, path []string, reason string) error {
	return opererr.New(
		"insert refused: the entries of "+name+" cannot be moved.",
		reason+", so no command can name one of its entries, or what stands under one. "+
			"To change the order, delete them with the line below, then enter them again in the order you want.",
		FrameFix(m.commandAt(cmdDelete, path), m.operatorPosition()))
}

// commandAt answers verb on path, a path from the root: relative to the context
// when path goes on from it, from the root otherwise.
func (m *Model) commandAt(verb string, path []string) FixCommand {
	if len(path) <= len(m.contextPath) {
		return FixCommand{Verb: verb, Args: path}
	}
	return FixCommand{Verb: verb, At: m.contextPath, Args: path[len(m.contextPath):]}
}

// insertEntryFix writes the insert line that moves entry to position beside
// ref in the list of place, framed for the operator's position.
func (m *Model) insertEntryFix(place insertEntryPlace, entry []insertWord, position string, ref []insertWord) string {
	words := slices.Concat(place.target.ParentPath, []string{place.target.ListName})
	// The line goes on from the context only when the context stops at the list
	// or above it: inside an entry, the entry word itself may be the wrong one.
	var fix FixCommand
	if len(m.contextPath) <= len(words) {
		fix = FixCommand{Verb: cmdInsert, At: m.contextPath, Args: words[len(m.contextPath):]}
	} else {
		fix = FixCommand{Verb: cmdInsert, Args: words}
	}
	side := insertWord{text: position, holder: position == insertEitherSide}
	return FrameFix(fix.withInsertWords(slices.Concat(entry, []insertWord{side}, ref)), m.operatorPosition())
}

// withInsertWords answers fix with words behind its arguments.
func (fix FixCommand) withInsertWords(words []insertWord) FixCommand {
	fix.Args = slices.Clone(fix.Args)
	for _, word := range words {
		if word.holder {
			fix = fix.withPlaceholders(len(fix.Args))
		}
		fix.Args = append(fix.Args, word.text)
	}
	return fix
}

// name is the entry as a message names it: the list, then the address typed.
func (p insertEntryPlace) name(words []string) string {
	var tb textbuf.Buffer
	return tb.Str(p.target.ListName).Byte(' ').Join(words, " ").String()
}

// holds reports whether the list holds an entry under the storage key key.
func (p insertEntryPlace) holds(key string) bool {
	if p.holder == nil {
		return false
	}
	_, found := p.holder.GetList(p.target.ListName)[key]
	return found
}

// held reads the entry address words start with, and reports whether the list
// holds that entry.
func (p insertEntryPlace) held(words []string) (config.ListAddress, bool) {
	if len(words) == 0 {
		return config.ListAddress{}, false
	}
	address, err := config.ParseListAddress(p.target.ListName, p.target.Node, words)
	if err != nil {
		return config.ListAddress{}, false
	}
	return address, p.holds(address.Key)
}

// addressRule says how an entry of the list is named.
func (p insertEntryPlace) addressRule() string {
	var tb textbuf.Buffer
	tb.Str("An entry of ").Str(p.target.ListName).Str(" is named by its key,")
	for _, word := range p.addressForm("") {
		tb.Byte(' ').Str(word.text)
	}
	return tb.Byte('.').String()
}

// addressForm is the whole address of an entry with a placeholder for each
// value the operator gives; first, when it is not empty, is the first key value
// as it is. The key leaves behind the first are optional and named.
func (p insertEntryPlace) addressForm(first string) []insertWord {
	names := p.target.Node.KeyLeafNames()
	form := make([]insertWord, 0, len(names))
	for i, name := range names {
		if i > 0 {
			form = append(form, insertWord{text: "[" + name + " <" + name + ">]", holder: true})
			continue
		}
		if first != "" {
			form = append(form, insertWord{text: first})
			continue
		}
		form = append(form, insertWord{text: "<" + name + ">", holder: true})
	}
	return form
}

// address is the address that reaches the entry stored under key.
func (p insertEntryPlace) address(key string) []insertWord {
	tokens := config.ListKeyTokens(p.target.Node, key)
	words := make([]insertWord, 0, len(tokens))
	for _, token := range tokens {
		words = append(words, insertWord{text: token})
	}
	return words
}

// fixAddress is the address a fix writes for the words typed for key: the
// entry itself when the list holds it, the one key close to the word typed, or
// the form of an address. In a list with several key leaves the first value
// stays when an entry has it, and the form asks for the rest. other is the
// storage key at the other end of the move, empty when it is not read yet: it
// is never proposed, because an entry cannot stand beside itself.
func (p insertEntryPlace) fixAddress(key string, typed []string, other string) []insertWord {
	if p.holds(key) {
		return p.address(key)
	}
	if p.holder == nil {
		return p.addressForm("")
	}
	leaves := p.target.Node.KeyLeafNames()
	var firsts []string
	for _, entry := range p.holder.GetListOrdered(p.target.ListName) {
		if entry.Key != other {
			firsts = append(firsts, config.ListKeyFirstValue(leaves, entry.Key))
		}
	}
	if slices.Contains(firsts, typed[0]) {
		return p.addressForm(typed[0])
	}
	return p.addressForm(suggest.Correction(typed[0], firsts))
}

// referenceFix is the address a fix writes for the words typed as the
// reference: never the entry moved itself, which movedFix names.
func (p insertEntryPlace) referenceFix(words []string, movedFix []insertWord) []insertWord {
	ref, err := config.ParseListAddress(p.target.ListName, p.target.Node, words)
	if err != nil {
		return p.addressForm("")
	}
	if ref.Key == p.target.Address.Key {
		return p.otherEntry(movedFix, false)
	}
	return p.fixAddress(ref.Key, words[:ref.Tokens], p.target.Address.Key)
}

// otherEntry is the address of the first entry of the list that moved does not
// name, or of the last one. It is the form of an address when there is none, or
// when that entry has an address the list refuses: a repeat gets a generated
// one, which a restricted key leaf does not take.
func (p insertEntryPlace) otherEntry(moved []insertWord, last bool) []insertWord {
	if p.holder == nil {
		return p.addressForm("")
	}
	entries := p.holder.GetListOrdered(p.target.ListName)
	if last {
		slices.Reverse(entries)
	}
	for _, entry := range entries {
		address := p.address(entry.Key)
		if slices.Equal(address, moved) {
			continue
		}
		if _, err := config.ParseListAddress(p.target.ListName, p.target.Node, config.ListKeyTokens(p.target.Node, entry.Key)); err != nil {
			break
		}
		return address
	}
	return p.addressForm("")
}

// quotedWord writes a word the operator typed so a message shows its bounds.
func quotedWord(word string) string {
	return "\"" + strings.ReplaceAll(word, "\"", "\\\"") + "\""
}
