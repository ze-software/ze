// Design: docs/architecture/core-design.md — ExaBGP text command to ZeBGP translation
// Overview: bridge.go — startup protocol, bridge runtime
// Related: bridge_event.go — ZeBGP to ExaBGP JSON event translation
// Related: bridge_muxconn.go — MuxConn wire format parsing for post-startup I/O

package bridge

import (
	"errors"
	"fmt"
	"maps"
	"net/netip"
	"slices"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/core/bgp/nlri/flowspec"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ExaBGP's own word for each path attribute. One declaration serves both
// directions: the route grammar a script writes DOWN (bridgeRouteAttrs) and the
// text rendering of an event that goes UP (textAttributes). They are the same
// vocabulary, and two copies of it would disagree the first time ExaBGP renamed
// one.
const (
	bridgeAttrNextHop          = "next-hop"
	bridgeAttrOrigin           = "origin"
	bridgeAttrMED              = "med"
	bridgeAttrLocalPreference  = "local-preference"
	bridgeAttrASPath           = "as-path"
	bridgeAttrCommunity        = "community"
	bridgeAttrLargeCommunity   = "large-community"
	bridgeAttrExtCommunity     = "extended-community"
	bridgeAttrExtCommunityIPv6 = "extended-community-ipv6"
	bridgeAttrAtomicAggregate  = "atomic-aggregate"
	bridgeAttrAggregator       = "aggregator"
	bridgeAttrOriginatorID     = "originator-id"
	bridgeAttrClusterList      = "cluster-list"
	bridgeAttrAIGP             = "aigp"
	bridgeAttrLabel            = "label"
	bridgeAttrRouteDist        = "route-distinguisher"
	bridgeAttrPathInformation  = "path-information"
	bridgeAttrWatchdog         = "watchdog"
	bridgeAttrRouteName        = "name"
)

// The two keys an UPDATE's body carries in ze JSON: its path attributes and its
// NLRI, by family (docs/architecture/api/json-format.md).
const (
	bridgeUpdateAttr = "attr"
	bridgeUpdateNLRI = "nlri"
)

// The two verbs an ExaBGP route line starts with, and the two-word forms
// convertRoute reads first.
const (
	announceRoute = "announce route"
	withdrawRoute = "withdraw route"
	announceVerb  = "announce"
	withdrawVerb  = "withdraw"
)

// bridgeEveryPeer is the ze peer selector for every configured session. An
// ExaBGP line that names no neighbor goes to every neighbor, so the bridge
// translates it with this selector.
const bridgeEveryPeer = "*"

// Translation is what the bridge makes of one ExaBGP line: the ze command to
// dispatch, and the selector whose forward pool the caller flushes once that
// command is acknowledged.
//
// The selector travels WITH the command because the builder that wrote the
// command already knew it. Reading it back out of the finished string stated one
// fact twice, and the two statements disagreed in silence: the route test
// answered on a substring that survives any change of leading token, while the
// selector test answered on that token, so a moved grammar left every flush
// skipped with no error and no log line (ai/rules/principles.md).
type Translation struct {
	// Commands are the lines to hand to ze's dispatcher, in order. Most ExaBGP
	// lines become exactly one.
	//
	// One line becomes SEVERAL because ExaBGP puts each prefix on its OWN
	// UPDATE. `announce attributes med 100 next-hop 101.1.101.1 nlri
	// 1.0.0.1/32 1.0.0.2/32` is two UPDATEs on the wire, and a route carrying
	// `split /23` is one per piece. A single ze command naming both prefixes is
	// ONE update, which is a different thing on the wire from what the script
	// asked for, and it is what api-attributes and api-announcement caught.
	Commands []Command
	// Selector names the peers Command addresses. It is set whenever Route is,
	// and no caller reads it otherwise.
	Selector string
	// Route says Command puts an UPDATE on a wire, so a per-peer flush is owed
	// after the dispatch is acknowledged.
	Route bool
	// Local is set when the bridge answers the line itself. Command is empty
	// then, and a caller MUST read this before it reads Nothing: a local action
	// carries no command and is not an empty line.
	Local LocalAction
	// APIVersion is the `api version` line when Local is LocalAPIVersion. The
	// answer depends on the script's version and the fleet's setting, which the
	// runner holds, so the runner performs it (APIVersionRequest.Answer).
	APIVersion APIVersionRequest
	// ShowNeighbor is the parsed `show neighbor` or `peer [<sel>] show` query
	// when Local is LocalShowNeighbor. Stored by pointer so BatchLine stays
	// compact on the route hot path.
	ShowNeighbor *ShowNeighborQuery
}

// Command is one ze command line, with the route it carries named by the
// translator that wrote it.
//
// The key travels WITH the command for the reason the selector does: the
// builder that wrote the command already held the family, the verb and the
// NLRI. Reading them back out of the finished string would state one fact
// twice, and the second statement drifts the moment the `send bgp` grammar
// moves, with no test red (ai/rules/principles.md).
type Command struct {
	// Text is the ze command line to dispatch.
	Text string
	// Key names the routes Text carries, for the batch netting. It is zero for
	// every command that carries no route.
	Key RouteKey
	// Withdrawal is the ze command that withdraws what Text announces, written
	// by the builder that wrote Text, from the same tokens. The runner
	// dispatches it when the script that announced the route exits with its
	// routes withdrawn (ExaBGP's withdraw_owner). It is empty for a withdrawal
	// and for every command that carries no route.
	Withdrawal string
	// WithdrawsAdjRIBOut says Text withdraws every route the Adj-RIB-Out of
	// its line's selector holds: ExaBGP's `clear adj-rib out`. Net cancels the
	// route commands written for that selector earlier in the batch and keeps
	// every command written after it after it (bridge_batch.go).
	WithdrawsAdjRIBOut bool
	// RouteRefresh says Text asks a peer to send its routes again. The peer's
	// UPDATEs answer this command, so the runner holds the script's events
	// until the line is answered (ScriptLines.answer).
	RouteRefresh bool
	// Watchdog is the watchdog an announce gives its route to, or empty. The
	// route is then the watchdog's: the runner hands Text and Withdrawal to the
	// bgp-watchdog plugin with the script that gave it (watchdogGiveCommand),
	// which sends Text now or, with Held, at `announce watchdog <name>`.
	Watchdog string
	// Held says the route given to Watchdog starts withdrawn (ExaBGP's
	// `withdraw` flag). It means nothing without Watchdog.
	Held bool
	// Selector overrides Translation.Selector for this command when non-empty.
	// A single script line that splits across peers with different next hops
	// (such as an IPv4 `next-hop self` announce reaching both IPv4 and IPv6
	// neighbors) places each partition's selector on its Command so netting,
	// flushing, watchdog hand-off, and failure attribution address each
	// partition separately while AnswerBatch emits one answer for the line.
	Selector string
}

// RouteKey names the routes one command carries.
//
// It is the family and the NLRI tokens as the command writes them, which is
// the key ExaBGP nets on: `Change.index` is the family plus `NLRI.index()` and
// carries no action, so one route's announce and its withdrawal share a key
// (src/exabgp/rib/change.py, upstream exa-networks/exabgp).
type RouteKey struct {
	// Family is the ze family word: `ipv4/unicast`, `ipv4/flow` and the rest.
	Family string
	// NLRI is the command's NLRI tokens, joined by one space, in the order the
	// command writes them. A command that carries several prefixes carries them
	// all, so a withdrawal cancels an announce only when it names exactly the
	// same routes. That is coarser than ExaBGP's per-prefix index and it errs
	// the safe way: it can leave a frame on the wire, never remove one.
	NLRI string
	// Withdraw says the command's NLRI verb is `del`.
	Withdraw bool
}

// Route reports whether this key names a route the netting can act on.
//
// A command that carries no route -- an End-of-RIB, a flush, a teardown -- has
// the zero key, and the zero key is NOT a route rather than a route with an
// empty name: two commands that name nothing must never cancel each other
// (ai/rules/principles.md).
func (k RouteKey) Route() bool { return k.Family != "" && k.NLRI != "" }

// routeIdentity is one route without the action, scoped by watchdog ownership,
// which is what an announce and its withdrawal share.
type routeIdentity struct {
	watchdog string
	family   string
	nlri     string
}

func (k RouteKey) identity(watchdog string) routeIdentity {
	return routeIdentity{watchdog: watchdog, family: k.Family, nlri: k.NLRI}
}

// textCommands wraps command lines that carry no route.
func textCommands(texts ...string) []Command {
	commands := make([]Command, 0, len(texts))
	for _, text := range texts {
		commands = append(commands, Command{Text: text})
	}
	return commands
}

// LocalAction is a command the bridge performs ITSELF rather than dispatching.
//
// The ExaBGP API's ack control is the whole set. A script turns acks off, sends
// commands it does not want answered, and turns them back on, and the three
// words differ in WHEN the silence starts: `disable-ack` is acked and silences
// what follows, `silence-ack` is not acked at all, and `enable-ack` is acked and
// resumes.
type LocalAction uint8

const (
	// LocalNone is the ordinary line: it carries a command to dispatch.
	LocalNone LocalAction = iota
	// LocalAckEnable resumes acks, and this command is acked.
	LocalAckEnable
	// LocalAckDisableAfter stops acks after this command, which is acked.
	LocalAckDisableAfter
	// LocalAckDisableNow stops acks immediately, so this command is not acked.
	LocalAckDisableNow
	// LocalPing answers ExaBGP's health check as JSON, then done.
	LocalPing
	// LocalPingText answers the health check as text, then done: the line
	// carried the `text` keyword.
	LocalPingText
	// LocalAPIVersion is `api version [<value>]`: the runner writes its answer
	// line, then done, or error when the value is refused.
	LocalAPIVersion
	// LocalStatus is `status` or `daemon status`: the runner reads every
	// peer's state from ze and writes ExaBGP's daemon status, then done
	// (StatusPeers, StatusReply).
	LocalStatus
	// LocalGroup is a `group` line, or a route line an open group holds: the
	// runner writes the group's answer line, if any, then done, or error when
	// the group refused the line (Group, ScriptLines.Batch).
	LocalGroup
	// LocalShowNeighbor is `show neighbor ...` (API 4) or `peer [<sel>] show ...`
	// (API 6): the runner settles earlier lines in the batch, queries authorized
	// peer session facts from ze, and writes the profile reply before done.
	LocalShowNeighbor
)

// statusWord is ExaBGP's daemon status command, `status` in API 4 and
// `daemon status` in API 6.
const statusWord = "status"

// shutdownWord and pingWord are ExaBGP's v4 spellings of `daemon shutdown` and
// `session ping` (v6ControlSpellings).
const (
	shutdownWord = "shutdown"
	pingWord     = "ping"
)

// The v4 acknowledgement controls: `session ack enable|disable|silence` in API
// 6 (v6ControlSpellings).
const (
	enableAckWord  = "enable-ack"
	disableAckWord = "disable-ack"
	silenceAckWord = "silence-ack"
)

// versionWord is ExaBGP's v4 spelling of `system version`.
const versionWord = "version"

// apiWord and apiVersionWord are the two words of ExaBGP's `api version`
// command, which reads or sets the API version of the script that sends it.
const (
	apiWord        = "api"
	apiVersionWord = "version"
)

// The words of ExaBGP's adj-rib commands, `clear adj-rib in|out`, `flush
// adj-rib out` and `show adj-rib in|out`.
const (
	clearWord  = "clear"
	adjRIBWord = "adj-rib"
	ribInWord  = "in"
	ribOutWord = "out"
)

// neighborWord is the word of ExaBGP's v4 commands that name a neighbor:
// `neighbor <ip> ...`, `show neighbor`, `create|delete neighbor`.
const neighborWord = "neighbor"

// unspecifiedName is what String writes for an enum's unset zero value.
const unspecifiedName = "unspecified"

// Nothing reports a line that carries no command: a blank line, or a comment.
// It is an ANSWER rather than a failure, and it is named so that no caller has
// to read an empty Command as one.
func (t Translation) Nothing() bool { return len(t.Commands) == 0 }

// ErrLineNotTranslated is what TranslateLine answers for a line the bridge does
// not read. The bridge refuses such a line rather than forwarding it, because a
// forwarded line dies at ze's dispatcher as an unknown command with no mention
// of the bridge that sent it.
var ErrLineNotTranslated = errors.New("the ExaBGP bridge does not translate this line")

// bridgePassthrough is the ONE ExaBGP line that still reaches ze's dispatcher
// unchanged. `help` is the bridge's own word rather than a route, ze declares it
// as ze-meta:bgp-help, and it is the single member bridgeSurface keeps
// (internal/component/command/grammar/checker.go).
const bridgePassthrough = "help"

// TranslateLine converts one ExaBGP text command into the ze command that sends
// it, and names the peers that command addresses.
//
// ExaBGP: neighbor <ip> announce route <prefix> next-hop <nh> [origin <o>] ...
// ZeBGP:  send bgp <ip> update text nhop <nh> origin <o> nlri add <prefix>.
//
// A line that names no neighbor names no destination, and ExaBGP sends such a
// line to the peers that attach the process that wrote it. This package
// function carries no process, so it sends to every peer: `announce route
// <prefix>` becomes `send bgp * update text nlri add <prefix>`.
// Translator.Peers is how a script narrows that.
//
// Every other line is REFUSED by name. The passthrough that forwarded it used to
// carry ze's own announce and withdraw spellings, which have moved under
// `send bgp <selector>` and are translator output now, so what it carried is
// gone and what remains of it is an untyped path from a script's stdout to ze's
// dispatcher.
func TranslateLine(line string) (Translation, error) {
	return Translator{}.Line(line)
}

// Translator carries what a translation needs beyond the line itself.
//
// A line that names no neighbor is every peer that attaches THIS script, and
// which peers those are is the neighbor's `api { processes [ ... ] }` list
// rather than anything the script writes. A zero Translator sends an
// unaddressed line to every peer, which is what one process serving every
// neighbor means.
type Translator struct {
	// Families are the families this bridge declared, in ze spelling
	// ("ipv4/unicast"). No translation reads them since a bare End-of-RIB
	// became IPv4 unicast alone, as ExaBGP's api_eor reads it. The field and
	// its writers (bridge.go, bridgerun.New) are owed a removal.
	Families []string
	// Peers are the addresses of the peers that this script's bus send filter
	// permits (`send > to`). An empty list with NoPeers == false means every
	// peer (unscoped).
	//
	// ExaBGP scopes a process's commands the same way: Reactor.peers(service)
	// answers every peer when the service is empty, and otherwise the peers
	// whose api block names that process
	// (src/exabgp/reactor/loop.py, Reactor.peers).
	Peers []string
	// NoPeers is true when the script's bus send filter explicitly permits no
	// peers (`send { to none; }`). Every peer-scoped command then fails with
	// errSelectorMatchesNoPeer rather than falling back to the wildcard.
	NoPeers bool
	// APIEndpoints maps ExaBGP process names written in `create neighbor ... api <process>`
	// and `peer create ... api <process>` to Ze bus endpoint names. When empty,
	// OwnEndpointName (when set) maps the wrapper's own script alone; any
	// unmapped process name refuses the peer creation by name.
	APIEndpoints map[string]string
	// OwnEndpointName is this wrapper's bus endpoint name, used as the fallback
	// mapping for its own process name when APIEndpoints is not populated.
	OwnEndpointName string
	// PeerRouterIDs maps a remote peer's IP address to its local IPv4 BGP
	// router-id. When an IPv4 announcement carries `next-hop self` for an IPv6
	// neighbor present in this map, the bridge replaces `self` with that
	// router-id so Ze sends a traditional IPv4 NEXT_HOP (matching ExaBGP's
	// Session.ip_self / Neighbor.ip_self).
	PeerRouterIDs map[netip.Addr]netip.Addr
	// WildcardPeers is the ordered list of remote peer addresses used to expand
	// an unscoped wildcard (`*`) selector when an IPv4 announcement carries
	// `next-hop self` and at least one peer is IPv6 with an entry in
	// PeerRouterIDs.
	WildcardPeers []string
}

// SetAPIEndpointMap installs a copy of endpoints as the ExaBGP process-name to
// Ze bus endpoint-name map used by `create neighbor ... api <process>`.
func (t *Translator) SetAPIEndpointMap(endpoints map[string]string) {
	if len(endpoints) == 0 {
		t.APIEndpoints = nil
		return
	}
	t.APIEndpoints = maps.Clone(endpoints)
}

// errSelectorMatchesNoPeer refuses a line whose selector names no peer this
// script feeds: every address it named is outside Translator.Peers, or carried
// a qualifier no ze session can satisfy (splitNeighborSelector).
var errSelectorMatchesNoPeer = errors.New("the selector matches no peer")

// servedSelector narrows a selector of addresses to the peers this script
// feeds, as ExaBGP matches a selector against Reactor.peers(service) only
// (match_neighbors, reactor/api/command/limit.py). unmatched is set when none
// is left. When len(t.Peers) > 0, an explicit wildcard (`*`) narrows to
// t.everyPeer() so commands address only permitted peers and avoid per-peer
// bus refusal warnings (Q-E3). When t.NoPeers is set (`send { to none; }`),
// every selector is unmatched.
func (t Translator) servedSelector(selector string) (narrowed string, unmatched bool) {
	if t.NoPeers {
		return "", true
	}
	if len(t.Peers) == 0 {
		return selector, false
	}
	if selector == bridgeEveryPeer {
		return t.everyPeer(), false
	}
	if selector == t.everyPeer() {
		return selector, false
	}
	served := make(map[netip.Addr]bool, len(t.Peers))
	for _, peer := range t.Peers {
		if address, err := netip.ParseAddr(peer); err == nil {
			served[address] = true
		}
	}
	var kept []string
	for named := range strings.SplitSeq(selector, ",") {
		address, err := netip.ParseAddr(named)
		if err != nil {
			// Not an address: ze's dispatcher reads it and answers for it.
			kept = append(kept, named)
			continue
		}
		if served[address] {
			kept = append(kept, named)
		}
	}
	if len(kept) == 0 {
		return "", true
	}
	return selectorForAddresses(kept), false
}

// everyPeer answers the selector for a line that names no neighbor: the peers
// this script serves, or the wildcard when it serves them all.
func (t Translator) everyPeer() string {
	if len(t.Peers) == 0 {
		return bridgeEveryPeer
	}
	return selectorForAddresses(t.Peers)
}

// Line converts one ExaBGP text command, as TranslateLine does, with the
// translator's own context available to it.
func (t Translator) Line(line string) (Translation, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, "#") {
		return Translation{}, nil
	}

	// `api version` reads or moves the bridge's own setting and reaches no
	// peer, so it is read before any selector.
	if request, ok := apiVersionRequest(line); ok {
		return Translation{Local: LocalAPIVersion, APIVersion: request}, nil
	}

	// ExaBGP pads a command to align it in a script, and its own qa/api corpus
	// writes `announce` and `route` with 38 spaces between them. Every match
	// below is on token text, so the run of spaces is collapsed once here
	// rather than guarded against at each site. Neighbor inspection is parsed
	// before v4ControlSpelling (to preserve API 4 vs API 6 semantics) and before
	// servedSelector (because peer inspection uses `cli:show bgp peer` daemon
	// grants rather than `cli:send bgp` route-scoping). A v6 control line is
	// read in its v4 spelling from here on (v4ControlSpelling), so both
	// spellings of a word reach one translation, and one refusal, which still
	// quotes the line as the script wrote it.
	rawCollapsed := strings.Join(strings.Fields(line), " ")
	if query, ok, err := parseShowNeighbor(rawCollapsed); ok {
		if err != nil {
			return Translation{}, fmt.Errorf("%w: %q", err, line)
		}
		return Translation{Local: LocalShowNeighbor, ShowNeighbor: &query}, nil
	}
	collapsed := v4ControlSpelling(rawCollapsed)
	// Peer-independent local control commands (`enable-ack`, `disable-ack`,
	// `silence-ack`, `ping`, `status`) address no BGP peer, so a receive-only
	// script with `NoPeers: true` (`send { to none; }`) can still issue them.
	if translation, ok := convertLocalControl(collapsed); ok {
		return translation, nil
	}
	if translation, ok, err := t.convertPeerIndependent(collapsed, line); ok {
		return translation, err
	}
	selector, rest, unmatched := splitNeighborSelector(collapsed, t.everyPeer())
	if !unmatched {
		selector, unmatched = t.servedSelector(selector)
	}
	if unmatched {
		// X-24: ExaBGP's dispatcher refuses a selector that matches no peer
		// (NoMatchingPeers, reactor/api/dispatch/common.py) and answers the
		// error marker; it sends nothing.
		return Translation{}, fmt.Errorf("%w: %q; name a peer this process feeds, or write no selector",
			errSelectorMatchesNoPeer, line)
	}

	if translation, ok := convertControl(selector, rest); ok {
		return translation, nil
	}
	if translation, ok, err := t.convertNeighborControl(selector, rest); ok {
		if err != nil {
			return Translation{}, fmt.Errorf("%w: %q", err, line)
		}
		return translation, nil
	}
	if translation, ok, err := convertRouteRefresh(selector, rest); ok {
		if err != nil {
			return Translation{}, fmt.Errorf("%w: %q", err, line)
		}
		return translation, nil
	}
	if refused, err := convertOperational(rest); refused {
		return Translation{}, err
	}
	// A route line's words are its words after its backslash escapes are
	// resolved, so a `\n` a script wrote ends a word as a newline would.
	// ExaBGP resolves them only on the lines its configuration lexer reads
	// (route, flow, vpls and attribute commands: lex_command and read_command,
	// configuration/grammar/lexer.py at f9bfb853b; Tokeniser.set_api in 4.2 and
	// 5.0). Its neighbor control, refresh and operational lines read the raw
	// text, so the converters above see the backslashes as written.
	resolved, err := resolveLineEscapes(rest)
	if err != nil {
		return Translation{}, fmt.Errorf("%w: %q", err, line)
	}
	rest = strings.Join(strings.Fields(resolved), " ")
	if commands, translated, err := t.convertRoute(selector, rest); translated {
		if err != nil {
			return Translation{}, fmt.Errorf("%w: %q", err, line)
		}
		return Translation{Commands: commands, Selector: selector, Route: true}, nil
	}
	if strings.EqualFold(rest, bridgePassthrough) {
		return Translation{Commands: textCommands(bridgePassthrough)}, nil
	}
	return Translation{}, fmt.Errorf("%w: %q", ErrLineNotTranslated, line)
}

// convertControl translates the ExaBGP API commands that are not routes.
//
// An ExaBGP script drives more than announcements: it clears and flushes the
// adj-RIB, turns the command acknowledgement on and off, drives a watchdog
// group, and asks the daemon to stop. The bridge answered none of these until
// 2026-09-05, so every script that used one stopped there, and 29 of the 40
// ported qa/api tests ended after their first frame.
//
// Each mapping is to a command ze declares, checked against the live registry
// rather than assumed:
//
//	clear adj-rib in            -> clear bgp rib in <sel>         (ze-bgp:rib-clear-in)
//	clear adj-rib out           -> clear bgp rib advertised <sel> (ze-bgp:rib-clear-advertised)
//	flush adj-rib out           -> clear bgp rib out <sel>        (ze-bgp:rib-clear-out)
//	announce watchdog <name>    -> request bgp watchdog announce if-exists name <name>
//	withdraw watchdog <name>    -> request bgp watchdog withdraw if-exists name <name>
//	shutdown, request shutdown  -> request shutdown           (ze-plugin:system-daemon-shutdown)
//	enable-ack, disable-ack, silence-ack -> answered by the bridge itself
//	ping [text]                 -> answered by the bridge itself (bridge_ping.go)
//
// Each v6 spelling (`daemon shutdown`, `session ack disable`, `session ping`,
// `rib clear out`, ...) arrives here already in its v4 spelling
// (v4ControlSpelling in Translator.Line).
//
// The watchdog forms are read BEFORE convertRoute although they start with the
// announce and withdraw verbs. convertRoute would refuse them anyway, because
// `watchdog <name>` states no family, but a reader should not have to know that
// to see which branch takes them.
// convertLocalControl translates the peer-independent local control lines
// (`enable-ack`, `disable-ack`, `silence-ack`, `ping`, `status`). These never
// target a BGP peer and therefore remain usable when Translator.NoPeers is set.
func convertLocalControl(rest string) (Translation, bool) {
	fields := strings.Fields(strings.ToLower(rest))
	if len(fields) == 0 {
		return Translation{}, false
	}
	switch {
	case len(fields) == 1 && fields[0] == enableAckWord:
		return Translation{Local: LocalAckEnable}, true
	case len(fields) == 1 && fields[0] == disableAckWord:
		return Translation{Local: LocalAckDisableAfter}, true
	case len(fields) == 1 && fields[0] == silenceAckWord:
		return Translation{Local: LocalAckDisableNow}, true
	case fields[0] == pingWord:
		return Translation{Local: pingAction(fields)}, true
	case fields[0] == statusWord:
		return Translation{Local: LocalStatus}, true
	}
	return Translation{}, false
}

// The first words of ExaBGP's neighbor control lines, read off a script's stdout.
// enumeration: exempt (ExaBGP's process API spells these two control words; they are the script's input language, not Ze CLI verbs)
const (
	createVerb = "create"
	deleteVerb = "delete"
)

// convertPeerIndependent translates commands that do not address peers from
// Translator.Peers (`shutdown`, `help`, `announce/withdraw watchdog`,
// `create neighbor`, `delete neighbor`) so a receive-only endpoint with
// `Translator.NoPeers == true` can still translate them; daemon-side bus and
// command authorization remains authoritative.
func (t Translator) convertPeerIndependent(collapsed, rawLine string) (Translation, bool, error) {
	fields := strings.Fields(strings.ToLower(collapsed))
	if len(fields) == 0 {
		return Translation{}, false, nil
	}
	if fields[0] == createVerb {
		return t.convertPeerIndependentNeighbor(collapsed, rawLine)
	}
	if fields[0] == deleteVerb {
		return t.convertPeerIndependentNeighbor(collapsed, rawLine)
	}
	if len(fields) == 1 && fields[0] == shutdownWord {
		return Translation{Commands: textCommands("request shutdown"), Selector: bridgeEveryPeer}, true, nil
	}
	if len(fields) == 2 && fields[0] == "request" && fields[1] == shutdownWord {
		return Translation{Commands: textCommands("request shutdown"), Selector: bridgeEveryPeer}, true, nil
	}
	if len(fields) == 1 && fields[0] == bridgePassthrough {
		return Translation{Commands: textCommands(bridgePassthrough)}, true, nil
	}
	if len(fields) == 3 && fields[1] == bridgeAttrWatchdog &&
		(fields[0] == announceVerb || fields[0] == withdrawVerb) {
		return Translation{
			Commands: textCommands(watchdogMoveCommand(fields[0], strings.Fields(collapsed)[2])),
			Selector: bridgeEveryPeer,
		}, true, nil
	}
	return Translation{}, false, nil
}

func (t Translator) convertPeerIndependentNeighbor(collapsed, rawLine string) (Translation, bool, error) {
	translation, ok, err := t.convertNeighborControl(bridgeEveryPeer, collapsed)
	if !ok {
		return Translation{}, false, nil
	}
	if err != nil {
		return Translation{}, true, fmt.Errorf("%w: %q", err, rawLine)
	}
	return translation, true, nil
}

func convertControl(selector, rest string) (Translation, bool) {
	if translation, ok := convertLocalControl(rest); ok {
		return translation, true
	}
	// Peer-scoped API 6 RIB commands (`peer <sel> rib clear|flush ...`) arrive
	// here with `rest` still in v6 spelling because v4ControlSpelling ran
	// before splitNeighborSelector stripped the peer selector.
	if strings.HasPrefix(strings.ToLower(rest), "rib ") {
		rest = v4ControlSpelling(rest)
	}
	fields := strings.Fields(strings.ToLower(rest))
	if len(fields) == 0 {
		return Translation{}, false
	}
	var tb textbuf.Buffer
	switch {
	case len(fields) == 1 && fields[0] == shutdownWord,
		len(fields) == 2 && fields[0] == "request" && fields[1] == shutdownWord:
		return Translation{Commands: textCommands("request shutdown"), Selector: selector}, true
	case len(fields) == 3 && fields[0] == clearWord && fields[1] == adjRIBWord && fields[2] == ribInWord:
		// ze refuses `clear bgp rib in|out|advertised` without a selector,
		// because the all-peers effect must be typed. ExaBGP's neighbor-less
		// form means every peer the process serves, which is what selector
		// already holds (everyPeer), so the selector is always written in.
		return Translation{
			Commands: textCommands(tb.Str("clear bgp rib in ").Str(selector).String()),
			Selector: selector,
		}, true
	case len(fields) == 3 && fields[0] == clearWord && fields[1] == adjRIBWord && fields[2] == ribOutWord:
		// ExaBGP withdraws every route the adj-rib-out holds
		// (OutgoingRIB.withdraw at the pin): ze's engine-side withdrawal of
		// the session's Adj-RIB-Out, not bgp-rib's resend.
		command := Command{Text: tb.Str("clear bgp rib advertised ").Str(selector).String(), WithdrawsAdjRIBOut: true}
		return Translation{Commands: []Command{command}, Selector: selector}, true
	case len(fields) == 3 && fields[0] == flushWord && fields[1] == adjRIBWord && fields[2] == ribOutWord:
		// ExaBGP resends the adj-rib-out (OutgoingRIB.resend at the pin),
		// bracketed by BoRR and EoRR when Enhanced Route Refresh was
		// negotiated: bgp-rib's resend does both.
		return Translation{
			Commands: textCommands(tb.Str("clear bgp rib out ").Str(selector).String()),
			Selector: selector,
		}, true
	case len(fields) == 3 && fields[1] == bridgeAttrWatchdog &&
		(fields[0] == announceVerb || fields[0] == withdrawVerb):
		return Translation{
			Commands: textCommands(watchdogMoveCommand(fields[0], strings.Fields(rest)[2])),
			Selector: selector,
		}, true
	}
	return Translation{}, false
}

// convertRoute translates one ExaBGP announce or withdraw into the ze command
// that sends it to the peers the selector names. It reports false when the line
// names no form the bridge translates, and it writes nothing then.
//
// The caller decides what an untranslated line becomes, because the answer
// differs between a line that names a neighbor and a line that does not.
func (t Translator) convertRoute(selector, rest string) ([]Command, bool, error) {
	restLower := strings.ToLower(rest)

	// The three forms that are not `<verb> <route>`: an End-of-RIB, which
	// carries no route; the attributes form, which carries several; and the
	// braced flow route, whose body is a nested grammar rather than a token
	// run (bridge_flow.go).
	if commands, matched, err := convertEOR(selector, rest); matched {
		return commands, true, err
	}
	if strings.HasPrefix(restLower, announceVerb) || strings.HasPrefix(restLower, withdrawVerb) {
		verb := nlriAdd
		body := strings.TrimSpace(rest[len(announceVerb):])
		if strings.HasPrefix(restLower, withdrawVerb) {
			verb = nlriDel
			body = strings.TrimSpace(rest[len(withdrawVerb):])
		}
		if commands, matched, err := t.convertAttributesForm(selector, rest, verb); matched {
			return commands, true, err
		}
		// ExaBGP writes a flowspec route with no family word, `flow route
		// ...`, as well as the family-qualified `ipv4 flow ...` that
		// convertFamilyRoute reads below.
		if commands, matched, err := t.convertFlowRouteCommands(selector, flowFamilyDefault, verb, body); matched {
			if err != nil {
				return nil, true, err
			}
			return commands, true, nil
		}
	}

	if strings.HasPrefix(restLower, announceRoute) {
		command, err := t.convertAnnounce(selector, rest[len(announceRoute):])
		return command, true, err
	}
	if strings.HasPrefix(restLower, withdrawRoute) {
		command, err := t.convertWithdraw(selector, rest[len(withdrawRoute):])
		return command, true, err
	}
	if strings.HasPrefix(restLower, announceVerb) {
		return t.convertAnnounceFamily(selector, rest[len(announceVerb):])
	}
	if strings.HasPrefix(restLower, withdrawVerb) {
		return t.convertWithdrawFamily(selector, rest[len(withdrawVerb):])
	}
	return nil, false, nil
}

// nextHopSelfWord is the keyword a script writes for `next-hop self`.
const nextHopSelfWord = "self"

// nhopAttrPrefix is the update-text prefix written for an explicit next hop.
const nhopAttrPrefix = "nhop "

// nextHopPartition is one target peer group when an IPv4 `next-hop self`
// announcement splits across peers with different effective next hops.
type nextHopPartition struct {
	selector string
	nextHop  string // empty keeps `self`; non-empty is the IPv4 router-id
}

// isIPv4Family reports whether family is an IPv4 address family (`ipv4/*`).
func isIPv4Family(family string) bool {
	return strings.HasPrefix(family, bridgeAFIv4+"/")
}

// partitionIPv4NextHopSelf splits selector into deterministic peer groups when
// at least one target is an IPv6 peer with a valid IPv4 router-id in
// t.PeerRouterIDs. It returns nil when no target needs rewriting, leaving the
// original selector (including `*`) untouched.
func (t Translator) partitionIPv4NextHopSelf(selector string) []nextHopPartition {
	if len(t.PeerRouterIDs) == 0 {
		return nil
	}
	var targets []string
	if selector == bridgeEveryPeer {
		if len(t.WildcardPeers) == 0 {
			return nil
		}
		targets = t.WildcardPeers
	} else {
		targets = strings.Split(selector, ",")
	}

	hasOverride := false
	for _, target := range targets {
		if _, ok := t.ipv6PeerRouterID(target); ok {
			hasOverride = true
			break
		}
	}
	if !hasOverride {
		return nil
	}

	type group struct {
		nextHop string
		peers   []string
	}
	groups := make([]group, 0, 2)
	indexByNH := make(map[string]int, 2)
	for _, target := range targets {
		nh := ""
		if rid, ok := t.ipv6PeerRouterID(target); ok {
			nh = rid.String()
		}
		idx, exists := indexByNH[nh]
		if !exists {
			idx = len(groups)
			indexByNH[nh] = idx
			groups = append(groups, group{nextHop: nh})
		}
		groups[idx].peers = append(groups[idx].peers, target)
	}

	partitions := make([]nextHopPartition, 0, len(groups))
	for _, g := range groups {
		partitions = append(partitions, nextHopPartition{
			selector: selectorForAddresses(g.peers),
			nextHop:  g.nextHop,
		})
	}
	return partitions
}

// ipv6PeerRouterID returns the local IPv4 router-id for an IPv6 peer address
// when present and valid in t.PeerRouterIDs.
func (t Translator) ipv6PeerRouterID(peer string) (netip.Addr, bool) {
	addr, err := netip.ParseAddr(peer)
	if err != nil {
		return netip.Addr{}, false
	}
	if !addr.Is6() {
		return netip.Addr{}, false
	}
	rid, ok := t.PeerRouterIDs[addr]
	if !ok {
		return netip.Addr{}, false
	}
	if !rid.IsValid() {
		return netip.Addr{}, false
	}
	if !rid.Is4() {
		return netip.Addr{}, false
	}
	return rid, true
}

// routeCommands renders route commands for selector, partitioning IPv4
// announcements carrying `next-hop self` when any target is an IPv6 peer with
// a local IPv4 router-id in t.PeerRouterIDs.
func (t Translator) routeCommands(selector, family, verb string, attrs routeAttributes, nlriTokens []string, perNLRI bool) []Command {
	if verb == nlriAdd && isIPv4Family(family) && attrs.hasNextHopSelf() {
		if partitions := t.partitionIPv4NextHopSelf(selector); len(partitions) > 0 {
			commands := make([]Command, 0, len(partitions))
			for _, part := range partitions {
				partCmds := oneCommandPerNLRI(part.selector, family, verb, attrs.withNextHop(part.nextHop), nlriTokens, perNLRI)
				for i := range partCmds {
					partCmds[i].Selector = part.selector
				}
				commands = append(commands, partCmds...)
			}
			return commands
		}
	}
	return oneCommandPerNLRI(selector, family, verb, attrs, nlriTokens, perNLRI)
}

// buildRouteCommand renders one ze update-text command from a family, an NLRI
// and the attribute tail that follows it.
//
// It is the ONE place a route command is assembled, so the two ExaBGP spellings
// -- `announce route <prefix>` and `announce <afi> <safi> <nlri>` -- cannot
// disagree about which attributes they carry, which is exactly what they did
// until 2026-09-05 (bridge_attribute.go).
func (t Translator) buildRouteCommand(selector, family, verb, body string) ([]Command, error) {
	nlriTokens, attrTokens := splitRouteBodyForFamily(family, strings.Fields(strings.TrimSpace(body)))
	nlriTokens = shapePluginNLRI(family, nlriTokens)
	nlriTokens, err := defaultPrefixLengths(family, nlriTokens)
	if err != nil {
		return nil, err
	}
	attrs, err := parseFamilyRouteAttributes(family, attrTokens)
	if err != nil {
		return nil, err
	}
	// `split /<n>` announces the PIECES and not the prefix that was written, so
	// the one NLRI becomes several before the command is built.
	if attrs.Split > 0 {
		if len(nlriTokens) != 1 {
			return nil, fmt.Errorf("%w: split needs exactly one prefix", errSplitLength)
		}
		nlriTokens, err = splitPrefixes(nlriTokens, &attrs)
		if err != nil {
			return nil, err
		}
	}
	warnRouteLine(attrs)

	return t.routeCommands(selector, family, verb, attrs, nlriTokens, false), nil
}

// oneCommandPerNLRI renders the ze commands for one ExaBGP route line.
//
// perNLRI is FALSE for every caller today, and the parameter is kept because
// the question it asks is real: are these tokens several routes or the several
// tokens of one? What it must NOT be used for is framing. Whether two prefixes
// share an UPDATE is the destination peer's `behavior { group-updates }` leaf,
// and splitting here decided it for ze: api-attributes-path leaves the leaf at
// its default and expects ONE frame carrying both prefixes, while
// api-attributes sets it false and expects two.
func oneCommandPerNLRI(selector, family, verb string, attrs routeAttributes, nlriTokens []string, perNLRI bool) []Command {
	// The key is stated HERE, beside the tokens it names, so no consumer reads
	// it back out of the command text (ai/rules/principles.md). An announce and
	// a withdrawal of one route reach this function with the same family and
	// the same tokens, and differ in the verb alone, so the two carry one
	// identity and the batch netting can cancel one against the other.
	write := func(tokens []string, verb string) Command {
		var tb textbuf.Buffer
		tb.Str("send bgp ").Str(selector).Str(" update text")
		if command := attrs.Command(); command != "" {
			tb.Byte(' ').Str(command)
		}
		// ze names the UPDATE section with its keyword: `nlri` for IPv4 unicast
		// in the legacy fields (RFC 4271 Section 4.3), `mp <family>` otherwise.
		if textparse.LegacyNLRISection(family, verb == nlriAdd && attrs.nextHopIPv6()) {
			tb.Str(" nlri ").Str(verb)
		} else {
			tb.Str(" mp ").Str(family).Byte(' ').Str(verb)
		}
		for _, token := range tokens {
			tb.Byte(' ').Str(token)
		}
		return Command{
			Text: tb.String(),
			Key: RouteKey{
				Family:   family,
				NLRI:     textbuf.Join(tokens, " "),
				Withdraw: verb == nlriDel,
			},
		}
	}
	// An announce carries its own withdrawal: the same attributes and NLRI
	// tokens under `del`, which is what `withdraw route` with the same body
	// writes.
	announce := func(tokens []string) Command {
		command := write(tokens, verb)
		if verb == nlriAdd {
			command.Withdrawal = write(tokens, nlriDel).Text
			// A withdrawal ignores the watchdog it names, as ExaBGP's
			// withdraw_route does: only an announce is given to one.
			command.Watchdog = attrs.Watchdog
			command.Held = attrs.Held
		}
		return command
	}

	if !perNLRI {
		return []Command{announce(nlriTokens)}
	}
	commands := make([]Command, 0, len(nlriTokens))
	for _, token := range nlriTokens {
		commands = append(commands, announce([]string{token}))
	}
	return commands
}

const (
	nlriAdd = "add"
	nlriDel = "del"
)

// flowFamilyDefault is the family a family-less `flow route ...` starts in.
// ExaBGP's own grammar states no family on that form and reads the AFI off the
// first address in the body, which convertFlowRoute does too: it promotes to
// ipv6 on an IPv6 match component and to flow-vpn on a route distinguisher.
const flowFamilyDefault = "ipv4/" + bridgeFlowSAFI

// convertAnnounceFamily translates an ExaBGP announce that states its family,
// which is every announce apart from a plain `announce route`. It reports false
// when the text after the verb states no family the bridge reads.
func (t Translator) convertAnnounceFamily(selector, rest string) ([]Command, bool, error) {
	return t.convertFamilyRoute(selector, rest, nlriAdd)
}

// convertWithdrawFamily translates an ExaBGP withdraw that states its family,
// which is every withdraw apart from a plain `withdraw route`. It reports false
// when the text after the verb states no family the bridge reads.
func (t Translator) convertWithdrawFamily(selector, rest string) ([]Command, bool, error) {
	return t.convertFamilyRoute(selector, rest, nlriDel)
}

// convertFamilyRoute translates a route whose line states its own family.
//
// The announce and the withdraw differ in ONE token, the NLRI verb, so they are
// one function taking that verb. They were two until 2026-09-05, and the two
// had diverged: the announce read four attribute keywords and the withdraw read
// none, because the withdraw took `strings.Fields(routeStr)[0]` as the whole
// route and discarded everything after it.
func (t Translator) convertFamilyRoute(selector, rest, verb string) ([]Command, bool, error) {
	rest = strings.TrimSpace(rest)

	// RFC 4761 Section 3.2.2: ExaBGP's `vpls` route (bridge_vpls.go).
	if commands, matched, err := convertVPLSRoute(selector, rest, verb); matched {
		return commands, true, err
	}

	if match := bridgeSRPolicyRE.FindStringSubmatch(rest); match != nil {
		afi := strings.ToLower(match[1])
		if verb == nlriDel {
			command, err := convertWithdrawSRPolicy(selector, afi, match[2])
			if err != nil {
				return nil, true, err
			}
			return []Command{command}, true, nil
		}
		commands, err := t.convertAnnounceSRPolicy(selector, afi, match[2])
		if err != nil {
			return nil, true, err
		}
		return commands, true, nil
	}

	match := bridgeFamilyRE.FindStringSubmatch(rest)
	if match == nil {
		return nil, false, nil
	}

	afi := strings.ToLower(match[1])
	safi := canonicalExabgpSAFI(strings.ToLower(match[2]))
	routeStr := match[3]

	var tb textbuf.Buffer
	fam := tb.Str(afi).Byte('/').Str(safi).String()
	if safi == bridgeFlowSAFI || safi == bridgeFlowVPNSAFI {
		commands, err := t.convertFlowSpec(selector, fam, routeStr, verb)
		if err != nil {
			return nil, true, err
		}
		return commands, true, nil
	}

	command, err := t.buildRouteCommand(selector, fam, verb, routeStr)
	return command, true, err
}

// convertAnnounce translates `announce route <prefix> ...`, the ExaBGP spelling
// that states no family and takes it from the prefix.
func (t Translator) convertAnnounce(selector, routeStr string) ([]Command, error) {
	return t.buildRouteCommand(selector, familyOfRoute(routeStr), nlriAdd, routeStr)
}

// convertWithdraw translates `withdraw route <prefix> ...`.
func (t Translator) convertWithdraw(selector, routeStr string) ([]Command, error) {
	return t.buildRouteCommand(selector, familyOfRoute(routeStr), nlriDel, routeStr)
}

// familyOfRoute reads the family out of the prefix a family-less ExaBGP route
// begins with. A colon in the prefix is IPv6; everything else is IPv4, which is
// also the answer for an empty body, where ze names the family in its refusal.
func familyOfRoute(routeStr string) string {
	parts := strings.Fields(strings.TrimSpace(routeStr))
	afi := bridgeAFIv4
	if len(parts) > 0 && strings.Contains(parts[0], ":") {
		afi = bridgeAFIv6
	}

	// The SAFI is read off the attributes, exactly as familyForAttributes does
	// for the `announce attributes` form: a route distinguisher makes it a VPN
	// route and a bare label makes it a labeled one.
	//
	// Reading the prefix alone sent every `announce route <p> rd <rd> label <l>`
	// as ipv4/unicast, a family the peer had not negotiated, so the UPDATE was
	// dropped with no error and the bridge acked the script. api-vpnv4 is that
	// line (ai/rules/principles.md).
	_, attrTokens := splitRouteBody(parts)
	attrs, err := parseRouteAttributes(attrTokens)
	if err != nil {
		return safiFamily(afi, bridgeUnicastSAFI)
	}
	switch {
	case attrs.Has("rd"):
		return safiFamily(afi, bridgeVPNSAFI)
	case attrs.Has(bridgeAttrLabel):
		return safiFamily(afi, zeLabeledSAFI)
	}
	if len(parts) == 0 {
		return safiFamily(afi, bridgeUnicastSAFI)
	}
	return safiFamily(afi, prefixSAFI(parts[0]))
}

// prefixSAFI answers the SAFI ExaBGP gives a route that carries no route
// distinguisher and no label: multicast for a group address, unicast for every
// other prefix.
//
// ExaBGP reads it off the address, IP.tosafi: "if int(ip.split('.')[0]) in
// IP._multicast_range: return SAFI.multicast", the range being 224 to 239, and
// for an IPv4-mapped IPv6 address the same test on its IPv4 part
// (protocol/ip/address.py at f9bfb853b; 5.0.1 tested IPv4 alone). 5.0 sent
// `announce route 239.1.1.0/24 next-hop self` as SAFI 2 (qa/old/commands-5.0.json),
// 4.2 as unicast (the pin's ALLOWED table). A prefix that does not parse is
// answered unicast, and ze's parser then refuses it by name.
func prefixSAFI(prefix string) string {
	address, _, _ := strings.Cut(prefix, "/")
	parsed, err := netip.ParseAddr(address)
	if err != nil {
		return bridgeUnicastSAFI
	}
	if parsed.Is4In6() && strings.Contains(address, ".") {
		parsed = parsed.Unmap()
	}
	if parsed.Is4() && parsed.IsMulticast() {
		return bridgeMulticastSAFI
	}
	return bridgeUnicastSAFI
}

// convertAnnounceSRPolicy translates ExaBGP SR-Policy announce to Ze's update text format.
//
// ExaBGP: announce ipv4 sr-policy distinguisher 0 color 100 endpoint 10.0.0.1 next-hop 1.2.3.4 preference 100 ...
// Ze:     send bgp <ip> update text nhop 1.2.3.4 mp ipv4/sr-policy add distinguisher 0 color 100 endpoint 10.0.0.1 preference 100 ...
//
// Extracts next-hop and the three NLRI fields (distinguisher, color, endpoint),
// lifts the communities ExaBGP accepts among the sub-TLVs to the attributes
// that precede `mp`, then appends all remaining tunnel-encap tokens verbatim.
//
// It reports an extended-community item ExaBGP refuses
// (CheckExtendedCommunityList), so the route is not sent.
func (t Translator) convertAnnounceSRPolicy(selector, afi, rest string) ([]Command, error) {
	rest = strings.TrimSpace(rest)
	parts := strings.Fields(rest)

	var nhop, distinguisher, color, endpoint string
	var attrs, extra []string
	for i := 0; i < len(parts); i++ {
		key := strings.ToLower(parts[i])
		switch key {
		// RFC 9830 Section 4.2.1: "The SR Policy update MUST have either the
		// NO_ADVERTISE community, at least one Route Target extended community
		// in IPv4-address format, or both." ExaBGP reads them anywhere among
		// the sub-TLVs; update text refuses an attribute after an nlri section.
		case bridgeAttrCommunity, bridgeAttrLargeCommunity, bridgeAttrExtCommunity:
			value, next := collectBridgeAttrValue(parts, i+1)
			if key == bridgeAttrExtCommunity {
				if err := CheckExtendedCommunityList(value); err != nil {
					return nil, err
				}
			}
			attrs = append(attrs, key+" "+value)
			i = next - 1
		case bridgeAttrNextHop, srPolicyDistinguisher, srPolicyColor, srPolicyEndpoint:
			if i+1 >= len(parts) {
				break
			}
			switch key {
			case bridgeAttrNextHop:
				nhop = parts[i+1]
			case srPolicyDistinguisher:
				distinguisher = parts[i+1]
			case srPolicyColor:
				color = parts[i+1]
			case srPolicyEndpoint:
				endpoint = parts[i+1]
			}
			i++
		default:
			extra = append(extra, parts[i])
		}
	}

	if afi == bridgeAFIv4 && strings.EqualFold(nhop, nextHopSelfWord) {
		if partitions := t.partitionIPv4NextHopSelf(selector); len(partitions) > 0 {
			commands := make([]Command, 0, len(partitions))
			for _, part := range partitions {
				partNH := nhop
				if part.nextHop != "" {
					partNH = part.nextHop
				}
				cmd := buildAnnounceSRPolicyCommand(part.selector, afi, partNH, distinguisher, color, endpoint, attrs, extra)
				cmd.Selector = part.selector
				commands = append(commands, cmd)
			}
			return commands, nil
		}
	}
	return []Command{buildAnnounceSRPolicyCommand(selector, afi, nhop, distinguisher, color, endpoint, attrs, extra)}, nil
}

// buildAnnounceSRPolicyCommand renders one SR-Policy announce command and its
// withdrawal for selector.
func buildAnnounceSRPolicyCommand(selector, afi, nhop, distinguisher, color, endpoint string, attrs, extra []string) Command {
	var tb textbuf.Buffer
	tb.Str("send bgp ").Str(selector).Str(" update text")
	if nhop != "" {
		tb.Str(" nhop ").Str(nhop)
	}
	for _, attr := range attrs {
		tb.Byte(' ').Str(attr)
	}
	// RFC 9830: SR Policy NLRI travels in MP_REACH_NLRI, ze's `mp` section.
	tb.Str(" mp ").Str(afi).Str("/sr-policy add")
	tb.Byte(' ').Str(srPolicyDistinguisher).Byte(' ').Str(distinguisher)
	tb.Byte(' ').Str(srPolicyColor).Byte(' ').Str(color)
	tb.Byte(' ').Str(srPolicyEndpoint).Byte(' ').Str(endpoint)
	for _, tok := range extra {
		tb.Str(" ").Str(tok)
	}
	// The three NLRI fields are the policy's identity, so the key names them
	// and not the tunnel-encap tail that follows.
	var withdrawal textbuf.Buffer
	withdrawal.Str("send bgp ").Str(selector).Str(" update text mp ").Str(afi).Str("/sr-policy del ").
		Str(srPolicyDistinguisher).Byte(' ').Str(distinguisher).
		Byte(' ').Str(srPolicyColor).Byte(' ').Str(color).
		Byte(' ').Str(srPolicyEndpoint).Byte(' ').Str(endpoint)
	return Command{
		Text:       tb.String(),
		Key:        srPolicyKey(afi, distinguisher, color, endpoint, false),
		Withdrawal: withdrawal.String(),
	}
}

// srPolicyKey names one SR-Policy candidate path, stated where the command is
// written.
func srPolicyKey(afi, distinguisher, color, endpoint string, withdraw bool) RouteKey {
	var fam textbuf.Buffer
	var nlri textbuf.Buffer
	return RouteKey{
		Family: fam.Str(afi).Str("/sr-policy").String(),
		NLRI: nlri.Str(srPolicyDistinguisher).Byte(' ').Str(distinguisher).
			Byte(' ').Str(srPolicyColor).Byte(' ').Str(color).
			Byte(' ').Str(srPolicyEndpoint).Byte(' ').Str(endpoint).String(),
		Withdraw: withdraw,
	}
}

// convertWithdrawSRPolicy translates ExaBGP SR-Policy withdraw to Ze's update text format.
//
// ExaBGP parses the attributes of a withdrawal as it parses an announce
// (sr_policy.py `_values`), so an extended-community item ExaBGP refuses is
// reported here too (CheckExtendedCommunityList), and next-hop or community
// attributes are lifted before `mp` just like convertAnnounceSRPolicy.
func convertWithdrawSRPolicy(selector, afi, rest string) (Command, error) {
	rest = strings.TrimSpace(rest)
	fields := strings.Fields(rest)

	var nhop, distinguisher, color, endpoint string
	var attrs, nlriTokens []string
	for i := 0; i < len(fields); i++ {
		key := strings.ToLower(fields[i])
		switch key {
		case bridgeAttrCommunity, bridgeAttrLargeCommunity, bridgeAttrExtCommunity:
			value, next := collectBridgeAttrValue(fields, i+1)
			if key == bridgeAttrExtCommunity {
				if err := CheckExtendedCommunityList(value); err != nil {
					return Command{}, err
				}
			}
			attrs = append(attrs, key+" "+value)
			i = next - 1
		case bridgeAttrNextHop:
			if i+1 < len(fields) {
				nhop = fields[i+1]
				i++
			}
		case srPolicyDistinguisher:
			nlriTokens = append(nlriTokens, fields[i])
			if i+1 < len(fields) {
				distinguisher = fields[i+1]
				nlriTokens = append(nlriTokens, fields[i+1])
				i++
			}
		case srPolicyColor:
			nlriTokens = append(nlriTokens, fields[i])
			if i+1 < len(fields) {
				color = fields[i+1]
				nlriTokens = append(nlriTokens, fields[i+1])
				i++
			}
		case srPolicyEndpoint:
			nlriTokens = append(nlriTokens, fields[i])
			if i+1 < len(fields) {
				endpoint = fields[i+1]
				nlriTokens = append(nlriTokens, fields[i+1])
				i++
			}
		default:
			nlriTokens = append(nlriTokens, fields[i])
		}
	}

	var tb textbuf.Buffer
	tb.Str("send bgp ").Str(selector).Str(" update text")
	if nhop != "" {
		tb.Str(" nhop ").Str(nhop)
	}
	for _, attr := range attrs {
		tb.Byte(' ').Str(attr)
	}
	tb.Str(" mp ").Str(afi).Str("/sr-policy del")
	if len(nlriTokens) > 0 {
		tb.Byte(' ').Str(textbuf.Join(nlriTokens, " "))
	}
	return Command{Text: tb.String(), Key: srPolicyKey(afi, distinguisher, color, endpoint, true)}, nil
}

// The three keywords that name an SR-Policy candidate path. One declaration
// serves the announce form, the withdraw form and the key both write.
const (
	srPolicyDistinguisher = "distinguisher"
	srPolicyColor         = "color"
	srPolicyEndpoint      = "endpoint"
)

// convertFlowSpec translates one ExaBGP `flow route { ... }` into the ze command
// that puts it on the wire, under the NLRI verb the caller names.
//
// The announce and the withdraw differ in that verb alone, so they are one
// function taking it -- the shape convertFamilyRoute already took, for the same
// reason. They were two, and the two had diverged: the withdraw discarded the
// attrs parseFlowSpecBridgeRoute reads out of the `then { ... }` block, so
// `withdraw flow route { match { ... } then { rate-limit 1; } }` reached ze with
// no rate-limit extended community and left one out of the withdrawal ExaBGP
// carries it on (api-broken-flow.ci).
//
// It reports an attribute ExaBGP itself refuses, so the route is not sent.
func (t Translator) convertFlowSpec(selector, family, routeStr, verb string) ([]Command, error) {
	fam, attrs, rd, nlri, err := parseFlowSpecBridgeRoute(family, routeStr)
	if err != nil {
		return nil, err
	}
	if verb == nlriAdd && isIPv4Family(fam) && flowSpecAttrsHaveNextHopSelf(attrs) {
		if partitions := t.partitionIPv4NextHopSelf(selector); len(partitions) > 0 {
			commands := make([]Command, 0, len(partitions))
			for _, part := range partitions {
				partAttrs := replaceFlowSpecNextHop(attrs, part.nextHop)
				cmd := buildFlowSpecCommand(part.selector, fam, partAttrs, rd, nlri, verb)
				cmd.Selector = part.selector
				commands = append(commands, cmd)
			}
			return commands, nil
		}
	}
	return []Command{buildFlowSpecCommand(selector, fam, attrs, rd, nlri, verb)}, nil
}

func flowSpecAttrsHaveNextHopSelf(attrs []string) bool {
	for _, attr := range attrs {
		if val, ok := strings.CutPrefix(attr, nhopAttrPrefix); ok {
			if strings.EqualFold(val, nextHopSelfWord) {
				return true
			}
		}
	}
	return false
}

func replaceFlowSpecNextHop(attrs []string, nextHop string) []string {
	if nextHop == "" {
		return attrs
	}
	out := slices.Clone(attrs)
	for i, attr := range out {
		if _, ok := strings.CutPrefix(attr, nhopAttrPrefix); ok {
			out[i] = nhopAttrPrefix + nextHop
			break
		}
	}
	return out
}

func buildFlowSpecCommand(selector, fam string, attrs []string, rd, nlri, verb string) Command {
	cmdParts := make([]string, 1, len(attrs)+2)
	cmdParts[0] = "send bgp " + selector + " update text"
	cmdParts = append(cmdParts, attrs...)

	var nlriPart textbuf.Buffer
	// RFC 8955 Section 4: FlowSpec NLRI travels in MP_REACH_NLRI, ze's `mp` section.
	nlriPart.Str("mp ").Str(fam).Byte(' ').Str(verb)
	if rd != "" {
		nlriPart.Str(" rd ").Str(rd)
	}
	if nlri != "" {
		nlriPart.Byte(' ').Str(nlri)
	}
	cmdParts = append(cmdParts, nlriPart.String())

	// The key names the rd and the match components, which is what the NLRI
	// part above writes. The attributes are left out: a withdrawal of one route
	// carries fewer of them than its announce did, and a key that read them
	// would never match (bridge_batch.go, Net).
	var keyNLRI textbuf.Buffer
	if rd != "" {
		keyNLRI.Str("rd ").Str(rd)
		if nlri != "" {
			keyNLRI.Byte(' ')
		}
	}
	keyNLRI.Str(nlri)
	command := Command{
		Text: textbuf.Join(cmdParts, " "),
		Key:  RouteKey{Family: fam, NLRI: keyNLRI.String(), Withdraw: verb == nlriDel},
	}
	if verb == nlriAdd {
		delParts := make([]string, 1, len(attrs)+2)
		delParts[0] = "send bgp " + selector + " update text"
		delParts = append(delParts, attrs...)
		var delNLRI textbuf.Buffer
		delNLRI.Str("mp ").Str(fam).Byte(' ').Str(nlriDel)
		if rd != "" {
			delNLRI.Str(" rd ").Str(rd)
		}
		if nlri != "" {
			delNLRI.Byte(' ').Str(nlri)
		}
		delParts = append(delParts, delNLRI.String())
		command.Withdrawal = textbuf.Join(delParts, " ")
	}
	return command
}

// parseFlowSpecBridgeRoute splits a family-form flow route into its family, its
// update-text attributes, its route distinguisher and its NLRI text. It reports
// an extended-community item ExaBGP refuses (CheckExtendedCommunityList), and
// a route no packet can match (flowRouteMatchable).
func parseFlowSpecBridgeRoute(family, routeStr string) (string, []string, string, string, error) {
	parts := strings.Fields(strings.TrimSpace(routeStr))
	attrs := make([]string, 0, 4)
	nlri := make([]string, 0, len(parts))
	types := make([]flowspec.FlowComponentType, 0, len(parts))
	rd := ""
	fam := family
	currentComponent := ""
	inList := false

	for i := 0; i < len(parts); {
		key := strings.ToLower(parts[i])
		switch key {
		case bridgeAttrNextHop:
			if i+1 < len(parts) {
				attrs = append(attrs, nhopAttrPrefix+familyNextHop(fam, parts[i+1]))
				i += 2
			} else {
				i++
			}
		case bridgeAttrOrigin:
			if i+1 < len(parts) {
				attrs = append(attrs, "origin "+strings.ToLower(parts[i+1]))
				i += 2
			} else {
				i++
			}
		case bridgeAttrCommunity, bridgeAttrLargeCommunity, bridgeAttrExtCommunity:
			if i+1 < len(parts) {
				value, next := collectBridgeAttrValue(parts, i+1)
				if key == bridgeAttrExtCommunity {
					if err := CheckExtendedCommunityList(value); err != nil {
						return "", nil, "", "", err
					}
					value = qualifyExtCommunities(value)
					value = normalizeFlowSpecExtCommunityValue(value)
				}
				attrs = append(attrs, key+" "+value)
				i = next
			} else {
				i++
			}
		case "rd":
			if i+1 < len(parts) {
				rd = parts[i+1]
				fam = flowSpecVPNFamily(fam)
				i += 2
			} else {
				i++
			}
		default:
			token := normalizeFlowSpecComponentToken(fam, parts[i])
			if componentType, ok := flowSpecComponentType(token); ok {
				types = append(types, componentType)
				currentComponent = strings.ToLower(token)
				nlri = append(nlri, token)
			} else {
				// ExaBGP's `[ =80 =443 ]` is a list of alternatives
				// (configuration/grammar/types/flow.py, _bracketed). Ze's update
				// text reads successive values as alternatives and has no
				// brackets, so the brackets are dropped and the terms, "&" joins
				// included, pass through unchanged.
				value := strings.TrimSuffix(strings.TrimPrefix(token, "["), "]")
				if value != "" {
					nlri = append(nlri, normalizeFlowSpecComponentValue(currentComponent, value))
				}
				switch {
				case strings.Contains(parts[i], "[") && !strings.Contains(parts[i], "]"):
					inList = true
				case strings.Contains(parts[i], "]"):
					inList = false
					currentComponent = ""
				case !inList:
					currentComponent = ""
				}
			}
			i++
		}
	}

	// RFC 8955 Section 4.2
	if err := flowRouteMatchable(routeStr, fam, types); err != nil {
		return "", nil, "", "", err
	}
	return fam, attrs, rd, textbuf.Join(nlri, " "), nil
}

// flowSpecComponentType answers the component type a token names, and false
// for a token that names no match component. The core vocabulary is the one
// statement of the keyword-to-type mapping (flowspec.KeywordComponentType).
//
// Its callers test the token AFTER normalizeFlowSpecComponentToken has run,
// so the bare aliases never reach it and the qualified spellings always do.
func flowSpecComponentType(token string) (flowspec.FlowComponentType, bool) {
	return flowspec.KeywordComponentType(strings.ToLower(token))
}

func normalizeFlowSpecComponentValue(component, token string) string {
	switch component {
	case "protocol", "next-header":
		return strings.TrimPrefix(token, "=")
	default:
		return token
	}
}

func flowSpecVPNFamily(family string) string {
	if strings.HasPrefix(family, "ipv6/") {
		return "ipv6/flow-vpn"
	}
	return "ipv4/flow-vpn"
}

func collectBridgeAttrValue(parts []string, start int) (string, int) {
	if start >= len(parts) {
		return "", start
	}
	if strings.Contains(parts[start], "[") && !strings.Contains(parts[start], "]") {
		valueParts := []string{parts[start]}
		i := start + 1
		for i < len(parts) {
			valueParts = append(valueParts, parts[i])
			if strings.Contains(parts[i], "]") {
				return textbuf.Join(valueParts, " "), i + 1
			}
			i++
		}
		return textbuf.Join(valueParts, " "), i
	}
	return parts[start], start + 1
}

func normalizeFlowSpecExtCommunityValue(value string) string {
	if value == "" {
		return value
	}
	if strings.HasPrefix(value, "[") && strings.HasSuffix(value, "]") {
		inner := strings.TrimSpace(value[1 : len(value)-1])
		if inner == "" {
			return value
		}
		fields := strings.Fields(inner)
		for i := range fields {
			fields[i] = normalizeFlowSpecExtCommunityToken(fields[i])
		}
		return "[" + textbuf.Join(fields, " ") + "]"
	}
	return normalizeFlowSpecExtCommunityToken(value)
}

func normalizeFlowSpecExtCommunityToken(value string) string {
	if rate, ok := strings.CutPrefix(value, "rate-limit-packets:"); ok {
		var tb textbuf.Buffer
		return tb.Str("rate-limit:").Str(rate).Str(":packets").String()
	}
	if strings.HasSuffix(value, ":bytes") && strings.HasPrefix(value, "rate-limit:") {
		return strings.TrimSuffix(value, ":bytes")
	}
	return value
}

// normalizeFlowSpecComponentToken rewrites ExaBGP's bare prefix keywords into
// the family-qualified ones ze speaks.
//
// ExaBGP accepts `source` and `destination` as aliases of the qualified
// spellings on input, and emits only the qualified ones
// (src/exabgp/configuration/announce/flow.py and
// src/exabgp/bgp/message/update/nlri/flow.py, both on 5.0 and main). An operator
// config written by hand may still use the alias, so the bare word arrives here
// and the route's family says which spelling it meant.
func normalizeFlowSpecComponentToken(family, token string) string {
	v6 := strings.HasPrefix(family, "ipv6/")
	switch strings.ToLower(token) {
	case "source":
		if v6 {
			return "source-ipv6"
		}
		return "source-ipv4"
	case "destination":
		if v6 {
			return "destination-ipv6"
		}
		return "destination-ipv4"
	}
	return token
}
