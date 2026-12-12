// Design: docs/architecture/api/commands.md — command-owned pipe filters
// Related: pipe.go — generic pipe parsing and formatting
// Related: pipe_partition.go — the one partition that reads this registry
// Related: completer.go — pipe completion

package command

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// PipeFilter declares a pipe operation a specific command runs in its own
// handler: the engine hands it over in the declared list rather than running a
// generic operator over the answer. A presentation operator such as json or
// table is never declared with this type; a declaration whose name is an
// overridable generic's (every data operator of the catalog,
// PipeOperator.Overridable) is an override, held to the generic's argument
// contract and answer shape.
type PipeFilter struct {
	Name        string
	Description string
	// Argument is the operation's argument contract, one of the closed
	// argument kinds of the catalog (ArgNone, ArgOptional, ArgText, ArgCount,
	// ArgFields, ArgPath). The partition validates the typed words against it
	// before the handler runs. An override MUST state the generic's own kind.
	Argument PipeArgKind
	// Keys names the YANG key tokens accepted as the first word of a keyed
	// command-owned pipe operation (`| <op> <key> <val>`, such as `| limit
	// peer <sel>`). When non-empty, Argument MUST be ArgText: partitionPipeChain
	// validates exact `<key> <val>` arity, key membership, non-empty value and
	// the byte cap, PipeOperationsForCommand publishes the keys, and
	// completePipeArg offers them when completing the first argument.
	Keys []string
	// KeyKinds names the value kind of each key, by key: the check
	// JudgeKeyValue runs on `| <op> <key> <val>` before the command runs, the
	// words its refusal uses, and the values completion offers. Every key it
	// names MUST be one of Keys. A key it does not name is not judged; the
	// registry walk refuses such a key once every owner has typed its keys.
	KeyKinds map[string]string
	// ReplacesAnswer marks an operation of the command's own name that is a
	// view: it replaces the command's answer, as VRRP `| statistics` does,
	// rather than narrowing the data the answer is built from. The partition
	// reads it as the end of the command's data (partitionPipeChainWith): an
	// operation of the command's own name typed after it is refused with the
	// fixed line, and a catalog operation after it runs as the generic over the
	// view's answer. It is refused on a generic operator's override, whose
	// catalog entry already says whether it replaces the answer, and on
	// `| limit`, which narrows the command's data (replacesAnswerRefusal).
	ReplacesAnswer bool
}

type pipeFilterSet struct {
	filters []PipeFilter
	byName  map[string]PipeFilter
}

// pipeFilterRegistry resolves a command to its filter set by the longest
// registered command path, the same lookup the column-order registry uses.
var pipeFilterRegistry = newDeclarationRegistry("pipe filter set",
	func(set pipeFilterSet) bool { return len(set.filters) == 0 })

// RegisterPipeFilters registers command-specific pipe filters for command paths.
// Passing no filters registers the command as having no command-specific pipes,
// which prevents a shorter filtered command prefix from matching it.
//
// A filter whose name a pipe alias of an overlapping command path already
// carries is refused with a panic("BUG:") naming both. The filter would resolve
// first and the alias would never be reached, which nothing reports at use
// time. RegisterAliases refuses the same pair from the other side, so init
// order decides which of the two reports it.
//
// A filter whose name is a generic operator's is an override. It is refused
// the same way when the catalog does not let a command override that operator
// (declaredFilterRefusal), or when its argument contract is not the generic's, and
// so is an argument kind outside the closed vocabulary. Each is a Ze defect in
// the declaration, found when it is recorded rather than when an operator
// first types the name.
//
// Two packages declaring two DIFFERENT filter sets for one command path is
// refused the same way, and an empty declaration never overrides a non-empty
// one (declarationRegistry.declare).
func RegisterPipeFilters(commands []string, filters ...PipeFilter) {
	if name, path, shadowed := aliasShadowing(commands, filters); shadowed {
		panic("BUG: pipe filter " +
			name +
			" is the name of a pipe alias of " +
			path)
	}

	set := pipeFilterSet{
		filters: make([]PipeFilter, 0, len(filters)),
		byName:  make(map[string]PipeFilter, len(filters)),
	}
	for i := range filters {
		name := strings.ToLower(strings.TrimSpace(filters[i].Name))
		if name == "" {
			continue
		}
		filter := filters[i]
		filter.Name = name
		filter.Keys = normalizePipeFilterKeys(filter.Keys)
		filter.KeyKinds = normalizePipeFilterKeyKinds(filter.KeyKinds)
		if refusal := declaredFilterRefusal(commands, filter); refusal != "" {
			panic("BUG: " + refusal)
		}
		set.filters = append(set.filters, filter)
		set.byName[name] = filter
	}
	if refusal := viewChildRefusal(commands, set.filters); refusal != nil {
		panic("BUG: " + refusal.Error())
	}
	pipeFilterRegistry.declare(commands, set)
}

// normalizePipeFilterKeyKinds answers a fresh copy of kinds with each key
// lowercased, or nil when kinds is empty. The kind names are kept as written,
// so a malformed one is refused rather than silently altered.
func normalizePipeFilterKeyKinds(kinds map[string]string) map[string]string {
	if len(kinds) == 0 {
		return nil
	}
	out := make(map[string]string, len(kinds))
	for key, kind := range kinds {
		out[strings.ToLower(key)] = kind
	}
	return out
}

// pipeFilterKeyLenMax bounds a declared keyed-pipe token to the same 64-byte
// identifier budget declared command field names carry.
const pipeFilterKeyLenMax = 64

// normalizePipeFilterKeys returns a fresh lowercase copy of keys, or nil when
// keys is empty. It does not trim whitespace so a key carrying leading or
// trailing space is refused by validPipeFilterKey instead of silently altered.
func normalizePipeFilterKeys(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	out := make([]string, len(keys))
	for i, key := range keys {
		out[i] = strings.ToLower(key)
	}
	return out
}

// clonePipeFilterKeys returns a defensive copy of keys, or nil when empty.
func clonePipeFilterKeys(keys []string) []string {
	if len(keys) == 0 {
		return nil
	}
	return slices.Clone(keys)
}

// clonePipeFilter returns filter with an owned copy of Keys and KeyKinds.
func clonePipeFilter(filter PipeFilter) PipeFilter {
	filter.Keys = clonePipeFilterKeys(filter.Keys)
	if len(filter.KeyKinds) > 0 {
		filter.KeyKinds = maps.Clone(filter.KeyKinds)
	}
	return filter
}

// validPipeFilterKey reports whether key is a non-empty lowercase ASCII
// identifier token (alphanumeric, hyphen or underscore, starting with a letter
// or digit) with no whitespace, pipe, quote or control characters.
func validPipeFilterKey(key string) bool {
	if key == "" {
		return false
	}
	if len(key) > pipeFilterKeyLenMax {
		return false
	}
	for i := range len(key) {
		ch := key[i]
		if ch >= 'a' && ch <= 'z' {
			continue
		}
		if ch >= '0' && ch <= '9' {
			continue
		}
		if i > 0 && (ch == '-' || ch == '_') {
			continue
		}
		return false
	}
	return true
}

// declaredFilterRefusal answers why a declared operation cannot be recorded,
// or "" when it can: its argument kind is outside the closed vocabulary, its
// name is a generic operator's that the catalog does not let a command
// override or that it overrides with another argument contract or with keys,
// or its declared Keys use an incompatible argument kind, an invalid key
// token, or a duplicate key. filter.Name and filter.Keys are already
// lowercased.
func declaredFilterRefusal(commands []string, filter PipeFilter) string {
	var tb textbuf.Buffer
	paths := textbuf.Join(commands, ", ")
	if !filter.Argument.declarable() {
		return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
			Str(" states an argument kind outside none, optional, text, count, fields and path").String()
	}
	if len(filter.KeyKinds) > 0 && len(filter.Keys) == 0 {
		return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
			Str(" names value kinds but declares no keys").String()
	}
	if refusal := replacesAnswerRefusal(paths, filter); refusal != "" {
		return refusal
	}
	generic, isGeneric := lookupPipeOperatorByName(filter.Name)
	if isGeneric {
		if !generic.Overridable() {
			return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
				Str(" is the generic pipe operator ").Str(generic.Name).
				Str(", which a command cannot override; give the operation a name of its own").String()
		}
		if filter.Argument != generic.Arg {
			return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
				Str(" overrides the generic ").Str(generic.Name).Str(" with argument ").Str(filter.Argument.String()).
				Str(", but the generic takes ").Str(generic.Arg.String()).String()
		}
		if len(filter.Keys) > 0 {
			return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
				Str(" overrides the generic ").Str(generic.Name).
				Str(" and cannot declare keys").String()
		}
		return ""
	}
	if len(filter.Keys) == 0 {
		return ""
	}
	if filter.Argument != ArgText {
		return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
			Str(" declares keys with argument ").Str(filter.Argument.String()).
			Str(", but a keyed pipe filter must use argument text").String()
	}
	seen := make(map[string]bool, len(filter.Keys))
	for _, key := range filter.Keys {
		if !validPipeFilterKey(key) {
			return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
				Str(" declares invalid key ").Quoted(key).
				Str(": keys must be non-empty lowercase ASCII tokens without spaces, pipes or control characters").String()
		}
		if seen[key] {
			return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
				Str(" declares duplicate key ").Quoted(key).String()
		}
		seen[key] = true
	}
	for key, kind := range filter.KeyKinds {
		if !seen[key] {
			return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
				Str(" names the value kind of key ").Quoted(key).Str(", which its keys do not declare").String()
		}
		if !validPipeFilterKey(kind) {
			return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
				Str(" gives key ").Str(key).Str(" the value kind ").Quoted(kind).
				Str(", which is not a lowercase token").String()
		}
	}
	return ""
}

// replacesAnswerRefusal refuses ReplacesAnswer where it cannot hold: on an
// override of a generic operator, whose catalog entry decides whether it ends
// the command's data (endsCommandData), and on `| limit`, which narrows the
// command's data before it answers (docs/architecture/api/commands.md, Design
// decisions, the row on `| limit` as pre-processing). Marked there, the
// partition would refuse every operation of the command typed after it.
func replacesAnswerRefusal(paths string, filter PipeFilter) string {
	if !filter.ReplacesAnswer {
		return ""
	}
	var tb textbuf.Buffer
	if generic, isGeneric := lookupPipeOperatorByName(filter.Name); isGeneric {
		return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
			Str(" overrides the generic ").Str(generic.Name).
			Str(" and cannot be marked as one that replaces the answer: the catalog decides that for a generic").String()
	}
	if filter.Name == pipeNameLimit {
		return tb.Str("pipe filter ").Str(filter.Name).Str(" of ").Str(paths).
			Str(" cannot be marked as one that replaces the answer: | limit narrows the command's data before it answers").String()
	}
	return ""
}

func lookupPipeFilters(command string) (pipeFilterSet, bool) {
	return pipeFilterRegistry.lookup(command)
}

func lookupPipeFiltersWords(words []string) (pipeFilterSet, bool) {
	return pipeFilterRegistry.lookupWords(words)
}

// PipeFiltersForCommand returns command-specific pipe filters registered for a command.
func PipeFiltersForCommand(command string) []PipeFilter {
	set, ok := lookupPipeFilters(command)
	if !ok || len(set.filters) == 0 {
		return nil
	}
	out := make([]PipeFilter, len(set.filters))
	for i := range set.filters {
		out[i] = clonePipeFilter(set.filters[i])
	}
	return sortedPipeFilters(out)
}

// HasPipeOperation reports whether ops contains a declared operation with the
// given name (compared case-insensitively).
func HasPipeOperation(ops []PipeOperation, name string) bool {
	for _, op := range ops {
		if strings.EqualFold(op.Name, name) {
			return true
		}
	}
	return false
}

// PipeKeyValues returns the values passed to every occurrence of a keyed pipe
// operation (`| <opName> <key> <val>`) in ops matching opName and key
// (compared case-insensitively), in chain order. It returns nil when no
// operation matches.
func PipeKeyValues(ops []PipeOperation, opName, key string) []string {
	var values []string
	for _, op := range ops {
		if !strings.EqualFold(op.Name, opName) {
			continue
		}
		if len(op.Args) != 2 {
			continue
		}
		if !strings.EqualFold(op.Args[0], key) {
			continue
		}
		values = append(values, op.Args[1])
	}
	return values
}

// PipeDepth reports the expansion depth requested by declared `depth` or
// `recursive` operations in ops. It returns (0, false) when neither is present,
// (n, false) when `depth <n>` is present, and (0, true) when `recursive` is
// present.
func PipeDepth(ops []PipeOperation) (depth int, recursive bool) {
	for _, op := range ops {
		if strings.EqualFold(op.Name, pipeNameRecursive) {
			return 0, true
		}
		if strings.EqualFold(op.Name, pipeNameDepth) {
			if len(op.Args) == 1 {
				if n, err := strconv.Atoi(op.Args[0]); err == nil && n > 0 {
					depth = n
				}
			}
		}
	}
	return depth, false
}

// PipeGetPaths returns the dot-path arguments of every declared `get` operation
// in ops, in chain order. It returns nil when no `get` operation is present.
func PipeGetPaths(ops []PipeOperation) []string {
	var paths []string
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeNameGet) {
			continue
		}
		if len(op.Args) == 0 {
			continue
		}
		if op.Args[0] == "" {
			continue
		}
		paths = append(paths, op.Args[0])
	}
	return paths
}

// sortedPipeFilters sorts filters by name in place and answers them, the
// order every published list of a command's operations takes.
func sortedPipeFilters(filters []PipeFilter) []PipeFilter {
	sort.SliceStable(filters, func(i, j int) bool { return filters[i].Name < filters[j].Name })
	return filters
}

// String names the filters in the set, so a conflict report between two
// declarations of one command path reads as the names an operator types.
func (set pipeFilterSet) String() string { return set.filterNames() }

func (set pipeFilterSet) filterNames() string {
	if len(set.filters) == 0 {
		return ""
	}
	names := make([]string, 0, len(set.filters))
	for _, filter := range set.filters {
		if filter.Name != "" {
			names = append(names, filter.Name)
		}
	}
	slices.Sort(names)
	return textbuf.Join(names, ", ")
}

func ResetPipeFiltersForTest() {
	pipeFilterRegistry.reset()
}

// EmptyPipeFiltersForTest empties the pipe-filter registry for one test and
// answers the function that restores what it held, which the test MUST call
// when it ends, typically through t.Cleanup. Unlike ResetPipeFiltersForTest it
// gives back the declarations init() made, so a later test of the same binary
// that links their package (plugin/all) still reads them. Not safe for
// concurrent use with another test that empties or resets the registry.
func EmptyPipeFiltersForTest() (restore func()) {
	return pipeFilterRegistry.emptyForTest()
}
