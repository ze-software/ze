// Design: docs/architecture/core-design.md -- ExaBGP migration orchestration
// Detail: env.go -- ExaBGP env file migration
// Detail: migrate_bus.go -- bus endpoint emission and capability flags for ExaBGP processes
// Detail: migrate_routes.go -- route conversion to Ze update blocks
// Detail: migrate_family.go -- family and nexthop syntax conversion
// Detail: migrate_serialize.go -- config tree serialization
// Detail: migrate_defaults.go -- ExaBGP defaults the migration states
// Detail: migrate_md5_ip.go -- the local address of a neighbor that states md5-ip
// Detail: migrate_next_hop_self.go -- next-hop self, where ExaBGP's self is not the session address
// Detail: migrate_neighbor_options.go -- ExaBGP 4.2/5.0/6.0 neighbor options and boolean parsing

// Package migration converts ExaBGP configuration to Ze format.
package migration

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/exabgp/bridge"
)

// ErrNilTree is returned when a nil tree is passed.
var ErrNilTree = errors.New("nil tree")

// configTrue represents the string value "true" used in config trees.
const configTrue = "true"

// configFalse represents the string value "false" used in config trees.
const configFalse = "false"

// ExternalProcess describes an ExaBGP process that must be handled
// by the exabgp wrapper (not convertible to a Ze plugin because
// ExaBGP uses stdout text API, Ze uses YANG RPC over socket pairs).
type ExternalProcess struct {
	Name   string // Original process name (e.g., "service-watchdog")
	RunCmd string // Run command (e.g., "./run/watchdog.run")
}

// MigrateResult holds the outcome of ExaBGP->ZeBGP migration.
type MigrateResult struct {
	Tree        *config.Tree      // Transformed tree
	RIBInjected bool              // True if RIB plugin was auto-injected
	Warnings    []string          // Non-fatal issues found
	Processes   []ExternalProcess // ExaBGP processes (handled by wrapper, not Ze)
}

// MigrateOptions controls process-level behavior of MigrateFromExaBGPWithOptions.
type MigrateOptions struct {
	// IgnoreProcessEnv disables reading ambient process environment variables
	// (such as exabgp.api.version). Remote daemon RPC handlers set this so the
	// daemon's own environment never leaks into an operator's migration output.
	IgnoreProcessEnv bool
}

// MigrateFromExaBGP converts an ExaBGP config tree to ZeBGP format.
//
// Transformations applied:
//   - neighbor -> bgp { group <group> { peer <name> { ... } } }
//   - process -> bus { endpoint <name> { external { run "ze exabgp plugin ..."; } } }
//   - api { processes [...] } -> endpoint receive/send bus filters and --form / capability flags
//   - capability { route-refresh; } -> capability { route-refresh enable; }
//   - template { neighbor X { } } + inherit X -> expanded peer
//   - Every migrated peer carries explicit import and export accept policies
//   - If GR, route-refresh, or API processes: declare bus > endpoint bgp-rib { internal bgp-rib; }
func MigrateFromExaBGP(tree *config.Tree) (*MigrateResult, error) {
	return MigrateFromExaBGPWithOptions(tree, MigrateOptions{})
}

// MigrateFromExaBGPWithOptions converts an ExaBGP config tree to ZeBGP format
// using the supplied migration options.
func MigrateFromExaBGPWithOptions(tree *config.Tree, opts MigrateOptions) (*MigrateResult, error) {
	if tree == nil {
		return nil, ErrNilTree
	}

	result := &MigrateResult{
		Tree: config.NewTree(),
	}
	ledger := newConsumptionLedger()

	// Collect templates for inheritance expansion.
	templates := collectTemplatesWithLedger(tree, ledger)

	// Check if we need the RIB endpoint.
	if needsRIBPlugin(tree) {
		result.RIBInjected = true
		ensureInternalEndpoint(result.Tree, ribPluginName)
	}

	// Migrate ExaBGP process definitions -> external bus endpoint metadata.
	processes, endpointNames := migrateProcesses(tree, result, ledger)
	consumeExaBGPAPIVersion(tree, ledger)

	// Migrate neighbors -> peers (with template expansion) and emit script endpoints.
	if err := migrateNeighbors(tree, result, processes, endpointNames, templates, ledger); err != nil {
		return nil, err
	}

	// Copy other top-level items (excluding templates - they're expanded)
	copyOtherItems(tree, result)

	// Refuse any input node that no translator, no-op, or documented-difference
	// notice consumed.
	if err := ledger.check(tree, ""); err != nil {
		return nil, err
	}

	// ExaBGP builds UPDATEs per-peer with no cross-peer sharing.
	// Disable update groups to preserve this behavior in migrated configs.
	injectUpdateGroupsDisabled(result.Tree)

	return result, nil
}

// collectTemplates extracts template definitions for inheritance expansion.
// Returns map of template name -> neighbor tree. A template is filed under
// the name the operator wrote, which is the name an `inherit` statement
// gives, never under the storage key of its entry.
func collectTemplates(tree *config.Tree) map[string]*config.Tree {
	return collectTemplatesWithLedger(tree, nil)
}

func collectTemplatesWithLedger(tree *config.Tree, ledger *consumptionLedger) map[string]*config.Tree {
	templates := make(map[string]*config.Tree)

	tmpl := tree.GetContainer("template")
	if tmpl == nil {
		return templates
	}
	ledger.markContainer(tree, "template")

	// Templates contain neighbor definitions. Each inherited template's nodes
	// are audited after expansion into every inheriting neighbor's tree.
	for _, entry := range tmpl.GetListOrdered("neighbor") {
		ledger.markListEntry(tmpl, "neighbor", entry.Key)
		ledger.markSubtree(entry.Value)
		templates[tmpl.ListEntryKey("neighbor", entry.Key)] = entry.Value
	}

	return templates
}

// needsRIBPlugin checks if the config requires a RIB plugin.
// ZeBGP delegates RIB to plugins, so features requiring state storage need one.
// A template counts as a neighbor, because its blocks are expanded into the
// neighbors that inherit it.
func needsRIBPlugin(tree *config.Tree) bool {
	if tree == nil {
		return false
	}

	for _, neighborTree := range tree.GetList("neighbor") {
		if neighborNeedsRIB(neighborTree) {
			return true
		}
	}
	for _, neighborTree := range collectTemplates(tree) {
		if neighborNeedsRIB(neighborTree) {
			return true
		}
	}

	return false
}

// neighborNeedsRIB reports whether one ExaBGP neighbor relies on state that
// only ze's RIB plugin keeps.
func neighborNeedsRIB(neighborTree *config.Tree) bool {
	if cap := neighborTree.GetContainer("capability"); cap != nil {
		// graceful-restart requires RIB for state storage.
		// Can be: graceful-restart; or graceful-restart 120; or graceful-restart { ... }.
		if cap.GetContainer("graceful-restart") != nil {
			return true
		}
		if v, ok := cap.GetFlex("graceful-restart"); ok && !isExaBGPDisabledValue(v) {
			return true
		}
		// route-refresh requires RIB for refresh response.
		if v, ok := cap.GetFlex("route-refresh"); ok && !isExaBGPDisabledValue(v) {
			return true
		}
	}

	// A neighbor fed by a process still loads bgp-rib so sent-history route
	// refresh answers (flush adj-rib out / RFC 2918 ROUTE-REFRESH on peers
	// keeping `rib { from enable; }`) and graceful restart remain available;
	// direct script routes survive reconnects in the reactor's own direct
	// record rather than only in bgp-rib. A neighbor can carry several api
	// blocks, named or anonymous (exabgp.yang, list api).
	for _, api := range neighborTree.GetList("api") {
		if len(extractProcessList(api, "processes")) > 0 {
			return true
		}
		if len(extractProcessList(api, processesMatchField)) > 0 {
			return true
		}
	}

	// adj-rib-out true retains sent routes for flush/clear/show adj-rib out
	// and reconnect/route-refresh replay, which requires bgp-rib.
	if raw, ok := neighborTree.GetFlex(adjRIBOutLeaf); ok {
		if enabled, err := parseExaBGPBool(adjRIBOutLeaf, raw); err == nil && enabled {
			return true
		}
	}

	// ZeBGP-style process bindings (ExaBGP tree format) feed a process too.
	return len(neighborTree.GetList("process")) > 0
}

// migrateProcesses extracts ExaBGP process definitions so each becomes an
// external bus endpoint running `ze exabgp plugin` (E-1).
//
// Every leaf of the ExaBGP process block that changes what ze does is carried:
// `run` (the program and all its arguments), `respawn`, `encoder` and `on-exit`.
//
// It returns the ordered migrated processes and a map from each ExaBGP process
// name to the sanitized bus endpoint name chosen by endpointProcessNames.
func migrateProcesses(tree *config.Tree, result *MigrateResult, ledger *consumptionLedger) (processes []migratedProcess, endpointNames map[string]string) {
	processes = make([]migratedProcess, 0, 2)
	carried := make([]string, 0, 2)
	for _, entry := range tree.GetListOrdered("process") {
		if len(entry.Value.GetSlice("run")) > 0 {
			carried = append(carried, entry.Key)
		}
	}
	endpointNames = endpointProcessNames(carried)
	for _, entry := range tree.GetListOrdered("process") {
		// ExaBGP runs the program with every word after it as its argv, with no
		// shell; the endpoint `run` leaf is a shell command line, so the argv
		// is joined with bridge.JoinCommandLine to preserve every argument.
		argv := entry.Value.GetSlice("run")
		if len(argv) == 0 {
			continue
		}
		ledger.markListEntry(tree, "process", entry.Key)
		ledger.markValue(entry.Value, "run")
		if _, ok := entry.Value.Get("encoder"); ok {
			ledger.markValue(entry.Value, "encoder")
		}
		if _, ok := entry.Value.Get("respawn"); ok {
			ledger.markValue(entry.Value, "respawn")
		}
		if _, ok := entry.Value.Get("on-exit"); ok {
			ledger.markValue(entry.Value, "on-exit")
		}
		runCmd := bridge.JoinCommandLine(argv)
		result.Processes = append(result.Processes, ExternalProcess{
			Name:   entry.Key,
			RunCmd: runCmd,
		})
		encoder, err := exabgpEncoder(entry.Value)
		if err != nil {
			var wb textbuf.Buffer
			result.Warnings = append(result.Warnings, wb.Str("process ").Str(entry.Key).Str(": ").Err(err).String())
		}
		endpointName := endpointNames[entry.Key]
		if endpointName != entry.Key {
			result.Warnings = append(result.Warnings, renamedProcessWarning(entry.Key, endpointName))
		}
		processes = append(processes, migratedProcess{
			OrigName:     entry.Key,
			EndpointName: endpointName,
			RunCmd:       runCmd,
			Respawn:      exabgpRespawn(entry.Value),
			Encoder:      encoder,
			OnExit:       exabgpOnExit(entry.Value),
		})
	}
	return processes, endpointNames
}

// exabgpOnExit reads a process block's `on-exit` leaf as written. ExaBGP
// accepts `keep` and `withdraw`; any other word is carried as it is, so the ze
// config refuses it by name at load rather than the migration dropping it.
func exabgpOnExit(process *config.Tree) string {
	value, ok := process.Get("on-exit")
	if !ok {
		return ""
	}
	return strings.ToLower(strings.Trim(value, `"';`))
}

// exabgpEncoder reads a process block's `encoder` leaf.
//
// An absent leaf answers EncoderUnspecified, and the endpoint's `run` line
// omits `--encoder`, leaving the `ze exabgp plugin` wrapper's default (`text`)
// in place.
//
// A word that names neither format is reported as a warning and `--encoder` is
// left unwritten, so the migrated config states no encoder rather than an
// invented one.
func exabgpEncoder(process *config.Tree) (bridge.Encoder, error) {
	value, ok := process.Get("encoder")
	if !ok {
		return bridge.EncoderUnspecified, nil
	}
	return bridge.ParseEncoder(strings.ToLower(strings.Trim(value, `"';`)))
}

// exabgpRespawn reads a process block's `respawn` leaf. ExaBGP restarts a
// process that exits unless the block turns it off
// (src/exabgp/configuration/process/__init__.py, `'respawn': True`).
func exabgpRespawn(process *config.Tree) bool {
	value, ok := process.Get("respawn")
	if !ok {
		return true
	}
	return exabgpBoolean(value)
}

// exabgpFalse are the words an ExaBGP config writes to turn a flag OFF. Every
// other word, the bare keyword included, turns it on.
var exabgpFalse = []string{"false", capabilityDisable, "no"}

// exabgpBoolean reads one ExaBGP flag value. It is the one place the OFF
// vocabulary is written down, so the respawn leaf and an api block's event
// grants cannot disagree about what `disable` means.
func exabgpBoolean(value string) bool {
	return !slices.Contains(exabgpFalse, strings.ToLower(strings.Trim(value, `"';`)))
}

// migrateNeighbors converts ExaBGP neighbors to ZeBGP peers inside groups.
// Peers are grouped by their ExaBGP template name. Peers without a template
// go into a "default" group.
func migrateNeighbors(
	tree *config.Tree,
	result *MigrateResult,
	processes []migratedProcess,
	endpointNames map[string]string,
	templates map[string]*config.Tree,
	ledger *consumptionLedger,
) error {
	// Track which group each peer belongs to.
	groups := make(map[string]*config.Tree) // group name -> group tree

	endpoints := newScriptEndpointSet(processes)
	var peerPaths []string

	// Counter for generating peer names when no description is available,
	// plus global peer-name uniqueness tracking across all groups and a
	// template-expansion route budget to prevent memory amplification.
	peerCounter := 0
	usedPeerNames := make(map[string]bool)
	templateRouteCounts := countTemplateRoutes(templates)
	expandedRoutes := 0

	// Use ordered iteration for deterministic output.
	for _, entry := range tree.GetListOrdered("neighbor") {
		ledger.markListEntry(tree, "neighbor", entry.Key)
		// The address as the operator wrote it, not the storage key of the entry.
		addr := tree.ListEntryKey("neighbor", entry.Key)
		neighborTree := entry.Value

		// Determine which group this peer belongs to: the template it
		// inherits, the first one listed when it inherits several.
		groupName := "default"
		if inherited := neighborTree.GetSlice(inheritLeaf); len(inherited) > 0 {
			ledger.markValue(neighborTree, inheritLeaf)
			groupName = sanitizeGroupName(inherited[0])
			for _, tmplName := range inherited {
				expandedRoutes += templateRouteCounts[tmplName]
				if expandedRoutes > maxTemplateExpandedRoutes {
					return fmt.Errorf("neighbor %s: template expansion exceeds %d routes; reduce template reuse or split the configuration",
						addr, maxTemplateExpandedRoutes)
				}
			}
		}

		// Check for template inheritance and expand if found.
		expandedTree, err := expandInheritance(addr, neighborTree, templates, result)
		if err != nil {
			return err
		}
		if len(expandedTree.GetSlice(inheritLeaf)) > 0 {
			ledger.markValue(expandedTree, inheritLeaf)
		}

		// ExaBGP `peer-address` overrides the neighbor block header address as
		// the effective remote peer address.
		effectiveAddr := addr
		if pa, ok := expandedTree.Get(peerAddressLeaf); ok {
			ledger.markValue(expandedTree, peerAddressLeaf)
			resolvedAddr, err := resolvePeerAddress(pa)
			if err != nil {
				return fmt.Errorf("neighbor %s: %w", addr, err)
			}
			effectiveAddr = resolvedAddr
		}

		// Derive a globally unique, YANG-valid peer name.
		peerName := uniquePeerName(expandedTree, &peerCounter, usedPeerNames)

		// Convert neighbor to peer.
		peer, err := migrateSingleNeighbor(expandedTree, effectiveAddr, peerName, result, ledger)
		if err != nil {
			return fmt.Errorf("neighbor %s: %w", addr, err)
		}

		// Store the effective neighbor IP address as connection > remote > ip.
		peerRemoteEndpoint(peer).Set("ip", effectiveAddr)

		// A watchdog-controlled route needs the bgp-watchdog endpoint loaded.
		if peerHasWatchdogRoute(peer) {
			ensureInternalEndpoint(result.Tree, watchdogPluginName)
		}

		// Collect ExaBGP api / process bindings for bus endpoint filters and
		// virtual session capability options.
		bound, err := collectProcessBindingsWithLedger(expandedTree, endpointNames, result.Processes, ledger)
		if err != nil {
			return fmt.Errorf("neighbor %s: %w", addr, err)
		}
		var pathBuf textbuf.Buffer
		peerPath := pathBuf.Str("/bgp/group/").Str(groupName).Str("/peer/").Str(peerName).String()
		peerPaths = append(peerPaths, peerPath)
		if err := endpoints.record(peerPath, effectiveAddr, extractNeighborCaps(expandedTree, effectiveAddr), bound); err != nil {
			return err
		}

		// Audit the expanded neighbor tree so any untranslated node from either
		// the neighbor or an inherited template is refused with its ExaBGP path.
		var neighborPrefix textbuf.Buffer
		neighborPrefix.Str("neighbor ").Str(addr)
		if err := ledger.check(expandedTree, neighborPrefix.String()); err != nil {
			return err
		}
		if expandedTree != neighborTree {
			ledger.markSubtree(neighborTree)
		}

		// Any route an API process announces can name a watchdog
		// (`announce route ... watchdog <name>`, ExaBGP c43f90f79), and the
		// translator hands such a route to bgp-watchdog, which sends it.
		if len(bound) > 0 {
			ensureInternalEndpoint(result.Tree, watchdogPluginName)
		}

		// RFC 8955 Section 4 keeps FlowSpec MP_REACH next-hop length at 0 by
		// default. Preserve ExaBGP's draft-simpson 0x0800 next-hop behavior on
		// migrated peers that carry a Simpson static route or serve an API
		// process on a FlowSpec family.
		if peerNeedsFlowSpecRedirectNextHop(peer, len(bound) > 0) {
			peerSession(peer).Set(zeFlowRedirectNextHopLeaf, configTrue)
		}

		// Get or create group tree.
		groupTree, ok := groups[groupName]
		if !ok {
			groupTree = config.NewTree()
			groups[groupName] = groupTree
		}

		// Add peer to group using derived name (not IP address).
		groupTree.AddListEntry("peer", peerName, peer)
	}

	// Add all groups to result tree (sorted for deterministic output).
	sortedGroupNames := make([]string, 0, len(groups))
	for name := range groups {
		sortedGroupNames = append(sortedGroupNames, name)
	}
	slices.Sort(sortedGroupNames)
	for _, name := range sortedGroupNames {
		result.Tree.AddListEntry("group", name, groups[name])
	}

	endpoints.write(result.Tree, endpointNames)
	writeConvertedPeerParticipants(result.Tree, peerPaths)
	if len(processes) > 0 || len(peerPaths) > 0 {
		result.Warnings = append(result.Warnings, migratedRIBWarning)
	}
	return nil
}

// processGrant is what ONE neighbor's binding says about ONE ExaBGP process:
// the process it names, and the events it grants it.
//
// Selected says the binding STATED an event selection, which an `api` block
// always does and a ze-native `process` block never does. An empty Events with
// Selected true is a neighbor that feeds the script no event, which ExaBGP
// writes as `api { processes [ p ]; }` with no direction block. An empty Events
// with Selected false states nothing, and a script any such binding reaches
// omits its endpoint bus filters to keep the registered wiring.
type processGrant struct {
	Name     string
	Events   []string
	Selected bool
}

// maxTemplateExpandedRoutes bounds total routes materialized across template
// inheritance in one migration call so a small crafted config (one large
// template inherited by thousands of neighbors) cannot OOM a running daemon.
const maxTemplateExpandedRoutes = 50000

// maxPeerNodeNameLen matches Ze's BGP peer and group node-name limit.
const maxPeerNodeNameLen = 255

// reservedMigratedPeerNames are CLI subcommand keywords that ResolveBGPTree
// refuses as BGP peer names.
var reservedMigratedPeerNames = map[string]bool{
	"all":        true,
	"clear":      true,
	"counters":   true,
	"detail":     true,
	"flush":      true,
	"help":       true,
	"list":       true,
	"neighbors":  true,
	"peers":      true,
	"plugin":     true,
	"prefix":     true,
	"rib":        true,
	"statistics": true,
	"status":     true,
	"summary":    true,
}

// countTemplateRoutes returns the route count stored in each template so
// migrateNeighbors can enforce maxTemplateExpandedRoutes before cloning.
func countTemplateRoutes(templates map[string]*config.Tree) map[string]int {
	counts := make(map[string]int, len(templates))
	for name, tmpl := range templates {
		n := 0
		if static := tmpl.GetContainer("static"); static != nil {
			n += len(static.GetListOrdered("route"))
		}
		if announce := tmpl.GetContainer("announce"); announce != nil {
			n += len(announce.GetListOrdered("route"))
			for _, afi := range []string{afiIPv4, afiIPv6, "l2vpn"} {
				afiBlock := announce.GetContainer(afi)
				if afiBlock == nil {
					continue
				}
				for _, listName := range afiBlock.ListNames() {
					n += len(afiBlock.GetListOrdered(listName))
				}
				for _, mvName := range afiBlock.MultiValueNames() {
					n += len(afiBlock.GetMultiValues(mvName))
				}
			}
		}
		if flow := tmpl.GetContainer("flow"); flow != nil {
			n += len(flow.GetListOrdered("route"))
		}
		if l2vpn := tmpl.GetContainer("l2vpn"); l2vpn != nil {
			n += len(l2vpn.GetListOrdered(safiVPLS))
			n += len(l2vpn.GetMultiValues(safiVPLS))
		}
		counts[name] = n
	}
	return counts
}

// uniquePeerName derives a globally unique, YANG-valid BGP peer name that
// never collides with another peer, a reserved CLI keyword, or the `dyn-`
// dynamic-peer prefix.
func uniquePeerName(neighborTree *config.Tree, counter *int, used map[string]bool) string {
	base := derivePeerName(neighborTree, counter)
	if reservedMigratedPeerNames[strings.ToLower(base)] || strings.HasPrefix(strings.ToLower(base), "dyn-") {
		base = "peer-" + base
	}
	base = truncateASCII(base, maxPeerNodeNameLen)
	candidate := base
	for suffix := 2; used[candidate]; suffix++ {
		var mark textbuf.Buffer
		mark.Byte('-').Int(int64(suffix))
		markStr := mark.String()
		prefixLen := max(1, maxPeerNodeNameLen-len(markStr))
		candidate = truncateASCII(base, prefixLen) + markStr
	}
	used[candidate] = true
	return candidate
}

// sanitizeGroupName turns an ExaBGP template name into a YANG-valid BGP group
// name, falling back to "default" when no valid characters remain.
func sanitizeGroupName(name string) string {
	sanitized := sanitizePeerName(strings.Trim(name, `"'`))
	if sanitized == "" {
		return "default"
	}
	return truncateASCII(sanitized, maxPeerNodeNameLen)
}

// derivePeerName generates a peer name from the neighbor's description field,
// or falls back to "peer-N" with an incrementing counter.
// The name is sanitized to contain only ASCII alphanumerics, hyphens, and underscores.
func derivePeerName(neighborTree *config.Tree, counter *int) string {
	if desc, ok := neighborTree.Get("description"); ok && desc != "" {
		name := sanitizePeerName(strings.Trim(desc, `"'`))
		if name != "" {
			return name
		}
	}
	*counter++
	var b textbuf.Buffer
	return b.Reset().Str("peer-").Int(int64(*counter)).String()
}

// sanitizePeerName converts a description into a valid peer name.
// Replaces spaces and invalid characters with hyphens, collapses runs of hyphens,
// and trims leading/trailing hyphens.
func sanitizePeerName(s string) string {
	var b textbuf.Buffer
	b.Reset().Grow(len(s))
	prevHyphen := false
	for _, ch := range s {
		if (ch >= 'a' && ch <= 'z') || (ch >= 'A' && ch <= 'Z') || (ch >= '0' && ch <= '9') || ch == '_' {
			b.WriteRune(ch)
			prevHyphen = false
		} else if !prevHyphen {
			b.WriteByte('-')
			prevHyphen = true
		}
	}
	return strings.Trim(b.String(), "-")
}

// inheritLeaf is the ExaBGP neighbor leaf that names the templates the
// neighbor inherits: one name, a list, or the statement repeated.
const inheritLeaf = "inherit"

// expandInheritance answers the neighbor with the templates it inherits merged
// in, or the neighbor itself when it inherits none. A name no template carries
// inherits nothing, as in ExaBGP. addr names the neighbor in a warning.
//
// ExaBGP merges each template into the neighbor (Scope.transfer in 4.2 and
// 5.0, transfer in 6.0 configuration/grammar/tree/resolve.py): a list is
// extended, so the routes and the api blocks of both sides add up, and every
// section (`capability`, `family`, `nexthop`, routes, etc.) is merged by the
// same rule. So everything the neighbor holds reaches the merged tree, every
// leaf, container and list, read from the neighbor itself.
//
// Which side wins a leaf or capability keyword both set differs by version. In
// 6.0 what is set first wins: the neighbor, then each template in the order
// listed ("what the neighbor already has wins", resolve.py). In 4.2 and 5.0
// each template's value overwrote the one before it, the neighbor's included.
// The migration follows 6.0, and warns when the values differ, because a
// neighbor that ran under 4.2 or 5.0 then changes value.
func expandInheritance(addr string, neighbor *config.Tree, templates map[string]*config.Tree, result *MigrateResult) (*config.Tree, error) {
	return expandInheritanceVisited(addr, neighbor, templates, make(map[string]bool), result)
}

func expandInheritanceVisited(addr string, neighbor *config.Tree, templates map[string]*config.Tree, visiting map[string]bool, result *MigrateResult) (*config.Tree, error) {
	var inherited []*config.Tree
	var names []string
	for _, name := range neighbor.GetSlice(inheritLeaf) {
		if visiting[name] {
			return nil, fmt.Errorf("neighbor %s: template inheritance cycle involving %q", addr, name)
		}
		tmpl, found := templates[name]
		if !found {
			var wb textbuf.Buffer
			wb.Str("neighbor ").Str(addr).Str(": unknown template ").Str(name).Str(" ignored")
			result.Warnings = append(result.Warnings, wb.String())
			continue
		}
		visiting[name] = true
		resolved, err := expandInheritanceVisited(addr, tmpl, templates, visiting, result)
		delete(visiting, name)
		if err != nil {
			return nil, err
		}
		inherited = append(inherited, resolved)
		names = append(names, name)
	}
	if len(inherited) == 0 {
		return neighbor, nil
	}

	// The lowest priority first: the template listed last, then each one
	// listed before it, then the neighbor, each laid over what is merged so
	// far. The routes of a template therefore come before the neighbor's own.
	last := len(inherited) - 1
	merged := inherited[last].Clone()
	var differing []string
	layers := make([]*config.Tree, 0, len(inherited))
	for i := last - 1; i >= 0; i-- {
		layers = append(layers, inherited[i])
	}
	layers = append(layers, neighbor)
	for _, layer := range layers {
		leaves, err := overlayNeighbor(merged, layer)
		if err != nil {
			return nil, fmt.Errorf("neighbor %s: inherit %s: %w", addr, strings.Join(names, " "), err)
		}
		for _, leaf := range leaves {
			if !slices.Contains(differing, leaf) {
				differing = append(differing, leaf)
			}
		}
	}
	for _, leaf := range differing {
		result.Warnings = append(result.Warnings, inheritedLeafWarning(addr, names, leaf))
	}

	return merged, nil
}

// overlayNeighbor lays the neighbor or template block over on top of merged,
// and answers the leaves or capability/nexthop keywords over sets to another
// value than merged held.
//
// A leaf of over replaces the one merged holds. Every container of over —
// including `capability`, `family`, and `nexthop` — is merged keyword by
// keyword with over winning on conflict (matching ExaBGP 6.0 resolve.py). A
// list the ExaBGP schema declares a sequence keeps entries written under a
// name the other side used too (two flow routes named alike, two nameless vpls
// blocks). Every entry of a list of over is added after the entries merged
// holds: ExaBGP unions the api blocks of a template and of its neighbor
// (ParseAPI.flatten, src/exabgp/configuration/neighbor/api.py), and duplicate
// peer references for one process are merged in scriptEndpointSet.record.
func overlayNeighbor(merged, over *config.Tree) ([]string, error) {
	var differing []string
	seen := make(map[string]bool)
	for _, names := range [][]string{over.Values(), over.MultiValueNames()} {
		for _, leaf := range names {
			if leaf == inheritLeaf {
				continue
			}
			if seen[leaf] {
				continue
			}
			seen[leaf] = true
			value, _ := over.GetFlex(leaf)
			if held, ok := merged.GetFlex(leaf); ok && held != value {
				differing = append(differing, leaf)
			}
			merged.ReplaceFlexValue(leaf, value)
		}
	}

	for _, name := range over.ContainerNames() {
		switch name {
		case "capability":
			capDiff, err := overlayCapability(merged, over.GetContainer(name))
			if err != nil {
				return nil, err
			}
			differing = append(differing, capDiff...)
		case "nexthop":
			differing = append(differing, overlayNexthop(merged, over.GetContainer(name))...)
		default:
			block := over.GetContainer(name).Clone()
			if err := merged.MergeContainer(name, block, neighborBlockSchema(name)); err != nil {
				return nil, err
			}
		}
	}

	for _, name := range over.ListNames() {
		for _, entry := range over.GetListOrdered(name) {
			merged.AddListEntry(name, over.ListEntryKey(name, entry.Key), entry.Value.Clone())
		}
	}

	return differing, nil
}

const capabilityPrefix = "capability "

// overlayCapability merges overCap into merged's `capability` container keyword
// by keyword with overCap winning on conflict, including across scalar, flex
// value (`multiValues`), and sub-container representations of one keyword.
func overlayCapability(merged, overCap *config.Tree) ([]string, error) {
	mergedCap := merged.GetContainer("capability")
	if mergedCap == nil {
		merged.SetContainer("capability", overCap.Clone())
		return nil, nil
	}

	var differing []string
	seen := make(map[string]bool)
	for _, names := range [][]string{overCap.Values(), overCap.MultiValueNames()} {
		for _, key := range names {
			if seen[key] {
				continue
			}
			seen[key] = true
			value, _ := overCap.GetFlex(key)
			if mergedCap.GetContainer(key) != nil {
				differing = append(differing, capabilityPrefix+key)
				mergedCap.DeleteContainer(key)
			} else if held, ok := mergedCap.GetFlex(key); ok && held != value {
				differing = append(differing, capabilityPrefix+key)
			}
			mergedCap.ReplaceFlexValue(key, value)
		}
	}

	capSchema := neighborBlockSchema("capability")
	for _, key := range overCap.ContainerNames() {
		overSub := overCap.GetContainer(key)
		if _, hasFlex := mergedCap.GetFlex(key); hasFlex {
			differing = append(differing, capabilityPrefix+key)
			mergedCap.Delete(key)
			mergedCap.SetContainer(key, overSub.Clone())
			continue
		}
		mergedSub := mergedCap.GetContainer(key)
		if mergedSub == nil {
			mergedCap.SetContainer(key, overSub.Clone())
			continue
		}
		for _, leaf := range overSub.Values() {
			ov, _ := overSub.Get(leaf)
			if held, ok := mergedSub.Get(leaf); ok && held != ov {
				var tb textbuf.Buffer
				differing = append(differing, tb.Str(capabilityPrefix).Str(key).Byte(' ').Str(leaf).String())
			}
		}
		var subSchema config.ChildProvider
		if capSchema != nil {
			if child, ok := capSchema.Get(key).(config.ChildProvider); ok {
				subSchema = child
			}
		}
		if err := mergedCap.MergeContainer(key, overSub.Clone(), subSchema); err != nil {
			return nil, err
		}
	}

	return differing, nil
}

// overlayNexthop merges overNH into merged's `nexthop` container entry by
// entry. Two entries naming the same `<afi> <safi>` with different next-hop
// AFIs keep overNH's statement (matching ExaBGP 6.0).
func overlayNexthop(merged, overNH *config.Tree) []string {
	mergedNH := merged.GetContainer("nexthop")
	if mergedNH == nil {
		merged.SetContainer("nexthop", overNH.Clone())
		return nil
	}

	var differing []string
	for _, key := range overNH.Values() {
		val, _ := overNH.Get(key)
		overParts := strings.Fields(key)
		if len(overParts) == 3 {
			overFam := convertFamilySyntax(overParts[0] + " " + overParts[1])
			for _, heldKey := range mergedNH.Values() {
				heldParts := strings.Fields(heldKey)
				if len(heldParts) != 3 {
					continue
				}
				heldFam := convertFamilySyntax(heldParts[0] + " " + heldParts[1])
				if heldFam != overFam {
					continue
				}
				if heldParts[2] != overParts[2] {
					mergedNH.Delete(heldKey)
					var tb textbuf.Buffer
					differing = append(differing, tb.Str("nexthop ").Str(overParts[0]).Byte(' ').Str(overParts[1]).String())
				}
			}
		}
		mergedNH.Set(key, val)
	}
	return differing
}

// neighborBlockSchema answers the ExaBGP schema of the block name of a
// neighbor. A merge of two such blocks reads it to know which of their lists
// are sequences (exabgp.yang, ze:ordered). It answers nil for a name the
// neighbor schema declares no block with children for (a freeform block),
// which is the "no schema" Tree.MergeContainer documents.
func neighborBlockSchema(name string) config.ChildProvider {
	neighbor, ok := exaBGPSchema().Get("neighbor").(*config.ListNode)
	if !ok {
		panic("BUG: migration: the ExaBGP schema declares no neighbor list")
	}
	block, ok := neighbor.Get(name).(config.ChildProvider)
	if !ok {
		return nil
	}
	return block
}

// inheritedLeafWarning says a neighbor and the templates it inherits set one
// leaf to different values, and which value the migrated peer keeps. It
// prints no value: the leaf may be a password.
func inheritedLeafWarning(addr string, templates []string, leaf string) string {
	var tb textbuf.Buffer
	tb.Str("neighbor ").Str(addr).Str(": ").Str(leaf).
		Str(" is set to different values by the neighbor and the template it inherits (").
		Join(templates, " ").
		Str("). The migrated peer keeps the value set first, the neighbor's before a template's and a template's before those listed after it, as ExaBGP 6.0 does; ExaBGP 4.2 and 5.0 kept the value of the last template that sets it. To choose, set ").
		Str(leaf).Str(" once, on the neighbor or in one template, and migrate again")
	return tb.String()
}

// copySimpleFields copies simple leaf values from neighbor to peer.
// Fields that move into new containers:
//   - peer-as -> session > asn > remote
//   - local-as -> session > asn > local
//   - local-address -> connection > local > ip (md5-ip replaces it, see applyMD5IP)
//   - router-id, else an IPv4 local-address -> session > router-id (exabgpRouterID)
//   - passive -> connection > remote > connect false, connection > local > accept true
//   - md5-password -> connection > md5 > password
//   - group-updates -> behavior > group-updates
//   - manual-eor -> behavior > manual-eor
//   - local-link-local -> session > link-local <addr>
func copySimpleFields(src, dst *config.Tree, ledger *consumptionLedger) error {
	// Fields that remain as direct leaves on the peer.
	directFields := []string{
		"description",
	}

	for _, field := range directFields {
		if v, ok := src.Get(field); ok {
			ledger.markValue(src, field)
			dst.Set(field, v)
		}
	}

	// ExaBGP "hold-time" -> Ze "timer > receive-hold-time". The leaf is written
	// for every neighbor, stated or not, because the two defaults differ:
	// exabgpHoldTime answers ExaBGP's 180 where ze's own leaf would answer 90.
	if _, ok := src.Get("hold-time"); ok {
		ledger.markValue(src, "hold-time")
	}
	timerContainer := config.NewTree()
	timerContainer.Set("receive-hold-time", exabgpHoldTime(src))
	dst.SetContainer("timer", timerContainer)

	// ExaBGP "local-link-local" -> Ze session > link-local <addr>.
	//
	// The address is the whole of it. A connection > link-local boolean was
	// written here too until nothing was found that read it, and a leaf that
	// changes no behavior is worse in a migrated config than in a schema: the
	// operator reads it back as a setting that took effect.
	if v, ok := src.Get("local-link-local"); ok {
		ledger.markValue(src, "local-link-local")
		sessionContainer := dst.GetContainer("session")
		if sessionContainer == nil {
			sessionContainer = config.NewTree()
			dst.SetContainer("session", sessionContainer)
		}
		sessionContainer.Set("link-local", v)
	}

	// ExaBGP "router-id" -> Ze session > router-id. Ze needs the leaf, so the
	// address ExaBGP sends when the neighbor states none is written too.
	ledger.markValue(src, routerIDLeaf)
	if v, ok := exabgpRouterID(src); ok {
		peerSession(dst).Set(routerIDLeaf, v)
	}

	// ExaBGP "md5-password" -> Ze connection > md5 > password
	if v, ok := src.Get(md5PasswordLeaf); ok {
		ledger.markValue(src, md5PasswordLeaf)
		connContainer := dst.GetContainer("connection")
		if connContainer == nil {
			connContainer = config.NewTree()
			dst.SetContainer("connection", connContainer)
		}
		md5Container := config.NewTree()
		md5Container.Set("password", v)
		connContainer.SetContainer("md5", md5Container)
	}

	// Two ExaBGP neighbor leaves keep their name inside ze's behavior
	// container (ze-bgp-conf.yang, peer > behavior).
	//
	// ExaBGP's `auto-flush` is accepted (exabgp.yang) and written nowhere,
	// because ExaBGP itself ignores it. Its only reader was the line in
	// peer.py that commit d337e1519 ("always check for new routes in
	// outgoing RIB", 2017, first in 4.0.4) deleted:
	//   self._have_routes = self.neighbor.flush if update is None else update
	// Since then 4.2.25 (configuration/neighbor/__init__.py), 5.0.1
	// (bgp/neighbor.py) and f9bfb853b (bgp/neighbor/neighbor.py) only parse,
	// compare and print it, and every route goes out at once. Writing nothing
	// gives a migrated peer the same effect on the remote router.
	if _, _, err := readExaBGPBool(src, "auto-flush", ledger); err != nil {
		return err
	}
	for _, field := range []string{"group-updates", "manual-eor"} {
		enabled, present, err := readExaBGPBool(src, field, ledger)
		if err != nil {
			return err
		}
		if !present {
			continue
		}
		val := configFalse
		if enabled {
			val = configTrue
		}
		dst.GetOrCreateContainer("behavior").Set(field, val)
	}

	// ExaBGP `shutdown true` starts the neighbor disabled until the API's
	// `neighbor <ip> enable` (ExaBGP peer.py, issue #1013). ze's peer shutdown
	// container holds the peer the same way; `shutdown false` is the default and
	// writes nothing.
	shutdownOn, hasShutdown, err := readExaBGPBool(src, "shutdown", ledger)
	if err != nil {
		return err
	}
	if hasShutdown && shutdownOn {
		dst.GetOrCreateContainer("shutdown")
	}

	// Fields that move into session > asn: local-as -> local, peer-as -> remote.
	localAS, hasLocalAS := src.Get("local-as")
	if hasLocalAS {
		ledger.markValue(src, "local-as")
	}
	peerAS, hasPeerAS := src.Get("peer-as")
	if hasPeerAS {
		ledger.markValue(src, "peer-as")
	}
	if hasLocalAS || hasPeerAS {
		sessionContainer := dst.GetContainer("session")
		if sessionContainer == nil {
			sessionContainer = config.NewTree()
			dst.SetContainer("session", sessionContainer)
		}
		asnContainer := sessionContainer.GetContainer("asn")
		if asnContainer == nil {
			asnContainer = config.NewTree()
			sessionContainer.SetContainer("asn", asnContainer)
		}
		if hasLocalAS {
			asnContainer.Set("local", localAS)
		}
		if hasPeerAS {
			asnContainer.Set("remote", peerAS)
		}
	}

	// Fields that move into connection > local: local-address -> ip, passive -> accept true.
	localAddr, hasLocalAddr := src.Get(localAddressLeaf)
	if hasLocalAddr {
		ledger.markValue(src, localAddressLeaf)
	}
	isPassive, _, err := readExaBGPBool(src, passiveLeaf, ledger)
	if err != nil {
		return err
	}
	if hasLocalAddr || isPassive {
		localContainer := peerLocalEndpoint(dst)
		if hasLocalAddr {
			localContainer.Set("ip", localAddr)
		}
		if isPassive {
			localContainer.Set("accept", configTrue)
		}
	}

	// Passive also sets connection > remote > connect false.
	if isPassive {
		peerRemoteEndpoint(dst).Set("connect", configFalse)
	}

	return nil
}

// capabilityEnableFields and capabilityValueFields are the ExaBGP capability
// keywords migrateCapability carries across, the first group as `<field>
// enable` and the second keeping the value ExaBGP gave it. They are declared
// here, where the translation happens, and read by untranslatedCapabilities
// (migrate_unimplemented.go), which warns about every key in the block that is
// in neither group. A keyword this function grows a branch for joins a list
// here, and the warning stops naming it.
var (
	capabilityEnableFields = []string{"route-refresh", "extended-message", "link-local-nexthop"}
	capabilityValueFields  = []string{"graceful-restart", "software-version"}
)

// keepExaBGPSoftwareVersionFraming gives a migrated software-version
// capability the framing ExaBGP sends: a length octet before the version
// string, which the software-version encoding leaf calls legacy. Ze's default
// is the draft's bare string, so a migrated peer left on the default would
// change what goes on the wire, and an FRR neighbor that accepted ExaBGP's
// OPEN would refuse Ze's.
func keepExaBGPSoftwareVersionFraming(dstCap *config.Tree) {
	if container := dstCap.GetContainer("software-version"); container != nil {
		container.Set("encoding", "legacy")
		return
	}
	mode, ok := dstCap.GetFlex("software-version")
	if !ok {
		return
	}
	dstCap.Delete("software-version")
	container := config.NewTree()
	container.Set("mode", mode)
	container.Set("encoding", "legacy")
	dstCap.SetContainer("software-version", container)
}

// migrateCapability converts ExaBGP capability syntax to ZeBGP.
// ExaBGP: capability { route-refresh; graceful-restart 120; }.
// ZeBGP: session { capability { route-refresh enable; graceful-restart 120; } }.
//
// RFC 8950: Infers nexthop capability from nexthop { } block presence.
//
// It answers nothing: every keyword it does not translate is REPORTED by
// migrateSingleNeighbor rather than refused here (migrate_unimplemented.go), so
// there is no longer an ExaBGP capability block this function can fail on.
func migrateCapability(src, dst *config.Tree, ledger *consumptionLedger) {
	srcCap := src.GetContainer("capability")
	dstCap := config.NewTree()
	hasCapabilities := false

	if srcCap != nil {
		ledger.markContainer(src, "capability")

		// Fields that map to capability-mode (`enable` / `disable`).
		for _, field := range capabilityEnableFields {
			if v, ok := srcCap.GetFlex(field); ok {
				ledger.markValue(srcCap, field)
				if isExaBGPDisabledValue(v) {
					dstCap.Set(field, capabilityDisable)
				} else {
					dstCap.Set(field, "enable")
				}
				hasCapabilities = true
			}
		}

		// asn4 preserves disable value (ExaBGP allows "asn4 disable;").
		if v, ok := srcCap.GetFlex("asn4"); ok {
			ledger.markValue(srcCap, "asn4")
			if v == "disable" || v == configFalse {
				dstCap.Set("asn4", "disable")
			} else {
				dstCap.Set("asn4", "enable")
			}
			hasCapabilities = true
		}

		// Fields that keep their values (Flex type in schema).
		for _, field := range capabilityValueFields {
			// Check for container form first (e.g., graceful-restart { restart-time 120; }).
			if container := srcCap.GetContainer(field); container != nil {
				ledger.markContainerSubtree(srcCap, field)
				// Copy the container, stating ExaBGP's Restart Time when it
				// names none (exabgpGracefulRestartTime).
				dstCap.SetContainer(field, migratedCapabilityContainer(src, field, container))
				hasCapabilities = true
				continue
			}
			// Check for value form (e.g., graceful-restart 120;).
			if v, ok := srcCap.GetFlex(field); ok {
				ledger.markValue(srcCap, field)
				if field == capabilityGracefulRestart {
					if gr := migratedGracefulRestartValue(src, v); gr != nil {
						dstCap.SetContainer(field, gr)
						hasCapabilities = true
					}
					continue
				}
				dstCap.Set(field, migratedCapabilityValue(src, field, v))
				hasCapabilities = true
			}
		}

		// capability { nexthop enable|disable; } is read by extendedNextHopDisabled.
		if _, ok := srcCap.GetFlex("nexthop"); ok {
			ledger.markValue(srcCap, "nexthop")
		}

		keepExaBGPSoftwareVersionFraming(dstCap)
	}

	// ADD-PATH: convert ExaBGP capability-level direction + neighbor-level per-family
	// into unified ze add-path block.
	// ExaBGP capability: add-path { send true; receive true; }
	// ExaBGP neighbor: add-path { ipv4 unicast; ipv4 unicast limit 10; }
	// Ze: capability { add-path { direction send/receive; family { ipv4/unicast { limit 10; } } } }
	migrateAddPathToUnified(srcCap, src, dstCap, &hasCapabilities, ledger)

	// RFC 8950: Move nexthop block into capability.
	// ExaBGP: nexthop { ipv4 unicast ipv6; } at neighbor level
	// ZeBGP: session { capability { nexthop { ipv4/unicast ipv6; } } }
	if nexthop := src.GetContainer("nexthop"); nexthop != nil {
		ledger.markContainer(src, "nexthop")
		ledger.markAllValues(nexthop)
		dstCap.SetContainer("nexthop", convertNexthopBlock(nexthop))
		hasCapabilities = true
	}

	// ExaBGP always includes extended-message (RFC 8654) in OPEN.
	// Ensure it's present in migrated config even if not explicitly configured.
	if _, ok := dstCap.Get("extended-message"); !ok {
		dstCap.Set("extended-message", "enable")
		hasCapabilities = true
	}

	// Convert host-name/domain-name from peer level to capability hostname block.
	// ExaBGP: host-name foo; domain-name bar; (at neighbor level)
	// ZeBGP: session { capability { hostname { host foo; domain bar; } } }
	migrateHostnameToCapability(src, dstCap, &hasCapabilities, ledger)

	if hasCapabilities {
		// Capabilities go into session > capability.
		sessionContainer := dst.GetContainer("session")
		if sessionContainer == nil {
			sessionContainer = config.NewTree()
			dst.SetContainer("session", sessionContainer)
		}
		sessionContainer.SetContainer("capability", dstCap)
	}
}

const dirSendReceive = "send/receive"

// migrateAddPathToUnified converts ExaBGP add-path config into the unified ze format.
// ExaBGP has add-path at two levels:
//   - capability: add-path { send true; receive true; } (direction)
//   - neighbor: add-path { ipv4 unicast; ipv4 unicast limit 10; } (per-family + optional limit)
//
// Ze unified: capability { add-path { direction send/receive; family { ipv4/unicast { limit { receive 10; } } } } }.
// ExaBGP's per-family limit is the receive request its OPEN advertises
// (PATHS-LIMIT), and ExaBGP has no send-side limit, so only `receive` is
// written. A family named without a limit gets no limit container.
func migrateAddPathToUnified(srcCap, src, dstCap *config.Tree, hasCapabilities *bool, ledger *consumptionLedger) {
	var direction string

	// Extract direction from capability-level add-path.
	if srcCap != nil {
		if container := srcCap.GetContainer("add-path"); container != nil {
			ledger.markContainer(srcCap, "add-path")
			s, hasSend := container.Get("send")
			if hasSend {
				ledger.markValue(container, "send")
			}
			r, hasRecv := container.Get("receive")
			if hasRecv {
				ledger.markValue(container, "receive")
			}
			switch {
			case s == configTrue && r == configTrue:
				direction = dirSendReceive
			case s == configTrue:
				direction = "send"
			case r == configTrue:
				direction = "receive"
			}
		} else if v, ok := srcCap.GetFlex("add-path"); ok {
			ledger.markValue(srcCap, "add-path")
			switch {
			case isExaBGPDisabledValue(v):
				// Disabled ADD-PATH emits no add-path container.
			case v == configTrue || v == capabilityEnable || v == "":
				direction = dirSendReceive
			default:
				direction = v
			}
		}
	}

	// Extract per-family entries from neighbor-level add-path.
	// ExaBGP freeform parser joins all words into the key: "ipv4 unicast limit 10" -> key, "true" -> value.
	var familyBlock *config.Tree
	if ap := src.GetContainer("add-path"); ap != nil {
		ledger.markContainer(src, "add-path")
		familyBlock = config.NewTree()
		for _, key := range ap.Values() {
			parts := strings.Fields(key)
			if len(parts) < 2 {
				continue
			}
			ledger.markValue(ap, key)
			famKey := convertFamilySyntax(parts[0] + " " + parts[1])
			entry := config.NewTree()
			for _, p := range parts[2:] {
				if n := parseLimit(p); n > 0 {
					limit := config.NewTree()
					limit.Set("receive", p)
					entry.SetContainer("limit", limit)
				}
			}
			familyBlock.SetContainer(famKey, entry)
		}
	}

	if direction == "" && familyBlock == nil {
		return
	}

	// If no capability-level direction, default to send/receive.
	if direction == "" {
		direction = "send/receive"
	}

	addPathBlock := config.NewTree()
	addPathBlock.Set("direction", direction)
	if familyBlock != nil {
		addPathBlock.SetContainer("family", familyBlock)
	}
	dstCap.SetContainer("add-path", addPathBlock)
	*hasCapabilities = true
}

// parseLimit extracts a numeric limit value from a string token.
func parseLimit(s string) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return 0
	}
	return n
}

// migrateHostnameToCapability converts peer-level host-name/domain-name
// to capability { hostname { host ...; domain ...; } } format.
func migrateHostnameToCapability(src, dstCap *config.Tree, hasCapabilities *bool, ledger *consumptionLedger) {
	hostName, hasHost := src.Get("host-name")
	domainName, hasDomain := src.Get("domain-name")

	if !hasHost && !hasDomain {
		return
	}

	hostnameBlock := config.NewTree()
	if hasHost {
		ledger.markValue(src, "host-name")
		hostnameBlock.Set("host", hostName)
	}
	if hasDomain {
		ledger.markValue(src, "domain-name")
		hostnameBlock.Set("domain", domainName)
	}
	dstCap.SetContainer("hostname", hostnameBlock)
	*hasCapabilities = true
}

// copyContainers copies container blocks from neighbor to peer. It reports the
// error of a flow route whose scope block ze cannot express, and of a route
// attribute ExaBGP itself refuses. The flow routes ExaBGP drops with a warning
// are left out with a warning in result.
func copyContainers(src *config.Tree, addr string, dst *config.Tree, result *MigrateResult, ledger *consumptionLedger) error {
	// Copy and convert family block.
	// ExaBGP: "ipv4 unicast" -> ZeBGP list entries: key="ipv4/unicast".
	// Families go into session > family.
	if fam := src.GetContainer("family"); fam != nil {
		ledger.markContainer(src, "family")
		ledger.markAllValues(fam)
	}
	convertFamilyToList(addr, src.GetContainer("family"), dst)

	// Convert announce block to update blocks.
	if announce := src.GetContainer("announce"); announce != nil {
		ledger.markContainer(src, "announce")
		if err := convertAnnounceToUpdate(announce, dst, ledger); err != nil {
			return err
		}
	}

	// Convert static block to update blocks.
	if static := src.GetContainer("static"); static != nil {
		ledger.markContainer(src, "static")
		if err := convertStaticToUpdate(static, dst, ledger); err != nil {
			return err
		}
	}

	// Convert flow block to update blocks.
	if flow := src.GetContainer("flow"); flow != nil {
		ledger.markContainer(src, "flow")
		if err := convertFlowToUpdate(flow, dst, result, ledger); err != nil {
			return err
		}
	}

	// Convert neighbor-level l2vpn block to update blocks.
	// ExaBGP has l2vpn { vpls ... } at the neighbor level for VPLS routes.
	if l2vpn := src.GetContainer("l2vpn"); l2vpn != nil {
		ledger.markContainer(src, "l2vpn")
		if err := convertL2VPNToUpdate(l2vpn, dst, ledger); err != nil {
			return err
		}
	}

	// RFC 8950: nexthop block is now moved into capability block by migrateCapability.
	return nil
}

// ribPluginName is the internal plugin injected for RIB-backed ExaBGP features.
const ribPluginName = "bgp-rib"

// watchdogPluginName is the plugin that owns watchdog-controlled routes.
const watchdogPluginName = "bgp-watchdog"

// peerHasWatchdogRoute reports whether any update this peer carries is
// watchdog-controlled (migrate_routes.go writes the block).
func peerHasWatchdogRoute(peer *config.Tree) bool {
	for _, entry := range peer.GetListOrdered("update") {
		if entry.Value.GetContainer("watchdog") != nil {
			return true
		}
	}
	return false
}

// collectProcessBindings reads ExaBGP `api` blocks and ze-native `process`
// blocks on one neighbor and returns the process grants they declare.
//
// declared is every ExaBGP process the config runs, which is what a
// processes-match pattern selects from.
func collectProcessBindings(src *config.Tree, endpointNames map[string]string, declared []ExternalProcess) ([]processGrant, error) {
	return collectProcessBindingsWithLedger(src, endpointNames, declared, nil)
}

func collectProcessBindingsWithLedger(src *config.Tree, endpointNames map[string]string, declared []ExternalProcess, ledger *consumptionLedger) ([]processGrant, error) {
	var bound []processGrant

	// First, handle ExaBGP-style api blocks. A neighbor can name several, and
	// ExaBGP unions their process lists rather than letting the last one win
	// (src/exabgp/configuration/neighbor/api.py, ParseAPI.flatten), so every
	// entry contributes its processes here.
	for _, entry := range src.GetListOrdered("api") {
		ledger.markListEntry(src, "api", entry.Key)
		apiKey := src.ListEntryKey("api", entry.Key)
		names := extractProcessList(entry.Value, "processes")
		if _, ok := entry.Value.GetFlex("processes"); ok {
			ledger.markValue(entry.Value, "processes")
		}
		patterns := extractProcessList(entry.Value, processesMatchField)
		if _, ok := entry.Value.GetFlex(processesMatchField); ok {
			ledger.markValue(entry.Value, processesMatchField)
		}

		// ExaBGP refuses a neighbor that carries both lists rather than
		// choosing between them (src/exabgp/configuration/configuration.py,
		// validate: "processes and processes-match are mutually exclusive").
		if len(names) > 0 && len(patterns) > 0 {
			return nil, fmt.Errorf("api %s: processes and processes-match are mutually exclusive", apiKey)
		}
		if len(patterns) > 0 {
			matched, err := matchProcessNames(apiKey, patterns, declared)
			if err != nil {
				return nil, err
			}
			names = matched
		}

		events := apiBlockEvents(entry.Value, ledger)
		for _, name := range names {
			if _, ok := endpointNames[name]; !ok {
				continue // No endpoint created for this process -- skip binding.
			}
			bound = append(bound, processGrant{Name: name, Events: events, Selected: true})
		}
	}

	// Then, handle ZeBGP-style process blocks (ordered for deterministic output).
	for _, entry := range src.GetListOrdered("process") {
		ledger.markListEntry(src, "process", entry.Key)
		// The process is named by the key as written: a block written under a
		// name another block holds is stored under a generated key.
		key := src.ListEntryKey("process", entry.Key)
		procTree := entry.Value

		// Check if this is old-style (has "processes" field) or new-style (named).
		processNames := extractProcessList(procTree, "processes")
		if len(processNames) > 0 {
			ledger.markValue(procTree, "processes")
		}

		if len(processNames) > 0 {
			for _, name := range processNames {
				if _, ok := endpointNames[name]; !ok {
					continue // No endpoint created -- skip binding.
				}
				bound = append(bound, processGrant{Name: name})
			}
		} else if key != config.KeyDefault {
			if _, ok := endpointNames[key]; !ok {
				continue // No endpoint created -- skip binding.
			}
			bound = append(bound, processGrant{Name: key})
		}
	}

	return bound, nil
}

// extractProcessList reads one bracketed list of an api block: the literal
// names of "processes", or the regular expressions of "processes-match".
func extractProcessList(tree *config.Tree, field string) []string {
	// Try multi-value first.
	processNames := tree.GetMultiValues(field)
	if len(processNames) > 0 {
		return processNames
	}

	// Try single value.
	if plist, ok := tree.Get(field); ok {
		// Parse process list: "[ name1 name2 ]" or "[ name1, name2 ]".
		plist = strings.Trim(plist, "[]")
		plist = strings.ReplaceAll(plist, ",", " ")
		return strings.Fields(plist)
	}

	return nil
}

// checkUnsupported adds warnings for features that need manual migration.
func checkUnsupported(_ *config.Tree, _ *MigrateResult) {
	// L2VPN/VPLS: handled by convertL2VPNToUpdate.
	// Flow blocks: handled by convertFlowToUpdate.
}

// injectUpdateGroupsDisabled adds environment { reactor { update-groups false; } }
// to the output tree. ExaBGP builds UPDATEs per-peer; migrated configs preserve
// this behavior so users see identical output until they opt into update groups.
func injectUpdateGroupsDisabled(tree *config.Tree) {
	env := tree.GetContainer("environment")
	if env == nil {
		env = config.NewTree()
		tree.SetContainer("environment", env)
	}

	reactor := env.GetContainer("reactor")
	if reactor == nil {
		reactor = config.NewTree()
		env.SetContainer("reactor", reactor)
	}

	reactor.Set("update-groups", configFalse)
}

// copyOtherItems copies non-neighbor, non-process items.
// Templates are NOT copied - they are expanded via inheritance.
func copyOtherItems(src *config.Tree, result *MigrateResult) {
	// Templates are expanded via inherit, not copied.
	// Other top-level items could be copied here if needed.
}

// migrateSingleNeighbor converts a single neighbor tree to peer format.
// Used for both top-level neighbors and template neighbors. peerName is the
// name the emitted peer carries, and the warnings this function writes name it
// so an operator with several neighbors knows which one they are about.
func migrateSingleNeighbor(neighborTree *config.Tree, addr, peerName string, result *MigrateResult, ledger *consumptionLedger) (*config.Tree, error) {
	peer := config.NewTree()

	// Copy simple fields.
	if err := copySimpleFields(neighborTree, peer, ledger); err != nil {
		return nil, err
	}

	// Migrate capability block.
	migrateCapability(neighborTree, peer, ledger)

	// Say what the capability block asked for and the migration left out.
	if warning := untranslatedCapabilityWarning(neighborTree.GetContainer("capability"), peerName, ledger); warning != "" {
		result.Warnings = append(result.Warnings, warning)
	}

	// Documented difference: neighbor-level operational block (not supported by Ze).
	if warning := operationalBlockWarning(neighborTree, peerName, ledger); warning != "" {
		result.Warnings = append(result.Warnings, warning)
	}

	// Copy other containers (family, etc.).
	if err := copyContainers(neighborTree, addr, peer, result, ledger); err != nil {
		return nil, err
	}

	// The local address, when md5-ip gives the session another one.
	if err := applyMD5IP(neighborTree, peer, peerName, result, ledger); err != nil {
		return nil, err
	}

	// When neither local-address nor md5-ip set connection > local > ip,
	// state `auto` explicitly so `ze config validate` accepts the peer.
	if _, hasLocalIP := peerLocalEndpoint(peer).Get("ip"); !hasLocalIP {
		peerLocalEndpoint(peer).Set("ip", addressAuto)
	}

	// ExaBGP 4.2/5.0/6.0 neighbor options (connect, listen, TTLs, md5-base64,
	// role, rate-limit, adj-rib-in/out, and named refusals).
	if err := applyNeighborOptions(neighborTree, peer, peerName, result, ledger); err != nil {
		return nil, err
	}

	// The next hop ExaBGP gives an IPv4 `next-hop self` route on an IPv6 session.
	writeOutRouterIDNextHop(neighborTree, addr, peer)

	// RFC 8950 Section 4: ask for the Extended Next Hop Encoding the migrated
	// IPv4 routes with an IPv6 next hop need, as ExaBGP does at load.
	if err := addExtendedNextHopEntries(neighborTree, peer, peerName, result); err != nil {
		return nil, err
	}

	// ExaBGP 6.0 receive policy: write ze's leaf, or refuse a value ze cannot reproduce.
	if err := applyReceivePolicy(neighborTree, peer, ledger); err != nil {
		return nil, err
	}

	// Preserve ExaBGP's exchange intent on this peer only. RFC 8212 requires
	// explicit import/export policy for EBGP; IBGP is stated too so a later
	// AS change does not silently change the migrated neighbor's intent.
	filter := config.NewTree()
	for _, direction := range []string{"import", "export"} {
		policy := config.NewTree()
		policy.Set("final", "accept")
		filter.SetContainer(direction, policy)
	}
	peer.SetContainer("filter", filter)
	var rfc8212Warn textbuf.Buffer
	rfc8212Warn.Str("peer ").Str(peerName).
		Str(": added explicit import and export final accept policies to preserve ExaBGP route-exchange intent under RFC 8212")
	result.Warnings = append(result.Warnings, rfc8212Warn.String())

	// Check for unsupported features.
	checkUnsupported(neighborTree, result)

	return peer, nil
}
