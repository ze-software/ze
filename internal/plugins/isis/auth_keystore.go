// Design: docs/architecture/isis/isis-10-auth.md -- IS-IS authentication key store.
//
// RFC: standards/rfc/short/rfc5304.md -- area/domain/link-level authentication strings (sec 2)
// RFC: standards/rfc/short/rfc5310.md -- Security Associations keyed by Key ID, algorithm agility (sec 2)
//
// The key store turns the resolved YANG key chains (config.go KeyChainConfig,
// owned by isis-4) into the runtime keys the packet auth backend signs and
// verifies with. It decodes the $9$-encoded secrets to derive the HMAC keys held
// ONLY in memory (internal/component/config/secret), selects a single ACTIVE
// signing key per chain (the active key plus all currently-valid keys accepted
// on receive give hitless rotation, spec AC-4, A-5), and resolves which chain
// applies per PDU class and level:
//
//   - IIH (per-interface): the circuit's level-1/level-2 key-chain (the
//     Link Level Authentication string, RFC 5304 sec 2);
//   - LSP / CSNP / PSNP (per-level): the area key for L1, the domain key for L2
//     (the per-level key-chain, RFC 5304 sec 2).
//
// The store is built once per config apply and read on the hot path (sign on TX,
// verify on RX), so it is immutable after build and safe for concurrent reads.

package isis

import (
	"bytes"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/component/config/secret"
	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
)

// maxKeysPerChain bounds the number of keys the verify path tries per PDU, so a
// configuration (or a forged-PDU flood against a huge chain) cannot amplify CPU
// cost without bound (spec Security Review: resource use). Realistic chains hold
// a handful of keys (an active key plus one or two rotation standbys).
const maxKeysPerChain = 16

// authKey is one resolved, ready-to-use key: the packet-layer key (algorithm +
// decoded secret + key-id) plus the send/accept validity windows for hitless
// rotation. A zero send/accept window means "always valid" (no lifetime set).
type authKey struct {
	key    packet.Key
	send   lifetime
	accept lifetime
}

// lifetime is a [start, end] validity window. A zero value (both unset) means
// "always valid". start unset means "valid from the beginning"; end unset means
// "valid forever".
type lifetime struct {
	start    time.Time
	end      time.Time
	hasStart bool
	hasEnd   bool
}

// contains reports whether t falls within the window. Both ends are inclusive to the
// second: a window that ends at 23:59:59 holds that whole second, so the next key can
// start at 00:00:00 and no time is left between them. An all-unset window always
// contains t.
func (l lifetime) contains(t time.Time) bool {
	if l.hasStart && t.Before(l.start) {
		return false
	}
	if l.hasEnd && t.Truncate(time.Second).After(l.end) {
		return false
	}
	return true
}

// keyChain is a resolved named chain of keys, ordered by key-id (config order).
type keyChain struct {
	name string
	keys []authKey
	// cleartext records configured intent before key decoding, so an unusable
	// password cannot silently turn off ISO 9542 authentication.
	cleartext bool
}

// activeKey returns the key to SIGN with at time now: the first key whose SEND
// lifetime contains now (config order, lowest key-id first). It returns ok=false
// when no key of the chain is valid for sending. A PDU that needs this chain is
// then not sent, and the caller MUST NOT send it unsigned (signerFor reports
// signingBlocked). A chain that holds a key with no send lifetime always has an
// active key.
//
// RFC 5310 Section 3.4: "If IS-IS is unable to find an active key, then the PDU is discarded."
func (c *keyChain) activeKey(now time.Time) (packet.Key, bool) {
	for _, k := range c.keys {
		if k.send.contains(now) {
			return k.key, true
		}
	}
	return packet.Key{}, false
}

// acceptKeys returns every key whose ACCEPT lifetime contains now, for verify
// (RFC 5304 sec 2: an implementation MAY check a set of passwords; spec AC-4
// hitless rotation accepts the old and new key during the overlap window). The
// slice is capped at maxKeysPerChain.
func (c *keyChain) acceptKeys(now time.Time) []packet.Key {
	out := make([]packet.Key, 0, len(c.keys))
	for _, k := range c.keys {
		if !k.accept.contains(now) {
			continue
		}
		out = append(out, k.key)
		if len(out) >= maxKeysPerChain {
			break
		}
	}
	return out
}

// keyStore holds the resolved chains by name plus the per-level (area/domain) and
// per-interface (circuit) chain references. It is immutable after build.
type keyStore struct {
	chains map[string]*keyChain

	// Per-level (LSP/CSNP/PSNP) chains: area key for L1, domain key for L2.
	level1 *keyChain
	level2 *keyChain

	// Per-interface (IIH) chains, keyed by interface name then level. A circuit
	// may set a different chain per level; an unset level inherits no chain.
	ifaceL1 map[string]*keyChain
	ifaceL2 map[string]*keyChain
}

// newKeyStore resolves cfg into a keyStore. It decodes the $9$ secrets to derive
// the HMAC keys (held only in memory), maps the algorithm enum to the packet
// algorithm, and wires the per-level and per-interface chain references from the
// config's key-chain leaves. A config with no key chains yields an empty
// store (authentication disabled, the default).
func newKeyStore(cfg Config) *keyStore {
	ks := &keyStore{
		chains:  make(map[string]*keyChain, len(cfg.KeyChains)),
		ifaceL1: make(map[string]*keyChain),
		ifaceL2: make(map[string]*keyChain),
	}
	for _, kc := range cfg.KeyChains {
		ks.chains[kc.Name] = resolveChain(kc)
	}
	ks.level1 = ks.chains[cfg.Level1AuthKeyChain]
	ks.level2 = ks.chains[cfg.Level2AuthKeyChain]
	for _, ic := range cfg.Interfaces {
		if name := ic.Level1.AuthKeyChain; name != "" {
			if c := ks.chains[name]; c != nil {
				ks.ifaceL1[ic.Name] = c
			}
		}
		if name := ic.Level2.AuthKeyChain; name != "" {
			if c := ks.chains[name]; c != nil {
				ks.ifaceL2[ic.Name] = c
			}
		}
	}
	return ks
}

// resolveChain converts one KeyChainConfig into a runtime keyChain and drops each
// key resolveKey refuses. A dropped key never weakens authentication: the chain
// stays configured, so a PDU that needs it is signed or verified with another key
// of the chain. When no other key is usable, the PDU is not sent and not accepted.
func resolveChain(kc KeyChainConfig) *keyChain {
	out := &keyChain{name: kc.Name}
	for _, k := range kc.Keys {
		if algo, _ := algoFromString(k.Algorithm); algo == packet.AuthAlgoCleartext {
			out.cleartext = true
		}
		if key, ok := resolveKey(k); ok {
			out.keys = append(out.keys, key)
		}
	}
	return out
}

// resolveKey decodes one configured key. It reports false for a key Ze can never
// use: an unknown algorithm, a secret that cannot be read or is empty, a cleartext
// password too long for the authentication TLV, or a window that cannot be read.
// validateKeyChain refuses each of them in a chain in use, so a key is dropped here only
// in a chain nothing uses, or for a config that did not pass that check.
func resolveKey(k KeyConfig) (authKey, bool) {
	algo, ok := algoFromString(k.Algorithm)
	if !ok {
		return authKey{}, false
	}
	plain, ok := decodeSecret(k.Secret)
	if !ok {
		return authKey{}, false
	}
	if len(plain) == 0 {
		return authKey{}, false
	}
	key := packet.Key{Algorithm: algo, Secret: plain, KeyID: k.KeyID}
	_, err := packet.AuthenticationTLVLen(key)
	// refuse-by-default: guards resolveChain -- false drops the key, and a chain with no key left sends and accepts nothing
	if err != nil {
		return authKey{}, false
	}
	send, unread := parseLifetime(k.SendStart, k.SendEnd)
	// refuse-by-default: guards resolveChain -- false drops the key, and a chain with no key left sends and accepts nothing
	if unread != nil {
		return authKey{}, false
	}
	accept, unread := parseLifetime(k.AcceptStart, k.AcceptEnd)
	// refuse-by-default: guards resolveChain -- false drops the key, and a chain with no key left sends and accepts nothing
	if unread != nil {
		return authKey{}, false
	}
	return authKey{key: key, send: send, accept: accept}, true
}

// algoFromString maps the YANG algorithm enum token (ze-isis-conf.yang
// key-chains/key/algorithm) to the packet auth algorithm. The tokens MUST match
// the schema enum (cleartext / hmac-md5 / hmac-sha-1 / hmac-sha-256 / ...).
func algoFromString(s string) (packet.AuthAlgorithm, bool) {
	// enumeration: gated by TestKeyChainAlgorithmVocabularyMatchesModel
	switch s {
	case "cleartext":
		return packet.AuthAlgoCleartext, true
	case "hmac-md5":
		return packet.AuthAlgoHMACMD5, true
	case "hmac-sha-1":
		return packet.AuthAlgoHMACSHA1, true
	case "hmac-sha-224":
		return packet.AuthAlgoHMACSHA224, true
	case "hmac-sha-256":
		return packet.AuthAlgoHMACSHA256, true
	case "hmac-sha-384":
		return packet.AuthAlgoHMACSHA384, true
	case "hmac-sha-512":
		return packet.AuthAlgoHMACSHA512, true
	default:
		return packet.AuthAlgoNone, false
	}
}

// decodeSecret returns the plaintext key material from a config secret leaf. A
// $9$-encoded value is decoded (the same reversible encoding PPPoE/WireGuard use,
// spec A-4); a plaintext value (operator typed it raw before commit auto-encoded
// it) is returned as-is. A decode failure returns ok=false so the key is dropped.
func decodeSecret(s string) ([]byte, bool) {
	if s == "" {
		return nil, false
	}
	if secret.IsEncoded(s) {
		plain, err := secret.Decode(s)
		if err != nil {
			return nil, false
		}
		return []byte(plain), true
	}
	return []byte(s), true
}

// lifetimeBoundError names the bound of a validity window that cannot be read.
type lifetimeBoundError struct {
	bound string // the YANG leaf, start or end
	err   error
}

func (e *lifetimeBoundError) Error() string { return e.bound + ": " + e.err.Error() }

func (e *lifetimeBoundError) Unwrap() error { return e.err }

// parseLifetime builds a validity window from RFC3339 start/end strings. An empty
// string leaves that bound unset (open). A timestamp that cannot be read is an
// error, never an open bound: an operator who wrote an end date means the key to
// stop, and reading it as "no end" would accept that key for ever.
func parseLifetime(start, end string) (lifetime, *lifetimeBoundError) {
	var l lifetime
	if start != "" {
		t, err := time.Parse(time.RFC3339, start)
		if err != nil {
			return lifetime{}, &lifetimeBoundError{bound: startLeaf, err: err}
		}
		l.start = t
		l.hasStart = true
	}
	if end != "" {
		t, err := time.Parse(time.RFC3339, end)
		if err != nil {
			return lifetime{}, &lifetimeBoundError{bound: endLeaf, err: err}
		}
		l.end = t
		l.hasEnd = true
	}
	return l, nil
}

// The YANG containers that hold the two validity windows of a key, and the two leaves
// each one holds.
const (
	sendLifetimeLeaf   = "send-lifetime"
	acceptLifetimeLeaf = "accept-lifetime"
	startLeaf          = "start"
	endLeaf            = "end"
)

// withFormedChains returns c without the key chain of each level that is never
// formed: a level the instance disables, and on an interface also a level its circuit
// disables. No PDU of such a level is sent or accepted, so its chain MUST NOT protect
// anything, be refused for a gap, or be warned about. A key store that decides what
// Ze sends, or what it reports, is built from this config. c is not changed.
func (c Config) withFormedChains() Config {
	if !c.Level.HasL1() {
		c.Level1AuthKeyChain = ""
	}
	if !c.Level.HasL2() {
		c.Level2AuthKeyChain = ""
	}
	c.Interfaces = slices.Clone(c.Interfaces)
	for i := range c.Interfaces {
		ic := &c.Interfaces[i]
		level := interfaceLevel(c.Level, ic.Level)
		if !c.Level.HasL1() || !level.HasL1() {
			ic.Level1.AuthKeyChain = ""
		}
		if !c.Level.HasL2() || !level.HasL2() {
			ic.Level2.AuthKeyChain = ""
		}
	}
	return c
}

// validateKeyChainsWithPrefix refuses the first chain validateKeyChainWithPrefix
// refuses, naming prefix (`isis` or `network instance <name> isis`) in every
// refusal and fix. parseClockFreeConfig MUST call it for every config it admits,
// a partial one included, so validate, commit, reload and startup agree.
func validateKeyChainsWithPrefix(cfg Config, prefix string) error {
	ks := newKeyStore(cfg.withFormedChains())
	for _, kc := range cfg.KeyChains {
		if err := validateKeyChainWithPrefix(prefix, kc, ks.inUse(ks.chains[kc.Name])); err != nil {
			return err
		}
	}
	return nil
}

// sendGaps returns what refuseSendGap says about each chain in use, at now. A commit
// refuses the first one. The start only logs them: the clock can be wrong then, and the
// start MUST NOT refuse a configuration that a commit accepted.
func sendGaps(cfg Config, now time.Time) []*opererr.Error {
	return sendGapsWithPrefix(cfg, now, configRoot)
}

// sendGapsWithPrefix is sendGaps with operator config path prefix (`isis` or
// `network instance <name> isis`) in every refusal and fix.
func sendGapsWithPrefix(cfg Config, now time.Time, prefix string) []*opererr.Error {
	ks := newKeyStore(cfg.withFormedChains())
	var gaps []*opererr.Error
	for _, kc := range cfg.KeyChains {
		chain := ks.chains[kc.Name]
		if !ks.inUse(chain) {
			continue
		}
		if gap := refuseSendGapWithPrefix(prefix, chain, now); gap != nil {
			gaps = append(gaps, gap)
		}
	}
	return gaps
}

// validateKeyChain refuses a default-instance key chain with an invalid key,
// cleartext password, or lifetime window.
func validateKeyChain(kc KeyChainConfig, used bool) error {
	return validateKeyChainWithPrefix(configRoot, kc, used)
}

// validateKeyChainWithPrefix refuses a chain that holds a cleartext password no
// PDU can carry, or a window that cannot be read or does not end after it
// starts. When used says that a level or a circuit uses the chain, it also
// refuses a chain with no key and a key refuseUnusableKeyWithPrefix refuses. An
// unfinished chain that nothing uses does not block a commit. The answer does
// not depend on the clock, so every way a configuration comes in gets the same
// one.
func validateKeyChainWithPrefix(prefix string, kc KeyChainConfig, used bool) error {
	if used && len(kc.Keys) == 0 {
		path := prefix + " key-chains " + configtext.QuoteCommandWord(kc.Name)
		return opererr.New(
			path+" has no key",
			"A level or an interface uses the chain, so IS-IS would send and accept no PDU that needs it. Add a key with the secret your neighbors use, under "+path+" key",
			editConfigFix)
	}
	for _, k := range kc.Keys {
		if used {
			if err := refuseUnusableKeyWithPrefix(prefix, kc.Name, k); err != nil {
				return err
			}
		}
		if err := refuseLongPasswordWithPrefix(prefix, kc.Name, k); err != nil {
			return err
		}
		if err := refuseKeyWindowWithPrefix(prefix, kc.Name, k.KeyID, sendLifetimeLeaf, k.SendStart, k.SendEnd); err != nil {
			return err
		}
		if err := refuseKeyWindowWithPrefix(prefix, kc.Name, k.KeyID, acceptLifetimeLeaf, k.AcceptStart, k.AcceptEnd); err != nil {
			return err
		}
	}
	return nil
}

// editConfigFix is the fix of a refusal when only the operator knows the value to set. A
// command with a placeholder would store the placeholder as the secret.
const editConfigFix = "ze config edit"

// refuseUnusableKeyWithPrefix refuses a key Ze can never sign or verify with:
// one whose algorithm it does not know, or whose secret is absent, cannot be
// decoded or decodes to nothing. It never prints the secret.
func refuseUnusableKeyWithPrefix(prefix, chain string, k KeyConfig) error {
	path := keyPathWithPrefix(prefix, chain, k.KeyID)
	if _, known := algoFromString(k.Algorithm); !known {
		return opererr.New(
			path+" algorithm "+k.Algorithm+" is not an algorithm Ze knows",
			"Ze can sign and verify nothing with this key. Use the algorithm your neighbors use for it",
			"set "+path+" algorithm hmac-sha-256")
	}
	if k.Secret == "" {
		return opererr.New(
			path+" has no secret",
			"Ze can sign and verify nothing with this key. Set the leaf "+path+" secret to the secret your neighbors use",
			editConfigFix)
	}
	plain, decoded := decodeSecret(k.Secret)
	if decoded && len(plain) > 0 {
		return nil
	}
	return opererr.New(
		path+" secret starts with "+secret.Prefix+" and cannot be decoded",
		"Ze reads such a value as an encoded secret, and this one is damaged or not complete, so Ze can sign and verify nothing with this key. Delete that leaf, then set it to the secret your neighbors use",
		"delete "+path+" secret")
}

// refuseLongPasswordWithPrefix refuses a cleartext password longer than one
// authentication TLV can carry. A secret that cannot be decoded has no length
// to check.
func refuseLongPasswordWithPrefix(prefix, chain string, k KeyConfig) error {
	algo, _ := algoFromString(k.Algorithm)
	if algo != packet.AuthAlgoCleartext {
		return nil
	}
	plain, ok := decodeSecret(k.Secret)
	// refuse-by-default: guards validateKeyChainWithPrefix -- the key store drops a key whose secret cannot be decoded, so it never signs or verifies
	if !ok {
		return nil
	}
	_, err := packet.AuthenticationTLVLen(packet.Key{Algorithm: algo, Secret: plain})
	if err == nil {
		return nil
	}
	path := keyPathWithPrefix(prefix, chain, k.KeyID) + " secret"
	return opererr.Wrap(err,
		path+" is longer than 254 octets",
		"An IS-IS PDU cannot carry a longer cleartext password, so Ze can never use the key. Delete that leaf, then set it to a password of 254 octets or fewer",
		"delete "+path)
}

// The words a refusal ends with when its fix deletes an end or a start. The command
// alone leaves a key that is valid for longer than the operator meant.
const (
	noEndLeft   = "After the delete the key never ends, so set a new end if the key must stop"
	noStartLeft = "After the delete the key is valid at once, so set a new start if the key must wait"
)

// refuseKeyWindowWithPrefix refuses a window of a key that cannot be read, or
// whose end is not after its start. A window that ends when it starts still
// holds that second (lifetime.contains), but one second is of no use to any
// rollover.
func refuseKeyWindowWithPrefix(prefix, chain string, keyID uint16, window, start, end string) error {
	l, unread := parseLifetime(start, end)
	if unread != nil {
		left := noStartLeft
		if unread.bound == endLeaf {
			left = noEndLeft
		}
		path := keyLeafPathWithPrefix(prefix, chain, keyID, window, unread.bound)
		return opererr.Wrap(unread,
			path+" is not a date and time in RFC 3339 format",
			left+". Ze refuses the key now, because it cannot tell when the key is valid",
			"delete "+path)
	}
	if !l.hasStart {
		return nil
	}
	if !l.hasEnd {
		return nil
	}
	if l.end.After(l.start) {
		return nil
	}
	endPath := keyLeafPathWithPrefix(prefix, chain, keyID, window, endLeaf)
	return opererr.New(
		endPath+" "+end+" is not after "+keyLeafPathWithPrefix(prefix, chain, keyID, window, startLeaf)+" "+start,
		"The key would be valid for one second at most, so one of the two dates is wrong. "+noEndLeft,
		"delete "+endPath)
}

// refuseSendGap refuses a default-instance key chain that has a future gap
// between two send windows.
func refuseSendGap(chain *keyChain, now time.Time) *opererr.Error {
	return refuseSendGapWithPrefix(configRoot, chain, now)
}

// refuseSendGapWithPrefix refuses a chain when, between the end of one send
// window and the start of the next, no key of the chain can sign. Ze sends
// nothing that needs the chain during such a gap, so its adjacencies go down.
// An absent bound is open. The time before the first window and after the last
// one is not a gap: an operator can commit a chain in advance, and can let a
// chain end. A window holds the whole second it ends in, so a start one second
// after an end leaves no gap.
//
// A gap that is over at now is not refused, because it can never stop a PDU
// again. chain holds only the keys Ze can use, so a key it dropped never covers
// a gap.
func refuseSendGapWithPrefix(prefix string, chain *keyChain, now time.Time) *opererr.Error {
	if len(chain.keys) == 0 {
		return nil
	}
	keys := slices.Clone(chain.keys)
	slices.SortStableFunc(keys, func(a, b authKey) int {
		return a.send.start.Compare(b.send.start)
	})
	latest := keys[0] // the key whose send window ends last so far
	for _, next := range keys[1:] {
		if !latest.send.hasEnd {
			return nil // latest signs for ever, so no later gap can exist
		}
		// The first instant latest no longer holds, as lifetime.contains judges it.
		over := latest.send.end.Truncate(time.Second).Add(time.Second)
		if next.send.start.After(over) && next.send.start.After(now) {
			end := latest.send.end.Format(time.RFC3339Nano)
			startPath := keyLeafPathWithPrefix(prefix, chain.name, next.key.KeyID, sendLifetimeLeaf, startLeaf)
			return opererr.New(
				startPath+" "+next.send.start.Format(time.RFC3339Nano)+" is after "+
					keyLeafPathWithPrefix(prefix, chain.name, latest.key.KeyID, sendLifetimeLeaf, endLeaf)+" "+end,
				"No key of the chain can sign between those two times, so Ze would send no PDU that needs the chain and its adjacencies would go down",
				"set "+startPath+" "+end)
		}
		if !next.send.hasEnd || next.send.end.After(latest.send.end) {
			latest = next
		}
	}
	return nil
}

// keyPath names a default-instance key as the operator types it on a command
// line, with the chain name in quotes when the command reader needs them.
func keyPath(chain string, keyID uint16) string {
	return keyPathWithPrefix(configRoot, chain, keyID)
}

// keyPathWithPrefix names a key under prefix (`isis` or
// `network instance <name> isis`) as the operator types it on a command line.
func keyPathWithPrefix(prefix, chain string, keyID uint16) string {
	var path textbuf.Buffer
	return path.Str(prefix).Str(" key-chains ").Str(configtext.QuoteCommandWord(chain)).Str(" key ").Uint16(keyID).String()
}

// keyLeafPathWithPrefix names one bound of one window of a key under prefix.
func keyLeafPathWithPrefix(prefix, chain string, keyID uint16, window, bound string) string {
	return keyPathWithPrefix(prefix, chain, keyID) + " " + window + " " + bound
}

// ---- per-PDU-class chain resolution ----

// helloChain returns the per-interface (IIH) chain for a circuit at a level, or
// nil when none is configured. A nil chain is the only state in which an IIH at
// that level is sent and accepted without authentication. A chain with no usable
// key is not nil, and then no IIH is sent or accepted.
func (ks *keyStore) helloChain(iface string, level lsdbLevel) *keyChain {
	if ks == nil {
		return nil
	}
	if level == levelTwo {
		return ks.ifaceL2[iface]
	}
	return ks.ifaceL1[iface]
}

// p2pSendChain returns the chain that signs a point-to-point IIH negotiated at
// level: that level's chain, or the other level's chain when only the other one
// is configured. One IIH serves both levels, and verifyFrame requires
// authentication on it when either level has a chain, so an unsigned IIH would be
// refused by a neighbor with the same config.
func (ks *keyStore) p2pSendChain(iface string, level lsdbLevel) *keyChain {
	if c := ks.helloChain(iface, level); c != nil {
		return c
	}
	if level == levelTwo {
		return ks.helloChain(iface, levelOne)
	}
	return ks.helloChain(iface, levelTwo)
}

// circuitAuthenticated reports whether a resolved chain protects the IIH of this
// circuit, at either level. `show isis interface` reports it, so it asks the
// RESOLVED chain rather than the configured name: a name that resolved to no chain
// leaves the circuit sending and accepting unsigned hellos, and an operator MUST
// NOT be told such a circuit is authenticated. A chain with no usable key counts:
// that circuit sends and accepts no hello at all, so nothing unsigned passes.
func (ks *keyStore) circuitAuthenticated(iface string) bool {
	for _, level := range []lsdbLevel{levelOne, levelTwo} {
		if ks.helloChain(iface, level) != nil {
			return true
		}
	}
	return false
}

// inUse reports whether c protects a level or a circuit.
func (ks *keyStore) inUse(c *keyChain) bool {
	if c == ks.level1 {
		return true
	}
	if c == ks.level2 {
		return true
	}
	for _, chains := range []map[string]*keyChain{ks.ifaceL1, ks.ifaceL2} {
		for _, used := range chains {
			if used == c {
				return true
			}
		}
	}
	return false
}

// levelChain returns the per-level (LSP/CSNP/PSNP) chain for a level: the area
// key for L1, the domain key for L2 (RFC 5304 sec 2). nil means that no chain is
// configured, so the level is unauthenticated.
func (ks *keyStore) levelChain(level lsdbLevel) *keyChain {
	if ks == nil {
		return nil
	}
	if level == levelTwo {
		return ks.level2
	}
	return ks.level1
}

// lsdbLevel is a local level discriminator so the key store does not import the
// lsdb or adjacency packages (it is a leaf used by the engine wiring, which
// maps lsdb.Level / adjacency.Level into it).
type lsdbLevel uint8

const (
	levelOne lsdbLevel = iota
	levelTwo
)

// signingState says what a chain lets Ze do with a PDU it is about to send.
type signingState uint8

const (
	// signingUnspecified is the zero value, which signerFor never returns.
	signingUnspecified signingState = iota
	// signingOff: no chain is configured, so the PDU is sent unsigned.
	signingOff
	// signingReady: the chain has an active key, so the PDU is signed with it.
	signingReady
	// signingBlocked: a chain is configured and none of its keys is valid for
	// sending, so the PDU MUST NOT be sent.
	signingBlocked
)

// pduSigner is what a chain signs with at one instant. The engine keeps the one
// each origination asked for, so a different key re-originates the LSP. Whether a
// stored LSP may go out is not read from that record: signed judges the LSP itself.
// key holds the secret, so a pduSigner MUST NOT be logged or shown.
type pduSigner struct {
	state signingState
	chain string // the chain name, for a log line only
	key   packet.Key
}

// equal reports whether both signers give a PDU the same authentication. The
// chain name does not count, because it is not on the wire.
func (s pduSigner) equal(o pduSigner) bool {
	if s.state != o.state {
		return false
	}
	if s.key.Algorithm != o.key.Algorithm {
		return false
	}
	if s.key.KeyID != o.key.KeyID {
		return false
	}
	return bytes.Equal(s.key.Secret, o.key.Secret)
}

// signed reports whether the encoded LSP lsp carries exactly the authentication s
// gives now: none when no chain is set, and a value made with the active key when
// one is. It is false while the chain has no active key. It reads the bytes that
// would go out, so no record of an earlier origination can make it wrong.
func (s pduSigner) signed(lsp []byte) bool {
	switch s.state {
	case signingOff:
		decoded, err := packet.DecodePDU(lsp)
		// refuse-by-default: guards holdOwnLSP -- false keeps an LSP that cannot be read off the wire
		if err != nil {
			return false
		}
		defer decoded.Release()
		if decoded.LSP == nil {
			return false
		}
		return packet.AuthTLVIndex(decoded.LSP.TLVs) < 0
	case signingReady:
		err := packet.VerifyPDU(lsp, []packet.Key{s.key})
		// refuse-by-default: guards holdOwnLSP -- the error means the LSP carries other authentication, and false keeps it off the wire
		return err == nil
	case signingBlocked:
		return false
	case signingUnspecified:
		panic("BUG: IS-IS PDU signer used before signerFor set its state")
	default:
		panic("BUG: invalid IS-IS signing state")
	}
}

// signerFor returns what chain c signs with at now. A nil chain signs nothing.
func (ks *keyStore) signerFor(c *keyChain, now time.Time) pduSigner {
	if c == nil {
		return pduSigner{state: signingOff}
	}
	key, ok := ks.signKey(c, now)
	if !ok {
		return pduSigner{state: signingBlocked, chain: c.name}
	}
	return pduSigner{state: signingReady, chain: c.name, key: key}
}

// signKey returns the active signing key for a chain at now, or ok=false when no
// chain is set or no key is valid for sending. A caller that sends a PDU asks
// signerFor, which tells those two apart.
func (ks *keyStore) signKey(c *keyChain, now time.Time) (packet.Key, bool) {
	if c == nil {
		return packet.Key{}, false
	}
	return c.activeKey(now)
}

// verifyKeys returns the keys accepted on receive for a chain at now, or nil when
// no chain is set. An empty answer does not say why it is empty: the caller MUST
// ask first whether a chain is set, and MUST refuse the PDU when one is.
func (ks *keyStore) verifyKeys(c *keyChain, now time.Time) []packet.Key {
	if c == nil {
		return nil
	}
	return c.acceptKeys(now)
}

// configured reports whether the store holds any chain at all (so the engine can
// skip the sign/verify hooks entirely when no auth is configured).
func (ks *keyStore) configured() bool {
	return ks != nil && len(ks.chains) > 0
}
