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
	"github.com/ze-software/ze/internal/component/plugin/busgraph"
	"github.com/ze-software/ze/internal/component/plugin/registry"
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
	// configured process or eligible registration declares the relay.
	rsRelayProcessUnknown = "<route-server-process>"
)

// configFindingCodes is the explanation metadata of the codes above.
var configFindingCodes = []diagnostic.CodeMeta{
	{
		Code:  CodeDoctorBGPPeerIncomplete,
		Title: "BGP peer not started: its configuration is incomplete",
		Description: "A configured peer lacks a setting every session needs (the remote AS, the remote address, the local AS) " +
			"or names `ip dynamic`, which only a group may carry. Ze starts without the peer and refuses a reload " +
			"that carries it. Remedy: set the missing value the finding names, or delete the entry.",
		Examples: []string{doctorJSONExample, "ze show diagnostic " + CodeDoctorBGPPeerIncomplete},
	},
	{
		Code:  CodeDoctorBGPDynamicPeerRefused,
		Title: "BGP dynamic group member refused",
		Description: "A dynamic group cannot build the sessions of the connections it accepts: no router-id is configured " +
			"for its members, the group holds max-peers members already, or a member's settings do not build. " +
			"Each refused connection is closed. Remedy: the command the finding names.",
		Examples: []string{doctorJSONExample, "ze show diagnostic " + CodeDoctorBGPDynamicPeerRefused},
	},
	{
		Code:  CodeDoctorBGPBFDEBGPNoAuth,
		Title: "BFD on an EBGP peer without authentication",
		Description: "BFD advises an EBGP session and its profile carries no authentication. RFC 5882 Section 10.2: " +
			"\"BFD authentication SHOULD be used and is strongly encouraged.\" An unauthenticated BFD Down from a " +
			"spoofed source tears the BGP session down. Remedy: add `auth` to the BFD profile the peer uses.",
		Examples: []string{doctorJSONExample, "ze show diagnostic " + CodeDoctorBGPBFDEBGPNoAuth},
	},
	{
		Code:  CodeDoctorBGPRouteServerNotAttached,
		Title: "Route-server fast path not granted on a peer",
		Description: "A peer runs the route-server fast path (`behavior rs-fast-path`) and its bus block withholds a grant " +
			"the route server needs: the peer's received UPDATEs reach no relay, or the relay may not send UPDATEs to it. " +
			"The fast path then skips the peer without a word per UPDATE. Remedy: the bus grant the finding names.",
		Examples: []string{doctorJSONExample, "ze show diagnostic " + CodeDoctorBGPRouteServerNotAttached},
	},
}

// ConfigFinding is one problem the configuration alone shows for a peer or a
// dynamic group, worded once for `ze doctor` and the daemon's log line.
type ConfigFinding struct {
	Code      string
	Subject   string // the peer or group as its configuration names it (peerListenOwner)
	Family    string // when a single peer can have this finding in several families
	Direction string // import or export, for a policy absence
	evidence  string // matching filter and failure, or the peer address whose limits need refreshing
	Message   string // what is wrong and why, without the subject
	Fix       string // the one command that fixes it
}

// A config and runtime row can have different wording for the same peer or
// group. The key identifies the affected setting even when two rows share a fix.
type doctorFindingKey struct{ code, subject, family, direction, evidence string }

func (f ConfigFinding) key() doctorFindingKey {
	return doctorFindingKey{code: f.Code, subject: f.Subject, family: f.Family, direction: f.Direction, evidence: f.evidence}
}

// SetDoctorConfigFindings installs the config phase's readers of the saved
// tree. The reactor uses their findings only to omit matching live subjects.
// The caller MUST install the reader before starting the reactor.
func (r *Reactor) SetDoctorConfigFindings(read func(diagnostic.DoctorCheckContext) []ConfigFinding) {
	r.doctorConfigFindings = read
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
			Code:     CodeDoctorBGPPrefixStale,
			Subject:  peerListenOwner(s),
			Family:   fam,
			evidence: s.Address.String(),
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
		var msg textbuf.Buffer
		owner := peerListenOwner(s)
		findings = append(findings, ConfigFinding{
			Code:     CodeDoctorBGPDefaultOriginateNotSent,
			Subject:  owner,
			Family:   fam,
			evidence: ref + " " + why,
			Message: msg.Str("default-originate for ").Str(fam).Str(" is never sent: its filter ").Str(ref).
				Str(" ").Str(why).String(),
			Fix: defaultOriginateFilterFix(s, fam),
		})
	}
	return findings
}

func defaultOriginateFilterFix(s *PeerSettings, fam string) string {
	var b textbuf.Buffer
	return b.Str("set ").Str(peerListenOwner(s)).Str(" session family ").Str(fam).
		Str(" default-originate-filter <plugin>:<filter>").String()
}

const (
	defaultFilterInvalid      = "is not a <plugin>:<filter> reference"
	defaultFilterRaw          = "reads the raw UPDATE, and a locally originated default route can only be judged on route fields"
	defaultFilterCompileError = "does not compile into the export chain: "
)

// defaultOriginateShapeRefusal answers why ref cannot gate a default route,
// or "" when its shape can.
func defaultOriginateShapeRefusal(s *PeerSettings, ref string, filters filterRawInfo) string {
	pluginName, memberName, ok := strings.Cut(ref, ":")
	if !ok {
		return defaultFilterInvalid
	}
	if filters.FilterReadsRaw(pluginName, memberName) {
		return defaultFilterRaw
	}
	if _, err := defaultOriginateChain(s.ExportPolicy, policychain.Member{Name: memberName, Plugin: pluginName}); err != nil {
		var tb textbuf.Buffer
		return tb.Str(defaultFilterCompileError).Err(err).String()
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
				"(RFC 5882 Section 10.2). Use the type, key ID and shared key agreed with the peer. " +
				"If a profile already has those settings, use its name in the final command alone.",
			Fix: bfdProfileAuthFix("<new-profile>") + "\nset " + owner + " connection bfd profile <new-profile>",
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
			Str("(RFC 5882 Section 10.2). Use the type, key ID and shared key agreed with the peer. ").
			Str("Every session using this profile will use those settings.").String(),
		Fix: bfdProfileAuthFix(s.BFD.Profile),
	}, true
}

// Each line supplies a mandatory leaf in the same candidate. The operator
// supplies the remote peer's values and the diagnostic never reads a key.
func bfdProfileAuthFix(profile string) string {
	path := "set bfd profile " + profile + " auth "
	return path + "type <peer-auth-type>\n" +
		path + "key-id <peer-key-id>\n" +
		path + "secret-hex <shared-key-hex>"
}

// RSRelaySendProcess answers the first process graph permits to send
// bgp:update to the peer at peerAddr whose registration declares
// registry.RelaysOnRSFastPath and whose ClaimSessionScope matches s, or ""
// when none does. registrationName answers the registry name a process runs
// as, "" when it cannot tell: the reactor answers from its process manager
// (resolveRegistrationName), a config check from the configuration's plugin
// block. A nil graph answers "". It runs once per snapshot or check, never
// once per UPDATE.
func RSRelaySendProcess(g *busgraph.DeliveryGraph, peerAddr string, s *PeerSettings, peerAS uint32, registrationName func(process string) string) string {
	if g == nil {
		return ""
	}
	inst := ""
	if s != nil {
		inst = canonicalInstance(s.NetworkInstance)
	}
	for _, name := range g.SendersForPeerInInstance(inst, peerAddr, bgpevents.SendUpdate) {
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
func RSRelayReceiveGranted(g *busgraph.DeliveryGraph, peerAddr string, s *PeerSettings, peerAS uint32, registrationName func(process string) string) bool {
	if g == nil {
		return false
	}
	inst := ""
	if s != nil {
		inst = canonicalInstance(s.NetworkInstance)
	}
	bgpNS := events.LookupNamespaceID(bgpevents.Namespace)
	updateET := events.LookupEventTypeID(bgpevents.EventUpdate)
	for _, name := range g.ReceiversForPeerInInstance(inst, peerAddr, bgpNS, updateET, events.DirReceived) {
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
// configured relay eligible for this peer when the filter cut all its edges.
// With no such endpoint, name the eligible registration to attach.
func rsRelayProcessFor(g *busgraph.DeliveryGraph, peerAddr string, s *PeerSettings, peerAS uint32, registrationName func(process string) string) string {
	if g != nil {
		inst := ""
		if s != nil {
			inst = canonicalInstance(s.NetworkInstance)
		}
		for _, name := range g.ProcessListForPeerInInstance(inst, peerAddr) {
			if rsRelayGrantee(registrationName(name), s, peerAS) {
				return name
			}
		}
		compiled := g.Compiled()
		for _, path := range compiled.Participants() {
			name := compiled.Filter(path).EndpointName
			if name != "" && rsRelayGrantee(registrationName(name), s, peerAS) {
				return name
			}
		}
	}
	for _, reg := range registry.All() {
		if reg.RelaysOnRSFastPath && peerSettingsMatchesClaimScope(s, peerAS, reg.ClaimSessionScope) {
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
		missing: "send bgp:update (direction received) to " + relay,
		effect:  "the routes this peer sends are relayed to no other peer",
		fix:     rsRelayGrantFix(s, "send", "to", s.Bus.Send, s.OwnBus.Send, relay),
	}
}

// rsRelaySendGap words a peer the relay may not send UPDATEs to: its bus
// block must let it receive bgp:update from the relay.
func rsRelaySendGap(s *PeerSettings, relay string) rsRelayGrantGap {
	return rsRelayGrantGap{
		missing: "receive bgp:update from " + relay,
		effect:  "this peer is sent no route the route server relays",
		fix:     rsRelayGrantFix(s, "receive", "from", s.Bus.Receive, s.OwnBus.Receive, relay),
	}
}

// rsRelayGrantFix answers the set that lifts the restriction block places on
// bgp:update in direction: an allow-list that leaves bgp:update out is
// widened with it, otherwise the relay joins the to or from list, which
// replaces the destinations a registration gives (docs/architecture/api/architecture.md,
// Design decisions, 2026-11-23).
func rsRelayGrantFix(s *PeerSettings, direction, targets string, block, own plugin.BusDirectionBlock, relay string) string {
	const update = bgpevents.Namespace + ":" + bgpevents.EventUpdate
	path := peerListenOwner(s) + " bus " + direction
	if s.GroupName == "" || s.IsDynamic {
		own = block
	}
	rule := block.Messages[update]
	hasTargets := block.AllowNone || block.TargetsPresent || (rule != nil && rule.TargetsPresent)
	var fix textbuf.Buffer
	if block.AllowPresent && !slices.Contains(block.Allow, update) {
		fix.Str(rsRelayListEdit(path+" allow", update, block.Allow, own.AllowPresent, own.AllowNone))
		if !hasTargets {
			return fix.String()
		}
		fix.Byte('\n')
	}
	if hasTargets {
		// Grant only this message. A block-wide 'none' continues to hold for
		// every other message, and explicit targets retain their grants.
		path += " message " + update
	}
	path += " " + targets
	existing := block.Targets
	if rule != nil && rule.TargetsPresent {
		existing = rule.Targets
	}
	ownRule := own.Messages[update]
	fix.Str(rsRelayListEdit(path, plugin.EndpointPath(relay), existing,
		ownRule != nil && ownRule.TargetsPresent, ownRule != nil && ownRule.TargetsNone))
	return fix.String()
}

// The editor adds one member per set. A new override must carry the inherited
// grants it replaces. A written exclusive 'none' must leave the same candidate.
func rsRelayListEdit(path, grant string, existing []string, written, none bool) string {
	var fix textbuf.Buffer
	if none {
		fix.Str("delete ").Str(path).Str(" none\n")
	}
	if !written {
		for _, value := range existing {
			fix.Str("set ").Str(path).Byte(' ').Str(value).Byte('\n')
		}
	}
	return fix.Str("set ").Str(path).Byte(' ').Str(grant).String()
}

// RSRelayGrantFindings answers one finding per route-server grant an
// rs-fast-path peer withholds in graph, through the same walks the reactor's
// fast path obeys (RSRelayReceiveGranted, RSRelaySendProcess). A peer that
// does not run the fast path answers none.
func RSRelayGrantFindings(g *busgraph.DeliveryGraph, peerAddr string, s *PeerSettings, registrationName func(process string) string) []ConfigFinding {
	if !s.RSFastPath {
		return nil
	}
	owner := peerListenOwner(s)
	missingReceive := !RSRelayReceiveGranted(g, peerAddr, s, s.PeerAS, registrationName)
	missingSend := RSRelaySendProcess(g, peerAddr, s, s.PeerAS, registrationName) == ""
	if !missingReceive && !missingSend {
		return nil
	}
	relay := rsRelayProcessFor(g, peerAddr, s, s.PeerAS, registrationName)
	var gaps []rsRelayGrantGap
	if missingReceive {
		gaps = append(gaps, rsRelayReceiveGap(s, relay))
	}
	if missingSend {
		gaps = append(gaps, rsRelaySendGap(s, relay))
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
