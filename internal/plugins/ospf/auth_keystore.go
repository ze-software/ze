// Design: docs/architecture/ospf/ospf-12-auth.md -- OSPFv2 authentication key store.
// Related: internal/plugins/ospf/packet -- the Sign/Verify crypto backend.
// Related: config_auth.go -- interfaceChains resolves the keys that configure loads.
// RFC: standards/rfc/short/rfc2328.md (App D), standards/rfc/short/rfc5709.md, standards/rfc/short/rfc7474.md

package ospf

import (
	"context"
	"errors"
	"math"
	"slices"
	"sync"
	"time"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
	"github.com/ze-software/ze/pkg/zefs"
)

// resolvedKey is one usable key with its decoded secret and the AuType its algorithm
// implies (simple -> AuType 1, md5/hmac-sha-* -> AuType 2).
type resolvedKey struct {
	keyID  uint32
	auType packet.AuType
	algo   string
	secret []byte
	// sendStart/sendStop bound the RFC 5709 / RFC 7210 send-lifetime: this key may sign
	// only while now is within [sendStart, sendStop). A zero bound is unbounded.
	sendStart time.Time
	sendStop  time.Time
	// acceptStart/acceptStop bound the RFC 7474 §4 accept-lifetime: a packet signed with
	// this key verifies only while now is within [acceptStart, acceptStop). A zero bound
	// is unbounded, so a key with no configured accept-lifetime verifies at every time.
	acceptStart time.Time
	acceptStop  time.Time
}

// acceptsAt reports whether k may verify a packet received at now.
//
// RFC 7474 Section 4: "For packet reception, the key validity interval as defined by
// AcceptLifetimeStart and AcceptLifetimeEnd must include the current time."
//
// The window is half-open [acceptStart, acceptStop), which is the interval
// lifetimeBounds documents and selectSendKey already applies to the send side.
func (k *resolvedKey) acceptsAt(now time.Time) bool {
	started := k.acceptStart.IsZero() || !now.Before(k.acceptStart)
	notStopped := k.acceptStop.IsZero() || now.Before(k.acceptStop)
	return started && notStopped
}

// replayKey identifies the anti-replay high-water-mark slot of one neighbor on one
// interface. The two cryptographic AuTypes scope it differently, and replaySlotFor is the
// one place that decides:
//
//   - AuType 2 (RFC 2328 Appendix D, RFC 5709) keeps ONE sequence per neighbor, so pktType
//     is replaySlotNeighbor for every packet type and every key.
//   - AuType 3 (RFC 7474 Section 2) keeps one sequence per neighbor and per packet type, so
//     legitimately reordered packets of different types are not dropped as false replays.
//
// Neither RFC scopes the sequence by Key ID, so the key the packet was signed with is not
// part of the slot.
type replayKey struct {
	iface   string
	rid     types.RouterID
	pktType packet.PacketType
}

// replaySlotNeighbor is the pktType of the single per-neighbor AuType 2 slot. No OSPF
// packet type is 0 (RFC 2328 Section A.3.1 numbers them 1 to 5), so it cannot collide with
// an AuType 3 per-type slot of the same neighbor.
const replaySlotNeighbor packet.PacketType = 0

// replaySlotFor returns the replay slot a verified packet of type pktType, carrying
// cryptographic AuType auType, is checked against and recorded in.
func replaySlotFor(auType packet.AuType, iface string, rid types.RouterID, pktType packet.PacketType) replayKey {
	if auType == packet.AuTypeCryptographicESN {
		// RFC 7474 Section 2: "Upon reception, the sequence number MUST be greater than the
		// sequence number in the last OSPF packet of that type accepted from the sending
		// OSPF neighbor."
		return replayKey{iface: iface, rid: rid, pktType: pktType}
	}
	// RFC 2328 Section D.5.3: "If the cryptographic sequence number found in the OSPF
	// header (see Figure 18) is less than the cryptographic sequence number recorded in
	// the sending neighbor's data structure, the OSPF packet is discarded." Section D.3
	// gives each neighbor data structure one "cryptographic sequence number" field, so a
	// Hello and an LS Ack from the same neighbor share one slot.
	return replayKey{iface: iface, rid: rid, pktType: replaySlotNeighbor}
}

// authStore resolves per-interface key chains (with area `inherit`), selects the signing
// key, accepts any chain key whose accept-lifetime covers the current time on receive
// (hitless rotation), and enforces the RFC 2328 App D / RFC 7474 non-decreasing
// cryptographic sequence number per neighbor.
type authStore struct {
	mu         sync.Mutex
	chains     map[string][]resolvedKey // interface -> keys (sign with the active one, accept any in its window)
	srcByIface map[string][4]byte       // interface -> IPv4 source address (RFC 7474 Apad bind)
	senders    map[string]bool          // the interfaces that send packets (ospfConfig.activeInterfaces)
	sendSeq    map[string]uint32        // interface -> per-packet send counter (low-order word)
	recvSeq    map[replayKey]uint64     // last accepted sequence
	// refused holds the interfaces that must exchange nothing: the operator configured
	// authentication there and no key can provide it (interfaceChains), or the interface used
	// authentication and the new config stops it (configure). signKey signs nothing on one,
	// and verify accepts nothing on one.
	refused map[string]bool
	// bootState says whether bootCount may be used. No cryptographic packet is
	// signed unless it allows that (bootCountState.maySequence).
	bootState bootCountState
	// bootCount is the durable RFC 7474 high-order word. It is a count only when
	// bootState is bootCountHeld or bootCountDetached.
	bootCount uint32
	// nextBootCount advances the durable high word on low-word wrap, and refuses
	// until the daemon has saved one. setBootCount installs it with bootCount.
	nextBootCount func() (uint32, error)
	// now is the wall clock used for send-key selection and for the receive-side
	// accept-lifetime gate. It defaults to time.Now and is overridden in tests for
	// deterministic lifetime windows.
	now func() time.Time
	// lastKeyNoticed records the interfaces already notified that their last key expired
	// (RFC 5709 Section 3.2), so the notification is sent once per chain and not once per
	// packet. configure clears it with the chain it describes.
	lastKeyNoticed map[string]bool
	// sink is the operator event bus the notification goes to; nil when the engine runs
	// without one, in which case the warning log alone carries it.
	sink *eventSink
}

// bootCountState says what authStore.bootCount holds, so that a count that has not
// arrived never reads as the count zero.
type bootCountState uint8

const (
	// bootCountUnspecified is a store newAuthStore did not build: it signs nothing
	// cryptographic.
	bootCountUnspecified bootCountState = iota
	// bootCountDetached is the store of an engine with no daemon state client, which
	// only a test builds. It counts from zero and keeps nothing across a restart.
	bootCountDetached
	// bootCountAwaited is the store of an engine whose daemon has not given it a count
	// yet.
	bootCountAwaited
	// bootCountHeld means bootCount is a count the daemon saved for this engine.
	bootCountHeld
)

// maySequence reports whether a cryptographic sequence number may be built from the
// boot count.
//
// RFC 7474 Section 2: "OSPF routers implementing this specification MUST use available mechanisms to preserve the sequence number's strictly increasing property for the deployed life of the OSPFv2 router (including cold restarts)."
func (b bootCountState) maySequence() bool {
	switch b {
	case bootCountDetached, bootCountHeld:
		return true
	case bootCountUnspecified, bootCountAwaited:
		return false
	}
	panic("BUG: ospf: unknown boot count state")
}

func newAuthStore() *authStore {
	return &authStore{
		chains:         map[string][]resolvedKey{},
		srcByIface:     map[string][4]byte{},
		senders:        map[string]bool{},
		sendSeq:        map[string]uint32{},
		recvSeq:        map[replayKey]uint64{},
		bootState:      bootCountDetached,
		now:            time.Now,
		lastKeyNoticed: map[string]bool{},
	}
}

// setSink installs the operator event bus RFC 5709's last-key notification is sent on.
// Safe for concurrent use.
func (s *authStore) setSink(sink *eventSink) {
	s.mu.Lock()
	s.sink = sink
	s.mu.Unlock()
}

// setBootCount installs the durably incremented high word and the callback used
// to advance it on wrap, which lets the store sign cryptographic packets. The
// callback MUST answer a count only after the daemon saved it, and MUST NOT call
// the store, which holds its lock meanwhile. Safe for concurrent use.
func (s *authStore) setBootCount(bc uint32, increment func() (uint32, error)) {
	s.mu.Lock()
	s.bootCount = bc
	s.bootState = bootCountHeld
	s.nextBootCount = increment
	s.mu.Unlock()
}

// awaitBootCount makes the store refuse every cryptographic packet until
// setBootCount. A store that holds a count keeps it. Safe for concurrent use.
func (s *authStore) awaitBootCount() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.bootState != bootCountHeld {
		s.bootState = bootCountAwaited
	}
}

// awaitsBootCount reports whether iface sends packets signed with a cryptographic key
// chain and the store has no boot count to sign with yet. An interface that never sends
// (passive, loopback, disabled or in no area) awaits nothing. Safe for concurrent use.
func (s *authStore) awaitsBootCount(iface string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.awaitsBootCountLocked(iface)
}

// awaitsBootCountLocked is awaitsBootCount for a caller that holds s.mu.
func (s *authStore) awaitsBootCountLocked(iface string) bool {
	if s.bootState.maySequence() {
		return false
	}
	if !s.senders[iface] {
		return false
	}
	return signsCryptographically(s.chains[iface])
}

// holdsInterface reports whether iface must not start yet: it waits for the boot count, or
// lacksSendKey. An interface that never sends starts at once, because it exchanges no
// packet. Safe for concurrent use.
func (s *authStore) holdsInterface(iface string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.awaitsBootCountLocked(iface) {
		return true
	}
	return s.lacksSendKeyLocked(iface)
}

// lacksSendKey reports whether iface sends packets, has authentication configured and has no
// key that may sign now, because no send-lifetime has started. Safe for concurrent use.
func (s *authStore) lacksSendKey(iface string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.lacksSendKeyLocked(iface)
}

// nextStart answers when a key of iface may sign, and false when one may sign now. Safe for
// concurrent use.
func (s *authStore) nextStart(iface string) (time.Time, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return nextSendStart(s.chains[iface], s.now())
}

// lacksSendKeyLocked is lacksSendKey for a caller that holds s.mu.
func (s *authStore) lacksSendKeyLocked(iface string) bool {
	if !s.senders[iface] {
		return false
	}
	// validateAuth refuses a config with such an interface. The store holds it all the same, so
	// that a missed check can never run it without authentication.
	if s.refused[iface] {
		return true
	}
	// RFC 7474 Section 4
	_, waits := nextSendStart(s.chains[iface], s.now())
	return waits
}

// heldBackInterfaces names, in order, the interfaces that send nothing until the next
// boot count arrives: before the first count each sender with a cryptographic key chain,
// and after it each one whose extended sequence used up its low word. Safe for
// concurrent use.
func (s *authStore) heldBackInterfaces() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var names []string
	for name := range s.senders {
		if s.awaitsBootCountLocked(name) {
			names = append(names, name)
			continue
		}
		// Only the extended sequence asks for another count at its wrap (signKey).
		if s.sendSeq[name] == math.MaxUint32 && usesExtendedSequence(s.chains[name]) {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	return names
}

// stateClient is the daemon RPC surface needed by OSPF. Both internal and external
// plugins use the SDK; protocol-only engines may remain detached from a daemon.
type stateClient interface {
	StateGet(context.Context, string) ([]byte, bool, error)
	StatePut(context.Context, string, []byte) error
	StateIncrement(context.Context, string) (uint32, error)
}

// loadOSPFBootCount requests one atomic durable increment. The caller MUST sign
// nothing after a failed request; a clock-derived value cannot preserve order.
func loadOSPFBootCount(ctx context.Context, client stateClient) (uint32, error) {
	if client == nil {
		return 0, errors.New("ospf: persistent state client is unavailable")
	}
	return client.StateIncrement(ctx, zefs.KeyOSPFAuthBootCount.Key())
}

func authAuType(algo string, esn bool) packet.AuType {
	switch {
	case algo == packet.AuthSimple:
		return packet.AuTypeSimple
	case esn:
		return packet.AuTypeCryptographicESN
	default:
		return packet.AuTypeCryptographic
	}
}

// decodeSecret reveals a `$9$`-encoded secret, falling back to the raw value when it is
// not encoded (plaintext config before commit-time encoding).
func decodeSecret(s string) []byte {
	if plain, err := secret.Decode(s); err == nil {
		return []byte(plain)
	}
	return []byte(s)
}

// configure rebuilds the resolved chains from cfg. Per-neighbor replay state and the
// send counters are preserved across a reconfigure (a key rotation must not reset them).
func (s *authStore) configure(cfg ospfConfig) {
	chains, refused := interfaceChains(cfg)
	srcByIface := make(map[string][4]byte, len(chains))
	for name := range chains {
		// RFC 7474 §5: AuType 3 binds the interface's IPv4 source address into the
		// digest. Capture it here on the config-apply (cold) path so the TX signer
		// hook never makes a per-packet address lookup syscall.
		srcByIface[name] = interfaceIPv4Address(name)
	}
	// spec-ospf-ext-7 AC-18: a virtual link inherits its TRANSIT area's authentication with
	// NO synthetic-interface key registration. Its routed sends go out the transit egress
	// interface (signed against that interface's chain, which is the transit area's) and its
	// receives arrive on the transit ifindex (verified against the same interface). The
	// synthetic virtual interface has no OS ifindex, so a name-keyed entry for it would be
	// dead: both signing and verification key on the real transit interface.
	senders := make(map[string]bool, len(cfg.Interfaces))
	for _, ic := range cfg.activeInterfaces() {
		senders[ic.Name] = true
	}
	s.mu.Lock()
	// The engine stops an interface that is removed, disabled or made passive or loopback only
	// after this call, so a packet can still leave or arrive on it. One that ran with
	// authentication exchanges nothing more. senders is rebuilt each time, so the refusal goes
	// with the next config.
	//
	// RFC 5709 Section 3.2: "it is unacceptable to revert to an unauthenticated condition"
	for name := range s.senders {
		if senders[name] {
			continue
		}
		if s.refused[name] || len(s.chains[name]) > 0 {
			refused[name] = true
		}
	}
	s.chains = chains
	s.refused = refused
	s.srcByIface = srcByIface
	s.senders = senders
	// A new chain is a new key configured: RFC 5709 Section 3.2's infinite lifetime ends
	// with it, and a later expiry of the new chain is notified afresh.
	s.lastKeyNoticed = map[string]bool{}
	now := s.now()
	s.mu.Unlock()
	for name := range senders {
		if next, waits := nextSendStart(chains[name], now); waits {
			logger().Info("ospf: the interface starts when the send-lifetime of its key does",
				"interface", name, "starts", next.Format(time.RFC3339))
		}
	}
}

// signsCryptographically reports whether a chain holds a key whose packets carry a
// sequence number, which is every algorithm except the simple password.
func signsCryptographically(keys []resolvedKey) bool {
	for i := range keys {
		if keys[i].auType != packet.AuTypeSimple {
			return true
		}
	}
	return false
}

// usesExtendedSequence reports whether a chain holds a key that signs with the 64-bit
// extended sequence number (AuType 3).
func usesExtendedSequence(keys []resolvedKey) bool {
	for i := range keys {
		if keys[i].auType == packet.AuTypeCryptographicESN {
			return true
		}
	}
	return false
}

// lastKeyIndex returns the index of the chain's last key: the one whose send-lifetime ends
// last. On a tie it is the one that started latest, and then the one whose accept-lifetime
// ends later. A zero end is unbounded, so it ends last. A short key inside a long one is
// therefore not the last key, although it started later. The caller has already checked keys
// is non-empty.
//
// RFC 5709 Section 3.2: "In the event that the last key associated with an interface
// expires, it is unacceptable to revert to an unauthenticated condition, and not
// advisable to disrupt routing."
func lastKeyIndex(keys []resolvedKey) int {
	last := 0
	for i := 1; i < len(keys); i++ {
		if outlasts(&keys[i], &keys[last]) {
			last = i
		}
	}
	return last
}

// outlasts reports whether k comes after best in the order of lastKeyIndex.
func outlasts(k, best *resolvedKey) bool {
	if !k.sendStop.Equal(best.sendStop) {
		return endsLater(k.sendStop, best.sendStop)
	}
	if !k.sendStart.Equal(best.sendStart) {
		return k.sendStart.After(best.sendStart)
	}
	return endsLater(k.acceptStop, best.acceptStop)
}

// digestSigns reports whether the key that signs at now is a digest key. It is false when no
// key may sign.
func digestSigns(keys []resolvedKey, now time.Time) bool {
	if len(keys) == 0 {
		return false
	}
	k, state := selectSendKey(keys, now)
	if state == sendKeyNotOpen {
		return false
	}
	return k.auType != packet.AuTypeSimple
}

// answers reports whether a received packet of type auType may be held against k. digest says
// whether a digest key signs now (digestSigns). A simple password then counts only when the
// operator wrote the end of its accept-lifetime, which is how a chain moves from a password
// to a digest. A password with no end would let everybody who captured it in, for ever.
//
// This is a departure from RFC 2328 Section 8.2, which has one AuType for each area: "The
// AuType specified in the packet must match the AuType specified for the associated area."
func (k *resolvedKey) answers(auType packet.AuType, digest bool) bool {
	if k.auType != auType {
		return false
	}
	if auType != packet.AuTypeSimple {
		return true
	}
	if !digest {
		return true
	}
	return !k.acceptStop.IsZero()
}

// endsLater reports whether the window end a is later than b, a zero end being
// unbounded.
func endsLater(a, b time.Time) bool {
	if b.IsZero() {
		return false
	}
	return a.IsZero() || a.After(b)
}

// ended reports whether a lifetime whose end is stop is over at now. A zero stop is
// an unbounded lifetime and never ends.
func ended(stop, now time.Time) bool {
	return !stop.IsZero() && !now.Before(stop)
}

// sendKeyState says why selectSendKey answered the key it did, so a key that must not sign
// yet never reads as one that signs.
type sendKeyState uint8

const (
	// sendKeyUnspecified is never answered.
	sendKeyUnspecified sendKeyState = iota
	// sendKeyActive is a key whose send-lifetime includes the time asked about.
	sendKeyActive
	// sendKeyExtended is the chain's last key, whose send-lifetime has ended and which RFC
	// 5709 Section 3.2 keeps in use.
	sendKeyExtended
	// sendKeyNotOpen means no key may sign: the send-lifetime of the last key starts later.
	sendKeyNotOpen
)

// selectSendKey picks the key that signs at time now, and says whether it may. RFC 7210: the
// active send key is the one whose send-lifetime [sendStart, sendStop) covers now; a zero
// bound is unbounded. Among several active keys the latest-starting one wins (the freshest
// rolled-in key). With no active key the answer is the chain's last key. That key signs when
// its send-lifetime has ended, so the implementation never reverts to unauthenticated
// (AuType 0). It MUST NOT sign when its send-lifetime has not started. The caller has
// already checked keys is non-empty.
//
// RFC 7474 Section 4: "For packet transmission, the key validity interval as defined by
// SendLifetimeStart and SendLifetimeEnd must include the current time."
func selectSendKey(keys []resolvedKey, now time.Time) (resolvedKey, sendKeyState) {
	var active *resolvedKey
	for i := range keys {
		k := &keys[i]
		started := k.sendStart.IsZero() || !now.Before(k.sendStart)
		notStopped := k.sendStop.IsZero() || now.Before(k.sendStop)
		if started && notStopped {
			if active == nil || k.sendStart.After(active.sendStart) {
				active = k
			}
		}
	}
	if active != nil {
		return *active, sendKeyActive
	}
	last := keys[lastKeyIndex(keys)]
	if !ended(last.sendStop, now) {
		return last, sendKeyNotOpen
	}
	// RFC 5709 Section 3.2: "In the event that the last key associated with an interface
	// expires, it is unacceptable to revert to an unauthenticated condition, and not
	// advisable to disrupt routing. Therefore, the router should send a "last
	// Authentication Key expiration" notification to the network manager and treat the key
	// as having an infinite lifetime until the lifetime is extended, the key is deleted by
	// network management, or a new key is configured."
	return last, sendKeyExtended
}

// nextSendStart answers when the chain keys may sign, if no key of it may sign at now. The
// answer is false when a key may sign at now, or when the chain is empty.
func nextSendStart(keys []resolvedKey, now time.Time) (time.Time, bool) {
	if len(keys) == 0 {
		return time.Time{}, false
	}
	last, state := selectSendKey(keys, now)
	if state != sendKeyNotOpen {
		return time.Time{}, false
	}
	next := last.sendStart
	for i := range keys {
		start := keys[i].sendStart
		if start.After(now) && start.Before(next) {
			next = start
		}
	}
	return next, true
}

// lastKeyExtendedIndex returns the index of the chain's last key when RFC 5709 Section
// 3.2 extends its accept-lifetime at now. That is so whenever the signer extends the key
// (sendKeyExtended), because a neighbor with the same chain signs with it then, whatever
// other accept window is open. It is also so when no key of the chain accepts at now and the
// last key's accept-lifetime has ended. It returns -1 otherwise, including when the chain's
// windows have not opened yet, which is not an expiry.
func lastKeyExtendedIndex(keys []resolvedKey, now time.Time) int {
	last := lastKeyIndex(keys)
	// RFC 5709 Section 3.2
	if _, state := selectSendKey(keys, now); state == sendKeyExtended {
		return last
	}
	for i := range keys {
		if keys[i].acceptsAt(now) {
			return -1
		}
	}
	if !ended(keys[last].acceptStop, now) {
		return -1
	}
	return last
}

// noticeLocked returns RFC 5709 Section 3.2's notification for iface the first time its
// last key is found expired, and nil after that until configure installs a new chain.
// The caller MUST hold s.mu and MUST pass the result to notifyLastKeyExpiration after
// releasing it.
func (s *authStore) noticeLocked(iface string, keyID uint32, direction string) *lastKeyExpirationEvent {
	if s.lastKeyNoticed[iface] {
		return nil
	}
	s.lastKeyNoticed[iface] = true
	return &lastKeyExpirationEvent{Interface: iface, KeyID: keyID, Direction: direction}
}

// notifyLastKeyExpiration sends notice to the network manager: a warning in the OSPF log
// and a last-key-expiration event on the operator event bus. A nil notice sends nothing.
func notifyLastKeyExpiration(sink *eventSink, notice *lastKeyExpirationEvent) {
	if notice == nil {
		return
	}
	logger().Warn("ospf: last Authentication Key expiration, keeping the key as if its lifetime were infinite",
		"interface", notice.Interface, "key-id", notice.KeyID, "direction", notice.Direction)
	sink.lastKeyExpired(notice)
}

// signKey returns the active signing key, its AuType, the next cryptographic sequence
// number, and the interface's IPv4 source address (for the AuType 3 Apad bind).
// A false result with AuTypeNull means no authentication is configured. A false
// result with another AuType refuses signing; the caller MUST discard that packet.
func (s *authStore) signKey(iface string) (packet.AuthKey, packet.AuType, uint64, [4]byte, bool) {
	var (
		notice *lastKeyExpirationEvent
		sink   *eventSink
	)
	// Deferred first so it runs after the unlock below: the notification never holds s.mu.
	defer func() { notifyLastKeyExpiration(sink, notice) }()

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.refused[iface] {
		// RFC 5709 Section 3.2 (noUsableKey): a refusal, never "no authentication".
		return packet.AuthKey{}, packet.AuTypeCryptographic, 0, [4]byte{}, false
	}
	keys := s.chains[iface]
	if len(keys) == 0 {
		return packet.AuthKey{}, packet.AuTypeNull, 0, [4]byte{}, false
	}
	k, state := selectSendKey(keys, s.now())
	if state == sendKeyNotOpen {
		// RFC 7474 Section 4 (selectSendKey): a refusal, never "no authentication".
		return packet.AuthKey{}, k.auType, 0, [4]byte{}, false
	}
	if state == sendKeyExtended {
		// RFC 5709 Section 3.2
		notice, sink = s.noticeLocked(iface, k.keyID, "send"), s.sink
	}
	var seq uint64
	if k.auType != packet.AuTypeSimple {
		// RFC 7474 Section 2
		if !s.bootState.maySequence() {
			return packet.AuthKey{}, k.auType, 0, [4]byte{}, false
		}
		c := s.sendSeq[iface] + 1
		if k.auType == packet.AuTypeCryptographicESN {
			// RFC 7474 §2: reserve the new high word durably BEFORE emitting the
			// wrapped low word. nextBootCount refuses until the daemon saved one.
			// Commit neither counter after a refusal, so a later packet cannot
			// bypass this gate with a nonzero low word.
			if c == 0 {
				if s.nextBootCount == nil {
					return packet.AuthKey{}, k.auType, 0, [4]byte{}, false
				}
				boot, err := s.nextBootCount()
				if err != nil {
					return packet.AuthKey{}, k.auType, 0, [4]byte{}, false
				}
				if boot <= s.bootCount {
					return packet.AuthKey{}, k.auType, 0, [4]byte{}, false
				}
				s.bootCount = boot
			}
			seq = uint64(s.bootCount)<<32 | uint64(c)
		} else {
			// RFC 2328 App D: a single 32-bit non-decreasing value, seeded from the boot word
			// so it never regresses across a restart (R-8); only the low word ships. The 32-bit
			// space is inherent to App D -- a session that exhausts it must re-key (use the ESN
			// AuType, which carries the full 64-bit sequence, to avoid the wrap entirely).
			seq = uint64(s.bootCount + c)
		}
		s.sendSeq[iface] = c
	}
	return packet.AuthKey{KeyID: k.keyID, Algorithm: k.algo, Secret: k.secret}, k.auType, seq, s.srcByIface[iface], true
}

// verify authenticates wire received from neighbor rid on iface. src is the IPv4 source
// address from the packet's IP header (bound into the AuType 3 Apad per RFC 7474 §5). It
// returns ("", true) when accepted (including when no auth is configured), or a failure
// reason and false. An interface that has authentication configured and no key to use
// accepts nothing.
//
// Only a key whose accept-lifetime covers the current time is tried, so an operator
// retires a key by closing its window while a successor is live, and never has to delete
// it from the chain. The one exception is the chain's last key (lastKeyIndex). It keeps
// verifying as if its lifetime were infinite while the signer extends it, or when its own
// accept-lifetime has ended and no other is open (lastKeyExtendedIndex), and the network manager is
// notified once: RFC 5709 Section 3.2 rules out both the unauthenticated fallback and the
// routing disruption a refusal would cause. A packet whose AuType no key of the chain answers
// for (resolvedKey.answers) is refused as autype-mismatch.
//
// The "accept-lifetime" reason is reported when the window is what refused the packet:
// the sender named a key this chain holds and that key is outside its window, or no key
// of the chain is inside one. A secret that is genuinely wrong still reports
// "digest-mismatch", so the counter sends the operator to the clock or to the key
// material and never to the wrong one of the two.
func (s *authStore) verify(iface string, rid types.RouterID, src [4]byte, wire []byte) (string, bool) {
	s.mu.Lock()
	refused := s.refused[iface]
	keys := s.chains[iface]
	now := s.now()
	extended := -1
	var notice *lastKeyExpirationEvent
	if len(keys) > 0 {
		extended = lastKeyExtendedIndex(keys, now)
	}
	// While a digest signs, a password counts only inside the window the operator wrote, never
	// as an extended last key.
	digest := digestSigns(keys, now)
	if extended >= 0 && ended(keys[extended].acceptStop, now) {
		// RFC 5709 Section 3.2
		notice = s.noticeLocked(iface, keys[extended].keyID, "receive")
	}
	sink := s.sink
	s.mu.Unlock()
	notifyLastKeyExpiration(sink, notice)
	if refused {
		// RFC 5709 Section 3.2 (noUsableKey)
		return "no-usable-key", false
	}
	h, _, err := packet.DecodeHeader(wire)
	if err != nil {
		return "decode", false
	}
	// RFC 2328 Section 8.2: "The AuType specified in the packet must match the AuType
	// specified for the associated area." An interface with no key chain runs Null
	// authentication (AuType 0), so a packet carrying any other AuType is refused there too.
	if len(keys) == 0 {
		if h.AuType != packet.AuTypeNull {
			return "autype-mismatch", false
		}
		return "", true
	}
	// A chain can hold a simple key and cryptographic ones, which is how an interface moves
	// from a password to a digest. While the password signs, the digest keys in their accept
	// window are accepted too. While a digest signs, a password is accepted only inside an
	// accept-lifetime with an end. That departs from RFC 2328 Section 8.2
	// (resolvedKey.answers).
	if !slices.ContainsFunc(keys, func(k resolvedKey) bool { return k.answers(h.AuType, digest) }) {
		return "autype-mismatch", false
	}
	if digest && h.AuType == packet.AuTypeSimple {
		extended = -1
	}
	// senderKeyID is the key the packet itself names. AuType 1 names none, so a
	// simple-password chain answers for the chain as a whole and never per key.
	senderKeyID, senderNamedKey := packet.AuthKeyID(h)
	senderKeyRetired := false
	inWindow := 0
	for i, k := range keys {
		if !k.answers(h.AuType, digest) {
			continue
		}
		// RFC 7474 Section 4: "For packet reception, the key validity interval as
		// defined by AcceptLifetimeStart and AcceptLifetimeEnd must include the current
		// time." A key outside its window is skipped before the digest is computed, so
		// it can neither accept the packet nor record its sequence number. The one
		// exception is the chain's expired last key, whose validity interval RFC 5709
		// Section 3.2 makes infinite ("treat the key as having an infinite lifetime").
		if i != extended && !k.acceptsAt(now) {
			if senderNamedKey && k.keyID == senderKeyID {
				senderKeyRetired = true
			}
			continue
		}
		inWindow++
		seq, ok := packet.Verify(wire, h.AuType, packet.AuthKey{KeyID: k.keyID, Algorithm: k.algo, Secret: k.secret}, src)
		if !ok {
			continue
		}
		if h.AuType == packet.AuTypeSimple {
			return "", true
		}
		// RFC 2328 Section D.5.3, RFC 7474 Section 2
		rk := replaySlotFor(h.AuType, iface, rid, h.Type)
		s.mu.Lock()
		last, seen := s.recvSeq[rk]
		if seen && replayedSequence(h.AuType, seq, last) {
			s.mu.Unlock()
			return "replay", false
		}
		s.recvSeq[rk] = seq
		s.mu.Unlock()
		return "", true
	}
	if senderKeyRetired || inWindow == 0 {
		return "accept-lifetime", false
	}
	if h.AuType == packet.AuTypeSimple {
		return "password-mismatch", false
	}
	return "digest-mismatch", false
}

// replayedSequence reports whether a verified packet's cryptographic sequence number seq
// is a replay against last, the sequence recorded in the packet's replay slot
// (replaySlotFor). The two cryptographic AuTypes carry different rules.
func replayedSequence(auType packet.AuType, seq, last uint64) bool {
	if auType == packet.AuTypeCryptographicESN {
		// RFC 7474 Section 2: "Upon reception, the sequence number MUST be greater than the
		// sequence number in the last OSPF packet of that type accepted from the sending OSPF
		// neighbor. Otherwise, the OSPF packet is considered a replayed packet and dropped."
		return seq <= last
	}
	// RFC 2328 Section D.5.3 (2): "If the cryptographic sequence number found in the OSPF
	// header (see Figure 18) is less than the cryptographic sequence number recorded in the
	// sending neighbor's data structure, the OSPF packet is discarded." The AuType 2 sequence
	// is "non-decreasing" (Section D.3), so an equal sequence is accepted.
	return seq < last
}

// resetNeighbor clears the cryptographic receive-sequence high-water marks for neighbor
// rid on iface. RFC 2328 Appendix D / RFC 7474 §2: when a neighbor goes Down its recorded
// sequence is forgotten so it may re-establish with any sequence (for example after its
// own restart) without being rejected as a replay.
func (s *authStore) resetNeighbor(iface string, rid types.RouterID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for rk := range s.recvSeq {
		if rk.iface == iface && rk.rid == rid {
			delete(s.recvSeq, rk)
		}
	}
}

// resetInterface clears the cryptographic receive-sequence high-water marks for every
// neighbor on iface, used when the interface itself goes Down and all its adjacencies drop.
func (s *authStore) resetInterface(iface string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for rk := range s.recvSeq {
		if rk.iface == iface {
			delete(s.recvSeq, rk)
		}
	}
}
