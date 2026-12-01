// Design: docs/architecture/doctor-and-health-checks.md -- BGP problems the configuration alone shows
// Overview: register_config_findings.go -- registers configFindingCodes
// Related: doctor_codes.go -- the reactor's other doctor codes and their metadata
// Related: peer_forward_facts.go -- rsRelaySendProcessName, rsRelayReceiveGranted, reportRSRelayGrants
// Related: session_prefix.go -- isPrefixDataStale, prefixRefreshFix
// Related: peer_initial_sync.go -- defaultOriginateChain
// Related: listen_refusal.go -- peerListenOwner
//
// Each function here answers one problem class from a peer's or a dynamic
// group's settings, worded once. The post-config checks of bgp/config report
// these findings in `ze doctor`, and the reactor's own log lines and
// predicates are the same functions, so doctor and the daemon never disagree
// about which peer is at fault or what fixes it.

package reactor

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/ze-software/ze/internal/component/bgp/policychain"
	"github.com/ze-software/ze/internal/component/plugin"
	"github.com/ze-software/ze/internal/component/plugin/registry"
	pluginserver "github.com/ze-software/ze/internal/component/plugin/server"
	bgpevents "github.com/ze-software/ze/internal/core/bgp/events"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/events"
	"github.com/ze-software/ze/internal/core/textbuf"
)

const (
	// CodeDoctorBGPPeerIncomplete is a configured peer the engine skips because
	// its resolved configuration lacks a setting a session needs (C13).
	CodeDoctorBGPPeerIncomplete = "doctor-bgp-peer-incomplete"
	// CodeDoctorBGPDynamicPeerRefused is a dynamic group whose members cannot
	// be built, or a member refused at accept (C14).
	CodeDoctorBGPDynamicPeerRefused = "doctor-bgp-dynamic-peer-refused"
	// CodeDoctorBGPBFDEBGPNoAuth is BFD advising an EBGP session with no BFD
	// authentication (C21).
	CodeDoctorBGPBFDEBGPNoAuth = "doctor-bgp-bfd-ebgp-no-auth"
	// CodeDoctorBGPRouteServerNotAttached is an rs-fast-path peer whose bus
	// block withholds a grant the route-server fast path needs (C27).
	CodeDoctorBGPRouteServerNotAttached = "doctor-bgp-route-server-not-attached"

	// rsRelayProcessUnknown names the route-server process in a fix when no
	// process linked to the peer, and no registration, declares the relay.
	rsRelayProcessUnknown = "<route-server process>"
)

// configFindingCodes is the explanation metadata of the codes above.
var configFindingCodes = []diagnostic.CodeMeta{
	{
		Code:  CodeDoctorBGPPeerIncomplete,
		Title: "BGP peer not started: its configuration is incomplete",
		Description: "A configured peer lacks a setting every session needs (the remote AS, the remote address, the local AS) " +
			"or names `ip dynamic`, which only a group may carry. Ze starts without the peer and refuses a reload " +
			"that carries it. Remedy: set the missing value the finding names, or delete the entry.",
		Examples: []string{"ze doctor --json", "ze show diagnostic " + CodeDoctorBGPPeerIncomplete},
	},
	{
		Code:  CodeDoctorBGPDynamicPeerRefused,
		Title: "BGP dynamic group member refused",
		Description: "A dynamic group cannot build the sessions of the connections it accepts: no router-id is configured " +
			"for its members, the group holds max-peers members already, or a member's settings do not build. " +
			"Each refused connection is closed. Remedy: the command the finding names.",
		Examples: []string{"ze doctor --json", "ze show diagnostic " + CodeDoctorBGPDynamicPeerRefused},
	},
	{
		Code:  CodeDoctorBGPBFDEBGPNoAuth,
		Title: "BFD on an EBGP peer without authentication",
		Description: "BFD advises an EBGP session and its profile carries no authentication. RFC 5882 Section 10.2: " +
			"\"BFD authentication SHOULD be used and is strongly encouraged.\" An unauthenticated BFD Down from a " +
			"spoofed source tears the BGP session down. Remedy: add `auth` to the BFD profile the peer uses.",
		Examples: []string{"ze doctor --json", "ze show diagnostic " + CodeDoctorBGPBFDEBGPNoAuth},
	},
	{
		Code:  CodeDoctorBGPRouteServerNotAttached,
		Title: "Route-server fast path not granted on a peer",
		Description: "A peer runs the route-server fast path (`behavior rs-fast-path`) and its bus block withholds a grant " +
			"the route server needs: the peer's received UPDATEs reach no relay, or the relay may not send UPDATEs to it. " +
			"The fast path then skips the peer without a word per UPDATE. Remedy: the bus grant the finding names.",
		Examples: []string{"ze doctor --json", "ze show diagnostic " + CodeDoctorBGPRouteServerNotAttached},
	},
}

// ConfigFinding is one problem the configuration alone shows for a peer or a
// dynamic group, worded once for `ze doctor` and the daemon's log line.
type ConfigFinding struct {
	Code    string
	Subject string // the peer or group as its configuration names it (peerListenOwner)
	Message string // what is wrong and why, without the subject
	Fix     string // the one command that fixes it
}

// PrefixStaleFindings answers one finding per family of s whose prefix limit
// data is older than stalenessThreshold at now, in family order, judged by
// isPrefixDataStale, the verdict the daemon's prefix-stale raise uses. A peer
// with no address (a dynamic group's template) answers none: its members are
// raised by address when they are added.
func PrefixStaleFindings(s *PeerSettings, now time.Time) []ConfigFinding {
	if !s.Address.IsValid() {
		return nil
	}
	var findings []ConfigFinding
	for _, fam := range slices.Sorted(maps.Keys(s.PrefixUpdated)) {
		updated := s.PrefixUpdated[fam]
		if !isPrefixDataStale(updated, now) {
			continue
		}
		var tb textbuf.Buffer
		findings = append(findings, ConfigFinding{
			Code:    CodeDoctorBGPPrefixStale,
			Subject: peerListenOwner(s),
			Message: tb.Str("prefix limit data for ").Str(fam).Str(" was updated ").Str(updated).
				Str(", over 180 days ago, so its prefix maximum may no longer match what the peer announces").String(),
			Fix: prefixRefreshFix(s.Address.String()),
		})
	}
	return findings
}

// DefaultOriginateShapeFindings answers one finding per family of s whose
// default-originate filter the configuration alone shows cannot gate the
// default route: a reference that is not `<plugin>:<filter>`, a filter that
// declares the raw read (filters.FilterReadsRaw, the predicate
// defaultOriginateRejectsRawFilter applies), or a chain defaultOriginateChain
// does not compile. The daemon fails each closed and never sends the route.
func DefaultOriginateShapeFindings(s *PeerSettings, filters filterRawInfo) []ConfigFinding {
	var findings []ConfigFinding
	for _, fam := range slices.Sorted(maps.Keys(s.DefaultOriginateFilter)) {
		ref := s.DefaultOriginateFilter[fam]
		if ref == "" {
			continue
		}
		if !s.DefaultOriginate[fam] {
			continue
		}
		why := defaultOriginateShapeRefusal(s, ref, filters)
		if why == "" {
			continue
		}
		var msg, fix textbuf.Buffer
		owner := peerListenOwner(s)
		findings = append(findings, ConfigFinding{
			Code:    CodeDoctorBGPDefaultOriginateNotSent,
			Subject: owner,
			Message: msg.Str("default-originate for ").Str(fam).Str(" is never sent: its filter ").Str(ref).
				Str(" ").Str(why).String(),
			Fix: fix.Str("set ").Str(owner).Str(" session family ").Str(fam).
				Str(" default-originate-filter <plugin>:<filter>").String(),
		})
	}
	return findings
}

// defaultOriginateShapeRefusal answers why ref cannot gate a default route,
// or "" when its shape can.
func defaultOriginateShapeRefusal(s *PeerSettings, ref string, filters filterRawInfo) string {
	pluginName, memberName, ok := strings.Cut(ref, ":")
	if !ok {
		return "is not a <plugin>:<filter> reference"
	}
	if filters.FilterReadsRaw(pluginName, memberName) {
		return "reads the raw UPDATE, and a locally originated default route can only be judged on route fields"
	}
	if _, err := defaultOriginateChain(s.ExportPolicy, policychain.Member{Name: memberName, Plugin: pluginName}); err != nil {
		var tb textbuf.Buffer
		return tb.Str("does not compile into the export chain: ").Err(err).String()
	}
	return ""
}

// DynamicGroupRefusalFinding answers the finding of a dynamic group whose
// members cannot be built because no router-id reaches them, globally or on
// the group. RFC 6286 Section 2.1: "The BGP Identifier is a 4-octet,
// unsigned, non-zero integer that should be unique within an AS."
func DynamicGroupRefusalFinding(dg *DynamicGroupConfig) (ConfigFinding, bool) {
	if dg.Settings == nil {
		return ConfigFinding{}, false
	}
	if dg.Settings.RouterID != 0 {
		return ConfigFinding{}, false
	}
	return ConfigFinding{
		Code:    CodeDoctorBGPDynamicPeerRefused,
		Subject: "bgp group " + dg.GroupName,
		Message: "dynamic members cannot be built: no router-id is configured globally or on the group, " +
			"so every connection the group accepts is refused",
		Fix: "set bgp router-id <address>",
	}, true
}

// dynamicPeerRefusalFix answers the command that lets group dg build the
// member whose creation failed with err.
func dynamicPeerRefusalFix(dg *DynamicGroupConfig, err error) string {
	if errors.Is(err, ErrDynamicMaxPeers) {
		return "set bgp group " + dg.GroupName + " connection remote max-peers <n>"
	}
	if dg.Settings != nil && dg.Settings.RouterID == 0 {
		return "set bgp router-id <address>"
	}
	return "ze doctor"
}

// BFDEBGPNoAuthFinding answers the finding of an EBGP peer that BFD advises
// with no BFD authentication. profileAuthenticated answers whether the named
// top-level BFD profile carries `auth`. An IBGP peer, and a dynamic group's
// template whose sessions are EBGP or IBGP by the AS each OPEN carries, answer
// none.
//
// RFC 5882 Section 10.2: "BFD authentication SHOULD be used and is strongly
// encouraged."
func BFDEBGPNoAuthFinding(s *PeerSettings, profileAuthenticated func(profile string) bool) (ConfigFinding, bool) {
	if s.BFD == nil {
		return ConfigFinding{}, false
	}
	if !s.BFD.Enabled {
		return ConfigFinding{}, false
	}
	if s.PeerAS == 0 {
		return ConfigFinding{}, false
	}
	if !s.IsEBGP() {
		return ConfigFinding{}, false
	}
	owner := peerListenOwner(s)
	if s.BFD.Profile == "" {
		return ConfigFinding{
			Code:    CodeDoctorBGPBFDEBGPNoAuth,
			Subject: owner,
			Message: "BFD advises this EBGP session with no profile, so its packets carry no authentication " +
				"(RFC 5882 Section 10.2: BFD authentication SHOULD be used)",
			Fix: "set " + owner + " bfd profile <profile-with-auth>",
		}, true
	}
	if profileAuthenticated(s.BFD.Profile) {
		return ConfigFinding{}, false
	}
	var msg textbuf.Buffer
	return ConfigFinding{
		Code:    CodeDoctorBGPBFDEBGPNoAuth,
		Subject: owner,
		Message: msg.Str("BFD advises this EBGP session through profile ").Str(s.BFD.Profile).
			Str(", which carries no auth, so a spoofed BFD Down can tear the session down ").
			Str("(RFC 5882 Section 10.2: BFD authentication SHOULD be used)").String(),
		Fix: "set bfd profile " + s.BFD.Profile + " auth type meticulous-keyed-sha1",
	}, true
}

// RSRelaySendProcess answers the first process graph permits to send
// bgp:update to the peer at peerAddr whose registration declares
// registry.RelaysOnRSFastPath and whose ClaimSessionScope matches s, or ""
// when none does. registrationName answers the registry name a process runs
// as, "" when it cannot tell: the reactor answers from its process manager
// (resolveRegistrationName), a config check from the configuration's plugin
// block. A nil graph answers "". It runs once per snapshot or check, never
// once per UPDATE.
func RSRelaySendProcess(g *pluginserver.DeliveryGraph, peerAddr string, s *PeerSettings, peerAS uint32, registrationName func(process string) string) string {
	if g == nil {
		return ""
	}
	for _, name := range g.SendersForPeer(peerAddr, bgpevents.SendUpdate) {
		if rsRelayGrantee(registrationName(name), s, peerAS) {
			return name
		}
	}
	return ""
}

// RSRelayReceiveGranted reports whether graph feeds the received UPDATEs of
// the peer at peerAddr to a process whose registration declares
// registry.RelaysOnRSFastPath and whose ClaimSessionScope matches s. A nil
// graph answers false. Like RSRelaySendProcess it runs once per snapshot or
// check.
func RSRelayReceiveGranted(g *pluginserver.DeliveryGraph, peerAddr string, s *PeerSettings, peerAS uint32, registrationName func(process string) string) bool {
	if g == nil {
		return false
	}
	bgpNS := events.LookupNamespaceID(bgpevents.Namespace)
	updateET := events.LookupEventTypeID(bgpevents.EventUpdate)
	for _, name := range g.ReceiversForPeer(peerAddr, bgpNS, updateET, events.DirReceived) {
		if rsRelayGrantee(registrationName(name), s, peerAS) {
			return true
		}
	}
	return false
}

// rsRelayGrantee reports whether the registration regName relays on the
// route-server fast path for a peer with settings s and remote AS peerAS.
func rsRelayGrantee(regName string, s *PeerSettings, peerAS uint32) bool {
	if !registry.RelaysOnRSFastPath(regName) {
		return false
	}
	return peerSettingsMatchesClaimScope(s, peerAS, registry.ClaimSessionScopeFor(regName))
}

// rsRelayProcessFor answers the process name a fix names: the route-server
// process already linked to the peer at peerAddr in graph, else the first
// registration declaring registry.RelaysOnRSFastPath.
func rsRelayProcessFor(g *pluginserver.DeliveryGraph, peerAddr string, registrationName func(process string) string) string {
	if g != nil {
		for _, name := range g.ProcessListForPeer(peerAddr) {
			if registry.RelaysOnRSFastPath(registrationName(name)) {
				return name
			}
			if registry.RelaysOnRSFastPath(name) {
				return name
			}
		}
	}
	for _, reg := range registry.All() {
		if reg.RelaysOnRSFastPath {
			return reg.Name
		}
	}
	return rsRelayProcessUnknown
}

// rsRelayGrantGap is the wording of one missing route-server grant: what the
// peer withholds, what that costs, and the bus grant that fixes it.
type rsRelayGrantGap struct {
	missing string
	effect  string
	fix     string
}

// rsRelayReceiveGap words a peer whose received UPDATEs reach no relay: its
// bus block must let it send bgp:update to the relay.
func rsRelayReceiveGap(s *PeerSettings, relay string) rsRelayGrantGap {
	return rsRelayGrantGap{
		missing: "send bgp:update (direction received)",
		effect:  "the routes this peer sends are relayed to no other peer",
		fix:     rsRelayGrantFix(peerListenOwner(s), "send", "to", s.Bus.Send, relay),
	}
}

// rsRelaySendGap words a peer the relay may not send UPDATEs to: its bus
// block must let it receive bgp:update from the relay.
func rsRelaySendGap(s *PeerSettings, relay string) rsRelayGrantGap {
	return rsRelayGrantGap{
		missing: "receive bgp:update",
		effect:  "this peer is sent no route the route server relays",
		fix:     rsRelayGrantFix(peerListenOwner(s), "receive", "from", s.Bus.Receive, relay),
	}
}

// rsRelayGrantFix answers the set that lifts the restriction block places on
// bgp:update in direction: an allow-list that leaves bgp:update out is
// widened with it, otherwise the relay joins the to or from list, which
// replaces the destinations a registration gives (docs/architecture/api/architecture.md,
// Design decisions, 2026-11-23).
func rsRelayGrantFix(owner, direction, targets string, block plugin.BusDirectionBlock, relay string) string {
	var tb textbuf.Buffer
	tb.Str("set ").Str(owner).Str(" bus ").Str(direction)
	if block.AllowPresent {
		if block.AllowNone {
			return tb.Str(" allow bgp:update").String()
		}
		if !slices.Contains(block.Allow, bgpevents.Namespace+":"+bgpevents.EventUpdate) {
			return tb.Str(" allow bgp:update").String()
		}
	}
	return tb.Byte(' ').Str(targets).Str(" /bus/endpoint/").Str(relay).String()
}

// RSRelayGrantFindings answers one finding per route-server grant an
// rs-fast-path peer withholds in graph, through the same walks the reactor's
// fast path obeys (RSRelayReceiveGranted, RSRelaySendProcess). A peer that
// does not run the fast path answers none.
func RSRelayGrantFindings(g *pluginserver.DeliveryGraph, peerAddr string, s *PeerSettings, registrationName func(process string) string) []ConfigFinding {
	if !s.RSFastPath {
		return nil
	}
	owner := peerListenOwner(s)
	var gaps []rsRelayGrantGap
	if !RSRelayReceiveGranted(g, peerAddr, s, s.PeerAS, registrationName) {
		gaps = append(gaps, rsRelayReceiveGap(s, rsRelayProcessFor(g, peerAddr, registrationName)))
	}
	if RSRelaySendProcess(g, peerAddr, s, s.PeerAS, registrationName) == "" {
		gaps = append(gaps, rsRelaySendGap(s, rsRelayProcessFor(g, peerAddr, registrationName)))
	}
	findings := make([]ConfigFinding, 0, len(gaps))
	for _, gap := range gaps {
		var msg textbuf.Buffer
		findings = append(findings, ConfigFinding{
			Code:    CodeDoctorBGPRouteServerNotAttached,
			Subject: owner,
			Message: msg.Str("runs the route-server fast path and does not grant ").Str(gap.missing).
				Str(", so ").Str(gap.effect).String(),
			Fix: gap.fix,
		})
	}
	return findings
}
