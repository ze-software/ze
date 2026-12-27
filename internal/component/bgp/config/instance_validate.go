// Design: docs/architecture/config/syntax.md -- registration-driven VRF feature admission for network instance BGP
// Related: register.go -- registers validateInstanceBGPBlocks as a tree validator
// Related: resolve.go -- peerGroupNameCollisionsInBlock and ResolveBGPTree

package bgpconfig

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	leafRouterID         = "router-id"
	leafNetworkInstance  = networkinstance.ConfigRoot + "-" + networkinstance.InstanceListKey
	leafDefaultOrigFlt   = "default-originate-filter"
	containerPrePolicy   = "pre-policy-rib"
	containerCapability  = "capability"
	containerGR          = "graceful-restart"
	containerLongLived   = "long-lived"
	listFamily           = "family"
	containerFilter      = "filter"
	leafFilters          = "filters"
	busKeyEndpoint       = "endpoint"
	busKeyInternal       = "internal"
	busKeySend           = "send"
	busKeyReceive        = "receive"
	busKeyTo             = "to"
	busKeyFrom           = "from"
	busKeyMessage        = "message"
	busTargetNone        = "none"
	busTargetAll         = "all"
	instanceScopeDefault = networkinstance.DefaultName
)

// activeTree reports whether t is non-nil and not deactivated.
func activeTree(t *config.Tree) bool {
	return t != nil && !t.IsInactive()
}

// busEndpointCatalog summarizes the bus endpoints declared at top-level `bus`
// so VRF plugin admission can resolve endpoint aliases and VRF pinning without
// hardcoding any plugin name.
type busEndpointCatalog struct {
	exists   map[string]bool
	internal map[string]string // endpoint name -> registered internal plugin name
	pinned   map[string]string // endpoint name -> pinned network-instance name
}

func extractBusEndpointCatalog(tree *config.Tree) busEndpointCatalog {
	cat := busEndpointCatalog{
		exists:   make(map[string]bool),
		internal: make(map[string]string),
		pinned:   make(map[string]string),
	}
	if tree == nil {
		return cat
	}
	busTree := tree.GetContainer(configBlockBus)
	if !activeTree(busTree) {
		return cat
	}
	for _, ep := range busTree.GetListOrdered(busKeyEndpoint) {
		if !activeTree(ep.Value) {
			continue
		}
		cat.exists[ep.Key] = true
		if inst, ok := ep.Value.Get(leafNetworkInstance); ok && inst != "" {
			cat.pinned[ep.Key] = inst
		}
		if internalName, ok := ep.Value.Get(busKeyInternal); ok && internalName != "" {
			cat.internal[ep.Key] = internalName
		} else if internalBlock := ep.Value.GetContainer(busKeyInternal); internalBlock != nil {
			if useName, ok := internalBlock.Get("use"); ok && useName != "" {
				cat.internal[ep.Key] = useName
			}
		}
	}
	return cat
}

// allowedInInstance reports whether target (a bus endpoint or registered plugin
// name) is permitted inside named network instance inst. A plugin is permitted
// when it is VRF-capable (registry.PluginSupportsNetworkInstance) OR when it is
// an external bus endpoint explicitly pinned to inst via `network-instance`.
func (c busEndpointCatalog) allowedInInstance(target, inst string) (allowed bool, pinnedElsewhere string) {
	if pinnedVRF, isPinned := c.pinned[target]; isPinned {
		if pinnedVRF == inst {
			return true, ""
		}
		return false, pinnedVRF
	}
	if internalPlugin, isInternal := c.internal[target]; isInternal {
		return registry.PluginSupportsNetworkInstance(internalPlugin), ""
	}
	if c.exists[target] {
		// External endpoint with no network-instance pinning runs in default only.
		return false, ""
	}
	return registry.PluginSupportsNetworkInstance(target), ""
}

// scopedTreeForBlock returns a cloned tree whose top-level `bgp` container is
// block.Tree, carrying the top-level `policy`, `bus`, and `bfd` containers from
// root so single-block BGP resolvers and doctor checks can evaluate any
// instance's BGP block uniformly.
func scopedTreeForBlock(root *config.Tree, block config.BGPBlock) *config.Tree {
	if root == nil {
		return nil
	}
	if block.Instance == "" {
		return root.Clone()
	}
	scoped := config.NewTree()
	if block.Tree != nil {
		scoped.SetContainer(configRootBGP, block.Tree.Clone())
	}
	for _, shared := range []string{policy.RootName, configBlockBus, "bfd"} {
		if c := root.GetContainer(shared); c != nil {
			scoped.SetContainer(shared, c.Clone())
		}
	}
	return scoped
}

// validateInstanceBGPBlocks enforces registration-driven VRF feature admission,
// per-instance router-id, per-block peer name uniqueness, and per-block
// peer/group collision and range checks across every named network instance's
// `bgp` block in tree.
func validateInstanceBGPBlocks(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	blocks := config.BGPBlocks(tree)
	if len(blocks) == 0 {
		return nil
	}

	endpoints := extractBusEndpointCatalog(tree)
	filterTypes := registry.FilterTypesMap()
	var policyReg *policy.Registry
	if schema, err := config.YANGSchema(); err == nil {
		if reg, regErr := policyRegistryOf(tree, schema); regErr == nil {
			policyReg = reg
		}
	}
	groups := activePolicyLookup(tree)

	var refusals []error
	for _, block := range blocks {
		if block.Instance == "" {
			continue
		}
		if !activeTree(block.Tree) {
			continue
		}
		if err := validateNamedInstanceBGPBlock(block, endpoints, filterTypes, policyReg, groups); err != nil {
			refusals = append(refusals, err)
		}
	}
	return errors.Join(refusals...)
}

func validateNamedInstanceBGPBlock(
	block config.BGPBlock,
	endpoints busEndpointCatalog,
	filterTypes map[string]string,
	policyReg *policy.Registry,
	groups policygroup.Lookup,
) error {
	var refusals []error

	// 1. Router-ID check: every named instance bgp block requires router-id.
	if routerID, ok := block.Tree.Get(leafRouterID); !ok || routerID == "" {
		path := block.OperatorPath + " " + leafRouterID
		refusals = append(refusals, opererr.New(
			path+": missing, and every peer needs one",
			"every BGP network instance must configure its own router-id; nothing is inherited from top-level bgp",
			"set "+path+" <address>",
		))
	}

	// 2. Family admission check (AC-20, AC-52) — purely driven by family.SupportsNetworkInstance.
	refusals = append(refusals, checkInstanceBGPFamilies(block)...)

	// 3. Plugin admission check (AC-20, AC-52) — purely driven by registry.PluginSupportsNetworkInstance
	// and bus endpoint network-instance pinning.
	refusals = append(refusals, checkInstanceBGPPlugins(block, endpoints, filterTypes, policyReg)...)

	// 4. Per-block peer name uniqueness (red and blue may reuse the same peer name,
	// while two peers in the same block are refused).
	refusals = append(refusals, checkInstancePeerNameUniqueness(block)...)

	// 5. Per-block peer/group name collisions and peer-in-dynamic-range overlaps.
	if err := formatPeerGroupNameCollisions(peerGroupNameCollisionsInBlock(block)); err != nil {
		refusals = append(refusals, err)
	}
	if err := config.RefuseBGPPeersInRanges(config.BGPPeersInRangesInInstance(block.Instance, block.Tree.ToMap(), groups)); err != nil {
		refusals = append(refusals, err)
	}

	return errors.Join(refusals...)
}

// checkInstanceBGPFamilies walks every family reference inside a named
// instance's bgp block and refuses any family whose registration does not set
// SupportsNetworkInstance.
func checkInstanceBGPFamilies(block config.BGPBlock) []error {
	var refusals []error

	checkContainer := func(ownerPath string, container *config.Tree) {
		if !activeTree(container) {
			return
		}
		session := container.GetContainer(configBlockSession)
		if !activeTree(session) {
			return
		}
		for _, famEntry := range session.GetListOrdered(listFamily) {
			if famEntry.Value != nil && famEntry.Value.IsInactive() {
				continue
			}
			path := ownerPath + " " + configBlockSession + " " + listFamily + " " + configtext.QuoteCommandWord(famEntry.Key)
			if refusal := refuseUnsupportedInstanceFamily(block.Instance, path, famEntry.Key); refusal != nil {
				refusals = append(refusals, refusal)
			}
		}
		capTree := session.GetContainer(containerCapability)
		if !activeTree(capTree) {
			return
		}
		grTree := capTree.GetContainer(containerGR)
		if !activeTree(grTree) {
			return
		}
		llTree := grTree.GetContainer(containerLongLived)
		if !activeTree(llTree) {
			return
		}
		for _, famEntry := range llTree.GetListOrdered(listFamily) {
			if famEntry.Value != nil && famEntry.Value.IsInactive() {
				continue
			}
			path := ownerPath + " " + configBlockSession + " " + containerCapability + " " + containerGR + " " + containerLongLived + " " + listFamily + " " + configtext.QuoteCommandWord(famEntry.Key)
			if refusal := refuseUnsupportedInstanceFamily(block.Instance, path, famEntry.Key); refusal != nil {
				refusals = append(refusals, refusal)
			}
		}
	}

	checkContainer(block.OperatorPath, block.Tree)
	if prePolicy := block.Tree.GetContainer(containerPrePolicy); activeTree(prePolicy) {
		for _, peerEntry := range prePolicy.GetListOrdered(configListPeer) {
			if !activeTree(peerEntry.Value) {
				continue
			}
			for _, famName := range leafListOrScalar(peerEntry.Value, listFamily) {
				path := block.OperatorPath + " " + containerPrePolicy + " " + configListPeer + " " + configtext.QuoteCommandWord(peerEntry.Key) + " " + listFamily + " " + configtext.QuoteCommandWord(famName)
				if refusal := refuseUnsupportedInstanceFamily(block.Instance, path, famName); refusal != nil {
					refusals = append(refusals, refusal)
				}
			}
		}
	}
	for _, groupEntry := range block.Tree.GetListOrdered(configListGroup) {
		if !activeTree(groupEntry.Value) {
			continue
		}
		groupPath := block.OperatorPath + " " + configListGroup + " " + configtext.QuoteCommandWord(groupEntry.Key)
		checkContainer(groupPath, groupEntry.Value)
		for _, peerEntry := range groupEntry.Value.GetListOrdered(configListPeer) {
			if !activeTree(peerEntry.Value) {
				continue
			}
			peerPath := groupPath + " " + configListPeer + " " + configtext.QuoteCommandWord(peerEntry.Key)
			checkContainer(peerPath, peerEntry.Value)
		}
	}
	for _, peerEntry := range block.Tree.GetListOrdered(configListPeer) {
		if !activeTree(peerEntry.Value) {
			continue
		}
		peerPath := block.OperatorPath + " " + configListPeer + " " + configtext.QuoteCommandWord(peerEntry.Key)
		checkContainer(peerPath, peerEntry.Value)
	}
	return refusals
}

func refuseUnsupportedInstanceFamily(instance, fullPath, famName string) error {
	f, ok := family.LookupFamily(famName)
	if ok && family.SupportsNetworkInstance(f) {
		return nil
	}
	var problem, why, fix textbuf.Buffer
	problem.Str(fullPath).Str(": ").Str(famName).Str(" runs in the default instance only")
	why.Str("network instance ").Str(instance).Str(" only supports address families registered for network instances")
	fix.Str("delete ").Str(fullPath)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// checkInstanceBGPPlugins walks every bus block, filter chain, and
// default-originate-filter reference in a named instance's bgp block and
// refuses any plugin that is neither VRF-capable nor pinned to that instance.
func checkInstanceBGPPlugins(
	block config.BGPBlock,
	endpoints busEndpointCatalog,
	filterTypes map[string]string,
	policyReg *policy.Registry,
) []error {
	var refusals []error

	checkContainer := func(ownerPath string, container *config.Tree) {
		if !activeTree(container) {
			return
		}
		refusals = append(refusals, checkInstanceBusBlock(block.Instance, ownerPath, container.GetContainer(configBlockBus), endpoints)...)
		refusals = append(refusals, checkInstanceFilterBlock(block.Instance, ownerPath, container.GetContainer(containerFilter), endpoints, filterTypes, policyReg)...)
		refusals = append(refusals, checkInstanceDefaultOriginateFilters(block.Instance, ownerPath, container.GetContainer(configBlockSession), endpoints, filterTypes)...)
	}

	checkContainer(block.OperatorPath, block.Tree)
	for _, groupEntry := range block.Tree.GetListOrdered(configListGroup) {
		if !activeTree(groupEntry.Value) {
			continue
		}
		groupPath := block.OperatorPath + " " + configListGroup + " " + configtext.QuoteCommandWord(groupEntry.Key)
		checkContainer(groupPath, groupEntry.Value)
		for _, peerEntry := range groupEntry.Value.GetListOrdered(configListPeer) {
			if !activeTree(peerEntry.Value) {
				continue
			}
			peerPath := groupPath + " " + configListPeer + " " + configtext.QuoteCommandWord(peerEntry.Key)
			checkContainer(peerPath, peerEntry.Value)
		}
	}
	for _, peerEntry := range block.Tree.GetListOrdered(configListPeer) {
		if !activeTree(peerEntry.Value) {
			continue
		}
		peerPath := block.OperatorPath + " " + configListPeer + " " + configtext.QuoteCommandWord(peerEntry.Key)
		checkContainer(peerPath, peerEntry.Value)
	}
	return refusals
}

func checkInstanceBusBlock(instance, ownerPath string, busTree *config.Tree, endpoints busEndpointCatalog) []error {
	if !activeTree(busTree) {
		return nil
	}
	var refusals []error
	checkDir := func(dirKey, targetKey string) {
		dirTree := busTree.GetContainer(dirKey)
		if !activeTree(dirTree) {
			return
		}
		dirPath := ownerPath + " " + configBlockBus + " " + dirKey
		for _, target := range leafListOrScalar(dirTree, targetKey) {
			if err := checkInstanceBusTarget(instance, dirPath+" "+targetKey+" "+configtext.QuoteCommandWord(target), target, endpoints); err != nil {
				refusals = append(refusals, err)
			}
		}
		for _, msgEntry := range dirTree.GetListOrdered(busKeyMessage) {
			if !activeTree(msgEntry.Value) {
				continue
			}
			msgPath := dirPath + " " + busKeyMessage + " " + configtext.QuoteCommandWord(msgEntry.Key) + " " + targetKey
			for _, target := range leafListOrScalar(msgEntry.Value, targetKey) {
				if err := checkInstanceBusTarget(instance, msgPath+" "+configtext.QuoteCommandWord(target), target, endpoints); err != nil {
					refusals = append(refusals, err)
				}
			}
		}
	}
	checkDir(busKeySend, busKeyTo)
	checkDir(busKeyReceive, busKeyFrom)
	return refusals
}

func checkInstanceBusTarget(instance, fullPath, target string, endpoints busEndpointCatalog) error {
	if target == "" {
		return nil
	}
	if target == busTargetNone {
		return nil
	}
	if target == busTargetAll {
		return nil
	}
	if strings.HasPrefix(target, "/") {
		return nil
	}
	allowed, pinnedElsewhere := endpoints.allowedInInstance(target, instance)
	if allowed {
		return nil
	}
	return refuseUnsupportedInstancePlugin(instance, fullPath, target, pinnedElsewhere)
}

func checkInstanceFilterBlock(
	instance, ownerPath string,
	filterTree *config.Tree,
	endpoints busEndpointCatalog,
	filterTypes map[string]string,
	policyReg *policy.Registry,
) []error {
	if !activeTree(filterTree) {
		return nil
	}
	var refusals []error
	for _, dir := range []string{directionImport, directionExport} {
		dirTree := filterTree.GetContainer(dir)
		if !activeTree(dirTree) {
			continue
		}
		for _, rawRef := range leafListOrScalar(dirTree, leafFilters) {
			if rawRef == "" {
				continue
			}
			fullPath := ownerPath + " " + containerFilter + " " + dir + " " + leafFilters + " " + configtext.QuoteCommandWord(rawRef)
			if err := checkInstanceFilterRef(instance, fullPath, rawRef, endpoints, filterTypes, policyReg); err != nil {
				refusals = append(refusals, err)
			}
		}
	}
	return refusals
}

func checkInstanceDefaultOriginateFilters(
	instance, ownerPath string,
	sessionTree *config.Tree,
	endpoints busEndpointCatalog,
	filterTypes map[string]string,
) []error {
	if !activeTree(sessionTree) {
		return nil
	}
	var refusals []error
	for _, famEntry := range sessionTree.GetListOrdered(listFamily) {
		if !activeTree(famEntry.Value) {
			continue
		}
		rawRef, ok := famEntry.Value.Get(leafDefaultOrigFlt)
		if !ok {
			continue
		}
		if rawRef == "" {
			continue
		}
		fullPath := ownerPath + " " + configBlockSession + " " + listFamily + " " + configtext.QuoteCommandWord(famEntry.Key) + " " + leafDefaultOrigFlt
		if err := checkInstanceFilterRef(instance, fullPath, rawRef, endpoints, filterTypes, nil); err != nil {
			refusals = append(refusals, err)
		}
	}
	return refusals
}

func isBuiltinPolicyOwner(owner string) bool {
	return owner == "" || owner == policy.RootName || owner == attachmentOwnerBGP
}

func checkInstanceFilterRef(
	instance, fullPath, rawRef string,
	endpoints busEndpointCatalog,
	filterTypes map[string]string,
	policyReg *policy.Registry,
) error {
	if _, builtin := policychain.BuiltinNextHopMode(rawRef); builtin {
		return nil
	}
	if prefix, _, hasColon := strings.Cut(rawRef, ":"); hasColon {
		if owner, isType := filterTypes[prefix]; isType {
			if isBuiltinPolicyOwner(owner) {
				return nil
			}
			allowed, pinnedElsewhere := endpoints.allowedInInstance(owner, instance)
			if allowed {
				return nil
			}
			return refuseUnsupportedInstancePlugin(instance, fullPath, owner, pinnedElsewhere)
		}
		allowed, pinnedElsewhere := endpoints.allowedInInstance(prefix, instance)
		if allowed {
			return nil
		}
		return refuseUnsupportedInstancePlugin(instance, fullPath, prefix, pinnedElsewhere)
	}

	// Unqualified reference: could be a compiled-in plugin named alone, a
	// declared bus endpoint, or a named policy entry.
	if registry.Lookup(rawRef) != nil {
		allowed, pinnedElsewhere := endpoints.allowedInInstance(rawRef, instance)
		if !allowed {
			return refuseUnsupportedInstancePlugin(instance, fullPath, rawRef, pinnedElsewhere)
		}
		return nil
	}
	if endpoints.exists[rawRef] {
		allowed, pinnedElsewhere := endpoints.allowedInInstance(rawRef, instance)
		if !allowed {
			return refuseUnsupportedInstancePlugin(instance, fullPath, rawRef, pinnedElsewhere)
		}
		return nil
	}
	if policyReg != nil {
		if entry, ok := policyReg.Lookup(rawRef); ok {
			if owner, isType := filterTypes[entry.Type]; isType && !isBuiltinPolicyOwner(owner) {
				allowed, pinnedElsewhere := endpoints.allowedInInstance(owner, instance)
				if !allowed {
					return refuseUnsupportedInstancePlugin(instance, fullPath, owner, pinnedElsewhere)
				}
			}
		}
	}
	return nil
}

func refuseUnsupportedInstancePlugin(instance, fullPath, pluginName, pinnedElsewhere string) error {
	var problem, why, fix textbuf.Buffer
	if pinnedElsewhere != "" && pinnedElsewhere != instanceScopeDefault {
		problem.Str(fullPath).Str(": ").Str(pluginName).Str(" is pinned to network instance ").Str(pinnedElsewhere).Str(" and cannot be used in network instance ").Str(instance)
		why.Str("bus endpoint ").Str(pluginName).Str(" serves network instance ").Str(pinnedElsewhere).Str(" only")
	} else {
		problem.Str(fullPath).Str(": ").Str(pluginName).Str(" runs in the default instance only")
		why.Str("the plugin does not support network instance ").Str(instance).Str(" and is not pinned to it via a bus endpoint")
	}
	fix.Str("delete ").Str(fullPath)
	return opererr.New(problem.String(), why.String(), fix.String())
}

// checkInstancePeerNameUniqueness enforces peer name uniqueness within a single
// named network instance's bgp block (across standalone peers and grouped peers)
// without colliding with peers of the same name in other network instances.
func checkInstancePeerNameUniqueness(block config.BGPBlock) []error {
	seen := make(map[string]string)
	var refusals []error

	record := func(peerName, peerPath string) {
		if firstPath, dup := seen[peerName]; dup {
			var problem, why, fix textbuf.Buffer
			problem.Str(peerPath).Str(": duplicate peer name ").Quoted(peerName).
				Str(" (already defined at ").Str(firstPath).Byte(')')
			why.Str("peer names must be unique within network instance ").Str(block.Instance)
			fix.Str("delete ").Str(peerPath)
			refusals = append(refusals, opererr.New(problem.String(), why.String(), fix.String()))
			return
		}
		seen[peerName] = peerPath
	}

	for _, groupEntry := range block.Tree.GetListOrdered(configListGroup) {
		if !activeTree(groupEntry.Value) {
			continue
		}
		groupPath := block.OperatorPath + " " + configListGroup + " " + configtext.QuoteCommandWord(groupEntry.Key)
		for _, peerEntry := range groupEntry.Value.GetListOrdered(configListPeer) {
			if peerEntry.Value != nil && peerEntry.Value.IsInactive() {
				continue
			}
			record(peerEntry.Key, groupPath+" "+configListPeer+" "+configtext.QuoteCommandWord(peerEntry.Key))
		}
	}
	for _, peerEntry := range block.Tree.GetListOrdered(configListPeer) {
		if peerEntry.Value != nil && peerEntry.Value.IsInactive() {
			continue
		}
		record(peerEntry.Key, block.OperatorPath+" "+configListPeer+" "+configtext.QuoteCommandWord(peerEntry.Key))
	}
	return refusals
}

func leafListOrScalar(tree *config.Tree, key string) []string {
	if tree == nil {
		return nil
	}
	if vals := tree.GetMultiValues(key); len(vals) > 0 {
		return slices.Clone(vals)
	}
	if single, ok := tree.Get(key); ok && single != "" {
		return []string{single}
	}
	return nil
}
