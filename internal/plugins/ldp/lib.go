// Design: docs/architecture/ldp/mpls-ldp.md -- LDP Label Information Base
// Related: wire.go -- label/FEC types
// Related: discovery.go -- adjacency keys used for peer identification
//
// RFC 5036 Section 2.6: The LIB stores FEC-to-label bindings.
// Each entry maps (FEC, peer) -> label. Downstream unsolicited mode:
// the peer sends Label Mapping without being asked.
package ldp

import (
	"errors"
	"net/netip"
	"slices"
	"strings"
	"sync"

	mplsfibevents "github.com/ze-software/ze/internal/core/mplsfib"
)

// ErrLabelSpaceExhausted is returned when every local label from 16 to
// MaxLabel is bound. The LIB never frees a local label, so the condition holds
// until the process restarts.
var ErrLabelSpaceExhausted = errors.New("ldp: every local label from 16 to 1048575 is bound")

// LabelBinding is a single FEC-to-label binding from a peer.
type LabelBinding struct {
	FEC      netip.Prefix
	Label    uint32
	PeerKey  string
	PeerAddr netip.Addr
	// NextHop is the resolved data-plane next hop for this binding (from the
	// peer's Address message, falling back to PeerAddr).
	NextHop netip.Addr
	// NextHops is the deduplicated list of candidate next hops (the directly
	// connected next hop from pickNextHop, every peer-advertised interface
	// address, and PeerAddr) emitted on (mpls-fib, label-binding) so sysrib
	// matches targeted and loopback sessions as well as single-hop peers.
	NextHops []netip.Addr
}

// bindingNextHops builds the deduplicated candidate next-hop list for a remote
// LDP binding: primary (from pickNextHop) first, then every peer-advertised
// interface address, then peerAddr. Carrying all three mitigates targeted and
// loopback LDP sessions whose TCP transport address differs from the IGP link
// next hop.
func bindingNextHops(primary netip.Addr, peerAddrs []netip.Addr, peerAddr netip.Addr) []netip.Addr {
	out := make([]netip.Addr, 0, len(peerAddrs)+2)
	add := func(a netip.Addr) {
		if !a.IsValid() {
			return
		}
		a = a.Unmap()
		if slices.Contains(out, a) {
			return
		}
		out = append(out, a)
	}
	add(primary)
	for _, a := range peerAddrs {
		add(a)
	}
	add(peerAddr)
	if len(out) == 0 {
		return nil
	}
	return out
}

// localBinding is a FEC-to-label binding this LSR originates. In downstream
// unsolicited mode the same local label is advertised to every peer (per-platform
// label space, RFC 5036 Section 2.3), so a local binding is keyed by FEC only.
type localBinding struct {
	FEC   netip.Prefix
	Label uint32
}

// remoteBindingsMax bounds the bindings that all peers together have in the LIB.
// Nothing authenticates an LDP peer, and each label it maps stays until the session
// ends. A large network has tens of thousands of prefixes, times its peers.
const remoteBindingsMax = 500_000

// errTooManyLabels says that the peers mapped more than remoteBindingsMax labels.
var errTooManyLabels = errors.New("the LDP neighbors together mapped more than 500000 labels")

// LIB is the Label Information Base. Thread-safe.
type LIB struct {
	mu         sync.RWMutex
	bindings   map[string]map[string]*LabelBinding // FEC prefix string -> peer key -> binding
	local      map[string]*localBinding            // FEC prefix string -> local binding
	localAddrs []netip.Addr
	remote     int             // how many bindings of peers are held
	usedLabels map[uint32]bool // local labels currently allocated
	nextLabel  uint32
}

// newLIB creates an empty Label Information Base.
// Local labels start at 16 (0-15 are reserved per RFC 3032).
func newLIB() *LIB {
	return &LIB{
		bindings:   make(map[string]map[string]*LabelBinding),
		local:      make(map[string]*localBinding),
		usedLabels: make(map[uint32]bool),
		nextLabel:  16,
	}
}

// allocateLabelLocked returns the next free local label, skipping any already in
// use so the wrap from MaxLabel back to 16 cannot hand out a duplicate. Caller
// holds l.mu. When every label from 16 to MaxLabel is in use it returns
// ErrLabelSpaceExhausted and binds nothing.
func (l *LIB) allocateLabelLocked() (uint32, error) {
	for attempts := 0; attempts <= MaxLabel-16; attempts++ {
		label := l.nextLabel
		l.nextLabel++
		if l.nextLabel > MaxLabel {
			l.nextLabel = 16
		}
		if !l.usedLabels[label] {
			l.usedLabels[label] = true
			return label, nil
		}
	}
	// RFC 3031 Section 3.14: "In all other cases, Rd MUST NOT distribute to Ru
	// bindings of the same label value to two different FECs."
	return 0, ErrLabelSpaceExhausted
}

// AllocateLabel returns the next available local label, or
// ErrLabelSpaceExhausted when none is free.
func (l *LIB) AllocateLabel() (uint32, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.allocateLabelLocked()
}

// EnsureLocal returns the local binding for fec, allocating a local label on
// first use. Idempotent: repeated calls for the same FEC return the same label,
// so a FEC keeps one stable local label across all sessions and reloads. When
// no label is free it returns ErrLabelSpaceExhausted and stores no binding, so
// the FEC is never advertised with a label another FEC holds.
func (l *LIB) EnsureLocal(fec netip.Prefix) (localBinding, error) {
	key := fec.String()
	l.mu.Lock()
	defer l.mu.Unlock()
	if b, ok := l.local[key]; ok {
		return *b, nil
	}
	// RFC 3031 Section 3.14
	label, err := l.allocateLabelLocked()
	if err != nil {
		return localBinding{}, err
	}
	b := &localBinding{FEC: fec, Label: label}
	l.local[key] = b
	return *b, nil
}

// localBindings returns a snapshot of all local bindings.
func (l *LIB) localBindings() []localBinding {
	l.mu.RLock()
	defer l.mu.RUnlock()
	out := make([]localBinding, 0, len(l.local))
	for _, b := range l.local {
		out = append(out, *b)
	}
	return out
}

// SetLocalAddresses records the host interface addresses advertised to LDP peers
// via Address messages once a session reaches the operational state.
func (l *LIB) SetLocalAddresses(addrs []netip.Addr) {
	l.mu.Lock()
	l.localAddrs = slices.Clone(addrs)
	l.mu.Unlock()
}

// localAddresses returns a snapshot of the recorded local interface addresses.
func (l *LIB) localAddresses() []netip.Addr {
	l.mu.RLock()
	defer l.mu.RUnlock()
	return slices.Clone(l.localAddrs)
}

// AddRemote stores a label binding received from a peer. nextHop is the resolved
// data-plane next hop for the binding (see LabelBinding.NextHop).
func (l *LIB) AddRemote(fec netip.Prefix, label uint32, peerKey string, peerAddr, nextHop netip.Addr) {
	var nextHops []netip.Addr
	if label != ImplicitNull {
		nextHops = bindingNextHops(nextHop, nil, peerAddr)
	}
	l.AddRemoteWithNextHops(fec, label, peerKey, peerAddr, nextHops)
}

// AddRemoteWithNextHops stores a label binding received from a peer together
// with its deduplicated candidate next-hop list for (mpls-fib, label-binding)
// publication and replay. It answers false, and stores nothing, when the peers hold
// remoteBindingsMax bindings. The bindings of a peer share nextHops, so the caller
// MUST NOT change it afterward.
func (l *LIB) AddRemoteWithNextHops(fec netip.Prefix, label uint32, peerKey string, peerAddr netip.Addr, nextHops []netip.Addr) bool {
	fec = fec.Masked()
	key := fec.String()
	var primary netip.Addr
	if len(nextHops) > 0 {
		primary = nextHops[0]
	}
	l.mu.Lock()
	defer l.mu.Unlock()

	peers, ok := l.bindings[key]
	if _, held := peers[peerKey]; !held {
		if l.remote >= remoteBindingsMax {
			return false
		}
		l.remote++
	}
	if !ok {
		peers = make(map[string]*LabelBinding)
		l.bindings[key] = peers
	}
	peers[peerKey] = &LabelBinding{
		FEC:      fec,
		Label:    label,
		PeerKey:  peerKey,
		PeerAddr: peerAddr,
		NextHop:  primary,
		NextHops: nextHops,
	}
	return true
}

// removeRemote removes a label binding from a peer, returning the removed
// binding and whether one was present.
func (l *LIB) removeRemote(fec netip.Prefix, peerKey string) (*LabelBinding, bool) {
	key := fec.Masked().String()
	l.mu.Lock()
	defer l.mu.Unlock()

	peers, ok := l.bindings[key]
	if !ok {
		return nil, false
	}
	binding, ok := peers[peerKey]
	if !ok {
		return nil, false
	}
	delete(peers, peerKey)
	l.remote--
	if len(peers) == 0 {
		delete(l.bindings, key)
	}
	return binding, true
}

// removeAllForPeer removes all bindings from a specific peer.
// Returns the removed bindings.
func (l *LIB) removeAllForPeer(peerKey string) []*LabelBinding {
	l.mu.Lock()
	defer l.mu.Unlock()

	var removed []*LabelBinding
	for fecKey, peers := range l.bindings {
		if b, ok := peers[peerKey]; ok {
			removed = append(removed, b)
			delete(peers, peerKey)
			l.remote--
		}
		if len(peers) == 0 {
			delete(l.bindings, fecKey)
		}
	}
	return removed
}

// LookupRemote returns the remote binding for a FEC from a specific peer.
func (l *LIB) LookupRemote(fec netip.Prefix, peerKey string) (*LabelBinding, bool) {
	key := fec.Masked().String()
	l.mu.RLock()
	defer l.mu.RUnlock()

	peers, ok := l.bindings[key]
	if !ok {
		return nil, false
	}
	b, ok := peers[peerKey]
	if !ok {
		return nil, false
	}
	cp := *b
	cp.NextHops = slices.Clone(b.NextHops)
	return &cp, true
}

// activePeerIDs returns the sorted list of peer keys that currently hold at
// least one remote binding in the LIB.
func (l *LIB) activePeerIDs() []string {
	l.mu.RLock()
	defer l.mu.RUnlock()

	seen := make(map[string]struct{})
	for _, peers := range l.bindings {
		for peerKey := range peers {
			seen[peerKey] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for peerKey := range seen {
		out = append(out, peerKey)
	}
	slices.Sort(out)
	return out
}

// activeRemoteLabelBindings returns a deterministic snapshot of every active
// remote non-Implicit-NULL binding formatted for (mpls-fib, label-binding)
// replay.
//
// RFC 5036 Section 3.5.7: "An LSR receiving a Label Mapping message from a
// downstream LSR for a Prefix SHOULD NOT use the label for forwarding unless
// its routing table contains an entry that exactly matches the FEC Element."
// RFC 3032 Section 2.1: "A value of 3 represents the \"Implicit NULL Label\".
// This is a label that an LSR may assign and distribute, but which never
// actually appears in the encapsulation."
func (l *LIB) activeRemoteLabelBindings() []mplsfibevents.LabelBinding {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var out []mplsfibevents.LabelBinding
	for _, peers := range l.bindings {
		for _, b := range peers {
			if b.Label == ImplicitNull {
				continue
			}
			if !b.FEC.IsValid() {
				continue
			}
			if b.PeerKey == "" {
				continue
			}
			if len(b.NextHops) == 0 {
				continue
			}
			out = append(out, mplsfibevents.LabelBinding{
				Action:   mplsfibevents.LabelBindingAdd,
				FEC:      b.FEC.Masked(),
				PeerID:   b.PeerKey,
				NextHops: slices.Clone(b.NextHops),
				Label:    b.Label,
			})
		}
	}
	slices.SortFunc(out, func(a, b mplsfibevents.LabelBinding) int {
		if cmp := strings.Compare(a.PeerID, b.PeerID); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.FEC.String(), b.FEC.String())
	})
	return out
}

// allBindings returns a snapshot of all remote bindings.
func (l *LIB) allBindings() []LabelBinding {
	l.mu.RLock()
	defer l.mu.RUnlock()

	var out []LabelBinding
	for _, peers := range l.bindings {
		for _, b := range peers {
			cp := *b
			cp.NextHops = slices.Clone(b.NextHops)
			out = append(out, cp)
		}
	}
	return out
}

// Len returns the total number of bindings.
func (l *LIB) Len() int {
	l.mu.RLock()
	defer l.mu.RUnlock()

	return l.remote
}
