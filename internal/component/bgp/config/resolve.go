// Design: docs/architecture/config/syntax.md — BGP peer-group resolution and inheritance
// Related: variables.go — config variable substitution for dynamic peers
// Detail: resolve_left_out.go — the peers and groups a start leaves out and every other door refuses
// Detail: peer_holds.go — the peers a plugin keeps down

package bgpconfig

import (
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/format"
	"github.com/ze-software/ze/internal/component/bgp/reactor"
	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/naming"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/policygroup"
	"github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errMissingRequiredBgpBlock   = errors.New("missing required bgp { } block")
	errInvalidGroupNameMustNotBe = errors.New("invalid group name: must not be empty")
)

// cumulativePaths lists config paths where leaf-list values should accumulate across
// config inheritance levels (bgp -> group -> peer) instead of the most-specific
// level replacing less-specific ones. Derived from ze:cumulative YANG extension.
var cumulativePaths = map[string]bool{
	"filter/ingress/community/tag":   true,
	"filter/ingress/community/strip": true,
	"filter/egress/community/tag":    true,
	"filter/egress/community/strip":  true,
}

// peerSchemaNode answers the schema node for a BGP peer entry (bgp > peer) so
// deepMergeAt reads ze:replace-whole markers directly from the YANG schema.
func peerSchemaNode() config.Node {
	schema, err := config.YANGSchema()
	// refuse-by-default: guards YANGSchema -- when no schema is registered (stripped unit tests), merge falls back to key-by-key recursion.
	if err != nil {
		return nil
	}
	bgpNode, ok := schema.Get("bgp").(*config.ContainerNode)
	if !ok {
		return nil
	}
	return bgpNode.Get("peer")
}

// ResolveBGPTree resolves peer-group inheritance and returns the bgp block as map[string]any.
// Resolution applies 3 layers per peer (in precedence order):
//  1. BGP-level globals (local-as, router-id from the bgp block)
//  2. Group-level defaults (fields set on the group, shared by all member peers)
//  3. The peer's own values (highest precedence)
//
// Each layer deep-merges into the previous, so containers like capability are merged
// at the key level, not replaced wholesale.
func ResolveBGPTree(tree *config.Tree) (map[string]any, error) {
	bgp := tree.GetContainer("bgp")
	if bgp == nil {
		return nil, errMissingRequiredBgpBlock
	}

	// Build result map with global bgp values.
	result := bgp.ToMap()

	// Both faults are found over the whole bgp block before any peer or group
	// is resolved, so neither depends on the order they are written in. At
	// `ze start` each peer and dynamic group a fault names stays out while the
	// others run; commit, reload and `ze config validate` refuse
	// (refuseUnusablePeers, refuseLeftOutPeersInTree).
	groups := activePolicyLookup(tree)
	collisions := peerGroupNameCollisions(tree)
	inRanges := config.BGPPeersInRanges(result, groups)
	left := leftOutOfStart(collisions, inRanges)

	// A peer a plugin cannot run stays out too, and its name still counts below.
	held, err := peersHeldInTree(tree)
	if err != nil {
		return nil, fmt.Errorf("bgp: read the peers a plugin keeps down: %w", err)
	}
	for _, hold := range held {
		left.peers[hold.Peer] = true
	}

	// Remove raw group and peer lists -- we'll rebuild as a flat peer map.
	delete(result, "group")
	delete(result, "peer")

	// BGP-level defaults (Layer 1: lowest precedence for every peer).
	// Exclude registered child-plugin sub-roots under "bgp/<child>" (such as
	// bgp/epe, bgp/ls-export, bgp/pre-policy-rib) from peer inheritance while
	// keeping them in the top-level result so config diff still sees edits to
	// those containers.
	bgpDefaults := deepCopyMap(result)
	for _, child := range registry.ChildConfigRoots("bgp") {
		delete(bgpDefaults, child)
	}
	peerSchema := peerSchemaNode()

	peerMap := make(map[string]any)
	peerNames := make(map[string]string) // name -> addr (for uniqueness check)

	var dynamicGroups []DynamicGroupTemplate

	// Resolve grouped peers: bgp { group <name> { peer <name> { } } }
	for _, groupEntry := range bgp.GetListOrdered("group") {
		groupName := groupEntry.Key
		groupTree := groupEntry.Value

		// Validate group name using the same rules as peer names.
		if err := validateGroupName(groupName); err != nil {
			return nil, err
		}

		// Extract group-level fields (everything except the nested peer list).
		groupFields := groupTree.ToMap()
		delete(groupFields, "peer") // Peer list is not a group-level field.

		// Detect dynamic group: connection > remote > ip == "dynamic".
		if config.IsDynamicBGPGroup(groupFields) && !left.groups[groupName] {
			tmpl, err := resolveDynamicGroup(groupName, groupFields, bgpDefaults, peerSchema, groups)
			if err != nil {
				return nil, err
			}
			dynamicGroups = append(dynamicGroups, tmpl)
		}

		// Resolve each peer in this group.
		for _, peerEntry := range groupTree.GetListOrdered("peer") {
			peerName := peerEntry.Key
			peerTree := peerEntry.Value

			// Validate peer name (the list key).
			if err := validatePeerName(peerName); err != nil {
				return nil, fmt.Errorf("bgp/group %s peer %s: %w", groupName, peerName, err)
			}
			if existingAddr, exists := peerNames[peerName]; exists {
				return nil, fmt.Errorf("bgp/group %s peer %s: duplicate peer name (already used by %s)", groupName, peerName, existingAddr)
			}
			peerNames[peerName] = peerName
			if left.peers[peerName] {
				continue
			}

			resolved := make(map[string]any)

			// Layer 1: BGP-level defaults (lowest precedence).
			deepMergeMapsWithSchema(resolved, deepCopyMap(bgpDefaults), cumulativePaths, peerSchema)

			// Layer 2: Apply group defaults.
			deepMergeMapsWithSchema(resolved, groupFields, cumulativePaths, peerSchema)

			// Layer 3: Apply peer's own values (highest precedence).
			deepMergeMapsWithSchema(resolved, peerTree.ToMap(), cumulativePaths, peerSchema)

			// Inject group name so PeersFromTree can populate PeerSettings.GroupName.
			resolved["group-name"] = groupName

			if _, exists := peerMap[peerName]; exists {
				return nil, fmt.Errorf("bgp/group %s: duplicate peer name %s (already defined in another group or as standalone)", groupName, peerName)
			}
			peerMap[peerName] = resolved
		}
	}

	// Resolve standalone peers: bgp { peer <name> { } }
	for _, peerEntry := range bgp.GetListOrdered("peer") {
		peerName := peerEntry.Key
		peerTree := peerEntry.Value

		// Validate peer name (the list key).
		if err := validatePeerName(peerName); err != nil {
			return nil, fmt.Errorf("bgp/peer %s: %w", peerName, err)
		}
		if existingAddr, exists := peerNames[peerName]; exists {
			return nil, fmt.Errorf("bgp/peer %s: duplicate peer name (already used by %s)", peerName, existingAddr)
		}
		peerNames[peerName] = peerName
		if left.peers[peerName] {
			continue
		}

		resolved := make(map[string]any)

		// Layer 1: BGP-level defaults (lowest precedence).
		deepMergeMapsWithSchema(resolved, deepCopyMap(bgpDefaults), cumulativePaths, peerSchema)

		// Layer 3: Apply peer's own values (highest precedence).
		deepMergeMapsWithSchema(resolved, peerTree.ToMap(), cumulativePaths, peerSchema)

		if _, exists := peerMap[peerName]; exists {
			return nil, fmt.Errorf("bgp/peer %s: duplicate peer name (already defined in a group or as standalone)", peerName)
		}
		peerMap[peerName] = resolved
	}

	// Check for duplicate remote > ip across all peers.
	if err := checkDuplicateRemoteIPs(peerMap); err != nil {
		return nil, err
	}

	if len(peerMap) > 0 {
		result["peer"] = peerMap
	}

	if len(dynamicGroups) > 0 {
		result["dynamic-groups"] = dynamicGroups
	}

	if len(collisions) > 0 {
		result[nameCollisionsKey] = collisions
	}

	if len(inRanges) > 0 {
		result[peersInRangesKey] = inRanges
	}

	if len(held) > 0 {
		result[heldPeersKey] = held
	}

	return result, nil
}

// DynamicGroupTemplate holds the resolved config for a dynamic peer group.
// Exported by ResolveBGPTree for the reactor to build PeerSettings at connection time.
type DynamicGroupTemplate struct {
	GroupName string
	Ranges    []netip.Prefix
	MaxPeers  uint32
	RSClient  bool
	Template  map[string]any
}

// activePolicyLookup returns a policygroup.Lookup over tree's active policy
// container. When policy is absent or inactive in a complete config tree, it
// returns an empty delivered section so unknown @name references report
// unknown-group errors.
func activePolicyLookup(tree *config.Tree) policygroup.Lookup {
	if tree == nil {
		return policygroup.FromSection(map[string]any{})
	}
	policyTree := tree.GetContainer(policy.RootName)
	if policyTree == nil {
		return policygroup.FromSection(map[string]any{})
	}
	if policyTree.IsInactive() {
		return policygroup.FromSection(map[string]any{})
	}
	return config.PolicyLookup(tree)
}

// resolveDynamicGroup validates and resolves a dynamic group into a template.
func resolveDynamicGroup(groupName string, groupFields, bgpDefaults map[string]any, peerSchema config.Node, groups policygroup.Lookup) (DynamicGroupTemplate, error) {
	if _, ok := groupFields["connection"].(map[string]any); !ok {
		return DynamicGroupTemplate{}, fmt.Errorf("bgp/group %s: missing connection block", groupName)
	}
	remoteMap, ok := config.BGPRemote(groupFields)
	if !ok {
		return DynamicGroupTemplate{}, fmt.Errorf("bgp/group %s: missing connection/remote block", groupName)
	}

	// Validate: range is required when ip is dynamic. The ranges are read by
	// the one reader of `connection > remote` (config.BGPRemoteRanges), which
	// CoPP's neighbor set and the bus participant resolver read too.
	rangeRes, err := config.BGPRemoteRanges(groupName, remoteMap, groups)
	if err != nil {
		return DynamicGroupTemplate{}, fmt.Errorf("bgp/group %s: %w", groupName, err)
	}
	if !rangeRes.Present {
		return DynamicGroupTemplate{}, fmt.Errorf("bgp/group %s: ip dynamic requires at least one range", groupName)
	}

	// Validate: connect false is required for dynamic groups.
	// YANG default for connect is true, so absent means true.
	connectVal, hasConnect := remoteMap["connect"]
	if !hasConnect {
		return DynamicGroupTemplate{}, fmt.Errorf("bgp/group %s: dynamic group requires explicit connect false", groupName)
	}
	if s, ok := connectVal.(string); ok && s != "false" {
		return DynamicGroupTemplate{}, fmt.Errorf("bgp/group %s: dynamic group requires connect false", groupName)
	}

	if len(rangeRes.Ranges) == 0 && !rangeRes.Dormant() {
		return DynamicGroupTemplate{}, fmt.Errorf("bgp/group %s: ip dynamic requires at least one valid range", groupName)
	}

	// Parse max-peers (default 1000 from YANG).
	var maxPeers uint32 = 1000
	if mp, ok := remoteMap["max-peers"].(string); ok {
		if n, err := strconv.ParseUint(mp, 10, 32); err == nil {
			maxPeers = uint32(n)
		}
	}

	// Check rs-client on the session block.
	var rsClient bool
	if sessionMap, ok := groupFields["session"].(map[string]any); ok {
		if v, ok := sessionMap["rs-client"].(string); ok && v == configTrue {
			rsClient = true
		}
	}

	// Build resolved template (merge bgp defaults + group fields).
	resolved := make(map[string]any)
	deepMergeMapsWithSchema(resolved, deepCopyMap(bgpDefaults), cumulativePaths, peerSchema)
	deepMergeMapsWithSchema(resolved, groupFields, cumulativePaths, peerSchema)
	resolved["group-name"] = groupName
	if err := validateDynamicGroupTTL(groupName, resolved); err != nil {
		return DynamicGroupTemplate{}, err
	}

	return DynamicGroupTemplate{
		GroupName: groupName,
		Ranges:    rangeRes.Ranges,
		MaxPeers:  maxPeers,
		RSClient:  rsClient,
		Template:  resolved,
	}, nil
}

func validateDynamicGroupTTL(groupName string, resolved map[string]any) error {
	conn, ok := resolved["connection"].(map[string]any)
	if !ok {
		return nil
	}
	ttl, ok := conn["ttl"].(map[string]any)
	if !ok {
		return nil
	}
	hasMax, err := ttlValueSet(ttl, "max")
	if err != nil {
		return fmt.Errorf("bgp/group %s: %w", groupName, err)
	}
	hasSet, err := ttlValueSet(ttl, "set")
	if err != nil {
		return fmt.Errorf("bgp/group %s: %w", groupName, err)
	}
	hasMin, err := ttlValueSet(ttl, "min")
	if err != nil {
		return fmt.Errorf("bgp/group %s: %w", groupName, err)
	}
	if hasMax && (hasSet || hasMin) {
		return fmt.Errorf("bgp/group %s: ttl max cannot be combined with ttl set or ttl min", groupName)
	}
	return nil
}

func ttlValueSet(ttl map[string]any, key string) (bool, error) {
	raw, ok := ttl[key]
	if !ok {
		return false, nil
	}
	s, ok := raw.(string)
	if !ok {
		return false, nil
	}
	n, err := strconv.ParseUint(s, 10, 8)
	if err != nil {
		return false, fmt.Errorf("ttl %s must be in range 0..255", key)
	}
	return n != 0, nil
}

type requiredFieldGap struct {
	peer  string
	group string // the group the peer is configured in, "" for a peer of its own
	path  []string
}

// requiredFieldGaps returns every ze:required field absent after inheritance.
func requiredFieldGaps(schema *config.Schema, bgpTree map[string]any) []requiredFieldGap {
	peerMap, ok := bgpTree["peer"].(map[string]any)
	if !ok {
		return nil
	}
	required, found := config.BGPPeerRequired(schema)
	// refuse-by-default: guards refuseIncompletePeers -- a schema with no list of BGP peers asks nothing of one
	if !found {
		return nil
	}

	peerNames := make([]string, 0, len(peerMap))
	for name := range peerMap {
		peerNames = append(peerNames, name)
	}
	slices.Sort(peerNames)

	var gaps []requiredFieldGap
	for _, peerName := range peerNames {
		peer, ok := peerMap[peerName].(map[string]any)
		if !ok {
			continue
		}
		for _, reqPath := range required {
			if !hasNestedValue(peer, reqPath) {
				group, _ := peer["group-name"].(string) // a peer of no group has none
				gaps = append(gaps, requiredFieldGap{peer: peerName, group: group, path: reqPath})
			}
		}
	}
	return gaps
}

// nameCollisionsKey carries detected peer/group name collisions from
// ResolveBGPTree to CheckRequiredFields (startup logging) and
// refuseUnusablePeers (commit/reload refusal). Consumers that forward the
// resolved map externally strip this key.
const nameCollisionsKey = "peer-group-name-collisions"

// peerGroupNameCollision records one BGP peer whose name matches a BGP group
// name. Per-peer plugin indices share one lookup namespace for peers and group
// templates, so the two names must be distinct.
type peerGroupNameCollision struct {
	name         string
	peerPath     string // "bgp peer <name>" or "bgp group <g> peer <name>"
	groupPath    string // "bgp group <name>"
	dynamicGroup bool
}

// fix answers the editor command that removes the colliding peer so the
// operator can recreate it under a distinct name (or rename the group).
func (c peerGroupNameCollision) fix() string {
	return "delete " + c.peerPath
}

// errorText explains the peer/group name collision, why it is refused, and the
// fix for commit, reload, and `ze config validate`.
func (c peerGroupNameCollision) errorText() string {
	var tb textbuf.Buffer
	return tb.Str("peer ").Str(c.peerPath).Str(" collides with group ").Str(c.groupPath).
		Str(": BGP peer and group names share one lookup namespace; rename ").
		Str(c.peerPath).Str(" or ").Str(c.groupPath).
		Str(" so peer and group names are distinct").String()
}

// doctorMessage explains the refusal for `ze doctor` under
// CodeDoctorBGPPeerGroupNameCollision.
func (c peerGroupNameCollision) doctorMessage() string {
	var tb textbuf.Buffer
	return tb.Str(c.peerPath).Str(" and ").Str(c.groupPath).
		Str(" stop `ze start`: peer and group share name ").Str(c.name).
		Str(", which collides in BGP's shared peer/group lookup namespace; rename ").
		Str(c.peerPath).Str(" or ").Str(c.groupPath).
		Str(" so peer and group names are distinct").String()
}

// peerGroupNameCollisions finds every BGP peer whose name equals any BGP group
// name in the same BGP block across tree (top-level `bgp` and every named
// network instance's `bgp` block), in deterministic config order.
func peerGroupNameCollisions(tree *config.Tree) []peerGroupNameCollision {
	if tree == nil {
		return nil
	}
	var collisions []peerGroupNameCollision
	for _, block := range config.BGPBlocks(tree) {
		collisions = append(collisions, peerGroupNameCollisionsInBlock(block)...)
	}
	return collisions
}

// peerGroupNameCollisionsInBlock finds every BGP peer whose name equals any
// BGP group name within one BGP block, naming paths with block.OperatorPath.
func peerGroupNameCollisionsInBlock(block config.BGPBlock) []peerGroupNameCollision {
	bgp := block.Tree
	if bgp == nil {
		return nil
	}
	groups := bgp.GetListOrdered("group")
	if len(groups) == 0 {
		return nil
	}
	groupDynamic := make(map[string]bool, len(groups))
	for _, groupEntry := range groups {
		fields := groupEntry.Value.ToMap()
		delete(fields, "peer")
		groupDynamic[groupEntry.Key] = config.IsDynamicBGPGroup(fields)
	}

	prefix := block.OperatorPath
	var collisions []peerGroupNameCollision
	for _, groupEntry := range groups {
		groupName := groupEntry.Key
		for _, peerEntry := range groupEntry.Value.GetListOrdered("peer") {
			peerName := peerEntry.Key
			if isDyn, exists := groupDynamic[peerName]; exists {
				collisions = append(collisions, peerGroupNameCollision{
					name:         peerName,
					peerPath:     prefix + " group " + groupName + " peer " + peerName,
					groupPath:    prefix + " group " + peerName,
					dynamicGroup: isDyn,
				})
			}
		}
	}
	for _, peerEntry := range bgp.GetListOrdered("peer") {
		peerName := peerEntry.Key
		if isDyn, exists := groupDynamic[peerName]; exists {
			collisions = append(collisions, peerGroupNameCollision{
				name:         peerName,
				peerPath:     prefix + " peer " + peerName,
				groupPath:    prefix + " group " + peerName,
				dynamicGroup: isDyn,
			})
		}
	}
	return collisions
}

func resolvedNameCollisions(bgpTree map[string]any) []peerGroupNameCollision {
	if bgpTree == nil {
		return nil
	}
	raw, ok := bgpTree[nameCollisionsKey]
	if !ok {
		return nil
	}
	collisions, _ := raw.([]peerGroupNameCollision)
	return collisions
}

func formatPeerGroupNameCollisions(collisions []peerGroupNameCollision) error {
	if len(collisions) == 0 {
		return nil
	}
	parts := make([]string, 0, len(collisions))
	for _, c := range collisions {
		parts = append(parts, c.errorText())
	}
	return fmt.Errorf("peer/group name collision: %s", strings.Join(parts, "; "))
}

func refusePeerGroupNameCollisions(bgpTree map[string]any) error {
	return formatPeerGroupNameCollisions(resolvedNameCollisions(bgpTree))
}

// refuseLeftOutPeersInTree refuses a tree that holds a peer or a dynamic group
// a start would leave out. It reads a pruned clone, so an inactive entry does
// not count and the caller's tree keeps it.
func refuseLeftOutPeersInTree(tree *config.Tree) error {
	if tree == nil {
		return nil
	}
	if !config.HasAnyBGPBlock(tree) {
		return nil
	}
	cloned := tree.Clone()
	if schema, err := config.YANGSchema(); err == nil {
		config.PruneInactive(cloned, schema)
	}
	if err := formatPeerGroupNameCollisions(peerGroupNameCollisions(cloned)); err != nil {
		return err
	}
	return config.RefuseBGPPeersInRanges(peersInRangesOf(cloned))
}

// CheckRequiredFields logs each missing peer setting, each peer/group name
// collision and each single peer inside a dynamic group's range, with the
// command that fixes it, under the codes of the bgp-peer-complete,
// bgp-peer-group-name-collision and bgp-peer-in-dynamic-range doctor checks. It
// refuses nothing itself: a commit, a reload and the rebuild `ze start` runs
// before it opens a session refuse what it logs (refuseUnusablePeers).
// opPath is the path of the bgp block (requiredFieldGap.fix).
func CheckRequiredFields(schema *config.Schema, bgpTree map[string]any, opPath string) error {
	for _, c := range resolvedNameCollisions(bgpTree) {
		configLogger().Error("peer and group share the same name: Ze refuses the configuration",
			"name", c.name,
			"peer", c.peerPath,
			"group", c.groupPath,
			"code", CodeDoctorBGPPeerGroupNameCollision,
			"fix", c.fix())
	}
	for _, p := range resolvedPeersInRanges(bgpTree) {
		configLogger().Error("the address of a single peer is inside the range of a dynamic group: Ze refuses the configuration",
			"peer", config.FormatEditPath(p.PeerPath()),
			"address", p.Address.String(),
			"group", p.GroupText(),
			"range", p.Range.String(),
			"code", CodeDoctorBGPPeerInDynamicRange,
			"fix", p.Fix())
	}
	dropLeftOutKeys(bgpTree)
	logPeerHolds(resolvedPeerHolds(bgpTree))
	for _, gap := range requiredFieldGaps(schema, bgpTree) {
		configLogger().Error("incomplete peer definition: the peer is not started",
			"peer", gap.peer,
			"missing", textbuf.Join(gap.path, "/"),
			"code", reactor.CodeDoctorBGPPeerIncomplete,
			"fix", gap.fix(opPath))
	}
	return nil
}

// fix answers the set command that supplies the missing value of g. opPath is the
// path of the bgp block the peer is in: "bgp", or "network instance <name> bgp".
func (g requiredFieldGap) fix(opPath string) string {
	var tb textbuf.Buffer
	tb.Str("set ").Str(opPath)
	if g.group != "" {
		tb.Str(" group ").Str(g.group)
	}
	tb.Str(" peer ").Str(g.peer)
	for _, segment := range g.path {
		tb.Byte(' ').Str(segment)
	}
	return tb.Str(" <value>").String()
}

// refuseUnusablePeers judges a configuration before the reactor takes its peers. A name
// a peer and a group share, and a single peer in the range of a dynamic group, are
// always refused. A peer that lacks a setting is refused in a candidate alone
// (refuseIncompletePeers): what ze already ran holds one that the start left down. opPath
// is the path of the bgp block (requiredFieldGap.fix).
func refuseUnusablePeers(schema *config.Schema, bgpTree map[string]any, opPath string, ran bool) error {
	if err := refusePeerGroupNameCollisions(bgpTree); err != nil {
		return err
	}
	if err := config.RefuseBGPPeersInRanges(resolvedPeersInRanges(bgpTree)); err != nil {
		return err
	}
	if ran {
		return nil
	}
	return refuseIncompletePeers(schema, bgpTree, opPath)
}

// refuseIncompletePeers prevents a commit or reload from replacing working peers with a
// candidate that the tolerant startup parser would skip.
func refuseIncompletePeers(schema *config.Schema, bgpTree map[string]any, opPath string) error {
	gaps := requiredFieldGaps(schema, bgpTree)
	if len(gaps) == 0 {
		return nil
	}
	missing := make([]string, 0, len(gaps))
	for _, gap := range gaps {
		missing = append(missing, gap.peer+":"+textbuf.Join(gap.path, "/"))
	}
	return opererr.New("incomplete peer definition: "+strings.Join(missing, ", "),
		"a BGP session cannot start without this setting, so Ze keeps the configuration it was running",
		gaps[0].fix(opPath))
}

// hasNestedValue checks if a map has a non-empty value at the given path.
func hasNestedValue(m map[string]any, path []string) bool {
	current := m
	for i, key := range path {
		val, exists := current[key]
		if !exists {
			return false
		}
		if i == len(path)-1 {
			s, ok := val.(string)
			return !ok || s != ""
		}
		next, ok := val.(map[string]any)
		if !ok {
			return false
		}
		current = next
	}
	return false
}

// checkDuplicateRemoteIPs checks that no two peers share the same connection > remote > ip value.
// Peers without a connection > remote > ip are skipped (they will fail mandatory field validation elsewhere).
//
// A link-local address with no interface is on the interface of connection > local > ip,
// so it is also compared with that interface: `fe80::1` with the local address
// `fe80::2%eth1` is the neighbor `fe80::1%eth1`. The text stays compared too, because the
// reactor keeps one peer for each address as it is written. An interface written by its
// name and by its index is found at the binding boundary only (validatePeerTransportsLocked).
func checkDuplicateRemoteIPs(peerMap map[string]any) error {
	type holder struct{ peer, ip string }
	seen := make(map[string]holder) // remote IP, as written and on its interface -> first peer
	for peerName, v := range peerMap {
		peer, ok := v.(map[string]any)
		if !ok {
			continue
		}
		ip, ok := config.BGPRemoteIP(peer)
		if !ok {
			continue
		}
		scoped := scopedRemoteIP(peer, ip)
		for _, address := range []string{ip, scoped} {
			first, exists := seen[address]
			if !exists {
				continue
			}
			if first.ip == ip {
				return fmt.Errorf("duplicate remote IP %s in peer %s (already used by peer %s)", ip, peerName, first.peer)
			}
			return fmt.Errorf("duplicate remote IP %s in peer %s (already used by peer %s, which writes it %s): a link-local remote ip that names no interface is on the interface of its local ip",
				ip, peerName, first.peer, first.ip)
		}
		seen[ip] = holder{peer: peerName, ip: ip}
		seen[scoped] = seen[ip]
	}
	return nil
}

// scopedRemoteIP answers ip, the connection > remote > ip of the resolved peer, with the
// interface that a link-local address takes from connection > local > ip. Any other text
// comes back as it is written.
func scopedRemoteIP(peer map[string]any, ip string) string {
	remote, err := netip.ParseAddr(ip)
	if err != nil {
		return ip // the parse of the peer refuses it
	}
	if !remote.IsLinkLocalUnicast() {
		return ip
	}
	connection, ok := peer["connection"].(map[string]any)
	if !ok {
		return ip
	}
	local, ok := connection["local"].(map[string]any)
	if !ok {
		return remote.String()
	}
	text, ok := local["ip"].(string)
	if !ok {
		return remote.String()
	}
	source, err := netip.ParseAddr(text)
	if err != nil {
		return remote.String() // "auto" names no interface
	}
	return bgptypes.NeighborAddress(remote, source).String()
}

// Note: validateAndTrackPeerName was removed. Peer name validation is now done
// directly in the resolve loops since the name IS the list key, not a field in resolved.

// reservedPeerNames contains the names a peer must not take. A bgp `peer`
// container declares each one as a keyword.
//
// reservedPeerNames prevents peer names from colliding with subcommands under a
// BGP `peer` container.
//
// `show bgp peer` (the peer rows) declares no child command: one word after it
// is the peer selector (`show bgp peer edge1` runs as
// `show bgp peer | limit name edge1`) and its views are pipes, so no BGP `peer`
// subcommand currently collides with a peer name slot. The remaining names are
// reserved more widely than strict ambiguity: a peer named after a peer
// subcommand still reads as one even where the mandatory selector keeps the
// parse unambiguous.
//
// This map is a copy of what the merged command tree declares, so it names its
// source. TestReservedPeerNamesSyncWithRPCs (loader_test.go) reads that tree and
// refuses the map in both directions.
var reservedPeerNames = map[string]bool{
	"pause": true, "resume": true, "flush": true, "teardown": true,
	"refresh": true, "borr": true, "eorr": true,
	"clear": true, "plugin": true, "prefix": true,
}

func validatePeerName(name string) error {
	if name == "*" {
		return fmt.Errorf("invalid peer name %q: reserved wildcard", name)
	}
	if err := naming.ValidateNodeName("peer", name, selector.PeerNameLenMax); err != nil {
		return err
	}
	if !format.IsJSONSafe(name) {
		return fmt.Errorf("invalid peer name %q: contains characters requiring JSON escaping", name)
	}
	if reservedPeerNames[name] {
		return fmt.Errorf("invalid peer name %q: conflicts with \"peer\" subcommand", name)
	}
	if _, err := netip.ParseAddr(name); err == nil {
		return fmt.Errorf("invalid peer name %q: must not be a valid IP address", name)
	}
	if strings.HasPrefix(name, "dyn-") {
		return fmt.Errorf("invalid peer name %q: dyn- prefix is reserved for dynamic peers", name)
	}
	return nil
}

func validateGroupName(name string) error {
	if name == "" {
		return errInvalidGroupNameMustNotBe
	}
	if err := naming.ValidateNodeName("group", name, selector.PeerNameLenMax); err != nil {
		return err
	}
	if !format.IsJSONSafe(name) {
		return fmt.Errorf("invalid group name %q: contains characters requiring JSON escaping", name)
	}
	return nil
}

// cloneScalarOrSlice returns a defensive copy for slice values so peer and
// group layers never share a mutable backing array.
func cloneScalarOrSlice(v any) any {
	switch s := v.(type) {
	case []string:
		return slices.Clone(s)
	case []any:
		return slices.Clone(s)
	default:
		return v
	}
}

// deepCopyMap returns a deep copy of a map, recursively copying nested maps
// and cloning slice values.
func deepCopyMap(src map[string]any) map[string]any {
	dst := make(map[string]any, len(src))
	for k, v := range src {
		if m, ok := v.(map[string]any); ok {
			dst[k] = deepCopyMap(m)
		} else {
			dst[k] = cloneScalarOrSlice(v)
		}
	}
	return dst
}

// deepMergeMaps recursively merges src into dst without schema replace-whole metadata.
// For leaf values (non-map), src overwrites dst.
// For map values, keys are merged recursively so both sides contribute.
// If cumulative is non-nil, keys whose dot-path is in the set accumulate
// slice values (append) instead of replacing them. Used for ze:cumulative
// leaf-lists like filter tag/strip that must gather values from all config levels.
func deepMergeMaps(dst, src map[string]any, cumulative map[string]bool) {
	deepMergeAt(dst, src, cumulative, "", nil)
}

// deepMergeMapsWithSchema recursively merges src into dst, walking schema in
// lockstep so containers, keyed list entries, and leaf-lists marked
// ze:replace-whole replace inherited values wholesale instead of deep-merging.
func deepMergeMapsWithSchema(dst, src map[string]any, cumulative map[string]bool, schema config.Node) {
	deepMergeAt(dst, src, cumulative, "", schema)
}

// childSchemaNode answers the schema node for key under parent when parent
// carries child definitions.
func childSchemaNode(parent config.Node, key string) (config.Node, bool) {
	cp, ok := parent.(config.ChildProvider)
	if !ok {
		return nil, false
	}
	child := cp.Get(key)
	if child == nil {
		return nil, false
	}
	return child, true
}

// toAnySlice converts []any, []string, or a bare string to []any.
// Returns nil if the value is not a slice or string type.
func toAnySlice(v any) []any {
	switch s := v.(type) {
	case []any:
		return s
	case []string:
		result := make([]any, len(s))
		for i, val := range s {
			result[i] = val
		}
		return result
	case string:
		return []any{s}
	}
	return nil
}

// deepMergeAt is the recursive worker for deepMergeMaps and
// deepMergeMapsWithSchema, tracking the path prefix for cumulative key lookups
// and walking schema in lockstep for ze:replace-whole nodes. Bounded by the
// depth of the parsed config tree.
func deepMergeAt(dst, src map[string]any, cumulative map[string]bool, prefix string, schema config.Node) {
	for k, srcVal := range src {
		path := k
		if prefix != "" {
			path = config.AppendPath(prefix, k)
		}
		childSchema, _ := childSchemaNode(schema, k)

		srcMap, srcIsMap := srcVal.(map[string]any)
		if !srcIsMap {
			// Cumulative: append slices instead of replacing, unless the schema
			// explicitly marks the node ze:replace-whole.
			// ToMap() produces []string for multiValues, JSON round-trip produces []any.
			// Handle both types uniformly by converting to []any for accumulation.
			if cumulative[path] && !config.IsReplaceWhole(childSchema) {
				srcSlice := toAnySlice(srcVal)
				dstSlice := toAnySlice(dst[k])
				if srcSlice != nil && dstSlice != nil {
					// A fresh slice, never an append in place: dst's slice can
					// share its backing array with a sibling's, and an append
					// with spare capacity overwrites what the sibling holds.
					merged := make([]any, 0, len(dstSlice)+len(srcSlice))
					merged = append(merged, dstSlice...)
					dst[k] = append(merged, srcSlice...)
					continue
				}
			}
			dst[k] = cloneScalarOrSlice(srcVal)
			continue
		}
		dstMap, dstIsMap := dst[k].(map[string]any)
		if !dstIsMap {
			// dst holds no map here, so it takes a COPY of src's. Assigning
			// src's map would leave dst ALIASING it, and the next merge into
			// dst would write through into src, corrupting the shared group map
			// inherited by sibling peers.
			dst[k] = deepCopyMap(srcMap)
			continue
		}
		if listNode, isList := childSchema.(*config.ListNode); isList {
			if listNode.KeyName == "" {
				mergeKeylessListEntries(dstMap, srcMap)
			} else {
				mergeListEntries(dstMap, srcMap, cumulative, path, listNode)
			}
			continue
		}
		if config.IsReplaceWhole(childSchema) {
			dst[k] = deepCopyMap(srcMap)
			continue
		}
		// Both are maps -- recurse.
		deepMergeAt(dstMap, srcMap, cumulative, path, childSchema)
	}
}

// mergeListEntries merges keyed entries of a YANG list from src into dst.
// Sibling entries present in dst and absent from src stay inherited. For each
// entry present in src, a list marked ze:replace-whole replaces dst's entry
// map wholesale; otherwise the entry's child fields merge recursively against
// listNode's schema.
func mergeListEntries(dst, src map[string]any, cumulative map[string]bool, prefix string, listNode *config.ListNode) {
	for entryKey, srcEntry := range src {
		entryPath := config.AppendPath(prefix, entryKey)
		srcEntryMap, srcIsMap := srcEntry.(map[string]any)
		if !srcIsMap {
			dst[entryKey] = cloneScalarOrSlice(srcEntry)
			continue
		}
		dstEntryMap, dstIsMap := dst[entryKey].(map[string]any)
		if !dstIsMap {
			dst[entryKey] = deepCopyMap(srcEntryMap)
			continue
		}
		if listNode.ReplaceWhole {
			dst[entryKey] = deepCopyMap(srcEntryMap)
			continue
		}
		deepMergeAt(dstEntryMap, srcEntryMap, cumulative, entryPath, listNode)
	}
}

// mergeKeylessListEntries accumulates entries of a keyless YANG list (such as
// bgp/update) across inheritance layers under non-colliding keys rather than
// field-merging distinct entries that happened to share a synthetic key like
// "default".
func mergeKeylessListEntries(dst, src map[string]any) {
	keys := make([]string, 0, len(src))
	for k := range src {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	var tb textbuf.Buffer
	for _, entryKey := range keys {
		srcEntry := src[entryKey]
		var copied any
		if srcEntryMap, ok := srcEntry.(map[string]any); ok {
			copied = deepCopyMap(srcEntryMap)
		} else {
			copied = cloneScalarOrSlice(srcEntry)
		}
		if _, exists := dst[entryKey]; !exists {
			dst[entryKey] = copied
			continue
		}
		base := entryKey
		if hash := strings.LastIndexByte(base, '#'); hash > 0 {
			if _, err := strconv.Atoi(base[hash+1:]); err == nil {
				base = base[:hash]
			}
		}
		for n := int64(1); ; n++ {
			candidate := tb.Reset().Str(base).Byte('#').Int(n).String()
			if _, exists := dst[candidate]; !exists {
				dst[candidate] = copied
				break
			}
		}
	}
}
