// Design: docs/architecture/api/commands.md — BGP peer lifecycle and introspection handlers
// Detail: summary.go — BGP summary and capabilities handlers
// Detail: session.go — BGP peer session handlers

package peer

import (
	"context"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/message"
	"github.com/ze-software/ze/internal/component/command"
	"github.com/ze-software/ze/internal/component/plugin"
	plugindispatch "github.com/ze-software/ze/internal/component/plugin/dispatch"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/opererr"
	peersel "github.com/ze-software/ze/internal/core/selector"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// The command paths this package's two inspection handlers answer, as an
// operator types them: bare `show bgp`, the whole BGP data, and
// `show bgp peer`, the peer rows.
const (
	cmdBgp     = "show bgp"
	cmdBgpPeer = "show bgp peer"
)

// Declared command-owned pipe operations, overrides and aliases on `show bgp`
// and `show bgp peer`.
const (
	pipeOpLimit        = "limit"
	pipeOpStatus       = "status"
	pipeOpSummary      = "summary"
	pipeOpCapabilities = "capabilities"
	pipeOpStatistics   = "statistics"
	pipeOpHistory      = "history"
	pipeOpGet          = "get"
	pipeOpDepth        = "depth"
	pipeOpRecursive    = "recursive"
	limitKeyName       = "name"
	limitKeyIP         = "ip"
	limitKeyASN        = "asn"
	limitKeyFamily     = "family"
)

// The expansions of the two pipe aliases of `show bgp peer`: each is a
// `| select` over the peer rows, so it answers exactly what its expansion
// answers (docs/architecture/api/commands.md, Design decisions, the third
// 2026-12-14 row). A peer's capabilities come from the row's one capabilities
// branch (buildPeerCapabilitiesBranch).
const (
	aliasCapabilitiesExpansion = "select name address state capabilities"
	aliasStatisticsExpansion   = "select name address remote-as state up-down statistics"
)

// The value kinds of the `| limit` keys of `show bgp peer`, by the names their
// registrants register them under: peer-name, peer-ip and as-number by
// internal/component/bgp/plugin, address-family by the system RIB
// (internal/component/sysrib). A kind is named, never imported: the dispatcher
// resolves the name when it judges a value.
const (
	valueKindPeerName      = "peer-name"
	valueKindPeerIP        = "peer-ip"
	valueKindASNumber      = "as-number"
	valueKindAddressFamily = "address-family"
)

// Additional JSON payload keys written by the `show bgp` and `show bgp peer`
// answers and their views.
const (
	fieldPeersConfigured     = "peers-configured"
	fieldPeersEstablished    = "peers-established"
	fieldPeersNotEstablished = "peers-not-established"
	fieldPeersDown           = "peers-down"
	fieldPeersAdminDown      = "peers-admin-down"
	fieldTimers              = "timers"
	fieldMessages            = "messages"
	fieldLastNotification    = "last-notification"
	fieldCapabilities        = "capabilities"
	fieldStatistics          = "statistics"
	fieldHistory             = "history"
	fieldSessionFacts        = "session-facts"
	fieldLocalIP             = "local-ip"
	fieldFamily              = "family"
	fieldTransitions         = "transitions"
	fieldCount               = "count"
	fieldTimestamp           = "timestamp"
	fieldFrom                = "from"
	fieldTo                  = "to"
	fieldReason              = "reason"
)

// bgpPeerRowColumns orders a full peer row of `show bgp peer`, in the order an
// operator reads a peer in. Bare `show bgp`'s "peers" list takes the same
// order less one key (bgpOverviewPeerRowColumns).
var bgpPeerRowColumns = command.ColumnOrder{
	fieldAddress, fieldName, fieldRemoteAS, fieldPeerType,
	fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry,
	summaryFieldAdministrativeDown, summaryFieldFamilyNegotiated, summaryFieldUpDown, summaryFieldEstablishedAt,
	summaryFieldBGPVersion, fieldLocalAS, fieldRouterID, fieldUptime,
	fieldHostname, fieldDomain, fieldDescription, fieldGroup,
	"state-changed", summaryFieldLastError,
	summaryFieldMessagesReceived, summaryFieldMessagesSent, "session-messages-received", "session-messages-sent",
	fieldIncomingQueueUpdates, fieldOutgoingQueueWorkItems, fieldOutgoingBufferBytes,
	summaryFieldAcceptedPrefixes, summaryFieldSentPrefixes,
	fieldRoutesReceived, fieldRoutesAccepted, fieldRoutesSent,
	fieldUpdatesReceived, fieldUpdatesSent,
	fieldKeepalivesReceived, fieldKeepalivesSent,
	fieldEORReceived, fieldEORSent,
	fieldConnectionsEstablished, fieldConnectionsDropped, summaryFieldFlapCount, "connect-retry-counter",
	fieldConnect, fieldAccept,
	fieldTimers, fieldMessages, fieldCapabilities, fieldStatistics,
}

// bgpOverviewPeerRowColumns orders the rows of bare `show bgp`'s "peers" list:
// the full peer row less family-negotiated, which a row carries only under a
// `| limit family`, a key `show bgp` does not take (docs/architecture/api/
// commands.md, Design decisions, the third 2026-12-14 row).
var bgpOverviewPeerRowColumns = slices.DeleteFunc(slices.Clone(bgpPeerRowColumns), func(name string) bool {
	return name == summaryFieldFamilyNegotiated
})

// bgpStatusPeerRowColumns orders the health rows of `show bgp | status`
// (buildStatusPeerRow): every key such a row can carry, in the relative order
// the overview order gives them, so a health row renders in one layout whether
// or not some row carries reason-detail or next-retry. A configured peer with
// no session (buildConfiguredOnlyPeerRow) also carries group and local-as,
// which only the overview order names: where such a row is in the table the
// overview order wins, and every column keeps the same place.
var bgpStatusPeerRowColumns = command.ColumnOrder{
	fieldAddress, fieldName, fieldRemoteAS,
	fieldState, fieldPeerState, fieldStateReason, fieldReasonDetail, fieldNextRetry,
	summaryFieldAdministrativeDown, summaryFieldUpDown, fieldDescription, summaryFieldLastError,
}

// cmdBgpUpdateDelayColumns is the order an operator reads the hold in: is the
// feature on, is it holding, and if not why did it stop; then what it is still
// waiting for; then the two bounds that decide when it gives up.
var cmdBgpUpdateDelayColumns = command.ColumnOrder{
	fieldUpdateDelayConfigured, fieldUpdateDelayHolding, fieldUpdateDelayReleased,
	fieldUpdateDelayReason,
	fieldUpdateDelayExpectedPeers, fieldUpdateDelayPeersHeld, fieldUpdateDelayPeersConverged,
	fieldUpdateDelayMaxDelay, fieldUpdateDelayByDefault, fieldUpdateDelayEstablishWait,
}

var (
	errMissingCeaseSubcode   = errors.New("missing cease subcode")
	errEmptyString           = errors.New("empty string")
	errEnableTakesNoArgument = errors.New("enable takes no argument")
)

// messageCounters renders one direction of the per-message-type counters that
// `show bgp peer` answers under each peer's "messages" object.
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
	// Bare `show bgp` answers the whole BGP data and `show bgp peer` the peer
	// rows (docs/architecture/api/commands.md, Design decisions, the three
	// 2026-12-14 rows). Each registers a child boundary, so the metadata below
	// describes that command alone: a floor at the next typed keyword keeps it
	// off any command another owner registers below it (`show bgp rpki`,
	// ...), without a second inventory of commands owned by
	// other packages. No word keeps the metadata: the dispatcher judges every
	// word typed after either command (a child, a view, the default name/ip
	// selector of `show bgp peer`, or a refusal) before the pipe chain, so no
	// tail reaches a handler.
	command.RegisterChildBoundary(cmdBgp)
	command.RegisterChildBoundary(cmdBgpPeer)
	command.RegisterInstanceCommand(
		cmdBgp,
		cmdBgpPeer,
		cmdBgpUpdateDelay,
		cmdBgpPeerCreate,
		"delete bgp peer",
		"update bgp peer prefix",
		cmdBgpConfigSave,
		cmdRibClearAdvertised,
		"request peer teardown",
		"request peer notify",
		"request peer disable",
		"request peer enable",
		"request peer pause",
		"request peer resume",
		"request peer flush",
		"request peer plugin session ready",
	)
	registerColumns()
	registerShapes()
	registerTableCells()
	registerBgpPipes()
	registerBgpPeerPipes()

	plugindispatch.RegisterRPCs(
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-teardown", Handler: handleTeardown, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-notify", Handler: handlePeerNotify, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-disable", Handler: handlePeerDisable, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-enable", Handler: handlePeerEnable, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-pause", Handler: handleBgpPeerPause, RequiresSelector: true, AcceptsPeerConnection: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-resume", Handler: handleBgpPeerResume, RequiresSelector: true, AcceptsPeerConnection: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-flush", Handler: handleBgpPeerFlush, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:rib-clear-advertised", Handler: handleRibClearAdvertised, RequiresSelector: true},
		// `create bgp peer` and `delete bgp peer` are one pair over one runtime
		// resource, so the two wire methods carry the create and delete verbs
		// the verb table pairs, and ze-bgp-api.yang declares both.
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-create", Handler: handleBgpPeerCreate, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-delete", Handler: handleBgpPeerDelete, RequiresSelector: true},
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:update-peer-prefix", Handler: handleBgpPeerPrefixUpdate, RequiresSelector: true},
		// `update bgp config` writes the running peer set to the configuration
		// file. No selector: the absence of a peer is half of what it
		// persists, and a selector cannot name a peer that is gone (save.go).
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:peer-save", Handler: handleBgpPeerSave},
		// The startup convergence hold. No selector: the hold is a property of
		// the speaker, not of a peer (update_delay.go).
		plugindispatch.RPCRegistration{WireMethod: "ze-bgp:update-delay", Handler: handleBgpUpdateDelay},
	)
}

// registerBgpPipes declares the views of bare `show bgp`: `| summary` and the
// `| status` health check, and the tree walkers over its peer rows. It
// declares no `| limit` key and so no default selector: a word typed after
// `show bgp` is a child subject or one of its two views, never a peer.
func registerBgpPipes() {
	command.RegisterPipeFilters([]string{cmdBgp},
		command.PipeFilter{
			Name:        pipeOpSummary,
			Description: "The BGP summary: router figures above a compact table of every configured peer",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpStatus,
			Description: "BGP health: every configured peer, administratively down peers counted apart",
			Argument:    command.ArgNone,
		},
		command.PipeFilter{
			Name:        pipeOpGet,
			Description: "Extract a nested branch and re-root it",
			Argument:    command.ArgText,
		},
		command.PipeFilter{
			Name:        pipeOpDepth,
			Description: "Expand nested structures and lazy peer branches up to depth N",
			Argument:    command.ArgCount,
		},
		command.PipeFilter{
			Name:        pipeOpRecursive,
			Description: "Expand all nested structures including lazy peer history and session facts",
			Argument:    command.ArgNone,
		},
	)
}

// registerBgpPeerPipes declares the `| limit` keys of `show bgp peer`, its
// default selector, the two views that work out data of their own for the
// selected peers, its tree walkers, and the two pipe aliases that are short
// names for a `| select` over the rows. It declares no `| summary`,
// `| status` or `| extensive` of BGP's own: the catalog's generic `| summary`
// and `| status` still answer over the rows, as over any command's rows.
func registerBgpPeerPipes() {
	command.RegisterDefaultSelector([]string{cmdBgpPeer}, command.SelectByFirstAccepting(
		command.SelectorChoice{Key: limitKeyName},
		command.SelectorChoice{Key: limitKeyIP},
	))
	command.RegisterPipeFilters([]string{cmdBgpPeer},
		command.PipeFilter{
			Name:        pipeOpLimit,
			Description: "Narrow peers by name, remote IP address, remote AS or address family",
			Argument:    command.ArgText,
			Keys:        []string{limitKeyName, limitKeyIP, limitKeyASN, limitKeyFamily},
			KeyKinds: map[string]string{
				limitKeyName:   valueKindPeerName,
				limitKeyASN:    valueKindASNumber,
				limitKeyIP:     valueKindPeerIP,
				limitKeyFamily: valueKindAddressFamily,
			},
		},
		// Each view builds a different answer in place of the peer rows: each
		// is marked as replacing the answer, so the partition hands the
		// command one view at most (selectViewPipe) and refuses a second with
		// the later one.
		command.PipeFilter{
			Name:           pipeOpHistory,
			Description:    "Show FSM state transitions across matched peers",
			Argument:       command.ArgNone,
			ReplacesAnswer: true,
		},
		command.PipeFilter{
			Name:           pipeOpSessionFacts,
			Description:    "Project per-session peer inspection facts in deterministic order",
			Argument:       command.ArgNone,
			ReplacesAnswer: true,
		},
		command.PipeFilter{
			Name:        pipeOpGet,
			Description: "Extract a nested branch or lazy peer view and re-root it",
			Argument:    command.ArgText,
		},
		command.PipeFilter{
			Name:        pipeOpDepth,
			Description: "Expand nested structures and lazy peer branches up to depth N",
			Argument:    command.ArgCount,
		},
		command.PipeFilter{
			Name:        pipeOpRecursive,
			Description: "Expand all nested structures including lazy peer history and session facts",
			Argument:    command.ArgNone,
		},
	)
	command.RegisterAliases([]string{cmdBgpPeer},
		command.Alias{
			Name:        pipeOpCapabilities,
			Description: "Each peer's negotiated capabilities: " + aliasCapabilitiesExpansion,
			Expansion:   aliasCapabilitiesExpansion,
		},
		command.Alias{
			Name:        pipeOpStatistics,
			Description: "Each peer's message statistics and rates: " + aliasStatisticsExpansion,
			Expansion:   aliasStatisticsExpansion,
		},
	)
}

// registerColumns declares the order the table and text renderers put these
// commands' columns in. Every name is a JSON key the handlers build.
//
// The order is the one an operator reads a peer in:
//
//   - which peer this is.
//   - whether the session is up, and why it last went down.
//   - what the session carries.
//   - the counters and nested branches reached for when diagnosing.
//
// It is not alphabetical, which put connections-dropped second and state
// fifteenth.
func registerColumns() {
	// `show bgp peer` answers peer rows alone.
	command.RegisterColumns([]string{cmdBgpPeer}, bgpPeerRowColumns)
	// Bare `show bgp` answers the speaker record beside its "peers" rows, and
	// its two views answer their own records and rows: the `| summary` header
	// and compact rows, and the `| status` rollup and health rows. A record is
	// drawn in the order that names most of its keys, an equal count going to
	// the order with fewer of its names absent (the tighter fit): a compact row
	// ties the overview order and the summary order wins it, and a health row
	// of a peer with a session ties the overview order, and the summary order
	// unless it carries reason-detail or next-retry, and the status order wins.
	command.RegisterColumns([]string{cmdBgp},
		command.ColumnOrder{
			fieldRouterID, fieldLocalAS, fieldUptime,
			"table-version", "rib-entries",
			fieldPeersConfigured, fieldPeersEstablished, fieldPeersNotEstablished, fieldPeersDown, fieldPeersAdminDown,
			"healthy", fieldCount, fieldRIBRecordBytes, fieldPeerRecordBytes, fieldPeerOutgoingBufferBytes, fieldPeers,
		},
		bgpOverviewPeerRowColumns,
		command.ColumnOrder(bgpSummaryPeerFields),
		bgpStatusPeerRowColumns,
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

// registerShapes declares what these commands' answers hold, which decides
// which pipe operators they are published as supporting and which are refused.
//
// `show bgp peer` answers peer rows, a JSON array, and bare `show bgp` the
// speaker record beside its "peers" rows; both are read against the column
// orders declared above, so both are `tab`. Each child boundary leaves each
// branch's shape to its owner. `show bgp update-delay` answers a document
// here, so this package declares it.
func registerShapes() {
	command.RegisterShape([]string{cmdBgp, cmdBgpPeer}, command.ShapeTab)

	// `| resolve` and `| origin` act on fields holding an IP address. Every
	// peer row holds its IP under "address" and its local bind address under
	// "local-ip" when known. "name" holds the configured peer name, never an IP
	// address. RFC 6286 Section 2.1 makes "router-id" (and RFC 4456 Section 7
	// makes "cluster-id") a 4-octet BGP Identifier rather than an IP address,
	// so neither is declared as an address field.
	//
	// Sibling `show bgp *` subjects declare their own address fields; the
	// boundaries keep these off any command registered below either command.
	command.RegisterAddressFields([]string{cmdBgp, cmdBgpPeer}, fieldAddress, fieldLocalIP)

	// `update bgp config` answers one record of two string lists and two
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

// peerLimit keeps the value for a refusal alongside the typed match shared
// by live sessions, configured peers and the caller's visible peer list.
type peerLimit struct {
	value string
	match *peersel.Selector
}

// invalidPeerLimitDefect builds the defect error when a malformed or unknown
// `| limit` operation reaches the `show bgp peer` handler past dispatcher
// validation.
func invalidPeerLimitDefect(instance string) *opererr.Error {
	return opererr.New("show bgp peer received an invalid limit after validation",
		"the dispatcher checks each limit before the handler runs, so this is a Ze defect",
		instanceCommand(cmdBgpPeer, instance))
}

// peerLimitSelectors reads the validated limits in command order. Only the
// asn key can select a remote AS. A peer may itself be named as65001.
func peerLimitSelectors(ops []command.PipeOperation) ([]peerLimit, *opererr.Error) {
	return peerLimitSelectorsInInstance(ops, "")
}

func peerLimitSelectorsInInstance(ops []command.PipeOperation, instance string) ([]peerLimit, *opererr.Error) {
	var limits []peerLimit
	for _, op := range ops {
		if !strings.EqualFold(op.Name, pipeOpLimit) {
			continue
		}
		if len(op.Args) != 2 {
			return nil, invalidPeerLimitDefect(instance)
		}
		value := op.Args[1]
		var match *peersel.Selector
		var err error
		switch strings.ToLower(op.Args[0]) {
		case limitKeyName:
			match, err = peersel.ParsePeerName(value)
		case limitKeyIP:
			match, err = peersel.ParsePeerIP(value)
		case limitKeyASN:
			var number uint32
			number, err = asn.Parse(value)
			match = peersel.ASN(number)
		case limitKeyFamily:
			// parseLimitFamilies handles family separately.
			continue
		default:
			return nil, invalidPeerLimitDefect(instance)
		}
		if err != nil {
			return nil, invalidPeerLimitDefect(instance)
		}
		limits = append(limits, peerLimit{value: value, match: match})
	}
	return limits, nil
}

func filterPeersBySelectorValue(ctx *plugindispatch.CommandContext, selectorStr string) ([]plugin.PeerInfo, *plugin.Response, error) {
	if _, resp, err := plugindispatch.RequireBGP(ctx, noBGPToShow); err != nil {
		return nil, resp, err
	}
	peers, resp, err := peersForInstance(ctx)
	if err != nil {
		return nil, resp, err
	}
	return selectPeersBySelector(peers, selectorStr), nil, nil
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

// addPeerDetailFields populates the detail and nested operational fields on a
// `show bgp peer` peer row, including `timers`, `messages`, `capabilities`,
// `statistics`, and optional `last-notification`.
func addPeerDetailFields(row map[string]any, p *plugin.PeerInfo) {
	rid := p.RouterID
	row[fieldRouterID] = netip.AddrFrom4([4]byte{byte(rid >> 24), byte(rid >> 16), byte(rid >> 8), byte(rid)}).String()
	row[fieldTimers] = map[string]any{
		"receive-hold-time": int(p.ReceiveHoldTime.Seconds()),
		"send-hold-time":    int(p.SendHoldTime.Seconds()),
		"keepalive":         int(p.KeepaliveTime.Seconds()),
		"connect-retry":     int(p.ConnectRetry.Seconds()),
	}
	row[fieldConnect] = p.Connect
	row[fieldAccept] = p.Accept
	row[fieldMessages] = map[string]any{
		fieldReceived: messageCounters(p.OpensReceived, p.UpdatesReceived, p.NotificationsReceived, p.KeepalivesReceived, p.RefreshReceived, p.EORReceived),
		fieldSent:     messageCounters(p.OpensSent, p.UpdatesSent, p.NotificationsSent, p.KeepalivesSent, p.RefreshSent, p.EORSent),
	}
	// RFC 4271 Section 8 mandatory session attribute 2: "the number of
	// times a BGP peer has tried to establish a peer session".
	row["connect-retry-counter"] = p.ConnectRetryCounter
	// draft-ietf-idr-bgp-bfd-strict-mode Section 11: "Implementations SHOULD
	// provide visibility for these sub-states in its display of the BGP
	// finite state machine." Written only when there is a sub-state, so a peer
	// that is not waiting carries no empty key.
	if p.BFDSubState != "" {
		row[fieldBFDSubState] = p.BFDSubState
	}
	if p.LocalAddress.IsValid() {
		row[fieldLocalIP] = p.LocalAddress.String()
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
		row[fieldLastNotification] = map[string]any{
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
	row[fieldCapabilities] = buildPeerCapabilitiesBranch(p)
	row[fieldStatistics] = buildPeerStatisticsBranch(p)
	if p.PrefixUpdated != "" {
		row["prefix-updated"] = p.PrefixUpdated
		if t, err := time.Parse(time.DateOnly, p.PrefixUpdated); err == nil {
			if time.Since(t) > 180*24*time.Hour {
				row["prefix-stale"] = true
			}
		}
	}
}

func buildPeerCapabilitiesBranch(p *plugin.PeerInfo) map[string]any {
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
	return caps
}

func buildPeerStatisticsBranch(p *plugin.PeerInfo) map[string]any {
	uptimeSec := p.Uptime.Seconds()
	stats := map[string]any{
		fieldUpdatesReceived:    p.UpdatesReceived,
		fieldUpdatesSent:        p.UpdatesSent,
		fieldKeepalivesReceived: p.KeepalivesReceived,
		fieldKeepalivesSent:     p.KeepalivesSent,
		fieldEORReceived:        p.EORReceived,
		fieldEORSent:            p.EORSent,
	}
	if uptimeSec > 0 {
		stats[fieldRateUpdatesReceived] = float64(p.UpdatesReceived) / uptimeSec
		stats[fieldRateUpdatesSent] = float64(p.UpdatesSent) / uptimeSec
		stats[fieldRateKeepalivesReceived] = float64(p.KeepalivesReceived) / uptimeSec
		stats[fieldRateKeepalivesSent] = float64(p.KeepalivesSent) / uptimeSec
	} else {
		stats[fieldRateUpdatesReceived] = 0.0
		stats[fieldRateUpdatesSent] = 0.0
		stats[fieldRateKeepalivesReceived] = 0.0
		stats[fieldRateKeepalivesSent] = 0.0
	}
	return stats
}

// handleTeardown handles "request peer <sel> teardown <subcode> [message]" command.
// The peer IP is extracted by the dispatcher into ctx.Peer.
// Subcode is the Cease subcode per RFC 4486.
// RFC 9003 Section 2: the message is the Shutdown Communication of subcodes 2
// and 4, and an empty message sends the subcode's name instead.
// It reads the leaves the model bound: cease-subcode, typed bare or after its
// keyword, and message, which takes every word after it (ze:rest-of-line).
func handleTeardown(ctx *plugindispatch.CommandContext, validated command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToChange)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)

	subcodeWord, found := validated.Value(leafCeaseSubcode)
	if !found {
		fault := opererr.New(
			"missing Cease subcode",
			"teardown requires a numeric RFC 4486 Cease subcode (0 to 255)",
			instanceCommand("request peer <ip> teardown <subcode> [message]", inst),
		)
		return plugin.OperatorErrorResponse(fault), errMissingCeaseSubcode
	}

	// One resolver for every peer-scoped command. This used to be a hand-rolled
	// "not an IP, try the name" loop that knew only two of the six selector
	// forms the YANG leaf advertises, so `request peer as65001 teardown` failed
	// with "unknown peer" while `request peer as65001 pause` -- the same
	// selector, the same peer, the adjacent verb -- succeeded. The wildcard and
	// exclusion refusals come with it (ai/rules/evidence.md).
	addr, errResp, err := resolveSinglePeerInInstance(ctx, "teardown")
	if err != nil {
		return errResp, err
	}

	// A word that is not a number, or a number above 255, cannot be sent as a
	// Cease subcode (RFC 4486 Section 3), whose Error subcode field is one octet.
	// RFC 4271 Section 4.5: "This 1-octet unsigned integer provides more specific information about the nature of the reported error."
	code, err := parseUint(subcodeWord)
	if err != nil {
		return invalidCeaseSubcodeRefusal(ctx.PeerSelector(), subcodeWord, inst)
	}
	if code > 255 {
		return invalidCeaseSubcodeRefusal(ctx.PeerSelector(), subcodeWord, inst)
	}
	subcode := uint8(code)

	// RFC 9003 Section 2: the optional Shutdown Communication (the message leaf).
	shutdownMsg := shutdownMessage(validated)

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
	if inst == "" {
		err = ctx.Reactor().TeardownPeer(addr, uint8(message.NotifyCease), subcode, data)
	} else {
		ctrl, ctrlResp, ctrlErr := instanceController(ctx.Reactor(), inst)
		if ctrlErr != nil {
			return ctrlResp, ctrlErr
		}
		err = ctrl.TeardownPeerInInstance(inst, addr, uint8(message.NotifyCease), subcode, data)
	}
	if err != nil {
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

// invalidCeaseSubcodeRefusal refuses the teardown of the peer selector names
// because subcodeWord, the typed Cease subcode, does not fit the one-octet
// NOTIFICATION Error subcode: it is not a number, or it is above 255. The
// problem line quotes the word and states the range, so no parse error is
// carried as evidence. The session stays up. The fix retypes the same command
// on the same selector with subcode 2, Administrative Shutdown. selector is
// the one ResolveSinglePeer already accepted, so it names exactly one peer.
func invalidCeaseSubcodeRefusal(selector, subcodeWord, instance string) (*plugin.Response, error) {
	var problem textbuf.Buffer
	problem.Str("invalid subcode ").Quoted(subcodeWord).
		Str(": a Cease subcode is a whole number from 0 to 255")

	var fix textbuf.Buffer
	fix.Str(instanceCommand("request peer", instance)).Byte(' ').Str(selector).Str(" teardown 2")

	fault := opererr.New(
		problem.String(),
		"The NOTIFICATION carries the Cease subcode (RFC 4486 Section 3) in a one-octet field "+
			"(RFC 4271 Section 4.5). Ze cannot send this value, so the session stays up. "+
			"Subcode 2 is Administrative Shutdown.",
		fix.String(),
	)
	return plugin.OperatorErrorResponse(fault), fault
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
func handleBgpPeerDelete(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToChange)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)

	// Accepts an address OR a configured peer name; the wildcard is refused,
	// since removing every peer at once is never what a bare selector means.
	addr, errResp, err := resolveSinglePeerInInstance(ctx, "remove")
	if err != nil {
		return errResp, err
	}

	// Remove peer via reactor
	if inst == "" {
		err = ctx.Reactor().RemovePeer(addr)
	} else {
		ctrl, ctrlResp, ctrlErr := instanceController(ctx.Reactor(), inst)
		if ctrlErr != nil {
			return ctrlResp, ctrlErr
		}
		err = ctrl.RemovePeerInInstance(inst, addr)
	}
	if err != nil {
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
func handleBgpPeerPause(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return peerFlowControl(ctx, "pause", func(r plugin.ReactorLifecycle, inst string, addr netip.Addr) error {
		if inst != "" {
			ctrl, _, err := instanceController(r, inst)
			if err != nil {
				return err
			}
			return ctrl.PausePeerInInstance(ctx.Context(), inst, addr, ctx.PeerOwner, ctx.ConnectionID)
		}
		return r.PausePeer(ctx.Context(), addr, ctx.PeerOwner, ctx.ConnectionID)
	})
}

// handleBgpPeerResume handles "request peer <sel> resume" command.
// Resumes the peer's read loop after a flow-control pause.
func handleBgpPeerResume(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	return peerFlowControl(ctx, "resume", func(r plugin.ReactorLifecycle, inst string, addr netip.Addr) error {
		if inst != "" {
			ctrl, _, err := instanceController(r, inst)
			if err != nil {
				return err
			}
			return ctrl.ResumePeerInInstance(ctx.Context(), inst, addr, ctx.PeerOwner, ctx.ConnectionID)
		}
		return r.ResumePeer(ctx.Context(), addr, ctx.PeerOwner, ctx.ConnectionID)
	})
}

// peerFlowControl is the shared implementation for pause/resume handlers.
func peerFlowControl(ctx *plugindispatch.CommandContext, action string, fn func(plugin.ReactorLifecycle, string, netip.Addr) error) (*plugin.Response, error) {
	_, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToChange)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)

	// Accepts an address OR a configured peer name; the wildcard is refused,
	// since flow control acts on a single peer's read loop.
	addr, errResp, err := resolveSinglePeerInInstance(ctx, action)
	if err != nil {
		return errResp, err
	}

	if err := fn(ctx.Reactor(), inst, addr); err != nil {
		if fault, ok := errors.AsType[*opererr.Error](err); ok {
			return plugin.OperatorErrorResponse(fault), fault
		}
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
func handleBgpPeerFlush(ctx *plugindispatch.CommandContext, _ command.ValidatedArgs) (*plugin.Response, error) {
	_, errResp, err := plugindispatch.RequireBGP(ctx, noBGPToChange)
	if err != nil {
		return errResp, err
	}
	inst := effectiveInstance(ctx)

	selector := ctx.PeerSelector()
	flushCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	if isWildcardOrEmptySelector(selector) {
		flushPerPeer := !plugindispatch.SenderCLIToAll(ctx) || inst != ""
		if flushPerPeer {
			peers, peersResp, peersErr := peersForInstance(ctx)
			if peersErr != nil {
				return peersResp, peersErr
			}
			flushed := make([]string, 0, len(peers))
			for i := range peers {
				if _, permErr := plugindispatch.PermitSenderPeer(ctx, peers[i].Address); permErr != nil {
					continue
				}
				peerAddr := peers[i].Address.String()
				if err := flushForwardPoolPeer(flushCtx, ctx.Reactor(), inst, peerAddr); err != nil {
					return flushFailed(peerAddr, err)
				}
				flushed = append(flushed, peerAddr)
			}
			if len(flushed) == 0 && !plugindispatch.SenderCLIToAll(ctx) {
				return plugindispatch.RefuseSenderAllPeers(ctx)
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
	found, foundResp, foundErr := peersMatchingInInstance(ctx, peersel.ParseDefault(selector))
	if foundErr != nil {
		return foundResp, foundErr
	}
	if len(found) == 0 {
		return flushUnmatchedSelector(flushCtx, ctx, selector)
	}
	for i := range found {
		if errResp, permErr := plugindispatch.PermitSenderPeer(ctx, found[i].Address); permErr != nil {
			return errResp, permErr
		}
	}
	flushed := make([]string, 0, len(found))
	for i := range found {
		peerAddr := found[i].Address.String()
		if err := flushForwardPoolPeer(flushCtx, ctx.Reactor(), inst, peerAddr); err != nil {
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
func flushUnmatchedSelector(flushCtx context.Context, ctx *plugindispatch.CommandContext, selector string) (*plugin.Response, error) {
	ip, err := netip.ParseAddr(selector)
	if err != nil {
		var tb textbuf.Buffer
		msg := tb.Str("flush: no peer matches selector ").Quoted(selector).
			Str(", so there is no forward-pool queue to drain; give a peer address, a configured peer name or an ASN (see `").
			Str(instanceCommand(cmdBgpPeer, effectiveInstance(ctx))).Str("`)").String()
		return &plugin.Response{Status: plugin.StatusError, Error: msg}, errFlushNoPeer
	}
	if errResp, permErr := plugindispatch.PermitSenderPeer(ctx, ip); permErr != nil {
		return errResp, permErr
	}
	peerAddr := ip.String()
	if err := flushForwardPoolPeer(flushCtx, ctx.Reactor(), effectiveInstance(ctx), peerAddr); err != nil {
		return flushFailed(peerAddr, err)
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data:   plugin.Map{fieldAction: actionFlush, fieldPeer: peerAddr},
	}, nil
}

func flushForwardPoolPeer(flushCtx context.Context, r plugin.ReactorLifecycle, inst, peerAddr string) error {
	if inst != "" {
		ctrl, _, err := instanceController(r, inst)
		if err != nil {
			return err
		}
		return ctrl.FlushForwardPoolPeerInInstance(flushCtx, inst, peerAddr)
	}
	return r.FlushForwardPoolPeer(flushCtx, peerAddr)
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

// peerHistoryKey is the identity the reactor keys a peer's FSM history by: its
// address and configured port, so two peers on one address read their own.
func peerHistoryKey(p *plugin.PeerInfo) netip.AddrPort {
	return netip.AddrPortFrom(p.Address, p.ConfiguredPort)
}

// buildPeerHistoryResponse builds the flat transition list across the selected
// peers for `show bgp peer | history`, working out the history of the selected
// live peers only; a configured peer with no live session has none. Each row
// carries the peer IP under "address", the configured peer name under "name"
// when set, and the transition timestamp, states, and reason.
func buildPeerHistoryResponse(reactor plugin.ReactorLifecycle, entries []*sessionFactEntry) (*plugin.Response, error) {
	hp, ok := reactor.(plugin.FSMHistoryProvider)
	if !ok || hp == nil {
		fault := opererr.New(
			"FSM history not available",
			"the running BGP reactor does not expose per-peer FSM history",
			"show status",
		)
		return plugin.OperatorErrorResponse(fault), fault
	}
	out := make([]map[string]any, 0)
	for _, entry := range entries {
		if !entry.live {
			continue
		}
		// A peer the reactor no longer holds left between the snapshot and
		// this read: it has no history to show, and the answer says so by
		// holding no transition of it.
		transitions, held := hp.PeerFSMHistory(peerHistoryKey(entry.peer))
		if !held {
			continue
		}
		for j := range transitions {
			out = append(out, buildTransitionRow(entry.peer, &transitions[j], true))
		}
	}
	return &plugin.Response{
		Status: plugin.StatusDone,
		Data: plugin.Map{
			fieldTransitions: out,
			fieldCount:       len(out),
		},
	}, nil
}

// buildPeerHistoryRows builds the nested per-peer transition slice attached
// lazily when a peer row expands with `| recursive`, `| depth >= 2`, or a
// `| get` path targeting peer history. held is false when the reactor no
// longer holds the peer, and the row then carries no history branch.
func buildPeerHistoryRows(hp plugin.FSMHistoryProvider, p *plugin.PeerInfo) (rows []map[string]any, held bool) {
	transitions, held := hp.PeerFSMHistory(peerHistoryKey(p))
	if !held {
		return nil, false
	}
	out := make([]map[string]any, 0, len(transitions))
	for i := range transitions {
		out = append(out, buildTransitionRow(p, &transitions[i], false))
	}
	return out, true
}

func buildTransitionRow(p *plugin.PeerInfo, t *plugin.FSMTransitionRecord, includePeerIdentity bool) map[string]any {
	m := map[string]any{
		fieldFrom: t.From,
		fieldTo:   t.To,
	}
	if includePeerIdentity {
		m[fieldAddress] = p.Address.String()
		if p.Name != "" {
			m[fieldName] = p.Name
		}
	}
	if !t.Timestamp.IsZero() {
		m[fieldTimestamp] = t.Timestamp.UTC().Format(time.RFC3339)
	}
	if t.Reason != "" {
		m[fieldReason] = t.Reason
	}
	return m
}

// setRemoteAS writes the peer's AS into a peer row, and leaves the field out
// while a dynamic peer's AS is not yet negotiated, as the JSON events do
// (format.appendPeerJSON), rather than showing AS 0.
func setRemoteAS(row map[string]any, p *plugin.PeerInfo) {
	if peerAS, known := p.PeerAS.ASN(); known {
		row[fieldRemoteAS] = asn.Of(peerAS)
	}
}
