// Design: docs/architecture/config/syntax.md -- scoped TCP endpoint identity
// Related: reactor_peers.go -- configured keys retain their original zones
// Related: reactor_connection.go -- socket ownership compares physical zones

package reactor

import (
	"fmt"
	"net"
	"net/netip"
	"strconv"

	bgptypes "github.com/ze-software/ze/internal/component/bgp/types"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/report"
	"github.com/ze-software/ze/internal/core/textbuf"
)

// transportZoneIndexMax is net's decimal-zone fallback bound (net/parse.go).
const transportZoneIndexMax = 0xFFFFFF

// transportAddressMatch keeps an unreadable interface table distinct from a
// proven different endpoint. Zero is unspecified and never grants a match.
type transportAddressMatch uint8

const (
	transportAddressUnspecified transportAddressMatch = iota
	transportAddressUnknown
	transportAddressDifferent
	transportAddressSame
)

// sameTransportAddress compares scoped addresses at runtime socket boundaries.
// Configuration construction MUST retain distinct zone spellings until the
// binding boundary. Different spellings alias only when they resolve to the
// same nonzero interface; an unreadable table denies the
// alias. It never changes either address or a configured PeerKey.
func sameTransportAddress(a, b netip.Addr) bool {
	return sameTransportAddressUsing(a, b, net.Interfaces) == transportAddressSame
}

// sameTransportAddress gives ownership decisions a reactor-local interface
// source. The production reader and comparison algorithm remain shared with
// the other socket boundaries above. An unreadable table returns Unknown so
// a caller cannot infer exclusive ownership from a failed alias comparison.
func (r *Reactor) sameTransportAddress(a, b netip.Addr) transportAddressMatch {
	return sameTransportAddressUsing(a, b, r.readInterfaces)
}

func sameTransportAddressUsing(a, b netip.Addr, read func() ([]net.Interface, error)) transportAddressMatch {
	if !a.IsValid() {
		return transportAddressDifferent
	}
	if !b.IsValid() {
		return transportAddressDifferent
	}
	// TCPAddr can present IPv4 in sixteen bytes. Canonicalize comparison
	// values without changing declarations or IPv6 interface scopes.
	a = a.Unmap()
	b = b.Unmap()
	if a == b {
		return transportAddressSame
	}
	if a.WithZone("") != b.WithZone("") {
		return transportAddressDifferent
	}
	if a.Zone() == "" {
		return transportAddressDifferent
	}
	if b.Zone() == "" {
		return transportAddressDifferent
	}
	interfaces, err := readTransportInterfacesFrom(read)
	if err != nil {
		return transportAddressUnknown
	}
	if sameTransportAddressOn(a, b, interfaces) {
		return transportAddressSame
	}
	return transportAddressDifferent
}

// readTransportInterfaces publishes the same bounded diagnostic for socket
// matching and for the physical-identity validation before sockets start.
func readTransportInterfaces() ([]net.Interface, error) {
	return readTransportInterfacesFrom(net.Interfaces)
}

func readTransportInterfacesFrom(read func() ([]net.Interface, error)) ([]net.Interface, error) {
	if read == nil {
		read = net.Interfaces
	}
	interfaces, err := read()
	if err != nil {
		failure := transportScopeDiagnostic(err)
		reactorLogger().Warn(failure.Message, "code", codeTransportScopeUnknown,
			"error", err, "fix", failure.Fix)
		report.RaiseWarningFix(reportSourceBGP, failure.Code, transportScopeSubject,
			failure.Message, failure.Fix)
		return nil, err
	}
	report.ClearWarning(reportSourceBGP, codeTransportScopeUnknown, transportScopeSubject)
	return interfaces, nil
}

// scopedPeerAddress is the address of a peer with the interface it is on, which a
// link-local peer can take from its local address (bgptypes.NeighborAddress). The peer lookup, the replacement of a peer, the
// duplicate check and the GTSM rules MUST all read a peer through it, so the
// listener and the kernel agree on whose packet it is.
func scopedPeerAddress(s *PeerSettings) netip.Addr {
	return bgptypes.NeighborAddress(s.Address, s.LocalAddress)
}

// peerIsAt reports whether addr names the peer with these settings: as the
// configuration writes the address, which is how a command and a plugin name the
// peer, or with the interface the peer is on, which is how the kernel names the
// source of a connection (scopedPeerAddress). The same address on another
// interface is another neighbor.
func peerIsAt(s *PeerSettings, addr netip.Addr) bool {
	if sameTransportAddress(s.Address, addr) {
		return true
	}
	scoped := scopedPeerAddress(s)
	if scoped == s.Address {
		return false
	}
	return sameTransportAddress(scoped, addr)
}

// validatePeerTransportsLocked checks physical identity against the current
// kernel interface table at the binding boundary. Startup ordering covers a
// selected provider's handshake, not deferred VPP settlement.
// The caller MUST hold r.mu through this check and the listener pass that
// publishes listenersStarted; later AddPeer calls validate their candidate
// before publication. A nil candidate checks the startup set.
// One immutable listing and one key map keep the pass linear in peer count.
// Settings and their configured PeerKeys are never rewritten.
func (r *Reactor) validatePeerTransportsLocked(candidate *PeerSettings) error {
	if candidate != nil {
		return r.validatePeerTransportsInInstanceLocked(canonicalInstance(candidate.NetworkInstance), candidate)
	}
	for _, inst := range r.activeInstancesLocked() {
		if err := r.validatePeerTransportsInInstanceLocked(inst, nil); err != nil {
			return err
		}
	}
	return nil
}

func (r *Reactor) validatePeerTransportsInInstanceLocked(instance string, candidate *PeerSettings) error {
	inst := canonicalInstance(instance)
	pm := r.peerMapLocked(inst)
	settings := make([]*PeerSettings, 0, len(pm)+1)
	for _, peer := range pm {
		settings = append(settings, peer.Settings())
	}
	if candidate != nil {
		settings = append(settings, candidate)
	}
	scoped := false
	for _, peer := range settings {
		if peer.Address.Zone() != "" {
			scoped = true
		}
		if peer.LocalAddress.Zone() != "" {
			scoped = true
		}
	}
	if !scoped {
		// Exact unscoped duplicate/self identities were checked at AddPeer.
		return nil
	}
	interfaces, err := readTransportInterfaces()
	if err != nil {
		return opererr.Wrap(err, "BGP TCP interface scopes cannot be checked",
			"Peers cannot start until their physical interface identities can be distinguished.", transportScopeFix)
	}
	seen := make(map[netip.AddrPort]*PeerSettings, len(settings))
	for _, peer := range settings {
		remote := transportAddressKeyOn(scopedPeerAddress(peer), interfaces)
		local := transportAddressKeyOn(peer.LocalAddress, interfaces)
		if remote == local {
			if !remote.IsLoopback() {
				return opererr.New(fmt.Sprintf("peer %s: address cannot equal local-address", peer.Address),
					"The local and remote TCP addresses select the same physical interface and address.", transportScopeFix)
			}
		}
		key := netip.AddrPortFrom(remote, peer.PeerKey().Port())
		if previous, exists := seen[key]; exists {
			return sameNeighborRefusal(previous, peer, candidate != nil)
		}
		seen[key] = peer
	}
	return nil
}

// sameNeighborRefusal refuses peer, whose neighbor earlier already has. While Ze runs,
// earlier is a running peer and the fix deletes it. At start neither peer runs, so the
// fix opens the configuration that holds both.
func sameNeighborRefusal(earlier, peer *PeerSettings, running bool) error {
	var problem, why, fix textbuf.Buffer
	problem.Str("BGP peers ")
	writePeerWithAddress(&problem, earlier)
	problem.Str(" and ")
	writePeerWithAddress(&problem, peer)
	problem.Str(" are one neighbor: ").Str(scopedPeerAddress(peer).String()).
		Str(", remote port ").Uint(uint64(peer.PeerKey().Port()))
	why.Str("Only one peer can own a remote address and port on one interface.")
	for _, s := range []*PeerSettings{earlier, peer} {
		if scopedPeerAddress(s) == s.Address {
			continue
		}
		why.Str(" The remote ip ").Str(s.Address.String()).Str(" names no interface, so it is on the interface of its local ip ").
			Str(s.LocalAddress.String()).Byte('.')
	}
	if !running {
		why.Str(" Delete one of them there with `delete bgp peer <name>`.")
		return opererr.Wrap(ErrPeerExists, problem.String(), why.String(), "ze config edit")
	}
	why.Str(" The fix ends the session of the running peer.")
	fix.Str(`ze cli -c "delete bgp peer `).Str(earlier.Address.String()).Byte('"')
	return opererr.Wrap(ErrPeerExists, problem.String(), why.String(), fix.String())
}

// writePeerWithAddress names a peer for an operator: its name, and its address as the
// configuration writes it.
func writePeerWithAddress(tb *textbuf.Buffer, s *PeerSettings) {
	if s.Name == "" {
		tb.Str(s.Address.String())
		return
	}
	tb.Str(s.Name).Str(" (").Str(s.Address.String()).Byte(')')
}

// transportAddressKeyOn creates a comparison key, never a configured address.
// Resolved nonzero interfaces share one decimal scope key. An unknown name or
// the default scope retains its exact spelling, as sameTransportAddressOn does.
func transportAddressKeyOn(addr netip.Addr, interfaces []net.Interface) netip.Addr {
	if addr.Zone() == "" {
		return addr
	}
	index, known := transportZoneIndex(addr.Zone(), interfaces)
	if !known {
		return addr
	}
	if index == 0 {
		return addr
	}
	return addr.WithZone(strconv.Itoa(index))
}

// sameTransportAddressOn uses one immutable interface listing. This keeps the
// name-first rule independent of the host's current names in its unit proof.
func sameTransportAddressOn(a, b netip.Addr, interfaces []net.Interface) bool {
	if a == b {
		return true
	}
	if a.WithZone("") != b.WithZone("") {
		return false
	}
	aIndex, aKnown := transportZoneIndex(a.Zone(), interfaces)
	if !aKnown {
		return false
	}
	if aIndex == 0 {
		return false
	}
	bIndex, bKnown := transportZoneIndex(b.Zone(), interfaces)
	if !bKnown {
		return false
	}
	return aIndex == bIndex
}

// transportZoneIndex follows Go net's ipv6ZoneCache.index: an interface name
// wins, even when entirely numeric, then dtoi consumes a decimal prefix and
// saturates at transportZoneIndexMax. Unknown names are unresolved, never an
// alias for another unknown name or for the default zone.
func transportZoneIndex(zone string, interfaces []net.Interface) (int, bool) {
	for _, iface := range interfaces {
		if iface.Name == zone {
			return iface.Index, true
		}
	}
	index := 0
	digits := 0
	for i := range len(zone) {
		digit := zone[i]
		if digit < '0' {
			break
		}
		if digit > '9' {
			break
		}
		digits++
		index = index*10 + int(digit-'0')
		if index >= transportZoneIndexMax {
			return transportZoneIndexMax, true
		}
	}
	return index, digits != 0
}

// listenerForAddressPort finds the existing socket under its original map key.
// An address event or a reload may spell its interface differently. The caller
// MUST hold r.mu; a returned key MUST be used to remove or replace that entry.
func (r *Reactor) listenerForAddressPort(addr netip.Addr, port int) (string, *Listener, bool) {
	return r.listenerForAddressPortInInstance("", addr, port)
}

func (r *Reactor) listenerForAddressPortInInstance(instance string, addr netip.Addr, port int) (string, *Listener, bool) {
	inst := canonicalInstance(instance)
	lmap := r.listenerMapLocked(inst)
	key := net.JoinHostPort(addr.String(), strconv.Itoa(port))
	if listener, found := lmap[key]; found {
		return key, listener, true
	}
	for key, listener := range lmap {
		binding := newListenerBinding(netip.Addr{}, port, listener)
		if !binding.bound.IsValid() {
			// Simulation listeners may have no TCP endpoint. Their exact
			// configured key above is authoritative; no alias is inferred.
			continue
		}
		// No query identity participates while choosing the socket: only
		// its original declaration and actual endpoint can establish a match.
		binding = binding.withStoredDeclaration(key)
		if binding.matches(r, addr) == transportAddressSame {
			return key, listener, true
		}
	}
	return key, nil, false
}

// listenerBinding captures one existing socket's identity while r.mu is held.
// The declaration and the actual TCP endpoint can differ after wildcard binding.
// An absent TCP endpoint leaves declaration-only matching. An invalid stored
// key records its error and makes ownership Unknown. The zero value matches no
// valid address. This value owns no resource and is not cached.
type listenerBinding struct {
	address        netip.Addr
	port           int
	bound          netip.Addr
	declaration    netip.Addr
	declarationErr error
}

// newListenerBinding records the observed endpoint, when the socket has one on
// this port. The caller MUST hold r.mu through every use of the returned value.
func newListenerBinding(addr netip.Addr, port int, listener *Listener) listenerBinding {
	binding := listenerBinding{address: addr.Unmap(), port: port}
	if listener == nil {
		return binding
	}
	bound, ok := unwrapTCPAddr(listener.Addr())
	if !ok {
		return binding
	}
	if bound == nil {
		return binding
	}
	endpoint := bound.AddrPort()
	if int(endpoint.Port()) != port {
		return binding
	}
	binding.bound = endpoint.Addr().Unmap()
	return binding
}

// withStoredDeclaration retains the configured identity of an existing socket.
// An invalid internal key makes the whole claim count Unknown; query and bound
// observations stay available, but cannot justify exclusive or absent ownership.
func (binding listenerBinding) withStoredDeclaration(key string) listenerBinding {
	endpoint, err := netip.ParseAddrPort(key)
	if err != nil {
		binding.declarationErr = err
		return binding
	}
	if int(endpoint.Port()) != binding.port {
		binding.declarationErr = fmt.Errorf("stored listener port %d differs from binding port %d",
			endpoint.Port(), binding.port)
		return binding
	}
	binding.declaration = endpoint.Addr().Unmap()
	return binding
}

// listenerBindingForAddressPort keeps the observed socket when runtime lookup
// established one. The caller MUST hold r.mu until the binding is no longer used.
func (r *Reactor) listenerBindingForAddressPort(addr netip.Addr, port int) listenerBinding {
	return r.listenerBindingForAddressPortInInstance("", addr, port)
}

func (r *Reactor) listenerBindingForAddressPortInInstance(instance string, addr netip.Addr, port int) listenerBinding {
	key, listener, found := r.listenerForAddressPortInInstance(instance, addr, port)
	if !found {
		return newListenerBinding(addr, port, nil)
	}
	return newListenerBinding(addr, port, listener).withStoredDeclaration(key)
}

// matches counts the query, stored declaration or observed endpoint as the same
// binding. A positive identity overrides an unresolved alternate spelling;
// otherwise Unknown stays Unknown. The caller MUST hold r.mu.
func (binding listenerBinding) matches(r *Reactor, candidate netip.Addr) transportAddressMatch {
	if binding.declarationErr != nil {
		return transportAddressUnknown
	}
	if !candidate.IsValid() {
		return transportAddressDifferent
	}
	match := transportAddressDifferent
	if binding.address.IsValid() {
		match = r.sameTransportAddress(candidate, binding.address)
		if match == transportAddressSame {
			return match
		}
	}
	if binding.declaration.IsValid() {
		if binding.declaration != binding.address {
			declarationMatch := r.sameTransportAddress(candidate, binding.declaration)
			if declarationMatch == transportAddressSame {
				return declarationMatch
			}
			if declarationMatch == transportAddressUnknown {
				match = declarationMatch
			}
		}
	}
	if binding.bound.IsValid() {
		if binding.bound != binding.address {
			if binding.bound != binding.declaration {
				boundMatch := r.sameTransportAddress(candidate, binding.bound)
				if boundMatch == transportAddressSame {
					return boundMatch
				}
				if boundMatch == transportAddressUnknown {
					return boundMatch
				}
			}
		}
	}
	return match
}
