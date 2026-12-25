// Design: docs/architecture/isis/isis-10-auth.md -- engine <-> authentication wiring.
// Related: auth_keystore.go -- the key store this builds from resolved config
// Related: server.go -- the engine struct, dispatcher, and the metric this owns
//
// The sign/verify crypto backend lives in the packet subpackage
// (packet.SignPDU / packet.VerifyPDU); this file only selects the chain/key and
// routes bytes.
//
// RFC: standards/rfc/short/rfc5304.md -- HMAC-MD5; LSP zeroing; authenticated purges (sec 2)
// RFC: standards/rfc/short/rfc5310.md -- generic crypto / HMAC-SHA; per-SA Key ID (sec 3)
//
// This file is the root-package glue between the resolved config (config.go key
// chains, owned by isis-4) and the two shared hook points the spec calls for:
// sign on TX (per PDU class) and verify on RX (one chokepoint at the dispatcher).
// A PDU class with a configured chain is never sent or accepted unauthenticated:
// when the chain has no usable key, the PDU is dropped in both directions.
// It builds the key store, holds the per-level LSP/SNP signer (Originator +
// Flooder) and the per-interface IIH signer (each Circuit), and installs the
// dispatcher verify hook that rejects a failed PDU and increments
// ze_isis_auth_failures_total. All crypto lives in the packet backend; this file
// only selects the chain/key and routes the bytes.

package isis

import (
	"net"
	"strings"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/circuit"
	"github.com/ze-software/ze/internal/plugins/isis/lsdb"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
)

// setKeyStore replaces the authentication key store with the one cfg describes.
// Called from setConfig on startup and on every reload so a key-chain change takes
// effect without a restart (hitless rotation, spec AC-4).
//
// The signers are installed when their owner is built (initLSDB, initFlooding,
// installCircuitSigner) and read the store at every send, so the store below takes
// effect on all of them at once. The verify hooks are detached while no chain is
// configured, so the receive path stays allocation-free. They are attached BEFORE a
// store with chains is stored and detached AFTER one without, so no PDU that a
// chain protects passes unchecked in between.
func (e *engine) setKeyStore(cfg Config) {
	ks := newKeyStore(cfg)
	if ks.configured() {
		e.ownAuth.keyed.Store(true)
		e.dispatch.setVerify(e.verifyFrame)
		e.dispatch.setVerifyISH(e.verifyISHFrame)
	}
	e.ksMu.Lock()
	e.keystore = ks
	e.ksMu.Unlock()
	if !ks.configured() {
		e.dispatch.setVerify(nil)
		e.dispatch.setVerifyISH(nil)
	}
}

// installCircuitSigner wires the per-interface (IIH) and ISH signers onto a freshly
// built circuit. buildCircuit MUST call it for every circuit, with or without a key
// chain: the signers read the live key store and return the PDU unchanged while the
// circuit has no chain, so the first chain a commit adds signs the next Hello.
func (e *engine) installCircuitSigner(c *circuit.Circuit) {
	name := c.Name()
	p2p := !c.IsBroadcast()
	c.SetSigner(func(level adjacency.Level, pdu []byte) []byte {
		return e.signHelloPDU(name, level, pdu)
	}, func(level adjacency.Level) int {
		return e.helloAuthenticationSize(name, level, p2p)
	})
	c.SetISHSigner(func(pdu []byte) ([]byte, error) {
		return e.signISHPDU(name, pdu)
	})
}

// signLevelPDU signs an LSP/CSNP/PSNP using the per-level chain (area key for L1,
// domain key for L2). The level is derived from the PDU type in the bytes. The PDU
// comes back unchanged when no chain is set for that level. A nil answer means the
// caller MUST NOT send the PDU: the chain has no key valid for sending, or signing
// failed.
func (e *engine) signLevelPDU(pdu []byte) []byte {
	level, ok := levelOfPDU(pdu)
	if !ok {
		panic("BUG: IS-IS level signer called with a PDU that has no level")
	}
	return e.signOrDrop(e.levelSigner(level), "", level, pdu)
}

// levelSigner returns what the LSPs, CSNPs and PSNPs of level are signed with now.
func (e *engine) levelSigner(level lsdbLevel) pduSigner {
	now := e.authNow()
	e.ksMu.RLock()
	defer e.ksMu.RUnlock()
	return e.keystore.signerFor(e.keystore.levelChain(level), now)
}

// signHelloPDU signs an IIH using the per-interface chain for the adjacency level
// (the Link Level Authentication string, RFC 5304 sec 2), or on a point-to-point
// circuit the chain p2pSendChain selects. The PDU comes back unchanged when no
// such chain is set. A nil answer means the caller MUST NOT send the PDU, as for
// signLevelPDU.
func (e *engine) signHelloPDU(iface string, level adjacency.Level, pdu []byte) []byte {
	if len(pdu) <= offPDUType {
		panic("BUG: IS-IS hello signer called with a PDU that has no type")
	}
	p2p := packet.PDUType(pdu[offPDUType]&pduTypeMask) == packet.PDUTypeP2PHello
	return e.signOrDrop(e.helloSigner(iface, level, p2p), iface, adjToKSLevel(level), pdu)
}

// helloSigner returns what an IIH on iface at level is signed with now.
func (e *engine) helloSigner(iface string, level adjacency.Level, p2p bool) pduSigner {
	now := e.authNow()
	e.ksMu.RLock()
	defer e.ksMu.RUnlock()
	chain := e.keystore.helloChain(iface, adjToKSLevel(level))
	if p2p {
		chain = e.keystore.p2pSendChain(iface, adjToKSLevel(level))
	}
	return e.keystore.signerFor(chain, now)
}

// helloAuthenticationSize reserves the active link key's TLV before padding.
func (e *engine) helloAuthenticationSize(iface string, level adjacency.Level, p2p bool) int {
	signer := e.helloSigner(iface, level, p2p)
	if signer.state != signingReady {
		return 0
	}
	n, err := packet.AuthenticationTLVLen(signer.key)
	// refuse-by-default: guards signOrDrop -- it refuses to sign with such a key, so no IIH goes out and no room is needed
	if err != nil {
		return 0 // signOrDrop cannot sign with this key, so the IIH is not sent.
	}
	return n
}

// lspAuthenticationSize reserves the widest configured level key so a timed key
// rotation cannot grow a freshly signed LSP beyond the fragmentation budget.
func (e *engine) lspAuthenticationSize() int {
	e.ksMu.RLock()
	defer e.ksMu.RUnlock()
	if e.keystore == nil {
		return 0
	}
	maxSize := 0
	for _, chain := range [...]*keyChain{e.keystore.level1, e.keystore.level2} {
		if chain == nil {
			continue
		}
		for _, key := range chain.keys {
			if n, err := packet.AuthenticationTLVLen(key.key); err == nil && n > maxSize {
				maxSize = n
			}
		}
	}
	return maxSize
}

// signOrDrop signs pdu with signer, or returns it unchanged when no chain is
// configured. It returns nil, and logs why, when the PDU must not be sent. iface
// is empty for a PDU signed with a level chain.
//
// RFC 5310 Section 3.4: "If IS-IS is unable to find an active key, then the PDU is discarded."
func (e *engine) signOrDrop(signer pduSigner, iface string, level lsdbLevel, pdu []byte) []byte {
	switch signer.state {
	case signingOff:
		return pdu
	case signingReady:
		signed, err := packet.SignPDU(pdu, signer.key)
		// refuse-by-default: guards signLevelPDU -- nil is the refusal: every signer's caller sends nothing for it, and the cause is logged
		if err != nil {
			e.warnNotSent(signer, iface, level, err.Error())
			return nil
		}
		return signed
	case signingBlocked:
		e.warnNotSent(signer, iface, level, noSendKeyReason)
		return nil
	case signingUnspecified:
		panic("BUG: IS-IS PDU signer used before signerFor set its state")
	default:
		panic("BUG: invalid IS-IS signing state")
	}
}

// The reasons the two log lines about a chain with no usable key give.
const (
	noSendKeyReason   = "no key of the key chain is currently valid for sending"
	noAcceptKeyReason = "no key of the key chain is currently valid for receiving"
)

// warnNotSent logs that a PDU was not sent because its chain could not sign it,
// rate-limited per authWarnKey. It names the chain and never the secret. iface is
// empty for a PDU a level chain protects.
func (e *engine) warnNotSent(signer pduSigner, iface string, level lsdbLevel, reason string) {
	suppressed, ok := e.authSendWarn.allow(authWarnKey{iface: iface, level: level, hello: iface != ""})
	if !ok {
		return
	}
	e.log.Warn("isis: PDU not sent, its key chain cannot sign it",
		"code", codeNoUsableKey, "key-chain", signer.chain, "interface", iface, "level", ksLevelToken(level),
		"reason", reason, "fix", keyChainFix, "suppressed", suppressed)
}

// verifyFrame authenticates a received frame against the relevant chain and
// returns true to accept. On rejection it increments ze_isis_auth_failures_total
// {level,interface} and returns false (the dispatcher drops the frame before any
// adjacency/LSDB/SNP processing). A PDU class with no configured chain accepts. A
// PDU class with a configured chain and no key valid now rejects every PDU, signed
// or not.
func (e *engine) verifyFrame(rf transport.RawFrame) bool {
	if len(rf.PDU) <= offPDUType {
		return false
	}
	pt := packet.PDUType(rf.PDU[offPDUType] & pduTypeMask)
	level, ok := levelOfPDUType(pt)
	if !ok {
		// A type we cannot classify by level (should not reach here): let the
		// handler's own decode reject it; do not authenticate.
		return true
	}
	iface := e.ifaceNameFor(rf.IfIndex)
	hello := isIIHType(pt)
	if hello && iface == "" {
		// The chain of a Hello is the chain of its circuit. With no circuit Ze cannot
		// tell whether one is set, so it MUST NOT read that as "no authentication".
		return false
	}

	now := e.authNow()
	var chains [2]*keyChain
	e.ksMu.RLock()
	switch {
	case pt == packet.PDUTypeP2PHello:
		// A P2P IIH is level-agnostic on the wire: one PDU type, no level bit. RFC
		// 1195 sec 5.3 names the LAN IIH once per level (5.3.1 "Level 1 LAN IS to
		// IS Hello PDU", 5.3.2 "Level 2 LAN IS to IS Hello PDU") and the
		// point-to-point IIH once, with no level in its name (5.3.3
		// "Point-to-Point IS to IS Hello PDU"). So the receiver cannot know the
		// negotiated level from the
		// bytes. The sender (sendP2PHello) signs with the NEGOTIATED level's IIH
		// chain, which on an L1L2 circuit may be L1 or L2 and the two chains may
		// differ. Accept keys from BOTH per-interface IIH chains so a correctly
		// signed P2P Hello verifies regardless of which level negotiated; the
		// per-key HMAC still rejects a forged or wrong-secret PDU. Authentication
		// is required when either level has a chain.
		chains[0] = e.keystore.helloChain(iface, levelOne)
		chains[1] = e.keystore.helloChain(iface, levelTwo)
	case hello:
		chains[0] = e.keystore.helloChain(iface, level)
	default:
		chains[0] = e.keystore.levelChain(level)
	}
	required := false
	var keys []packet.Key
	for _, chain := range chains {
		if chain == nil {
			continue
		}
		required = true
		keys = append(keys, e.keystore.verifyKeys(chain, now)...)
	}
	fail := e.authFailures
	e.ksMu.RUnlock()

	if !required {
		return true // no chain is configured for this PDU class
	}
	if len(keys) == 0 {
		fail.With(ksLevelToken(level), iface, e.metricInstance()).Inc()
		e.warnNoAcceptKey(chains, iface, level, pt)
		return false
	}
	// refuse-by-default: guards setKeyStore -- false is the refusal: the dispatcher hook it installs drops the frame, and the cause is logged
	if err := packet.VerifyPDU(rf.PDU, keys); err != nil {
		fail.With(ksLevelToken(level), iface, e.metricInstance()).Inc()
		// RFC 5310 Section 3.5: "The calculated data is compared with the
		// received authentication data in the PDU, and the PDU is discarded if
		// the two do not match.  In such a case, an error event SHOULD be
		// logged." Warn, so the event is visible at the default log level,
		// rate-limited per authWarnKey so a forging neighbor cannot flood
		// the log; the counter above still counts every failure.
		suppressed, ok := e.authWarn.allow(authWarnKey{iface: iface, level: level, hello: hello})
		if !ok {
			return false
		}
		e.log.Warn("isis: auth verification failed, PDU discarded",
			"interface", iface, "level", ksLevelToken(level),
			"neighbor-snpa", net.HardwareAddr(rf.SrcMAC[:]).String(), "pdu-type", uint8(pt),
			"reason", err.Error(), "suppressed", suppressed)
		return false
	}
	return true
}

// warnNoAcceptKey logs that a received PDU was discarded because none of its
// configured chains holds a key valid now, rate-limited per authWarnKey.
func (e *engine) warnNoAcceptKey(chains [2]*keyChain, iface string, level lsdbLevel, pt packet.PDUType) {
	suppressed, ok := e.authWarn.allow(authWarnKey{iface: iface, level: level, hello: isIIHType(pt)})
	if !ok {
		return
	}
	var names []string
	for _, chain := range chains {
		if chain != nil {
			names = append(names, chain.name)
		}
	}
	e.log.Warn("isis: PDU discarded, its key chain has no usable key",
		"code", codeNoUsableKey, "key-chain", strings.Join(names, ", "), "interface", iface,
		"level", ksLevelToken(level), "pdu-type", uint8(pt),
		"reason", noAcceptKeyReason, "fix", keyChainFix, "suppressed", suppressed)
}

// ifaceNameFor maps a received frame's source ifindex to the circuit name (for
// the per-interface IIH chain and the auth-failure metric label). Returns "" when
// the ifindex has no live circuit.
func (e *engine) ifaceNameFor(ifindex int) string {
	e.circuitsMu.RLock()
	c := e.circuits[ifindex].circuit
	e.circuitsMu.RUnlock()
	if c == nil {
		return ""
	}
	return c.Name()
}

// ---- small helpers ----

// levelOfPDU derives the key-store level from a fully-encoded PDU's type octet.
func levelOfPDU(pdu []byte) (lsdbLevel, bool) {
	if len(pdu) <= offPDUType {
		return levelOne, false
	}
	return levelOfPDUType(packet.PDUType(pdu[offPDUType] & pduTypeMask))
}

// levelOfPDUType maps a PDU type to the key-store level for the per-level chains
// (LSP/CSNP/PSNP) and the LAN IIH. A P2P Hello is level-agnostic on the wire and
// returns levelOne only as the metric label; verifyFrame does NOT use this level
// to pick the P2P IIH chain (it tries both L1 and L2 IIH chains, matching the
// sign side, where p2pSendChain prefers the NEGOTIATED adjacency level).
func levelOfPDUType(pt packet.PDUType) (lsdbLevel, bool) {
	switch pt {
	case packet.PDUTypeL1LANHello, packet.PDUTypeL1LSP, packet.PDUTypeL1CSNP, packet.PDUTypeL1PSNP:
		return levelOne, true
	case packet.PDUTypeL2LANHello, packet.PDUTypeL2LSP, packet.PDUTypeL2CSNP, packet.PDUTypeL2PSNP:
		return levelTwo, true
	case packet.PDUTypeP2PHello:
		return levelOne, true
	default:
		// PDU types come from the wire; unknown codes have no key-store level.
		return levelOne, false
	}
}

// isIIHType reports whether a PDU type is an IS-IS Hello (per-interface auth) as
// opposed to an LSP/CSNP/PSNP (per-level auth).
func isIIHType(pt packet.PDUType) bool {
	// Only Hello PDUs use the per-interface authentication chain.
	//exhaustive:ignore
	switch pt {
	case packet.PDUTypeL1LANHello, packet.PDUTypeL2LANHello, packet.PDUTypeP2PHello:
		return true
	default:
		return false
	}
}

// lsdbToKSLevel maps an lsdb.Level to the key-store level.
func lsdbToKSLevel(l lsdb.Level) lsdbLevel {
	if l == lsdb.Level2 {
		return levelTwo
	}
	return levelOne
}

// adjToKSLevel maps an adjacency.Level to the key-store level.
func adjToKSLevel(l adjacency.Level) lsdbLevel {
	if l == adjacency.Level2 {
		return levelTwo
	}
	return levelOne
}

// ksLevelToken renders a key-store level as the "l1"/"l2" metric label.
func ksLevelToken(l lsdbLevel) string {
	if l == levelTwo {
		return lsdb.Level2.String()
	}
	return lsdb.Level1.String()
}
