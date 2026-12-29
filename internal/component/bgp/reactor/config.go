// Design: docs/architecture/core-design.md — config tree parsing (PeersFromTree)
// RFC: standards/rfc/short/rfc4271.md — hold-time and keepalive bounds validated on the config leaves
// RFC: standards/rfc/short/rfc6286.md — the router-id leaf is the BGP Identifier and must be non-zero
// Overview: reactor.go — BGP reactor event loop and peer management
// Detail: config_capabilities.go — BGP capability parsing from config tree
// Detail: config_nexthop_form.go — the local-address, link-local and next-hop leaves
// Related: peer_settings.go — PeerSettings type produced by config parsing

package reactor

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/netip"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/retention"
	"github.com/ze-software/ze/internal/component/config"
	"github.com/ze-software/ze/internal/component/config/infra"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/core/bgp/capability"
	"github.com/ze-software/ze/internal/core/configvalue"
	"github.com/ze-software/ze/internal/core/network"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/pkg/plugin/rpc"
)

// ErrIncompleteConfig indicates a peer is missing required fields (remote IP, ASN, etc.)
// and should be skipped during partial-config editing. Distinguished from hard validation
// errors (unknown family, invalid address) which should fail startup.
var ErrIncompleteConfig = errors.New("incomplete config")

// IncompletePeerError is the ErrIncompleteConfig a peer's parse answers, with
// the missing setting kept apart from the peer name, so a caller that lists
// skipped peers (`ze config validate -v`) can say why without parsing text.
// errors.Is(err, ErrIncompleteConfig) holds for it.
type IncompletePeerError struct {
	Peer   string // the peer's list key
	Reason string // what the resolved config lacks, in config-path words
	Fix    string // the set or delete command that completes the peer
}

// Error keeps the text the fmt.Errorf form printed before the type existed.
func (e *IncompletePeerError) Error() string {
	return "peer " + e.Peer + ": " + e.Reason + ": " + ErrIncompleteConfig.Error()
}

// Unwrap makes the error match ErrIncompleteConfig.
func (e *IncompletePeerError) Unwrap() error { return ErrIncompleteConfig }

// peerRefusal answers reason as the refusal of the peer name, with the peer
// kept apart from what is refused (infra.BGPPeerRefusal), so the config editor
// names the peer by the key its candidate stores it under without parsing
// text. The text is the one the fmt.Errorf form printed before the type
// existed: `peer <name>: <reason>`. name is the peer's list key, except from
// ParseDynamicGroupTemplate, which hands parsePeerSettings a group's name and
// takes the peer back off the refusal (groupTemplateError).
func peerRefusal(name string, reason error) error {
	return &infra.BGPPeerRefusal{Peer: name, Reason: reason}
}

// peerRefusalf is peerRefusal with the reason formatted as fmt.Errorf formats
// it, so a %w verb keeps the chain to the cause.
func peerRefusalf(name, format string, args ...any) error {
	return peerRefusal(name, fmt.Errorf(format, args...))
}

// groupTemplateError answers a refusal parsePeerSettings made of a dynamic
// group's template as the refusal of that group: `dynamic group <name>:
// <reason>`, and no peer named. The name parsePeerSettings was handed there is
// the group's, and a reader of infra.BGPPeerRefusal or IncompletePeerError
// takes Peer for a peer's list key: the config editor would look for a peer of
// the group's name. parsePeerSettings answers a refusal as it was built, with
// no layer added, so the one in err is err. An incomplete template still
// matches ErrIncompleteConfig.
func groupTemplateError(name string, err error) error {
	if refusal, ofPeer := errors.AsType[*infra.BGPPeerRefusal](err); ofPeer {
		return fmt.Errorf("dynamic group %s: %w", name, refusal.Reason)
	}
	if incomplete, ofPeer := errors.AsType[*IncompletePeerError](err); ofPeer {
		// The parser words the reason for a peer. A group writes the leaf on itself.
		reason := strings.Replace(incomplete.Reason, "peer-level", "group-level", 1)
		return fmt.Errorf("dynamic group %s: %s: %w; fix: %s", name, reason, ErrIncompleteConfig, incomplete.Fix)
	}
	return fmt.Errorf("dynamic group %s: %w", name, err)
}

// SkippedPeer is a configured peer PeersAndSkippedFromTree did not build
// because its resolved config is incomplete.
type SkippedPeer struct {
	Name   string // the peer's list key
	Reason string // IncompletePeerError.Reason, or the error text for another incomplete answer
	Fix    string // IncompletePeerError.Fix, or `ze config validate` for another incomplete answer
}

const (
	valTrue  = "true"
	valFalse = "false"
	valAuto  = "auto" // local ip "auto" = use system default
)

// enumeration: yang ze-bgp-conf/bgp/group/peer/session/capability/add-path/family/mode
const (
	valEnable  = "enable"
	valDisable = "disable"
	valRequire = "require"
	valRefuse  = "refuse"
)

// parsePeerFromTree parses a peer's settings from a flattened config tree.
// The tree is the peer subtree from a map[string]any config,
// already resolved with template inheritance.
// name is the peer's name (the list key in the config).
// localAS and routerID are global defaults from the bgp block.
//
// It owns the two leaves a STATIC peer must carry and a dynamic group cannot:
// the remote address and the remote AS. Everything else a peer's config states
// is read by parsePeerSettings, which ParseDynamicGroupTemplate calls with the
// same tree shape.
func parsePeerFromTree(name string, tree map[string]any, localAS, routerID uint32) (*PeerSettings, error) {
	sessionMap, _ := mapMap(tree, "session")

	// Remote AS from session > asn > remote (required).
	var peerAS uint32
	if sessionMap != nil {
		if asnMap, ok := mapMap(sessionMap, "asn"); ok {
			if v, ok := mapUint32(asnMap, "remote"); ok {
				peerAS = v
			}
		}
	}
	if peerAS == 0 {
		return nil, &IncompletePeerError{Peer: name, Reason: "missing required session > asn > remote", Fix: "set bgp peer " + name + " session asn remote <asn>"}
	}

	// Remote IP from connection > remote > ip (required), read by the one
	// reader of that container (config.BGPRemoteIP), which CoPP's neighbor set
	// reads too.
	remoteIPStr, hasRemoteIP := config.BGPRemoteIP(tree)
	if !hasRemoteIP {
		return nil, &IncompletePeerError{Peer: name, Reason: "missing required connection > remote > ip", Fix: "set bgp peer " + name + " connection remote ip <address>"}
	}
	if remoteIPStr == "dynamic" {
		return nil, &IncompletePeerError{Peer: name, Reason: "ip dynamic is only valid at group level, not on individual peers", Fix: "delete bgp peer " + name + " connection remote ip"}
	}
	ip, err := netip.ParseAddr(remoteIPStr)
	if err != nil {
		return nil, peerRefusalf(name, "invalid remote ip %q: %w", remoteIPStr, err)
	}

	// AddPeer indexes the connection by its unmapped address. The candidate
	// must use that key before deciding whether the live peer needs a restart.
	return parsePeerSettings(name, tree, ip.Unmap(), peerAS, localAS, routerID)
}

// ParseDynamicGroupTemplate parses a dynamic peer group's resolved config tree
// into the PeerSettings template every member of that group is built from
// (buildDynamicPeerSettings, reactor_dynamic.go).
//
// A dynamic group's template tree has the SAME shape as a peer's: ResolveBGPTree
// (../config/resolve.go) merges the bgp-level defaults under the group's own
// fields, exactly as it does for a peer. So the template is parsed by the SAME
// function as a statically configured peer, and a leaf added to that parser is
// inherited by both. A second parser that reads the leaves somebody remembered
// is what dropped the group's `family` block, its timers validation, its MD5
// password, its BFD opt-in and its process bindings, each of them silently.
//
// Two leaves are the group's alone and are the whole divergence: it states no
// remote address (the member's address arrives with the TCP connection) and no
// remote AS (it arrives in the OPEN, RFC 4271 Section 4.2). PeerAS therefore
// stays 0 here and is filled by resolveDynamicPeerSettings at establishment.
func ParseDynamicGroupTemplate(groupName string, tree map[string]any, localAS, routerID uint32) (*PeerSettings, error) {
	ps, err := parsePeerSettings(groupName, tree, netip.Addr{}, 0, localAS, routerID)
	if err != nil {
		return nil, groupTemplateError(groupName, err)
	}
	ps.Name = groupName
	ps.GroupName = groupName
	ps.BusPath = "/bgp/group/" + groupName
	ps.BusGroupPath = ""
	if !ps.Bus.IsEmpty() {
		ps.BusSource = ps.BusPath + " > bus"
	}
	ps.IsDynamic = true
	// `ip dynamic` requires `connect false` (resolveDynamicGroup), so the group
	// only ever accepts. Stating it here keeps a template that reached this
	// point some other way from producing a peer that dials.
	ps.Connection = ConnectionPassive
	return ps, nil
}

// parsePeerSettings reads every leaf a BGP peer's config states, given the
// remote address and remote AS its caller resolved. It is the one parser behind
// parsePeerFromTree and ParseDynamicGroupTemplate.
func parsePeerSettings(name string, tree map[string]any, ip netip.Addr, peerAS, localAS, routerID uint32) (*PeerSettings, error) {
	// Navigate nested containers.
	connMap, _ := mapMap(tree, "connection")
	sessionMap, _ := mapMap(tree, "session")
	behaviorMap, _ := mapMap(tree, "behavior")

	var connRemoteMap map[string]any
	if connMap != nil {
		connRemoteMap, _ = mapMap(connMap, "remote")
	}

	// Local AS from session > asn > local (optional per-peer override).
	peerLocalAS := localAS
	var localASNoPrepend, localASReplaceAS bool
	var migrationAS uint32
	if sessionMap != nil {
		if asnMap, ok := mapMap(sessionMap, "asn"); ok {
			if v, ok := mapUint32(asnMap, "local"); ok {
				peerLocalAS = v
			}
			// RFC 7705 Section 4.2 "Internal BGP AS Migration", from
			// session > asn > migration. The container sits in the peer-fields
			// grouping, which a group and a peer both use, so reading it here is
			// what makes the mechanism "configurable on a per-neighbor or
			// per-neighbor-group basis" (RFC7705-4.2-1).
			if v, ok := mapUint32(asnMap, "migration"); ok {
				migrationAS = v
			}
			// Local-AS modifiers from session > asn > local-options (leaf-list).
			if raw, ok := asnMap["local-options"]; ok {
				var opts []string
				switch v := raw.(type) {
				case string:
					opts = []string{v}
				case []string:
					opts = v
				}
				for _, opt := range opts {
					switch opt {
					case "no-prepend":
						localASNoPrepend = true
					case "replace-as":
						localASReplaceAS = true
					}
				}
			}
		}
	}
	if peerLocalAS == 0 {
		return nil, &IncompletePeerError{Peer: name, Reason: "missing required local as (neither global nor peer-level)", Fix: "set bgp session asn local <asn>"}
	}

	// Router ID from session > router-id (peer-level overrides global).
	peerRouterID := routerID
	if sessionMap != nil {
		if v, ok := mapString(sessionMap, "router-id"); ok {
			id, err := parseRouterID(v)
			if err != nil {
				return nil, peerRefusal(name, err)
			}
			peerRouterID = id
		}
	}

	ps := NewPeerSettings(ip, peerLocalAS, peerAS, peerRouterID)
	// The label sits in the peer-fields grouping, so ResolveBGPTree has already
	// merged a bgp-level or group-level one under the peer's own. An absent
	// leaf leaves the field empty: no label is derived from the name or group.
	if description, ok := mapString(tree, "description"); ok {
		ps.Description = description
	}
	// Preserve the router's global local-as separately from any per-peer override.
	// When localAS (global) differs from peerLocalAS (override), local-as modifiers
	// control whether the outbound AS_PATH dual-prepends the real AS.
	if localAS == 0 {
		ps.GlobalLocalAS = peerLocalAS
	} else {
		ps.GlobalLocalAS = localAS
	}
	ps.LocalASNoPrepend = localASNoPrepend
	ps.LocalASReplaceAS = localASReplaceAS

	if err := setMigrationAS(ps, migrationAS); err != nil {
		return nil, peerRefusal(name, err)
	}

	// Timer container (receive-hold-time, send-hold-time, connect-retry, delay-open).
	timerMap, _ := mapMap(tree, "timer")
	if timerMap != nil {
		if v, ok := mapUint32(timerMap, "receive-hold-time"); ok {
			// RFC 4271 Section 4.2: Hold Time MUST be either zero or at least three seconds.
			if v >= 1 && v <= 2 {
				return nil, peerRefusalf(name, "invalid receive-hold-time %d: RFC 4271 requires 0 or >= 3 seconds", v)
			}
			ps.ReceiveHoldTime = time.Duration(v) * time.Second
		}
		if v, ok := mapUint32(timerMap, "send-hold-time"); ok {
			// RFC 9687: Send Hold Timer. 0 = auto: max(8min, 2x the negotiated hold
			// time), see Session.sendHoldDuration. The 480-second floor on a
			// configured value is Ze's own limit (sendHoldTimerMin), not the RFC's.
			if v != 0 && v < 480 {
				return nil, peerRefusalf(name, "invalid send-hold-time %d: Ze's minimum is 480 seconds, so that a short stall does not end the session; set timer send-hold-time to 0 (automatic) or 480..65535", v)
			}
			// RFC 9687 Section 4.4: "If SendHoldTime is non-zero, then it MUST be
			// greater than the value of HoldTime". HoldTime is the negotiated
			// value, min(local, peer), so a send-hold-time above the LOCAL
			// receive-hold-time is above the negotiated value for every peer this
			// configuration can reach. Refusing here is what makes the FSM
			// attribute conformant for all of them.
			if v != 0 && time.Duration(v)*time.Second <= ps.ReceiveHoldTime {
				return nil, peerRefusalf(name, "invalid send-hold-time %d: RFC 9687 requires it to be greater than receive-hold-time %d seconds", v, uint32(ps.ReceiveHoldTime/time.Second))
			}
			ps.SendHoldTime = time.Duration(v) * time.Second
		}
		if v, ok := mapUint32(timerMap, "keepalive"); ok {
			// RFC 4271 Section 4.4: keepalive must leave room for hold timer failure detection.
			if v > 0 && ps.ReceiveHoldTime > 0 && time.Duration(v)*time.Second >= ps.ReceiveHoldTime {
				return nil, peerRefusalf(name, "keepalive %ds must be less than receive-hold-time %ds", v, uint32(ps.ReceiveHoldTime/time.Second))
			}
			ps.KeepaliveTime = time.Duration(v) * time.Second
		}
		if v, ok := mapUint32(timerMap, "connect-retry"); ok {
			ps.ConnectRetry = time.Duration(v) * time.Second
		}
		if v, ok := mapUint32(timerMap, "delay-open"); ok {
			if v > 240 {
				return nil, peerRefusalf(name, "timer delay-open %d is outside 0..240 seconds; set timer delay-open to 0 (off) or 1..240", v)
			}
			ps.DelayOpen = time.Duration(v) * time.Second
		}
	}

	// Connection mode from connection > remote > connect and connection > local > accept.
	if connMap != nil {
		if connRemoteMap != nil {
			if v, ok := mapBool(connRemoteMap, "connect"); ok {
				ps.Connection.Connect = v
			}
		}
		if connLocalMap, ok := mapMap(connMap, "local"); ok {
			if v, ok := mapBool(connLocalMap, "accept"); ok {
				ps.Connection.Accept = v
			}
		}
	}
	if !ps.Connection.Connect && !ps.Connection.Accept {
		return nil, peerRefusalf(name, "connect and accept cannot both be false")
	}

	// The two endpoints hold one port each, and they are DIFFERENT numbers.
	// connection > local > port is the port a listener of this peer's own
	// answers on (PeerSettings.LocalPort), and connection > remote > port is the
	// port Ze dials (PeerSettings.Port). Both wrote Port until 2026-09-06, in
	// this order, so a config setting both lost the local one.
	if connMap != nil {
		if connLocalMap, ok := mapMap(connMap, "local"); ok {
			if v, ok := mapUint32(connLocalMap, "port"); ok {
				if v < 1 || v > 65535 {
					return nil, peerRefusalf(name, "local port must be 1-65535, got %d", v)
				}
				ps.LocalPort = uint16(v)
			}
		}
		if connRemoteMap, ok := mapMap(connMap, "remote"); ok {
			if v, ok := mapUint32(connRemoteMap, "port"); ok {
				if v < 1 || v > 65535 {
					return nil, peerRefusalf(name, "remote port must be 1-65535, got %d", v)
				}
				ps.Port = uint16(v)
			}
		}
	}

	if _, specified := behaviorMap["op-queue-size"]; specified {
		size, ok := mapUint32(behaviorMap, "op-queue-size")
		if !ok {
			return nil, peerRefusalf(name, "behavior op-queue-size must be a positive integer")
		}
		if size == 0 {
			return nil, peerRefusalf(name, "behavior op-queue-size must be at least 1")
		}
		if size > maxOpQueueSize {
			return nil, peerRefusalf(name, "behavior op-queue-size exceeds %d", maxOpQueueSize)
		}
		ps.OpQueueSize = size
	}

	// Group updates from behavior > group-updates (default true from NewPeerSettings).
	if behaviorMap != nil {
		if v, ok := mapBool(behaviorMap, "group-updates"); ok {
			ps.GroupUpdates = v
		}
	}

	// RS fast path from behavior > rs-fast-path.
	if behaviorMap != nil {
		if v, ok := mapBool(behaviorMap, "rs-fast-path"); ok {
			ps.RSFastPath = v
		}
	}

	// Manual End-of-RIB from behavior > manual-eor. The leaf was declared in
	// ze-bgp-conf.yang and read by nothing until 2026-09-06, so a config that
	// said "do not send End-of-RIB" got one anyway, with no log line and no
	// error (ai/rules/principles.md).
	if behaviorMap != nil {
		if v, ok := mapBool(behaviorMap, "manual-eor"); ok {
			ps.ManualEOR = v
		}
	}

	// Administrative shutdown from the shutdown presence container.
	if shutdownMap, ok := mapMap(tree, "shutdown"); ok {
		ps.AdminShutdown.Held = true
		if v, ok := mapString(shutdownMap, "message"); ok {
			ps.AdminShutdown.Message = v
		}
	}

	// Protocol event capture from capture > {enabled,directory,maximum-size,on-limit}.
	if captureMap, ok := mapMap(tree, "capture"); ok {
		if err := parseCaptureSettings(name, captureMap, &ps.Capture); err != nil {
			return nil, err
		}
	}

	// Transport endpoints and next-hop settings are parsed in config_nexthop_form.go.
	// Only an emitted next hop is subject to its family's wire-form rules.
	groupName, _ := mapString(tree, "group-name")
	if err := applyLocalAddress(ps, name, groupName, connMap); err != nil {
		return nil, err
	}
	if err := applyLinkLocal(ps, name, sessionMap); err != nil {
		return nil, err
	}

	// RFC 4456: Route reflection from session > route-reflector-client and session > cluster-id.
	if sessionMap != nil {
		if v, ok := mapBool(sessionMap, "route-reflector-client"); ok {
			ps.RouteReflectorClient = v
		}
		if v, ok := mapString(sessionMap, "cluster-id"); ok {
			cid, err := netip.ParseAddr(v)
			if err != nil {
				return nil, peerRefusalf(name, "invalid cluster-id: %w", err)
			}
			ps.ClusterID = ipToUint32(cid)
		}
		// RFC 7947: RS-client transparent AS-path forwarding.
		if v, ok := mapBool(sessionMap, "rs-client"); ok {
			ps.RSClient = v
		}
	}

	if err := applyAIGPSettings(ps, name, sessionMap); err != nil {
		return nil, err
	}
	// RFC 9774 Section 3
	if err := applyASSetPolicy(ps, name, sessionMap); err != nil {
		return nil, err
	}

	// AS-override from session > as-override.
	if sessionMap != nil {
		if v, ok := mapBool(sessionMap, "as-override"); ok {
			ps.ASOverride = v
		}
		// RFC 8669 Section 4: accept PrefixSID from EBGP only when configured.
		if v, ok := mapBool(sessionMap, "accept-srv6-prefix-sid"); ok {
			ps.AcceptSRv6PrefixSID = v
		}
		// RFC 8669 Section 8: propagate PrefixSID to EBGP only when configured.
		if v, ok := mapBool(sessionMap, "propagate-srv6-prefix-sid"); ok {
			ps.PropagateSRv6PrefixSID = v
		}
		// RFC 8097 Section 2: accept Origin Validation State extended community from EBGP only when configured.
		if v, ok := mapBool(sessionMap, "accept-origin-validation-state"); ok {
			ps.AcceptOriginValidationState = v
		}
		// RFC 7947 Section 2.2.2.2: the received leftmost-AS check can be
		// disabled per peer. Absent keeps NewPeerSettings' true, the YANG default;
		// a value that is not a boolean is refused rather than read as either.
		if raw, present := sessionMap["enforce-first-as"]; present {
			v, ok := configvalue.Bool(raw)
			if !ok {
				return nil, peerRefusalf(name, "session enforce-first-as must be true or false, got %v: write enforce-first-as true; or enforce-first-as false;", raw)
			}
			ps.EnforceFirstAS = v
		}
		// RFC 8097 Section 2: send Origin Validation State extended community to EBGP only when configured.
		if v, ok := configvalue.Bool(sessionMap["send-origin-validation-state"]); ok {
			ps.SendOriginValidationState = v
		}
		// RFC 8955 Section 4 / draft-simpson-idr-flowspec-redirect-02 Section 3:
		// carry MP_REACH next hop for 0x0800 FlowSpec redirect only when configured.
		if v, ok := mapBool(sessionMap, "flowspec-redirect-next-hop"); ok {
			ps.FlowSpecRedirectNextHop = v
		}
	}

	// Send-community control from session > community > send (leaf-list).
	if sessionMap != nil {
		if commMap, ok := mapMap(sessionMap, "community"); ok {
			if raw, ok := commMap["send"]; ok {
				switch v := raw.(type) {
				case string:
					ps.SendCommunity = []string{v}
				case []string:
					ps.SendCommunity = v
				}
			}
		}
	}

	// Parse session > family and session > capability: what this speaker offers
	// in its OPEN and what it demands of the peer's.
	if err := applyNegotiationConfig(name, sessionMap, ps); err != nil {
		return nil, err
	}
	// RFC 6793 Section 4.1: without the capability the peer AS is My AS, two octets.
	if err := checkASN4DisabledReachable(ps); err != nil {
		return nil, peerRefusal(name, err)
	}

	// Parse per-peer bus filter block and canonical bus path.
	if err := parsePeerBusFromTree(name, tree, ps); err != nil {
		return nil, peerRefusal(name, err)
	}

	// TCP MD5 authentication (RFC 2385) from connection > md5.
	if connMap != nil {
		if md5Map, ok := mapMap(connMap, "md5"); ok {
			if md5, ok := mapString(md5Map, "password"); ok {
				// Refused here, because the socket refuses it too, and one
				// listen socket serves every neighbor of its port. The
				// message gives the length and MUST NOT give the password.
				if len(md5) > network.TCPMD5KeyMaxOctets {
					return nil, peerRefusalf(name, "connection md5 password has %d octets, and a TCP MD5 key has at most %d: set a password of 1..%d octets on the peer, or on the group it comes from, and the same one on the neighbor",
						len(md5), network.TCPMD5KeyMaxOctets, network.TCPMD5KeyMaxOctets)
				}
				if !network.TCPMD5Supported() {
					reactorLogger().Warn("Ze cannot give the kernel the TCP MD5 password of this neighbor: on FreeBSD the kernel takes the key from setkey(8) and not from Ze, and on every other platform except Linux the dial and the listen fail",
						"code", CodeDoctorBGPMD5,
						"peer", name,
						"fix", "run this neighbor on a Linux host, or on FreeBSD add the same key with setkey(8)")
				}
				ps.MD5Key = md5
			}
		}
	}

	// BGP TTL security / GTSM (RFC 5082) from connection > ttl.
	if connMap != nil {
		if ttlMap, ok := mapMap(connMap, "ttl"); ok {
			outTTL, minTTL, ttlErr := parseTTLSettings(name, ttlMap)
			if ttlErr != nil {
				return nil, ttlErr
			}
			ps.OutTTL = outTTL
			ps.MinTTL = minTTL
		}
	}

	// BFD opt-in from connection > bfd. The YANG container has
	// `presence`, so the plain existence of the map means the
	// operator wants BFD on this peer. Parse every leaf with a
	// default for the unset case.
	if connMap != nil {
		if bfdMap, ok := mapMap(connMap, "bfd"); ok {
			bs, bfdErr := parseBFDSettings(name, bfdMap)
			if bfdErr != nil {
				return nil, bfdErr
			}
			ps.BFD = bs
			if err := validateBFDHoldDown(name, bs, ps.ReceiveHoldTime); err != nil {
				return nil, err
			}
			// draft-ietf-idr-bgp-bfd-strict-mode Section 6 MUST: "A BGP
			// speaker which supports capabilities advertisement and has BFD
			// strict-mode enabled MUST include the BFD Strict-Mode Capability
			// in its OPEN message."
			//
			// The capability is derived from the bfd block rather than
			// configured under `capability`, because it is not an independent
			// choice: advertising it commits this speaker to the Section 8
			// procedures, and those only exist when BFD is enabled for the
			// peer. A disabled bfd block advertises nothing, which is what the
			// Section 3 attribute 17 note says: "If BfdEnabled is not TRUE for
			// this BGP session, this attribute has no impact."
			if bs.Strict && bs.Enabled {
				ps.Capabilities = append(ps.Capabilities, &capability.BFDStrictMode{})
			}
		}
	}

	return ps, nil
}

// parseCaptureSettings reads the peer's `capture` container into out, which
// arrives carrying the YANG defaults from NewPeerSettings.
//
// The numeric range and the enum are enforced here as well as in YANG. A peer
// built by a caller that did not go through the schema (a test, a dynamic-group
// template) would otherwise reach newSessionCapture with a zero maximum-size,
// and a zero cap is UNBOUNDED at the encoder (capture.Writer treats limit <= 0
// as no limit), which is the opposite of what the operator asked for.
func parseCaptureSettings(peerName string, captureMap map[string]any, out *CaptureSettings) error {
	if v, ok := mapBool(captureMap, "enabled"); ok {
		out.Enabled = v
	}
	if v, ok := mapString(captureMap, "directory"); ok && v != "" {
		out.Directory = v
	}
	if v, ok := mapUint32(captureMap, "maximum-size"); ok {
		if v < MinimumCaptureSize || v > MaximumCaptureSize {
			return peerRefusalf(peerName, "capture maximum-size must be %d-%d megabytes, got %d", MinimumCaptureSize, MaximumCaptureSize, v)
		}
		out.MaximumSize = v
	}
	if v, ok := mapString(captureMap, "on-limit"); ok && v != "" {
		switch v {
		case "rotate":
			out.OnLimit = CaptureLimitRotate
		case "stop":
			out.OnLimit = CaptureLimitStop
		default:
			return peerRefusalf(peerName, "capture on-limit must be rotate or stop, got %q", v)
		}
	}
	if out.Enabled && out.Directory == "" {
		return peerRefusalf(peerName, "capture is enabled but its directory is empty")
	}
	if out.Enabled && out.MaximumSize == 0 {
		return peerRefusalf(peerName, "capture is enabled but its maximum-size is zero")
	}
	return nil
}

// parseTTLSettings decodes one `bgp peer connection ttl { ... }` block.
// RFC 5082 Section 3: "The TTL field in all IP packets used for
// transmission of messages associated with GTSM-enabled protocol sessions
// MUST be set to 255." The `max` leaf is the hop-count form used by
// ExaBGP ttl-security: max N derives OutTTL=255 and MinTTL=255-N+1.
func parseTTLSettings(peerName string, ttlMap map[string]any) (uint8, uint8, error) {
	maxTTL, hasMax, err := parseTTLValue(peerName, ttlMap, "max")
	if err != nil {
		return 0, 0, err
	}
	setTTL, hasSet, err := parseTTLValue(peerName, ttlMap, "set")
	if err != nil {
		return 0, 0, err
	}
	minTTL, hasMin, err := parseTTLValue(peerName, ttlMap, "min")
	if err != nil {
		return 0, 0, err
	}
	if hasMax && (hasSet || hasMin) {
		return 0, 0, peerRefusalf(peerName, "ttl max cannot be combined with ttl set or ttl min")
	}
	if hasMax {
		return 255, uint8(256 - int(maxTTL)), nil
	}
	return setTTL, minTTL, nil
}

func parseTTLValue(peerName string, ttlMap map[string]any, key string) (uint8, bool, error) {
	raw, ok := mapString(ttlMap, key)
	if !ok {
		return 0, false, nil
	}
	n, err := strconv.ParseUint(raw, 10, 8)
	if err != nil {
		return 0, false, peerRefusalf(peerName, "ttl %s must be in range 0..255", key)
	}
	if n == 0 {
		return 0, false, nil
	}
	return uint8(n), true, nil
}

// parseBFDSettings decodes one `bgp peer connection bfd { ... }` block
// into a BFDSettings struct. Unknown mode values and illegal multi-hop
// min-ttl=0 are rejected. Enabled defaults to true to match the YANG
// default. See rules/config-design.md -- fail on unknown keys.
func parseBFDSettings(peerName string, bfdMap map[string]any) (*BFDSettings, error) {
	bs := &BFDSettings{Enabled: true}
	if v, ok := mapBool(bfdMap, "enabled"); ok {
		bs.Enabled = v
	}
	if mode, ok := mapString(bfdMap, "mode"); ok && mode != "" {
		switch mode {
		case "single-hop":
			bs.MultiHop = false
		case "multi-hop":
			bs.MultiHop = true
		}
		if mode != "single-hop" && mode != "multi-hop" {
			return nil, peerRefusalf(peerName, "invalid bfd mode %q (expected single-hop or multi-hop)", mode)
		}
	}
	if v, ok := mapString(bfdMap, "profile"); ok {
		bs.Profile = v
	}
	if v, ok := mapUint8(bfdMap, "min-ttl"); ok {
		if bs.MultiHop && v == 0 {
			return nil, peerRefusalf(peerName, "bfd min-ttl must be non-zero for multi-hop mode")
		}
		bs.MinTTL = v
	}
	if v, ok := mapString(bfdMap, "interface"); ok {
		bs.Interface = v
	}
	if v, ok := mapBool(bfdMap, "strict"); ok {
		bs.Strict = v
	}
	// draft-ietf-idr-bgp-bfd-strict-mode Section 3, attribute 18: BfdHoldTime
	// "default value for this attribute is 30 seconds and is user
	// configurable". The range is enforced here as well as in YANG, because a
	// PeerSettings built by a caller that did not go through the schema (a
	// test, a dynamic-group template) reaches this function too.
	if v, ok := mapUint32(bfdMap, "hold-time"); ok {
		if v == 0 || v > math.MaxUint16 {
			return nil, peerRefusalf(peerName, "bfd hold-time %d out of range (1-65535 seconds)", v)
		}
		bs.HoldTime = uint16(v)
	}
	// draft-ietf-idr-bgp-bfd-strict-mode Section 10: "the locally configured
	// BFD hold-down interval". The draft names no default and no range, so the
	// leaf takes the whole uint32 and zero means no hold-down at all.
	if v, ok := mapUint32(bfdMap, "hold-down"); ok {
		bs.HoldDown = v
	}
	return bs, nil
}

// validateBFDHoldDown refuses a hold-down interval the peer's own hold time
// cannot cover.
//
// While the interval is served the session sits in OpenConfirm. It sends
// KEEPALIVEs, so the far end's hold timer does not run out. Ze's own can: an
// UPDATE from an Established peer stays unread until the interval ends
// (awaitBFDHoldDownRelease), and so do the KEEPALIVEs behind it.
// draft-ietf-idr-bgp-bfd-strict-mode Section 10 states the requirement and
// leaves it to the operator: "the
// negotiated BGP holdtime SHOULD be long enough to account for the time between
// the BGP FSM reaching the OpenConfirm state, the BFD hold-down interval, and
// any delay for the BFD session being initiated. Failure to do so can result in
// the BGP speaker that has transitioned to the Established state expiring its
// BGP holdtime and closing the connection."
//
// The NEGOTIATED hold time is not knowable at config time, and the configured
// one is its ceiling: the negotiated value is the smaller of the two ends (RFC
// 4271 Section 4.2), so an interval that already exceeds the local configured
// value cannot fit any non-zero negotiated value. That is the part a config
// check can decide.
//
// A hold time of zero is the exception: the HoldTimer is then not started (RFC
// 4271 Section 8.2.2), so it bounds nothing. A configured zero is accepted. A
// peer can also offer zero when the configured value is not zero. Ze cannot know
// that here, so it refuses an interval that such a peer would allow.
func validateBFDHoldDown(peerName string, bfd *BFDSettings, holdTime time.Duration) error {
	if bfd == nil || !bfd.Enabled || !bfd.Strict || bfd.HoldDown == 0 || holdTime == 0 {
		return nil
	}
	holdDown := time.Duration(bfd.HoldDown) * time.Millisecond
	if holdDown < holdTime {
		return nil
	}
	return peerRefusalf(peerName, "bfd hold-down %s is not shorter than the hold time %s, so Ze's own hold timer can end the session before the interval does; set hold-down below the hold time, or raise the hold time", holdDown, holdTime)
}

// Globals holds the BGP-wide defaults a configuration declares: the global
// router-id, the global local AS, the graceful-shutdown stop-drain wait, and
// the shared router-id policy.
// A peer inherits router-id and local AS unless it sets its own. Zero means
// the configuration declares no global value (or stop-drain disabled).
type Globals struct {
	RouterID           uint32
	LocalAS            uint32
	DrainOnShutdownSec uint32
	SharedRouterID     SharedRouterIDPolicy
}

// GlobalsFromTree reads the global defaults from a BGP config tree. The global
// local AS sits under bgp > session > asn > local, the router-id at bgp >
// router-id, drain-on-shutdown at bgp > drain-on-shutdown, and the shared
// router-id policy at bgp > session > allow-shared-router-id. All are
// optional. An invalid router-id or policy, or an out-of-budget
// drain-on-shutdown, is an error.
func GlobalsFromTree(bgpTree map[string]any) (Globals, error) {
	var globals Globals
	if sessionMap, ok := mapMap(bgpTree, "session"); ok {
		if asnMap, ok := mapMap(sessionMap, "asn"); ok {
			globals.LocalAS, _ = mapUint32(asnMap, "local")
		}
		policy, err := parseSharedRouterID(sessionMap)
		if err != nil {
			return Globals{}, err
		}
		globals.SharedRouterID = policy
	}

	drainSec, err := parseDrainOnShutdown(bgpTree)
	if err != nil {
		return Globals{}, err
	}
	globals.DrainOnShutdownSec = drainSec

	v, ok := mapString(bgpTree, "router-id")
	if !ok {
		return globals, nil
	}
	id, err := parseRouterID(v)
	if err != nil {
		return Globals{}, fmt.Errorf("bgp: %w", err)
	}
	globals.RouterID = id
	return globals, nil
}

// parseDrainOnShutdown parses and bounds `bgp drain-on-shutdown` against the
// BGP drain budget (rpc.DrainCeilingSeconds). The YANG leaf admits the full
// uint32 range; commit verification and startup enforce the plugin budget here
// without duplicating the daemon ceiling constant in YANG (AC-5).
// RFC 8326 Section 4.3: "BGP Implementers SHOULD provide configuration knobs that utilize the GRACEFUL_SHUTDOWN community to inform BGP neighbors in preparation for an impending neighbor shutdown."
func parseDrainOnShutdown(bgpTree map[string]any) (uint32, error) {
	if bgpTree == nil {
		return 0, nil
	}
	raw, present := bgpTree["drain-on-shutdown"]
	// refuse-by-default: guards GlobalsFromTree -- omitted drain-on-shutdown uses YANG default 0 (disabled)
	if !present {
		return 0, nil
	}
	val, ok := parseUint32Value(raw)
	if !ok {
		var tb textbuf.Buffer
		return 0, opererr.New(
			"bgp drain-on-shutdown must be a whole number of seconds between 0 and 4294967295",
			"An out-of-range or non-numeric wait cannot bound the shutdown drain.",
			tb.Str("set bgp drain-on-shutdown ").Int(rpc.DrainCeilingSeconds).String(),
		)
	}
	if val > uint32(rpc.DrainCeilingSeconds) {
		var tb textbuf.Buffer
		what := tb.Str("bgp drain-on-shutdown ").Uint32(val).
			Str(" exceeds the BGP drain budget of ").Int(rpc.DrainCeilingSeconds).Str(" seconds").String()
		why := tb.Reset().Str("The daemon bounds the stop drain to ").Int(rpc.DrainCeilingSeconds).
			Str(" seconds so the supervisor does not kill Ze before teardown finishes.").String()
		fix := tb.Reset().Str("set bgp drain-on-shutdown ").Int(rpc.DrainCeilingSeconds).String()
		return 0, opererr.New(what, why, fix)
	}
	return val, nil
}

func parseUint32Value(raw any) (uint32, bool) {
	switch v := raw.(type) {
	case string:
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return 0, false
		}
		return uint32(n), true
	case uint32:
		return v, true
	case uint64:
		if v > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	case int:
		if v < 0 {
			return 0, false
		}
		if int64(v) > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	case int64:
		if v < 0 {
			return 0, false
		}
		if v > math.MaxUint32 {
			return 0, false
		}
		return uint32(v), true
	case float64:
		if math.IsNaN(v) {
			return 0, false
		}
		if math.IsInf(v, 0) {
			return 0, false
		}
		if v < 0 {
			return 0, false
		}
		if v > math.MaxUint32 {
			return 0, false
		}
		if math.Trunc(v) != v {
			return 0, false
		}
		return uint32(v), true
	default:
		return 0, false
	}
}

// PeersFromTree parses all peer settings from a bgp subtree (map[string]any).
// The tree should be the "bgp" block from a resolved config, with templates
// already applied and flattened via Tree.ToMap().
// Returns the list of PeerSettings and an error if any peer fails to parse.
//
// Global local > as and router-id are optional defaults. Each peer can override
// them or provide its own. If neither global nor peer-level local as is set,
// parsePeerFromTree returns an error for that peer.
func PeersFromTree(bgpTree map[string]any) ([]*PeerSettings, error) {
	peers, _, err := PeersAndSkippedFromTree(bgpTree)
	return peers, err
}

// PeersAndSkippedFromTree is PeersFromTree that also answers the peers it
// skipped as incomplete, each with its reason, in name order. It is the one
// peer parser: PeersFromTree is this walk with the skipped list dropped, so a
// caller that reports skipped peers sees exactly the set the daemon skips.
func PeersAndSkippedFromTree(bgpTree map[string]any) ([]*PeerSettings, []SkippedPeer, error) {
	// Extract global defaults (both optional -- peers can provide their own).
	globals, err := GlobalsFromTree(bgpTree)
	if err != nil {
		return nil, nil, err
	}
	localAS, routerID := globals.LocalAS, globals.RouterID

	// Parse peers. Key is now peer name (not IP address).
	//
	// Read the raw value rather than mapMap: mapMap answers "key absent" and
	// "key present, wrong type" with the same false, and the two mean opposite
	// things here. Absent is a config that states no peers. Wrong type is a
	// config this parser cannot read, and answering it with (nil, nil) would
	// report success with an empty peer set, which ApplyConfigDiff reconciles
	// by tearing every session down (ai/rules/evidence.md: a zero that reads
	// as a valid answer).
	peerSection, ok := bgpTree[configListNamePeer]
	if !ok {
		return nil, nil, nil
	}
	peerMap, ok := peerSection.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("invalid peer section type: %T", peerSection)
	}

	peerNames := make([]string, 0, len(peerMap))
	for peerName := range peerMap {
		peerNames = append(peerNames, peerName)
	}
	slices.Sort(peerNames)

	var peers []*PeerSettings
	var skipped []SkippedPeer
	for _, peerName := range peerNames {
		val := peerMap[peerName]
		peerTree, ok := val.(map[string]any)
		if !ok {
			return nil, nil, peerRefusalf(peerName, "invalid config (expected map)")
		}
		ps, err := parsePeerFromTree(peerName, peerTree, localAS, routerID)
		if err != nil {
			if errors.Is(err, ErrIncompleteConfig) {
				// Keep this peer's reason and fix for doctor and config
				// validation while the parser builds the remaining peers.
				fix := incompleteFix(err)
				reactorLogger().Error("skipping incomplete peer: it is not started", "peer", peerName, "error", err,
					"code", CodeDoctorBGPPeerIncomplete, "fix", fix)
				skipped = append(skipped, SkippedPeer{Name: peerName, Reason: incompleteReason(err), Fix: fix})
				continue
			}
			return nil, nil, err
		}

		// The peer name is the list key itself.
		ps.Name = peerName

		// Extract group name (set by ResolveBGPTree).
		if groupName, ok := mapString(peerTree, "group-name"); ok {
			ps.GroupName = groupName
		}
		assignPeerBusPaths(ps)

		peers = append(peers, ps)
	}

	return peers, skipped, nil
}

// incompleteReason answers the missing setting of an incomplete peer's error.
func incompleteReason(err error) string {
	if incomplete, ok := errors.AsType[*IncompletePeerError](err); ok {
		return incomplete.Reason
	}
	return err.Error()
}

// incompleteFix answers the command that completes an incomplete peer: the
// IncompletePeerError's own, or `ze config validate`, which lists every gap,
// for another incomplete answer.
func incompleteFix(err error) string {
	incomplete, ok := errors.AsType[*IncompletePeerError](err)
	if !ok {
		return "ze config validate"
	}
	if incomplete.Fix == "" {
		return "ze config validate"
	}
	return incomplete.Fix
}

// applyNegotiationConfig parses the two `session` blocks that decide what this
// speaker offers in its OPEN and what it demands of the peer's: `family`
// (RFC 4760 Multiprotocol capabilities, plus the per-family prefix limits of
// RFC 4486 and default-originate) and `capability`. A nil sessionMap is a peer
// that configured neither, and it is not an error.
//
// Two callers reach it, and they are the two ways a PeerSettings is built: the
// statically configured peer (parsePeerFromTree, above) and the dynamic group
// template (buildDynamicGroupSettings, ../config/peers.go). It is exported for
// the second one, which lives in another package.
//
// A builder that skips it produces settings with no Multiprotocol capability at
// all. The session still establishes, negotiates an EMPTY family set, and then
// carries nothing: sendInitialRoutes (peer_initial_sync.go) sends one End-of-RIB
// per NEGOTIATED family and every forwarded route is dropped as
// family-not-negotiated. That is what the dynamic path did until 2026-08-13.
func applyNegotiationConfig(peerName string, sessionMap map[string]any, ps *PeerSettings) error {
	if sessionMap == nil {
		return nil
	}
	if err := parseFamiliesFromTree(sessionMap, ps); err != nil {
		return peerRefusal(peerName, err)
	}
	if err := parseCapabilitiesFromTree(sessionMap, ps); err != nil {
		return peerRefusalf(peerName, "capability %w", err)
	}
	ps.RetentionScopes = retention.ScopesIn(map[string]any{"session": sessionMap})
	return nil
}

// parseFamiliesFromTree parses address family configuration from the tree.
// Builds Multiprotocol capabilities, tracks required/ignore families,
// and extracts per-family prefix limits (RFC 4486).
func parseFamiliesFromTree(tree map[string]any, ps *PeerSettings) error {
	familyMap, ok := mapMap(tree, "family")
	if !ok {
		return nil
	}

	// Sort family keys for deterministic capability ordering in OPEN messages.
	// Go maps have random iteration order; without sorting, the OPEN message
	// would encode multiprotocol capabilities in non-deterministic order.
	familyKeys := make([]string, 0, len(familyMap))
	for key := range familyMap {
		familyKeys = append(familyKeys, key)
	}
	slices.Sort(familyKeys)

	for _, key := range familyKeys {
		val := familyMap[key]

		// Handle ignore-mismatch option.
		if key == "ignore-mismatch" {
			switch v := val.(type) {
			case string:
				ps.IgnoreFamilyMismatch = v == valTrue || v == valEnable
			case map[string]any:
				// List entry: mode may be set, or key-only means enable.
				if mode, ok := mapString(v, "mode"); ok {
					ps.IgnoreFamilyMismatch = mode == valTrue || mode == valEnable
				} else {
					ps.IgnoreFamilyMismatch = true
				}
			}
			continue
		}

		// Parse family: key is "afi/safi", val is mode string or list entry map.
		parts := strings.SplitN(key, "/", 2)
		if len(parts) != 2 {
			return fmt.Errorf("invalid family key %q: expected afi/safi format", key)
		}

		modeStr := ""
		var familyEntryMap map[string]any
		switch v := val.(type) {
		case string:
			modeStr = v
		case map[string]any:
			familyEntryMap = v
			// List entry: extract mode from map.
			if mode, ok := mapString(v, "mode"); ok {
				modeStr = mode
			}
		}
		mode := parseFamilyMode(modeStr)

		// Skip disabled families.
		if mode == familyModeDisable {
			continue
		}

		// Parse to capability types.
		fam, ok := config.LookupConfigFamily(key)
		if !ok {
			return fmt.Errorf("unknown address family %q", key)
		}

		ps.Capabilities = append(ps.Capabilities, &capability.Multiprotocol{
			AFI:  fam.AFI,
			SAFI: fam.SAFI,
		})

		if mode == familyModeRequire {
			ps.RequiredFamilies = append(ps.RequiredFamilies, fam)
		}
		if mode == familyModeIgnore {
			ps.IgnoreFamilies = append(ps.IgnoreFamilies, fam)
		}

		// RFC 4486: Extract per-family prefix limits.
		if err := parsePrefixLimitFromFamily(key, familyEntryMap, ps); err != nil {
			return err
		}
		if ps.PrefixFamilies == nil {
			ps.PrefixFamilies = make(map[string]capability.Family)
		}
		ps.PrefixFamilies[key] = fam

		// Default-originate: per-family default route origination.
		if familyEntryMap != nil {
			if v, ok := mapBool(familyEntryMap, "default-originate"); ok && v {
				if ps.DefaultOriginate == nil {
					ps.DefaultOriginate = make(map[string]bool)
				}
				ps.DefaultOriginate[key] = true
				if filterName, ok := mapString(familyEntryMap, "default-originate-filter"); ok {
					if ps.DefaultOriginateFilter == nil {
						ps.DefaultOriginateFilter = make(map[string]string)
					}
					ps.DefaultOriginateFilter[key] = filterName
				}
			}
		}
	}

	return nil
}

// familyMode represents the negotiation mode for an address family.
type familyMode int

const (
	familyModeEnable familyMode = iota
	familyModeDisable
	familyModeRequire
	familyModeIgnore
)

// parseFamilyMode parses a family mode string.
// Empty string or "true"/"enable" means enabled.
// Unrecognized values default to enable (lenient parsing).
func parseFamilyMode(s string) familyMode {
	switch strings.ToLower(s) {
	case "", valTrue, valEnable:
		return familyModeEnable
	case valFalse, valDisable:
		return familyModeDisable
	case valRequire:
		return familyModeRequire
	case "ignore":
		return familyModeIgnore
	}
	return familyModeEnable
}

// parsePeerBusFromTree parses the peer's resolved `bus { ... }` filter block
// and records its canonical bus participant path and parent group path.
func parsePeerBusFromTree(name string, tree map[string]any, ps *PeerSettings) error {
	groupName, _ := mapString(tree, "group-name")
	var tb textbuf.Buffer
	switch {
	case groupName != "" && name != "":
		ps.BusPath = tb.Str("/bgp/group/").Str(groupName).Str("/peer/").Str(name).String()
		ps.BusGroupPath = "/bgp/group/" + groupName
	case name != "":
		ps.BusPath = tb.Str("/bgp/peer/").Str(name).String()
	case ps.Address.IsValid():
		ps.BusPath = tb.Str("/bgp/ip/").Addr(ps.Address).String()
	}

	busMap, ok := mapMap(tree, "bus")
	if !ok {
		return nil
	}
	source := ps.BusPath + " > bus"
	blk, err := plugin.ParseBusBlockFromMap(busMap, source)
	if err != nil {
		return err
	}
	ps.Bus = blk
	if !blk.IsEmpty() {
		ps.BusOrigin = busgraph.BusOriginWritten
		ps.BusSource = source
	}
	return nil
}

// assignPeerBusPaths ensures ps.BusPath and ps.BusGroupPath match ps.Name and
// ps.GroupName once PeersAndSkippedFromTree finishes populating both. Both paths
// stay relative to the BGP block (blockPeerPath).
func assignPeerBusPaths(ps *PeerSettings) {
	if ps == nil {
		return
	}
	ps.BusPath = blockPeerPath(ps)
	ps.BusGroupPath = blockGroupPath(ps)
	if !ps.Bus.IsEmpty() && ps.BusSource == "" && ps.BusPath != "" {
		ps.BusSource = ps.BusPath + " > bus"
	}
}

// --- Map navigation helpers ---

// mapString extracts a string value from a map.
func mapString(m map[string]any, key string) (string, bool) {
	v, ok := m[key]
	if !ok {
		return "", false
	}
	s, ok := v.(string)
	return s, ok
}

// mapUint32 extracts a uint32 value from a map (stored as string).
func mapUint32(m map[string]any, key string) (uint32, bool) {
	s, ok := mapString(m, key)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 32)
	if err != nil {
		return 0, false
	}
	return uint32(n), true
}

// mapBool extracts a boolean value from a map (stored as string "true"/"false" or "1"/"0").
func mapBool(m map[string]any, key string) (bool, bool) {
	s, ok := mapString(m, key)
	if !ok {
		return false, false
	}
	return s == valTrue || s == "1", true
}

// mapUint8 extracts a uint8 value from a map (stored as string).
// Returns (0, false) when the key is missing or the value does not
// fit in a uint8. Used for YANG leaves like bfd.min-ttl.
func mapUint8(m map[string]any, key string) (uint8, bool) {
	s, ok := mapString(m, key)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 8)
	if err != nil {
		return 0, false
	}
	return uint8(n), true
}

// mapUint16 extracts a uint16 value from a map (stored as string).
func mapUint16(m map[string]any, key string) (uint16, bool) {
	s, ok := mapString(m, key)
	if !ok {
		return 0, false
	}
	n, err := strconv.ParseUint(s, 10, 16)
	if err != nil {
		return 0, false
	}
	return uint16(n), true
}

// mapMap extracts a nested map from a map.
func mapMap(m map[string]any, key string) (map[string]any, bool) {
	v, ok := m[key]
	if !ok {
		return nil, false
	}
	sub, ok := v.(map[string]any)
	return sub, ok
}

// flexString extracts a string from a flex field (can be string or map).
// Returns the string value, or empty string if it's a map or not present.
func flexString(m map[string]any, key string) string {
	v, ok := m[key]
	// refuse-by-default: guards parseAddPathDirection -- an absent direction selects AddPathNone.
	if !ok {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// parseRouterID converts a `router-id` leaf value into a BGP Identifier.
//
// RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet, unsigned, non-zero integer."
// A speaker configured with 0.0.0.0 has every OPEN it sends answered with Bad BGP
// Identifier by any peer implementing Section 2.2 -- which is exactly what ze does on
// receive (session_open_validation.go) -- so the config is rejected rather than run as
// sessions that cannot come up.
//
// One helper for the global leaf and the per-peer override so the two cannot drift
// apart. The returned error is unscoped: each caller wraps it with the config location
// it read the leaf from.
func parseRouterID(value string) (uint32, error) {
	rid, err := netip.ParseAddr(value)
	if err != nil {
		return 0, fmt.Errorf("invalid router-id: %w", err)
	}

	id := ipToUint32(rid)
	if id == 0 {
		return 0, fmt.Errorf("invalid router-id %s: RFC 6286 Section 2.1 requires a non-zero BGP Identifier", value)
	}
	return id, nil
}

// ipToUint32 converts an IPv4 address to uint32.
func ipToUint32(ip netip.Addr) uint32 {
	if !ip.Is4() {
		return 0
	}
	b := ip.As4()
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

// mapToJSON converts a map to a JSON string.
// Returns empty string if the map is nil or marshaling fails.
func mapToJSON(m map[string]any) string {
	if len(m) == 0 {
		return ""
	}
	data, err := json.Marshal(m)
	// refuse-by-default: guards parsePeerSettings -- unmarshalable map yields empty JSON so callers fall back to default attributes.
	if err != nil {
		return ""
	}
	return string(data)
}
