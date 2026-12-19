// Design: docs/architecture/bgp/filter-irr.md -- which AS-SET each session enforces under each reference
// Related: config.go -- reads the chains and the session settings the policies come from
// Related: dataset.go -- the stored list behind a dataset reference
// Related: snapshot.go -- the policies and lists as the evaluator reads them

package filter_irr

import (
	"cmp"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/resolve/irr/store"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// filterDefault is the filter a chain entry naming the plugin alone runs:
	// `bgp-filter-irr` and `bgp-filter-irr:default` are one reference.
	filterDefault = "default"

	// dynamicNamePrefix starts the name of every member of a listen range, and
	// of no configured peer (bgp/config validatePeerName refuses it).
	dynamicNamePrefix = "dyn-"

	chainImport = "import"
)

// datasetRef names the list a policy enforces, and is the key of the filter's
// per-list state: either an AS-SET in the one spelling every store key uses
// (store.ASSetName), or an AS number whose set PeeringDB chooses through the
// irr plugin's binding. Exactly one member is set.
type datasetRef struct {
	asSet string
	asn   uint32
}

// setRef is the reference of an AS-SET as the operator spelled it. A name the
// store cannot key keeps its own spelling, and its state says why it enforces
// no list (datasetState.keyErr).
func setRef(configured string) datasetRef {
	name, err := store.ASSetName(configured)
	if err != nil {
		return datasetRef{asSet: configured}
	}
	return datasetRef{asSet: name}
}

// compareRefs orders references: AS numbers first, then sets by name.
func compareRefs(a, b datasetRef) int {
	return cmp.Or(strings.Compare(a.asSet, b.asSet), cmp.Compare(a.asn, b.asn))
}

// String names the reference for a log line or an error.
func (ref datasetRef) String() string {
	if ref.asSet != "" {
		return ref.asSet
	}
	return asNumberName(ref.asn)
}

// asNumberName is AS<asn>, the set the irr plugin queries for an AS number
// that has no registered AS-SET.
func asNumberName(number uint32) string {
	return "AS" + textbuf.StringUint32(number)
}

// selection is how the AS-SET of a policy was chosen.
type selection uint8

const (
	selectionUnspecified selection = iota
	// selectionPeer and selectionGroup: `session irr as-set` of the peer, else
	// of its group.
	selectionPeer
	selectionGroup
	// selectionDiscovered: the set bound to the session's AS number.
	selectionDiscovered
	// selectionFilter: the reference itself names the set.
	selectionFilter
	// selectionOptedOut: `session irr enable disable` under the bare form. No
	// list stands behind the policy, and it accepts every route unjudged.
	selectionOptedOut
)

// irrPolicy is what one session, or every member of one listen range, enforces
// under one reference of its import chains. It is comparable: sessions with
// equal policies share one row of `show bgp irr`.
type irrPolicy struct {
	// reference is the filter name the engine asks for, the AS-SET in its key
	// spelling: filterDefault or AS-TEST. Empty for a peer that states an
	// as-set and names no IRR filter: its list is fetched for
	// `show bgp irr check` and judges no route.
	reference string
	selected  selection
	// asSet is the set enforced. Empty for selectionDiscovered, where the
	// session's AS number decides, and for selectionOptedOut.
	asSet string
}

// enforced reports whether a chain runs the policy.
func (p irrPolicy) enforced() bool { return p.reference != "" }

// optedOut reports whether the policy accepts everything and has no list.
func (p irrPolicy) optedOut() bool { return p.selected == selectionOptedOut }

// dataset names the list the policy enforces on a session whose AS number is
// asn. The caller MUST have ruled out an opted-out policy, which has none.
func (p irrPolicy) dataset(asn uint32) datasetRef {
	if p.selected == selectionDiscovered {
		return datasetRef{asn: asn}
	}
	return datasetRef{asSet: p.asSet}
}

// written is the reference as the operator writes it in a chain, and `none`
// for a policy no chain runs.
func (p irrPolicy) written() string {
	switch p.reference {
	case "":
		return busKeywordNone
	case filterDefault:
		return pluginName
	default:
		return pluginName + ":" + p.reference
	}
}

// irrSettings is the effective `session irr` block of a session or a listen
// range: the peer's values before the group's.
type irrSettings struct {
	asSet     string
	asSetFrom selection // selectionPeer or selectionGroup; meaningful with asSet
	disabled  bool
}

// policies resolves the references of one session's import chains, in chain
// order: the resolution table of the design page.
func (s irrSettings) policies(references []string) []irrPolicy {
	policies := make([]irrPolicy, 0, max(len(references), 1))
	for _, reference := range references {
		policy := irrPolicy{reference: reference}
		switch {
		case reference != filterDefault:
			// The reference names its set. Neither the session's own set nor its
			// opt-out reaches it, and that set is not fetched for it.
			policy.selected, policy.asSet = selectionFilter, reference
		case s.disabled:
			policy.selected = selectionOptedOut
		case s.asSet == "":
			policy.selected = selectionDiscovered
		default:
			policy.selected, policy.asSet = s.asSetFrom, setRef(s.asSet).asSet
		}
		policies = append(policies, policy)
	}
	if len(references) > 0 {
		return policies
	}
	if s.asSet == "" {
		return nil
	}
	if s.disabled {
		return nil
	}
	return append(policies, irrPolicy{selected: s.asSetFrom, asSet: setRef(s.asSet).asSet})
}

// referenceOf answers the filter name of a chain entry that names this plugin,
// its AS-SET in the key spelling, or refuses a name the filter does not serve.
func referenceOf(entry string) (string, error) {
	_, filter, qualified := strings.Cut(entry, ":")
	// refuse-by-default: guards importReferences -- an entry with no filter name is the plugin named alone, which runs its filter named default
	if !qualified {
		return filterDefault, nil
	}
	if filter == filterDefault {
		return filterDefault, nil
	}
	return store.ReferenceASSet(filter)
}

// chainEntries answers the entries of one level's chain that name this plugin,
// alone or with a filter, as the operator wrote them. The level is the bgp
// root, a group or a peer. A deactivated member is not delivered.
func chainEntries(level map[string]any, direction string) []string {
	filters, ok := level["filter"].(map[string]any)
	// refuse-by-default: guards importReferences -- a level that states no filter block adds no entry to the chain
	if !ok {
		return nil
	}
	policy, ok := filters[direction].(map[string]any)
	// refuse-by-default: guards importReferences -- a level that states no chain in this direction adds no entry to it
	if !ok {
		return nil
	}
	var entries []string
	for _, entry := range configvalue.LeafList(policy["filters"]) {
		if plugin, _, _ := strings.Cut(entry, ":"); plugin == pluginName {
			entries = append(entries, entry)
		}
	}
	return entries
}

// importReferences answers the distinct references of a session's import
// chains. Chains add up, the outer level first, as the engine joins them
// (bgp/config PeersFromTree, policy.ConcatChains): the caller MUST pass the
// levels in the order bgp root, group, peer.
func importReferences(levels ...map[string]any) []string {
	var references []string
	for _, level := range levels {
		for _, entry := range chainEntries(level, chainImport) {
			reference, err := referenceOf(entry)
			if err != nil {
				// The config verifier refuses the entry (refuseBadReferences), so no
				// accepted config holds one. Were one to run, no policy would have its
				// name and it would reject every route.
				continue
			}
			if !slices.Contains(references, reference) {
				references = append(references, reference)
			}
		}
	}
	return references
}
