// Design: docs/architecture/core-design.md — text event parsing for route server
// Overview: server.go — route server plugin orchestration

package rs

import (
	"errors"
	"strconv"
	"strings"

	"github.com/ze-software/ze/internal/component/bgp/textparse"
	"github.com/ze-software/ze/internal/core/bgp/asn"
	"github.com/ze-software/ze/internal/core/family"
	"github.com/ze-software/ze/internal/core/textbuf"
)

var (
	errInvalidTextEventMissingPeerPrefix    = errors.New("invalid text event: missing peer prefix")
	errInvalidTextEventMissingPeerAddress   = errors.New("invalid text event: missing peer address")
	errInvalidTextEventMissingRemoteKeyword = errors.New("invalid text event: missing remote keyword")
	errInvalidTextEventMissingAsKeyword     = errors.New("invalid text event: missing as keyword")
	errInvalidTextEventMissingAsValue       = errors.New("invalid text event: missing as value")
	errInvalidTextEventMissingDispatchToken = errors.New("invalid text event: missing dispatch token")
	errInvalidTextEventMissingEventType     = errors.New("invalid text event: missing event type")
)

// Event represents a parsed BGP event (from text format).
// Fields are extracted by parseTextState, parseTextOpen, parseTextRefresh.
type Event struct {
	Type             string // Event type: "update", "state", "open", "refresh"
	MsgID            uint64 // Message ID (for cache-forward)
	PeerAddr         string // Peer address
	PeerName         string // Configured peer name
	PeerASN          uint32 // Peer ASN
	State            string // State for state events ("up", "down", "connected")
	Reason           string // State reason: why a session went down, or rpc.ReasonAttached on an attached up
	InitialReplay    uint64 // Captured peer-up session receipt; zero grants no readiness.
	UpdateSendDenied bool   // This recipient may receive input without sending UPDATEs to the peer.
	RSClient         bool   // Session has session rs-client true (RFC 7947).
	// SessionGeneration is, on a down, the session the down ended; the
	// departure names it as recovery-generation. Zero on every other event.
	SessionGeneration  uint64
	PeerOwner          uint64
	ConnectionID       uint64
	DestinationSession uint64
	Open               *OpenInfo   // OPEN: decoded open data
	AFI                family.AFI  // Refresh: AFI
	SAFI               family.SAFI // Refresh: SAFI
}

// parseEventPhysicalFields validates all reserved lifecycle identity fields.
// These event forms carry no route attributes. A repeated or malformed field
// refuses the entire lifecycle rather than partially mutating an actor.
func parseEventPhysicalFields(text string, event *Event) bool {
	scanner := textparse.NewScanner(text)
	var ownerSeen, connectionSeen, destinationSeen bool
	for !scanner.Done() {
		token, ok := scanner.Next()
		if !ok {
			break
		}
		switch token {
		case tokenPeerOwner, tokenConnectionID, tokenDestinationSession:
			value, ok := scanner.Next()
			if !ok {
				return false
			}
			identity, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return false
			}
			switch token {
			case tokenPeerOwner:
				if ownerSeen {
					return false
				}
				ownerSeen = true
				event.PeerOwner = identity
			case tokenConnectionID:
				if connectionSeen {
					return false
				}
				connectionSeen = true
				event.ConnectionID = identity
			case tokenDestinationSession:
				if destinationSeen {
					return false
				}
				destinationSeen = true
				event.DestinationSession = identity
			}
		}
	}
	return true
}

// FamilyOperation represents a single add or del operation for a family.
// Text format: "nlri <family> add <prefix>..." or "nlri <family> del <prefix>...".
type FamilyOperation struct {
	PathID  uint32
	AddPath bool
	Action  string // "add" or "del"
	NLRIs   []any  // Prefix strings from text parsing
}

// OpenInfo contains OPEN message details.
type OpenInfo struct {
	ASN          uint32
	RouterID     string
	HoldTime     uint16
	Capabilities []CapabilityInfo
}

// capabilityPresent returns true if any capability in the list has the given code.
func capabilityPresent(caps []CapabilityInfo, code int) bool {
	for _, c := range caps {
		if c.Code == code {
			return true
		}
	}
	return false
}

// CapabilityInfo represents a single capability from the OPEN message.
type CapabilityInfo struct {
	Code  int
	Name  string
	Value string
}

// buildNLRIEntries splits collected tokens into individual NLRI strings.
// Accepts two formats:
//   - Comma: "prefix 10.0.0.0/24,10.0.1.0/24" — type keyword + comma-separated values.
//   - Keyword boundary: "prefix 10.0.0.0/24 prefix 10.0.1.0/24" — repeated type keyword.
func buildNLRIEntries(tokens []string) []any {
	if len(tokens) == 0 {
		return nil
	}

	// Check for comma in any token.
	for i, tok := range tokens {
		if !strings.Contains(tok, ",") {
			continue
		}
		// Prefix = all tokens before the comma token (e.g., "prefix").
		typePrefix := textbuf.Join(tokens[:i], " ")
		var nlris []any
		for part := range strings.SplitSeq(tok, ",") {
			part = strings.TrimSpace(part)
			if part != "" {
				if typePrefix == "" {
					nlris = append(nlris, part)
				} else {
					nlris = append(nlris, typePrefix+" "+part)
				}
			}
		}
		return nlris
	}

	// No commas — check for keyword boundary (repeated type keywords).
	if textparse.NLRITypeKeywords[tokens[0]] {
		var nlris []any
		var current []string
		for _, tok := range tokens {
			if tok == tokens[0] && len(current) > 0 {
				nlris = append(nlris, textbuf.Join(current, " "))
				current = nil
			}
			current = append(current, tok)
		}
		if len(current) > 0 {
			nlris = append(nlris, textbuf.Join(current, " "))
		}
		return nlris
	}

	// Single complex NLRI: join all tokens.
	return []any{textbuf.Join(tokens, " ")}
}

// quickParseTextEvent extracts event type, message ID, peer address, and raw text
// from a text-format event line. Returns the full text as payload for deferred parsing.
//
// Uniform header: "peer <addr> remote as <n> ..."
// State:   "peer <addr> remote as <n> state <state>"       → dispatch="state"
// Message: "peer <addr> remote as <n> <dir> <type> <id>"   → dispatch=<type>.
func quickParseTextEvent(text string) (string, uint64, string, string, error) {
	text = strings.TrimRight(text, "\n")
	s := textparse.NewScanner(text)

	// peer
	if tok, ok := s.Next(); !ok || tok != "peer" {
		return "", 0, "", "", errInvalidTextEventMissingPeerPrefix
	}
	// <addr>
	peerAddr, ok := s.Next()
	if !ok {
		return "", 0, "", "", errInvalidTextEventMissingPeerAddress
	}
	// remote as <n>
	if tok, ok := s.Next(); !ok || tok != tokenRemote {
		return "", 0, "", "", errInvalidTextEventMissingRemoteKeyword
	}
	if tok, ok := s.Next(); !ok || tok != tokenAS {
		return "", 0, "", "", errInvalidTextEventMissingAsKeyword
	}
	// <n> (ASN value — consumed but not returned; available from payload)
	if _, ok := s.Next(); !ok {
		return "", 0, "", "", errInvalidTextEventMissingAsValue
	}

	// Next token: either "state" or <direction>
	dispatchTok, ok := s.Next()
	if !ok {
		return "", 0, "", "", errInvalidTextEventMissingDispatchToken
	}
	if dispatchTok == eventState {
		return eventState, 0, peerAddr, text, nil
	}

	// Message events: <direction> was consumed as dispatchTok, next is <type> <id>
	eventType, ok := s.Next()
	if !ok {
		return "", 0, "", "", errInvalidTextEventMissingEventType
	}
	idStr, ok := s.Next()
	if !ok {
		return eventType, 0, peerAddr, text, nil
	}
	id, err := strconv.ParseUint(idStr, 10, 64)
	if err != nil {
		return eventType, 0, peerAddr, text, nil //nolint:nilerr // Non-numeric ID is valid for some event types
	}

	return eventType, id, peerAddr, text, nil
}

// parseTextUpdateFamilies extracts family names from a text UPDATE event.
// Scans for "nlri" keyword followed by an afi/safi token (the family).
// Unregistered family names are dropped -- the engine only forwards for
// families the registry knows about.
func parseTextUpdateFamilies(text string) map[family.Family]bool {
	s := textparse.NewScanner(text)
	families := make(map[family.Family]bool)
	for !s.Done() {
		tok, ok := s.Next()
		if !ok {
			break
		}
		switch tok {
		case textparse.KWNLRIError:
			consumeTextNLRIError(&s)
		case textparse.KWNLRI:
			if famStr, ok := s.Next(); ok {
				if fam, ok := family.LookupFamily(famStr); ok {
					families[fam] = true
				}
			}
		}
	}
	return families
}

// consumeTextNLRIError consumes the positional fields of an <nlri-error>
// section after its leading "nlri-error" keyword:
//
//	<family> <action> <reason-token> "raw" <hex>
//
// It stops before any unexpected top-level keyword so a truncated error
// section cannot swallow a following <nlri-section>.
func consumeTextNLRIError(s *textparse.Scanner) {
	for range 3 {
		next, ok := s.Peek()
		if !ok {
			return
		}
		if textparse.IsTopLevelKeyword(next) {
			return
		}
		s.Next()
	}
	next, ok := s.Peek()
	if !ok {
		return
	}
	if next != textparse.KWRaw {
		return
	}
	s.Next() // consume "raw"
	next, ok = s.Peek()
	if !ok {
		return
	}
	if textparse.IsTopLevelKeyword(next) {
		return
	}
	s.Next() // consume <hex>
}

// parseTextNLRIOps extracts family operations (add/del + NLRIs) from a text UPDATE.
// Used by processForward to populate the withdrawal map.
//
// Format: "peer <addr> remote as <n> <dir> update <id> <attrs> ([next <nh>] nlri <fam> add|del <nlris> | [next <nh>] nlri-error <fam> add|del <reason> raw <hex>) ..."
//
// Key-dispatch loop processes keywords sequentially, resolving aliases via textparse.ResolveAlias:
// - Attribute keywords (origin, path, pref, etc.): skip value(s)
// - "nlri": consume family, extract action (add/del) and collect NLRI tokens until next keyword.
// - "nlri-error": consume family, action, reason-token, "raw", and hex without misparsing as prefixes.
func parseTextNLRIOps(text string) map[string][]FamilyOperation {
	result := make(map[string][]FamilyOperation)
	s := textparse.NewScanner(strings.TrimRight(text, "\n"))

	// Skip header: peer <addr> remote as <n> <dir> update <id>
	for i := 0; i < 8 && !s.Done(); i++ {
		s.Next()
	}

	// Key-dispatch loop — resolve aliases so both short (API) and long (config) forms work.
	for !s.Done() {
		raw, ok := s.Next()
		if !ok {
			break
		}
		tok := textparse.ResolveAlias(raw)

		switch tok {
		case textparse.KWSourcePolicyEpoch, textparse.KWSourceReceipt, textparse.KWPeerOwner, textparse.KWConnectionID:
			s.Next() // Provenance was parsed before worker dispatch.
		case textparse.KWNextHop:
			s.Next() // consume the address

		case textparse.KWNLRIError:
			consumeTextNLRIError(&s)

		case textparse.KWNLRI:
			// Family: nlri <family> add|del
			fam, ok := s.Next()
			if !ok || !strings.Contains(fam, "/") {
				continue
			}

			var pathID uint64
			var addPath bool
			// Optional path-id modifier
			next, ok := s.Peek()
			if !ok {
				continue
			}
			if textparse.ResolveAlias(next) == textparse.KWPathInformation {
				s.Next() // consume "info"/"path-information"
				idToken, _ := s.Next()
				var err error
				pathID, err = strconv.ParseUint(idToken, 10, 32)
				if err != nil {
					return nil
				}
				addPath = true
				if _, ok = s.Peek(); !ok {
					continue
				}
			}

			// Action: add or del
			action, ok := s.Next()
			if !ok || (action != actionAdd && action != actionDel) {
				continue
			}

			// Collect NLRI tokens until next top-level keyword or end.
			var nlriTokens []string
			for !s.Done() {
				next, ok := s.Peek()
				if !ok {
					break
				}
				if textparse.IsTopLevelKeyword(next) {
					break
				}
				tok, _ := s.Next()
				nlriTokens = append(nlriTokens, tok)
			}

			// Build NLRI entries (handles comma and keyword-boundary formats).
			nlris := buildNLRIEntries(nlriTokens)

			if len(nlris) > 0 {
				result[fam] = append(result[fam],
					FamilyOperation{Action: action, NLRIs: nlris, PathID: uint32(pathID), AddPath: addPath})
			}

		// Attribute keywords: consume their values.
		// Scalar attributes (one value token).
		case textparse.KWOrigin, textparse.KWMED, textparse.KWLocalPreference,
			textparse.KWAggregator, textparse.KWOriginatorID, textparse.KWAIGP:
			s.Next()
		// Comma-list attributes (one comma-separated value token).
		case textparse.KWASPath, textparse.KWCommunity, textparse.KWLargeCommunity,
			textparse.KWExtendedCommunity, textparse.KWClusterList:
			s.Next()
		case textparse.KWAtomicAggregate:
			// flag, no value
		}
	}

	return result
}

// parseTextOpen extracts OPEN event data from text format.
// Format: "peer <addr> remote as <n> <dir> open <id> asn <n> router-id <ip> hold-time <t> cap <code> <name> [<value>]...".
// The header's `remote as` is the peer's AS, `unknown` before a dynamic peer's
// AS is negotiated. `asn` is the OPEN's own My Autonomous System (Open.ASN):
// the sender's, which on the received OPENs bgp-rs subscribes to is the peer's,
// so it also sets PeerASN when the header could not.
func parseTextOpen(text string) *Event {
	s := textparse.NewScanner(strings.TrimRight(text, "\n"))

	// peer <addr>
	s.Next()
	addr, ok := s.Next()
	if !ok {
		return nil
	}

	event := &Event{
		Type:     eventOpen,
		PeerAddr: addr,
		Open:     &OpenInfo{},
	}

	// remote as <n>
	s.Next() // "remote"
	s.Next() // "as"
	if asnStr, ok := s.Next(); ok {
		// asn.Parse reads every RFC 5396 spelling, as every AS number in Ze is read.
		if n, err := asn.Parse(asnStr); err == nil {
			event.PeerASN = n
		}
	}

	// <dir> open <id>
	s.Next() // direction
	s.Next() // "open"
	s.Next() // message ID

	// Keyword loop for remaining body
	for !s.Done() {
		tok, ok := s.Next()
		if !ok {
			break
		}
		switch tok {
		case tokenOpenASN:
			// bgp-rs subscribes to received OPENs only, so the OPEN's own AS
			// is the peer's, which parseStructuredOpen records the same way.
			if v, ok := s.Next(); ok {
				// asn.Parse reads every RFC 5396 spelling, as every AS number in Ze is read.
				if n, err := asn.Parse(v); err == nil {
					event.Open.ASN = n
					event.PeerASN = n
				}
			}
		case tokenRouterID:
			if v, ok := s.Next(); ok {
				event.Open.RouterID = v
			}
		case tokenHoldTime:
			if v, ok := s.Next(); ok {
				if n, err := strconv.ParseUint(v, 10, 16); err == nil {
					event.Open.HoldTime = uint16(n) //nolint:gosec // bounded by ParseUint bitSize=16
				}
			}
		case tokenCap:
			// cap <code> <name> [<value>]
			codeStr, ok := s.Next()
			if !ok {
				continue
			}
			code, _ := strconv.Atoi(codeStr)
			name, ok := s.Next()
			if !ok {
				continue
			}
			value := ""
			if next, ok := s.Peek(); ok && next != tokenCap && next != tokenRouterID && next != tokenHoldTime && next != tokenPeerOwner && next != tokenConnectionID && next != tokenDestinationSession {
				value, _ = s.Next()
			}
			event.Open.Capabilities = append(event.Open.Capabilities,
				CapabilityInfo{Code: code, Name: name, Value: value})
		}
	}

	if !parseEventPhysicalFields(text, event) {
		return nil
	}
	return event
}

// parseTextState extracts state event data from text format.
// Format: "peer <addr> remote as <n> state <state> [reason <reason>] [initial-replay <receipt>]
// [session-generation <n>]".
func parseTextState(text string) *Event {
	s := textparse.NewScanner(strings.TrimRight(text, "\n"))

	// peer <addr>
	s.Next()
	addr, ok := s.Next()
	if !ok {
		return nil
	}

	event := &Event{
		Type:     eventState,
		PeerAddr: addr,
	}
	updateSendSeen := false
	rsClientSeen := false
	isIBGPSeen := false
	rrClientSeen := false

	// Keyword loop
	for !s.Done() {
		tok, ok := s.Next()
		if !ok {
			break
		}
		switch tok {
		case tokenRemote:
			// remote as <n>
			if as, ok := s.Next(); ok && as == "as" {
				if v, ok := s.Next(); ok {
					// asn.Parse reads every RFC 5396 spelling, as every AS number in Ze is read.
					if n, err := asn.Parse(v); err == nil {
						event.PeerASN = n
					}
				}
			}
		case eventState:
			if v, ok := s.Next(); ok {
				event.State = v
			}
		case "reason":
			if v, ok := s.Next(); ok {
				event.Reason = v
			}
		case tokenUpdateSendDenied, rsClientLeaf, "is-ibgp", "rr-client":
			var seen *bool
			switch tok {
			case tokenUpdateSendDenied:
				seen = &updateSendSeen
			case rsClientLeaf:
				seen = &rsClientSeen
			case "is-ibgp":
				seen = &isIBGPSeen
			case "rr-client":
				seen = &rrClientSeen
			}
			if *seen {
				return nil
			}
			value, ok := s.Next()
			// refuse-by-default: guards routeServer.dispatchText -- nil is the parser's refusal of a state flag missing its boolean value
			if !ok {
				return nil
			}
			flag, err := strconv.ParseBool(value)
			if err != nil {
				return nil
			}
			switch tok {
			case tokenUpdateSendDenied:
				event.UpdateSendDenied = flag
			case rsClientLeaf:
				event.RSClient = flag
			}
			*seen = true
		case "initial-replay":
			value, ok := s.Next()
			if !ok {
				return nil
			}
			token, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return nil
			}
			event.InitialReplay = token
		case "session-generation", tokenPeerOwner:
			value, ok := s.Next()
			// refuse-by-default: guards routeServer.dispatchText -- nil is the parser's refusal of a down whose generation it cannot read, and dispatchText hands handleState no event for it, never a departure with a guessed one
			if !ok {
				return nil
			}
			generation, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return nil
			}
			if tok == tokenPeerOwner {
				event.PeerOwner = generation
			} else {
				event.SessionGeneration = generation
			}
		}
	}

	if !parseEventPhysicalFields(text, event) {
		return nil
	}
	return event
}

// parseTextRefresh extracts refresh event data from text format.
// Format: "peer <addr> remote as <n> <dir> refresh|borr|eorr <id> family <family>".
func parseTextRefresh(text string) *Event {
	s := textparse.NewScanner(strings.TrimRight(text, "\n"))

	// peer <addr>
	s.Next()
	addr, ok := s.Next()
	// refuse-by-default: guards routeServer.dispatchText -- nil refuses a truncated refresh event missing its peer address, so dispatchText never invokes handleRefresh
	if !ok {
		return nil
	}

	// remote as <n>
	s.Next() // "remote"
	s.Next() // "as"
	s.Next() // ASN value

	// <dir> <type> <id>
	s.Next() // direction
	refreshType, ok := s.Next()
	// refuse-by-default: guards routeServer.dispatchText -- nil refuses a truncated refresh event missing its refresh type, so dispatchText never invokes handleRefresh
	if !ok {
		return nil
	}
	s.Next() // message ID

	event := &Event{
		Type:     refreshType,
		PeerAddr: addr,
	}

	// Keyword loop for family
	for !s.Done() {
		tok, ok := s.Next()
		if !ok {
			break
		}
		if tok == tokenFamily {
			if fam, ok := s.Next(); ok {
				if parts := strings.SplitN(fam, "/", 2); len(parts) == 2 {
					if afi, ok := family.LookupAFI(parts[0]); ok {
						event.AFI = afi
					}
					if safi, ok := family.LookupSAFI(parts[1]); ok {
						event.SAFI = safi
					}
				}
			}
			break
		}
	}

	if !parseEventPhysicalFields(text, event) {
		return nil
	}
	return event
}
