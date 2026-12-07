// Design: docs/architecture/api/commands.md — BGP peer lifecycle and introspection handlers
// Detail: summary.go — BGP summary and capabilities handlers
// Detail: session.go — BGP peer session handlers

package peer

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The command paths these handlers answer, as an operator types them.
const (
	cmdBgp            = "show bgp"
	cmdBgpFamily      = "show bgp family"
	cmdBgpPeer        = "show bgp peer"
	cmdBgpPeerHistory = "show bgp peer history"
)

// Declared command-owned pipe operations for peer narrowing and views on
// `show bgp`, `show bgp family`, `show bgp peer`, and `show bgp peer history`.
const (
	pipeOpLimit        = "limit"
	pipeOpExtensive    = "extensive"
	pipeOpCapabilities = "capabilities"
	pipeOpStatistics   = "statistics"
	limitKeyPeer       = "peer"
)

// bgpPeerCapabilitiesColumns orders a `| capabilities` row.
var bgpPeerCapabilitiesColumns = command.ColumnOrder{
	fieldPeer, fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry,
	fieldNegotiationComplete, "negotiated",
}

// bgpPeerStatisticsColumns orders a `| statistics` row: peer identity and
// state, cumulative counters, then the per-second rates derived from them.
var bgpPeerStatisticsColumns = command.ColumnOrder{
	fieldAddress, fieldRemoteAS, fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail,
	fieldNextRetry, fieldUptime,
	fieldUpdatesReceived, fieldUpdatesSent,
	fieldKeepalivesReceived, fieldKeepalivesSent,
	fieldEORReceived, fieldEORSent,
	fieldRateUpdatesReceived, fieldRateUpdatesSent,
	fieldRateKeepalivesReceived, fieldRateKeepalivesSent,
}

// cmdBgpUpdateDelayColumns is the order an operator reads the hold in: is the
// feature on, is it holding, and if not why did it stop; then what it is still
// waiting for; then the two bounds that decide when it gives up.
var cmdBgpUpdateDelayColumns = command.ColumnOrder{
	fieldUpdateDelayConfigured, fieldUpdateDelayHolding, fieldUpdateDelayReleased,
	fieldUpdateDelayReason,
	fieldUpdateDelayExpectedPeers, fieldUpdateDelayPeersHeld, fieldUpdateDelayPeersConverged,
	fieldUpdateDelayMaxDelay, fieldUpdateDelayEstablishWait,
}

var (
	errReactorNotAvailable   = errors.New("reactor not available")
	errMissingCeaseSubcode   = errors.New("missing cease subcode")
	errEmptyString           = errors.New("empty string")
	errEnableTakesNoArgument = errors.New("enable takes no argument")
)

// messageCounters renders one direction of the per-message-type counters that
// `show bgp peer | extensive` answers under "messages".
//
// Both directions go through it, so the received half and the sent half cannot
// name a message type differently: they were two hand-written tables of the
// same seven keys, and a typo in either was a key an operator reads on one
// side and never on the other. An EOR is also an UPDATE, so only UPDATE
// contributes to the total.
func messageCounters(opens, updates, notifications, keepalives, refresh, eor uint32) map[string]any {
	return map[string]any{
		"opens":           opens,
		"updates":         updates,
		"notifications":   notifications,
		"keepalives":      keepalives,
		fieldRouteRefresh: refresh,
		"eor":             eor,
		fieldTotal:        uint64(opens) + uint64(updates) + uint64(notifications) + uint64(keepalives) + uint64(refresh),
	}
}

func init() {
	// Parent summary metadata describes this answer alone. A floor at the
	// next typed keyword covers all registered branches and selector spellings
	// without keeping a second inventory of commands owned by other packages.
	// Retired single-token family spellings keep the metadata for their
	// actionable refusal when followed by a pipe.
	command.RegisterChildBoundary(cmdBgp, isFamilyArg)
	registerColumns()
	registerShapes()
	registerAliases()
	pipeLimitPeer := command.PipeFilter{
		Name:        pipeOpLimit,
		Description: "Narrow peers by selector",
		Argument:    command.ArgText,
		Keys:        []string{limitKeyPeer},
	}
	pipeCapabilities := command.PipeFilter{
		Name:        pipeOpCapabilities,
		Description: "Show negotiated capabilities per peer",
		Argument:    command.ArgNone,
	}
	pipeStatistics := command.PipeFilter{
		Name:        pipeOpStatistics,
		Description: "Show per-peer update statistics with rates",
		Argument:    command.ArgNone,
	}
	command.RegisterPipeFilters([]string{cmdBgp, cmdBgpFamily},
		pipeCapabilities,
		pipeStatistics,
	)
	command.RegisterPipeFilters([]string{cmdBgpPeer},
		pipeLimitPeer,
		command.PipeFilter{
			Name:        pipeOpExtensive,
			Description: "Include full peer detail",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpSessionFacts,
			Description: "Project per-session peer inspection facts in deterministic order",
			Argument:    command.ArgNone,
		},
		pipeCapabilities,
		pipeStatistics,
	)
	// `show bgp peer history` declares only `limit` so `show bgp peer`'s
	// extensive, capabilities, statistics, and session-facts views never leak
	// onto it by longest-prefix inheritance.
	command.RegisterPipeFilters([]string{cmdBgpPeerHistory}, pipeLimitPeer)

	pluginserver.RegisterRPCs(
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-list", Handler: handleBgpPeerList},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-teardown", Handler: handleTeardown, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-notify", Handler: handlePeerNotify, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-disable", Handler: handlePeerDisable, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-enable", Handler: handlePeerEnable, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-pause", Handler: handleBgpPeerPause, RequiresSelector: true, AcceptsPeerConnection: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-resume", Handler: handleBgpPeerResume, RequiresSelector: true, AcceptsPeerConnection: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-flush", Handler: handleBgpPeerFlush, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:rib-clear-advertised", Handler: handleRibClearAdvertised, RequiresSelector: true},
		// Additional owner-registered BGP peer commands.
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-history", Handler: handlePeerHistory},
		// `create bgp peer` and `delete bgp peer` are one pair over one runtime
		// resource, so the two wire methods carry the create and delete verbs
		// the verb table pairs, and ze-bgp-api.yang declares both.
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-create", Handler: handleBgpPeerCreate, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-delete", Handler: handleBgpPeerDelete, RequiresSelector: true},
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:update-peer-prefix", Handler: handleBgpPeerPrefixUpdate, RequiresSelector: true},
		// `update bgp config` writes the running peer set to the configuration
		// file. No selector: the absence of a peer is half of what it
		// persists, and a selector cannot name a peer that is gone (save.go).
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:peer-save", Handler: handleBgpPeerSave},
		// The startup convergence hold. No selector: the hold is a property of
		// the speaker, not of a peer (update_delay.go).
		pluginserver.RPCRegistration{WireMethod: "ze-bgp:update-delay", Handler: handleBgpUpdateDelay},
	)
}

// registerColumns declares the order the table and text renderers put these
// commands' columns in. Every name is a JSON key the handler below builds.
//
// The order is the one an operator reads a peer in:
//
//   - which peer this is.
//   - whether the session is up, and why it last went down.
//   - what the session carries.
//   - the counters reached for only when something is wrong.
//
// It is not alphabetical, which put connections-dropped second and state
// fifteenth.
func registerColumns() {
	// Four orders: peer summary rows, router-level summary record, and the
	// `| capabilities` and `| statistics` row views.
	command.RegisterColumns([]string{cmdBgp, cmdBgpFamily},
		command.ColumnOrder{
			fieldAddress, fieldName, fieldHostname, fieldDomain, fieldDescription, fieldGroup, fieldRemoteAS, fieldPeerType,
			fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry,
			"administrative-down", "family-negotiated", "up-down", "established-at",
			"bgp-version", fieldLocalAS, fieldUptime, "state-changed", "last-error",
			"messages-received", "messages-sent", "session-messages-received", "session-messages-sent",
			fieldIncomingQueueUpdates, fieldOutgoingQueueWorkItems, fieldOutgoingBufferBytes,
			"accepted-prefixes", "sent-prefixes",
			"routes-received", "routes-accepted", "routes-sent",
			fieldUpdatesReceived, fieldUpdatesSent,
			fieldKeepalivesReceived, fieldKeepalivesSent,
			fieldEORReceived, fieldEORSent,
			"connections-established", fieldConnectionsDropped,
		},
		command.ColumnOrder{
			fieldRouterID, fieldLocalAS, fieldUptime,
			"peers-configured", "peers-established",
			"family", "peers-in-family", "table-version", "rib-entries", fieldRIBRecordBytes,
			fieldPeerRecordBytes, fieldPeerOutgoingBufferBytes, fieldPeers,
		},
		bgpPeerCapabilitiesColumns,
		bgpPeerStatisticsColumns,
	)
	// `show bgp peer` indexes bare and `| extensive` rows by address, and
	// projects `| capabilities` and `| statistics` as arrays of per-peer rows.
	// Declaring the lightweight order first wins ties on bare rows; `| extensive`
	// rows carry twelve extra detail keys so bestColumnOrder picks the detail
	// order even for a minimal peer with no optional fields.
	command.RegisterColumns([]string{cmdBgpPeer},
		command.ColumnOrder{
			fieldName, fieldHostname, fieldDomain, fieldGroup, fieldRemoteAS,
			fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry, fieldUptime,
		},
		command.ColumnOrder{
			fieldName, fieldHostname, fieldDomain, fieldGroup, fieldRemoteAS, fieldLocalAS, fieldPeerType, fieldRouterID,
			fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry, fieldUptime,
			"last-notification",
			"local-ip", "timer", "capabilities",
			"connect", "accept", "messages",
			"connections-established", fieldConnectionsDropped, "flap-count", "connect-retry-counter",
		},
		bgpPeerCapabilitiesColumns,
		bgpPeerStatisticsColumns,
	)
	// A transition row reads as a sentence: when it happened, what it left,
	// what it reached, and why.
	command.RegisterColumns([]string{cmdBgpPeerHistory},
		command.ColumnOrder{"timestamp", "from", "to", "reason"},
	)

	// `create bgp peer` answers one record: which peer was created, what AS it
	// speaks, and what happened. The order is that sentence.
	command.RegisterColumns([]string{cmdBgpPeerCreate},
		command.ColumnOrder{fieldPeer, fieldRemoteAS, fieldMessage},
	)
	// `update bgp config` answers one record too: what the save put in the
	// file, what it took out, which file, and what happened.
	command.RegisterColumns([]string{cmdBgpConfigSave},
		command.ColumnOrder{fieldSaveAdded, fieldSaveRemoved, fieldSaveConfig, fieldMessage},
	)
	command.RegisterColumns([]string{cmdBgpUpdateDelay}, cmdBgpUpdateDelayColumns)
}

// registerShapes declares what these commands' answers HOLD, which decides
// which pipe operators they are published as supporting and which are refused.
//
// Both answers carry rows read against the column orders declared above, so
// both are `tab`: `show bgp` carries its peer rows beside the aggregate keys,
// and `show bgp peer` carries rows keyed by peer address (or row slices under
// `| capabilities` and `| statistics`).
//
// The parent inheritance boundary leaves each branch's shape to its owner.
// `show bgp update-delay` answers a document here, so this package declares it.
func registerShapes() {
	command.RegisterShape([]string{cmdBgp, cmdBgpFamily}, command.ShapeTab)
	command.RegisterShape([]string{cmdBgpPeer}, command.ShapeTab)
	command.RegisterShape([]string{cmdBgpPeerHistory}, command.ShapeTab)

	// `| resolve` and `| origin` act on a field holding an IP address, and no
	// shape says a field does. `show bgp` and `show bgp family` carry the peer
	// address in "address" (summary and `| statistics`) or "peer"
	// (`| capabilities`), so both operators are honest here and are published.
	//
	// The parent boundary also stops "address" and "peer" reaching a child. A
	// branch that holds addresses declares its own fields, as rib and health do.
	command.RegisterAddressFields([]string{cmdBgp, cmdBgpFamily}, fieldAddress, fieldPeer)

	// `show bgp peer` carries "local-ip" in its `| extensive` view, "peer" in
	// its `| capabilities` view, and "address" in its `| statistics` view. Two
	// other dotted-quad fields in extensive detail are NOT addresses: RFC 6286
	// Section 2.1 makes the BGP Identifier a 4-octet unsigned integer that no
	// longer needs to be an IPv4 address, which governs "router-id" and,
	// through RFC 4456 Section 7, "cluster-id".
	command.RegisterAddressFields([]string{cmdBgpPeer}, "local-ip", fieldPeer, fieldAddress)

	// A transition row carries a timestamp and two state names
	// (handlePeerHistory), so neither operator has a field to decorate and both
	// are refused by name. The envelope beside the rows does carry the peer
	// address, and that is not a field of a ROW: `| resolve` and `| origin` act
	// on rows, so declaring it would publish support the rows cannot honor.
	command.RegisterAddressFields([]string{cmdBgpPeerHistory})

	// `update bgp config` answers ONE record of two string lists and two
	// scalars (handleBgpPeerSave), which is `doc`. The peer names it lists are
	// members of an array rather than fields of a row, and neither `| resolve`
	// nor `| origin` decorates an array member, so the address-field list is
	// empty and both are refused by name.
	command.RegisterShape([]string{cmdBgpConfigSave}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdBgpConfigSave})

	// An explicit document shape refuses row operators before dispatch.
	command.RegisterShape([]string{cmdBgpUpdateDelay}, command.ShapeDoc)
	command.RegisterAddressFields([]string{cmdBgpUpdateDelay})
}

// registerAliases names the two halves of the `show bgp` answer, so an operator
// who wants one of them types its name rather than the fields it holds.
//
// The answer carries the aggregate keys and the peer rows as siblings, so each
// half is a selection among them and `| display` states both. The aliases sit
// on `show bgp` alone: the names mean nothing over an answer with no peer rows
// in it, so the parent boundary stops their inheritance at each child. That
// covers the plugin subtrees as well as the builtins, because the lookup reads
// the command STRING and knows nothing about which registry answers it.
//
// An alias and a pipe filter that share a name on OVERLAPPING command paths are
// refused at init, and the refusal is a panic: checkedAlias reports it one way
// and RegisterPipeFilters the other, whichever registers second
// (internal/component/command/alias.go). pathsOverlap makes every `show bgp *`
// path overlap `show bgp`, so a pipe filter named `summary` or `peers`
// registered anywhere under `show bgp` -- on `show bgp rib`, for one -- stops
// the daemon from starting. Registering these two names here rather than on one
// leaf widens that collision surface to the whole subtree. No filter carries
// either name today.
func registerAliases() {
	command.RegisterTableColumnLabels([]string{cmdBgp, cmdBgpFamily}, map[string]string{
		"address": "Neighbor", "name": "Peer", "remote-as": "Remote AS", "local-as": "Local AS",
		"bgp-version": "V", fieldState: "State", fieldPeerState: "Peer state",
		fieldStateReason: "Reason", "administrative-down": "Admin down",
		"up-down": "Up/Down", "established-at": "Established (UTC)", "family-negotiated": "Negotiated",
		"messages-received": "MsgRcvd", "messages-sent": "MsgSent", "accepted-prefixes": "PfxRcd",
		fieldIncomingQueueUpdates: "InQ (UPDATEs)", fieldOutgoingQueueWorkItems: "OutQ (work items)",
		fieldOutgoingBufferBytes: "Out buffer (bytes)",
		"sent-prefixes":          "PfxSnt", "uptime": "Uptime", "description": "Description",
	})
	command.RegisterAliases([]string{cmdBgp, cmdBgpFamily},
		command.Alias{
			Name:        "summary",
			Description: "Router statistics and a compact per-peer session table",
			Expansion: "display address name remote-as bgp-version " + fieldState + " " +
				fieldPeerState + " " + fieldStateReason + " up-down established-at messages-received messages-sent " +
				fieldIncomingQueueUpdates + " " + fieldOutgoingQueueWorkItems + " " + fieldOutgoingBufferBytes + " " +
				"accepted-prefixes sent-prefixes administrative-down family-negotiated description " +
				"router-id local-as uptime family peers-configured peers-established peers-in-family table-version rib-entries " +
				fieldRIBRecordBytes + " " + fieldPeerRecordBytes + " " + fieldPeerOutgoingBufferBytes + " peers",
		},
		command.Alias{
			Name:        "peers",
			Description: "The peer rows, without the aggregate fields",
			Expansion:   "display peers",
		},
	)
}

func peerLimitSelectors(validated command.ValidatedArgs) []string {
	return command.PipeKeyValues(validated.PipeOperations(), pipeOpLimit, limitKeyPeer)
}

func filterPeersBySelectorValue(ctx *pluginserver.CommandContext, selectorStr string) ([]plugin.PeerInfo, *plugin.Response, error) {
	if ctx == nil {
		return nil, &plugin.Response{Status: plugin.StatusError, Error: errReactorNotAvailable.Error()}, errReactorNotAvailable
	}
	if ctx.Reactor() == nil {
		return nil, &plugin.Response{Status: plugin.StatusError, Error: errReactorNotAvailable.Error()}, errReactorNotAvailable
	}
	return selectPeersBySelector(ctx.Reactor().Peers(), selectorStr), nil, nil
}

func filterPeersByLimit(ctx *pluginserver.CommandContext, selectors []string) ([]plugin.PeerInfo, *plugin.Response, error) {
	if ctx == nil {
		return nil, &plugin.Response{Status: plugin.StatusError, Error: errReactorNotAvailable.Error()}, errReactorNotAvailable
	}
	if ctx.Reactor() == nil {
		return nil, &plugin.Response{Status: plugin.StatusError, Error: errReactorNotAvailable.Error()}, errReactorNotAvailable
	}
	return filterPeersBySelectors(ctx.Reactor().Peers(), selectors), nil, nil
}

func filterPeersBySelectors(allPeers []plugin.PeerInfo, selectors []string) []plugin.PeerInfo {
	peers := allPeers
	for _, selectorStr := range selectors {
		peers = selectPeersBySelector(peers, selectorStr)
	}
	return peers
}

func selectPeersBySelector(allPeers []plugin.PeerInfo, selectorStr string) []plugin.PeerInfo {
	sel := peersel.ParseDefault(selectorStr)

	switch sel.SelectorKind() {
	case peersel.KindAll:
		return allPeers

	case peersel.KindAddr:
		ip := sel.IP()
		for i := range allPeers {
			if allPeers[i].Address == ip {
				if sel.IsExclude() {
					return excludePeer(allPeers, i)
				}
				return []plugin.PeerInfo{allPeers[i]}
			}
		}
		if sel.IsExclude() {
			return allPeers
		}
		return nil

	case peersel.KindName:
		name := sel.NameValue()
		for i := range allPeers {
			if allPeers[i].Name == name {
				if sel.IsExclude() {
					return excludePeer(allPeers, i)
				}
				return []plugin.PeerInfo{allPeers[i]}
			}
		}
		if sel.IsExclude() {
			return allPeers
		}
		return nil

	case peersel.KindASN:
		asnVal := sel.ASNValue()
		var matched []plugin.PeerInfo
		for i := range allPeers {
			// A peer whose AS is not yet negotiated matches no AS selector.
			peerAS, known := allPeers[i].PeerAS.ASN()
			asnMatch := known && peerAS == asnVal
			if sel.IsExclude() {
				asnMatch = !asnMatch
			}
			if asnMatch {
				matched = append(matched, allPeers[i])
			}
		}
		return matched

	case peersel.KindAddrs, peersel.KindGlob:
		var matched []plugin.PeerInfo
		for i := range allPeers {
			if sel.Matches(allPeers[i].Address) {
				matched = append(matched, allPeers[i])
			}
		}
		return matched

	default:
		panic("BUG: invalid parsed peer selector kind")
	}
}

func excludePeer(all []plugin.PeerInfo, idx int) []plugin.PeerInfo {
	result := make([]plugin.PeerInfo, 0, len(all)-1)
	for i := range all {
		if i != idx {
			result = append(result, all[i])
		}
	}
	return result
}

// unknownBgpPeerPath refuses stray positional tokens after `show bgp peer`,
// including retired display subcommands such as `show bgp peer list` or
// `show bgp peer <sel> detail`, quoting the bounded path and wrapping
// ErrUnknownCommand.
func unknownBgpPeerPath(tokens []string) (*plugin.Response, error) {
	var path textbuf.Buffer
	path.Str(cmdBgpPeer)
	for _, token := range tokens[:min(len(tokens), 2)] {
		if len(token) > maxFamilyArgLen {
			token = token[:maxFamilyArgLen]
		}
		path.Byte(' ').Str(token)
	}
	why := "takes no positional arguments; narrow with show bgp peer | limit peer <peer>"
	switch {
	case strings.EqualFold(tokens[0], "list"):
		why = "uses a retired peer list spelling; use show bgp peer"
	case len(tokens) >= 2 && strings.EqualFold(tokens[1], "detail"):
		why = "uses a retired peer detail spelling; use show bgp peer | limit peer <peer> | extensive"
	case len(tokens) >= 2 && strings.EqualFold(tokens[1], "history"):
		why = "uses a retired peer history spelling; use show bgp peer history | limit peer <peer>"
	case len(tokens) >= 2 && strings.EqualFold(tokens[1], "rib"):
		why = "uses a retired peer rib spelling; use show bgp peer rib | limit peer <peer>"
	}
	err := fmt.Errorf("%q %s: %w", path.String(), why, pluginserver.ErrUnknownCommand)
	return &plugin.Response{Status: plugin.StatusError, Error: err.Error()}, err
}

func peerBaseCommandWithLimits(selectors []string) string {
	if len(selectors) == 0 {
		return cmdBgpPeer
	}
	var tb textbuf.Buffer
	tb.Str(cmdBgpPeer)
	for _, sel := range selectors {
		tb.Str(" | limit peer ").Str(sel)
	}
	return tb.String()
}

// handleBgpPeerList answers `show bgp peer` with lightweight peer rows indexed
// by IP, or projects `| extensive`, `| capabilities`, `| statistics`, or
// `| session-facts` when that command-owned pipe operation is present. Narrow
// peers with `| limit peer <selector>`.
func handleBgpPeerList(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if args := validated.Tokens(); len(args) > 0 {
		return unknownBgpPeerPath(args)
	}
	selectors := peerLimitSelectors(validated)
	view, errResp, err := selectPeerViewPipe(validated, true, peerBaseCommandWithLimits(selectors))
	if err != nil {
		return errResp, err
	}
	if view == pipeOpSessionFacts {
		return handleBgpPeerSessionFacts(ctx, validated)
	}
	if view != "" {
		peers, authResp, authErr := authorizeLiveDetailPeers(ctx, selectors)
		if authResp != nil {
			return authResp, authErr
		}
		switch view {
		case pipeOpCapabilities, pipeOpStatistics:
			if len(peers) == 0 {
				fault := opererr.New(
					"no matching peers",
					"no configured BGP peer matched the selector for "+view,
					cmdBgpPeer,
				)
				return plugin.OperatorErrorResponse(fault), fault
			}
			if view == pipeOpCapabilities {
				return buildPeerCapabilitiesResponse(ctx.Reactor(), peers), nil
			}
			return buildPeerStatisticsResponse(peers), nil
		case pipeOpExtensive:
			return buildPeerDetailResponse(peers), nil
		}
	}

	peers, errResp, err := filterPeersByLimit(ctx, selectors)
	if errResp != nil {
		return errResp, err
	}

	result := make(map[string]any, len(peers))
	for i := range peers {
		p := &peers[i]
		row := map[string]any{
			fieldUptime: p.Uptime.Truncate(time.Second).String(),
		}
		addPeerStateFields(row, p)
		setRemoteAS(row, p)
		// draft-ietf-idr-bgp-bfd-strict-mode Section 11: "Implementations SHOULD
		// provide visibility for these sub-states in its display of the BGP
		// finite state machine." Written only when there is one, so a peer that
		// is not waiting for BFD carries no empty key.
		if p.BFDSubState != "" {
			row[fieldBFDSubState] = p.BFDSubState
		}
		if p.Name != "" {
			row[fieldName] = p.Name
		}
		addPeerFQDNRowFields(row, p.PeerHostname, p.PeerDomainName)
		if p.GroupName != "" {
			row[fieldGroup] = p.GroupName
		}
		result[p.Address.String()] = row
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPeers: result,
		},
	}, nil
}

// buildPeerDetailResponse builds the full detail peer rows indexed by IP for
// `show bgp peer | extensive`.
func buildPeerDetailResponse(peers []plugin.PeerInfo) *plugin.Response {
	result := make(map[string]any, len(peers))
	for i := range peers {
		p := &peers[i]
		rid := p.RouterID
		routerID := netip.AddrFrom4([4]byte{byte(rid >> 24), byte(rid >> 16), byte(rid >> 8), byte(rid)}).String()

		timer := map[string]any{
			"receive-hold-time": int(p.ReceiveHoldTime.Seconds()),
			"send-hold-time":    int(p.SendHoldTime.Seconds()),
			"keepalive":         int(p.KeepaliveTime.Seconds()),
			"connect-retry":     int(p.ConnectRetry.Seconds()),
		}
		row := map[string]any{
			fieldLocalAS:            asn.Of(p.LocalAS),
			fieldRouterID:           routerID,
			fieldPeerType:           p.PeerType,
			"timer":                 timer,
			"connect":               p.Connect,
			"accept":                p.Accept,
			fieldUptime:             p.Uptime.Truncate(time.Second).String(),
			fieldUpdatesReceived:    p.UpdatesReceived,
			fieldUpdatesSent:        p.UpdatesSent,
			fieldKeepalivesReceived: p.KeepalivesReceived,
			fieldKeepalivesSent:     p.KeepalivesSent,
			fieldEORReceived:        p.EORReceived,
			fieldEORSent:            p.EORSent,
			"messages": map[string]any{
				fieldReceived: messageCounters(p.OpensReceived, p.UpdatesReceived, p.NotificationsReceived, p.KeepalivesReceived, p.RefreshReceived, p.EORReceived),
				fieldSent:     messageCounters(p.OpensSent, p.UpdatesSent, p.NotificationsSent, p.KeepalivesSent, p.RefreshSent, p.EORSent),
			},
			"connections-established": p.ConnectionsEstablished,
			fieldConnectionsDropped:   p.ConnectionsDropped,
			"flap-count":              p.FlapCount,
			// RFC 4271 §8.1.1 mandatory session attribute 2: "the number of
			// times a BGP peer has tried to establish a peer session".
			"connect-retry-counter": p.ConnectRetryCounter,
		}
		addPeerStateFields(row, p)
		setRemoteAS(row, p)
		// draft-ietf-idr-bgp-bfd-strict-mode Section 11: "Implementations SHOULD
		// provide visibility for these sub-states in its display of the BGP
		// finite state machine." Carried by BOTH peer displays, because an
		// operator meets a stuck peer through either: `show bgp peer` is where
		// a peer that will not come up is noticed, and `show bgp peer |
		// extensive` is where the reason is looked for. Written only when there
		// is a sub-state, so a peer that is not waiting carries no empty key.
		if p.BFDSubState != "" {
			row[fieldBFDSubState] = p.BFDSubState
		}
		if p.Name != "" {
			row[fieldName] = p.Name
		}
		addPeerFQDNRowFields(row, p.PeerHostname, p.PeerDomainName)
		if p.GroupName != "" {
			row[fieldGroup] = p.GroupName
		}
		if p.LocalAddress.IsValid() {
			row["local-ip"] = p.LocalAddress.String()
		}
		if p.LocalPort != 0 {
			row["local-port"] = p.LocalPort
		}
		if p.RemotePort != 0 {
			row["remote-port"] = p.RemotePort
		}
		if p.MD5Enabled {
			row["md5"] = true
		}
		if p.BFDEnabled {
			row["bfd"] = true
		}
		if p.GTSMOutTTL != 0 {
			row["gtsm-ttl-out"] = p.GTSMOutTTL
		}
		if p.GTSMMinTTL != 0 {
			row["gtsm-ttl-min"] = p.GTSMMinTTL
		}
		if p.RouteReflectorClient {
			row["route-reflector-client"] = true
		}
		if p.ClusterID != 0 {
			cid := p.ClusterID
			row["cluster-id"] = netip.AddrFrom4([4]byte{byte(cid >> 24), byte(cid >> 16), byte(cid >> 8), byte(cid)}).String()
		}
		if p.NegotiatedHoldTime > 0 {
			row["negotiated-hold-time"] = int(p.NegotiatedHoldTime.Seconds())
			row["negotiated-keepalive-time"] = int(p.NegotiatedKeepaliveTime.Seconds())
		}
		// direction is "received", "sent" or "send-failed". The last one is
		// the reason ze built for a peer the socket would no longer carry,
		// which RFC 9384 Section 4 asks for in operational state, and it is
		// the structured form of the " (not sent)" qualifier on last-error.
		if p.LastNotifDirection != plugin.NotifNone {
			row["last-notification"] = map[string]any{
				"code":       p.LastNotifCode,
				fieldSubcode: p.LastNotifSubcode,
				"direction":  p.LastNotifDirection.String(),
				"time":       p.LastNotifTime.UTC().Format(time.RFC3339),
			}
		}
		if !p.LastReadTime.IsZero() {
			row["last-read"] = p.LastReadTime.UTC().Format(time.RFC3339)
		}
		if !p.LastWriteTime.IsZero() {
			row["last-write"] = p.LastWriteTime.UTC().Format(time.RFC3339)
		}
		if p.ImportPolicy != nil {
			row["import-policy"] = p.ImportPolicy
		}
		if p.ExportPolicy != nil {
			row["export-policy"] = p.ExportPolicy
		}
		caps := map[string]any{
			fieldNegotiationComplete:  p.NegotiationComplete,
			fieldASN4:                 p.NegotiatedASN4,
			fieldExtendedMessage:      p.NegotiatedExtMsg,
			fieldRouteRefresh:         p.NegotiatedRouteRefresh,
			fieldEnhancedRouteRefresh: p.NegotiatedEnhancedRR,
		}
		if p.NegotiationComplete {
			famStrs := make([]string, len(p.NegotiatedFamilies))
			for j, f := range p.NegotiatedFamilies {
				famStrs[j] = f.String()
			}
			caps["families"] = famStrs
			if p.NegotiatedAddPath != nil {
				caps["add-path"] = p.NegotiatedAddPath
			}
			addPathsLimitFields(caps, p.NegotiatedPathsLimitSend, p.NegotiatedPathsLimitReceive)
			if p.GracefulRestart {
				caps[fieldGracefulRestart] = map[string]any{
					"restart-time": p.GRRestartTime,
				}
			}
			addFQDNFields(caps, p.PeerHostname, p.PeerDomainName)
		}
		row["capabilities"] = caps
		if p.PrefixUpdated != "" {
			row["prefix-updated"] = p.PrefixUpdated
			if t, err := time.Parse(time.DateOnly, p.PrefixUpdated); err == nil {
				if time.Since(t) > 180*24*time.Hour {
					row["prefix-stale"] = true
				}
			}
		}
		result[p.Address.String()] = row
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPeers: result,
		},
	}
}

// handleTeardown handles "request peer <sel> teardown <subcode> [message]" command.
// The peer IP is extracted by the dispatcher into ctx.Peer.
// Subcode is the Cease subcode per RFC 4486.
// RFC 9003 Section 2: the message is the Shutdown Communication of subcodes 2
// and 4, and an empty message sends the subcode's name instead.
func handleTeardown(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	args := validated.Tokens()
	_, errResp, err := pluginserver.RequireReactor(ctx)
	if err != nil {
		return errResp, err
	}

	if len(args) < 1 {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  "usage: peer <ip> teardown <subcode> [message]",
		}, errMissingCeaseSubcode
	}

	// One resolver for every peer-scoped command. This used to be a hand-rolled
	// "not an IP, try the name" loop that knew only two of the six selector
	// forms the YANG leaf advertises, so `request peer as65001 teardown` failed
	// with "unknown peer" while `request peer as65001 pause` -- the same
	// selector, the same peer, the adjacent verb -- succeeded. The wildcard and
	// exclusion refusals come with it (ai/rules/evidence.md).
	addr, errResp, err := pluginserver.ResolveSinglePeer(ctx, "teardown")
	if err != nil {
		return errResp, err
	}

	// Parse subcode
	code, err := parseUint(args[0])
	if err != nil {
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("invalid subcode: ").Str(args[0]).String(),
		}, fmt.Errorf("invalid subcode %s: %w", args[0], err)
	}
	if code > 255 {
		var tb textbuf.Buffer
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  tb.Str("invalid subcode: ").Str(args[0]).Str(" (must be 0-255)").String(),
		}, fmt.Errorf("subcode out of range: %d", code)
	}
	subcode := uint8(code)

	// RFC 9003 Section 2: the optional Shutdown Communication (remaining args joined).
	var shutdownMsg string
	if len(args) > 1 {
		shutdownMsg = textbuf.Join(args[1:], " ")
	}

	// Ze's teardown is a Cease whose communication rides only under
	// Administrative Shutdown and Administrative Reset (RFC 9003 Section 2).
	// When no message is typed Ze sends the subcode's name, so the peer's log
	// says why: Ze's choice, as the RFC only says a zero length means no
	// communication. Both teardown and notify apply the same RFC 9003 length
	// (0..128 octets) and UTF-8 validation contract, refusing invalid or
	// over-length text without closing the session. Every other subcode sends
	// no Data, so the text is dropped here rather than sent as Data.
	var data []byte
	if isCeaseShutdownSubcode(message.NotifyCease, subcode) {
		text := shutdownMsg
		if text == "" {
			text = message.CeaseSubcodeString(subcode)
		}
		// RFC 9003 Section 2: "The Shutdown Communication field MUST be encoded
		// using UTF-8"
		// RFC 9003 Section 3: "Otherwise, a Shutdown Communication MAY be sent,
		// but it SHOULD NOT be longer than 128 octets."
		var buildErr error
		data, buildErr = buildValidatedShutdownData(message.NotifyCease, subcode, text)
		if buildErr != nil {
			return shutdownCommunicationRefusal(message.NotifyCease, subcode, buildErr)
		}
	}
	// RFC 4486 Section 4
	if err := ctx.Reactor().TeardownPeer(addr, uint8(message.NotifyCease), subcode, data); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("teardown failed: %v", err),
		}, fmt.Errorf("teardown peer %s: %w", addr, err)
	}

	resp := map[string]any{
		fieldPeer:    addr.String(),
		fieldSubcode: subcode,
	}
	if shutdownMsg != "" {
		if isCeaseShutdownSubcode(message.NotifyCease, subcode) {
			if len(data) > 1 {
				if data[0] > 0 {
					resp["shutdown-message"] = string(data[1:])
				}
			}
		}
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map(resp),
	}, nil
}

// parseUint parses a string as unsigned integer.
// Uses strconv.ParseUint for correct overflow detection.
func parseUint(s string) (uint64, error) {
	if s == "" {
		return 0, errEmptyString
	}
	return strconv.ParseUint(s, 10, 64)
}

// handleBgpPeerDelete handles "delete bgp peer <ip>" command.
// Removes a peer dynamically at runtime.
func handleBgpPeerDelete(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := pluginserver.RequireReactor(ctx)
	if err != nil {
		return errResp, err
	}

	// Accepts an address OR a configured peer name; the wildcard is refused,
	// since removing every peer at once is never what a bare selector means.
	addr, errResp, err := pluginserver.ResolveSinglePeer(ctx, "remove")
	if err != nil {
		return errResp, err
	}

	// Remove peer via reactor
	if err := ctx.Reactor().RemovePeer(addr); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("failed to remove peer: %v", err),
		}, fmt.Errorf("remove peer %s: %w", addr, err)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPeer:    addr.String(),
			fieldMessage: "peer removed",
		},
	}, nil
}

// handleBgpPeerPause handles "request peer <sel> pause" command.
// Pauses the peer's read loop for flow control (backpressure from plugins).
func handleBgpPeerPause(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return peerFlowControl(ctx, "pause", func(r plugin.ReactorLifecycle, addr netip.Addr) error {
		return r.PausePeer(ctx.Context(), addr, ctx.PeerOwner, ctx.ConnectionID)
	})
}

// handleBgpPeerResume handles "request peer <sel> resume" command.
// Resumes the peer's read loop after a flow-control pause.
func handleBgpPeerResume(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return peerFlowControl(ctx, "resume", func(r plugin.ReactorLifecycle, addr netip.Addr) error {
		return r.ResumePeer(ctx.Context(), addr, ctx.PeerOwner, ctx.ConnectionID)
	})
}

// peerFlowControl is the shared implementation for pause/resume handlers.
func peerFlowControl(ctx *pluginserver.CommandContext, action string, fn func(plugin.ReactorLifecycle, netip.Addr) error) (*plugin.Response, error) {
	_, errResp, err := pluginserver.RequireReactor(ctx)
	if err != nil {
		return errResp, err
	}

	// Accepts an address OR a configured peer name; the wildcard is refused,
	// since flow control acts on a single peer's read loop.
	addr, errResp, err := pluginserver.ResolveSinglePeer(ctx, action)
	if err != nil {
		return errResp, err
	}

	if err := fn(ctx.Reactor(), addr); err != nil {
		return &plugin.Response{
			Status: plugin.StatusError,
			Error:  fmt.Sprintf("%s failed: %v", action, err),
		}, fmt.Errorf("%s peer %s: %w", action, addr, err)
	}

	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPeer:   addr.String(),
			fieldAction: action,
		},
	}, nil
}

// actionFlush is the fieldAction every flush answer echoes.
const actionFlush = "flush"

// handleBgpPeerFlush handles "request peer <sel> flush" command.
// Blocks until the forward pool has drained all queued items for the targeted peers.
// If selector is "*", flushes all peers; otherwise every peer the selector names.
func handleBgpPeerFlush(ctx *pluginserver.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := pluginserver.RequireReactor(ctx)
	if err != nil {
		return errResp, err
	}

	selector := ctx.PeerSelector()
	flushCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if selector == "*" || selector == "" {
		if !pluginserver.SenderCLIToAll(ctx) {
			peers := ctx.Reactor().Peers()
			flushed := make([]string, 0, len(peers))
			for i := range peers {
				if _, permErr := pluginserver.PermitSenderPeer(ctx, peers[i].Address); permErr != nil {
					continue
				}
				peerAddr := peers[i].Address.String()
				if err := ctx.Reactor().FlushForwardPoolPeer(flushCtx, peerAddr); err != nil {
					return flushFailed(peerAddr, err)
				}
				flushed = append(flushed, peerAddr)
			}
			if len(flushed) == 0 {
				return pluginserver.RefuseSenderAllPeers(ctx)
			}
			if len(flushed) == 1 {
				return &plugin.Response{
					Status: plugin.StatusDone,
					Data:   plugin.Map{fieldAction: actionFlush, fieldPeer: flushed[0]},
				}, nil
			}
			return &plugin.Response{
				Status: plugin.StatusDone,
				Data:   plugin.Map{fieldAction: actionFlush, fieldPeer: "*", fieldPeers: flushed},
			}, nil
		}
		// Flush all peers.
		if err := ctx.Reactor().FlushForwardPool(flushCtx); err != nil {
			return &plugin.Response{
				Status: plugin.StatusError,
				Error:  fmt.Sprintf("flush failed: %v", err),
			}, fmt.Errorf("flush forward pool: %w", err)
		}
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data: plugin.Map{
				fieldAction: actionFlush,
				fieldPeer:   "*",
			},
		}, nil
	}

	// Any other selector names a set of peers, read as every peer-scoped command
	// that takes a set reads it (`send bgp <selector> update`): an address, an
	// address list, a name, an ASN, a glob. The ExaBGP bridge flushes `<a>,<b>`
	// after a route aimed at two neighbors. Flush is a barrier: it drains, it
	// destroys nothing and it is idempotent, so draining every peer of the set
	// is what the caller asked. The destructive verbs (teardown, pause, delete)
	// keep ResolveSinglePeer, which refuses anything but one peer.
	found := pluginserver.PeersMatching(ctx, peersel.ParseDefault(selector))
	if len(found) == 0 {
		return flushUnmatchedSelector(flushCtx, ctx, selector)
	}
	for i := range found {
		if errResp, permErr := pluginserver.PermitSenderPeer(ctx, found[i].Address); permErr != nil {
			return errResp, permErr
		}
	}
	flushed := make([]string, 0, len(found))
	for i := range found {
		peerAddr := found[i].Address.String()
		if err := ctx.Reactor().FlushForwardPoolPeer(flushCtx, peerAddr); err != nil {
			return flushFailed(peerAddr, err)
		}
		flushed = append(flushed, peerAddr)
	}
	if len(flushed) == 1 {
		return &plugin.Response{
			Status: plugin.StatusDone,
			Data:   plugin.Map{fieldAction: actionFlush, fieldPeer: flushed[0]},
		}, nil
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldAction: actionFlush, fieldPeer: selector, fieldPeers: flushed},
	}, nil
}

// errFlushNoPeer is a flush selector that names no peer and is not an address.
var errFlushNoPeer = errors.New("flush: no peer matches selector")

// flushUnmatchedSelector answers a flush whose selector matched no peer.
//
// An ADDRESS is flushed as given: a configured peer with no live worker drains
// nothing, and that is a successful no-op. Any other selector (a name, an ASN,
// a glob) that matches nothing is refused with the selector quoted. Handing it
// to the pool would find no worker and answer StatusDone, a barrier claiming
// to have drained a queue it never looked at.
func flushUnmatchedSelector(flushCtx context.Context, ctx *pluginserver.CommandContext, selector string) (*plugin.Response, error) {
	ip, err := netip.ParseAddr(selector)
	if err != nil {
		var tb textbuf.Buffer
		msg := tb.Str("flush: no peer matches selector ").Quoted(selector).
			Str(", so there is no forward-pool queue to drain; give a peer address, a configured peer name or an ASN (see `show bgp peer`)").String()
		return &plugin.Response{Status: plugin.StatusError, Error: msg}, errFlushNoPeer
	}
	if errResp, permErr := pluginserver.PermitSenderPeer(ctx, ip); permErr != nil {
		return errResp, permErr
	}
	peerAddr := ip.String()
	if err := ctx.Reactor().FlushForwardPoolPeer(flushCtx, peerAddr); err != nil {
		return flushFailed(peerAddr, err)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldAction: actionFlush, fieldPeer: peerAddr},
	}, nil
}

// flushFailed answers a forward-pool drain of peerAddr that returned err.
func flushFailed(peerAddr string, err error) (*plugin.Response, error) {
	var tb textbuf.Buffer
	msg := tb.Str("flush failed for peer ").Str(peerAddr).Str(": ").Str(err.Error()).String()
	return &plugin.Response{Status: plugin.StatusError, Error: msg},
		fmt.Errorf("flush forward pool peer %s: %w", peerAddr, err)
}

// parseRouterID parses a router ID from string (IP format or numeric).
func parseRouterID(s string) (uint32, error) {
	// Try IP format first (e.g., "192.0.2.1")
	if addr, err := netip.ParseAddr(s); err == nil {
		if !addr.Is4() {
			return 0, fmt.Errorf("router-id must be IPv4: %s", s)
		}
		b := addr.As4()
		return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3]), nil
	}

	// Try numeric
	n, err := parseUint(s)
	if err != nil {
		return 0, fmt.Errorf("invalid router-id: %s", s)
	}
	if n > 0xFFFFFFFF {
		return 0, fmt.Errorf("router-id out of range: %s", s)
	}
	return uint32(n), nil
}

func handlePeerHistory(ctx *pluginserver.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	if args := validated.Tokens(); len(args) > 0 {
		fault := opererr.New(
			"show bgp peer history takes no positional arguments",
			"peer narrowing is a pipe operation on display commands",
			"show bgp peer history | limit peer <peer>",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	selectors := peerLimitSelectors(validated)
	if len(selectors) == 0 {
		fault := opererr.New(
			"no peer specified",
			"show bgp peer history displays FSM transitions for one peer",
			"show bgp peer history | limit peer <peer>",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	peers, errResp, err := filterPeersByLimit(ctx, selectors)
	if errResp != nil {
		return errResp, err
	}
	if len(peers) == 0 {
		fault := opererr.New(
			"peer not found",
			"no configured BGP peer matched the selector",
			cmdBgpPeer,
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	if len(peers) > 1 {
		fault := opererr.New(
			"selector matches multiple peers",
			"show bgp peer history displays FSM transitions for one peer; narrow the selector",
			"show bgp peer history | limit peer <peer>",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	hp, ok := ctx.Reactor().(plugin.FSMHistoryProvider)
	if !ok || hp == nil {
		fault := opererr.New(
			"FSM history not available",
			"the running BGP reactor does not expose per-peer FSM history",
			"show status",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	addr := peers[0].Address.String()
	transitions := hp.PeerFSMHistory(addr)
	if transitions == nil {
		var tb textbuf.Buffer
		return &plugin.Response{Status: plugin.StatusError, Error: tb.Str("no history for peer ").Str(addr).String()}, nil
	}
	out := make([]map[string]any, 0, len(transitions))
	for i := range transitions {
		t := &transitions[i]
		m := map[string]any{
			"from": t.From,
			"to":   t.To,
		}
		if !t.Timestamp.IsZero() {
			m["timestamp"] = t.Timestamp.UTC().Format("2006-01-02T15:04:05Z07:00")
		}
		if t.Reason != "" {
			m["reason"] = t.Reason
		}
		out = append(out, m)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldPeer:     addr,
			"transitions": out,
			"count":       len(out),
		},
	}, nil
}

// setRemoteAS writes the peer's AS into a peer row, and leaves the field out
// while a dynamic peer's AS is not yet negotiated, as the JSON events do
// (format.appendPeerJSON), rather than showing AS 0.
func setRemoteAS(row map[string]any, p *plugin.PeerInfo) {
	if peerAS, known := p.PeerAS.ASN(); known {
		row[fieldRemoteAS] = asn.Of(peerAS)
	}
}
