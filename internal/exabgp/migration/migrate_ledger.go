// Design: docs/exabgp/exabgp-migration.md -- runtime consumption ledger for ExaBGP migration
// Overview: migrate.go -- ExaBGP migration orchestration
// Related: migrate_unimplemented.go -- documented-difference notices

package migration

import (
	"slices"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// consumedNode records which children of one parsed ExaBGP *config.Tree node
// were consumed by a translator, an accepted no-op, or a documented-difference
// notice.
type consumedNode struct {
	all        bool
	values     map[string]bool
	containers map[string]bool
	lists      map[string]map[string]bool
}

// consumptionLedger tracks every parsed ExaBGP config node visited during
// MigrateFromExaBGPWithOptions so untranslated leaves, multi-values,
// containers, and list entries are refused with their path, reason, and fix.
//
// NOT safe for concurrent use: one ledger is created per migration call.
type consumptionLedger struct {
	nodes map[*config.Tree]*consumedNode
}

// newConsumptionLedger creates an empty runtime consumption ledger.
func newConsumptionLedger() *consumptionLedger {
	return &consumptionLedger{
		nodes: make(map[*config.Tree]*consumedNode),
	}
}

func (l *consumptionLedger) entry(t *config.Tree) *consumedNode {
	node := l.nodes[t]
	if node == nil {
		node = &consumedNode{}
		l.nodes[t] = node
	}
	return node
}

// markValue records that leaf or multi-value key on t was consumed.
func (l *consumptionLedger) markValue(t *config.Tree, key string) {
	if l == nil {
		return
	}
	if t == nil {
		return
	}
	node := l.entry(t)
	if node.values == nil {
		node.values = make(map[string]bool)
	}
	node.values[key] = true
}

// markAllValues records that every leaf and multi-value key directly on t was
// consumed (used for freeform blocks whose every statement is translated).
func (l *consumptionLedger) markAllValues(t *config.Tree) {
	if l == nil {
		return
	}
	if t == nil {
		return
	}
	for _, key := range t.Values() {
		l.markValue(t, key)
	}
	for _, key := range t.MultiValueNames() {
		l.markValue(t, key)
	}
}

// markContainer records that child container name on t was visited. Child nodes
// inside that container are still checked individually unless markSubtree is
// also called on the child.
func (l *consumptionLedger) markContainer(t *config.Tree, name string) {
	if l == nil {
		return
	}
	if t == nil {
		return
	}
	node := l.entry(t)
	if node.containers == nil {
		node.containers = make(map[string]bool)
	}
	node.containers[name] = true
}

// markSubtree records that t and every descendant under t were consumed (for
// documented-difference blocks, warned-and-dropped routes, or already-audited
// inherited trees).
func (l *consumptionLedger) markSubtree(t *config.Tree) {
	if l == nil {
		return
	}
	if t == nil {
		return
	}
	l.entry(t).all = true
}

// markContainerSubtree records that container name on t and its entire subtree
// were consumed.
func (l *consumptionLedger) markContainerSubtree(t *config.Tree, name string) {
	if l == nil {
		return
	}
	if t == nil {
		return
	}
	l.markContainer(t, name)
	if child := t.GetContainer(name); child != nil {
		l.markSubtree(child)
	}
}

// markListEntry records that list entry (listName, storageKey) on t was
// visited. Descendants of the entry are still checked unless markSubtree is
// called on the entry's value.
func (l *consumptionLedger) markListEntry(t *config.Tree, listName, storageKey string) {
	if l == nil {
		return
	}
	if t == nil {
		return
	}
	node := l.entry(t)
	if node.lists == nil {
		node.lists = make(map[string]map[string]bool)
	}
	if node.lists[listName] == nil {
		node.lists[listName] = make(map[string]bool)
	}
	node.lists[listName][storageKey] = true
}

func (l *consumptionLedger) isAllConsumed(t *config.Tree) bool {
	if l == nil {
		return true
	}
	node := l.nodes[t]
	if node == nil {
		return false
	}
	return node.all
}

func (l *consumptionLedger) isValueConsumed(t *config.Tree, key string) bool {
	node := l.nodes[t]
	if node == nil {
		return false
	}
	if node.all {
		return true
	}
	return node.values[key]
}

func (l *consumptionLedger) isContainerVisited(t *config.Tree, name string) bool {
	node := l.nodes[t]
	if node == nil {
		return false
	}
	if node.all {
		return true
	}
	return node.containers[name]
}

func (l *consumptionLedger) isListEntryVisited(t *config.Tree, listName, storageKey string) bool {
	node := l.nodes[t]
	if node == nil {
		return false
	}
	if node.all {
		return true
	}
	return node.lists[listName][storageKey]
}

// check walks t and returns an operator error for the first node that was not
// marked consumed during migration. Recursion is bounded by the finite depth of
// the parsed ExaBGP configuration tree (no cycles exist in *config.Tree).
func (l *consumptionLedger) check(t *config.Tree, prefix string) error {
	if l == nil {
		return nil
	}
	if t == nil {
		return nil
	}
	if l.isAllConsumed(t) {
		return nil
	}

	values := t.Values()
	slices.Sort(values)
	for _, key := range values {
		if !l.isValueConsumed(t, key) {
			return untranslatedNodeError(appendLedgerPath(prefix, key))
		}
	}

	multiNames := t.MultiValueNames()
	slices.Sort(multiNames)
	for _, key := range multiNames {
		if !l.isValueConsumed(t, key) {
			return untranslatedNodeError(appendLedgerPath(prefix, key))
		}
	}

	for _, name := range t.ContainerNames() {
		childPath := appendLedgerPath(prefix, name)
		if !l.isContainerVisited(t, name) {
			return untranslatedNodeError(childPath)
		}
		if err := l.check(t.GetContainer(name), childPath); err != nil {
			return err
		}
	}

	for _, listName := range t.ListNames() {
		for _, entry := range t.GetListOrdered(listName) {
			writtenKey := t.ListEntryKey(listName, entry.Key)
			var seg textbuf.Buffer
			seg.Str(listName)
			if writtenKey != "" {
				seg.Byte(' ').Str(writtenKey)
			}
			entryPath := appendLedgerPath(prefix, seg.String())
			if !l.isListEntryVisited(t, listName, entry.Key) {
				return untranslatedNodeError(entryPath)
			}
			if err := l.check(entry.Value, entryPath); err != nil {
				return err
			}
		}
	}

	return nil
}

func appendLedgerPath(prefix, segment string) string {
	if prefix == "" {
		return segment
	}
	var tb textbuf.Buffer
	return tb.Str(prefix).Str(" > ").Str(segment).String()
}

// untranslatedNodeError formats the operator-facing refusal for an ExaBGP
// configuration node that no migration translator consumed.
func untranslatedNodeError(path string) error {
	var what, fix textbuf.Buffer
	what.Str("ExaBGP config node ").Byte('"').Str(path).Str(`" cannot be migrated`)
	fix.Str("remove or replace ").Byte('"').Str(path).
		Str(`" in the ExaBGP configuration (or configure the equivalent Ze setting after migration) and run `).
		Str("`ze exabgp migrate` again; see docs/exabgp/exabgp-migration.md")
	return opererr.New(
		what.String(),
		"`ze exabgp migrate` has no translator for this ExaBGP setting and refuses to drop it silently",
		fix.String(),
	)
}
