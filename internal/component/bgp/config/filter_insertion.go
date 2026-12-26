// Design: docs/architecture/core-design.md -- Policy Filter Chain, auto-inserted members
// Related: peers.go -- prependDefaultFilters, the operator-config prepend this generalises

package bgpconfig

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/policyview"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

func normalizeFilterInstance(instance string) string {
	var wire *string
	if instance != "" {
		wire = &instance
	}
	scope, err := networkinstance.ScopeFromWire(wire)
	if err != nil {
		panic("BUG: networkinstance.ScopeFromWire failed for checked instance: " + err.Error())
	}
	if scope.IsDefault() {
		return ""
	}
	return scope.Name()
}

// PeersForInstanceFromConfigTree builds PeerSettings (including per-VRF
// FilterInsertions and any-peer scoping) for one network instance's BGP tree:
// top-level `bgp` when networkInstance is "" or "default", or
// `network > instance <vrf> > bgp` for a named VRF.
func PeersForInstanceFromConfigTree(tree *config.Tree, networkInstance string) ([]*reactor.PeerSettings, error) {
	var pending pendingExternalCollector
	peers, err := buildPeerPopulationsForInstance(tree, networkInstance, &pending)
	if err != nil {
		return nil, err
	}
	pending.commit()
	return peers, nil
}

// PeersByInstanceFromConfigTree builds PeerSettings independently for every
// configured BGP tree in tree: top-level `bgp` (stored under key "") and each
// `network > instance <vrf> > bgp` (stored under key "<vrf>"). Each VRF tree
// evaluates FilterInsertions and scope any-peer strictly within its own peers
// and groups, and includes only external endpoint insertions active in that VRF.
func PeersByInstanceFromConfigTree(tree *config.Tree) (map[string][]*reactor.PeerSettings, error) {
	if tree == nil {
		return map[string][]*reactor.PeerSettings{}, nil
	}
	result := make(map[string][]*reactor.PeerSettings)
	var pending pendingExternalCollector
	if tree.GetContainer(configRootBGP) != nil {
		peers, err := buildPeerPopulationsForInstance(tree.Clone(), "", &pending)
		if err != nil {
			return nil, err
		}
		result[""] = peers
	}
	if netContainer := tree.GetContainer(networkinstance.ConfigRoot); netContainer != nil {
		for _, entry := range netContainer.GetListOrdered(networkinstance.InstanceListKey) {
			if entry.Value == nil {
				continue
			}
			if entry.Value.GetContainer(configRootBGP) == nil {
				continue
			}
			peers, err := buildPeerPopulationsForInstance(tree, entry.Key, &pending)
			if err != nil {
				return nil, err
			}
			result[entry.Key] = peers
		}
	}
	pending.commit()
	return result, nil
}

func buildPeerPopulationsForInstance(tree *config.Tree, networkInstance string,
	collector *pendingExternalCollector,
) ([]*reactor.PeerSettings, error) {
	if tree == nil {
		return nil, nil
	}
	inst := normalizeFilterInstance(networkInstance)
	if inst == "" {
		peers, _, _, err := buildPeerPopulationsCollectedInInstance(tree, "", collector)
		return peers, err
	}
	scoped := scopedBGPTreeForInstance(tree, inst)
	if scoped == nil {
		return nil, nil
	}
	peers, _, _, err := buildPeerPopulationsCollectedInInstance(scoped, inst, collector)
	return peers, err
}

func scopedBGPTreeForInstance(tree *config.Tree, instance string) *config.Tree {
	netContainer := tree.GetContainer(networkinstance.ConfigRoot)
	if netContainer == nil {
		return nil
	}
	var vrfBGP *config.Tree
	for _, entry := range netContainer.GetListOrdered(networkinstance.InstanceListKey) {
		if entry.Key == instance && entry.Value != nil {
			vrfBGP = entry.Value.GetContainer(configRootBGP)
			break
		}
	}
	if vrfBGP == nil {
		return nil
	}
	scoped := config.NewTree()
	scoped.SetContainer(configRootBGP, vrfBGP.Clone())
	if policyTree := tree.GetContainer(policy.RootName); policyTree != nil {
		scoped.SetContainer(policy.RootName, policyTree.Clone())
	}
	if busTree := tree.GetContainer(configBlockBus); busTree != nil {
		scoped.SetContainer(configBlockBus, busTree.Clone())
	}
	return scoped
}

// insertDeclaredFiltersInInstance inserts declared filter members for one
// network instance's BGP tree ("" or "default" = default, or a named VRF).
// It reads only the declarations active for that instance and that VRF's
// resolved config: no plugin, feature or path is named here (D-5a), and
// `scope any-peer` is evaluated strictly across peers and groups within this
// VRF tree so one VRF never triggers an insertion in another.
//
// It MUST run after the chains are canonical, so an operator's reference and
// the inserted one compare in one form, and before the chains compile. It
// answers, per dynamic group template, the members it inserted under a
// session condition, for compileLibraryChains to judge per member peer.
func insertDeclaredFiltersInInstance(networkInstance string, bgpTree map[string]any, peers []*reactor.PeerSettings,
	groups []*reactor.DynamicGroupConfig, reg *policy.Registry, collector *pendingExternalCollector,
) (map[*reactor.PeerSettings]sessionMembers, error) {
	inst := normalizeFilterInstance(networkInstance)
	insertions, err := declaredInsertionsForInstance(inst)
	if err != nil {
		return nil, err
	}
	// No plugin declared an insertion, so no template carries a member under
	// a session condition: the answer is an empty map, never a nil one a
	// caller could not tell from a failure.
	if len(insertions) == 0 {
		return map[*reactor.PeerSettings]sessionMembers{}, nil
	}
	peerMap, _ := bgpTree["peer"].(map[string]any)
	anyPeer := anyPeerHoldsInInstance(inst, insertions, peers, peerMap, groups)
	for _, ps := range peers {
		resolved, _ := peerMap[ps.Name].(map[string]any)
		if _, err := insertForPeerInInstance(inst, ps, resolved, insertions, anyPeer, reg, collector); err != nil {
			return nil, err
		}
	}
	// A dynamic group's members are built from its template, so the template
	// is the resolved config its condition is judged against.
	conditional := make(map[*reactor.PeerSettings]sessionMembers, len(groups))
	for _, dg := range groups {
		members, err := insertForPeerInInstance(inst, dg.Settings, dg.Template, insertions, anyPeer, reg, collector)
		if err != nil {
			return nil, err
		}
		conditional[dg.Settings] = members
	}
	return conditional, nil
}

// anyPeerHoldsInInstance answers, per insertion, the triggering config path of
// the first static peer or dynamic group template within networkInstance's BGP
// tree whose config satisfies a `scope any-peer` insertion (rpc.FilterScopeAnyPeer,
// spec-filter-wire-6-stage-filters D-5), or "" when no peer in that VRF
// satisfies it: a source-keyed procedure acts on the routes a peer meeting it
// sent, which every other peer's export list in the same VRF carries. The Stage 1
// judge refuses any-peer beside a session condition, so the config condition is
// the only one read.
func anyPeerHoldsInInstance(networkInstance string, insertions []rpc.FilterInsertion, peers []*reactor.PeerSettings,
	peerMap map[string]any, groups []*reactor.DynamicGroupConfig,
) []string {
	triggers := make([]string, len(insertions))
	for i := range insertions {
		ins := &insertions[i]
		if ins.Scope != rpc.FilterScopeAnyPeer {
			continue
		}
		for _, ps := range peers {
			resolved, _ := peerMap[ps.Name].(map[string]any)
			if insertionConditionHolds(resolved, ins.Config, ins.Values) {
				triggers[i] = insertionConfigTriggerInInstance(networkInstance, ps, ins)
				break
			}
		}
		if triggers[i] != "" {
			continue
		}
		for _, dg := range groups {
			if insertionConditionHolds(dg.Template, ins.Config, ins.Values) {
				triggers[i] = insertionConfigTriggerInInstance(networkInstance, dg.Settings, ins)
				break
			}
		}
	}
	return triggers
}

// sessionMembers are the members a dynamic template carries under a session
// condition, per list.
type sessionMembers struct {
	imports []sessionMember
	exports []sessionMember
}

// declaredInsertions collects every compiled-in registration's insertions,
// each judged by the same rules as at Stage 1, and those a third-party
// plugin declared at Stage 1 (registry.RuntimeFilterInsertions, already
// judged there), sorted by priority then reference so the order never
// depends on registration order. The daemon loads its config before any
// plugin reaches Stage 1, so a third party's insertions are absent from that
// first load and land through the tree reload the BGP plugin runs before its
// peers start (spec-filter-wire-6-stage-filters A-12).
//
// A compiled-in plugin's insertions apply only where that plugin runs in this
// daemon, configured or auto-loaded (registry.LoadedPlugins): the plugin that
// owns the procedure is its scope, and the condition then picks the peers, so
// a session-condition member needs no config of its plugin on the peer. With
// no plugin server (an offline `ze config validate`, a unit test) nothing
// says which plugins load, and every compiled-in plugin's insertions are
// placed: the widest set a daemon could run, so a required-member refusal it
// could meet is reported there too.
//
// Config validation builds the peer populations, and so runs this, more than
// once per config. It reads the registrations without their compiled YANG,
// whose copy cost a third of the CPU of a corpus validation, and asks the
// registry for the owning module's name alone.
func declaredInsertionsForInstance(networkInstance string) ([]rpc.FilterInsertion, error) {
	inst := normalizeFilterInstance(networkInstance)
	var insertions []rpc.FilterInsertion
	loaded, known := registry.LoadedPluginsForInstance(inst)
	for _, r := range registry.AllWithoutYANG() {
		if len(r.FilterInsertions) == 0 {
			continue
		}
		if known && !slices.Contains(loaded, r.Name) {
			continue
		}
		if err := registry.CheckFilterInsertions(r.Name, r.Filters, r.FilterTypes, r.FilterInsertions); err != nil {
			return nil, err
		}
		module, owned := registry.OwnedYANGModule(r.Name)
		if err := config.CheckFilterInsertionPaths(r.Name, module, owned, r.FilterInsertions); err != nil {
			return nil, err
		}
		insertions = append(insertions, r.FilterInsertions...)
	}
	for _, runtime := range registry.RuntimeFilterInsertionsForInstance(inst) {
		insertions = append(insertions, runtime.Insertions...)
	}
	slices.SortStableFunc(insertions, func(a, b rpc.FilterInsertion) int {
		if c := cmp.Compare(a.Priority, b.Priority); c != 0 {
			return c
		}
		return cmp.Compare(a.Filter, b.Filter)
	})
	return insertions, nil
}

// insertForPeer prepends, in reverse order, each insertion whose condition
// the peer's resolved config meets, so the list reads in ascending priority
// ahead of the operator's members. An operator reference (plain or
// `inactive:`) to a non-required member places or switches it off, the rule
// filterChainContains applies to loop-detection; to a required one it is
// refused with the declared reason.
//
// A session condition is judged on the peer's facts (PeerSettings.SessionFacts).
// A dynamic group's template states no remote AS, so there the member is
// inserted in its place and answered as a session member, for each peer of
// the group to keep or drop once its OPEN gives its AS
// (templatedChain.CompileResolved).
func insertForPeerInInstance(networkInstance string, ps *reactor.PeerSettings, resolved map[string]any,
	insertions []rpc.FilterInsertion, anyPeer []string, reg *policy.Registry, collector *pendingExternalCollector,
) (sessionMembers, error) {
	var members sessionMembers
	for i := len(insertions) - 1; i >= 0; i-- {
		ins := &insertions[i]
		holds, deferred, err := insertionHolds(ps, resolved, ins, anyPeer[i] != "")
		if err != nil {
			return members, err
		}
		if !holds {
			continue
		}
		refs, bound := canonicalizeFilterRefs([]policy.Ref{{Name: ins.Filter}}, reg)
		ref := refs[0]
		inProcess := len(bound) > 0 && bound[0]
		member := sessionMember{filter: ref.Name, condition: ins.Session}
		if ins.Direction == rpc.FilterImport {
			if filterChainContains(ps.ImportPolicy.Filters(), ref.Name) {
				if ins.Required {
					return members, requiredInsertionRefusal(ps, directionImport, ins)
				}
				continue
			}
			if err := validateChainNamesCollected(reg, refs, ps.IsDynamic, attachmentImportBGP, peerOrGroupLabel(ps)+" import filters", collector); err != nil {
				return members, err
			}
			ps.ImportPolicy = ps.ImportPolicy.Prepend(ref, inProcess).PrependImplied(filterapi.ImpliedFilter{
				Direction: directionImport,
				Position:  filterapi.ImpliedPositionHead,
				Ref:       ref.Name,
				ImpliedBy: insertionImpliedByInInstance(networkInstance, ps, ins, anyPeer[i]),
				Required:  ins.Required,
				Reason:    ins.Reason,
			})
			if deferred {
				members.imports = append(members.imports, member)
			}
			continue
		}
		if filterChainContains(ps.ExportPolicy.Filters(), ref.Name) {
			if ins.Required {
				return members, requiredInsertionRefusal(ps, directionExport, ins)
			}
			continue
		}
		if err := validateChainNamesCollected(reg, refs, ps.IsDynamic, attachmentExport, peerOrGroupLabel(ps)+" export filters", collector); err != nil {
			return members, err
		}
		ps.ExportPolicy = ps.ExportPolicy.Prepend(ref, inProcess).PrependImplied(filterapi.ImpliedFilter{
			Direction: directionExport,
			Position:  filterapi.ImpliedPositionHead,
			Ref:       ref.Name,
			ImpliedBy: insertionImpliedByInInstance(networkInstance, ps, ins, anyPeer[i]),
			Required:  ins.Required,
			Reason:    ins.Reason,
		})
		if deferred {
			members.exports = append(members.exports, member)
		}
	}
	return members, nil
}

// insertionHolds reports whether the peer meets the insertion's condition,
// and, for a session condition on a dynamic template, that the answer is
// deferred to each member peer (holds and deferred both true). A `scope
// any-peer` insertion holds on every peer while anyPeer says some peer meets
// it (anyPeerHolds).
func insertionHolds(ps *reactor.PeerSettings, resolved map[string]any, ins *rpc.FilterInsertion,
	anyPeer bool,
) (holds, deferred bool, err error) {
	if ins.Scope == rpc.FilterScopeAnyPeer {
		return anyPeer, false, nil
	}
	if len(ins.Session) == 0 {
		return insertionConditionHolds(resolved, ins.Config, ins.Values), false, nil
	}
	if ps.IsDynamic {
		// Facts fixed on the dynamic group template (peer-group, local-as,
		// rs-client, route-server-as) never change per accepted connection:
		// judge them now so a non-rs-client dynamic group never carries
		// bgp-rs:transparency and never triggers a bogus filter-owner bus
		// requirement. Facts learned from OPEN (ibgp, peer-as, peer-address,
		// peer-name) remain deferred to each admitted member.
		var templateFacts []rpc.FilterSessionFact
		hasDynamicFact := false
		for i := range ins.Session {
			if isDynamicGroupTemplateFact(ins.Session[i].Fact) {
				templateFacts = append(templateFacts, ins.Session[i])
			} else {
				hasDynamicFact = true
			}
		}
		if len(templateFacts) > 0 {
			holds, err = policyview.SessionConditionHolds(templateFacts, ps.SessionFacts(ps.PeerAS))
			if err != nil {
				return false, false, fmt.Errorf("peer %s: filter insertion %s: %w", ps.Name, ins.Filter, err)
			}
			if !holds {
				return false, false, nil
			}
		}
		return true, hasDynamicFact, nil
	}
	holds, err = policyview.SessionConditionHolds(ins.Session, ps.SessionFacts(ps.PeerAS))
	if err != nil {
		return false, false, fmt.Errorf("peer %s: filter insertion %s: %w", ps.Name, ins.Filter, err)
	}
	return holds, false, nil
}

// isDynamicGroupTemplateFact reports whether a peer session fact is fixed on
// the dynamic group template rather than learned from each peer's OPEN or TCP
// connection.
func isDynamicGroupTemplateFact(fact string) bool {
	switch fact {
	case policyview.FieldPeerGroup.String(),
		policyview.FieldLocalAS.String(),
		policyview.FieldRouteServerAS.String(),
		policyview.FieldRSClient.String():
		return true
	default:
		return false
	}
}

// insertionConditionHolds reports whether the resolved config holds the path,
// and, when values are given, whether its leaf equals one of them. Values
// arrive as strings (ai/rules/config.md), so a boolean leaf reads "true".
func insertionConditionHolds(resolved map[string]any, path, values []string) bool {
	node, present := resolvedPath(resolved, path)
	return present && insertionLeafMatches(node, values)
}

func insertionLeafMatches(node any, values []string) bool {
	if len(values) == 0 {
		return true
	}
	leaf, isLeaf := node.(string)
	return isLeaf && slices.Contains(values, leaf)
}

// resolvedPath walks the words of path down a resolved config map. The bound
// is the path's length, which the declaration judge requires to be non-empty.
func resolvedPath(resolved map[string]any, path []string) (any, bool) {
	var node any = resolved
	for _, word := range path {
		m, isMap := node.(map[string]any)
		if !isMap {
			return nil, false
		}
		next, found := m[word]
		if !found {
			return nil, false
		}
		node = next
	}
	return node, node != nil
}

// requiredInsertionRefusal names the peer, the list and the reference, and
// gives the plugin's reason, because a required member is placed by the
// plugin that owns the feature and an operator edit cannot reach it.
func requiredInsertionRefusal(ps *reactor.PeerSettings, direction string, ins *rpc.FilterInsertion) error {
	return fmt.Errorf("peer %s: the %s filter list names %s, which its plugin inserts itself where the config "+
		"needs it, so it cannot be named, moved or deactivated: %s\n"+
		"  remove %s from the %s filter list; it runs wherever the config that needs it is set",
		ps.Name, direction, ins.Filter, ins.Reason, ins.Filter, direction)
}

// insertionImpliedByInInstance formats a generic human-readable provenance
// reason for ins from its declared scope, triggering config path/values, or
// session facts within networkInstance without hardcoding any plugin name.
func insertionImpliedByInInstance(networkInstance string, ps *reactor.PeerSettings, ins *rpc.FilterInsertion, anyPeerTrigger string) string {
	if ins.Scope == rpc.FilterScopeAnyPeer {
		if anyPeerTrigger != "" {
			return anyPeerTrigger
		}
	}
	if len(ins.Config) > 0 {
		return insertionConfigTriggerInInstance(networkInstance, ps, ins)
	}
	if len(ins.Session) > 0 {
		var tb textbuf.Buffer
		tb.Str("session ")
		for i := range ins.Session {
			if i > 0 {
				tb.Str(", ")
			}
			fact := &ins.Session[i]
			tb.Str(fact.Fact)
			if len(fact.Values) > 0 {
				tb.Byte('=').Join(fact.Values, "|")
			}
		}
		return tb.String()
	}
	return "plugin filter insertion"
}

func insertionConfigTriggerInInstance(networkInstance string, ps *reactor.PeerSettings, ins *rpc.FilterInsertion) string {
	var tb textbuf.Buffer
	tb.Str(peerConfigPathPrefixInInstance(networkInstance, ps))
	if len(ins.Config) > 0 {
		tb.Str(" > ").Join(ins.Config, " ")
		if len(ins.Values) > 0 {
			tb.Byte('=').Join(ins.Values, "|")
		}
	}
	return tb.String()
}

func peerConfigPathPrefixInInstance(networkInstance string, ps *reactor.PeerSettings) string {
	inst := normalizeFilterInstance(networkInstance)
	var tb textbuf.Buffer
	if inst != "" {
		tb.Str(networkinstance.ConfigRoot).Str(" > ").Str(networkinstance.InstanceListKey).Byte(' ').Str(inst).Str(" > ")
	}
	if ps == nil {
		return tb.Str(configRootBGP).String()
	}
	if ps.IsDynamic {
		return tb.Str("bgp > group ").Str(ps.GroupName).String()
	}
	if ps.GroupName != "" {
		return tb.Str("bgp > group ").Str(ps.GroupName).Str(" > peer ").Str(ps.Name).String()
	}
	return tb.Str("bgp > peer ").Str(ps.Name).String()
}
