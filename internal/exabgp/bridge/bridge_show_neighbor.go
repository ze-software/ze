// Design: docs/architecture/exabgp-bridge.md -- ExaBGP show neighbor and peer show parsing, decoding, and selector matching
// Related: bridge_show_neighbor_render.go -- ExaBGP 5.0.15 and 6.0 reply renderers
// Related: bridge_command.go -- Translator.Line, which parses neighbor inspection before v4ControlSpelling
// Related: bridge_lines.go -- LineRunner.ShowNeighbor and ScriptLines.Batch ordering
// Related: bridge_status.go -- peer query pattern and standalone refusal

package bridge

import (
	"encoding/json"
	"errors"
	"net/netip"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/core/bgp/fsmstate"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// ShowNeighborMode is the view mode requested by `show neighbor` or `peer show`.
// The zero value is invalid so an uninitialized query cannot masquerade as a
// parsed request.
type ShowNeighborMode uint8

const (
	// ShowNeighborModeUnspecified is the zero value and names no mode.
	ShowNeighborModeUnspecified ShowNeighborMode = iota
	// ShowNeighborModeNone means no mode keyword was typed.
	ShowNeighborModeNone
	// ShowNeighborModeSummary selects the tabular summary view.
	ShowNeighborModeSummary
	// ShowNeighborModeExtensive selects the detailed session view.
	ShowNeighborModeExtensive
	// ShowNeighborModeConfiguration selects the allowlisted configuration stanza view.
	ShowNeighborModeConfiguration
)

// ShowNeighborSelectorEntry is one neighbor target in an API 4 or API 6
// neighbor-inspection command. Either Wildcard is true (`*`), or Address holds
// an exact remote peer address. Present qualifiers narrow the match as a
// conjunction.
type ShowNeighborSelectorEntry struct {
	Wildcard      bool
	Address       netip.Addr
	LocalAddress  netip.Addr
	HasLocalAS    bool
	LocalAS       uint32
	HasPeerAS     bool
	PeerAS        uint32
	RouterID      netip.Addr
	FamilyAllowed string
}

// ShowNeighborQuery is a parsed legacy `show neighbor` (API 4) or API 6
// `peer [<selector>] show` command.
type ShowNeighborQuery struct {
	// API6 is true for `peer [<selector>] show ...` and false for `show neighbor ...`.
	API6 bool
	// Selectors holds the parsed target entries, unioned by peer identity.
	// Empty means every peer permitted by the endpoint's read grant.
	Selectors []ShowNeighborSelectorEntry
	// Mode is the resolved mode after applying mode precedence.
	Mode ShowNeighborMode
	// JSON is true for API 6 queries and for API 4 queries carrying `json`.
	JSON bool
	// UsageOnly is true for API 4 `show neighbor [<ip>]` with neither a mode
	// keyword nor `json`.
	UsageOnly bool
}

// ShowNeighborCapabilityOffer holds one side's capability flags from
// `show bgp peer <sel> detail | session-facts`.
type ShowNeighborCapabilityOffer struct {
	AS4                 bool
	RouteRefresh        bool
	EnhancedRR          bool
	ExtendedMessage     bool
	GracefulRestart     bool
	GracefulRestartTime uint16
}

// ShowNeighborAddPathDirs holds per-family ADD-PATH send and receive flags.
type ShowNeighborAddPathDirs struct {
	Send    bool
	Receive bool
}

// ShowNeighborMessages holds per-direction BGP message counts for one session.
type ShowNeighborMessages struct {
	Open         uint64
	Notification uint64
	Keepalive    uint64
	Update       uint64
	Refresh      uint64
	Total        uint64
}

// ShowNeighborPrefixes holds cumulative session NLRI counts for API 6.
type ShowNeighborPrefixes struct {
	Received  uint64
	Withdrawn uint64
}

// ShowNeighborPeer is one peer row decoded from `show bgp peer <sel> detail | session-facts`.
type ShowNeighborPeer struct {
	Address                netip.Addr
	ConfiguredPort         uint16
	RemotePort             uint16
	CanonicalPath          string
	Name                   string
	Group                  string
	Live                   bool
	LocalAddress           netip.Addr
	ConfiguredLocalAddress netip.Addr
	HasLocalAS             bool
	LocalAS                uint32
	HasPeerAS              bool
	PeerAS                 uint32
	RouterID               netip.Addr
	RemoteRouterID         netip.Addr
	FSM                    fsmstate.State
	PeerState              string
	StateReason            string
	ReasonDetail           string
	UptimeSeconds          int64
	DowntimeSeconds        int64
	HasEstablished         bool
	Passive                bool
	TTL                    int
	GTSMMinTTL             int
	LocalHoldTime          int
	NegotiatedHoldTime     int
	RemoteOpenReceived     bool
	HasRemoteHoldTime      bool
	RemoteHoldTime         int
	LocalCapabilities      ShowNeighborCapabilityOffer
	RemoteCapabilities     ShowNeighborCapabilityOffer
	NegotiationComplete    bool
	NegotiatedCapabilities ShowNeighborCapabilityOffer
	ConfiguredFamilies     []string
	RemoteFamilies         []string
	NegotiatedFamilies     []string
	ConfiguredAddPath      map[string]ShowNeighborAddPathDirs
	RemoteAddPath          map[string]ShowNeighborAddPathDirs
	NegotiatedAddPath      map[string]ShowNeighborAddPathDirs
	MessagesReceived       ShowNeighborMessages
	MessagesSent           ShowNeighborMessages
	Prefixes               ShowNeighborPrefixes
}

// showNeighborCapOfferDTO mirrors local-capabilities / remote-capabilities in session-facts JSON.
type showNeighborCapOfferDTO struct {
	AS4                 bool   `json:"as4"`
	RouteRefresh        bool   `json:"route-refresh"`
	EnhancedRR          bool   `json:"enhanced-route-refresh"`
	ExtendedMessage     bool   `json:"extended-message"`
	GracefulRestart     bool   `json:"graceful-restart"`
	GracefulRestartTime uint16 `json:"graceful-restart-time"`
}

// showNeighborNegotiatedCapsDTO mirrors negotiated-capabilities in session-facts JSON.
type showNeighborNegotiatedCapsDTO struct {
	Complete            bool   `json:"complete"`
	AS4                 bool   `json:"as4"`
	RouteRefresh        bool   `json:"route-refresh"`
	EnhancedRR          bool   `json:"enhanced-route-refresh"`
	ExtendedMessage     bool   `json:"extended-message"`
	GracefulRestart     bool   `json:"graceful-restart"`
	GracefulRestartTime uint16 `json:"graceful-restart-time"`
}

// showNeighborAddPathDirDTO mirrors one family's send/receive flags under add-path.
type showNeighborAddPathDirDTO struct {
	Send    bool `json:"send"`
	Receive bool `json:"receive"`
}

// showNeighborAddPathDTO mirrors the add-path object in session-facts JSON.
type showNeighborAddPathDTO struct {
	Configured map[string]showNeighborAddPathDirDTO `json:"configured"`
	Remote     map[string]showNeighborAddPathDirDTO `json:"remote"`
	Negotiated map[string]showNeighborAddPathDirDTO `json:"negotiated"`
}

// showNeighborSessionMsgDirDTO mirrors one direction under session-messages.
type showNeighborSessionMsgDirDTO struct {
	Open         uint64 `json:"open"`
	Notification uint64 `json:"notification"`
	Keepalive    uint64 `json:"keepalive"`
	Update       uint64 `json:"update"`
	Refresh      uint64 `json:"refresh"`
	Total        uint64 `json:"total"`
}

// showNeighborLegacyMsgDirDTO mirrors one direction under legacy messages.
type showNeighborLegacyMsgDirDTO struct {
	Opens         uint64 `json:"opens"`
	Updates       uint64 `json:"updates"`
	Notifications uint64 `json:"notifications"`
	Keepalives    uint64 `json:"keepalives"`
	RouteRefresh  uint64 `json:"route-refresh"`
	Total         uint64 `json:"total"`
}

// showNeighborPrefixesDTO mirrors session-prefixes in session-facts JSON.
type showNeighborPrefixesDTO struct {
	Received  uint64 `json:"received"`
	Withdrawn uint64 `json:"withdrawn"`
}

// showNeighborPeerDTO mirrors one element of the "peers" slice in session-facts JSON.
type showNeighborPeerDTO struct {
	Live                   bool                           `json:"live"`
	CanonicalPath          string                         `json:"canonical-path"`
	Address                string                         `json:"address"`
	ConfiguredPort         uint16                         `json:"configured-port"`
	RemotePort             uint16                         `json:"remote-port"`
	Name                   string                         `json:"name"`
	Group                  string                         `json:"group"`
	State                  string                         `json:"state"`
	PeerState              string                         `json:"peer-state"`
	StateReason            string                         `json:"state-reason"`
	ReasonDetail           string                         `json:"reason-detail"`
	UptimeSeconds          int64                          `json:"uptime-seconds"`
	DowntimeSeconds        int64                          `json:"downtime-seconds"`
	HasEstablished         bool                           `json:"has-established"`
	Passive                bool                           `json:"passive"`
	LocalAddress           string                         `json:"local-address"`
	ConfiguredLocalAddress string                         `json:"configured-local-address"`
	LocalAS                *uint32                        `json:"local-as"`
	PeerAS                 *uint32                        `json:"peer-as"`
	RemoteAS               *uint32                        `json:"remote-as"`
	RouterID               string                         `json:"router-id"`
	RemoteRouterID         string                         `json:"remote-router-id"`
	TTL                    int                            `json:"ttl"`
	GTSMMinTTL             int                            `json:"gtsm-min-ttl"`
	LocalHoldTime          *int                           `json:"local-hold-time"`
	HoldTime               int                            `json:"hold-time"`
	NegotiatedHoldTime     int                            `json:"negotiated-hold-time"`
	RemoteOpenReceived     bool                           `json:"remote-open-received"`
	RemoteHoldTime         *int                           `json:"remote-hold-time"`
	LocalCapabilities      *showNeighborCapOfferDTO       `json:"local-capabilities"`
	RemoteCapabilities     *showNeighborCapOfferDTO       `json:"remote-capabilities"`
	NegotiatedCapabilities *showNeighborNegotiatedCapsDTO `json:"negotiated-capabilities"`
	ConfiguredFamilies     []string                       `json:"configured-families"`
	RemoteFamilies         []string                       `json:"remote-families"`
	NegotiatedFamilies     []string                       `json:"negotiated-families"`
	AddPath                *showNeighborAddPathDTO        `json:"add-path"`
	SessionMessages        *struct {
		Received showNeighborSessionMsgDirDTO `json:"received"`
		Sent     showNeighborSessionMsgDirDTO `json:"sent"`
	} `json:"session-messages"`
	SessionPrefixes *showNeighborPrefixesDTO `json:"session-prefixes"`
	Capabilities    *struct {
		NegotiationComplete bool     `json:"negotiation-complete"`
		ASN4                bool     `json:"asn4"`
		ExtendedMessage     bool     `json:"extended-message"`
		RouteRefresh        bool     `json:"route-refresh"`
		EnhancedRR          bool     `json:"enhanced-route-refresh"`
		Families            []string `json:"families"`
		GracefulRestart     *struct {
			RestartTime uint16 `json:"restart-time"`
		} `json:"graceful-restart"`
	} `json:"capabilities"`
	Messages *struct {
		Received showNeighborLegacyMsgDirDTO `json:"received"`
		Sent     showNeighborLegacyMsgDirDTO `json:"sent"`
	} `json:"messages"`
}

const (
	showWord               = "show"
	showModeSummary        = "summary"
	showModeExtensive      = "extensive"
	showModeConfiguration  = "configuration"
	showOptJSON            = "json"
	showOptText            = "text"
	showFamilyInOpen       = "in-open"
	showNeighborAllCommand = "show bgp peer * detail | session-facts"
	showStateDown          = "down"
	showStateUp            = "up"
	showReasonOpShutdown   = "operator-shutdown"
)

// errShowNeighborStandalone refuses neighbor inspection on the standalone
// stdin/stdout runner, whose MuxConn dispatch carries only an ok/error verdict
// and drops structured response records.
var errShowNeighborStandalone = errors.New("`show neighbor` and `peer show` need structured peer session data, which only the bus endpoint wrapper reads from ze; run the script under `bus { endpoint <name> { external { run \"ze exabgp plugin ...\"; } } }` instead of standalone stdin/stdout mode")

// errShowNeighborDetail names an unreadable session-facts response from ze
// without echoing raw payload bytes.
var errShowNeighborDetail = errors.New("the bridge cannot read peer session facts for neighbor inspection")

// errInvalidShowNeighbor names a syntax error in `show neighbor` or `peer show`.
var errInvalidShowNeighbor = errors.New("invalid neighbor inspection command")

// nonShowPeerVerbs are the verbs after `peer <sel>` that belong to other
// command families, so a line carrying one is never misread as `peer show`.
var nonShowPeerVerbs = map[string]bool{
	announceVerb:      true,
	withdrawVerb:      true,
	teardownWord:      true,
	"rib":             true,
	clearWord:         true,
	flushWord:         true,
	createVerb:        true,
	deleteVerb:        true,
	"list":            true,
	bridgePassthrough: true,
}

// String names the mode for diagnostics and logs.
func (m ShowNeighborMode) String() string {
	switch m {
	case ShowNeighborModeNone:
		return showValNone
	case ShowNeighborModeSummary:
		return showModeSummary
	case ShowNeighborModeExtensive:
		return showModeExtensive
	case ShowNeighborModeConfiguration:
		return showModeConfiguration
	case ShowNeighborModeUnspecified:
		return unspecifiedName
	default:
		panic("BUG: invalid show neighbor mode")
	}
}

func (e ShowNeighborSelectorEntry) hasQualifiers() bool {
	if e.LocalAddress.IsValid() {
		return true
	}
	if e.HasLocalAS {
		return true
	}
	if e.HasPeerAS {
		return true
	}
	if e.RouterID.IsValid() {
		return true
	}
	return e.FamilyAllowed != ""
}

func (q *ShowNeighborQuery) hasNarrowingSelector() bool {
	if q == nil {
		return false
	}
	if len(q.Selectors) == 0 {
		return false
	}
	for _, entry := range q.Selectors {
		if entry.Wildcard {
			if !entry.hasQualifiers() {
				return false
			}
		}
	}
	return true
}

func (p *ShowNeighborPeer) effectiveLocalAddress() netip.Addr {
	if p.ConfiguredLocalAddress.IsValid() {
		return p.ConfiguredLocalAddress
	}
	return p.LocalAddress
}

// ShowNeighborCommand returns the fixed daemon command path for query. Only a
// single exact IP selector narrows the path; every other query reads `*` and
// applies selector qualifiers to the authorized rows. No raw script input or
// pipe syntax is ever interpolated.
func ShowNeighborCommand(query *ShowNeighborQuery) string {
	if query == nil {
		return showNeighborAllCommand
	}
	if len(query.Selectors) == 1 {
		sel := query.Selectors[0]
		if !sel.Wildcard {
			if sel.Address.IsValid() {
				var tb textbuf.Buffer
				return tb.Str("show bgp peer ").Addr(sel.Address).Str(" detail | session-facts").String()
			}
		}
	}
	return showNeighborAllCommand
}

// parseShowNeighbor parses legacy `show neighbor ...` and API 6
// `peer [<selector>] show ...` from a whitespace-collapsed line BEFORE
// v4ControlSpelling runs, so API 4 and API 6 keep their own semantics.
func parseShowNeighbor(collapsed string) (ShowNeighborQuery, bool, error) {
	fields := strings.Fields(collapsed)
	if len(fields) < 2 {
		return ShowNeighborQuery{}, false, nil
	}
	if strings.EqualFold(fields[0], showWord) {
		if strings.EqualFold(fields[1], neighborWord) {
			query, err := parseShowNeighborV4(fields[2:])
			return query, true, err
		}
		return ShowNeighborQuery{}, false, nil
	}
	if strings.EqualFold(fields[0], peerWord) {
		return parseShowNeighborV6(collapsed, fields)
	}
	return ShowNeighborQuery{}, false, nil
}

// parseShowNeighborV4 parses `show neighbor [<address>] [summary|extensive|configuration] [json]`.
func parseShowNeighborV4(rest []string) (ShowNeighborQuery, error) {
	query := ShowNeighborQuery{API6: false}
	opts := rest
	if len(rest) > 0 {
		if !isV4ShowOption(rest[0]) {
			addr, err := netip.ParseAddr(rest[0])
			if err != nil {
				var tb textbuf.Buffer
				return ShowNeighborQuery{}, errors.Join(errInvalidShowNeighbor,
					errors.New(tb.Str("expected IP address or show option, got ").Str(strconv.Quote(rest[0])).String()))
			}
			query.Selectors = []ShowNeighborSelectorEntry{{Address: addr}}
			opts = rest[1:]
		}
	}

	var hasSummary, hasExtensive, hasConfiguration, hasJSON bool
	for _, tok := range opts {
		switch strings.ToLower(tok) {
		case showModeSummary:
			hasSummary = true
		case showModeExtensive:
			hasExtensive = true
		case showModeConfiguration:
			hasConfiguration = true
		case showOptJSON:
			hasJSON = true
		default:
			var tb textbuf.Buffer
			return ShowNeighborQuery{}, errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("unknown show neighbor option ").Str(strconv.Quote(tok)).String()))
		}
	}

	query.Mode = resolveShowMode(hasSummary, hasExtensive, hasConfiguration)
	query.JSON = hasJSON
	if query.Mode == ShowNeighborModeNone {
		if !hasJSON {
			query.UsageOnly = true
		}
	}
	return query, nil
}

func isV4ShowOption(word string) bool {
	switch strings.ToLower(word) {
	case showModeSummary, showModeExtensive, showModeConfiguration, showOptJSON:
		return true
	default:
		return false
	}
}

// parseShowNeighborV6 parses `peer [<selector>] show [summary|extensive|configuration] [json|text]`.
func parseShowNeighborV6(collapsed string, fields []string) (ShowNeighborQuery, bool, error) {
	if strings.EqualFold(fields[1], showWord) {
		query, err := parseShowNeighborV6Options(nil, fields[2:])
		return query, true, err
	}
	if nonShowPeerVerbs[strings.ToLower(fields[1])] {
		return ShowNeighborQuery{}, false, nil
	}

	if strings.HasPrefix(fields[1], "[") {
		return parseShowNeighborV6Bracket(collapsed, fields)
	}

	// Single selector form: peer <target> [qualifiers...] show [options...]
	showIdx := findV6ShowIndex(fields)
	if showIdx < 0 {
		return ShowNeighborQuery{}, false, nil
	}
	entry, err := parseShowNeighborSelectorEntry(fields[1:showIdx])
	if err != nil {
		return ShowNeighborQuery{}, true, err
	}
	query, err := parseShowNeighborV6Options([]ShowNeighborSelectorEntry{entry}, fields[showIdx+1:])
	return query, true, err
}

func parseShowNeighborV6Bracket(collapsed string, fields []string) (ShowNeighborQuery, bool, error) {
	open := strings.Index(collapsed, "[")
	closing := strings.Index(collapsed[open:], "]")
	if closing < 0 {
		if containsWordFold(fields[1:], showWord) {
			return ShowNeighborQuery{}, true, errors.Join(errInvalidShowNeighbor, errors.New("unclosed '[' in peer selector"))
		}
		return ShowNeighborQuery{}, false, nil
	}
	inside := collapsed[open+1 : open+closing]
	after := strings.Fields(strings.TrimSpace(collapsed[open+closing+1:]))
	if len(after) == 0 {
		return ShowNeighborQuery{}, false, nil
	}
	if !strings.EqualFold(after[0], showWord) {
		return ShowNeighborQuery{}, false, nil
	}
	entries, err := parseShowNeighborBracketEntries(inside)
	if err != nil {
		return ShowNeighborQuery{}, true, err
	}
	query, err := parseShowNeighborV6Options(entries, after[1:])
	return query, true, err
}

// findV6ShowIndex locates the `show` keyword after a non-bracket `peer <sel>`
// selector, returning -1 when the line belongs to another peer verb (e.g.
// `peer * announce watchdog show`).
func findV6ShowIndex(fields []string) int {
	i := 2
	for i < len(fields) {
		lower := strings.ToLower(fields[i])
		if lower == showWord {
			return i
		}
		if nonShowPeerVerbs[lower] {
			return -1
		}
		if bridgeSelectorKeys[lower] {
			if i+1 >= len(fields) {
				return -1
			}
			if strings.EqualFold(fields[i+1], showWord) {
				// Missing qualifier value immediately before `show`: report as
				// malformed selector rather than falling through.
				return i + 1
			}
			i += 2
			continue
		}
		// Unknown token before a possible `show`: claim the line only if `show`
		// follows before any non-show peer verb.
		for j := i + 1; j < len(fields); j++ {
			next := strings.ToLower(fields[j])
			if next == showWord {
				return j
			}
			if nonShowPeerVerbs[next] {
				return -1
			}
		}
		return -1
	}
	return -1
}

func containsWordFold(words []string, target string) bool {
	for _, w := range words {
		if strings.EqualFold(w, target) {
			return true
		}
	}
	return false
}

func parseShowNeighborBracketEntries(inside string) ([]ShowNeighborSelectorEntry, error) {
	if strings.TrimSpace(inside) == "" {
		return nil, errors.Join(errInvalidShowNeighbor, errors.New("empty peer selector in brackets"))
	}
	var entries []ShowNeighborSelectorEntry
	for raw := range strings.SplitSeq(inside, ",") {
		words := strings.Fields(raw)
		if len(words) == 0 {
			return nil, errors.Join(errInvalidShowNeighbor, errors.New("empty entry in bracket peer selector"))
		}
		entry, err := parseShowNeighborSelectorEntry(words)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	return entries, nil
}

func parseShowNeighborSelectorEntry(words []string) (ShowNeighborSelectorEntry, error) {
	if len(words) == 0 {
		return ShowNeighborSelectorEntry{}, errors.Join(errInvalidShowNeighbor, errors.New("missing peer selector"))
	}
	var entry ShowNeighborSelectorEntry
	if words[0] == bridgeEveryPeer {
		entry.Wildcard = true
	} else {
		addr, err := netip.ParseAddr(words[0])
		if err != nil {
			var tb textbuf.Buffer
			return ShowNeighborSelectorEntry{}, errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("invalid peer address ").Str(strconv.Quote(words[0])).String()))
		}
		entry.Address = addr
	}

	for i := 1; i < len(words); i += 2 {
		key := strings.ToLower(words[i])
		if !bridgeSelectorKeys[key] {
			var tb textbuf.Buffer
			return ShowNeighborSelectorEntry{}, errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("unknown peer selector qualifier ").Str(strconv.Quote(words[i])).String()))
		}
		if i+1 >= len(words) {
			var tb textbuf.Buffer
			return ShowNeighborSelectorEntry{}, errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("missing value for peer selector qualifier ").Str(strconv.Quote(words[i])).String()))
		}
		if err := applyShowNeighborQualifier(&entry, key, words[i+1]); err != nil {
			return ShowNeighborSelectorEntry{}, err
		}
	}
	return entry, nil
}

func applyShowNeighborQualifier(entry *ShowNeighborSelectorEntry, key, val string) error {
	switch key {
	case exabgpKeywordLocalIP, zeKeywordLocalAddress:
		addr, err := netip.ParseAddr(val)
		if err != nil {
			var tb textbuf.Buffer
			return errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("invalid ").Str(key).Str(" value ").Str(strconv.Quote(val)).String()))
		}
		entry.LocalAddress = addr
	case zeKeywordLocalAS:
		parsed, err := strconv.ParseUint(val, 10, 32)
		if err != nil {
			var tb textbuf.Buffer
			return errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("invalid local-as value ").Str(strconv.Quote(val)).String()))
		}
		entry.HasLocalAS = true
		entry.LocalAS = uint32(parsed)
	case exabgpKeywordPeerAS:
		parsed, err := strconv.ParseUint(val, 10, 32)
		if err != nil {
			var tb textbuf.Buffer
			return errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("invalid peer-as value ").Str(strconv.Quote(val)).String()))
		}
		entry.HasPeerAS = true
		entry.PeerAS = uint32(parsed)
	case zeKeywordRouterID:
		addr, err := netip.ParseAddr(val)
		if err != nil {
			var tb textbuf.Buffer
			return errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("invalid router-id value ").Str(strconv.Quote(val)).String()))
		}
		if !addr.Is4() {
			var tb textbuf.Buffer
			return errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("router-id must be IPv4, got ").Str(strconv.Quote(val)).String()))
		}
		entry.RouterID = addr
	case bridgeFamilyAllowed:
		if val == "" {
			return errors.Join(errInvalidShowNeighbor, errors.New("empty family-allowed value"))
		}
		entry.FamilyAllowed = val
	default:
		var tb textbuf.Buffer
		return errors.Join(errInvalidShowNeighbor,
			errors.New(tb.Str("unknown peer selector qualifier ").Str(strconv.Quote(key)).String()))
	}
	return nil
}

func parseShowNeighborV6Options(selectors []ShowNeighborSelectorEntry, opts []string) (ShowNeighborQuery, error) {
	var hasSummary, hasExtensive, hasConfiguration bool
	for _, tok := range opts {
		switch strings.ToLower(tok) {
		case showModeSummary:
			hasSummary = true
		case showModeExtensive:
			hasExtensive = true
		case showModeConfiguration:
			hasConfiguration = true
		case showOptJSON, showOptText:
			// API 6 always answers in JSON; `json` and `text` are accepted and
			// do not alter the format.
		default:
			var tb textbuf.Buffer
			return ShowNeighborQuery{}, errors.Join(errInvalidShowNeighbor,
				errors.New(tb.Str("unknown peer show option ").Str(strconv.Quote(tok)).String()))
		}
	}
	return ShowNeighborQuery{
		API6:      true,
		Selectors: selectors,
		Mode:      resolveShowMode(hasSummary, hasExtensive, hasConfiguration),
		JSON:      true,
	}, nil
}

func resolveShowMode(hasSummary, hasExtensive, hasConfiguration bool) ShowNeighborMode {
	if hasSummary {
		return ShowNeighborModeSummary
	}
	if hasExtensive {
		return ShowNeighborModeExtensive
	}
	if hasConfiguration {
		return ShowNeighborModeConfiguration
	}
	return ShowNeighborModeNone
}

// ParseShowNeighborPeers decodes the JSON response of `show bgp peer <sel>
// detail | session-facts` into typed ShowNeighborPeer rows. Errors never echo
// raw reply bytes.
func ParseShowNeighborPeers(raw []byte) ([]ShowNeighborPeer, error) {
	var encoded string
	if json.Unmarshal(raw, &encoded) == nil {
		raw = []byte(encoded)
	}
	var envelope struct {
		Peers *[]showNeighborPeerDTO `json:"peers"`
	}
	if err := json.Unmarshal(raw, &envelope); err != nil {
		return nil, errShowNeighborDetail
	}
	if envelope.Peers == nil {
		return nil, errShowNeighborDetail
	}

	dtos := *envelope.Peers
	peers := make([]ShowNeighborPeer, 0, len(dtos))
	for i := range dtos {
		peer, err := decodeShowNeighborPeer(&dtos[i])
		if err != nil {
			return nil, err
		}
		peers = append(peers, peer)
	}
	return peers, nil
}

func decodeShowNeighborPeer(dto *showNeighborPeerDTO) (ShowNeighborPeer, error) {
	addr, err := netip.ParseAddr(dto.Address)
	if err != nil {
		return ShowNeighborPeer{}, errShowNeighborDetail
	}
	configuredPort := dto.ConfiguredPort
	if configuredPort == 0 {
		configuredPort = dto.RemotePort
	}
	localHold := dto.HoldTime
	if dto.LocalHoldTime != nil {
		localHold = *dto.LocalHoldTime
	}

	peer := ShowNeighborPeer{
		Address:            addr,
		ConfiguredPort:     configuredPort,
		RemotePort:         dto.RemotePort,
		CanonicalPath:      dto.CanonicalPath,
		Name:               dto.Name,
		Group:              dto.Group,
		Live:               dto.Live,
		PeerState:          dto.PeerState,
		StateReason:        dto.StateReason,
		ReasonDetail:       dto.ReasonDetail,
		UptimeSeconds:      dto.UptimeSeconds,
		DowntimeSeconds:    dto.DowntimeSeconds,
		HasEstablished:     dto.HasEstablished,
		Passive:            dto.Passive,
		TTL:                dto.TTL,
		GTSMMinTTL:         dto.GTSMMinTTL,
		LocalHoldTime:      localHold,
		NegotiatedHoldTime: dto.NegotiatedHoldTime,
		RemoteOpenReceived: dto.RemoteOpenReceived,
		ConfiguredFamilies: dto.ConfiguredFamilies,
		RemoteFamilies:     dto.RemoteFamilies,
		NegotiatedFamilies: dto.NegotiatedFamilies,
	}

	if err := decodeShowNeighborIdentities(&peer, dto); err != nil {
		return ShowNeighborPeer{}, err
	}
	if dto.Live {
		state, ok := fsmstate.FromText(dto.State)
		if !ok {
			return ShowNeighborPeer{}, errShowNeighborDetail
		}
		peer.FSM = state
	}
	if dto.RemoteHoldTime != nil {
		peer.HasRemoteHoldTime = true
		peer.RemoteHoldTime = *dto.RemoteHoldTime
	}
	decodeShowNeighborCapabilities(&peer, dto)
	decodeShowNeighborCounters(&peer, dto)
	return peer, nil
}

func decodeShowNeighborIdentities(peer *ShowNeighborPeer, dto *showNeighborPeerDTO) error {
	if dto.LocalAddress != "" {
		localAddr, err := netip.ParseAddr(dto.LocalAddress)
		if err != nil {
			return errShowNeighborDetail
		}
		peer.LocalAddress = localAddr
	}
	if dto.ConfiguredLocalAddress != "" {
		cfgAddr, err := netip.ParseAddr(dto.ConfiguredLocalAddress)
		if err != nil {
			return errShowNeighborDetail
		}
		peer.ConfiguredLocalAddress = cfgAddr
	}
	if dto.LocalAS != nil {
		peer.HasLocalAS = true
		peer.LocalAS = *dto.LocalAS
	}
	if dto.PeerAS != nil {
		peer.HasPeerAS = true
		peer.PeerAS = *dto.PeerAS
	} else if dto.RemoteAS != nil {
		peer.HasPeerAS = true
		peer.PeerAS = *dto.RemoteAS
	}
	if dto.RouterID != "" {
		rid, err := netip.ParseAddr(dto.RouterID)
		if err != nil {
			return errShowNeighborDetail
		}
		peer.RouterID = rid
	}
	if dto.RemoteRouterID != "" {
		rrid, err := netip.ParseAddr(dto.RemoteRouterID)
		if err != nil {
			return errShowNeighborDetail
		}
		peer.RemoteRouterID = rrid
	}
	return nil
}

func decodeShowNeighborCapabilities(peer *ShowNeighborPeer, dto *showNeighborPeerDTO) {
	if dto.LocalCapabilities != nil {
		peer.LocalCapabilities = decodeCapOffer(dto.LocalCapabilities)
	}
	if dto.RemoteCapabilities != nil {
		peer.RemoteCapabilities = decodeCapOffer(dto.RemoteCapabilities)
	}
	if dto.NegotiatedCapabilities != nil {
		peer.NegotiationComplete = dto.NegotiatedCapabilities.Complete
		peer.NegotiatedCapabilities = ShowNeighborCapabilityOffer{
			AS4:                 dto.NegotiatedCapabilities.AS4,
			RouteRefresh:        dto.NegotiatedCapabilities.RouteRefresh,
			EnhancedRR:          dto.NegotiatedCapabilities.EnhancedRR,
			ExtendedMessage:     dto.NegotiatedCapabilities.ExtendedMessage,
			GracefulRestart:     dto.NegotiatedCapabilities.GracefulRestart,
			GracefulRestartTime: dto.NegotiatedCapabilities.GracefulRestartTime,
		}
	} else if dto.Capabilities != nil {
		peer.NegotiationComplete = dto.Capabilities.NegotiationComplete
		peer.NegotiatedCapabilities = ShowNeighborCapabilityOffer{
			AS4:             dto.Capabilities.ASN4,
			RouteRefresh:    dto.Capabilities.RouteRefresh,
			EnhancedRR:      dto.Capabilities.EnhancedRR,
			ExtendedMessage: dto.Capabilities.ExtendedMessage,
		}
		if dto.Capabilities.GracefulRestart != nil {
			peer.NegotiatedCapabilities.GracefulRestart = true
			peer.NegotiatedCapabilities.GracefulRestartTime = dto.Capabilities.GracefulRestart.RestartTime
		}
	}
	if len(peer.NegotiatedFamilies) == 0 {
		if dto.Capabilities != nil {
			peer.NegotiatedFamilies = dto.Capabilities.Families
		}
	}
	if dto.AddPath != nil {
		peer.ConfiguredAddPath = decodeAddPathMap(dto.AddPath.Configured)
		peer.RemoteAddPath = decodeAddPathMap(dto.AddPath.Remote)
		peer.NegotiatedAddPath = decodeAddPathMap(dto.AddPath.Negotiated)
	}
}

func decodeCapOffer(src *showNeighborCapOfferDTO) ShowNeighborCapabilityOffer {
	return ShowNeighborCapabilityOffer{
		AS4:                 src.AS4,
		RouteRefresh:        src.RouteRefresh,
		EnhancedRR:          src.EnhancedRR,
		ExtendedMessage:     src.ExtendedMessage,
		GracefulRestart:     src.GracefulRestart,
		GracefulRestartTime: src.GracefulRestartTime,
	}
}

func decodeAddPathMap(src map[string]showNeighborAddPathDirDTO) map[string]ShowNeighborAddPathDirs {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]ShowNeighborAddPathDirs, len(src))
	for fam, dirs := range src {
		out[fam] = ShowNeighborAddPathDirs(dirs)
	}
	return out
}

func decodeShowNeighborCounters(peer *ShowNeighborPeer, dto *showNeighborPeerDTO) {
	if dto.SessionMessages != nil {
		peer.MessagesReceived = ShowNeighborMessages{
			Open:         dto.SessionMessages.Received.Open,
			Notification: dto.SessionMessages.Received.Notification,
			Keepalive:    dto.SessionMessages.Received.Keepalive,
			Update:       dto.SessionMessages.Received.Update,
			Refresh:      dto.SessionMessages.Received.Refresh,
			Total:        dto.SessionMessages.Received.Total,
		}
		peer.MessagesSent = ShowNeighborMessages{
			Open:         dto.SessionMessages.Sent.Open,
			Notification: dto.SessionMessages.Sent.Notification,
			Keepalive:    dto.SessionMessages.Sent.Keepalive,
			Update:       dto.SessionMessages.Sent.Update,
			Refresh:      dto.SessionMessages.Sent.Refresh,
			Total:        dto.SessionMessages.Sent.Total,
		}
	} else if dto.Messages != nil {
		peer.MessagesReceived = ShowNeighborMessages{
			Open:         dto.Messages.Received.Opens,
			Notification: dto.Messages.Received.Notifications,
			Keepalive:    dto.Messages.Received.Keepalives,
			Update:       dto.Messages.Received.Updates,
			Refresh:      dto.Messages.Received.RouteRefresh,
			Total:        dto.Messages.Received.Total,
		}
		peer.MessagesSent = ShowNeighborMessages{
			Open:         dto.Messages.Sent.Opens,
			Notification: dto.Messages.Sent.Notifications,
			Keepalive:    dto.Messages.Sent.Keepalives,
			Update:       dto.Messages.Sent.Updates,
			Refresh:      dto.Messages.Sent.RouteRefresh,
			Total:        dto.Messages.Sent.Total,
		}
	}
	if dto.SessionPrefixes != nil {
		peer.Prefixes = ShowNeighborPrefixes{
			Received:  dto.SessionPrefixes.Received,
			Withdrawn: dto.SessionPrefixes.Withdrawn,
		}
	}
}

// filterShowNeighborPeers applies query's selector entries to peers, preserving
// the producer's deterministic order and deduplicating by peer identity.
func filterShowNeighborPeers(query *ShowNeighborQuery, peers []ShowNeighborPeer) []ShowNeighborPeer {
	if query == nil {
		return peers
	}
	if len(query.Selectors) == 0 {
		return peers
	}
	matched := make([]ShowNeighborPeer, 0, len(peers))
	for i := range peers {
		if peerMatchesAnyShowSelector(&peers[i], query.Selectors) {
			matched = append(matched, peers[i])
		}
	}
	return matched
}

func peerMatchesAnyShowSelector(peer *ShowNeighborPeer, selectors []ShowNeighborSelectorEntry) bool {
	for _, sel := range selectors {
		if peerMatchesShowSelector(peer, sel) {
			return true
		}
	}
	return false
}

func peerMatchesShowSelector(peer *ShowNeighborPeer, sel ShowNeighborSelectorEntry) bool {
	if !sel.Wildcard {
		if peer.Address != sel.Address {
			return false
		}
	}
	if sel.LocalAddress.IsValid() {
		if peer.effectiveLocalAddress() != sel.LocalAddress {
			return false
		}
	}
	if sel.HasLocalAS {
		if !peer.HasLocalAS {
			return false
		}
		if peer.LocalAS != sel.LocalAS {
			return false
		}
	}
	if sel.HasPeerAS {
		if !peer.HasPeerAS {
			return false
		}
		if peer.PeerAS != sel.PeerAS {
			return false
		}
	}
	if sel.RouterID.IsValid() {
		if peer.RouterID != sel.RouterID {
			return false
		}
	}
	if sel.FamilyAllowed != "" {
		if !strings.EqualFold(sel.FamilyAllowed, showFamilyInOpen) {
			return false
		}
	}
	return true
}
