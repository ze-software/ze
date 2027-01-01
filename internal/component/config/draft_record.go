// Design: docs/architecture/config/change-file-structural-ops.md -- the lines a saved draft keeps about itself
// Related: change_file.go -- the operation lines that the record copies
// Related: change_file_new_config.go -- the new-config and mixed-config lines that it copies
// Related: change_base.go -- TextDigest, by which the note names a text
// Related: setparser_meta.go -- reads the rest of the draft, and skips the record as comments

package config

import (
	"bytes"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The lines of a draft's record. Each opens with `# `, so a reader of plain
// configuration text takes it for a comment.
const (
	draftLinePrefix     = "# "
	draftHeldWord       = "ze-held"
	draftPublishingWord = "ze-publishing"
	draftOverriddenWord = "ze-overridden"
	draftJoinedWord     = "ze-joined"

	// draftHeaderLine is the first line of every draft.
	draftHeaderLine = draftLinePrefix + "ze-draft"

	// draftNoConfig stands where the publishing note names the text to replace,
	// when there was no configuration.
	draftNoConfig = "none"
	// draftNoText stands where the note names the text to publish, when it names
	// none any more.
	draftNoText = "unknown"
	// draftDone stands where an overridden change names the committing session,
	// when that commit is known to have happened.
	draftDone = "done"
)

// ErrDraftNoHeader says that a text does not open as a saved draft does. It is
// not a draft with nothing saved: that one has its header and no line below.
var ErrDraftNoHeader = errors.New("the saved draft has no header")

// The refusals repeat nothing of the line they are about: it can hold a secret.
var (
	errDraftNoRecord   = errors.New("a saved draft cannot be written without its record")
	errDraftUnknown    = errors.New("the saved draft holds a # line that Ze does not know")
	errDraftPlace      = errors.New("the saved draft holds a # line below its settings")
	errDraftHeld       = errors.New("a saved operation cannot be read")
	errDraftNote       = errors.New("the note of an unfinished commit cannot be read")
	errDraftOverridden = errors.New("the record of an overridden change cannot be read")
	errDraftJoined     = errors.New("the record of a joined setting cannot be read")
	errDraftTwice      = errors.New("the saved draft says the same thing twice")
	errDraftSession    = errors.New("a session is not written as user@source%time")
	errDraftDigest     = errors.New("the note of a commit needs the digest of a text")
)

// DraftRecord is what a saved draft says beside its settings. An empty record
// says that no operation is saved, and is written as the header alone.
type DraftRecord struct {
	// Held is each saved operation, in the order it was saved. Equal ones are
	// separate operations.
	Held []StructuralOp
	// Publishing is the note of each commit that was about to publish, at most
	// one for a session. SetNote and DropNote keep it so.
	Publishing []PublishingNote
	// Overridden is each change that a commit takes from another account.
	Overridden []OverriddenChange
	// Joined is each setting that a resume put into the session that deletes or
	// renames its entry.
	Joined []JoinedSetting

	baselines baselineList
}

// SetBaseline is MetaTree.SetBaseline for the draft's copy of the line.
func (r *DraftRecord) SetBaseline(owner MetaEntry, baseline ChangeBaseline) {
	r.baselines.set(owner, baseline)
}

// DropBaseline removes the copy of sessionID, if there is one.
func (r *DraftRecord) DropBaseline(sessionID string) { r.baselines.drop(sessionID) }

// Baseline answers what the saved changes of sessionID were made over.
func (r *DraftRecord) Baseline(sessionID string) ChangeBaseline { return r.baselines.get(sessionID) }

// BaselineSessions answers the sessions that have a copy, in the order of the
// draft.
func (r *DraftRecord) BaselineSessions() []string { return r.baselines.sessions() }

// KeepHeld drops each saved operation of sessionID that is not among pending,
// the operations the session still has, and reports whether it dropped one. Two
// operations are the same when their lines are. Equal lines are counted, so a
// session that has one left of two equal operations keeps one of them.
func (r *DraftRecord) KeepHeld(sessionID string, pending []StructuralOp) bool {
	left := make(map[string]int, len(pending))
	for i := range pending {
		left[formatStructuralLine(pending[i])]++
	}
	kept := make([]StructuralOp, 0, len(r.Held))
	for i := range r.Held {
		if r.Held[i].SessionKey() == sessionID {
			line := formatStructuralLine(r.Held[i])
			if left[line] == 0 {
				continue
			}
			left[line]--
		}
		kept = append(kept, r.Held[i])
	}
	dropped := len(kept) != len(r.Held)
	r.Held = kept
	return dropped
}

// DropHeld drops one saved operation for each of dropped, the last whose line is
// the same, and reports whether there was one.
func (r *DraftRecord) DropHeld(dropped []StructuralOp) bool {
	left := make(map[string]int, len(dropped))
	for i := range dropped {
		left[formatStructuralLine(dropped[i])]++
	}
	kept := make([]StructuralOp, 0, len(r.Held))
	for i := range slices.Backward(r.Held) {
		line := formatStructuralLine(r.Held[i])
		if left[line] != 0 {
			left[line]--
			continue
		}
		kept = append(kept, r.Held[i])
	}
	slices.Reverse(kept)
	found := len(kept) != len(r.Held)
	r.Held = kept
	return found
}

// Clone answers a copy of the record. A change to either leaves the other as it
// is.
func (r *DraftRecord) Clone() *DraftRecord {
	clone := *r
	clone.Held = slices.Clone(r.Held)
	clone.Publishing = slices.Clone(r.Publishing)
	clone.Overridden = slices.Clone(r.Overridden)
	clone.Joined = slices.Clone(r.Joined)
	clone.baselines = slices.Clone(r.baselines)
	return &clone
}

// NewOperations answers the operations of sessionID in ops that the record does
// not hold yet, in their order. Two operations are the same when their lines
// are, and equal lines are counted: of three equal ones in ops, a record that
// holds two holds the first two.
func (r *DraftRecord) NewOperations(sessionID string, ops []StructuralOp) []StructuralOp {
	held := make(map[string]int, len(r.Held))
	for i := range r.Held {
		if r.Held[i].SessionKey() == sessionID {
			held[formatStructuralLine(r.Held[i])]++
		}
	}
	var fresh []StructuralOp
	for i := range ops {
		if ops[i].SessionKey() != sessionID {
			continue
		}
		line := formatStructuralLine(ops[i])
		if held[line] != 0 {
			held[line]--
			continue
		}
		fresh = append(fresh, ops[i])
	}
	return fresh
}

// FollowOwners gives a saved operation the session that pending, the change file
// of one account, has the same line under, when the file no longer has it under
// the session the record names. A resume that stopped before its last write
// leaves the two apart, and the file is then the newer one: without this the
// operation would count as new and act a second time. The operations of an
// account that has none in pending keep their session. Equal lines are counted.
//
// A note goes with the operations of its commit. The session that has them now
// can have other changes too, so the note then names no text (WithoutPublished).
func (r *DraftRecord) FollowOwners(pending []StructuralOp) {
	held := make(map[string]int, len(r.Held))
	for i := range r.Held {
		held[formatStructuralLine(r.Held[i])]++
	}
	filed := make(map[string]int, len(pending))
	// moved holds, by the line without its start time, where the lines of
	// pending are that the record does not have.
	moved := make(map[string][]int)
	for i := range pending {
		line := formatStructuralLine(pending[i])
		filed[line]++
		if held[line] != 0 {
			held[line]--
			continue
		}
		timeless := timelessLine(&pending[i])
		moved[timeless] = append(moved[timeless], i)
	}
	if len(moved) == 0 {
		return
	}
	for i := range r.Held {
		line := formatStructuralLine(r.Held[i])
		if filed[line] != 0 {
			filed[line]--
			continue
		}
		timeless := timelessLine(&r.Held[i])
		if len(moved[timeless]) == 0 {
			continue
		}
		before := r.Held[i].SessionKey()
		r.Held[i].Time = pending[moved[timeless][0]].Time
		moved[timeless] = moved[timeless][1:]
		r.moveNote(before, r.Held[i].SessionKey())
	}
}

// moveNote gives the note of the session from, if there is one, to the
// session to.
func (r *DraftRecord) moveNote(from, to string) {
	if from == to {
		return
	}
	note, found := r.NoteOf(from)
	if !found {
		return
	}
	moved, err := note.WithoutPublished().ForSession(to)
	if err != nil {
		return // The note stays with the session it names, which still asks.
	}
	r.MoveOverridden(from, to)
	r.DropNote(from)
	r.SetNote(moved)
}

// NoteOf answers the note of a commit of sessionID, and false when there is
// none.
func (r *DraftRecord) NoteOf(sessionID string) (PublishingNote, bool) {
	at := r.noteIndex(sessionID)
	if at < 0 {
		return PublishingNote{}, false
	}
	return r.Publishing[at], true
}

// SetNote makes note the one note of its session.
func (r *DraftRecord) SetNote(note PublishingNote) {
	if at := r.noteIndex(note.session); at >= 0 {
		r.Publishing[at] = note
		return
	}
	r.Publishing = append(r.Publishing, note)
}

// DropNote removes the note of sessionID, and reports whether there was one. The
// overridden changes that name the session go with it. When the commit is known
// to have happened, the caller MUST settle them first (SettleOverridden).
func (r *DraftRecord) DropNote(sessionID string) bool {
	r.DropOverridden(func(change OverriddenChange) bool { return change.committer == sessionID })
	at := r.noteIndex(sessionID)
	if at < 0 {
		return false
	}
	r.Publishing = slices.Delete(r.Publishing, at, at+1)
	return true
}

func (r *DraftRecord) noteIndex(sessionID string) int {
	return slices.IndexFunc(r.Publishing, func(note PublishingNote) bool { return note.session == sessionID })
}

// OverriddenBy answers the changes that the commit of sessionID takes, while they
// still name it.
func (r *DraftRecord) OverriddenBy(sessionID string) []OverriddenChange {
	var taken []OverriddenChange
	for i := range r.Overridden {
		if r.Overridden[i].committer == sessionID {
			taken = append(taken, r.Overridden[i])
		}
	}
	return taken
}

// SettleOverridden records that the commit of sessionID happened, in each change
// that it takes.
func (r *DraftRecord) SettleOverridden(sessionID string) {
	for i := range r.Overridden {
		if r.Overridden[i].committer == sessionID {
			r.Overridden[i] = r.Overridden[i].Settled()
		}
	}
}

// MoveOverridden gives the changes that the commit of the session from takes to
// the session to, which resumed it.
func (r *DraftRecord) MoveOverridden(from, to string) {
	for i := range r.Overridden {
		if r.Overridden[i].committer == from {
			r.Overridden[i].committer = to
		}
	}
}

// DropOverridden removes each overridden change that drop names, and reports
// whether there was one.
func (r *DraftRecord) DropOverridden(drop func(OverriddenChange) bool) bool {
	before := len(r.Overridden)
	r.Overridden = slices.DeleteFunc(r.Overridden, drop)
	return len(r.Overridden) != before
}

// MayHoldPublishingNote reports whether the text of a saved draft can hold the
// note of a commit. It parses nothing, so it is cheap enough for every edit.
// False says that there is none, and true says that ParseDraft has to look.
func MayHoldPublishingNote(content []byte) bool {
	return bytes.Contains(content, []byte(draftLinePrefix+draftPublishingWord))
}

// MayHoldOverriddenChange is MayHoldPublishingNote for the changes that a forced
// commit takes from another account.
func MayHoldOverriddenChange(content []byte) bool {
	return bytes.Contains(content, []byte(draftLinePrefix+draftOverriddenWord))
}

// DescribeUnreadDraft answers what can still be told of content, a saved draft
// that ParseDraft refuses. users are the accounts of the sessions that a line
// names, sorted and each once. A line whose start is damaged names nobody, so
// accounts can be missing. mayHoldNote is false only when the record can be read
// and holds no note of an unfinished commit.
//
// A name is as the text has it. The caller MUST check its characters before it
// shows one.
func DescribeUnreadDraft(content []byte, schema *Schema) (users []string, mayHoldNote bool) {
	text := string(content)
	for line := range strings.SplitSeq(text, "\n") {
		for _, session := range unreadLineSessions(line) {
			if checkSessionKey(session) != nil {
				continue
			}
			user, _, _ := strings.Cut(session, "@")
			users = append(users, user)
		}
	}
	slices.Sort(users)
	users = slices.Compact(users)
	record, err := parseDraftRecord(text, schema)
	if err != nil {
		return users, true
	}
	return users, len(record.Publishing) != 0
}

// unreadLineSessions answers what stands where line names a session. The rest
// of the line is not looked at, so it can be damaged.
func unreadLineSessions(line string) []string {
	text, recorded := strings.CutPrefix(line, draftLinePrefix)
	if !recorded {
		return []string{metaSession(line)}
	}
	word, rest, _ := strings.Cut(text, " ")
	first, change, _ := strings.Cut(rest, " ")
	switch word {
	case draftHeldWord:
		return []string{metaSession(rest)}
	case draftOverriddenWord:
		return []string{first, metaSession(change)}
	case draftPublishingWord, draftJoinedWord:
		return []string{first}
	}
	return nil
}

// metaSession answers the session in the metadata that line opens with. The
// answer is no session (checkSessionKey) when there is none.
func metaSession(line string) string {
	entry, _, err := extractMeta(line)
	// refuse-by-default: guards DescribeUnreadDraft -- an empty id is no session, so the line names nobody, and its callers say that users can be missing
	if err != nil {
		return ""
	}
	return entry.SessionKey()
}

// timelessLine is the line of op without the start time of its session. It
// still names the account and where that account connected from.
func timelessLine(op *StructuralOp) string {
	timeless := *op
	timeless.Time = time.Time{}
	return formatStructuralLine(timeless)
}

// PublishingNote says that a commit of one session was about to replace one
// stored text by another. Build it with NewPublishingNote or
// NewFirstPublishingNote: the zero value is no note, and is not written.
type PublishingNote struct {
	session   string
	replaced  string // A digest, or draftNoConfig.
	published string // A digest, or draftNoText.
}

// NewPublishingNote answers the note of a commit of session that replaces the
// text replaced by the text published.
func NewPublishingNote(session string, replaced, published TextDigest) (PublishingNote, error) {
	if replaced.IsZero() {
		return PublishingNote{}, errDraftDigest
	}
	return newPublishingNote(session, replaced.String(), published)
}

// NewFirstPublishingNote answers the note of a commit of session that publishes
// where there is no configuration.
func NewFirstPublishingNote(session string, published TextDigest) (PublishingNote, error) {
	return newPublishingNote(session, draftNoConfig, published)
}

func newPublishingNote(session, replaced string, published TextDigest) (PublishingNote, error) {
	if published.IsZero() {
		return PublishingNote{}, errDraftDigest
	}
	note := PublishingNote{replaced: replaced, published: published.String()}
	return note.ForSession(session)
}

// Session answers the session whose commit wrote the note.
func (n PublishingNote) Session() string { return n.session }

// Replaced answers the text that the commit was about to replace, and false
// when there was no configuration.
func (n PublishingNote) Replaced() (TextDigest, bool) {
	digest, err := parseTextDigest(n.replaced)
	return digest, err == nil
}

// Published answers the text that the commit was about to publish, and false
// when the note names none any more (WithoutPublished).
func (n PublishingNote) Published() (TextDigest, bool) {
	digest, err := parseTextDigest(n.published)
	return digest, err == nil
}

// WithoutPublished answers the note with no text to publish. A resume that puts
// the changes of another session beside those of the commit uses it: no
// published text can then show that all of them are applied.
func (n PublishingNote) WithoutPublished() PublishingNote {
	n.published = draftNoText
	return n
}

// ForSession answers the note under the id of another session, the one that
// resumed the session of the commit.
func (n PublishingNote) ForSession(session string) (PublishingNote, error) {
	if err := checkSessionKey(session); err != nil {
		return PublishingNote{}, err
	}
	n.session = session
	return n, nil
}

func (n PublishingNote) text() string {
	return draftLine(draftPublishingWord, n.session, n.replaced, n.published)
}

func parsePublishingNote(rest string) (PublishingNote, error) {
	fields := strings.Split(rest, " ")
	if len(fields) != 3 {
		return PublishingNote{}, errDraftNote
	}
	note, err := PublishingNote{replaced: fields[1], published: fields[2]}.ForSession(fields[0])
	if err != nil {
		return PublishingNote{}, errDraftNote
	}
	if _, named := note.Replaced(); !named && note.replaced != draftNoConfig {
		return PublishingNote{}, errDraftNote
	}
	if _, named := note.Published(); !named && note.published != draftNoText {
		return PublishingNote{}, errDraftNote
	}
	return note, nil
}

// OverriddenChange is a change of one account that a commit of another takes
// away: the line that held it, as the change file or the draft of its owner
// wrote it. While it names a committing session it shares the fate of that
// session's publishing note. Without one it is settled.
type OverriddenChange struct {
	committer string // draftDone when the commit is known to have happened.
	owner     string
	line      string
}

// NewOverriddenChange answers the record of line, taken by the commit that the
// session committer is about to publish.
func NewOverriddenChange(committer, line string) (OverriddenChange, error) {
	if err := checkSessionKey(committer); err != nil {
		return OverriddenChange{}, err
	}
	change, err := NewSettledOverriddenChange(line)
	if err != nil {
		return OverriddenChange{}, err
	}
	change.committer = committer
	return change, nil
}

// NewSettledOverriddenChange answers the record of line, taken by something
// that has already happened.
func NewSettledOverriddenChange(line string) (OverriddenChange, error) {
	owner, err := changeLineOwner(line)
	if err != nil {
		return OverriddenChange{}, err
	}
	return OverriddenChange{committer: draftDone, owner: owner, line: line}, nil
}

// Committer answers the session whose commit takes the change, and false when
// the change is settled.
func (c OverriddenChange) Committer() (string, bool) {
	if c.committer == draftDone {
		return "", false
	}
	return c.committer, true
}

// Owner answers the session that made the change.
func (c OverriddenChange) Owner() string { return c.owner }

// Line answers the change as its owner's file held it. It can hold a secret in
// the form the configuration stores, so it is never shown.
func (c OverriddenChange) Line() string { return c.line }

// Settled answers the change with no committing session.
func (c OverriddenChange) Settled() OverriddenChange {
	c.committer = draftDone
	return c
}

func (c OverriddenChange) text() string {
	return draftLine(draftOverriddenWord, c.committer, c.line)
}

func parseOverriddenChange(rest string) (OverriddenChange, error) {
	committer, line, _ := strings.Cut(rest, " ")
	if committer == draftDone {
		return NewSettledOverriddenChange(line)
	}
	return NewOverriddenChange(committer, line)
}

// changeLineOwner answers the session of a line that holds one change: an
// operation, or a setting with its metadata. It judges the form alone, because
// a record can outlive what the schema knows.
func changeLineOwner(line string) (string, error) {
	if strings.ContainsAny(line, "\r\n") {
		return "", errDraftOverridden
	}
	if trimTokenSpace(line) != line {
		return "", errDraftOverridden
	}
	entry, cmdLine, err := extractMeta(line)
	if err != nil {
		return "", errDraftOverridden
	}
	if entry.User == "" {
		return "", errDraftOverridden
	}
	if entry.Source == "" {
		return "", errDraftOverridden
	}
	if _, err, matched := parseStructuralOp(0, entry, cmdLine); matched {
		if err != nil {
			return "", errDraftOverridden
		}
		return entry.SessionKey(), nil
	}
	tokens, err := splitQuotedTokens(cmdLine)
	if err != nil {
		return "", errDraftOverridden
	}
	if len(tokens) < 2 {
		return "", errDraftOverridden
	}
	if !isSettingVerb(tokens[0]) {
		return "", errDraftOverridden
	}
	return entry.SessionKey(), nil
}

// JoinedSetting is one setting that a resume gave to a session which also
// deletes or renames the entry around it.
type JoinedSetting struct {
	session string
	path    EditTokens
}

// NewJoinedSetting answers the record of the setting at path, now of session.
func NewJoinedSetting(session string, path EditTokens) (JoinedSetting, error) {
	if err := checkSessionKey(session); err != nil {
		return JoinedSetting{}, err
	}
	if len(path) == 0 {
		return JoinedSetting{}, errDraftJoined
	}
	return JoinedSetting{session: session, path: slices.Clone(path)}, nil
}

// Session answers the session that now has the setting.
func (j JoinedSetting) Session() string { return j.session }

// Path answers a copy of the token path of the setting.
func (j JoinedSetting) Path() EditTokens { return slices.Clone(j.path) }

func (j JoinedSetting) equal(other JoinedSetting) bool {
	return j.session == other.session && slices.Equal(j.path, other.path)
}

func (j JoinedSetting) text() string {
	return draftLine(draftJoinedWord, j.session, FormatEditPath(j.path))
}

func parseJoinedSetting(rest string) (JoinedSetting, error) {
	session, path, _ := strings.Cut(rest, " ")
	tokens, err := ParseEditPath(path)
	if err != nil {
		return JoinedSetting{}, errDraftJoined
	}
	return NewJoinedSetting(session, tokens)
}

// checkSessionKey refuses a text that MetaEntry.SessionKey does not write for
// an editing session, which always has a user, a source and a start time. A
// source can hold a percent sign (`fe80::1%eth0`), so the time is what follows
// the last one.
func checkSessionKey(text string) error {
	if strings.ContainsAny(text, " \t\r\n") {
		return errDraftSession
	}
	user, rest, _ := strings.Cut(text, "@")
	at := strings.LastIndexByte(rest, '%')
	if user == "" {
		return errDraftSession
	}
	if at <= 0 { // No time, or no source before it.
		return errDraftSession
	}
	stamp, err := time.Parse(time.RFC3339, rest[at+1:])
	if err != nil {
		return errDraftSession
	}
	entry := MetaEntry{User: user, Source: rest[:at], Time: stamp}
	if entry.SessionKey() != text {
		return errDraftSession
	}
	return nil
}

// ParseDraft reads a saved draft: its settings, their metadata and its record.
// It answers ErrDraftNoHeader for a text that does not open with the header,
// the empty text included. Every other error names the line it is about, and
// then nothing is known to be saved or not.
func ParseDraft(content string, parser *SetParser) (*Tree, *MetaTree, *DraftRecord, error) {
	record, err := parseDraftRecord(content, parser.schema)
	if err != nil {
		return nil, nil, nil, err
	}
	// The parser reads the whole text, so its errors name lines of the draft.
	tree, meta, err := parser.ParseWithMeta(content)
	if err != nil {
		return nil, nil, nil, err
	}
	return tree, meta, record, nil
}

// SerializeDraft writes a saved draft, the header and the record first. It
// answers an error, and no text, for a draft that ParseDraft would not read
// back: one stored would lock every account out of what is saved. The parse
// costs no more than the one that the next reader of the draft makes.
func SerializeDraft(tree *Tree, meta *MetaTree, record *DraftRecord, schema *Schema) (string, error) {
	if record == nil {
		return "", errDraftNoRecord
	}
	var b textbuf.Buffer
	record.write(&b)
	b.Str(SerializeSetWithMeta(tree, meta, schema))
	content := b.String()
	if _, err := parseDraftRecord(content, schema); err != nil {
		return "", err
	}
	if _, _, err := NewSetParser(schema).ParseWithMeta(content); err != nil {
		return "", unreadableSetting(content, err, schema)
	}
	return content, nil
}

// unreadableSetting refuses content, a draft with a setting that refusal says
// cannot be read. refusal quotes the value, which can be a secret, so it is not
// kept: the operator gets the path of the setting and the kind of fault.
func unreadableSetting(content string, refusal error, schema *Schema) *opererr.Error {
	line := readRefusedLine(content, refusal, schema)
	why := line.fault + ". Nobody could read or save the shared draft with it, so the draft was left as it was"
	if len(line.path) == 0 {
		return opererr.New("a setting to save cannot be read back", why, "discard all")
	}
	address := FormatEditPath(line.path)
	problem := "the setting " + address + " cannot be read back once it is saved"
	if line.committed {
		return opererr.New(problem,
			why+". The setting is in the committed configuration, so no discard removes it", "delete "+address)
	}
	return opererr.New(problem, why, "discard "+address)
}

// refusedLine is what can be told of a line of a draft that does not read back.
// It never holds the value of the setting.
type refusedLine struct {
	// path is the longest part of the setting path that the schema knows, and
	// empty when the line names none.
	path []string
	// fault is the kind of fault, as a sentence without its full stop.
	fault string
	// committed says that no session made the line.
	committed bool
}

// readRefusedLine reads the line of content that refusal names.
func readRefusedLine(content string, refusal error, schema *Schema) refusedLine {
	const noLine = "Ze cannot tell which line of the draft is at fault"
	number, _ := SplitLine(refusal)
	lines := strings.Split(content, "\n")
	if number < 1 {
		return refusedLine{fault: noLine}
	}
	if number > len(lines) {
		return refusedLine{fault: noLine}
	}
	entry, command, err := extractMeta(lines[number-1])
	if err != nil {
		return refusedLine{fault: "The part of its line that says who made the change cannot be read"}
	}
	tokens, err := splitQuotedTokens(command)
	if err != nil {
		return refusedLine{fault: "A quoted word on its line has no closing quote"}
	}
	line := refusedLine{fault: refusalKind(refusal), committed: entry.Source == ""}
	for end := len(tokens); end > 1; end-- {
		if schema.LookupTokenPath(tokens[1:end]) != nil {
			line.path = tokens[1:end]
			break
		}
	}
	return line
}

// refusalKind says what kind of fault refusal is, from its type alone. Its text
// can quote a secret, and the word that the schema does not know can be one.
func refusalKind(refusal error) string {
	if RefusesUnknownNode(refusal) {
		return "Its line holds a word that names no setting there"
	}
	if _, otherOS := errors.AsType[*NodeOfAnotherOSError](refusal); otherOS {
		return "The setting is for another operating system"
	}
	if _, ofValue := operatorRefusal(refusal); ofValue {
		return "The setting does not accept its value"
	}
	return "Its line does not have the form that the setting takes"
}

func (r *DraftRecord) write(b *textbuf.Buffer) {
	b.Str(draftHeaderLine).Byte('\n')
	for i := range r.Publishing {
		b.Str(r.Publishing[i].text()).Byte('\n')
	}
	for i := range r.baselines {
		b.Str(draftLine(draftHeldWord, r.baselines[i].text())).Byte('\n')
	}
	for i := range r.Held {
		b.Str(draftLine(draftHeldWord, formatStructuralLine(r.Held[i]))).Byte('\n')
	}
	for i := range r.Overridden {
		b.Str(r.Overridden[i].text()).Byte('\n')
	}
	for i := range r.Joined {
		b.Str(r.Joined[i].text()).Byte('\n')
	}
}

// draftLine answers one line of the record, without its end.
func draftLine(word string, fields ...string) string {
	var b textbuf.Buffer
	b.Str(draftLinePrefix).Str(word)
	for _, field := range fields {
		b.Byte(' ').Str(field)
	}
	return b.String()
}

// parseDraftRecord reads the header and the record of a draft. No `#` line of
// a draft is a comment: one that the record does not know can be a damaged
// line of it, and passing over it would lose what it said.
func parseDraftRecord(content string, schema *Schema) (*DraftRecord, error) {
	record := &DraftRecord{}
	lineNum := 0
	inSettings := false
	for line := range strings.SplitSeq(content, "\n") {
		lineNum++
		if lineNum == 1 {
			if line != draftHeaderLine {
				return nil, ErrDraftNoHeader
			}
			continue
		}
		trimmed := trimTokenSpace(line)
		if trimmed == "" {
			continue
		}
		if trimmed != "#" && !strings.HasPrefix(trimmed, draftLinePrefix) {
			inSettings = true
			continue
		}
		if inSettings {
			return nil, newLineError(lineNum, errDraftPlace)
		}
		if err := record.readLine(schema, line); err != nil {
			return nil, newLineError(lineNum, err)
		}
	}
	return record, nil
}

// readLine adds one line of the record. The line must be the one the writer
// prints for what was read, because a saved operation is found by its line.
func (r *DraftRecord) readLine(schema *Schema, line string) error {
	text, found := strings.CutPrefix(line, draftLinePrefix)
	if !found {
		return errDraftUnknown
	}
	word, rest, _ := strings.Cut(text, " ")
	switch word {
	case draftHeldWord:
		return r.readHeld(schema, rest)
	case draftPublishingWord:
		note, err := parsePublishingNote(rest)
		if err != nil {
			return errDraftNote
		}
		if note.text() != line {
			return errDraftNote
		}
		if r.noteIndex(note.session) >= 0 {
			return errDraftTwice
		}
		r.Publishing = append(r.Publishing, note)
		return nil
	case draftOverriddenWord:
		change, err := parseOverriddenChange(rest)
		if err != nil {
			return errDraftOverridden
		}
		if change.text() != line {
			return errDraftOverridden
		}
		r.Overridden = append(r.Overridden, change)
		return nil
	case draftJoinedWord:
		joined, err := parseJoinedSetting(rest)
		if err != nil {
			return errDraftJoined
		}
		if joined.text() != line {
			return errDraftJoined
		}
		if slices.ContainsFunc(r.Joined, joined.equal) {
			return errDraftTwice
		}
		r.Joined = append(r.Joined, joined)
		return nil
	}
	return errDraftUnknown
}

// readHeld adds the copy of a new-config or mixed-config line, or of an
// operation line.
func (r *DraftRecord) readHeld(schema *Schema, copied string) error {
	entry, cmdLine, err := extractMeta(copied)
	if err != nil {
		return errDraftHeld
	}
	if baseline, matched, err := parseBaselineLine(0, entry, cmdLine); matched {
		if err != nil {
			return errDraftHeld
		}
		if baseline.text() != copied {
			return errDraftHeld
		}
		if r.baselines.index(baseline.owner.SessionKey()) >= 0 {
			return errDraftTwice
		}
		r.baselines.set(baseline.owner, baseline.baseline)
		return nil
	}
	op, matched, err := readStructuralOp(schema, 0, entry, cmdLine)
	if err != nil {
		return errDraftHeld
	}
	if !matched {
		return errDraftHeld
	}
	if formatStructuralLine(op) != copied {
		return errDraftHeld
	}
	r.Held = append(r.Held, op)
	return nil
}
