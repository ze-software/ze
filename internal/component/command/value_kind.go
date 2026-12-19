// Design: docs/architecture/api/commands.md — per-command declarations: value kinds of `| limit` keys
// Related: value_kind_generic.go — the kinds this package registers itself
// Related: pipe_filter.go — PipeFilter.KeyKinds, where a compiled-in key names its kind
// Related: command_scope.go — limitKeyKinds, the kinds a command's `| limit` keys name

package command

import (
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/redact"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ValueVerdict is what a value kind's check answers about one value.
type ValueVerdict uint8

const (
	// ValueVerdictUnspecified is the zero value. A check MUST NOT answer it;
	// JudgeKeyValue refuses a value a check answered it for.
	ValueVerdictUnspecified ValueVerdict = iota
	// ValueAccepted means the value is one the kind accepts; the check also
	// answers its canonical spelling.
	ValueAccepted
	// ValueUnknown means the value has the kind's form but names nothing the
	// kind's registry holds (`ipv4` for an address family). The refusal echoes it.
	ValueUnknown
	// ValueMalformed means the value does not have the kind's form. The refusal
	// does not echo it.
	ValueMalformed
)

// ValueCheck judges one value typed for a key of this kind. It answers the
// canonical spelling with ValueAccepted, and "" with any other verdict. With a
// verdict that refuses the value it answers the reason its producer gave, a
// sentence the refusal's why carries in place of the kind's own (KindWhy, or
// the Form for a malformed value): a number past the range its notation
// allows, a prefix whose host bits are set, an end anchor out of place. It
// answers "" as the reason when the kind's own sentence already says all the
// producer knows, and always with ValueAccepted. A reason given with
// ValueMalformed MUST NOT hold the value as typed or any part of it, because
// the refusal does not echo a malformed value (it may hold a credential typed
// in the wrong place); it may hold what the check parsed from the value, such
// as the network of a prefix whose host bits are set, which names an address
// and nothing else. A check MUST be bounded and safe for concurrent use, and
// MUST NOT call the declaration registries.
//
// The reason is a third result rather than a field of a result struct: every
// check answers all three at once, each in one return statement, and every
// caller that needs only the verdict discards the rest with _.
type ValueCheck func(value string) (canonical string, verdict ValueVerdict, reason string)

// ValueKind is the type of a keyed pipe operation's key: the check the
// dispatcher runs on `| <operation> <key> <value>` before the command runs, and
// the words its refusal uses. The package that owns what the kind accepts
// registers it from init() with RegisterValueKind.
type ValueKind struct {
	// Name is how a key names the kind: a lowercase token
	// [a-z][a-z0-9-]*, such as `ip-prefix`.
	Name string
	// Check judges a value.
	Check ValueCheck
	// Noun names one value in a refusal (`IP prefix`, `address family`).
	Noun string
	// Plural names the values the kind enumerates (`address families`).
	Plural string
	// Example is a value the check accepts, the one a refusal's fix carries in
	// place of the refused value when Nearest names no value the check
	// accepts (KindExample, refusedValueFix).
	Example string
	// Form is the sentence a refusal's why gives for a kind with no
	// enumeration, stating the form a value takes. Required when Enumerate is
	// nil. A kind with an enumeration may declare it too: a value its check
	// answers malformed is then refused with the Form as its why, and an
	// unknown one with the enumeration.
	Form string
	// Enumerate answers every value the kind accepts, read from the registry
	// or the run-time state its check reads, for a kind whose values are a
	// finite set one of them holds, or both together (registered address
	// families; the interface types Ze knows and the link types of the
	// interfaces present). Nil for a kind judged by form. It MUST be safe for
	// concurrent use.
	Enumerate func() []string
	// Belongs answers, for a value Check refused, the other key of the same
	// operation the value is a value of, and the sentence the refusal's why
	// gives (a direction typed as an event selection belongs to the
	// `direction` key). It answers "" for the key with a sentence for a value
	// that is a value of no key but whose refusal the sentence explains better
	// than the kind's own why (`both` typed as an event selection: no
	// `| limit direction` already carries both directions); the fix is then
	// the command alone. It answers "" for both when the value belongs to no
	// other key and needs no other sentence. Nil for a kind none of whose
	// values belongs elsewhere. It MUST be bounded and safe for concurrent use.
	Belongs func(value string) (key, why string)
	// Nearest answers, for a value Check answered unknown, the value the kind
	// accepts that the operator most likely meant (`ipv6/unicast` for `ipv6`
	// typed as an address family), or "" when no value is clearly meant. The
	// refusal's fix then carries that value in place of the kind's Example,
	// so the fix is the line the operator meant to type; the value itself
	// stays refused. It is asked only about a value of the kind's form: a
	// malformed value is never echoed, so no fix is derived from it. Check
	// judges its answer before a fix carries it. Nil for a kind with no such
	// mapping. It MUST be bounded and safe for concurrent use.
	Nearest func(value string) string
}

// valueKinds holds every registered kind by name. Safe for concurrent use.
var valueKinds = struct {
	mu     sync.RWMutex
	byName map[string]ValueKind
}{byName: make(map[string]ValueKind)}

// RegisterValueKind registers a value kind from init(). A name registered
// twice, a malformed name, a nil check, a missing noun, plural or example, and a
// kind with neither an enumeration nor a form sentence are Ze defects, and each
// panics with BUG: every refusal the kind words needs those parts, and
// opererr.New panics on an empty one at dispatch, where an operator typed the
// value.
func RegisterValueKind(kind ValueKind) {
	if refusal := valueKindRefusal(kind); refusal != "" {
		panic("BUG: command.RegisterValueKind: " + refusal)
	}
	valueKinds.mu.Lock()
	defer valueKinds.mu.Unlock()
	if _, twice := valueKinds.byName[kind.Name]; twice {
		panic("BUG: command.RegisterValueKind: value kind " + kind.Name + " is registered twice")
	}
	valueKinds.byName[kind.Name] = kind
}

// valueKindRefusal answers why a kind cannot be registered, or "".
func valueKindRefusal(kind ValueKind) string {
	if !validPipeFilterKey(kind.Name) {
		return "value kind name " + kind.Name + " is not a lowercase token"
	}
	if kind.Check == nil {
		return "value kind " + kind.Name + " has no check"
	}
	if strings.TrimSpace(kind.Noun) == "" {
		return "value kind " + kind.Name + " has no noun"
	}
	if strings.TrimSpace(kind.Plural) == "" {
		return "value kind " + kind.Name + " has no plural"
	}
	if strings.TrimSpace(kind.Example) == "" {
		return "value kind " + kind.Name + " has no example"
	}
	if kind.Enumerate == nil && strings.TrimSpace(kind.Form) == "" {
		return "value kind " + kind.Name + " has neither an enumeration nor a form sentence"
	}
	return ""
}

// LookupValueKind answers the kind registered under name.
func LookupValueKind(name string) (ValueKind, bool) {
	valueKinds.mu.RLock()
	defer valueKinds.mu.RUnlock()
	kind, found := valueKinds.byName[name]
	return kind, found
}

// ValueKindNames answers the name of every registered kind, sorted.
func ValueKindNames() []string {
	valueKinds.mu.RLock()
	defer valueKinds.mu.RUnlock()
	names := make([]string, 0, len(valueKinds.byName))
	for name := range valueKinds.byName {
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

// KeyValueVerdict is what JudgeKeyValue answers about one typed key value.
type KeyValueVerdict uint8

const (
	// KeyValueUnspecified is the zero value; JudgeKeyValue never answers it.
	KeyValueUnspecified KeyValueVerdict = iota
	// KeyValueUndeclared means the command declares no such keyed operation
	// or no such key. The partition refuses those; this judge does not.
	KeyValueUndeclared
	// KeyValueUntyped means the key names no value kind, so its value is not
	// judged. Legal until every compiled-in key is typed; the registry walk
	// test then refuses an untyped key.
	KeyValueUntyped
	// KeyValueAccepted means the key's kind accepted the value; the canonical
	// spelling is answered with it.
	KeyValueAccepted
	// KeyValueRefused means the value is refused; the operator error says why.
	KeyValueRefused
)

// JudgeKeyValue judges the value typed in `| <operation> <key> <value>` after
// command, by the value kind the command's operation declares for key.
// fixHead is what a fix repeats before the refused operation: the dispatched
// command path and the pipe operations typed before this one
// (`show bgp rpki | roas`).
//
// A key that names a kind no package registered is refused, naming the kind,
// never accepted unjudged. A refused value answers KeyValueRefused and the
// operator error, worded from the kind's declared data alone: `unknown <noun>
// <value>` for a value of the right form the kind does not hold, `invalid
// <noun> in | <operation> <key>` for a value of the wrong form, which is not
// echoed, and for an empty value whatever the verdict; the why is the reason
// the kind's check gave, else the kind's sorted enumeration or its form
// sentence; the fix is fixHead, then the operation, the key and the value
// refusedValueFix answers: the accepted value the kind's Nearest names for the
// refused one, else the kind's example.
//
// It judges a line that selects no protocol provider; judgeKeyValue judges
// one of a line that does, by the operation set that line reads.
//
// Safe for concurrent use.
func JudgeKeyValue(command, fixHead, operation, key, value string) (string, KeyValueVerdict, *opererr.Error) {
	line := operationsForProtocol(command, "")
	return judgeKeyValue(&line, command, fixHead, operation, key, value)
}

// judgeKeyValue is JudgeKeyValue over line, the operation set the line reads
// (operationsForProtocol): a key a selected provider adds is judged by the
// kind that provider declared, and a `| limit family` value the key's kind
// accepts is refused when the provider's supported families do not hold it
// (lineOperations.familyRefusal). Every fix of a refusal starts with fixHead
// as a fix starts on line (fixLineHead), so on a line that selects a provider
// it types that provider's line: `show rib bgp | limit exact 10.0.0.1/8`,
// read as `show rib | limit protocol bgp | limit exact 10.0.0.1/8`, is fixed
// as `show rib bgp | limit exact 192.0.2.0/24`.
func judgeKeyValue(line *lineOperations, command, fixHead, operation, key, value string) (string, KeyValueVerdict, *opererr.Error) {
	key = strings.ToLower(key)
	filter, declared := line.keyedFilter(operation, key)
	if !declared {
		return "", KeyValueUndeclared, nil
	}
	kindName, typed := filter.KeyKinds[key]
	if !typed {
		return value, KeyValueUntyped, nil
	}
	kind, registered := LookupValueKind(kindName)
	if !registered {
		return "", KeyValueRefused, missingKindRefusal(command, line.fixLineHead(fixHead), filter.Name, key, kindName)
	}
	canonical, verdict, reason := kind.Check(value)
	if verdict == ValueAccepted {
		if narrowed := line.familyRefusal(fixHead, key, canonical); narrowed != nil {
			return "", KeyValueRefused, narrowed
		}
		return canonical, KeyValueAccepted, nil
	}
	fixValue := line.refusedValueFix(kind, verdict, fixHead, key, value)
	head := line.fixLineHead(fixHead)
	refusal := kindRefusal(kind, verdict, reason, head, filter.Name, key, value, fixValue)
	if moved := misplacedRefusal(kind, &filter, head, key, value, refusal); moved != nil {
		return "", KeyValueRefused, moved
	}
	return "", KeyValueRefused, refusal
}

// keyedFilter answers the filter the line's operation set declares under
// operation, and whether it declares key, lowercased by the caller, among its
// keys. declared is false when the line names no command, the command declares
// no such operation, or the operation no such key.
func (l *lineOperations) keyedFilter(operation, key string) (filter PipeFilter, declared bool) {
	if !l.found {
		return PipeFilter{}, false
	}
	filter, declared = l.set.byName[strings.ToLower(operation)]
	if !declared {
		return PipeFilter{}, false
	}
	if !slices.Contains(filter.Keys, key) {
		return PipeFilter{}, false
	}
	return filter, true
}

// judgeMissingKeyValue answers the refusal of `| <operation> <key>` typed
// with no value after key, on line, the operation set the line reads: the
// problem names the noun of the kind the command declares for key, the why is
// what that kind takes (KindWhy), and the fix is fixHead as a fix starts on
// line (fixLineHead: the provider's line, `show rib bgp`, on a line that
// selects one), the operation, key and the kind's example (KindExample), so
// it runs when pasted. A key whose
// kind no package in this build registers is refused as its value would be
// (missingKindRefusal). An untyped key has no example to give: its why says
// what the key takes, and its fix is the command's help (commandHelpFix). It
// answers nil for a key line does not declare: the partition, which recorded
// only a declared key, refuses it anyway.
func judgeMissingKeyValue(line *lineOperations, command, fixHead, operation, key string) *opererr.Error {
	key = strings.ToLower(key)
	filter, declared := line.keyedFilter(operation, key)
	// refuse-by-default: guards judgeValuelessLimit -- nil leaves the partition's refusal of the line in the residual chain, which every route reports.
	if !declared {
		return nil
	}
	var problem, why, fix textbuf.Buffer
	kindName, typed := filter.KeyKinds[key]
	if !typed {
		problem.Str("missing value in | ").Str(filter.Name).Byte(' ').Str(key)
		why.Str(command).Str(" | ").Str(filter.Name).Byte(' ').Str(key).
			Str(" takes one value after the key: a word of at most ").Int(maxArgLength).
			Str(" bytes, quoted when it holds a space")
		return opererr.New(problem.String(), why.String(), commandHelpFix(command))
	}
	head := line.fixLineHead(fixHead)
	kind, registered := LookupValueKind(kindName)
	if !registered {
		return missingKindRefusal(command, head, filter.Name, key, kindName)
	}
	problem.Str("missing ").Str(kind.Noun).Str(" in | ").Str(filter.Name).Byte(' ').Str(key)
	fix.Str(head).Str(" | ").Str(filter.Name).Byte(' ').Str(key).Byte(' ').Str(KindExample(kind))
	return opererr.New(problem.String(), KindWhy(kind), redact.Command(fix.String()))
}

// misplacedRefusal answers the refusal of a value typed for key that is a
// value of another key of the same operation (kind.Belongs): the problem of
// refusal, the kind's sentence as the why, and a fix that types the value for
// the key it belongs to, as that key's kind spells it. A value kind.Belongs
// gives a sentence for and no key keeps the problem of refusal, takes the
// sentence as the why, and is fixed by fixHead alone, since no key takes the
// value. It answers nil when kind.Belongs gives no sentence, when the key it
// names is key itself, when the operation declares no such key, and when that
// key's kind does not accept the value, so a fix never names a key the command
// does not take or a value that key refuses.
func misplacedRefusal(kind ValueKind, filter *PipeFilter, fixHead, key, value string, refusal *opererr.Error) *opererr.Error {
	if kind.Belongs == nil {
		return nil
	}
	other, why := kind.Belongs(value)
	if why == "" {
		return nil
	}
	if other == "" {
		return opererr.New(refusal.Problem(), why, redact.Command(fixHead))
	}
	if other == key {
		return nil
	}
	if !slices.Contains(filter.Keys, other) {
		return nil
	}
	otherKind, registered := LookupValueKind(filter.KeyKinds[other])
	// refuse-by-default: guards JudgeKeyValue -- nil is no redirection, so the value keeps its own kind's refusal; a fix naming a key whose kind is not registered could not be judged.
	if !registered {
		return nil
	}
	canonical, verdict, _ := otherKind.Check(value)
	if verdict != ValueAccepted {
		return nil
	}
	var fix textbuf.Buffer
	fix.Str(fixHead).Str(" | ").Str(filter.Name).Str(" ").Str(other).Str(" ").Str(canonical)
	return opererr.New(refusal.Problem(), why, redact.Command(fix.String()))
}

// missingKindRefusal refuses a value whose key names a kind no package in this
// build registered: the value cannot be judged, and accepting it unjudged
// could answer no rows for a value the kind would refuse.
func missingKindRefusal(command, fixHead, operation, key, kindName string) *opererr.Error {
	var problem, why textbuf.Buffer
	problem.Str("the value of | ").Str(operation).Str(" ").Str(key).Str(" cannot be judged")
	why.Str(command).Str(" types its key ").Str(key).Str(" with the value kind ").Str(kindName).
		Str(", which no package in this build registers")
	return opererr.New(problem.String(), why.String(), redact.Command(fixHead))
}

// refusedValueFix answers the value the fix of a refused value carries, so the
// fix is the line the operator meant to type: the accepted value the kind's
// Nearest names for value (nearestAccepted), when the provider the line
// selects answers it (familyRefusal), since a fix the line then refuses
// fixes nothing; else the kind's example (KindExample). Every refusal of a
// typed value reads it.
func (l *lineOperations) refusedValueFix(kind ValueKind, verdict ValueVerdict, fixHead, key, value string) string {
	nearest, found := nearestAccepted(kind, verdict, value)
	if !found {
		return KindExample(kind)
	}
	if l.familyRefusal(fixHead, key, nearest) != nil {
		return KindExample(kind)
	}
	return nearest
}

// nearestAccepted answers the value kind.Nearest names for value, in the
// canonical spelling the kind's check gives it, and true. It answers false
// when the kind declares no Nearest, when the value is not of the kind's form
// (only ValueUnknown is asked: a malformed value is never echoed, so no fix is
// derived from it), when Nearest names no value, and when the check refuses
// the value it names, so a fix never carries a value the kind refuses.
func nearestAccepted(kind ValueKind, verdict ValueVerdict, value string) (string, bool) {
	if kind.Nearest == nil {
		return "", false
	}
	if verdict != ValueUnknown {
		return "", false
	}
	nearest := kind.Nearest(value)
	if nearest == "" {
		return "", false
	}
	canonical, judged, _ := kind.Check(nearest)
	if judged != ValueAccepted {
		return "", false
	}
	return canonical, true
}

// kindRefusal words the refusal of a value its kind's check did not accept,
// with the reason the check gave for it, or "". The fix types fixValue, the
// value refusedValueFix answers for the refused one.
func kindRefusal(kind ValueKind, verdict ValueVerdict, reason, fixHead, operation, key, value, fixValue string) *opererr.Error {
	var problem textbuf.Buffer
	switch verdict {
	case ValueUnknown:
		// An empty value leaves nothing to echo after `unknown <noun>`, so it
		// is worded as a value of the wrong form.
		if value == "" {
			problem.Str("invalid ").Str(kind.Noun).Str(" in | ").Str(operation).Str(" ").Str(key)
		} else {
			problem.Str("unknown ").Str(kind.Noun).Str(" ").Str(echoValue(value))
		}
	case ValueMalformed:
		problem.Str("invalid ").Str(kind.Noun).Str(" in | ").Str(operation).Str(" ").Str(key)
	case ValueVerdictUnspecified, ValueAccepted:
		// A check answers ValueAccepted with a canonical value, which the
		// caller already took, and never answers Unspecified; reaching here is
		// a defect of the kind's check, refused rather than accepted.
		problem.Str("the value kind ").Str(kind.Name).Str(" gave no verdict on the value of | ").
			Str(operation).Str(" ").Str(key)
	}
	var fix textbuf.Buffer
	fix.Str(fixHead).Str(" | ").Str(operation).Str(" ").Str(key).Str(" ").Str(fixValue)
	return opererr.New(problem.String(), kindRefusalWhy(kind, verdict, reason), redact.Command(fix.String()))
}

// kindRefusalWhy answers the why of a refusal kindRefusal words. The reason
// the kind's check gave wins when there is one: it says what is wrong with
// this value, where the kind's own sentence says only what a value of the kind
// looks like. Else a malformed value of a kind that declares its Form beside
// an enumeration (an event selection: a list of registered types after an
// optional !) is wrong in its form, so its why is the Form: the enumeration
// would list the values while the operator's mistake is the shape around
// them. Any other refusal's why is KindWhy.
func kindRefusalWhy(kind ValueKind, verdict ValueVerdict, reason string) string {
	if reason != "" {
		return reason
	}
	if verdict != ValueMalformed {
		return KindWhy(kind)
	}
	if strings.TrimSpace(kind.Form) == "" {
		return KindWhy(kind)
	}
	return kind.Form
}

// KindExample answers the value a refusal's fix carries for kind when no typed
// value names a nearer one (refusedValueFix), so the fix runs when pasted: the
// fix for a key typed with no value, a leftover word's usage line, and the fix
// for a refused value the kind's Nearest maps to nothing. It is the kind's
// declared Example while its check accepts it; else, for a kind whose values
// are in part state its check reads at run time (the link types of the
// interfaces present), the first value its enumeration answers, sorted; else
// the declared Example, the one value left to show the form. The declared
// Example wins whenever it is accepted, so a kind's fix stays the value its
// owner chose (`ipv4/unicast` for an address family), and an example the host
// does not hold (`device` on a host with no such interface) is never offered
// as the fix.
func KindExample(kind ValueKind) string {
	if _, verdict, _ := kind.Check(kind.Example); verdict == ValueAccepted {
		return kind.Example
	}
	// A kind judged by form has no enumeration, so its declared Example is
	// the only value to show.
	if kind.Enumerate == nil {
		return kind.Example
	}
	names := kind.Enumerate()
	if len(names) == 0 {
		return kind.Example
	}
	return slices.Min(names)
}

// KindWhy is the why a refusal by kind gives: the values the kind enumerates,
// sorted, or the sentence the kind declares about its form. The leftover-word
// refusal reads it too, to say what a type expected.
//
// An enumeration that answers no value says only that none is present now: an
// enumeration reads a registry init() filled, state the host holds at run
// time, or both, and the sentence is true of each, so no kind has to declare
// which it reads. The interface types are never empty: Ze knows some on a host
// with no interface.
func KindWhy(kind ValueKind) string {
	if kind.Enumerate == nil {
		return kind.Form
	}
	names := slices.Clone(kind.Enumerate())
	slices.Sort(names)
	var why textbuf.Buffer
	if len(names) == 0 {
		why.Str("No ").Str(kind.Plural).Str(" are present now")
		return why.String()
	}
	why.Str("Registered ").Str(kind.Plural).Str(" are ").Str(textbuf.Join(names, ", "))
	return why.String()
}

// KindRefusal is one value kind's refusal of a word, kept so a refusal that
// names what several kinds expected (the leftover-word refusal) can give, for
// each, the reason its check gave.
type KindRefusal struct {
	// Kind is the name of the value kind that refused the word.
	Kind string
	// Reason is the reason the kind's check answered, or "" when it gave none.
	Reason string
}

// Why answers the sentence a refusal's why gives for r: the reason the check
// gave, else the kind's own why (KindWhy). It answers "" for a kind no package
// in this build registered, which has no sentence to give.
func (r KindRefusal) Why() string {
	if r.Reason != "" {
		return r.Reason
	}
	kind, registered := LookupValueKind(r.Kind)
	// refuse-by-default: guards leftoverRefusal -- "" adds no sentence for a kind this build does not register; the registry walk test refuses a key that names one.
	if !registered {
		return ""
	}
	return KindWhy(kind)
}

// refuseByKind answers the refusal the kind named kindName gives value: its
// name and the reason its check gave. The leftover-word refusal reads it for a
// word the `| limit` judgment refused, which worded that reason into an
// operator error rather than answering it. A kind no package registered gives
// no reason.
func refuseByKind(kindName, value string) KindRefusal {
	kind, registered := LookupValueKind(kindName)
	if !registered {
		return KindRefusal{Kind: kindName}
	}
	_, _, reason := kind.Check(value)
	return KindRefusal{Kind: kindName, Reason: reason}
}

// judgeByKind runs the check of the kind key names on command's keyed operation
// over value, answering the canonical value and true only when that kind is
// registered and accepts it. A key that names no kind, or a kind no package
// registered, accepts no word, so no word is taken as a key's value or copied
// into a fix unchecked (readRedirect).
func judgeByKind(keyKinds map[string]string, key, value string) (canonical string, accepted bool) {
	kindName := keyKinds[key]
	if kindName == "" {
		return "", false
	}
	kind, registered := LookupValueKind(kindName)
	if !registered {
		return "", false
	}
	canonical, verdict, _ := kind.Check(value)
	if verdict != ValueAccepted {
		return "", false
	}
	return canonical, true
}
