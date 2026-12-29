// Design: docs/architecture/config/change-file-structural-ops.md -- what a pending line was typed against
// Related: change_file.go -- the operation lines that carry a base
// Related: setparser_meta.go -- reads the ^ field of a line
// Related: serialize_set.go -- writes the ^ field of a line
// Related: draft_record.go -- the draft's publishing note names two texts by digest

package config

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// textDigestPrefix opens a digest wherever one is written.
	textDigestPrefix = "sha256:"
	// changeBasePendingPrefix opens the base of a line typed in an entry that
	// only another session's pending change made.
	changeBasePendingPrefix = "pending:"
)

// The refusals repeat nothing of the line they are about: it can hold a secret.
var (
	errTextDigest  = errors.New("a digest is not sha256: and 64 lowercase hex characters")
	errBaseList    = errors.New("^pending: names no list entered by the path of the line")
	errBaseTwice   = errors.New("the ^ field is written twice, and one of them is a digest or a ^pending: list")
	errBaseSession = errors.New("a digest or ^pending: requires #user and @source metadata")
	errBasePlace   = errors.New("this kind of line does not take that digest or ^pending: list")
)

// TextDigest names a whole configuration text by the SHA-256 of its bytes, as
// the version history does. The zero value names no text: DigestText and the
// reader of a stored line make every other one.
type TextDigest struct {
	hexSum string
}

// DigestText answers the digest of text. No bytes are a text too, and have one.
func DigestText(text []byte) TextDigest {
	sum := sha256.Sum256(text)
	return TextDigest{hexSum: hex.EncodeToString(sum[:])}
}

// IsZero reports whether d names no text.
func (d TextDigest) IsZero() bool { return d.hexSum == "" }

// String answers the stored form, `sha256:` and 64 lowercase hex characters,
// and an empty string for the zero value.
func (d TextDigest) String() string {
	if d.IsZero() {
		return ""
	}
	return textDigestPrefix + d.hexSum
}

// parseTextDigest is the inverse of TextDigest.String.
func parseTextDigest(text string) (TextDigest, error) {
	hexSum, found := strings.CutPrefix(text, textDigestPrefix)
	if !found {
		return TextDigest{}, errTextDigest
	}
	if len(hexSum) != hex.EncodedLen(sha256.Size) {
		return TextDigest{}, errTextDigest
	}
	if strings.Trim(hexSum, "0123456789abcdef") != "" {
		return TextDigest{}, errTextDigest
	}
	return TextDigest{hexSum: hexSum}, nil
}

// ChangeBase says what a pending line was typed against, where the line has no
// previous value to say it. It is one of three things:
//
//   - the zero value: nothing is recorded. The line belongs to an entry that
//     its own session made, or an earlier build wrote it.
//   - a digest (BaseOnText): the committed text the screen was built from.
//   - a list (BaseOnPending): the innermost entry around the line was only
//     another session's pending change, and this is the list it belongs to.
//
// It stands in the ^ field of the line, where other lines hold the previous
// value. One line never holds both.
type ChangeBase struct {
	// stored is the field as it stands after the ^, prefix included.
	stored string
}

// BaseOnText answers the base of a line typed against the committed text that
// digest names. The zero digest answers the zero base.
func BaseOnText(digest TextDigest) ChangeBase {
	return ChangeBase{stored: digest.String()}
}

// BaseOnPending answers the base of a line typed inside entry, a pending entry
// of another session. entry is its token path. Only the name of the list and
// the names around it are kept, joined by a slash, so the base stays right when
// a key changes. A path that enters no list entry is an error.
func BaseOnPending(schema *Schema, entry []string) (ChangeBase, error) {
	lists := entryLists(schema, entry)
	if len(lists) == 0 {
		return ChangeBase{}, errBaseList
	}
	return ChangeBase{stored: changeBasePendingPrefix + lists[len(lists)-1]}, nil
}

// IsZero reports whether nothing is recorded.
func (b ChangeBase) IsZero() bool { return b.stored == "" }

// Text answers the digest of the committed text, and false for the two other
// kinds of base.
func (b ChangeBase) Text() (TextDigest, bool) {
	hexSum, onText := strings.CutPrefix(b.stored, textDigestPrefix)
	if !onText {
		return TextDigest{}, false
	}
	return TextDigest{hexSum: hexSum}, true
}

// PendingList answers the list of the pending entry, as `interface/dummy`, and
// false for the two other kinds of base.
func (b ChangeBase) PendingList() (string, bool) {
	list, pending := strings.CutPrefix(b.stored, changeBasePendingPrefix)
	if !pending {
		return "", false
	}
	return list, true
}

// write writes the base as it stands after the ^.
func (b ChangeBase) write(out *textbuf.Buffer) {
	out.Str(b.stored)
}

// looksLikeChangeBase reports whether an unquoted ^ field that holds text is
// read as a base. The writer quotes a previous value for which it is true, so
// the two are never confused. The prefix alone decides, so a damaged base is
// refused and never becomes a previous value.
func looksLikeChangeBase(text string) bool {
	return strings.HasPrefix(text, textDigestPrefix) || strings.HasPrefix(text, changeBasePendingPrefix)
}

// parseChangeBase reads an unquoted ^ field for which looksLikeChangeBase is
// true. Whether a list lies on the path of the line is for refuseMisplacedBase.
func parseChangeBase(text string) (ChangeBase, error) {
	if list, found := strings.CutPrefix(text, changeBasePendingPrefix); found {
		if list == "" {
			return ChangeBase{}, errBaseList
		}
		return ChangeBase{stored: text}, nil
	}
	if _, err := parseTextDigest(text); err != nil {
		return ChangeBase{}, err
	}
	return ChangeBase{stored: text}, nil
}

// refuseMisplacedBase refuses a base on a line that names no session, and a
// pending list that path, the token path of the line, enters no entry of.
func refuseMisplacedBase(schema *Schema, entry MetaEntry, path []string) error {
	if entry.Base.IsZero() {
		return nil
	}
	if entry.User == "" {
		return errBaseSession
	}
	if entry.Source == "" {
		return errBaseSession
	}
	if list, pending := entry.Base.PendingList(); pending && !slices.Contains(entryLists(schema, path), list) {
		return errBaseList
	}
	return nil
}

// refuseSettingBase judges the base of a set-format line: its verb and the
// tokens after it. Only a line that sets or deletes a value takes one.
func refuseSettingBase(schema *Schema, entry MetaEntry, verb string, tokens []string) error {
	if entry.Base.IsZero() {
		return nil
	}
	if !isSettingVerb(verb) {
		return errBasePlace
	}
	return refuseMisplacedBase(schema, entry, tokens)
}

// isSettingVerb reports whether verb opens a line that sets or deletes a value.
func isSettingVerb(verb string) bool {
	switch verb {
	case cmdSet, cmdNop, cmdDelete, cmdReplaceMembers:
		return true
	}
	return false
}

// takesBase reports whether a line of the op can hold base: a deletion takes a
// digest, a creation, an inserted member and a moved entry take either form, and
// every other operation takes none. The reader and the writer both ask it.
func (op StructuralOp) takesBase(base ChangeBase) bool {
	switch op.Type {
	case StructuralOpDeleteEntry, StructuralOpDeleteContainer, StructuralOpDeleteList:
		_, onText := base.Text()
		return onText
	case StructuralOpCreateEntry, StructuralOpInsertMember, StructuralOpInsertEntry:
		return !base.IsZero()
	case "", StructuralOpRename, StructuralOpCopyEntry,
		StructuralOpDeactivateMember, StructuralOpActivateMember,
		StructuralOpDeactivateLeaf, StructuralOpActivateLeaf,
		StructuralOpDeactivatePath, StructuralOpActivatePath:
		return false
	}
	return false
}

// refuseOperationBase judges the base of an operation line. A move is about an
// entry that was there when it was typed, so its path enters that entry too.
func refuseOperationBase(schema *Schema, entry MetaEntry, op StructuralOp) error {
	if entry.Base.IsZero() {
		return nil
	}
	if !op.takesBase(entry.Base) {
		return errBasePlace
	}
	if op.Type == StructuralOpInsertEntry {
		path, err := ParseEditPath(op.SourcePath(schema))
		if err != nil {
			return err
		}
		return refuseMisplacedBase(schema, entry, path)
	}
	return refuseMisplacedBase(schema, entry, append(slices.Clone(op.ParentPath), op.ListName))
}

// writeOperationPrefix writes the owner of op, and its base when a line of that
// kind takes one.
func writeOperationPrefix(b *textbuf.Buffer, op StructuralOp) {
	owner := MetaEntry{User: op.User, Source: op.Source, Time: op.Time}
	if op.takesBase(op.Base) {
		owner.Base = op.Base
	}
	writeMetaPrefix(b, owner)
}

// entryLists answers the list of every entry that path enters, outermost
// first: the names from the root to the list, without a key, joined by a slash.
// A list that path names without entering an entry is not among them. The walk
// ends at the first element the schema does not know, and the callers refuse a
// list that is missing from the answer.
func entryLists(schema *Schema, path []string) []string {
	if schema == nil {
		return nil
	}
	var (
		current ChildProvider = schema
		names   []string
		lists   []string
	)
	for i := 0; i < len(path); {
		node := current.Get(path[i])
		if node == nil {
			return lists
		}
		names = append(names, path[i])
		i++
		keys := 0 // The tokens of path that name the entry, 0 outside a list.
		switch n := node.(type) {
		case *ContainerNode:
			current = n
		case *ListNode:
			keys = ListAddressLen(n, path[i:])
			current = n
		case *FlexNode:
			if isFlexListEntry(n, path[i:]) {
				keys = 1
			}
			current = n
		case *InlineListNode:
			if i < len(path) && n.Get(path[i]) == nil {
				keys = 1
			}
			current = n
		default:
			return lists // A leaf: what follows is its value.
		}
		if keys > 0 {
			lists = append(lists, textbuf.Join(names, "/"))
			i += keys
		}
	}
	return lists
}
