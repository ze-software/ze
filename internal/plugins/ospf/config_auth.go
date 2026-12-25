// Design: docs/architecture/ospf/ospf-12-auth.md -- which keys an interface runs with, and what refuses one.
// Related: config.go -- validateConfig refuses a commit, a reload and a start through validateAuth.
// Related: auth_keystore.go -- (*authStore).configure loads what interfaceChains resolves.
// Related: doctor.go -- authDiagnostics and keyChainDiagnostics report what this file refuses or warns of.
// RFC: standards/rfc/short/rfc2328.md (App D), standards/rfc/short/rfc5709.md, standards/rfc/short/rfc7474.md

package ospf

import (
	"errors"
	"slices"
	"time"

	"github.com/ze-software/ze/internal/core/configtext"
	"github.com/ze-software/ze/internal/core/opererr"
	"github.com/ze-software/ze/internal/core/textbuf"
	"github.com/ze-software/ze/internal/plugins/ospf/packet"
	"github.com/ze-software/ze/internal/plugins/ospf/types"
)

var (
	// ErrKeyLifetimeInverted refuses a lifetime that ends at or before it starts.
	ErrKeyLifetimeInverted = errors.New("ospf: a key lifetime must end after it starts")
	// ErrKeySecretMissing refuses a key that has no secret.
	ErrKeySecretMissing = errors.New("ospf: a key must have a secret")
	// ErrKeyAlgorithm refuses an algorithm the signer has no case for.
	ErrKeyAlgorithm = errors.New("ospf: unknown key algorithm")
	// ErrAuthNoUsableKey refuses an interface that asks for authentication and gets no key.
	ErrAuthNoUsableKey = errors.New("ospf: authentication is configured and no key can be used")
	// ErrAuthNoneWithKeyChain refuses an interface that turns authentication off and names a key chain.
	ErrAuthNoneWithKeyChain = errors.New("ospf: authentication mode none contradicts the key chain of the interface")
)

const (
	// simpleSecretOctetsMax is the size of the AuType 1 authentication field.
	simpleSecretOctetsMax = packet.AuthFieldLen
	// md5SecretOctetsMax is the size of the key appended to a Keyed-MD5 packet.
	md5SecretOctetsMax = 16
	// cryptoKeyIDMax is the highest Key ID the one-octet field of AuType 2 holds.
	cryptoKeyIDMax = 255

	leafSendLifetime   = "send-lifetime"
	leafAcceptLifetime = "accept-lifetime"

	// authModeNone is the interface mode that asks for no authentication.
	authModeNone = "none"
)

// authRootPath returns rootPath or the default OSPF root when empty.
func authRootPath(rootPath string) string {
	if rootPath == "" {
		return Namespace
	}
	return rootPath
}

// chainPathFor is the config path of the key chain name under rootPath.
func chainPathFor(rootPath, name string) string {
	return authRootPath(rootPath) + " key-chains " + configtext.QuoteCommandWord(name)
}

// keyPathFor is the config path of the key id of kc under rootPath.
func keyPathFor(rootPath string, kc *keyChainConfig, id uint32) string {
	var tb textbuf.Buffer
	return tb.Str(chainPathFor(rootPath, kc.Name)).Str(" key ").Uint32(id).String()
}

// keyPath is the config path of the key id of kc, as a command takes it.
func keyPath(kc *keyChainConfig, id uint32) string {
	return keyPathFor(Namespace, kc, id)
}

// interfaceAuthPathFor is the config path of the authentication of ic under rootPath.
func interfaceAuthPathFor(rootPath string, ic *interfaceConfig) string {
	return authRootPath(rootPath) + " interfaces interface " + configtext.QuoteCommandWord(ic.Name) + " authentication"
}

// interfaceAuthPath is the config path of the authentication of ic, as a command takes it.
func interfaceAuthPath(ic *interfaceConfig) string {
	return interfaceAuthPathFor(Namespace, ic)
}

// keyFixFor is the command that sets rest under the key k of kc at rootPath.
func keyFixFor(rootPath string, kc *keyChainConfig, k *keyConfig, rest string) string {
	return "set " + keyPathFor(rootPath, kc, k.KeyID) + " " + rest
}

// keyFix is the command that sets rest under the key k of kc.
func keyFix(kc *keyChainConfig, k *keyConfig, rest string) string {
	return keyFixFor(Namespace, kc, k, rest)
}

// keyProblem opens a problem text with the chain and the key it is about.
func keyProblem(kc *keyChainConfig, k *keyConfig) *textbuf.Buffer {
	return textbuf.New().Str("OSPF key chain ").Quoted(kc.Name).Str(" key ").Uint32(k.KeyID)
}

// resolveKeyWithPath builds the runtime form of one configured key, and refuses a key that
// could never sign or verify a packet as it is written. It is the only constructor of a
// resolvedKey from config, so the commit and the key store agree on which keys exist.
func resolveKeyWithPath(rootPath string, kc *keyChainConfig, k *keyConfig) (resolvedKey, *opererr.Error) {
	if refusal := checkKeyAlgorithm(rootPath, kc, k); refusal != nil {
		return resolvedKey{}, refusal
	}
	keySecret, refusal := resolveSecret(rootPath, kc, k)
	if refusal != nil {
		return resolvedKey{}, refusal
	}
	sendStart, sendStop, refusal := keyWindow(rootPath, kc, k, leafSendLifetime, k.SendLifetime)
	if refusal != nil {
		return resolvedKey{}, refusal
	}
	acceptStart, acceptStop, refusal := keyWindow(rootPath, kc, k, leafAcceptLifetime, k.AcceptLifetime)
	if refusal != nil {
		return resolvedKey{}, refusal
	}
	return resolvedKey{
		keyID:       k.KeyID,
		auType:      authAuType(k.Algorithm, kc.ExtendedSequence),
		algo:        k.Algorithm,
		secret:      keySecret,
		sendStart:   sendStart,
		sendStop:    sendStop,
		acceptStart: acceptStart,
		acceptStop:  acceptStop,
	}, nil
}

// checkKeyAlgorithm refuses an algorithm the AuType of the chain cannot carry, and a Key ID
// that does not fit the AuType's field.
func checkKeyAlgorithm(rootPath string, kc *keyChainConfig, k *keyConfig) *opererr.Error {
	if kc.ExtendedSequence {
		// RFC 7474 AuType 3 only defines the HMAC-SHA algorithms.
		if !isHMACSHA(k.Algorithm) {
			return opererr.Wrap(ErrESNRequiresHMAC,
				keyProblem(kc, k).Str(" uses the algorithm ").Str(k.Algorithm).Str(", and the chain has extended-sequence").String(),
				"An extended sequence number works only with an hmac-sha algorithm (RFC 7474)",
				keyFixFor(rootPath, kc, k, "algorithm "+packet.AuthHMACSHA256))
		}
		return nil
	}
	// AuType 1 (simple) carries no Key ID on the wire, so its Key ID is unconstrained.
	if k.Algorithm == packet.AuthSimple {
		return nil
	}
	if k.Algorithm != packet.AuthMD5 && !isHMACSHA(k.Algorithm) {
		return opererr.Wrap(ErrKeyAlgorithm,
			keyProblem(kc, k).Str(" uses the algorithm ").Quoted(k.Algorithm).Str(", which Ze does not know").String(),
			"Ze can sign and verify nothing with this key",
			keyFixFor(rootPath, kc, k, "algorithm "+packet.AuthHMACSHA256))
	}
	// RFC 2328 App D / RFC 5709 AuType 2: the on-wire Key ID is a single octet, so a
	// crypto key-id above 255 cannot be represented and would truncate silently.
	if k.KeyID > cryptoKeyIDMax {
		var fix textbuf.Buffer
		return opererr.Wrap(ErrKeyIDTooWide,
			keyProblem(kc, k).Str(" has a key ID over 255").String(),
			"An OSPF packet has one octet for the key ID, so the neighbor would read another key ID. Use the same key ID on the neighbor",
			fix.Str("rename ").Str(keyPathFor(rootPath, kc, k.KeyID)).Str(" to ").Uint32(freeKeyID(kc)).String())
	}
	return nil
}

// freeKeyID answers the lowest key ID from 1 that no key of kc has. A chain holds fewer keys
// than there are 32-bit IDs, so the search ends.
func freeKeyID(kc *keyChainConfig) uint32 {
	id := uint32(1)
	for slices.ContainsFunc(kc.Keys, func(k keyConfig) bool { return k.KeyID == id }) {
		id++
	}
	return id
}

// resolveSecret returns the key material of k. It refuses a key with none, which anybody
// could sign with, and a password longer than the field that carries it. A long md5 secret
// is no refusal: Sign and Verify use its first 16 octets, and routers run with such a key
// (md5SecretWarning). An HMAC-SHA secret has no limit of its own: RFC 5709 Section 3.3
// hashes one that is longer than the digest.
func resolveSecret(rootPath string, kc *keyChainConfig, k *keyConfig) ([]byte, *opererr.Error) {
	plain := decodeSecret(k.Secret)
	if len(plain) == 0 {
		return nil, opererr.Wrap(ErrKeySecretMissing,
			keyProblem(kc, k).Str(" has no secret").String(),
			"Packets signed with an empty secret prove nothing, because every router can make them",
			keyFixFor(rootPath, kc, k, "secret <secret>"))
	}
	if k.Algorithm == packet.AuthSimple && len(plain) > simpleSecretOctetsMax {
		// A key whose ID no digest can carry keeps its algorithm, or the fix would be refused.
		fix := "secret <password>"
		if k.KeyID <= cryptoKeyIDMax {
			fix = "algorithm " + packet.AuthHMACSHA256
		}
		// RFC 2328 Section D.4.2: "The 64-bit authentication field in the OSPF packet
		// header is set to the 64-bit password (i.e., authentication key) that has been
		// configured for the interface."
		return nil, opererr.Wrap(ErrSimplePasswordLen,
			keyProblem(kc, k).Str(" has a simple password of ").Int(int64(len(plain))).Str(" octets").String(),
			"An OSPF packet has room for 8 octets of password. An hmac-sha key takes a longer secret and does not send it",
			keyFixFor(rootPath, kc, k, fix))
	}
	return plain, nil
}

// md5SecretWarning answers the warning about an md5 key whose secret is longer than the 16
// octets that sign, or nil. Such a key works, also with a neighbor that cuts the secret at
// the same place, so nothing refuses it.
//
// RFC 2328 Section D.4.3: "The 16 byte MD5 key is appended to the OSPF packet."
func md5SecretWarning(kc *keyChainConfig, k *keyConfig) *opererr.Error {
	return md5SecretWarningWithPath(Namespace, kc, k)
}

func md5SecretWarningWithPath(rootPath string, kc *keyChainConfig, k *keyConfig) *opererr.Error {
	if k.Algorithm != packet.AuthMD5 {
		return nil
	}
	octets := len(decodeSecret(k.Secret))
	if octets <= md5SecretOctetsMax {
		return nil
	}
	return opererr.New(
		keyProblem(kc, k).Str(" has an md5 secret of ").Int(int64(octets)).Str(" octets").String(),
		"Ze uses the first 16 octets only, so the rest of the secret protects nothing. Change the algorithm on every neighbor at the same time",
		keyFixFor(rootPath, kc, k, "algorithm "+packet.AuthHMACSHA256))
}

// keyWindow parses the lifetime that leaf holds for k, and refuses one that is never open.
//
// RFC 7474 Section 4: "For packet transmission, the key validity interval as defined by
// SendLifetimeStart and SendLifetimeEnd must include the current time." The same section
// says it of AcceptLifetimeStart and AcceptLifetimeEnd for reception. The window is
// half-open, so one that ends at its start includes no time either.
func keyWindow(rootPath string, kc *keyChainConfig, k *keyConfig, leaf string, l lifetimeConfig) (start, end time.Time, refusal *opererr.Error) {
	start, end, ok := lifetimeBounds(l)
	if !ok {
		return time.Time{}, time.Time{}, refuseLifetimeFormat(rootPath, kc, k, leaf, l)
	}
	// A window with an open bound is open at some time.
	if start.IsZero() {
		return start, end, nil
	}
	if end.IsZero() {
		return start, end, nil
	}
	if end.After(start) {
		return start, end, nil
	}
	why := "Ze could never sign with this key, because its lifetime is never open"
	if leaf == leafAcceptLifetime {
		why = "Ze could never accept a packet signed with this key, because its lifetime is never open"
	}
	return time.Time{}, time.Time{}, opererr.Wrap(ErrKeyLifetimeInverted,
		keyProblem(kc, k).Str(" has a ").Str(leaf).Str(" that starts at ").Str(l.Start).Str(" and ends at ").Str(l.End).String(),
		why,
		keyFixFor(rootPath, kc, k, leaf+" end "+start.AddDate(1, 0, 0).Format(time.RFC3339)))
}

// refuseLifetimeFormat is the refusal of a lifetime that lifetimeBounds could not read. It
// names the first bound that is no timestamp.
func refuseLifetimeFormat(rootPath string, kc *keyChainConfig, k *keyConfig, leaf string, l lifetimeConfig) *opererr.Error {
	bound, value := "start", l.Start
	if _, _, startReads := lifetimeBounds(lifetimeConfig{Start: l.Start}); startReads {
		bound, value = "end", l.End
	}
	return opererr.Wrap(ErrKeyLifetimeFormat,
		keyProblem(kc, k).Str(" has the ").Str(leaf).Byte(' ').Str(bound).Byte(' ').Quoted(value).Str(", which is not a time").String(),
		"A time is an RFC3339 timestamp, for example 2026-06-01T00:00:00Z. A lifetime without this bound is open on that side",
		"delete "+keyPathFor(rootPath, kc, k.KeyID)+" "+leaf+" "+bound)
}

// refusedInEveryChain reports whether a commit refuses the fault also in a key chain that no
// interface uses. The faults that this answers false for are a doctor warning there
// (keyChainDiagnostics), so an unfinished chain does not block an unrelated commit.
func refusedInEveryChain(fault *opererr.Error) bool {
	for _, kind := range []error{ErrKeySecretMissing, ErrKeyLifetimeInverted, ErrKeyAlgorithm} {
		if errors.Is(fault, kind) {
			return false
		}
	}
	return true
}

// chainFault answers the first reason the configuration is refused for because of kc, or nil.
// used says whether an interface that exchanges packets signs with the chain.
func chainFault(kc *keyChainConfig, used bool) *opererr.Error {
	return chainFaultWithPath(Namespace, kc, used)
}

func chainFaultWithPath(rootPath string, kc *keyChainConfig, used bool) *opererr.Error {
	keys := make([]resolvedKey, 0, len(kc.Keys))
	unfinished := false
	for i := range kc.Keys {
		k, refusal := resolveKeyWithPath(rootPath, kc, &kc.Keys[i])
		if refusal == nil {
			keys = append(keys, k)
			continue
		}
		if used {
			return refusal
		}
		if refusedInEveryChain(refusal) {
			return refusal
		}
		unfinished = true
	}
	if unfinished {
		// The key that is left out can be the one that covers the time between two others, so
		// whether the chain has a gap is known only once that key is complete.
		return nil
	}
	return refuseRolloverGap(rootPath, kc, keys)
}

// refuseRolloverGap refuses a chain with a time, between the start of its first key and
// the start of its last, at which no key signs.
//
// RFC 5709 Section 3.2: "When a new key replaces an old, the KeyStartGenerate time for the
// new key MUST be less than or equal to the KeyStopGenerate time of the old key."
//
// The key a new one replaces is an earlier key that has not stopped yet. So each start is
// held against the latest stop before it, and a short key inside a long one opens no gap.
// The clock plays no part: a gap that is over is refused as well.
func refuseRolloverGap(rootPath string, kc *keyChainConfig, keys []resolvedKey) *opererr.Error {
	ordered := slices.Clone(keys)
	// A key with no start sorts first. Equal starts keep the config order.
	slices.SortStableFunc(ordered, func(a, b resolvedKey) int { return a.sendStart.Compare(b.sendStart) })
	covering := 0
	for i := 1; i < len(ordered); i++ {
		last, cur := &ordered[covering], &ordered[i]
		if last.sendStop.IsZero() {
			// This key signs without an end, so nothing after it can leave a gap.
			return nil
		}
		if cur.sendStart.After(last.sendStop) {
			starts := cur.sendStart.Format(time.RFC3339)
			var problem textbuf.Buffer
			return opererr.Wrap(ErrKeyRolloverGap,
				problem.Str("OSPF key chain ").Quoted(kc.Name).Str(" has a gap: the send-lifetime of key ").Uint32(last.keyID).
					Str(" ends at ").Str(last.sendStop.Format(time.RFC3339)).Str(", and the one of key ").Uint32(cur.keyID).
					Str(" starts at ").Str(starts).String(),
				"No key could sign in between, so OSPF would stop on every interface that uses the chain",
				"set "+keyPathFor(rootPath, kc, last.keyID)+" "+leafSendLifetime+" end "+starts)
		}
		if endsLater(cur.sendStop, last.sendStop) {
			covering = i
		}
	}
	return nil
}

// resolveChainKeys returns every key of kc, or no key and the refusal of the first one that
// cannot sign and verify. A chain never runs with a part of its keys.
func resolveChainKeys(kc *keyChainConfig) ([]resolvedKey, *opererr.Error) {
	return resolveChainKeysWithPath(Namespace, kc)
}

func resolveChainKeysWithPath(rootPath string, kc *keyChainConfig) ([]resolvedKey, *opererr.Error) {
	keys := make([]resolvedKey, 0, len(kc.Keys))
	for i := range kc.Keys {
		k, refusal := resolveKeyWithPath(rootPath, kc, &kc.Keys[i])
		if refusal != nil {
			return nil, refusal
		}
		keys = append(keys, k)
	}
	return keys, nil
}

// authSources is what the interfaces of one config resolve their authentication from.
type authSources struct {
	rootPath string
	chains   map[string]*keyChainConfig
	areas    map[types.AreaID]string // area -> the key chain its interfaces inherit
}

func newAuthSources(cfg *ospfConfig) authSources {
	return newAuthSourcesWithPath(cfg, Namespace)
}

func newAuthSourcesWithPath(cfg *ospfConfig, rootPath string) authSources {
	src := authSources{
		rootPath: authRootPath(rootPath),
		chains:   make(map[string]*keyChainConfig, len(cfg.KeyChains)),
		areas:    make(map[types.AreaID]string, len(cfg.Areas)),
	}
	for i := range cfg.KeyChains {
		src.chains[cfg.KeyChains[i].Name] = &cfg.KeyChains[i]
	}
	for i := range cfg.Areas {
		src.areas[cfg.Areas[i].AreaID] = cfg.Areas[i].AuthKeyChain
	}
	return src
}

// chainName answers the key chain ic reads, and "" when it reads none. That is no answer to
// whether the operator asked for authentication, which only resolve gives.
func (s authSources) chainName(ic *interfaceConfig) string {
	switch ic.Authentication.Mode {
	case authModeNone:
		return ""
	case authModeInherit:
		return s.areas[ic.AreaID]
	}
	if ic.Authentication.KeyChain != "" {
		return ic.Authentication.KeyChain
	}
	return s.areas[ic.AreaID]
}

// usedChains names the key chains that the interfaces of cfg which exchange packets sign
// with. It counts a chain that such an interface names and does not read, when it reads no
// other one: the interface is refused, and its fix makes it read that chain.
func (s authSources) usedChains(cfg *ospfConfig) map[string]bool {
	used := map[string]bool{}
	for _, ic := range cfg.activeInterfaces() {
		if ic.Authentication.Mode == authModeNone {
			continue
		}
		name := s.chainName(&ic)
		if name == "" {
			name = ic.Authentication.KeyChain
		}
		if name != "" {
			used[name] = true
		}
	}
	return used
}

// resolve answers what authentication ic runs with, one of three:
//
//   - keys and a nil refusal: the interface signs and verifies with these keys
//   - no key and a nil refusal: the operator configured no authentication, or turned it off
//     with mode none
//   - a refusal: the operator configured authentication and no key can provide it, or
//     configured mode none and a key chain together
//
// A caller MUST NOT run the interface on a refusal, because it would run unauthenticated.
// A caller that answers an error MUST NOT convert a nil refusal to one.
func (s authSources) resolve(ic *interfaceConfig) ([]resolvedKey, *opererr.Error) {
	mode := ic.Authentication.Mode
	if mode == authModeNone {
		// RFC 2328 Appendix D: "The authentication type is configurable on a per-interface (or
		// equivalently, on a per-network/subnet) basis." So the interface can opt out of the
		// chain of its area.
		return nil, refuseNoneWithChain(s.rootPath, ic)
	}
	name := s.chainName(ic)
	if name == "" {
		return nil, s.refuseNoChain(ic)
	}
	var detail textbuf.Buffer
	kc, ok := s.chains[name]
	if !ok {
		return nil, noUsableKey(ic, detail.Str("its key chain ").Quoted(name).Str(" does not exist").String(),
			"set "+chainPathFor(s.rootPath, name)+" key 1 secret <secret>")
	}
	if len(kc.Keys) == 0 {
		detail.Str("its key chain ").Quoted(name).Str(" has no key")
		if !kc.ExtendedSequence {
			return nil, noUsableKey(ic, detail.String(), "set "+chainPathFor(s.rootPath, name)+" key 1 secret <secret>")
		}
		// The default algorithm of a key is md5, which such a chain refuses.
		detail.Str(". The chain has extended-sequence, so the key needs an hmac-sha algorithm. First type: set ").
			Str(chainPathFor(s.rootPath, name)).Str(" key 1 secret <secret>")
		return nil, noUsableKey(ic, detail.String(), "set "+chainPathFor(s.rootPath, name)+" key 1 algorithm "+packet.AuthHMACSHA256)
	}
	keys, fault := resolveChainKeysWithPath(s.rootPath, kc)
	if fault != nil {
		return nil, noUsableKey(ic,
			detail.Str("Ze cannot use its key chain ").Quoted(name).Str(" (").Str(fault.Problem()).Byte(')').String(), fault.Fix())
	}
	if !modeWantsDigest(mode) {
		return keys, nil
	}
	if password := signingPassword(keys); password != nil {
		return nil, refusePasswordInDigestMode(s.rootPath, ic, kc, password)
	}
	return keys, nil
}

// modeWantsDigest reports whether an interface mode promises that no password leaves in
// clear. It names one algorithm, and a chain with any digest satisfies it: the algorithm of
// the key decides what signs. A chain in which a simple password signs at some time does not
// (signingPassword).
func modeWantsDigest(mode string) bool {
	return mode == packet.AuthMD5 || isHMACSHA(mode)
}

// signingPassword answers the first simple key that signs with the chain keys at some time, or
// nil. The signer changes only when a send-lifetime starts or ends, so those times and the time
// before all of them cover every other one. It reads no clock (validateConfig).
func signingPassword(keys []resolvedKey) *resolvedKey {
	if len(keys) == 0 {
		return nil
	}
	times := make([]time.Time, 1, 1+2*len(keys))
	for i := range keys {
		times = append(times, keys[i].sendStart, keys[i].sendStop)
	}
	for _, at := range times {
		k, state := selectSendKey(keys, at)
		if state == sendKeyNotOpen {
			continue
		}
		if k.auType == packet.AuTypeSimple {
			return &k
		}
	}
	return nil
}

// refusePasswordInDigestMode is the refusal of an interface in a digest mode whose key chain
// kc signs with the simple key password at some time.
func refusePasswordInDigestMode(rootPath string, ic *interfaceConfig, kc *keyChainConfig, password *resolvedKey) *opererr.Error {
	mode := ic.Authentication.Mode
	fix := "set " + interfaceAuthPathFor(rootPath, ic) + " mode " + packet.AuthSimple
	// A digest has one octet for the key ID, so another ID keeps the password.
	if password.keyID <= cryptoKeyIDMax {
		fix = "set " + keyPathFor(rootPath, kc, password.keyID) + " algorithm " + mode
	}
	var detail textbuf.Buffer
	return noUsableKey(ic, detail.Str("its mode is ").Str(mode).Str(", and key ").Uint32(password.keyID).
		Str(" of its key chain ").Quoted(kc.Name).
		Str(" is a simple password that signs at some time, which every packet would then carry in clear. ").
		Str("To move from a password to a digest, use mode simple or inherit until the password is gone").String(), fix)
}

// refuseNoneWithChain judges an interface in mode none. It answers nil unless the interface
// names a key chain of its own too: one of the two lines is then a mistake, and Ze cannot
// tell which. A key chain of the area is no contradiction, because mode none is how one
// interface opts out of it.
func refuseNoneWithChain(rootPath string, ic *interfaceConfig) *opererr.Error {
	own := ic.Authentication.KeyChain
	if own == "" {
		return nil
	}
	var problem, why textbuf.Buffer
	return opererr.Wrap(ErrAuthNoneWithKeyChain,
		problem.Str("OSPF interface ").Quoted(ic.Name).Str(" has authentication mode none and the key chain ").Quoted(own).String(),
		why.Str("Mode none turns authentication off, so the key chain would protect nothing. ").
			Str("To authenticate instead, set the mode to the algorithm of its keys").String(),
		"delete "+interfaceAuthPathFor(rootPath, ic)+" key-chain")
}

// refuseNoChain judges an interface that no key chain reaches: neither its own, in a mode
// that reads it, nor its area's. It answers nil when the operator asked for no
// authentication. resolve has answered for mode none already.
func (s authSources) refuseNoChain(ic *interfaceConfig) *opererr.Error {
	if own := ic.Authentication.KeyChain; own != "" {
		// Only inherit mode leaves a key chain of the interface unread.
		var detail textbuf.Buffer
		return noUsableKey(ic, detail.Str("its mode is inherit, which reads the key chain of area ").
			Str(ic.AreaID.String()).Str(" and not its own key chain ").Quoted(own).
			Str(", and the area names none").String(), "set "+interfaceAuthPathFor(s.rootPath, ic)+" mode "+s.modeForChain(own))
	}
	switch ic.Authentication.Mode {
	case "", authModeInherit:
		return nil
	}
	var detail textbuf.Buffer
	return noUsableKey(ic, detail.Str("its mode is ").Str(ic.Authentication.Mode).
		Str(", and neither the interface nor area ").Str(ic.AreaID.String()).Str(" names a key chain").String(),
		"set "+interfaceAuthPathFor(s.rootPath, ic)+" key-chain <name>")
}

// modeForChain answers the interface mode that reads the key chain name and that resolve
// accepts for it: simple for a chain in which a password signs at some time, or the algorithm
// of its first digest key. A chain with extended-sequence takes HMAC-SHA keys only.
func (s authSources) modeForChain(name string) string {
	kc := s.chains[name]
	if kc == nil {
		return packet.AuthMD5
	}
	if keys, _ := resolveChainKeys(kc); signingPassword(keys) != nil {
		return packet.AuthSimple
	}
	mode := packet.AuthMD5
	if kc.ExtendedSequence {
		mode = packet.AuthHMACSHA256
	}
	for i := range kc.Keys {
		if isHMACSHA(kc.Keys[i].Algorithm) {
			return kc.Keys[i].Algorithm
		}
		if kc.Keys[i].Algorithm == packet.AuthMD5 {
			return mode
		}
	}
	if len(kc.Keys) > 0 {
		return packet.AuthSimple
	}
	return mode
}

// noUsableKey is the refusal of an interface that must not run, because detail left it with
// no key.
//
// RFC 5709 Section 3.2: "In the event that the last key associated with an interface
// expires, it is unacceptable to revert to an unauthenticated condition, and not advisable
// to disrupt routing." An interface whose chain never had a usable key would run in the same
// unauthenticated condition.
func noUsableKey(ic *interfaceConfig, detail, fix string) *opererr.Error {
	var problem, why textbuf.Buffer
	problem.Str("OSPF interface ").Quoted(ic.Name).Str(" has authentication configured and no key to use")
	why.Str("Ze does not run OSPF there without authentication: ").Str(detail)
	return opererr.Wrap(ErrAuthNoUsableKey, problem.String(), why.String(), fix)
}

// validateAuthWithPath refuses a config that holds a key chain Ze cannot use as written, or
// that leaves an interface unauthenticated although the operator configured authentication
// for it. It judges the interfaces that exchange packets, and the chains they use
// (refusedInEveryChain names what an unused chain is still refused for). A virtual link has
// no authentication of its own: it uses the interfaces of its transit area, which are judged
// here.
func validateAuthWithPath(cfg *ospfConfig, rootPath string) error {
	rootPath = authRootPath(rootPath)
	src := newAuthSourcesWithPath(cfg, rootPath)
	used := src.usedChains(cfg)
	for i := range cfg.KeyChains {
		kc := &cfg.KeyChains[i]
		// RFC 2328 Appendix D, RFC 5709 Section 3.2, RFC 7474 Section 4
		if fault := chainFaultWithPath(rootPath, kc, used[kc.Name]); fault != nil {
			return fault
		}
	}
	for _, ic := range cfg.activeInterfaces() {
		// RFC 5709 Section 3.2
		if _, refusal := src.resolve(&ic); refusal != nil {
			return refusal
		}
	}
	return nil
}

// interfaceChains resolves the key chain each interface of cfg signs with: its own, or
// its area's when it inherits. An interface with no authentication configured is in neither
// map, and one that must not run, because it has none of the keys it asks for, is in
// refused. validateAuth refuses a config with such an interface when it exchanges packets, so
// in a running config only a passive, loopback or disabled one is there.
func interfaceChains(cfg ospfConfig) (chains map[string][]resolvedKey, refused map[string]bool) {
	src := newAuthSources(&cfg)
	chains = make(map[string][]resolvedKey, len(cfg.Interfaces))
	refused = map[string]bool{}
	for i := range cfg.Interfaces {
		ic := &cfg.Interfaces[i]
		keys, refusal := src.resolve(ic)
		if refusal != nil {
			refused[ic.Name] = true
			continue
		}
		if len(keys) > 0 {
			chains[ic.Name] = keys
		}
	}
	return chains, refused
}
