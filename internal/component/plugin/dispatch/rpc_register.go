// Design: docs/architecture/api/process-protocol.md — init()-based RPC registration

package dispatch

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"

	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/core/callsite"
	"github.com/ze-software/ze/internal/core/diagnostic"
)

// registeredRPCs holds RPCs added via RegisterRPCs from init() in register_*.go files.
var registeredRPCs []RPCRegistration

// RegisterRPCs adds RPCs to the package-level registry.
// Called from init() in register.go files. Each registration is stamped with
// the import path of the calling package (Registrar), which is what its
// wire-method prefix is derived from (OwnerPrefix). The registrar field is
// unexported, so no other package can set it: this function stamps every
// registration from the call site, and the stamp is a fact about the call,
// never a claim.
func RegisterRPCs(rpcs ...RPCRegistration) {
	registrar := callsite.Package(2)
	for _, rpc := range rpcs {
		rpc.registrar = registrar
		registeredRPCs = append(registeredRPCs, rpc)
	}
}

// SwapBuiltinRPCs replaces the package-level RPC registration table with rpcs
// and returns a function that restores the prior slice. Used by tests that
// exercise registration collision or mutation edge cases.
func SwapBuiltinRPCs(rpcs []RPCRegistration) (restore func()) {
	saved := registeredRPCs
	registeredRPCs = rpcs
	return func() {
		registeredRPCs = saved
	}
}

// zeModulePath is the import-path root every Ze package lives under.
const zeModulePath = "github.com/ze-software/ze/"

// ErrNoOwnerPrefix reports a registering package that lives under neither
// subsystem root, so no wire-method prefix is derived for it.
var ErrNoOwnerPrefix = errors.New("package lives under no subsystem root")

// OwnerPrefix answers the only wire-method prefix the package at pkg may
// declare: "ze-" and the subsystem the package lives in. The subsystem is the
// directory directly under internal/component/ or internal/plugins/, with a
// "-cmd" suffix dropped, because internal/plugins/<x>-cmd is the command
// provider of subsystem x. A package nested deeper takes its root's prefix, so
// every BGP plugin under internal/component/bgp/ declares ze-bgp. A fake
// plugin under internal/test/plugins/<x> owns "ze-test-<x>": the "test-" keeps
// a fake from ever spelling a real subsystem's prefix. There is no table: a
// new subsystem owns its prefix by existing, and no package can spell
// another's (spec-rpc-published-name-does-not-reach-its-handler, AC-10).
func OwnerPrefix(pkg string) (string, error) {
	rel, ok := strings.CutPrefix(pkg, zeModulePath)
	if !ok {
		return "", fmt.Errorf("%w: %q", ErrNoOwnerPrefix, pkg)
	}
	parts := strings.SplitN(rel, "/", 5)
	if len(parts) < 3 {
		return "", fmt.Errorf("%w: %q", ErrNoOwnerPrefix, pkg)
	}
	if parts[0] != "internal" {
		return "", fmt.Errorf("%w: %q", ErrNoOwnerPrefix, pkg)
	}
	var subsystem string
	switch parts[1] {
	case "component":
		subsystem = parts[2]
	case "plugins":
		subsystem = strings.TrimSuffix(parts[2], "-cmd")
	case "test":
		subsystem = testPluginSubsystem(parts)
	}
	if subsystem == "" {
		return "", fmt.Errorf("%w: %q", ErrNoOwnerPrefix, pkg)
	}
	return "ze-" + subsystem, nil
}

// testPluginSubsystem answers "test-<x>" for a package under
// internal/test/plugins/<x>, and "" for any other package under internal/test,
// which owns no prefix.
func testPluginSubsystem(parts []string) string {
	if len(parts) < 4 {
		return ""
	}
	if parts[2] != "plugins" {
		return ""
	}
	if parts[3] == "" {
		return ""
	}
	return "test-" + parts[3]
}

// PluginCleanupFunc is called when a plugin process exits. It receives the
// name of the process so it can release state owned by that plugin.
type PluginCleanupFunc func(name string)

// processCleanupHooks is guarded by processCleanupMu: cleanupProcess runs on
// each exiting plugin's goroutine, so the list is read concurrently with
// itself and with any registration.
var (
	processCleanupMu    sync.Mutex
	processCleanupHooks []PluginCleanupFunc
)

// RegisterPluginCleanup registers a callback invoked during cleanupProcess.
// Callers register from init() (register.go files), which avoids import
// cycles between server and command packages and means every process's
// cleanup runs every hook. Safe for concurrent use with runPluginCleanupHooks.
func RegisterPluginCleanup(fn PluginCleanupFunc) {
	processCleanupMu.Lock()
	defer processCleanupMu.Unlock()
	processCleanupHooks = append(processCleanupHooks, fn)
}

// SnapshotPluginCleanupHooks snapshots the currently registered cleanup hooks
// and returns a function that restores that snapshot. Safe for concurrent use.
func SnapshotPluginCleanupHooks() (restore func()) {
	processCleanupMu.Lock()
	saved := slices.Clone(processCleanupHooks)
	processCleanupMu.Unlock()
	return func() {
		processCleanupMu.Lock()
		processCleanupHooks = saved
		processCleanupMu.Unlock()
	}
}

// runPluginCleanupHooks calls all registered cleanup hooks for the process
// named name. It calls them on a copy taken under the lock, so a hook never
// runs with the lock held. For an empty name it calls none, and the log says
// so.
func RunPluginCleanupHooks(name string) {
	if name == "" {
		logger().Warn("the cleanup hooks of a plugin process did not run",
			"code", diagnostic.CodeDoctorPluginStopped, "error", "plugin process has no name")
		return
	}
	processCleanupMu.Lock()
	hooks := slices.Clone(processCleanupHooks)
	processCleanupMu.Unlock()
	for _, fn := range hooks {
		fn(name)
	}
}

// peerNodeName is the container keyword every peer command hangs off.
const peerNodeName = "peer"

// peerSelectorLeaf is the leaf name an executable `peer` container declares
// when it accepts a peer selector directly after `peer`.
const peerSelectorLeaf = "selector"

// bgpPathKeyword is the `bgp` an operator TYPES, which is a separate fact from
// the config root of the same name and from the plugin that declares it.
const bgpPathKeyword = "bgp"

// PeerKeywords is what the BGP `peer` containers declare, and which of those
// words an operator can type IMMEDIATELY after `peer` in a slot that also
// accepts a peer selector. The two are separate questions and a caller asks one
// of them: a word can be a peer keyword and still be safe as a peer name.
type PeerKeywords struct {
	// Declared is every keyword any BGP `peer` container declares, whatever the
	// operator must type before it. A name absent from this set names no peer
	// command at all.
	Declared map[string]bool
	// Colliding is the subset an operator types straight after `peer`, with no
	// value in between, under a `peer` container that also accepts a peer
	// selector in that same slot. A peer NAME from this set stands in the same
	// slot as the word, so config validation refuses it.
	Colliding map[string]bool
}

// PeerSubcommandKeywords reads the merged command tree and answers both halves
// of PeerKeywords for every BGP `peer` container in it.
//
// A verb under a `peer` container collides with a peer name ONLY when the same
// `peer` container accepts both a peer selector and a literal keyword
// immediately after `peer`:
//   - If a `peer` container accepts no peer selector immediately after `peer`
//     (a display container such as bare `show bgp peer`, which narrows through
//     `| limit name <name>` or `| limit ip <addr>` instead of a path selector),
//     no peer name can ever stand in that slot, so its subcommands (`history`,
//     `rib`) cannot collide.
//   - If a `peer` container accepts a mandatory peer selector immediately after
//     `peer` (action containers such as `request peer <sel> teardown` or
//     `update bgp peer <sel> prefix`), any child that takes that mandatory
//     selector is guarded, while any child reached without a selector collides
//     with a peer name in that slot.
//
// The MERGED tree is the input because the children of one `peer` container
// come from several modules and only the merge holds them together
// (BuildCommandTree, internal/component/config/yang/command.go).
//
// The derivation this replaced read adjacency in the space-joined PATH STRING.
// A path holds node names, a selector is a leaf rather than a node, so every
// verb looked adjacent to `peer` and the answer named collisions no operator
// can type.
func PeerSubcommandKeywords(root *command.Node) PeerKeywords {
	keywords := PeerKeywords{
		Declared:  make(map[string]bool),
		Colliding: make(map[string]bool),
	}
	collectPeerSubcommandKeywords(root, "", "", keywords)
	return keywords
}

// collectPeerSubcommandKeywords walks the tree and reads the keywords of every
// BGP `peer` container it meets into the two maps keywords carries. parent and
// grandparent are the two names above node, which is all isBGPPeerNode reads,
// so no path is built.
//
// The recursion is over a tree this process built from its own embedded
// modules. No peer chooses its depth (docs/contributing/ze-go-style.md).
func collectPeerSubcommandKeywords(node *command.Node, parent, grandparent string, keywords PeerKeywords) {
	if node == nil {
		return
	}
	for name, child := range node.Children {
		lower := strings.ToLower(name)
		if lower == peerNodeName && isBGPPeerNode(parent, grandparent) {
			readPeerContainer(child, keywords)
		}
		collectPeerSubcommandKeywords(child, lower, parent, keywords)
	}
}

// readPeerContainer records one `peer` container's children, and marks the ones
// the operator reaches with no selector in front when this `peer` container
// also accepts a peer selector immediately after `peer`.
func readPeerContainer(peer *command.Node, keywords PeerKeywords) {
	takesSelector := peerContainerTakesSelector(peer)
	for name, child := range peer.Children {
		lower := strings.ToLower(name)
		keywords.Declared[lower] = true
		if !takesSelector {
			continue
		}
		if !reachedWithoutSelector(child) {
			continue
		}
		keywords.Colliding[lower] = true
	}
}

// peerContainerTakesSelector reports whether any command at or under peer
// accepts a peer selector immediately after the `peer` keyword.
//
// In a merged tree built by BuildCommandTree, a grouping `peer` container's
// leaves have been moved onto its inheriting descendants anchored to `peer`
// (inheritArgDefs), while an executable `peer` container (`delete bgp peer`)
// keeps its own `selector` leaf on peer.ArgDefs. Both forms mean an operator
// can type a peer name immediately after `peer`.
func peerContainerTakesSelector(peer *command.Node) bool {
	if peer == nil {
		return false
	}
	if hasDirectPeerSelector(peer.ArgDefs) {
		return true
	}
	return subtreeTakesValueAfterPeer(peer)
}

// hasDirectPeerSelector reports whether defs on the `peer` container itself
// declares a peer selector typed immediately after `peer`.
func hasDirectPeerSelector(defs []command.ArgDef) bool {
	for i := range defs {
		if defs[i].Name() == peerSelectorLeaf {
			return true
		}
		if strings.EqualFold(defs[i].Anchor(), peerNodeName) {
			return true
		}
	}
	return false
}

// subtreeTakesValueAfterPeer reports whether any descendant command under node
// holds an argument anchored to `peer` (mandatory or optional), meaning the
// operator can type a peer selector immediately after `peer`.
//
// The recursion is over a tree this process built from its own embedded
// modules. No peer chooses its depth (docs/contributing/ze-go-style.md).
func subtreeTakesValueAfterPeer(node *command.Node) bool {
	if node == nil {
		return false
	}
	for _, child := range node.Children {
		if child == nil {
			continue
		}
		if child.WireMethod != "" && hasAnchorAtPeer(child.ArgDefs) {
			return true
		}
		if subtreeTakesValueAfterPeer(child) {
			return true
		}
	}
	return false
}

// hasAnchorAtPeer reports whether defs holds any argument anchored to `peer`.
func hasAnchorAtPeer(defs []command.ArgDef) bool {
	for i := range defs {
		if strings.EqualFold(defs[i].Anchor(), peerNodeName) {
			return true
		}
	}
	return false
}

// reachedWithoutSelector reports whether any command at or under node is typed
// with no value between `peer` and node's own keyword.
//
// The answer is the merged model's own. inheritArgDefs
// (internal/component/config/yang/command.go) carries a leaf that a container
// declares down to every command below it and ANCHORS it to that container's
// keyword, so a command taking the peer selector before its verb holds a
// mandatory ArgDef anchored to `peer`. A command holding none is one the
// operator types straight after the keyword: it declares ze:inherit none, or
// it declares a selector of its own after the verb.
//
// A node with no command under it contributes nothing, because a keyword that
// dispatches nothing takes no peer name.
func reachedWithoutSelector(node *command.Node) bool {
	if node == nil {
		return false
	}
	if node.WireMethod != "" && !takesValueAfterPeer(node.ArgDefs) {
		return true
	}
	for _, child := range node.Children {
		if reachedWithoutSelector(child) {
			return true
		}
	}
	return false
}

// takesValueAfterPeer reports whether defs holds a mandatory value the operator
// types straight after the `peer` keyword. An optional one is not it: the
// operator can leave it out and put the verb there instead.
func takesValueAfterPeer(defs []command.ArgDef) bool {
	for i := range defs {
		if defs[i].Mandatory() && strings.EqualFold(defs[i].Anchor(), peerNodeName) {
			return true
		}
	}
	return false
}

// isBGPPeerNode reports whether a `peer` container under these two ancestors is
// a BGP one. `clear vpn ipsec sa peer` is the peer container of another
// subsystem, and no BGP peer name stands in its slot.
//
// An empty parent is the tree root, where `peer` is the top-level verb root.
func isBGPPeerNode(parent, grandparent string) bool {
	if parent == "" {
		return true
	}
	if parent == command.VerbRequest {
		return true
	}
	if parent != bgpPathKeyword {
		return false
	}
	// The four verb roots a `bgp peer` container hangs from. The words are the
	// registry's own spellings, so renaming a verb reaches here through the
	// compiler rather than leaving a string nobody matches.
	switch grandparent {
	case command.VerbShow, command.VerbSet, command.VerbDelete, command.VerbUpdate:
		return true
	}
	return false
}
