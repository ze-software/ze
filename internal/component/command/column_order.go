// Design: docs/architecture/api/commands.md — per-command column order
// Related: pipe_filter.go — the other user of the command-path registry
// Related: pipe_table.go — the renderer that reads the declared order

package command

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/core/textbuf"
)

// ColumnOrder is the column order of one record shape: the JSON keys of that
// record, in the order a person reads them.
//
// A command that renders more than one record shape declares one ColumnOrder
// per shape. `show bgp` renders an outer record and a list of peer
// rows. Both carry an "uptime" key in a different position, so one flat list
// cannot state both orders.
type ColumnOrder []string

// columnRegistry holds the column orders each command declares.
var columnRegistry = newDeclarationRegistry("column order",
	func(orders []ColumnOrder) bool { return len(orders) == 0 })

// RegisterColumns declares the column order the table and text renderers use
// for command paths. Every name is a JSON key of the command's answer,
// verbatim, in lowercase kebab-case (ai/rules/cli.md).
//
// Rendering for a person is the only consumer. `| json`, `| ndjson` and
// `| yaml` keep their alphabetical keys, because a program reads them and
// column order carries no meaning for a program (owner directive, 2026-08-19).
//
// A declared name the answer does not carry is inert, and a key no order names
// still renders, after the declared ones, alphabetically. Ordering never adds a
// column and never drops one.
//
// Passing no order registers the command as declaring none, which stops a
// shorter registered command path from ordering it. RegisterPipeFilters uses
// the same convention for the same reason.
//
// Two packages declaring two DIFFERENT orders for one command path is a Ze
// defect and panics, and an empty declaration never overrides a non-empty one
// (declarationRegistry.declare).
func RegisterColumns(commands []string, orders ...ColumnOrder) {
	stored := make([]ColumnOrder, 0, len(orders))
	for _, order := range orders {
		normalized := make(ColumnOrder, 0, len(order))
		for _, name := range order {
			name = strings.ToLower(strings.TrimSpace(name))
			if name == "" {
				continue
			}
			normalized = append(normalized, name)
		}
		if len(normalized) == 0 {
			continue
		}
		stored = append(stored, normalized)
	}
	columnRegistry.declare(commands, stored)
}

// ColumnsForCommand returns the column orders declared for a command, resolved
// by the longest registered command path that is a prefix of it, a value the
// model places inside the path skipped (invocationReachesCommandPath). It returns nil
// when the command declares none, and the renderer then orders every column
// alphabetically.
func ColumnsForCommand(command string) []ColumnOrder {
	orders, ok := columnRegistry.lookup(command)
	if !ok {
		return nil
	}
	return orders
}

// ResetColumnsForTest clears every declared column order.
func ResetColumnsForTest() {
	columnRegistry.reset()
}

// RegisterChildBoundary confines a parent's shape, columns, table cells,
// address fields, aliases, and declared pipe filters to that parent.
// Every typed child branch resolves an empty floor at its first keyword unless
// an equal or longer path declares its own value. Selector tokens inserted
// farther down the branch therefore cannot expose the parent's declarations.
//
// Every word typed after the parent meets that floor, a one-word tail
// included: no argument of the parent keeps its metadata. The dispatcher judges
// the words typed after a command by that command's own path before the pipe
// chain (judgeCommandTail), so a tail is rewritten into the pipe form or
// refused and never reaches the parent's handler with its pipes. Tab after a
// pipe reads the command part through the same judgment
// (judgedCompletionLine), so a selector value typed after the parent
// completes the parent's operations, as its run reads them.
//
// A first word that one of the parent's `ze:modifier` groups claims (a group's
// keyword or a choice group's word, read from the model through
// modifierClaimSource) is no child branch either: it opens the parent's own
// grammar, so the whole line keeps the parent's metadata
// (claimedByParentGroup). A group is never declared on as a command of its own.
//
// This declares an inheritance rule, not command availability: dispatch still
// requires a registered command. No child inventory is needed, so commands
// registered later and withdrawn plugin values follow the same rule.
// Safe for concurrent use.
func RegisterChildBoundary(parent string) {
	shapeRegistry.registerChildBoundary(parent)
	columnRegistry.registerChildBoundary(parent)
	tableCellRegistry.registerChildBoundary(parent)
	addressFieldRegistry.registerChildBoundary(parent)
	aliasRegistry.registerChildBoundary(parent)
	pipeFilterRegistry.registerChildBoundary(parent)
}

// commandRegistry maps a command path to one value and resolves a command to
// the value registered on the longest matching path.
//
// A command with no declaration of its own inherits the nearest registered
// ancestor's. A command that MUST NOT inherit registers an empty declaration of
// its own, or its parent registers a child inheritance boundary. That is why an
// empty declaration is stored rather than dropped:
// absent and empty are different answers.
//
// register stores what its caller computed, so the alias registry is its one
// user: RegisterPluginAliases reads what a path holds, merges the caller's
// aliases into it, and stores the result, and UnregisterPluginAliases stores
// what survives a removal. A stored value that differs from the held one is the
// point there rather than a defect. A registry holding ONE package's
// declaration about a path embeds this one and adds declare below.
type commandRegistryEntry[T any] struct {
	value    T
	segments []string
}

type commandRegistry[T any] struct {
	mu        sync.RWMutex
	byCommand map[string]commandRegistryEntry[T]
	// childBoundaries maps each parent path that registered a child boundary
	// to that path's segments.
	childBoundaries map[string][]string
}

func newCommandRegistry[T any]() *commandRegistry[T] {
	return &commandRegistry[T]{
		byCommand:       make(map[string]commandRegistryEntry[T]),
		childBoundaries: make(map[string][]string),
	}
}

func (r *commandRegistry[T]) registerChildBoundary(parent string) {
	parent, segments := normalizeCommandSegments(parent)
	if parent == "" {
		panic("BUG: child inheritance boundary has no parent command")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.childBoundaries[parent] = segments
}

func (r *commandRegistry[T]) register(commands []string, value T) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, command := range commands {
		command, segments := normalizeCommandSegments(command)
		if command == "" {
			continue
		}
		r.byCommand[command] = commandRegistryEntry[T]{value: value, segments: segments}
	}
}

// remove drops what one command path declares, so the path is undeclared again
// and a command under it resolves the nearest declaration or child boundary.
//
// It is not the reverse of register for a path that held a declaration before:
// register stores one value for each path, so what the path held is already
// gone. The one caller reads what the path holds, decides that nothing of it
// survives, and removes the path in place of writing an empty declaration.
// Empty and absent are different answers, and only absent restores the
// inheritance the declaration stopped.
func (r *commandRegistry[T]) remove(command string) {
	command = normalizeCommand(command)

	r.mu.Lock()
	defer r.mu.Unlock()

	delete(r.byCommand, command)
}

// get returns what one command path declares itself, and nothing an ancestor
// declares. It answers a different question from lookup: lookup resolves a
// COMMAND to the nearest registered ancestor's declaration, and this reports
// what the PATH holds.
//
// A caller that must not read an inherited answer reads this one. Registration
// does, because a declaration on a shorter path is shadowed for this path
// rather than in conflict with it.
func (r *commandRegistry[T]) get(command string) (T, bool) {
	command = normalizeCommand(command)

	r.mu.RLock()
	defer r.mu.RUnlock()

	entry, found := r.byCommand[command]
	return entry.value, found
}

func (r *commandRegistry[T]) lookup(command string) (T, bool) {
	value, _, found := r.lookupPath(command)
	return value, found
}

func (r *commandRegistry[T]) lookupWords(words []string) (T, bool) {
	value, _, found := r.lookupPathWords(words)
	return value, found
}

// lookupPath is lookup, and also answers the declared path the value came from.
//
// The path is what a reader needs to weigh this answer against a declaration
// that reached it by another route. A declaration on the command itself and one
// inherited from a grandparent are both a hit here, and only the path tells
// them apart (declared.go, DeclaredForCommand).
// A child boundary supplies a virtual empty declaration at the first keyword
// below its parent, except for a word one of the parent's modifier groups
// claims. An equal or longer explicit declaration wins over it.
func (r *commandRegistry[T]) lookupPath(command string) (T, string, bool) {
	words, _, err := ScanExecution(command)
	if err != nil {
		var empty T
		return empty, "", false
	}
	return r.lookupPathWords(words)
}

// lookupPathWords is lookupPath over already-scanned invocation words, so
// callers that scanned the line once avoid rescanning or lowercasing trailing
// argument tokens. It does not mutate words.
func (r *commandRegistry[T]) lookupPathWords(words []string) (T, string, bool) {
	if len(words) == 0 {
		var empty T
		return empty, "", false
	}

	r.mu.RLock()
	defer r.mu.RUnlock()

	var best T
	bestPath := ""
	bestLen := -1
	found := false
	for prefix, entry := range r.byCommand {
		if len(prefix) <= bestLen {
			continue
		}
		// A value the model places inside the path (a peer selector) is
		// skipped as the dispatcher skips it (invocationReachesCommandPath).
		if !invocationReachesCommandPath(words, prefix, entry.segments) {
			continue
		}
		best = entry.value
		bestPath = prefix
		bestLen = len(prefix)
		found = true
	}
	for parent, segments := range r.childBoundaries {
		if !invocationMatchesPathPrefixFold(words, segments) {
			continue
		}
		tail := words[len(segments):]
		if len(tail) == 0 {
			continue
		}
		tailFirst := strings.ToLower(tail[0])
		// A word one of the parent's modifier groups claims is the parent's
		// own grammar, never a child branch: the parent's declarations stay.
		if claimedByParentGroup(parent, tailFirst) {
			continue
		}
		// The first decoded token is the child floor. Preserve quoting when
		// that token contains spaces, so its provenance remains one word.
		var floorPath textbuf.Buffer
		floorPath.Reset()
		floorPath.Str(parent).Byte(' ')
		WriteInvocationValue(&floorPath, tailFirst)
		floor := floorPath.String()
		if len(floor) > bestLen {
			var empty T
			best = empty
			bestPath = floor
			bestLen = len(floor)
			found = true
		}
	}
	return best, bestPath, found
}

// claimedByParentGroup reports whether word, the first word typed below the
// child boundary of parent, is claimed by one of the `ze:modifier` groups the
// model declares for parent (ModifierClaims.claimsWord): a group's keyword or
// a choice group's word. Such a word, and the group's words after it, belong to
// the parent's own invocation, so the boundary derives no floor from it.
//
// The source is called with the caller's registry lock held, so it MUST NOT
// call the declaration registries; the YANG source reads its own map, built
// once when the model loads.
func claimedByParentGroup(parent, word string) bool {
	// refuse-by-default: guards commandRegistry.lookupPathWords -- a process with no model source declares no modifier group, so every word below the boundary meets the child floor
	if modifierClaimSource == nil {
		return false
	}
	claims, err := modifierClaimSource(modelPath(parent))
	// refuse-by-default: guards commandRegistry.lookupPathWords -- a model that cannot answer claims no word, so the child floor stays
	if err != nil {
		return false
	}
	return claims.claimsWord(word)
}

// each calls visit once for every registered command path, in map order. The
// read lock is held for the walk, so visit MUST NOT call back into this
// registry.
//
// Registration reads the other registries through this. It refuses a name that
// two of them would carry, because such a name reaches nobody.
func (r *commandRegistry[T]) each(visit func(command string, value T)) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for command, entry := range r.byCommand {
		visit(command, entry.value)
	}
}

func (r *commandRegistry[T]) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.byCommand = make(map[string]commandRegistryEntry[T])
	r.childBoundaries = make(map[string][]string)
}

// emptyForTest empties the registry for one test and answers the function that
// puts back what it held. reset erases what init() declared for the whole test
// binary, so a test after it that reads a declaration of a linked package
// finds none; this one hands those declarations back.
//
// No write reaches the maps it saves: every write until restore lands in the
// fresh maps, and restore reinstates the saved ones whole. Safe for concurrent
// use with the registry's readers; not with another test that empties it.
func (r *commandRegistry[T]) emptyForTest() (restore func()) {
	r.mu.Lock()
	defer r.mu.Unlock()

	byCommand, childBoundaries := r.byCommand, r.childBoundaries
	r.byCommand = make(map[string]commandRegistryEntry[T])
	r.childBoundaries = make(map[string][]string)
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		r.byCommand, r.childBoundaries = byCommand, childBoundaries
	}
}

// declarationRegistry holds ONE declaration for each command path: what a
// package states that path's answer holds. Every registry newDeclarationRegistry
// builds is one: the answer shape, the column order, the pipe filter set, the
// default selector and the rest.
//
// It differs from commandRegistry in the collision rule alone, and the reason
// is where the value comes from. A declaration is written by hand in one
// package, so two packages writing two different ones for a path is a
// disagreement neither of them can win. A stored value is computed from what
// the path already holds, so a difference is expected.
type declarationRegistry[T any] struct {
	commandRegistry[T]

	// name is what a conflict report calls this registry, in a message a person
	// reads: "answer shape", "column order".
	name string

	// isEmpty reports whether a value declares nothing, which makes it a floor
	// rather than a claim. T is not uniformly a slice, because a pipe-filter set
	// is a struct, so each registry states its own emptiness rather than this
	// one testing it generically.
	isEmpty func(value T) bool

	// declared holds, for each command path, what each owner declared on it, in
	// the order they declared. byCommand holds the one of them that decides the
	// path (deciding), derived again on every write. Taking one owner's
	// declaration back therefore leaves every other owner's in place, whichever
	// of them declared or leaves first.
	declared map[string][]ownedDeclaration[T]
}

// compiledInOwner is the owner of what an in-tree package declared from init().
// No plugin declares under it, and nothing withdraws it.
const compiledInOwner = ""

// ownedDeclaration is what one owner states one command path holds.
type ownedDeclaration[T any] struct {
	owner string
	value T
}

func newDeclarationRegistry[T any](name string, isEmpty func(value T) bool) *declarationRegistry[T] {
	registry := &declarationRegistry[T]{
		name:     name,
		isEmpty:  isEmpty,
		declared: make(map[string][]ownedDeclaration[T]),
	}
	registry.byCommand = make(map[string]commandRegistryEntry[T])
	registry.childBoundaries = make(map[string][]string)
	return registry
}

// declare records what one package states a command path holds, and refuses two
// packages stating two different things about one path.
//
// Four cases, and the reason for each:
//
//   - The path holds nothing. Store the value.
//   - The value is EMPTY and the path holds something. Keep what it holds. An
//     empty declaration is a FLOOR: it stops a shorter path being inherited and
//     says nothing about what the answer holds, so it never overrides a value
//     that does say. An empty declaration cannot erase the shape or column
//     order another package declared on that path.
//   - The two values are equal. A package restating its own declaration is a
//     no-op, so equality decides rather than identity.
//   - The two values differ and neither is empty. Panic. Every caller declares
//     from init(), so only a Ze defect reaches this state, which is what
//     panic("BUG:") is for (docs/contributing/ze-go-style.md). A caller outside
//     this repository never reaches this method: it declares through declareFor
//     below, which reports the same conflict as an error, because a declaration
//     that arrived over a socket is an operating error and a plugin MUST NOT be
//     able to take the daemon down with one string.
//
// reflect.DeepEqual reads every value type these registries hold, which is why
// each one states its emptiness and none states its equality. Declaration runs
// at init and at a plugin's Stage 1, so the cost is paid once for each path.
func (r *declarationRegistry[T]) declare(commands []string, value T) {
	r.mu.Lock()
	defer r.mu.Unlock()

	for _, command := range commands {
		command, segments := normalizeCommandSegments(command)
		if command == "" {
			continue
		}
		held, conflicts := r.record(compiledInOwner, command, segments, value)
		if !conflicts {
			continue
		}
		// The message is built with textbuf and joined over two lines, which is
		// the form checkedAlias (alias.go) uses and for the same two reasons:
		// fmt.Sprintf is a banned format primitive here
		// (ai/rules/performance.md), and the panic argument has to OPEN with the
		// "BUG:" literal. Rendering the two values is fmt.Sprint's job, since T
		// is any and a buffer cannot serialize an unknown type.
		var tb textbuf.Buffer
		tb.Str("two packages declare a different ").Str(r.name).
			Str(" for ").Quoted(command).Str(": ").
			Str(fmt.Sprint(held.value)).Str(" and ").Str(fmt.Sprint(value))
		panic("BUG: " +
			tb.String())
	}
}

// declareFor records what a caller OUTSIDE this repository states one command
// path holds, and reports a conflict rather than panicking on it.
//
// It follows declare's four cases, with three differences, and all come from
// where the value came from.
//
//   - A conflict is an ERROR. declare panics, because every in-tree caller
//     declares from init() and only a Ze defect reaches that state. This value
//     arrived over a socket, so the conflict is an operating error: the caller
//     is refused and the daemon keeps running
//     (docs/contributing/ze-go-style.md).
//   - The declaration is RECORDED under the owner, a floor included, so
//     withdraw takes back that owner's and no other's. A value equal to a
//     compiled-in one is the exception: it restates what the plugin's own
//     init() declared, so nothing is recorded and the owner's stop leaves the
//     compiled-in declaration where it was.
//   - A value equal to one another plugin of the SAME server holds is refused
//     like a different one. A path answers for one command, and one plugin
//     serves it, so the second plugin restates nothing of its own. A plugin of
//     another server in this process serves the path for its own server, so
//     its equal value is recorded beside the first (DeclarationScope).
//
// The floor rule is what makes this channel work at all: a caller's value
// replaces the empty declaration an in-tree package wrote to stop a shorter
// path being inherited, and a caller declaring nothing never replaces a value.
//
// Safe for concurrent use.
func (r *declarationRegistry[T]) declareFor(owner, command string, value T) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	command, segments := normalizeCommandSegments(command)
	if command == "" {
		var tb textbuf.Buffer
		tb.Str("an ").Str(r.name).Str(" is declared for no command path")
		return errors.New(tb.String())
	}
	if owner == compiledInOwner {
		var tb textbuf.Buffer
		tb.Quoted(command).Str(": a plugin declares the ").Str(r.name).
			Str(" under no name, so nothing could take it back when the plugin stops")
		return errors.New(tb.String())
	}
	held, conflicts := r.record(owner, command, segments, value)
	if conflicts {
		var tb textbuf.Buffer
		tb.Quoted(command).Str(" already declares the ").Str(r.name).Str(" ").
			Str(fmt.Sprint(held.value)).Str(" of ")
		writeDeclarationOwner(&tb, held.owner)
		tb.Str(", so it cannot also declare ").Str(fmt.Sprint(value))
		return errors.New(tb.String())
	}
	return nil
}

// record applies declare's four cases to one owner's declaration on one
// normalized command path. On a conflict it changes nothing and answers the
// declaration the path already holds, with true.
//
// The caller MUST hold the write lock.
func (r *declarationRegistry[T]) record(owner, command string, segments []string, value T) (ownedDeclaration[T], bool) {
	declared := r.declared[command]
	empty := r.isEmpty(value)
	if len(declared) > 0 && !empty {
		held := r.deciding(declared)
		if !r.isEmpty(held.value) {
			if !reflect.DeepEqual(held.value, value) {
				return held, true
			}
			// An equal value restates the one a compiled-in package made, the
			// plugin's own init() included. It is not recorded a second time.
			if held.owner == compiledInOwner {
				return held, false
			}
			// A compiled-in package declaring what a plugin already holds is
			// recorded beside it, so the plugin's stop leaves the package's. A
			// plugin restates its own value, and another plugin of its server
			// is refused. When no plugin of its server holds the value, a
			// plugin of another server does, and this one is recorded beside it.
			if owner != compiledInOwner {
				if holder, found := r.scopeHolder(declared, owner); found {
					return holder, holder.owner != owner
				}
			}
		}
	}

	own := slices.IndexFunc(declared, func(d ownedDeclaration[T]) bool { return d.owner == owner })
	switch {
	case own < 0:
		declared = append(declared, ownedDeclaration[T]{owner: owner, value: value})
	case empty:
		// The owner already declared on the path, and nothing never replaces
		// what it declared.
	default:
		declared[own].value = value
	}
	r.store(command, segments, declared)
	return r.deciding(declared), false
}

// scopeHolder answers the plugin of owner's server that states a value among
// one path's declarations, owner itself included, and false when none does. At
// most one can: record refuses a second.
func (r *declarationRegistry[T]) scopeHolder(declared []ownedDeclaration[T], owner string) (ownedDeclaration[T], bool) {
	for _, d := range declared {
		if d.owner == compiledInOwner {
			continue
		}
		if r.isEmpty(d.value) {
			continue
		}
		if sameDeclarationScope(d.owner, owner) {
			return d, true
		}
	}
	return ownedDeclaration[T]{}, false
}

// blocking answers the declaration that keeps owner from stating value on
// command, and false when nothing does. It is record's judgment for a caller
// that checks a whole batch before it writes any of it, with one difference: a
// value owner itself holds blocks too, because a plugin states a path once for
// each start, and its stop took the last one back.
//
// Safe for concurrent use.
func (r *declarationRegistry[T]) blocking(owner, command string, value T) (ownedDeclaration[T], bool) {
	command = normalizeCommand(command)

	r.mu.RLock()
	defer r.mu.RUnlock()

	declared := r.declared[command]
	if len(declared) == 0 {
		return ownedDeclaration[T]{}, false
	}
	held := r.deciding(declared)
	if r.isEmpty(held.value) {
		return ownedDeclaration[T]{}, false
	}
	if !reflect.DeepEqual(held.value, value) {
		return held, true
	}
	if held.owner == compiledInOwner {
		return ownedDeclaration[T]{}, false
	}
	return r.scopeHolder(declared, owner)
}

// deciding answers which of one path's declarations the path holds: the first
// that states a value, or the first floor while none does. declared MUST hold
// at least one.
func (r *declarationRegistry[T]) deciding(declared []ownedDeclaration[T]) ownedDeclaration[T] {
	for _, d := range declared {
		if !r.isEmpty(d.value) {
			return d
		}
	}
	return declared[0]
}

// store keeps one path's declarations and derives what the path holds from
// them. declared MUST hold at least one. The caller MUST hold the write lock.
func (r *declarationRegistry[T]) store(command string, segments []string, declared []ownedDeclaration[T]) {
	r.declared[command] = declared
	r.byCommand[command] = commandRegistryEntry[T]{value: r.deciding(declared).value, segments: segments}
}

// withdraw takes back everything one owner declared, and nothing any other
// owner did, so each path it declared on holds what the others state of it.
//
// A path only this owner declared on becomes undeclared again, and a command
// under it inherits from the nearest declared ancestor once more. A path that
// held an EMPTY declaration gets it back: an empty declaration is a barrier an
// in-tree package wrote, and restoring nothing in its place would let the path
// inherit a shape and a column order its answer does not have. A path another
// plugin declared on since keeps that plugin's declaration.
//
// It reports nothing. A caller tears an owner down without knowing whether that
// owner ever declared, so an owner that declared none is not an error.
//
// Safe for concurrent use.
func (r *declarationRegistry[T]) withdraw(owner string) {
	// What init() declared is no plugin's, so no plugin's stop withdraws it;
	// declareFor refuses it as an owner name.
	if owner == compiledInOwner {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	for command, declared := range r.declared {
		kept := slices.DeleteFunc(declared, func(d ownedDeclaration[T]) bool { return d.owner == owner })
		if len(kept) == len(declared) {
			continue
		}
		if len(kept) == 0 {
			delete(r.declared, command)
			delete(r.byCommand, command)
			continue
		}
		r.store(command, r.byCommand[command].segments, kept)
	}
}

// ownerOf answers which caller outside this repository declared what the command
// path holds now, or "" when none did: an in-tree declaration, or a path that
// holds nothing.
//
// Safe for concurrent use.
func (r *declarationRegistry[T]) ownerOf(command string) string {
	command = normalizeCommand(command)

	r.mu.RLock()
	defer r.mu.RUnlock()

	declared := r.declared[command]
	if len(declared) == 0 {
		return compiledInOwner
	}
	return r.deciding(declared).owner
}

// writeDeclarationOwner names, in a refusal, who holds a declaration owner
// made: the plugin, or a compiled-in command.
func writeDeclarationOwner(tb *textbuf.Buffer, owner string) {
	if owner == compiledInOwner {
		tb.Str("a compiled-in command")
		return
	}
	tb.Str("plugin ").Quoted(DeclarationOwnerPlugin(owner))
}

// reset clears every declaration AND who declared it. It shadows
// commandRegistry.reset, which knows nothing about the owners: a test that
// reset one and not the other would leave withdraw restoring a value into a
// registry that was emptied.
func (r *declarationRegistry[T]) reset() {
	r.mu.Lock()
	defer r.mu.Unlock()

	r.byCommand = make(map[string]commandRegistryEntry[T])
	r.childBoundaries = make(map[string][]string)
	r.declared = make(map[string][]ownedDeclaration[T])
}

// emptyForTest is commandRegistry.emptyForTest with the owners, which it saves
// and restores with the declarations they made, for the reason reset clears
// both.
func (r *declarationRegistry[T]) emptyForTest() (restore func()) {
	r.mu.Lock()
	defer r.mu.Unlock()

	byCommand, childBoundaries, declared := r.byCommand, r.childBoundaries, r.declared
	r.byCommand = make(map[string]commandRegistryEntry[T])
	r.childBoundaries = make(map[string][]string)
	r.declared = make(map[string][]ownedDeclaration[T])
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()

		r.byCommand, r.childBoundaries, r.declared = byCommand, childBoundaries, declared
	}
}

func normalizeCommand(command string) string {
	return strings.ToLower(textbuf.Join(strings.Fields(command), " "))
}

func normalizeCommandSegments(command string) (string, []string) {
	fields := strings.Fields(command)
	if len(fields) == 0 {
		return "", nil
	}
	for i, field := range fields {
		fields[i] = strings.ToLower(field)
	}
	return textbuf.Join(fields, " "), fields
}

// commandMatchesPrefix reports whether prefix is the command itself or an
// ancestor path of it. The word boundary stops "show rib" from matching
// "show ribbon".
func commandMatchesPrefix(command, prefix string) bool {
	if command == prefix {
		return true
	}
	if len(command) <= len(prefix) || command[len(prefix)] != ' ' {
		return false
	}
	return strings.HasPrefix(command, prefix)
}
