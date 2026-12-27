// Design: docs/architecture/core-design.md — BGP role plugin
// RFC: standards/rfc/short/rfc9234.md
// Detail: otc.go — OTC attribute processing (ingress/egress)
// Detail: config.go — per-peer role config parsing (import/export)
//
// Package role implements RFC 9234 BGP Role as a plugin for ze.
// It receives per-peer role config during Stage 2 and registers
// Role capabilities (code 9) per-peer during Stage 3.
//
// RFC 9234: Route Leak Prevention and Detection Using Roles.
package role

import (
	"cmp"
	"log/slog"
	"net"
	"slices"
	"sync"
	"sync/atomic"

	"github.com/ze-software/ze/internal/component/bgp/configjson"
	"github.com/ze-software/ze/internal/component/bgp/filterapi"
	"github.com/ze-software/ze/internal/component/bgp/plugins/role/yang"
	"github.com/ze-software/ze/internal/component/plugin/issuequeue"
	"github.com/ze-software/ze/internal/component/policy"
	"github.com/ze-software/ze/internal/core/diagnostic"
	"github.com/ze-software/ze/internal/core/slogutil"
	"github.com/ze-software/ze/internal/core/textbuf"
	sdk "github.com/ze-software/ze/pkg/plugin/sdk"
)

// RFC 9234 Section 4.1: BGP Role Capability (Code 9, Length 1).
const roleCapCode = 9

// roleKeyword is the word that names the RFC 9234 role everywhere it is spelled:
// the YANG container a peer or group declares it in, the capability leaf, and
// the capability's name in decode output.
const roleKeyword = "role"

const configRootBGP = "bgp"

// loggerPtr is the logger the host sets before it starts a run
// (ConfigureEngineLogger), disabled by default. A run reads it once, when it
// starts (RunRolePlugin). What has no run reads it at each use: the config
// checks (detachedRun) and otcAttrModHandler.
var loggerPtr atomic.Pointer[slog.Logger]

func init() {
	d := slogutil.DiscardLogger()
	loggerPtr.Store(d)
}

func logger() *slog.Logger { return loggerPtr.Load() }

// ConfigureLogger sets the logger the next run starts with.
func ConfigureLogger(l *slog.Logger) {
	if l != nil {
		loggerPtr.Store(l)
	}
}

// roleMismatchRecord holds the last RFC 9234 Role Mismatch OPEN refusal for one
// peer, cleared when that peer's OPEN validates cleanly or when the peer is
// removed from config or the reactor. Guarded by filterMu.
type roleMismatchRecord struct {
	networkInstance string
	peer            string
	group           string
	isDynamic       bool
	localRole       string
	receivedRole    string
	reason          string
	opened          uint64
}

// remoteRoleState is what one peer's OPEN declared about its role, plus the
// group that peer belongs to.
//
// group is empty for a standalone peer and carries the enclosing group's name
// for a grouped one: a static peer the group lists, or a peer created from a
// dynamic group's template. pruneLearnedRoles reads it only for an entry whose
// own key no config names, which is how a dynamic member is stored: its learned
// role then lives as long as its group stays dynamic.
//
// opened is the generation the engine stamped on the OPEN that stored the
// entry (rpc.ValidateOpenInput.Generation). A removal frees the entry only
// when the generation its down names is above it (forgetRemovedPeer).
type remoteRoleState struct {
	role   string
	group  string
	opened uint64
}

// pruneLearnedRoles drops every learned role whose peer the installed config
// no longer names (learnedRolePeerConfiguredLocked). A reload runs it at
// config-committed only (roleConfigTx): the learned roles are runtime state no
// rollback could restore.
//
// It reads the configured-peer set (configuredPeerKeys), never the role
// configs. A dynamic group's member is stored under its own name, which no
// role config keys: only its group's selector says whether it is still
// configured (learnedRolePeerConfiguredLocked).
//
// The other path is forgetRemovedPeer, which the state down with reason
// removed reaches (removal.go); this commit-time prune covers a commit's
// removal even when that down is still queued.
func (r *roleRun) pruneLearnedRoles() {
	r.filterMu.Lock()
	defer r.filterMu.Unlock()
	pruneState := func(st *roleState) {
		for key, state := range st.filterRemoteRoles {
			if !learnedRolePeerConfiguredLocked(st, key, state) {
				delete(st.filterRemoteRoles, key)
			}
		}
		for key, rec := range st.filterRoleMismatches {
			if !learnedRolePeerConfiguredLocked(st, key, remoteRoleState{group: rec.group}) {
				delete(st.filterRoleMismatches, key)
			}
		}
		st.prunedPeerKeys = st.filterPeerKeys
	}
	pruneState(&r.roleState)
	for inst, st := range r.instances {
		pruneState(st)
		if len(st.filterPeerConfigs) == 0 && len(st.filterPeerKeys) == 0 &&
			len(st.filterRemoteRoles) == 0 && len(st.filterRoleMismatches) == 0 {
			delete(r.instances, inst)
		}
	}
}

func learnedRolePeerConfiguredLocked(st *roleState, key string, state remoteRoleState) bool {
	if _, configured := st.filterPeerKeys[key]; configured {
		return true
	}
	if _, wasConfigured := st.prunedPeerKeys[key]; wasConfigured {
		return false
	}
	if state.group == "" {
		return true
	}
	_, groupConfigured := st.filterPeerKeys[configjson.CapabilityGroupKey(state.group)]
	return groupConfigured
}

func (r *roleRun) forgetRemovedPeer(peer filterapi.PeerFilterInfo, removed uint64) {
	if removed == 0 {
		reportErr := r.raiseRoleInternalDefect("removal/zero-generation/"+peer.Name,
			"bgp-role: peer removal for "+peer.Name+" names no session generation, so its learned role is freed even if a newer session stored it")
		r.log.Warn("bgp-role: a peer removal names no session generation, its learned role is freed even if a newer session stored it",
			"code", diagnostic.CodeDoctorInternalDefect,
			"network-instance", peer.NetworkInstance,
			"peer", peer.Name, "address", peer.Address,
			issuequeue.Outcome(reportErr))
	}
	r.filterMu.Lock()
	defer r.filterMu.Unlock()
	st := r.stateForInstanceLocked(peer.NetworkInstance)
	if st == nil {
		return
	}
	if peer.Name != "" {
		key := filterKeyLocked(st, peer.Name)
		r.forgetLearnedRoleLocked(st, key, peer.Name, removed)
		forgetRoleMismatchLocked(st, key, removed)
		forgetRoleMismatchLocked(st, peer.Name, removed)
	}
	if peer.Address.IsValid() {
		addr := peer.Address.String()
		r.forgetLearnedRoleLocked(st, addr, peer.Name, removed)
		forgetRoleMismatchLocked(st, addr, removed)
	}
}

func forgetRoleMismatchLocked(st *roleState, key string, removed uint64) {
	rec, recorded := st.filterRoleMismatches[key]
	if !recorded {
		return
	}
	if removed != 0 && rec.opened >= removed {
		return
	}
	delete(st.filterRoleMismatches, key)
}

func (r *roleRun) forgetLearnedRoleLocked(st *roleState, key, peerName string, removed uint64) {
	state, recorded := st.filterRemoteRoles[key]
	if !recorded {
		return
	}
	if removed != 0 && state.opened >= removed {
		r.log.Info("learned role kept: a session newer than the removal stored it",
			"peer", peerName, "key", key, "role", state.role,
			"opened-generation", state.opened, "removed-generation", removed)
		return
	}
	delete(st.filterRemoteRoles, key)
	r.log.Info("learned role dropped: peer removed",
		"peer", peerName, "key", key, "previous-role", state.role)
}

func filterKeyLocked(st *roleState, peerID string) string {
	if ip, ok := st.filterNameToIP[peerID]; ok {
		return ip
	}
	return peerID
}

func (r *roleRun) recordLearnedRole(peerID, group, remoteRole string, opened uint64) string {
	return r.recordLearnedRoleInInstance("", peerID, group, remoteRole, opened)
}

func (r *roleRun) recordLearnedRoleInInstance(inst, peerID, group, remoteRole string, opened uint64) string {
	r.filterMu.Lock()
	defer r.filterMu.Unlock()
	st := r.ensureStateForInstanceLocked(inst)
	if st.filterRemoteRoles == nil {
		st.filterRemoteRoles = make(map[string]remoteRoleState)
	}
	key := filterKeyLocked(st, peerID)
	previous := st.filterRemoteRoles[key].role
	st.filterRemoteRoles[key] = remoteRoleState{role: remoteRole, group: group, opened: opened}
	return previous
}

func (r *roleRun) getFilterConfig(addr, name, group string) (cfg *peerRoleConfig, remoteRole string) {
	return r.getFilterConfigInInstance("", addr, name, group)
}

func (r *roleRun) getFilterConfigInInstance(inst, addr, name, group string) (cfg *peerRoleConfig, remoteRole string) {
	r.filterMu.RLock()
	defer r.filterMu.RUnlock()
	st := r.stateForInstanceLocked(inst)
	if st == nil {
		return nil, ""
	}
	cfg = st.filterPeerConfigs[addr]
	if cfg == nil && group != "" {
		cfg = st.filterPeerConfigs[configjson.CapabilityGroupKey(group)]
	}
	state, _ := remoteRoleLocked(st, addr, name)
	return cfg, state.role
}

func remoteRoleLocked(st *roleState, addr, name string) (remoteRoleState, bool) {
	if state, ok := st.filterRemoteRoles[addr]; ok {
		return state, true
	}
	if name == "" {
		return remoteRoleState{}, false
	}
	if name == addr {
		return remoteRoleState{}, false
	}
	if state, ok := st.filterRemoteRoles[filterKeyLocked(st, name)]; ok {
		return state, true
	}
	if state, ok := st.filterRemoteRoles[name]; ok {
		return state, true
	}
	return remoteRoleState{}, false
}

func (r *roleRun) remoteRoleRecorded(addr, name string) bool {
	return r.remoteRoleRecordedInInstance("", addr, name)
}

func (r *roleRun) remoteRoleRecordedInInstance(inst, addr, name string) bool {
	r.filterMu.RLock()
	defer r.filterMu.RUnlock()
	st := r.stateForInstanceLocked(inst)
	if st == nil {
		return false
	}
	_, recorded := remoteRoleLocked(st, addr, name)
	return recorded
}

// Role name constants (RFC 9234 Section 4.1, Table 1).
// enumeration: gated by TestRoleNamesMatchTheYANGModel
const (
	roleProvider = "provider"
	roleRS       = "rs"
	roleRSClient = "rs-client"
	roleCustomer = "customer"
	rolePeer     = "peer"
	roleUnknown  = "unknown" // Pseudo-role: no usable advertised Role capability.
)

// RFC 9234 Section 4.1, Table 1: Role values.
var roleNames = map[uint8]string{
	0: roleProvider,
	1: roleRS,
	2: roleRSClient,
	3: roleCustomer,
	4: rolePeer,
}

// roleValues is the reverse mapping: role name → wire value.
var roleValues = map[string]uint8{
	roleProvider: 0,
	roleRS:       1,
	roleRSClient: 2,
	roleCustomer: 3,
	rolePeer:     4,
}

// roleNameToValue maps a role name to its RFC 9234 wire value.
func roleNameToValue(name string) (uint8, bool) {
	v, ok := roleValues[name]
	return v, ok
}

// roleValueToName maps an RFC 9234 wire value to a role name.
func roleValueToName(value uint8) (string, bool) {
	name, ok := roleNames[value]
	return name, ok
}

// RunRolePlugin runs the Role plugin using the SDK RPC protocol.
// This is the in-process entry point called via InternalPluginRunner. Each
// call is one run with its own state (roleRun), so two calls on two
// connections serve side by side in one process.
func RunRolePlugin(conn net.Conn) int {
	return newRoleRun(logger()).serve(conn)
}

// serve runs the plugin on conn until the connection closes or the daemon ends
// it, and returns the exit code. It MUST be called at most once for one run.
func (r *roleRun) serve(conn net.Conn) int {
	p := sdk.NewWithConn("bgp-role", conn)
	defer p.Close() //nolint:errcheck // best-effort cleanup

	var issues *issuequeue.Queue
	var issuesOnce sync.Once
	defer func() {
		if issues != nil {
			r.issues.Store(nil)
			issues.Stop()
		}
	}()

	// The role config: installed at Stage 2 and at every reload that changes it,
	// restored at rollback (config_tx.go). The local AS for OTC egress stamping
	// is supplied per destination peer by the reactor
	// (filterapi.PeerFilterInfo.LocalAS), not parsed from the config.
	cfgTx := r.newRoleConfigTx(p)
	cfgTx.register(p)
	p.OnConfigure(func(sections []sdk.ConfigSection) error {
		issuesOnce.Do(func() {
			issues = issuequeue.Start(p)
			r.issues.Store(issues)
		})
		return cfgTx.configure(sections)
	})

	// The role capability declaration follows the config: a reload's
	// config-verify answer carries the candidate's declaration, which the
	// engine installs when the reload applies (sdk.Plugin.DeclareCapabilitiesFrom).
	p.DeclareCapabilitiesFrom(r.capabilityExtractor())

	// RFC 9234 Section 4.2: Validate OPEN pairs for role compatibility.
	// WantsValidateOpen is auto-set by SDK when this callback is registered.
	// Also stores the remote peer's role for ingress/egress filter closures.
	p.OnValidateOpen(func(input *sdk.ValidateOpenInput) *sdk.ValidateOpenOutput {
		installed := r.installedRoleConfigInInstance(input.NetworkInstance)
		return r.applyValidateOpen(installed.peers, installed.nameToIP, input)
	})

	// A validator receives each OPEN and the peer's removal for its complete
	// observation lifetime, including intervals with no role filter member.
	// The state reception (roleBusReceives in register.go) intersects that
	// generic removal grant.
	p.SetEventFormat("full")
	p.OnStructuredEvent(r.handleRoleStructuredEvents)
	p.OnEvent(r.handleRoleEvent)

	ctx, cancel := sdk.SignalContext()
	defer cancel()
	// RFC 9234 Section 5 (otc_filter.go) and RFC 7454 Section 9
	// (upstream.go): the filters the loader inserts on role peers, one
	// evaluator on both transports.
	p.OnFilter(r.evaluateRoleFilter)
	p.OnDoctorCheck(r.answerRuntimeDoctorCheck)

	err := p.Run(ctx, &sdk.Registration{
		WantsConfig:      []string{configRootBGP, instanceRootBGP, policy.RootName},
		Filters:          roleFilterDecls(),
		FilterInsertions: roleInsertions(),
		Receives:         roleBusReceives(),
		Sends:            filterapi.DefinitionSends(),
		DoctorChecks:     roleRuntimeDoctorDeclarations(),
	})
	if err != nil {
		r.log.Error("role plugin failed", "error", err, "code", diagnostic.CodeDoctorPluginStopped)
		return 1
	}

	return 0
}

// applyValidateOpen validates locally configured role pairs and observes the
// advertised role an OTC egress member reads for the source's export set.
//
// Every selected OPEN re-establishes the learned role, INCLUDING its absence.
// The previous form only wrote when the peer sent a usable Role capability, so
// a peer that once advertised a role and later reconnected without one kept the
// stale value indefinitely -- and resolvePeerRole (otc.go) PREFERS the learned
// capability over the configured complement, so the peer went on being gated
// against a relationship it had stopped claiming. The only clear was then a
// wholesale wipe of every learned role on reconfigure.
//
// The OPEN is the ordering-safe place to do this, and a session-down handler is
// not. A down clear races this write from a different goroutine: for an
// in-process plugin the structured state event is delivered on the process
// deliveryLoop while validate-open arrives on the bridge callback loop. Only
// the peer's removal clears from a down, and it orders itself against this
// write by generation: the entry carries input.Generation, and the removal
// frees it only when the down names a newer generation (forgetRemovedPeer).
// Every other change is driven by the very event that sets it, for the same
// session, so the last selected OPEN always decides. Provisional validation
// checks the candidate's policy without changing this selected relationship.
//
// The clear is symmetric with the set on the selected reject path too: the
// role is recorded even when validateOpenRolePair refuses that session, so it
// must be dropped on refusal as well, rather than leaving a stale relationship
// exactly when the relationship is most in doubt.
func (r *roleRun) applyValidateOpen(
	peerConfigs map[string]*peerRoleConfig,
	nameToIP map[string]string,
	input *sdk.ValidateOpenInput,
) *sdk.ValidateOpenOutput {
	// Resolve peer name to IP for config lookup (peerConfigs keyed by IP).
	configKey := input.Peer
	if ip, ok := nameToIP[input.Peer]; ok {
		configKey = ip
	}
	cfg := peerConfigs[configKey]
	if cfg == nil && input.Group != "" {
		// A peer created from a dynamic group's template carries neither a name
		// nor an address the config document holds. The group is the only key
		// that answers for it. Without this, cfg was nil for every such peer and
		// validateOpenRolePair accepted its OPEN unconditionally.
		//
		// RFC 9234 Section 4.2 requires the Roles to correspond to Table 2, and
		// requires the connection to be rejected with the Role Mismatch
		// NOTIFICATION when they do not. Ze advertises the group's Role
		// capability to this peer, so the check binds it as it binds a
		// configured peer.
		//
		// The peer's own key is tried first, so a peer that states its own role
		// still beats its group's.
		cfg = peerConfigs[configjson.CapabilityGroupKey(input.Group)]
	}
	result := validateOpenRolePair(cfg, input)
	// The pending TCP connection is not the relationship used by active routes.
	// Selection repeats this pair without Provisional after the old epoch ends.
	if input.Provisional {
		return result
	}
	if input.Repeated {
		r.learnRepeatedOpen(cfg, input)
		return result
	}

	inst := normalizeRoleInstance(input.NetworkInstance)
	if result.Accept {
		r.clearRoleMismatchInInstance(inst, input.Peer)
	} else {
		localRole := ""
		if cfg != nil {
			localRole = cfg.role
		}
		receivedRole := describeReceivedRole(input.Remote.Capabilities)
		r.recordRoleMismatchInInstance(inst, input.Peer, input.Group, localRole, receivedRole, result.Reason, input.Generation)
		r.log.Warn("bgp-role: session refused due to RFC 9234 Role Mismatch",
			"code", codeDoctorBGPRoleMismatch,
			"network-instance", inst,
			"peer", input.Peer,
			"local-role", localRole,
			"received-role", receivedRole,
			"reason", result.Reason)
	}

	// A roleless destination advertises the value a source's export set reads,
	// even before any source declares a role. Observe every configured peer
	// and dynamic member across policy activation and deactivation; the OPEN
	// validator's removal grant and config census own the observation lifetime.
	// validateOpenRolePair still applies RFC 9234 Section 4.2 only where a
	// local role is configured.
	if cfg == nil && !r.observeRolelessPeer(input) {
		return result
	}

	learned := declaredRole(input.Remote.Capabilities)
	previous := r.recordLearnedRoleInInstance(inst, input.Peer, input.Group, learned, input.Generation)
	if learned != "" {
		return result
	}

	// Report only a real transition: a peer that has never advertised a role
	// must not log on every reconnect.
	if previous != "" {
		r.log.Info("role capability withdrawn: peer reconnected without the role it previously advertised",
			"network-instance", inst,
			"peer", input.Peer, "previous-role", previous,
			"effect", "export policy now sees an unknown role; RFC 9234 gates use a configured role complement only where a local role exists")
	}
	return result
}

// declaredRole is the role an OPEN declares, or "" when it declares none. An
// unassigned value (RFC 9234 Table 1 leaves 5-255 unassigned) is not a role we
// can act on, so it reads as none rather than keeping the previous session's
// value.
func declaredRole(caps []sdk.ValidateOpenCapability) string {
	roles := extractRolesFromCaps(caps)
	if len(roles) == 0 {
		return ""
	}
	name, _ := roleValueToName(roles[0])
	return name
}

// learnRepeatedOpen stores the role of a session that came up before this run
// started (rpc.ValidateOpenInput.Repeated). It records and logs no Role
// Mismatch: the session is up, and the engine reports a refusal of its OPEN.
//
// A new session of the peer can validate its own OPEN while the engine still
// repeats the old one. An entry of a higher generation is of that newer OPEN, and
// one of the same generation is this OPEN, which the ordinary request gave the
// run too: both are kept. Safe for concurrent use.
func (r *roleRun) learnRepeatedOpen(cfg *peerRoleConfig, input *sdk.ValidateOpenInput) {
	if cfg == nil && !r.observeRolelessPeer(input) {
		return
	}
	r.filterMu.Lock()
	defer r.filterMu.Unlock()
	st := r.ensureStateForInstanceLocked(input.NetworkInstance)
	key := filterKeyLocked(st, input.Peer)
	if held, recorded := st.filterRemoteRoles[key]; recorded {
		if held.opened >= input.Generation {
			return
		}
	}
	if st.filterRemoteRoles == nil {
		st.filterRemoteRoles = make(map[string]remoteRoleState)
	}
	st.filterRemoteRoles[key] = remoteRoleState{
		role: declaredRole(input.Remote.Capabilities), group: input.Group, opened: input.Generation,
	}
}

// observeRolelessPeer admits an OPEN observation only for a configured peer
// or a configured dynamic group's member. The OPEN validator's removal grant
// and the same census's commit-time pruning own its lifetime.
func (r *roleRun) observeRolelessPeer(input *sdk.ValidateOpenInput) bool {
	r.filterMu.RLock()
	defer r.filterMu.RUnlock()
	st := r.stateForInstanceLocked(input.NetworkInstance)
	if st == nil {
		return false
	}
	if _, configured := st.filterPeerKeys[input.Peer]; configured {
		return true
	}
	if _, configured := st.filterPeerKeys[filterKeyLocked(st, input.Peer)]; configured {
		return true
	}
	if input.Group == "" {
		return false
	}
	_, configured := st.filterPeerKeys[configjson.CapabilityGroupKey(input.Group)]
	return configured
}

// describeReceivedRole summarizes the Role capability value(s) advertised in a
// remote OPEN for operator diagnostics.
func describeReceivedRole(caps []sdk.ValidateOpenCapability) string {
	roles := extractRolesFromCaps(caps)
	if len(roles) == 0 {
		return "none"
	}
	names := make([]string, 0, len(roles))
	for _, r := range roles {
		name, ok := roleValueToName(r)
		if !ok {
			name = textbuf.StrIntStr("unknown(", int64(r), ")")
		}
		if !slices.Contains(names, name) {
			names = append(names, name)
		}
	}
	return textbuf.Join(names, ", ")
}

// recordRoleMismatch stores the latest Role Mismatch refusal for peerID in the
// default instance. Safe for concurrent use.
func (r *roleRun) recordRoleMismatch(peerID, group, localRole, receivedRole, reason string, opened uint64) {
	r.recordRoleMismatchInInstance("", peerID, group, localRole, receivedRole, reason, opened)
}

func (r *roleRun) recordRoleMismatchInInstance(inst, peerID, group, localRole, receivedRole, reason string, opened uint64) {
	inst = normalizeRoleInstance(inst)
	r.filterMu.Lock()
	defer r.filterMu.Unlock()
	st := r.ensureStateForInstanceLocked(inst)
	if st.filterRoleMismatches == nil {
		st.filterRoleMismatches = make(map[string]roleMismatchRecord)
	}
	key := filterKeyLocked(st, peerID)
	_, nameConfigured := st.filterPeerKeys[peerID]
	_, keyConfigured := st.filterPeerKeys[key]
	st.filterRoleMismatches[key] = roleMismatchRecord{
		networkInstance: inst,
		peer:            peerID,
		group:           group,
		isDynamic:       group != "" && !nameConfigured && !keyConfigured,
		localRole:       localRole,
		receivedRole:    receivedRole,
		reason:          reason,
		opened:          opened,
	}
}

// clearRoleMismatchInInstance removes any recorded Role Mismatch refusal for
// peerID in inst once an OPEN validates cleanly. Safe for concurrent use.
func (r *roleRun) clearRoleMismatchInInstance(inst, peerID string) {
	r.filterMu.Lock()
	defer r.filterMu.Unlock()
	st := r.stateForInstanceLocked(inst)
	if st == nil {
		return
	}
	if len(st.filterRoleMismatches) == 0 {
		return
	}
	delete(st.filterRoleMismatches, filterKeyLocked(st, peerID))
	delete(st.filterRoleMismatches, peerID)
}

// roleMismatchesSnapshot returns all active per-peer Role Mismatch refusals
// across all network instances, sorted by instance then peer name.
func (r *roleRun) roleMismatchesSnapshot() []roleMismatchRecord {
	r.filterMu.RLock()
	defer r.filterMu.RUnlock()
	var out []roleMismatchRecord
	r.forEachStateLocked(func(inst string, st *roleState) {
		for _, rec := range st.filterRoleMismatches {
			rec.networkInstance = inst
			out = append(out, rec)
		}
	})
	if len(out) == 0 {
		return nil
	}
	slices.SortFunc(out, func(a, b roleMismatchRecord) int {
		return cmp.Or(cmp.Compare(a.networkInstance, b.networkInstance), cmp.Compare(a.peer, b.peer))
	})
	return out
}

// GetYANG returns the embedded YANG for the Role plugin.
func GetYANG() string {
	return yang.ZeRole.SourceText()
}
