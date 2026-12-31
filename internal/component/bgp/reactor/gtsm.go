// Design: standards/rfc/short/rfc5082.md -- GTSM, the TTL 255 rule for related ICMP messages
// Overview: internal/component/gtsm -- the component that owns the kernel state this file publishes
// Detail: gtsm_publisher.go -- which reactor publishes, when one replaces another
// Related: session_connection.go -- tuneTCPConnectionForSettings, the per-connection half of GTSM
//
// The socket options a GTSM peer needs are per connection and are installed
// when the connection is made. Other pieces of kernel state are per PEER and
// outlive any one connection: the route metric that gives a locally
// generated ICMP error its TTL, and the input filter that refuses an ICMP
// error, or a TCP segment to the peer's listen port, arriving below the
// peer's floor. A dynamic group's range carries the listen-port rule too,
// because its members' SYNs arrive before any member exists. This file
// publishes the peer set and the ranges those are derived from: at the start,
// the filter before the listeners open and the routes before the peers start,
// after each peer reconcile and its rollback, at the commit of a transaction's
// peer operations and after the rollback of a rejected one, when a member of a
// dynamic group joins or leaves, and when a command removes a peer. For a peer
// that a command creates, or that the undo of a rejected reload brings back, it
// publishes before the peer starts and again after the addition ended. A stop of
// `bgp` in a daemon that keeps running publishes an empty set, the last one.

package reactor

import (
	"maps"
	"net/netip"
	"slices"

	"github.com/ze-software/ze/internal/component/gtsm"
)

// publishGTSMKernelState hands the current GTSM peer set to the gtsm
// component, which reconciles the kernel to it.
//
// A failure is reported and not returned. The caller is a config apply or a
// start, and neither can usefully undo a peer set because of it: the sessions
// themselves are correct, and what is missing is the protection of their
// related ICMP messages and of their listen port before accept, which the
// per-connection floor still backs once a connection exists. The error names
// each peer whose route the kernel
// refused, and the next reconcile tries again (gtsm.SetPeers).
//
// The peer set is read under gtsmPublishMu, which stays held until the kernel
// is reconciled to it. The last publication therefore reads the newest set,
// whatever the order in which two members connect. Safe for concurrent use.
// The caller MUST NOT hold r.mu, which the reads below take.
func (r *Reactor) publishGTSMKernelState() {
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	r.publishGTSMLocked()
}

// publishGTSMFilter publishes the filter before the listeners open, and leaves
// the host routes owed until publishGTSMAtPeerStart. Ze installs its static
// routes in between, and a host route is a copy of the next hop that the kernel
// resolves when it is written (gtsm.SetFilter). A running reactor keeps its
// state: the start is about to be refused. The caller MUST NOT hold r.mu.
//
// The reactor also becomes the one that publishes, and the one it replaces, if
// any, publishes and withdraws nothing from here on (takeOverGTSMPublications).
// A reactor with a simulated network replaces none (KeepGTSMFromKernel).
func (r *Reactor) publishGTSMFilter() {
	if r.keepsGTSMFromKernel() {
		return
	}
	if r.isRunning() {
		return
	}
	r.takeOverGTSMPublications()

	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	if r.isRunning() {
		return // another start of this reactor came first
	}
	if gtsmPublisher.Load() != r {
		return // a later reactor took over already
	}
	r.gtsmRoutesHeld = true
	r.gtsmWithdrawn = false
	r.publishGTSMLocked()
}

// publishGTSMAtPeerStart publishes the set with the host routes that
// publishGTSMFilter left owed. The caller MUST NOT hold r.mu.
func (r *Reactor) publishGTSMAtPeerStart() {
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	r.gtsmRoutesHeld = false
	r.publishGTSMLocked()
}

// WithdrawGTSMKernelState publishes an empty set, so the kernel keeps no host
// route and no rule of a peer, and closes the publications of this run: a
// goroutine that outlived the stop publishes nothing after it. The owner of the
// reactor calls it after Wait when the daemon lives on, because nothing else
// publishes then. A stop of the daemon calls CloseGTSMPublications instead: the
// next start reconciles what is left (gtsm.SetPeers).
//
// It withdraws nothing unless this reactor is the publisher (gtsmPublisher). The
// state in the kernel is otherwise not its own: another reactor replaced this
// one, this one never started, or its state is withdrawn already.
//
// Wait answers once every peer stopped or their time ran out (cleanup), so the
// last packets of a peer that is slow to stop can leave without its route, and
// without the hop limit 255 on an ICMP error.
func (r *Reactor) WithdrawGTSMKernelState() {
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	if gtsmPublisher.Load() == r {
		for _, inst := range slices.Sorted(maps.Keys(r.gtsmPublishedInstances)) {
			reportGTSMPublication(removeGTSMInstance(inst))
		}
		clear(r.gtsmPublishedInstances)
		reportGTSMPublication(setGTSMPeers(nil, nil))
	}
	r.closeGTSMLocked()
}

// withdrawGTSMInstance withdraws only instance's GTSM host routes and rules
// from the kernel without disturbing any other instance. Safe for concurrent
// use. The caller MUST NOT hold r.mu.
func (r *Reactor) withdrawGTSMInstance(instance string) {
	inst := canonicalInstance(instance)
	if inst == "" {
		return
	}
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	if !r.publishesGTSMLocked() {
		return
	}
	reportGTSMPublication(removeGTSMInstance(inst))
	delete(r.gtsmPublishedInstances, inst)
}

// publishGTSMWithJoining publishes the current set with the peers of joining
// added to it, and answers the function that ends the additions. They are about
// to join r.peers, and addPeerLocked starts a peer in the hold that adds it, so
// this call is what puts their route and rules in place before their first
// packet. Every publication names them until end, so a member that connects
// meanwhile does not take their state away.
//
// The caller MUST call end once the additions ended, refused or not: it
// publishes the set without them, because a peer can still be refused. Safe for
// concurrent use. The caller MUST NOT hold r.mu, for this call or for end.
func (r *Reactor) publishGTSMWithJoining(joining []*PeerSettings) (end func()) {
	r.gtsmPublishMu.Lock()
	defer r.gtsmPublishMu.Unlock()
	r.gtsmJoining = append(r.gtsmJoining, joining...)
	r.publishGTSMLocked()
	return func() {
		r.gtsmPublishMu.Lock()
		defer r.gtsmPublishMu.Unlock()
		r.gtsmJoining = slices.DeleteFunc(r.gtsmJoining, func(s *PeerSettings) bool { return slices.Contains(joining, s) })
		r.publishGTSMLocked()
	}
}

// gtsmInstanceSnapshot holds the GTSM peers, ranges, and kernel binding read
// for one network instance in a single hold of r.mu.
type gtsmInstanceSnapshot struct {
	instance  string
	tableID   uint32
	vrfDevice string
	peers     []gtsm.Peer
	ranges    []gtsm.Range
}

// publishGTSMLocked publishes the peers of every active network instance and
// the joining ones, or nothing when the reactor does not publish now
// (publishesGTSMLocked). The caller MUST hold gtsmPublishMu and MUST NOT hold
// r.mu.
func (r *Reactor) publishGTSMLocked() {
	if !r.publishesGTSMLocked() {
		return
	}
	snapshots := r.gtsmAllSessions()
	activeNamed := make(map[string]struct{}, len(snapshots))

	// RFC 5082 Section 3: the set names every GTSM-enabled session, so the
	// gtsm component can tell a Dangerous packet from an Unknown one.
	for _, snap := range snapshots {
		if snap.instance == "" {
			publish := setGTSMPeers
			if r.gtsmRoutesHeld {
				publish = setGTSMFilter
			}
			reportGTSMPublication(publish(snap.peers, snap.ranges))
			continue
		}
		activeNamed[snap.instance] = struct{}{}
		if r.gtsmPublishedInstances == nil {
			r.gtsmPublishedInstances = make(map[string]struct{})
		}
		r.gtsmPublishedInstances[snap.instance] = struct{}{}
		publish := setGTSMPeersForInstance
		if r.gtsmRoutesHeld {
			publish = setGTSMFilterForInstance
		}
		reportGTSMPublication(publish(snap.instance, snap.tableID, snap.vrfDevice, snap.peers, snap.ranges))
	}
	for _, inst := range slices.Sorted(maps.Keys(r.gtsmPublishedInstances)) {
		if _, ok := activeNamed[inst]; ok {
			continue
		}
		reportGTSMPublication(removeGTSMInstance(inst))
		delete(r.gtsmPublishedInstances, inst)
	}
}

// gtsmAllSessions reads the GTSM slices for the default instance and every
// active named network instance in one hold of r.mu.
// The caller MUST hold gtsmPublishMu and MUST NOT hold r.mu.
func (r *Reactor) gtsmAllSessions() []gtsmInstanceSnapshot {
	r.mu.RLock()
	defer r.mu.RUnlock()

	instances := r.activeInstancesLocked()
	snapshots := make([]gtsmInstanceSnapshot, 0, len(instances))
	for _, inst := range instances {
		var tableID uint32
		var vrfDevice string
		if inst != "" {
			ic := r.instanceConfigLocked(inst)
			if ic == nil {
				continue
			}
			tableID = ic.TableID
			vrfDevice = r.instanceVRFDeviceLocked(inst)
		}
		peers, ranges := r.gtsmSessionsInInstanceLocked(inst)
		snapshots = append(snapshots, gtsmInstanceSnapshot{
			instance:  inst,
			tableID:   tableID,
			vrfDevice: vrfDevice,
			peers:     peers,
			ranges:    ranges,
		})
	}
	return snapshots
}

// gtsmSessionsInInstanceLocked answers the set to publish for instance: its
// peers and joining peers. A joining peer whose address already has a peer in
// instance is left out: its addition ended or is about to be refused, and the
// running peer's rules stand.
// The caller MUST hold gtsmPublishMu and r.mu (read or write).
func (r *Reactor) gtsmSessionsInInstanceLocked(instance string) ([]gtsm.Peer, []gtsm.Range) {
	inst := canonicalInstance(instance)
	daemonPort := r.instancePortLocked(inst)
	peers, ranges := r.gtsmPeersInInstanceLocked(inst), r.gtsmRangesInInstanceLocked(inst)
	for i, s := range r.gtsmJoining {
		if canonicalInstance(s.NetworkInstance) != inst {
			continue
		}
		addr := scopedPeerAddress(s).Unmap() // as addPeerLocked stores it, on its interface
		if _, taken := r.findPeerByAddrInInstance(inst, addr); taken {
			continue
		}
		// Two commands can be creating the same address in this instance. One is refused.
		sameAddress := func(earlier *PeerSettings) bool {
			return canonicalInstance(earlier.NetworkInstance) == inst && scopedPeerAddress(earlier).Unmap() == addr
		}
		if slices.ContainsFunc(r.gtsmJoining[:i], sameAddress) {
			continue
		}
		host, link, owns := gtsmSourceOf(s)
		// The listener gives a SYN to a static peer before any group
		// (gtsmRangesInInstanceLocked), so a group's range of this one address on
		// this interface yields to it, whatever the local address of the group.
		ranges = slices.DeleteFunc(ranges, func(held gtsm.Range) bool {
			sameLink := link == "" || held.Link == link
			return owns && sameLink && held.Prefix.Masked() == host
		})
		if peer, enabled := gtsmPeerOf(s, daemonPort); enabled {
			peer.Addr = peer.Addr.Unmap()
			peers = append(peers, peer)
			continue
		}
		if !owns {
			continue
		}
		ranges = append(ranges, gtsm.Range{Prefix: host, Link: link, Port: uint16(listenPortFor(s, daemonPort))}) //nolint:gosec // listenPortFor answers a port, which is a uint16 everywhere it is parsed
	}
	return peers, ranges
}

// reportGTSMPublication logs why a publication did not reach the kernel, if it
// did not.
func reportGTSMPublication(err error) {
	if err != nil {
		reactorLogger().Warn("GTSM kernel state not published", "code", gtsm.CodeDoctorKernelState, "error", err, "fix", exampleShowDoctor)
	}
}

// publishGTSMForPeer publishes the peer set once the peer with settings has
// joined r.peers or left it, if that changes what is published. A dynamic
// member without GTSM changes neither the peers nor the ranges, so its
// connection never waits for the kernel. A static peer without GTSM does: it
// is a range of its own (gtsmRangesLocked), which keeps a wider GTSM range from
// dropping its SYN. gtsm.SetPeers does no kernel work for a set that owes the
// same state. The call returns when the kernel is reconciled. Safe for
// concurrent use. The caller MUST NOT hold r.mu.
//
// RFC 5082 Section 3: "The TTL field in all IP packets used for transmission of messages associated with GTSM-enabled protocol sessions MUST be set to 255.  This also applies to the related ICMP error handling messages."
func (r *Reactor) publishGTSMForPeer(settings *PeerSettings) {
	if settings.IsDynamic {
		r.mu.RLock()
		port := r.instancePortLocked(settings.NetworkInstance)
		r.mu.RUnlock()
		if _, enabled := gtsmPeerOf(settings, port); !enabled {
			return
		}
	}
	r.publishGTSMKernelState()
}

// publishGTSMAfterUndo answers a wrapper for the undo steps of one journal's
// static peer changes, in the order they are recorded. A journal runs them in
// reverse, so the first one wrapped is the last to run, and it publishes the
// set they restored. The others come back as they are, so a rollback of many
// peers publishes once. The caller of the undo MUST NOT hold r.mu.
func (r *Reactor) publishGTSMAfterUndo() func(undo func() error) func() error {
	wrapped := false
	return func(undo func() error) func() error {
		if wrapped {
			return undo
		}
		wrapped = true
		return func() error {
			err := undo()
			r.publishGTSMKernelState()
			return err
		}
	}
}

// setGTSMPeers is the gtsm component's reconcile entry point, and setGTSMFilter
// the one that leaves the host routes owed. The *ForInstance and remove seams
// reconcile named network instances. They are vars so a test can read the set
// this reactor derives without a kernel to publish it to.
var (
	setGTSMPeers             = gtsm.SetPeers
	setGTSMFilter            = gtsm.SetFilter
	setGTSMPeersForInstance  = gtsm.SetPeersForInstance
	setGTSMFilterForInstance = gtsm.SetFilterForInstance
	removeGTSMInstance       = gtsm.RemoveInstance
)

// gtsmRangesLocked is each dynamic group's ranges, with the floor and the listen
// port of the group's template, and the host prefix of each static peer that
// asked for no GTSM. A member exists only after its SYN has been accepted, so
// the listen-port rule that judges that SYN names the range.
//
// A source with no GTSM is published with a zero floor. It carries no drop:
// the gtsm component claims it ahead of a wider GTSM range on the same port,
// because the listener gives its SYN to its own session (gtsm.Range).
//
// A prefix is published once, for the session the listener gives it to. The
// listener tries a static peer before any group (handleConnection), and among
// groups whose ranges match equally long it keeps the first
// (findDynamicGroupEligible). So a group's prefix that a static peer's host prefix or
// an earlier group already holds owns no SYN, and publishing it would let its
// floor judge another session's SYNs.
//
// A link-local prefix is another set of neighbors on each interface, so it is
// published once for each interface: a peer at fe80::1%eth0 leaves fe80::1 on every
// other interface to the group that has it.
//
// A group accepts on its own local address only, so a prefix is also published once
// for each local address of the groups that have it (gtsmGroupLocal). A static peer
// has its address on every local address: the listener looks for it by the address of
// the neighbor alone (peerForConnection), and refuses the connection when it came to
// another local address (peerForListener). No group gets that connection.
//
// A group also accepts on its own listen port only (dynamicPeerAcceptsPort), so a
// prefix is published once for each port of the groups that have it. A static peer
// has its address on every port, for the reason it has it on every local address.
//
// The caller MUST hold r.mu, for reading or writing.
//
//nolint:unused // default-instance wrapper cited by docs/architecture/gtsm.md source anchor
func (r *Reactor) gtsmRangesLocked() []gtsm.Range {
	return r.gtsmRangesInInstanceLocked("")
}

func (r *Reactor) gtsmRangesInInstanceLocked(instance string) []gtsm.Range {
	inst := canonicalInstance(instance)
	daemonPort := r.instancePortLocked(inst)
	var ranges []gtsm.Range
	type sourceKey struct {
		prefix netip.Prefix
		local  netip.Addr
		link   string
		port   uint16
	}
	held := make(map[sourceKey]bool)
	for _, p := range r.peerMapLocked(inst) {
		s := p.Settings()
		if s.IsDynamic {
			continue
		}
		host, link, owns := gtsmSourceOf(s)
		if !owns {
			continue
		}
		// No port: the listener gives the peer a connection on any port, or refuses it.
		source := sourceKey{prefix: host, link: link}
		held[source] = true
		if _, enabled := gtsmPeerOf(s, daemonPort); enabled {
			continue
		}
		port := uint16(listenPortFor(s, daemonPort)) //nolint:gosec // listenPortFor answers a port, which is a uint16 everywhere it is parsed
		ranges = append(ranges, gtsm.Range{Prefix: source.prefix, Link: source.link, Port: port})
	}
	for _, group := range r.dynamicGroupsLocked(inst) {
		// A group with no template settings has no session, so no source.
		if group.Settings == nil {
			continue
		}
		source := gtsm.Range{Port: uint16(listenPortFor(group.Settings, daemonPort))} //nolint:gosec // listenPortFor answers a port, which is a uint16 everywhere it is parsed
		if template, enabled := gtsmPeerOf(group.Settings, daemonPort); enabled {
			source.Floor = template.Floor
		}
		for _, prefix := range group.Ranges {
			local, link, reached := gtsmGroupLocal(group.Settings, prefix)
			if !reached {
				continue
			}
			key := sourceKey{prefix: prefix.Masked(), local: local, link: link, port: source.Port}
			// Each earlier source that has all the SYNs of this one: the same source, a
			// group on every interface and every local address of this port, and a static
			// peer on this interface or on every one, whatever the port.
			taken := held[key] || held[sourceKey{prefix: key.prefix, port: key.port}] ||
				held[sourceKey{prefix: key.prefix, link: link}] || held[sourceKey{prefix: key.prefix}]
			if taken {
				continue
			}
			held[key] = true
			// RFC 5082 Section 3 (gtsmGroupLocal)
			source.Prefix, source.Local, source.Link = prefix, local, link
			ranges = append(ranges, source)
		}
	}
	return ranges
}

// gtsmPeersLocked is the default-instance peer set with GTSM enabled, as the
// gtsm component reads it.
//
// A peer is in the set when its configuration derived either TTL value.
// parseTTLSettings (config.go) writes both from one `ttl` block, so a peer
// with neither asked for no GTSM and carries no kernel state at all.
//
// The port is the one the peer's BGP session uses, which is what associates a
// quoted TCP header inside an ICMP error with that session.
//
// The caller MUST hold r.mu, for reading or writing.
func (r *Reactor) gtsmPeersInInstanceLocked(instance string) []gtsm.Peer {
	inst := canonicalInstance(instance)
	daemonPort := r.instancePortLocked(inst)
	var peers []gtsm.Peer
	for _, p := range r.peerMapLocked(inst) {
		if gtsmPeer, enabled := gtsmPeerOf(p.Settings(), daemonPort); enabled {
			peers = append(peers, gtsmPeer)
		}
	}
	return peers
}

// gtsmPeerOf is the one reading of a peer's settings as GTSM kernel state,
// shared by the running reactor and by the configuration-only derivation
// below. RFC 5082 Section 3 fixes GTSM transmit TTL at 255, so a lower
// outbound TTL (such as eBGP multihop `ttl { set 2; }` with no receive floor)
// is not GTSM and must not install a GTSM host route or firewall rule.
func gtsmPeerOf(s *PeerSettings, daemonPort int) (gtsm.Peer, bool) {
	var hopLimit uint8
	if s.OutTTL == 255 {
		hopLimit = s.OutTTL
	}
	if hopLimit == 0 && s.MinTTL == 0 {
		return gtsm.Peer{}, false
	}
	return gtsm.Peer{
		Addr:     scopedPeerAddress(s),
		Port:     uint16(listenPortFor(s, daemonPort)), //nolint:gosec // listenPortFor answers a port, which is a uint16 everywhere it is parsed
		HopLimit: hopLimit,
		Floor:    s.MinTTL,
	}, true
}

// gtsmLinkOf answers the interface of a link-local address, or "" for any other
// address, which has the same rules on every interface.
func gtsmLinkOf(addr netip.Addr) string {
	if addr.IsLinkLocalUnicast() {
		return addr.Zone()
	}
	return ""
}

// gtsmSourceOf answers the host prefix of a static peer and the interface it is
// on, "" for every one. It is false for an IPv6 link-local peer that names no
// interface: the listener gives that peer no connection (findPeerByAddr), so a SYN
// from its address is of another session, and the peer takes it from none.
//
// A peer written fe80::1 with the local address fe80::2%eth1 owns fe80::1 on eth1,
// here and in the listener: both read the interface with scopedPeerAddress.
func gtsmSourceOf(s *PeerSettings) (host netip.Prefix, link string, ok bool) {
	addr := scopedPeerAddress(s).Unmap()
	link = gtsmLinkOf(addr)
	if link == "" && addr.Is6() && addr.IsLinkLocalUnicast() {
		return netip.Prefix{}, "", false
	}
	return netip.PrefixFrom(addr, addr.BitLen()), link, true
}

// gtsmGroupLocal answers the local address that the sessions of a group come to from
// prefix, without a zone, and the interface that carries their packets. The zero
// address and "" mean every one: `local ip auto` and a wildcard, also an IPv4-mapped
// one, accept on each local address (tryCreateDynamicPeerAt).
//
// A group that listens on a link-local address accepts on the interface of that
// address alone, whatever its range: the kernel delivers a packet for a link-local
// address only on its own link.
//
// It is false when no connection from prefix can reach the group, because its local
// address is of the other family, or is link-local and names no interface. The group
// then takes the prefix from no other group.
//
// RFC 5082 Section 3: "MUST NOT drop (as part of GTSM processing) packets classified
// as Trusted or Unknown." A SYN for another local address, or on another interface,
// is of another session or of none, so the floor of this group must not judge it.
func gtsmGroupLocal(settings *PeerSettings, prefix netip.Prefix) (local netip.Addr, link string, ok bool) {
	local = settings.LocalAddress.Unmap()
	if !local.IsValid() {
		return netip.Addr{}, "", true
	}
	if local.IsUnspecified() {
		return netip.Addr{}, "", true
	}
	if local.Is4() != prefix.Addr().Is4() {
		return netip.Addr{}, "", false
	}
	link = gtsmLinkOf(local)
	if link == "" && local.Is6() && local.IsLinkLocalUnicast() {
		return netip.Addr{}, "", false
	}
	return local.WithZone(""), link, true
}

// gtsmPeersFromResolvedTree derives the GTSM peer set from a resolved bgp{}
// tree with no reactor running, for `ze doctor` in an operator's own process
// (internal/component/gtsm/doctor.go). It runs the same peer parse the
// reactor's config apply runs, so the set it answers is the set that apply
// would publish, and it takes the daemon port from the same test override
// the config loader reads (PortOverrideFromEnv).
//
// A dynamic group's members are not in it: they exist once a peer connects,
// and a configuration names only their range.
func gtsmPeersFromResolvedTree(bgpTree map[string]any) ([]gtsm.Peer, error) {
	settings, err := PeersFromTree(bgpTree)
	if err != nil {
		return nil, err
	}
	daemonPort := 0
	if port, ok := PortOverrideFromEnv(); ok {
		daemonPort = int(port)
	}
	var peers []gtsm.Peer
	for _, s := range settings {
		if gtsmPeer, enabled := gtsmPeerOf(s, daemonPort); enabled {
			peers = append(peers, gtsmPeer)
		}
	}
	return peers, nil
}

func init() {
	gtsm.SetConfigPeers(gtsmPeersFromResolvedTree)
}
