// Design: docs/architecture/isis/isis-10-auth.md -- ISO 9542 per-link passwords.
// Related: auth_wiring.go -- installs the ISH hooks beside the IIH hooks.
// RFC 1195 Annex D.2: "IS-IS Hello and 9542 IS Hello packets shall contain the
// per-link password" when simple-password authentication is used.
//
// ISO 9542 option layout: code 133 | length | auth type 1 | password octets.
// RFC 5304/5310 define IS-IS crypto authentication, not an ES-IS HMAC encoding.
// Crypto-only chains therefore protect IIHs, while ISHs remain discovery only.

package isis

import (
	"fmt"

	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
)

// noPasswordReason is the reason an ISH was not sent.
const noPasswordReason = "no cleartext key of the key chain is currently valid for sending"

// signISHPDU selects an active per-link cleartext password. Absence of a current
// key in a configured cleartext chain is an error, never an unsigned fallback. A
// circuit whose chains hold only HMAC keys sends the ISH as it is. It never sends
// one while its Hello cannot be signed: sendP2PHello signs the Hello first.
func (e *engine) signISHPDU(iface string, pdu []byte) ([]byte, error) {
	e.ksMu.RLock()
	defer e.ksMu.RUnlock()
	now := e.authNow()
	var blocked [2]*keyChain // indexed by level: the chains with no password valid now
	for _, level := range [...]lsdbLevel{levelOne, levelTwo} {
		chain := e.keystore.helloChain(iface, level)
		if chain == nil {
			continue
		}
		if !chain.cleartext {
			continue
		}
		for _, candidate := range chain.keys {
			if candidate.key.Algorithm != packet.AuthAlgoCleartext {
				continue
			}
			if candidate.send.contains(now) {
				return packet.SignISH(pdu, candidate.key)
			}
		}
		blocked[level] = chain
	}
	// The password of either level signs the one ISH, so a level without one is only
	// reported when the other has none either.
	required := false
	for _, level := range [...]lsdbLevel{levelOne, levelTwo} {
		if blocked[level] == nil {
			continue
		}
		required = true
		e.warnNotSent(pduSigner{state: signingBlocked, chain: blocked[level].name}, iface, level, noPasswordReason)
	}
	if required {
		return nil, fmt.Errorf("isis: no active ISO 9542 password on interface %s", iface)
	}
	return pdu, nil
}

// verifyISHFrame checks the per-link password before discovery changes state.
// The ISH has no routing level, so the bounded key set includes both link chains.
//
// Crypto-only chains give an ISH nothing to check, so it is accepted unsigned, but
// only while one of their keys is valid for receiving. With none, every Hello of the
// circuit is discarded, and discovery MUST NOT go on without them.
func (e *engine) verifyISHFrame(rf transport.RawFrame) bool {
	iface := e.ifaceNameFor(rf.IfIndex)
	if iface == "" {
		// No circuit, so no chain to ask about, as in verifyFrame.
		return false
	}
	var keys [2 * maxKeysPerChain]packet.Key
	count := 0
	required := false
	configured := false
	usable := false
	now := e.authNow()
	e.ksMu.RLock()
	for _, level := range [...]lsdbLevel{levelOne, levelTwo} {
		chain := e.keystore.helloChain(iface, level)
		if chain == nil {
			continue
		}
		configured = true
		if len(chain.acceptKeys(now)) > 0 {
			usable = true
		}
		if !chain.cleartext {
			continue
		}
		required = true
		accepted := 0
		for _, candidate := range chain.keys {
			if candidate.key.Algorithm != packet.AuthAlgoCleartext {
				continue
			}
			if !candidate.accept.contains(now) {
				continue
			}
			if accepted == maxKeysPerChain {
				break
			}
			keys[count] = candidate.key
			count++
			accepted++
		}
	}
	fail := e.authFailures
	e.ksMu.RUnlock()
	if !configured {
		return true
	}
	if !required && usable {
		return true
	}
	if count > 0 {
		if err := packet.VerifyISH(rf.PDU, keys[:count]); err == nil {
			return true
		}
	}
	fail.With("l1", iface, e.metricInstance()).Inc()
	e.log.Debug("isis: ISO 9542 password verification failed", "interface", iface)
	return false
}
