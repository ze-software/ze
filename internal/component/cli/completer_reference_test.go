// Design: docs/guide/config-editor.md -- a reference leaf completes the
// entries the candidate tree configures.

package cli

import (
	"maps"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/yang"
	"github.com/ze-software/ze/internal/component/config/yang/compiler"
)

// referenceProbeModule declares a leafref inside a multi-key list entry, one
// that climbs out of the entry, and a ze:reference leaf, so the test reads
// every shape of reference completion without depending on the shipped model.
const referenceProbeModule = `module ze-test-reference-conf {
    namespace "urn:ze:test-reference:conf";
    prefix trf;
    import ze-extensions { prefix ze; }

    revision 2026-01-01 { description "Probe module for reference completion."; }

    container test-reference {
        list pool {
            key name;
            leaf name { type string; }
            leaf fallback { type leafref { path "../../pool/name"; } }
        }
        list site {
            key "region name";
            leaf region { type string; }
            leaf name { type string; }
            list slot { key id; leaf id { type string; } }
            leaf primary { type leafref { path "../slot/id"; } }
            leaf pool { type leafref { path "../../pool/name"; } }
            leaf tint { type string; ze:reference "cli-probe-tint"; }
        }
        list feed { key source; leaf source { type string; ze:reference "cli-probe-tint"; } }
        list binding { key pool; leaf pool { type leafref { path "../../pool/name"; } } }
        leaf pool-label { type string; ze:reference "cli-probe-pool"; }
    }
}`

// tintAsked records the data paths the cli-probe-tint source was asked at.
var (
	tintMu    sync.Mutex
	tintAsked [][]string
)

func init() {
	yang.RegisterReferenceSource("cli-probe-tint", func(_ map[string]any, at []string) yang.ReferenceAnswer {
		tintMu.Lock()
		tintAsked = append(tintAsked, slices.Clone(at))
		tintMu.Unlock()
		return yang.ReferenceAnswer{Names: []string{"teal", "amber"}}
	})
	// cli-probe-pool names the pool entries by their map keys, as a shipped
	// source (the bfd profiles, the policy filters) names its entries.
	yang.RegisterReferenceSource("cli-probe-pool", func(root map[string]any, _ []string) yang.ReferenceAnswer {
		probe, _ := root["test-reference"].(map[string]any)
		pools, _ := probe["pool"].(map[string]any)
		return yang.ReferenceAnswer{Names: slices.Sorted(maps.Keys(pools))}
	})
}

// referenceCompleter builds a Completer over the shipped model plus the probe
// module above.
func referenceCompleter(t *testing.T) *Completer {
	t.Helper()
	loader := compiler.NewLoader()
	require.NoError(t, loader.AddModuleSources(yang.RegisteredCompiledModules()...))
	require.NoError(t, loader.AddModuleFromText("ze-test-reference-conf", referenceProbeModule))
	resolved, err := loader.Resolve()
	require.NoError(t, err)
	return &Completer{schema: resolved}
}

// referenceTree configures pools p1 and p2, site eu/a with slots s1 and s2,
// and site eu/b with slot s9.
func referenceTree() *config.Tree {
	root := config.NewTree()
	probe := config.NewTree()
	for _, name := range []string{"p1", "p2"} {
		probe.AddListEntry("pool", name, config.NewTree())
	}
	for address, slots := range map[string][]string{"eu name a": {"s1", "s2"}, "eu name b": {"s9"}} {
		site := config.NewTree()
		for _, slot := range slots {
			site.AddListEntry("slot", slot, config.NewTree())
		}
		probe.AddListEntry("site", address, site)
	}
	root.SetContainer("test-reference", probe)
	return root
}

// TestCompleterReferenceValues checks that a reference leaf completes the
// entries this call's tree configures. Method: the probe module over
// referenceTree, completing each reference leaf from the root and from a
// context inside the multi-key entry.
//
// VALIDATES: completion.valueCompletions offers ReferenceInstances' answer,
// filtered by prefix, for a leafref within and out of a list entry and for a
// ze:reference source, which receives the leaf's data path.
// PREVENTS: a reference leaf completing only its type hint, and a sibling
// entry's instances leaking into another entry's completion.
func TestCompleterReferenceValues(t *testing.T) {
	c := referenceCompleter(t)
	tree := referenceTree()

	assert.Equal(t, []string{"s1", "s2"}, completionTexts(c.Complete(tree, "set test-reference site eu name a primary ", nil)))
	assert.Equal(t, []string{"s2"}, completionTexts(c.Complete(tree, "set test-reference site eu name a primary s2", nil)))
	assert.Equal(t, []string{"s9"}, completionTexts(c.Complete(tree, "set test-reference site eu name b primary ", nil)))
	assert.Equal(t, []string{"s1", "s2"}, completionTexts(c.Complete(tree, "set primary ", []string{"test-reference", "site", "eu", "name", "a"})))
	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference site eu name a pool ", nil)))
	assert.Equal(t, []string{"amber", "teal"}, completionTexts(c.Complete(tree, "set test-reference site eu name a tint ", nil)))

	tintMu.Lock()
	asked := slices.Clone(tintAsked)
	tintMu.Unlock()
	assert.Contains(t, asked, []string{"test-reference", "site", "eu name a", "tint"})
}

// TestCompleterReferenceListKeys checks that a list whose key leaf is a
// reference completes, before the entry exists, the names commit accepts for
// that key. Method: the probe module over referenceTree, completing a new key
// of a list keyed by a ze:reference leaf (feed) and of one keyed by a leafref
// (binding), with a prefix so the wildcard row stays out of the answer.
//
// VALIDATES: completion.listKeyCompletions offers referenceKeyVocabulary's
// names, filtered by prefix and less the keys the tree already holds.
// PREVENTS: a delegated-prefix source, or any reference-keyed list, offering
// only the new-key hint where the referenced names are known.
// Break: drop the referenceKeyVocabulary append in listKeyCompletions; every
// assertion below then reads no completion and goes red.
func TestCompleterReferenceListKeys(t *testing.T) {
	c := referenceCompleter(t)
	tree := referenceTree()

	assert.Equal(t, []string{"teal"}, completionTexts(c.Complete(tree, "set test-reference feed t", nil)))
	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference binding p", nil)))

	probe := tree.GetContainer("test-reference")
	require.NotNil(t, probe)
	probe.AddListEntry("feed", "amber", config.NewTree())
	assert.Equal(t, []string{"amber"}, completionTexts(c.Complete(tree, "set test-reference feed a", nil)),
		"a configured key is offered once, as the existing entry")
}

// TestCompleterReferenceNoInstances checks that a leafref with nothing to
// name, in a call with no tree, falls back to its type hint.
//
// VALIDATES: an empty reference answer reaches the type hint.
// PREVENTS: an empty completion list, which tells the operator nothing.
func TestCompleterReferenceNoInstances(t *testing.T) {
	c := referenceCompleter(t)
	got := completionTexts(c.Complete(nil, "set test-reference site eu name a primary ", nil))
	require.Len(t, got, 1)
	assert.True(t, strings.HasPrefix(got[0], "<"), "want the type hint, got %v", got)
}

// deactivatedPoolTree configures pool p1 twice, deactivated and then active,
// so the candidate stores the active one under the generated key "p1#1"; pool
// p3 only deactivated; pool p2 active; and site eu/a.
func deactivatedPoolTree() *config.Tree {
	probe := config.NewTree()
	retired := config.NewTree()
	retired.SetInactive(true)
	probe.AddListEntry("pool", "p1", retired)
	probe.AddListEntry("pool", "p1", config.NewTree())
	only := config.NewTree()
	only.SetInactive(true)
	probe.AddListEntry("pool", "p3", only)
	probe.AddListEntry("pool", "p2", config.NewTree())
	probe.AddListEntry("site", "eu name a", config.NewTree())
	root := config.NewTree()
	root.SetContainer("test-reference", probe)
	return root
}

// TestCompleterReferenceActiveConfiguration checks that a reference leaf
// completes the names commit accepts, which it judges against the active
// configuration. Method: the probe module over deactivatedPoolTree,
// completing a leafref value, a leafref list key and a ze:reference source
// that reads map keys.
//
// VALIDATES: completion.data lowers the candidate with its deactivated entries
// pruned, so the active p1 written beside a deactivated p1 is offered as "p1",
// and p3, held only by a deactivated entry, is not offered.
// PREVENTS: Tab offering "p1#1", the generated key the candidate stores the
// repeat under, which no operator wrote; and Tab offering p3, which commit
// refuses as naming no configured pool.
// Break: lower c.tree.ToPluginMap() in data with no PruneInactive; every
// assertion then reads p1, p1#1, p2 and p3, and goes red.
func TestCompleterReferenceActiveConfiguration(t *testing.T) {
	c := referenceCompleter(t)
	tree := deactivatedPoolTree()

	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference site eu name a pool ", nil)))
	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference binding p", nil)))
	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference pool-label ", nil)))

	probe := tree.GetContainer("test-reference")
	require.NotNil(t, probe)
	assert.Len(t, probe.GetList("pool"), 4, "completion prunes a clone and leaves the candidate whole")
}

// deactivatedSiteTree configures pools p1 and p2, pool p3 only deactivated,
// site eu/a deactivated with slot s1 and a deactivated slot s2, and site eu/b
// with slot s9.
func deactivatedSiteTree() *config.Tree {
	probe := config.NewTree()
	probe.AddListEntry("pool", "p1", config.NewTree())
	probe.AddListEntry("pool", "p2", config.NewTree())
	retired := config.NewTree()
	retired.SetInactive(true)
	probe.AddListEntry("pool", "p3", retired)
	site := config.NewTree()
	site.SetInactive(true)
	site.AddListEntry("slot", "s1", config.NewTree())
	spare := config.NewTree()
	spare.SetInactive(true)
	site.AddListEntry("slot", "s2", spare)
	probe.AddListEntry("site", "eu name a", site)
	other := config.NewTree()
	other.AddListEntry("slot", "s9", config.NewTree())
	probe.AddListEntry("site", "eu name b", other)
	root := config.NewTree()
	root.SetContainer("test-reference", probe)
	return root
}

// TestCompleterReferenceInsideDeactivatedBlock checks that Tab inside a
// deactivated block offers the names its references resolve to once the block
// is active again. Method: the probe module over deactivatedSiteTree,
// completing a relative leafref (../slot/id) in the deactivated site, typed in
// full and from a context path, and a leafref out of it.
//
// VALIDATES: completion.data keeps the blocks enclosing the leaf, made active,
// in the configuration it prunes, so the deactivated site's own slot s1 is
// offered, while its deactivated slot s2, site eu/b's slot s9 and pool p3,
// held only by a deactivated entry elsewhere, are not.
// PREVENTS: Tab inside a deactivated block showing only the type hint because
// pruning removed the block the cursor is in.
// Break: drop the activateLeafBlocks call in data; the deactivated site is then
// pruned, the two primary completions read the type hint, and go red.
func TestCompleterReferenceInsideDeactivatedBlock(t *testing.T) {
	c := referenceCompleter(t)
	tree := deactivatedSiteTree()

	assert.Equal(t, []string{"s1"}, completionTexts(c.Complete(tree, "set test-reference site eu name a primary ", nil)))
	assert.Equal(t, []string{"s1"}, completionTexts(c.Complete(tree, "set primary ", []string{"test-reference", "site", "eu", "name", "a"})))
	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference site eu name a pool ", nil)))

	site := tree.GetContainer("test-reference").GetList("site")["eu name a"]
	require.NotNil(t, site)
	assert.True(t, site.IsInactive(), "completion activates a clone and leaves the candidate's block deactivated")
}

// deactivatedRepeatSiteTree configures site eu/a twice, deactivated with slot
// s1 and then active with slots s5 and s6, so the candidate stores the active
// one under the generated key "eu name a#1".
func deactivatedRepeatSiteTree() *config.Tree {
	probe := config.NewTree()
	retired := config.NewTree()
	retired.SetInactive(true)
	retired.AddListEntry("slot", "s1", config.NewTree())
	probe.AddListEntry("site", "eu name a", retired)
	current := config.NewTree()
	current.AddListEntry("slot", "s5", config.NewTree())
	current.AddListEntry("slot", "s6", config.NewTree())
	probe.AddListEntry("site", "eu name a", current)
	root := config.NewTree()
	root.SetContainer("test-reference", probe)
	return root
}

// TestCompleterReferenceInsideRepeat checks that a relative reference typed
// inside either of two entries written under one key completes from that
// entry. Method: the probe module over deactivatedRepeatSiteTree, completing
// ../slot/id in the active repeat, addressed by its generated key, and in the
// deactivated original, addressed by the key as written.
//
// VALIDATES: completion.data rewrites the leaf's data path to the key pruning
// stores the active repeat under, and keeps the deactivated original, active,
// when the cursor is in it.
// PREVENTS: Tab in the repeat (`site eu name a#1`) showing only the type hint
// because pruning re-keyed the repeat to "eu name a"; and Tab in the
// deactivated original offering the repeat's slots s5 and s6.
// Break: drop the re-addressing loop in data; the first assertion then reads
// the type hint, the tint source is asked at "eu name a#1", and both go red.
// Dropping the activateLeafBlocks call turns the second red, reading s5 and
// s6.
func TestCompleterReferenceInsideRepeat(t *testing.T) {
	c := referenceCompleter(t)
	tree := deactivatedRepeatSiteTree()

	assert.Equal(t, []string{"s5", "s6"}, completionTexts(c.Complete(tree, "set test-reference site eu name a#1 primary ", nil)))
	assert.Equal(t, []string{"s1"}, completionTexts(c.Complete(tree, "set test-reference site eu name a primary ", nil)))

	// A ze:reference source is asked at the re-addressed path too: the data
	// path it receives must reach the entry in the root it is handed.
	tintMu.Lock()
	before := len(tintAsked)
	tintMu.Unlock()
	assert.Equal(t, []string{"amber", "teal"}, completionTexts(c.Complete(tree, "set test-reference site eu name a#1 tint ", nil)))
	tintMu.Lock()
	asked := slices.Clone(tintAsked[before:])
	tintMu.Unlock()
	require.NotEmpty(t, asked)
	for _, at := range asked {
		assert.Equal(t, []string{"test-reference", "site", "eu name a", "tint"}, at)
	}

	sites := tree.GetContainer("test-reference").GetList("site")
	require.Len(t, sites, 2, "completion prunes a clone and leaves the candidate whole")
	assert.True(t, sites["eu name a"].IsInactive())
	assert.False(t, sites["eu name a#1"].IsInactive())
}

// TestCompleterReferenceRepeatOwnsItsKey checks that Tab inside a deactivated
// entry beside an active one written under the same key never offers the
// generated key the candidate stores the active one under. Method: the probe
// module over deactivatedPoolTree, completing the pool leafref fallback, which
// reads the pool list's own keys, inside each pool entry.
//
// VALIDATES: yieldRepeats deactivates, in the view, the active p1 beside the
// deactivated p1 the cursor is in, so the view holds one p1, stored under the
// key as written; and the cursor's own deactivated entry p3 is offered from
// inside itself, as the configuration in which it is active holds it.
// PREVENTS: Tab offering "p1#1", a name no operator wrote, from inside the
// deactivated p1.
// Break: drop the yieldRepeats call in activateLeafBlocks; the first assertion
// then reads p1, p1#1 and p2, and goes red.
func TestCompleterReferenceRepeatOwnsItsKey(t *testing.T) {
	c := referenceCompleter(t)
	tree := deactivatedPoolTree()

	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference pool p1 fallback ", nil)))
	assert.Equal(t, []string{"p1", "p2"}, completionTexts(c.Complete(tree, "set test-reference pool p1#1 fallback ", nil)))
	assert.Equal(t, []string{"p1", "p2", "p3"}, completionTexts(c.Complete(tree, "set test-reference pool p3 fallback ", nil)))

	pools := tree.GetContainer("test-reference").GetList("pool")
	require.Len(t, pools, 4, "completion prunes a clone and leaves the candidate whole")
	assert.True(t, pools["p1"].IsInactive())
	assert.False(t, pools["p1#1"].IsInactive())
}
