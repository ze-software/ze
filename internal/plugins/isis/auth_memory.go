// Design: docs/architecture/isis/isis-10-auth.md -- the remembered hold answer.
// Related: lsdb_wiring.go -- holdOwnLSP, the only caller
// Related: auth_keystore.go -- pduSigner.signed, the answer remembered here

package isis

import (
	"sync"
	"sync/atomic"
)

// maxRememberedLSPs bounds the answers kept per level. A node holds a few own LSPs
// and one or two for each LAN, so the bound is only reached after many
// re-originations, whose old bytes the map would otherwise keep in memory.
const maxRememberedLSPs = 1024

// ownAuthMemory remembers, per level, whether the stored bytes of an own LSP carry
// the authentication the level signs with. Its zero value is ready for use. Safe for
// concurrent use.
type ownAuthMemory struct {
	// keyed is set for good once a key chain is configured. Until then every own LSP
	// was stored unsigned. It is not cleared when the last chain is removed, because
	// the LSPs signed before that are still stored.
	keyed  atomic.Bool
	levels [2]ownAuthLevel // indexed by lsdbLevel
}

// ownAuthLevel holds the answers for one level. Each one was given for signer, and
// all of them are dropped when another signer asks. The key is the address of the
// first stored byte. The LSDB never writes to stored bytes, and the map keeps them
// from being freed, so one address always means the same bytes.
type ownAuthLevel struct {
	mu      sync.Mutex
	signer  pduSigner
	answers map[*byte]bool
}

// signed answers signer.signed(raw), and computes it only the first time it is asked
// for these bytes and this signer. raw MUST be bytes the LSDB stores.
func (m *ownAuthMemory) signed(level lsdbLevel, signer pduSigner, raw []byte) bool {
	if len(raw) == 0 {
		return false
	}
	l := &m.levels[level]
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.signer.equal(signer) {
		clear(l.answers)
		l.signer = signer
	}
	key := &raw[0]
	if answer, known := l.answers[key]; known {
		return answer
	}
	if l.answers == nil {
		l.answers = make(map[*byte]bool)
	}
	if len(l.answers) >= maxRememberedLSPs {
		clear(l.answers)
	}
	answer := signer.signed(raw)
	l.answers[key] = answer
	return answer
}
