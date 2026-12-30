// Design: docs/architecture/plugin/rib-storage-design.md -- RPKI config parsing
// RFC: standards/rfc/short/rfc6811.md -- Section 3, the per-state actions parsed here
// RFC: standards/rfc/short/rfc7999.md -- Section 3.3, the per-session blackhole agreement
// Overview: rpki.go -- plugin entry point using parsed config
package rpki

import (
	"cmp"
	"errors"
	"fmt"
	"net/netip"
	"slices"
	"strconv"

	"github.com/ze-software/ze/internal/component/bgp/blackholecfg"
	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/pki"
	"github.com/ze-software/ze/internal/core/bgp/attribute"
	"github.com/ze-software/ze/internal/core/configorder"
	ni "github.com/ze-software/ze/internal/core/networkinstance"
	"github.com/ze-software/ze/internal/core/policygroup"
)

var errRpkiInvalidBgpConfigJson = errors.New("rpki: invalid BGP config JSON")

// cacheServerConfig holds parsed config for a single RTR cache server.
type cacheServerConfig struct {
	Address         string
	Port            uint16
	Preference      uint8
	SourceAddress   string
	NetworkInstance string
	TrustedNetwork  bool
	TLS             *rtrTLSSettings
}

// ASPA policy actions.
const (
	ASPAPolicyReject  uint8 = 0
	ASPAPolicyLogOnly uint8 = 1
	ASPAPolicyAccept  uint8 = 2

	roleRSClient = "rs-client"
)

// aspaPolicyNames maps a policy action to the config keyword that names it,
// indexed by the action constant.
//
// It is the ONLY place in Ze that spells the three keywords. actionString reads
// it to render `show bgp rpki status`, and aspaActionFromString reads it to
// parse the config, so the word an operator writes and the word the status
// answers cannot drift. The same three words are the `action/invalid`
// enumeration of ze-bgp-conf.yang, and
// TestASPAPolicyNamesMatchTheYANGModel holds the two together.
// enumeration: gated by TestASPAPolicyNamesMatchTheYANGModel
var aspaPolicyNames = [...]string{
	ASPAPolicyReject:  "reject",
	ASPAPolicyLogOnly: "log-only",
	ASPAPolicyAccept:  "accept",
}

// aspaActionFromString converts a config string to a policy action constant.
func aspaActionFromString(s string) (uint8, bool) {
	for action, name := range aspaPolicyNames {
		if name == s {
			return uint8(action), true //nolint:gosec // G115: the index is bounded by a three-entry array
		}
	}
	return 0, false
}

// actionSource identifies the config level a resolved per-peer action came from.
type actionSource uint8

const (
	sourceGlobal actionSource = iota
	sourceGroup
	sourcePeer
)

// String renders the source for the `show bgp rpki status` peer-actions display.
func (s actionSource) String() string {
	switch s {
	case sourcePeer:
		return subjectPeer
	case sourceGroup:
		return "group"
	case sourceGlobal:
		return "global"
	default:
		panic("BUG: invalid RPKI action source")
	}
}

// resolvedAction is an action value plus the config level it was resolved from.
type resolvedAction struct {
	Action uint8
	Source actionSource
}

// peerActionSet holds the fully-resolved RPKI actions for one peer, merged
// peer > group > global per leaf, with each leaf's source retained for display.
type peerActionSet struct {
	OriginInvalid  resolvedAction
	OriginNotFound resolvedAction
	ASPAInvalid    resolvedAction
	ASPAUnknown    resolvedAction
	ASPAMode       aspaMode
	// LocalRSClient is a local `role import rs-client`: Section 5.5 step 2
	// exempts the receiving RS-client from the neighbor-AS step.
	LocalRSClient bool
	// BlackholeExempt keeps a BLACKHOLE-tagged route whose ONLY origin-validation
	// fault is that its prefix is longer than a covering VRP allows. RFC 7999
	// Section 3.3 puts that obligation on the operator and names no mechanism;
	// this is it. Peer then group, with no global level: Section 3.3 binds the
	// blackhole agreement to one BGP session, and a daemon-wide exemption would
	// reach sessions that agreed to nothing.
	BlackholeExempt bool
	// BlackholeCommunities are the values this session agreed to blackhole on,
	// read from the same `blackhole communities` leaf-list the honoring path uses.
	// The exemption protects a LEGITIMATE announcement, and RFC 7999 Section 3.3
	// makes the session's agreement part of what legitimate means, so an empty
	// list exempts nothing however the exempt flag is set.
	BlackholeCommunities []attribute.Community
}

// rpkiConfig holds the parsed RPKI plugin configuration.
type rpkiConfig struct {
	CacheServers      []cacheServerConfig
	ValidationTimeout uint16 // seconds, 0 = use default (30s)
	ASPAValidation    bool   // enable/disable ASPA path verification (default false)
	ASPAInvalidAction uint8  // action for ASPA Invalid routes (default: reject)
	ASPAUnknownAction uint8  // action for ASPA Unknown routes (default: accept)
	// OriginInvalidAction is the RFC 6811 Section 3 operator-configurable action for the Invalid
	// origin-validation state (default: accept). Only an explicitly configured
	// ASPAPolicyReject makes that state exclude the route (RFC 6811 Section 2).
	OriginInvalidAction uint8
	// OriginNotFoundAction is the action for the NotFound origin-validation state (default: accept).
	OriginNotFoundAction uint8
	// PeerActions holds per-peer resolved action overrides for the default instance,
	// keyed by configjson.KeyFor: the peer's remote IP (matching the route's peerAddr
	// at decision time), and a dynamic group's NAME for the template its members inherit.
	// A peer is present only when peer- or group-level config overrode at least one leaf;
	// absent peers use the global actions above. Readers resolve both with
	// configjson.LookupPeerConfig.
	PeerActions map[configjson.PeerConfigKey]peerActionSet
	// InstancePeerActions holds per-peer resolved action overrides for each named
	// network instance (keyed by canonical VRF name, excluding default "").
	InstancePeerActions map[string]map[configjson.PeerConfigKey]peerActionSet
	// ConfiguredInstances records every named network instance that currently
	// configures a bgp block (even when all its peers inherit global actions).
	ConfiguredInstances map[string]struct{}
	pkiConfig           *pki.PKIConfig
	rawBGPData          string
	rawInstanceBGPData  map[string]string
	policySection       map[string]any
}

// parseRPKIConfig extracts RPKI configuration from a BGP config JSON string
// with no delivered policy section. Production section parsing uses
// parseRPKIConfigWithGroups via parseRPKISections.
func parseRPKIConfig(jsonStr string) (*rpkiConfig, error) {
	return parseRPKIConfigWithGroups(jsonStr, policygroup.Lookup{})
}

// parseRPKIConfigWithGroups extracts RPKI configuration from a BGP config JSON
// string, resolving any @group references in blackhole prefixes against groups.
// Returns empty config (no cache servers) when no rpki section is present.
func parseRPKIConfigWithGroups(jsonStr string, groups policygroup.Lookup) (*rpkiConfig, error) {
	bgpTree, ok := configjson.ParseBGPSubtree(jsonStr)
	if !ok {
		return nil, errRpkiInvalidBgpConfigJson
	}

	cfg := &rpkiConfig{
		ASPAValidation:    false,
		ASPAInvalidAction: ASPAPolicyReject,
		ASPAUnknownAction: ASPAPolicyAccept,
		// RFC 6811 Section 2: "An implementation MUST NOT exclude a route from the Adj-RIB-In or from
		// consideration in the decision process as a side effect of its validation state, unless
		// explicitly configured to do so."
		OriginInvalidAction:  ASPAPolicyAccept, // Matches the YANG default; cache configuration alone excludes nothing.
		OriginNotFoundAction: ASPAPolicyAccept, // default accept NotFound (matches YANG default)
	}

	rpkiMap, ok := bgpTree["rpki"].(map[string]any)
	if !ok {
		return cfg, nil // No RPKI config section -- empty config
	}

	// An explicit timeout must be usable by the Adj-RIB-In pending-route gate.
	if rawTimeout, present := rpkiMap["validation-timeout"]; present {
		timeout, ok := rawTimeout.(string)
		if !ok {
			return nil, errors.New("rpki: validation-timeout must be a number of seconds")
		}
		seconds, err := strconv.ParseUint(timeout, 10, 16)
		if err != nil {
			return nil, fmt.Errorf("rpki: validation-timeout: %w", err)
		}
		if seconds == 0 {
			return nil, errors.New("rpki: validation-timeout must be between 1 and 65535 seconds")
		}
		cfg.ValidationTimeout = uint16(seconds) //nolint:gosec // ParseUint bounds the value to 16 bits.
	}

	// Parse origin-validation actions from rpki/action container. RFC 6811 Section 3: the action
	// for each validation state is operator-configurable. The YANG defaults are
	// action/invalid=accept and action/not-found=accept.
	if actionMap, ok := rpkiMap["action"].(map[string]any); ok {
		if action, set := parseActionLeaf(actionMap, "invalid"); set {
			cfg.OriginInvalidAction = action
		}
		if action, set := parseActionLeaf(actionMap, "not-found"); set {
			cfg.OriginNotFoundAction = action
		}
	}

	// Parse ASPA settings from rpki/aspa container.
	if aspaMap, ok := rpkiMap["aspa"].(map[string]any); ok {
		if valStr, ok := aspaMap["validation"].(string); ok {
			cfg.ASPAValidation = valStr == leafTrue || valStr == "1"
		}
		if actionMap, ok := aspaMap["action"].(map[string]any); ok {
			if action, set := parseActionLeaf(actionMap, "invalid"); set {
				cfg.ASPAInvalidAction = action
			}
			if action, set := parseActionLeaf(actionMap, rpkiActionUnknown); set {
				cfg.ASPAUnknownAction = action
			}
		}
	}

	// Parse per-peer / per-group action overrides. Uses the final global actions above as the
	// fallback for unset leaves, so the resolved sets are what enforcement applies.
	peerActions, err := parsePeerActions(bgpTree, cfg, groups)
	if err != nil {
		return nil, err
	}
	cfg.PeerActions = peerActions

	// RFC 8210 Section 10: "Preference: An unsigned integer denoting the router's preference
	// to connect to that cache; the lower the value, the more preferred." The same section
	// says "In addition, in a router, this list has a non-unique preference value for each
	// server.", so two caches can tie, and the order the operator wrote them is then the
	// only order left to try them in.
	// The cache-server list is `ordered-by user` (yang/ze-rpki.yang) and the delivered
	// payload is a JSON object, which loses that order once unmarshalled into a Go map, so
	// configorder.Entries is the reader: it returns the entries in the order the config Tree
	// recorded, and refuses a list of two or more that arrives without one. startSessions
	// sorts the result STABLY by preference, which keeps this order among equal values.
	servers, err := configorder.Entries(rpkiMap, "cache-server", "address")
	if err != nil {
		return nil, fmt.Errorf("rpki: %w", err)
	}

	for _, server := range servers {
		addr, serverMap := server.Key, server.Map

		cs := cacheServerConfig{
			Address:         addr,
			Port:            323, // RTR default port
			Preference:      100, // YANG default
			NetworkInstance: ni.DefaultName,
		}
		switch trusted := serverMap["trusted-network"].(type) {
		case string:
			cs.TrustedNetwork = trusted == leafTrue || trusted == "1"
		case bool:
			cs.TrustedNetwork = trusted
		}
		if rawTLS, present := serverMap["tls"]; present {
			tlsMap, ok := rawTLS.(map[string]any)
			if !ok {
				return nil, fmt.Errorf("rpki: cache %q TLS must be a container", addr)
			}
			settings := &rtrTLSSettings{}
			settings.Certificate, _ = tlsMap["certificate"].(string)
			settings.CACertificate, _ = tlsMap["ca-certificate"].(string)
			if settings.Certificate == "" || settings.CACertificate == "" {
				return nil, fmt.Errorf("rpki: cache %q TLS requires certificate and ca-certificate", addr)
			}
			name := addr
			if rawName, present := tlsMap["server-name"]; present {
				name, ok = rawName.(string)
				if !ok {
					return nil, fmt.Errorf("rpki: cache %q TLS server-name must be a DNS name", addr)
				}
			}
			settings.ServerName, err = rtrServerName(name)
			if err != nil {
				return nil, fmt.Errorf("rpki: cache %q: %w", addr, err)
			}
			cs.TLS = settings
			cs.Port = 324
		} else if !cs.TrustedNetwork {
			return nil, fmt.Errorf("rpki: cache %q requires TLS or explicit trusted-network true for unprotected TCP", addr)
		}

		if rawPort, present := serverMap["port"]; present {
			port, ok := rawPort.(string)
			if !ok {
				return nil, fmt.Errorf("rpki: cache %q port must be a number", addr)
			}
			number, err := strconv.ParseUint(port, 10, 16)
			if err != nil {
				return nil, fmt.Errorf("rpki: cache %q port: %w", addr, err)
			}
			if number == 0 {
				return nil, fmt.Errorf("rpki: cache %q port must be between 1 and 65535", addr)
			}
			cs.Port = uint16(number) //nolint:gosec // ParseUint bounds the value to 16 bits.
		}

		if prefStr, ok := serverMap["preference"].(string); ok {
			p, err := strconv.ParseUint(prefStr, 10, 8)
			if err == nil {
				cs.Preference = uint8(p) //nolint:gosec // range checked by ParseUint
			}
		}

		if sa, ok := serverMap["source-address"].(string); ok && sa != "" {
			cs.SourceAddress = sa
		}

		if rawNI, present := serverMap["network-instance"]; present {
			inst, ok := rawNI.(string)
			if !ok {
				return nil, fmt.Errorf("rpki: cache %q network-instance must be a string", addr)
			}
			if inst != "" {
				cs.NetworkInstance = inst
			}
		}

		cfg.CacheServers = append(cfg.CacheServers, cs)
	}

	return cfg, nil
}

// sortCachesByPreference puts servers in the order the RTR sessions are tried, most
// preferred first. startSessions is its caller, and it sorts in place.
//
// RFC 8210 Section 10: "The client router attempts to establish a session with each
// potential serving cache in preference order", where "Preference: An unsigned integer
// denoting the router's preference to connect to that cache; the lower the value, the
// more preferred." The sort is STABLE because the same section calls it "a non-unique
// preference value", so servers sharing one keep the order parseRPKIConfig read them
// in, which is the order the operator wrote.
func sortCachesByPreference(servers []cacheServerConfig) {
	slices.SortStableFunc(servers, func(a, b cacheServerConfig) int {
		return cmp.Compare(a.Preference, b.Preference)
	})
}

// parseActionLeaf reads a single action enum leaf ("reject"/"log-only"/"accept") from a
// container map. Returns (action, true) when the leaf is present and valid, (0, false) otherwise.
func parseActionLeaf(m map[string]any, key string) (uint8, bool) {
	s, ok := m[key].(string)
	if !ok {
		return 0, false
	}
	return aspaActionFromString(s)
}

// actionOverride holds the optionally-set action leaves from one rpki container
// (peer- or group-level). A nil pointer means the leaf was not set at that level.
type actionOverride struct {
	originInvalid   *uint8
	originNotFound  *uint8
	aspaInvalid     *uint8
	aspaUnknown     *uint8
	blackholeExempt *bool
}

// parseActionOverride extracts the four action leaves from a peer/group `rpki` container map.
// rpkiMap is the value of the peer's or group's "rpki" key (nil when absent).
func parseActionOverride(rpkiMap map[string]any) actionOverride {
	var o actionOverride
	if rpkiMap == nil {
		return o
	}
	if actionMap, ok := rpkiMap["action"].(map[string]any); ok {
		if action, set := parseActionLeaf(actionMap, "invalid"); set {
			o.originInvalid = &action
		}
		if action, set := parseActionLeaf(actionMap, "not-found"); set {
			o.originNotFound = &action
		}
	}
	o.blackholeExempt = parseBoolLeaf(rpkiMap["blackhole-exempt"])
	if aspaMap, ok := rpkiMap["aspa"].(map[string]any); ok {
		if actionMap, ok := aspaMap["action"].(map[string]any); ok {
			if action, set := parseActionLeaf(actionMap, "invalid"); set {
				o.aspaInvalid = &action
			}
			if action, set := parseActionLeaf(actionMap, rpkiActionUnknown); set {
				o.aspaUnknown = &action
			}
		}
	}
	return o
}

// subjectKind names what a resolved-action key identifies, for a message an
// operator reads. A template's key holds a GROUP's name, and "peer ix" sends the
// operator looking for a peer that does not exist.
func subjectKind(key configjson.PeerConfigKey) string {
	if key.Template {
		return "group"
	}
	return subjectPeer
}

// parsePeerActions walks every peer in the config and builds the per-peer resolved action map,
// keyed by configjson.KeyFor. Each leaf resolves peer > group > global. A peer is recorded only
// when at least one leaf came from peer or group config (an all-global peer uses the global path).
//
// A dynamic group's template is recorded under the group's name. Its members are
// created from that template when a connection arrives, so they appear nowhere in
// the config document and the group's name is the only identity they share with it
// (configjson.PeerOrigin). The decision path resolves address then group.
//
// The `blackhole` container is read through blackholecfg rather than here, because
// the honoring path and the origination gate read the same leaves and a second
// walk is what would let the three answers drift. Its error is returned rather
// than logged: the container decides whether a peer can make Ze discard traffic,
// so a value nobody could parse must not resolve to a silently empty agreement.
func parsePeerActions(bgpTree map[string]any, global *rpkiConfig, groups policygroup.Lookup) (map[configjson.PeerConfigKey]peerActionSet, error) {
	agreements, err := blackholecfg.Parse(bgpTree, groups)
	if err != nil {
		return nil, err
	}

	result := make(map[configjson.PeerConfigKey]peerActionSet)

	configjson.ForEachPeer(bgpTree, func(peerName string, peerMap, groupMap map[string]any, origin configjson.PeerOrigin) {
		var peerRPKI, groupRPKI map[string]any
		if peerMap != nil {
			peerRPKI, _ = peerMap["rpki"].(map[string]any)
		}
		if groupMap != nil {
			groupRPKI, _ = groupMap["rpki"].(map[string]any)
		}

		peerOv := parseActionOverride(peerRPKI)
		groupOv := parseActionOverride(groupRPKI)

		set := peerActionSet{
			OriginInvalid:   resolveLeaf(global.OriginInvalidAction, groupOv.originInvalid, peerOv.originInvalid),
			OriginNotFound:  resolveLeaf(global.OriginNotFoundAction, groupOv.originNotFound, peerOv.originNotFound),
			ASPAInvalid:     resolveLeaf(global.ASPAInvalidAction, groupOv.aspaInvalid, peerOv.aspaInvalid),
			ASPAUnknown:     resolveLeaf(global.ASPAUnknownAction, groupOv.aspaUnknown, peerOv.aspaUnknown),
			BlackholeExempt: resolveBoolLeaf(groupOv.blackholeExempt, peerOv.blackholeExempt),
			ASPAMode:        configuredASPAMode(peerMap, groupMap),
			LocalRSClient:   configuredLocalRole(peerMap, groupMap) == roleRSClient,
		}

		// All-global: no override, so the global path already covers this peer.
		// BlackholeExempt has no global level, so a peer that sets only that leaf
		// must still be recorded.
		if set.OriginInvalid.Source == sourceGlobal && set.OriginNotFound.Source == sourceGlobal &&
			set.ASPAInvalid.Source == sourceGlobal && set.ASPAUnknown.Source == sourceGlobal &&
			!set.BlackholeExempt && set.ASPAMode == aspaModeUnspecified {
			return
		}

		// Key on what a runtime reader can produce: the remote IP for a configured
		// peer, and the group's name for a dynamic group's template. A NAMED peer
		// with no static remote IP (its own, or the "dynamic" placeholder inherited
		// from its group) is neither -- the reactor never builds it from the
		// template, so no consumer ever holds an address for it -- and an entry
		// under a key nothing queries reads as in force and does nothing.
		key, ok := configjson.KeyFor(peerName, peerMap, groupMap, origin)
		if !ok {
			logger().Warn("rpki: per-peer action override ignored: no static remote ip",
				"code", codeDoctorRPKIPeerConfigUnapplied,
				"peer", peerName,
				"effect", "origin validation and ASPA use the global actions for this session",
				"fix", "set connection > remote > ip to a literal address on the peer")
			return
		}
		// Canonicalize the address the operator wrote. Every reader produces its key
		// with netip.Addr.String(), and blackholecfg.Parse stores its agreements the
		// same way, so one spelling serves the runtime lookup and the read below.
		if !key.Template {
			if addr, addrErr := netip.ParseAddr(key.ID); addrErr == nil {
				key.ID = addr.String()
			}
		}
		// The two maps come from one walk over one document, so this key is the key
		// blackholecfg stored the same visit's agreement under. Branching on the
		// comma-ok keeps a miss visible: the zero Rule names no community, which is
		// the answer for a session that agreed to nothing (ai/rules/evidence.md).
		if rule, agreed := agreements[key]; agreed {
			set.BlackholeCommunities = rule.Communities
		}
		// A guard that fails closed must say so (ai/rules/evidence.md). This one
		// keeps a route origin validation would drop, so an operator who asked for
		// it and gets nothing has to be told which leaf is missing rather than
		// reading a running config that exempts nothing.
		if set.BlackholeExempt && len(set.BlackholeCommunities) == 0 {
			logger().Warn("rpki: blackhole-exempt has no effect on this session: it names no blackhole community",
				"code", codeDoctorRPKIPeerConfigUnapplied,
				subjectKind(key), key.ID,
				"fix", "add `blackhole { communities <value>; }` or `blackhole { prefixes <block>; }` to the same peer or its group")
		}
		result[key] = set
	})

	if len(result) == 0 {
		// A nil map, not an empty one: the decision path branches on nil to mean
		// "every route uses the global actions", and that branch is the common
		// deployment.
		result = nil
	}
	return result, nil
}

// configuredASPAMode reads the local RFC 9234 role, using the same peer-over-group
// precedence as the role plugin. A local Customer receives downstream paths.
func configuredASPAMode(peer, group map[string]any) aspaMode {
	// enumeration: yang ze-bgp-conf/bgp/peer/role/import
	switch configuredLocalRole(peer, group) {
	case "customer":
		return aspaDownstream
	case "provider", subjectPeer, "rs", "rs-client":
		return aspaUpstream
	default:
		// The role set is open config input: no role, or one ASPA cannot
		// classify, supplies no basis for choosing a ramp.
		return aspaModeUnspecified
	}
}

// configuredLocalRole reads the local RFC 9234 role leaf, peer over group, and
// answers the empty string when neither sets it.
func configuredLocalRole(peer, group map[string]any) string {
	for _, values := range []map[string]any{peer, group} {
		role, ok := values["role"].(map[string]any)
		if !ok {
			continue
		}
		local, ok := role["import"].(string)
		if !ok {
			continue
		}
		return local
	}
	return ""
}

// parseBoolLeaf reads a YANG boolean that may be absent. The config framework
// delivers leaf values as strings and a JSON round-trip delivers real booleans,
// so both forms are read. An unparseable value reads as ABSENT, which leaves
// the group value standing rather than silently canceling it.
func parseBoolLeaf(v any) *bool {
	switch b := v.(type) {
	case bool:
		return &b
	case string:
		switch b {
		case leafTrue:
			t := true
			return &t
		case "false":
			f := false
			return &f
		}
	}
	return nil
}

// resolveBoolLeaf merges one boolean leaf with peer > group precedence. There is
// no global level for it, so an unset leaf at both levels is false.
func resolveBoolLeaf(group, peer *bool) bool {
	if peer != nil {
		return *peer
	}
	if group != nil {
		return *group
	}
	return false
}

// resolveLeaf merges one action leaf with peer > group > global precedence,
// recording the source for display.
func resolveLeaf(global uint8, group, peer *uint8) resolvedAction {
	if peer != nil {
		return resolvedAction{Action: *peer, Source: sourcePeer}
	}
	if group != nil {
		return resolvedAction{Action: *group, Source: sourceGroup}
	}
	return resolvedAction{Action: global, Source: sourceGlobal}
}
