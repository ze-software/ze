// Design: docs/architecture/api/architecture.md -- peer-up replay requirement over compiled bus filters
// Related: bus_requirements.go -- compiles the bus and runs every BGP feature requirement
// Related: dissemination.go -- prints the lines of feedFixes for a dissemination role
package bgpconfig

import (
	"errors"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/reactor"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/bgp/ribevents"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ownsPeerUpReplay reports whether reg takes over the replay a peer gets when it
// comes up.
func ownsPeerUpReplay(reg *registry.Registration) bool {
	return slices.Contains(reg.Claims, claimPeerUpReplay)
}

// servesReplayStore reports whether reg answers the command a peer-up replay
// reads its routes from.
func servesReplayStore(reg *registry.Registration) bool {
	return slices.ContainsFunc(reg.Commands, func(decl rpc.CommandDecl) bool {
		return decl.Name == ribevents.ReplayRoutesCommand
	})
}

// dependencyReplayParticipants names the replay owners and stores that the
// plugins in loaded pull in as dependencies. Such a plugin runs with no endpoint
// written for it, under its own name.
func dependencyReplayParticipants(tree *config.Tree, loaded []string) []*registry.Registration {
	resolved, err := registry.ResolveDependencies(loaded, nil, config.ConfigNeedHolds(tree.ToMap()))
	// refuse-by-default: guards buildBGPEndpointInputs -- a dependency set that does not resolve is refused by plugin loading, which names the missing plugin
	if err != nil {
		return nil
	}
	var found []*registry.Registration
	for _, name := range resolved {
		if slices.Contains(loaded, name) {
			continue
		}
		reg := registry.LookupWithoutYANG(name)
		if reg == nil {
			continue
		}
		if ownsPeerUpReplay(reg) || servesReplayStore(reg) {
			found = append(found, reg)
		}
	}
	return found
}

// --- Requirement 6: peer-up replay store ---

// replayOwner is an endpoint that owns peer-up replay for a session of this
// configuration.
type replayOwner struct {
	endpoint string
	sources  []rpc.FilterSessionFact // The sessions its replay needs UPDATEs of (Registration.ReplaySourceScope).
}

// checkReplayStoreRequirements refuses a bus filter that feeds a source's
// received UPDATEs to a plugin that owns peer-up replay and keeps them from the
// store that replay reads. A new client is then not sent that source's routes.
// An owner that holds the client until the store has what the source sent holds
// it for the whole replay and then sends it nothing, because the store is never
// told.
//
// Owners and stores are found by what they declare, never by name: the claim
// with the sessions it replays to and the sessions it needs UPDATEs of, and the
// served command. An owner that replays to no configured session needs nothing.
// A configuration that runs no store is accepted, because the owner then replays
// without one.
func checkReplayStoreRequirements(settings []*reactor.PeerSettings, busCtx *bgpCompiledBusContext) error {
	var owners []replayOwner
	var stores []string
	for _, path := range busCtx.compiled.Participants() {
		filter := busCtx.compiled.Filter(path)
		if filter == nil {
			continue
		}
		if filter.EndpointName == "" {
			continue
		}
		reg := endpointRegistration(busCtx, filter.EndpointName)
		if reg == nil {
			continue
		}
		if ownsPeerUpReplay(reg) && servesSession(settings, busCtx, reg) {
			owners = append(owners, replayOwner{endpoint: filter.EndpointName, sources: reg.ReplaySourceScope})
		}
		if servesReplayStore(reg) {
			stores = append(stores, filter.EndpointName)
		}
	}

	var refusals []error
	var printed []string // The fix lines of the refusals before this one.
	for _, ps := range settings {
		addr := busCtx.peerToAddr[ps]
		for _, owner := range owners {
			if !busCtx.graph.PeerMatchesSessionScope(addr, owner.sources) {
				continue
			}
			if !peerFeeds(busCtx, addr, owner.endpoint, bgpevents.EventUpdate, events.DirReceived) {
				continue
			}
			for _, store := range stores {
				refusal := requireReplayStoreFed(busCtx, ps, owner.endpoint, store, printed)
				if refusal == nil {
					continue
				}
				refusals = append(refusals, refusal)
				printed = append(printed, strings.Split(refusal.Fix(), "\n")...)
			}
		}
	}
	return errors.Join(refusals...)
}

// servesSession reports whether the claim of reg covers a configured session, so
// that a client can be owed its replay.
func servesSession(settings []*reactor.PeerSettings, busCtx *bgpCompiledBusContext, reg *registry.Registration) bool {
	return slices.ContainsFunc(settings, func(ps *reactor.PeerSettings) bool {
		return busCtx.graph.PeerMatchesSessionScope(busCtx.peerToAddr[ps], reg.ClaimSessionScope)
	})
}

// endpointRegistration returns the compiled-in plugin that endpointName runs, or
// nil for an external program.
func endpointRegistration(busCtx *bgpCompiledBusContext, endpointName string) *registry.Registration {
	for i := range busCtx.endpoints {
		declared := &busCtx.endpoints[i]
		if declared.Name == endpointName {
			return registry.LookupWithoutYANG(declared.CompiledIdentity())
		}
	}
	return registry.LookupWithoutYANG(endpointName)
}

func peerFeeds(busCtx *bgpCompiledBusContext, addr, endpointName, eventType string, dir events.Direction) bool {
	namespace := events.LookupNamespaceID(bgpevents.Namespace)
	return slices.Contains(busCtx.graph.Receivers(namespace, events.LookupEventTypeID(eventType), dir, addr), endpointName)
}

// requireReplayStoreFed refuses when store lacks a message of ps that owner is
// sent: its received UPDATEs, or the state events that say whose they are. It
// answers nil when the store lacks neither. printed holds the fix lines of the
// refusals the operator reads before this one.
func requireReplayStoreFed(
	busCtx *bgpCompiledBusContext,
	ps *reactor.PeerSettings,
	owner, store string,
	printed []string,
) *opererr.Error {
	addr := busCtx.peerToAddr[ps]
	var missing []string
	if !peerFeeds(busCtx, addr, store, bgpevents.EventUpdate, events.DirReceived) {
		missing = append(missing, msgBGPUpdate)
	}
	if peerFeeds(busCtx, addr, owner, bgpevents.EventState, events.DirUnspecified) {
		if !peerFeeds(busCtx, addr, store, bgpevents.EventState, events.DirUnspecified) {
			missing = append(missing, msgBGPState)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	peerPath := busCtx.peerToPath[ps]
	ownerPath := endpointCanonicalPath(busCtx.compiled, owner)
	storePath := endpointCanonicalPath(busCtx.compiled, store)
	narrowedBy, fixes := replayStoreFixes(busCtx, peerPath, store, storePath, missing, printed)

	var problem, why textbuf.Buffer
	problem.Str("feature peer-up replay: peer ").Quoted(ps.Name).Str(" (").Str(peerPath).
		Str(") delivers ").Str(msgBGPUpdate).Str(" to ").Str(ownerPath).
		Str(" but does not deliver [ ").Join(missing, " ").Str(" ] to ").Str(storePath)
	why.Str(ownerPath).Str(" sends a client that comes up the routes it reads from ").Str(storePath).Str(". ")
	if slices.Contains(missing, msgBGPUpdate) {
		// Which of the two a client gets depends on whether the owner waits for
		// the store.
		why.Str("Without this peer's routes there, a new client is not sent them: ").
			Str("it comes up without them, or it waits two minutes and is sent no route at all")
	} else {
		// The down event is what removes the routes of an ended session.
		why.Str("That store drops a peer's routes when ").Str(msgBGPState).
			Str(" says that the session ended, so without it the store keeps the routes of a session that is down")
	}
	if len(narrowedBy) > 0 {
		why.Str(" (narrowed by ").Join(narrowedBy, ", ").Byte(')')
	}
	return opererr.New(problem.String(), why.String(), textbuf.Join(fixes, "\n"))
}

// busListCut is one list that keeps a message of a peer from an endpoint.
type busListCut struct {
	origin    pluginserver.BusRuleOrigin
	fallback  string // The block to edit when the rule records no source.
	direction string
	list      string
	msg       string
	member    string // What the list lacks, or holds deactivated.
	none      bool   // The list is the keyword none.
}

// locations returns the blocks the list is written in. The peer's own block and
// the block under bus can hold the same list, and a commit refuses the two when
// they differ, so each of them takes the edit.
func (c *busListCut) locations() []string {
	if len(c.origin.Sources) == 0 {
		return []string{c.fallback}
	}
	return c.origin.Sources
}

// editorLines returns the lines that add the member at location, in the order
// they are typed. The editor's set adds to a leaf-list and none stands alone, so
// none is deleted first. A set leaves a deactivated member deactivated, so that
// member is activated instead. A list written for one message replaces the
// block's list for it, so the line names the message exactly when the list that
// applies does.
//
// The editor refuses a second delete or activate of one member and accepts a
// second set. So a delete that printed holds is left out, and an activate that
// it holds is a set here.
func (c *busListCut) editorLines(tree *config.Tree, location string, printed []string) []string {
	var tb textbuf.Buffer
	tb.Str(configLocationWords(location)).Byte(' ').Str(c.direction)
	if c.origin.MessageTargets {
		tb.Str(" message ").Str(c.msg)
	}
	block := tb.String()
	list := block + " " + c.list + " "
	var lines []string
	if c.none {
		if line := "delete " + list + plugin.BusKeywordNone; !slices.Contains(printed, line) {
			lines = append(lines, line)
		}
	}
	if c.memberDeactivated(tree, strings.Fields(block)) {
		if line := "activate " + list + c.member; !slices.Contains(printed, line) {
			return append(lines, line)
		}
	}
	return append(lines, "set "+list+c.member)
}

// memberDeactivated reports whether the list in block holds the member
// deactivated. The compiled rule holds active members alone, so the tree
// answers. Each word of block names a container, or a list and then the key of
// one entry.
func (c *busListCut) memberDeactivated(tree *config.Tree, block []string) bool {
	for i := 0; i < len(block); i++ {
		next := tree.GetContainer(block[i])
		if next == nil && i+1 < len(block) {
			next = tree.GetList(block[i])[block[i+1]]
			i++
		}
		// A block that is not written holds no member.
		if next == nil {
			return false
		}
		tree = next
	}
	_, inactive := tree.MultiValueMemberState(c.list, c.member)
	return inactive
}

// feedCuts returns the lists that keep msg of peerPath from endpoint. Each list
// is judged by what it holds: a peer whose own list names the endpoint is not at
// fault when the endpoint's list omits the peer.
func feedCuts(compiled *pluginserver.CompiledBus, peerPath, endpoint, endpointPath, msg string) []busListCut {
	var cuts []busListCut
	if filter := compiled.Filter(peerPath); filter != nil {
		if rule := filter.SendRules[msg]; rule != nil {
			cut := busListCut{fallback: peerPath + " > bus", direction: "send", msg: msg}
			if !rule.Allowed {
				cut.origin, cut.list, cut.member, cut.none = rule.AllowOrigin, "allow", msg, filter.SendAllowNone
				cuts = append(cuts, cut)
			}
			if !rule.ToAll && !compiled.PathsCover(rule.ToPaths, endpointPath) {
				cut.origin, cut.list, cut.member, cut.none = rule.ToOrigin, "to", endpointPath, rule.ToNone
				cuts = append(cuts, cut)
			}
		}
	}
	if filter := lookupEndpointFilter(compiled, endpoint); filter != nil {
		if rule := filter.ReceiveRules[msg]; rule != nil {
			cut := busListCut{fallback: "bus > endpoint " + endpoint, direction: "receive", msg: msg}
			if !rule.Allowed {
				cut.origin, cut.list, cut.member, cut.none = rule.AllowOrigin, "allow", msg, filter.ReceiveAllowNone
				cuts = append(cuts, cut)
			}
			if !rule.FromAll && !compiled.PathsCover(rule.FromPaths, peerPath) {
				cut.origin, cut.list, cut.member, cut.none = rule.FromOrigin, "from", peerPath, rule.FromNone
				cuts = append(cuts, cut)
			}
		}
	}
	return cuts
}

// feedFixes returns the blocks whose lists keep the messages in missing from
// endpoint, and the editor lines that mend them, in the order an operator pastes
// them. The lines in printed are pasted before them. Both are empty when no list
// is at fault and another part of a bus block cuts the messages.
func feedFixes(
	busCtx *bgpCompiledBusContext,
	peerPath, endpoint, endpointPath string,
	missing, printed []string,
) (narrowedBy, fixes []string) {
	for _, msg := range missing {
		cuts := feedCuts(busCtx.compiled, peerPath, endpoint, endpointPath, msg)
		for i := range cuts {
			for _, location := range cuts[i].locations() {
				if !slices.Contains(narrowedBy, location) {
					narrowedBy = append(narrowedBy, location)
				}
				for _, line := range cuts[i].editorLines(busCtx.tree, location, printed) {
					if !slices.Contains(fixes, line) {
						fixes = append(fixes, line)
					}
				}
			}
		}
	}
	return narrowedBy, fixes
}

// replayStoreFixes is feedFixes for the store, with a fix in words when no list
// is at fault.
func replayStoreFixes(
	busCtx *bgpCompiledBusContext,
	peerPath, store, storePath string,
	missing, printed []string,
) (narrowedBy, fixes []string) {
	narrowedBy, fixes = feedFixes(busCtx, peerPath, store, storePath, missing, printed)
	if len(fixes) == 0 {
		var tb textbuf.Buffer
		fixes = append(fixes, tb.Str("remove the bus rule that keeps [ ").Join(missing, " ").
			Str(" ] of ").Str(peerPath).Str(" from ").Str(storePath).String())
	}
	return narrowedBy, fixes
}

// configLocationWords turns a rule's source ("/bgp/peer/edge1 > bus",
// "bus > endpoint store") into the words the editor takes for that block. A
// participant path stays one word where it is a list key.
func configLocationWords(source string) string {
	parts := strings.Split(source, " > ")
	if participant, ok := strings.CutPrefix(parts[0], "/"); ok {
		parts[0] = strings.ReplaceAll(participant, "/", " ")
	}
	return strings.Join(parts, " ")
}
