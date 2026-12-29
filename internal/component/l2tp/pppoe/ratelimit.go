// Design: docs/architecture/l2tp/bng-5-pppoe.md -- PADI rate limiting

package pppoe

import (
	"crypto/sha256"
	"encoding/binary"
	"sync"
)

// nowNano returns the current time in nanoseconds. Tests override this
// via export_test.go for deterministic behavior.
var nowNano = func() int64 {
	return nowUnix() * 1_000_000_000
}

const (
	nanoPerSec = int64(1_000_000_000)

	// defaultMaxMACEntries and defaultMaxLineBuckets strictly bound PADILimiter
	// memory under randomized-MAC or forged-tag PADI floods. defaultMaxMACEntries
	// exceeds the YANG padi-rate-limit ceiling (10,000) so single-second dedup
	// stays exact within normal capacity while bounding ring growth.
	defaultMaxMACEntries  = 16384
	defaultMaxLineBuckets = 4096

	// Broadband Forum (TR-101 / RFC 4679) PPPoE Vendor-Specific enterprise ID
	// and access-loop identification sub-tags inside TagVendorSpecific (0x0105).
	bbfEnterpriseID      uint32 = 3561
	tr101SubTagCircuitID byte   = 0x01
	tr101SubTagRemoteID  byte   = 0x02
)

type padiBucket struct {
	windowStart int64
	count       int
}

func (b *padiBucket) allow(now int64, limit int) bool {
	if b.windowStart == 0 || now-b.windowStart >= nanoPerSec {
		b.windowStart = now
		b.count = 0
	}
	if b.count >= limit {
		return false
	}
	b.count++
	return true
}

type macSlot struct {
	mac      [EthALen]byte
	lastSeen int64
}

// PADILimiter enforces per-second PADI rate limiting and per-MAC deduplication.
//
// Subscriber isolation:
//   - Each VLAN subinterface (e.g., eth0.100) runs its own InterfaceServer with
//     an independent PADILimiter, isolating floods by VLAN.
//   - On shared access interfaces carrying Broadband Forum TR-101 Agent-Circuit-Id
//     / Agent-Remote-Id sub-tags (Vendor-Specific enterprise 3561) or RFC 2516
//     Relay-Session-Id (0x0110), PADI quotas are bucketed per subscriber line so
//     one flooding subscriber (even rotating source MACs) throttles only its own
//     line while other lines connect normally.
//   - On flat untagged L2 networks without TR-101, Relay-Session-Id, or switch
//     port MAC limits, random spoofed MACs are wire-indistinguishable from new
//     customers and share the untagged fallback bucket (still capped per MAC and
//     in total memory).
//
// Stateless PADI->PADO (+ AC-Cookie) stays strictly separate from stateful PADR
// admission: PADILimiter gates only PADI discovery and never allocates or caps
// PADR sessions (VerifyCookie + max-sessions-per-mac handle PADR).
//
// Memory is strictly bounded: recent MAC entries live in a fixed-capacity FIFO
// ring (maxMACs) and active line buckets in a bounded map (maxLines, overflowed
// into a shared bucket once full within a 1-second window).
type PADILimiter struct {
	mu            sync.Mutex
	limit         int
	maxMACs       int
	maxLines      int
	macSlots      []macSlot
	macIndex      map[[EthALen]byte]int
	macHead       int
	lines         map[[sha256.Size]byte]padiBucket
	lastLineSweep int64
	untagged      padiBucket
	overflow      padiBucket
}

// NewPADILimiter creates a limiter that allows at most limit PADIs per
// second per subscriber line (or interface-wide when no line tag is present).
// A limit of 0 or negative disables rate limiting.
func NewPADILimiter(limit int) *PADILimiter {
	return newPADILimiterWithBounds(limit, defaultMaxMACEntries, defaultMaxLineBuckets)
}

func newPADILimiterWithBounds(limit, maxMACs, maxLines int) *PADILimiter {
	if maxMACs <= 0 {
		maxMACs = defaultMaxMACEntries
	}
	if maxLines <= 0 {
		maxLines = defaultMaxLineBuckets
	}
	return &PADILimiter{
		limit:    limit,
		maxMACs:  maxMACs,
		maxLines: maxLines,
		macIndex: make(map[[EthALen]byte]int),
		lines:    make(map[[sha256.Size]byte]padiBucket),
	}
}

// Check returns true if a PADI from mac (with no subscriber-line tags) should be
// processed. Returns false if the rate limit is exceeded or if this MAC already
// sent an accepted PADI within the current 1-second window (dedup).
func (l *PADILimiter) Check(mac [EthALen]byte) bool {
	return l.check(mac, [sha256.Size]byte{}, false)
}

// CheckPacket returns true if pkt (PADI) should be processed, isolating per-second
// rate limits by TR-101 / Relay-Session-Id line key when present while keeping
// per-MAC deduplication and strictly bounded memory.
func (l *PADILimiter) CheckPacket(pkt *Packet) bool {
	if l.limit <= 0 {
		return true
	}
	if pkt == nil {
		return false
	}
	lineKey, hasLine := subscriberLineKey(pkt)
	return l.check(pkt.SrcMAC, lineKey, hasLine)
}

func (l *PADILimiter) check(mac [EthALen]byte, lineKey [sha256.Size]byte, hasLine bool) bool {
	if l.limit <= 0 {
		return true
	}

	now := nowNano()

	l.mu.Lock()
	defer l.mu.Unlock()

	if idx, exists := l.macIndex[mac]; exists {
		elapsed := now - l.macSlots[idx].lastSeen
		if elapsed >= 0 && elapsed < nanoPerSec {
			return false
		}
	}

	var allowed bool
	if hasLine {
		allowed = l.allowLineLocked(lineKey, now)
	} else {
		allowed = l.untagged.allow(now, l.limit)
	}
	if !allowed {
		return false
	}

	l.recordMACLocked(mac, now)
	return true
}

func (l *PADILimiter) allowLineLocked(lineKey [sha256.Size]byte, now int64) bool {
	if b, exists := l.lines[lineKey]; exists {
		ok := b.allow(now, l.limit)
		l.lines[lineKey] = b
		return ok
	}

	if len(l.lines) >= l.maxLines && (l.lastLineSweep == 0 || now-l.lastLineSweep >= nanoPerSec) {
		l.sweepLinesLocked(now)
		l.lastLineSweep = now
	}

	if len(l.lines) >= l.maxLines {
		// Active line table is saturated inside the current 1-second window:
		// route excess unknown line keys to a shared overflow bucket instead of
		// growing RAM or evicting an already-throttled flooding line.
		return l.overflow.allow(now, l.limit)
	}

	b := padiBucket{windowStart: now, count: 1}
	l.lines[lineKey] = b
	return true
}

func (l *PADILimiter) sweepLinesLocked(now int64) {
	for k, b := range l.lines {
		if now-b.windowStart >= nanoPerSec {
			delete(l.lines, k)
		}
	}
}

func (l *PADILimiter) recordMACLocked(mac [EthALen]byte, now int64) {
	if idx, exists := l.macIndex[mac]; exists {
		l.macSlots[idx].lastSeen = now
		return
	}
	if len(l.macSlots) < l.maxMACs {
		idx := len(l.macSlots)
		l.macSlots = append(l.macSlots, macSlot{mac: mac, lastSeen: now})
		l.macIndex[mac] = idx
		return
	}
	evict := l.macSlots[l.macHead].mac
	delete(l.macIndex, evict)
	l.macSlots[l.macHead] = macSlot{mac: mac, lastSeen: now}
	l.macIndex[mac] = l.macHead
	l.macHead = (l.macHead + 1) % l.maxMACs
}

func (l *PADILimiter) entries() (macs, lines int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.macSlots), len(l.lines)
}

// subscriberLineKey extracts an access-loop bucket key from PPPoE discovery tags:
// Broadband Forum (enterprise 3561) TR-101 Agent-Circuit-Id (0x01) and/or
// Agent-Remote-Id (0x02), falling back to RFC 2516 Relay-Session-Id (0x0110).
func subscriberLineKey(pkt *Packet) ([sha256.Size]byte, bool) {
	var circuitID, remoteID []byte
	for _, tag := range pkt.Tags {
		if tag.Type != TagVendorSpecific {
			continue
		}
		if len(tag.Value) < 4 {
			continue
		}
		if binary.BigEndian.Uint32(tag.Value[0:4]) != bbfEnterpriseID {
			continue
		}
		sub := tag.Value[4:]
		for len(sub) >= 2 {
			subType := sub[0]
			subLen := int(sub[1])
			if 2+subLen > len(sub) {
				break
			}
			val := sub[2 : 2+subLen]
			switch subType {
			case tr101SubTagCircuitID:
				if len(circuitID) == 0 && len(val) > 0 {
					circuitID = val
				}
			case tr101SubTagRemoteID:
				if len(remoteID) == 0 && len(val) > 0 {
					remoteID = val
				}
			}
			sub = sub[2+subLen:]
		}
	}

	if len(circuitID) > 0 {
		return hashLineKey("tr101\x00", circuitID, remoteID), true
	}
	if len(remoteID) > 0 {
		return hashLineKey("tr101\x00", circuitID, remoteID), true
	}
	if relayID := relayIDFromPacket(pkt); len(relayID) > 0 {
		return hashLineKey("relay\x00", relayID), true
	}
	return [sha256.Size]byte{}, false
}

func hashLineKey(prefix string, fields ...[]byte) [sha256.Size]byte {
	h := sha256.New()
	h.Write([]byte(prefix))
	var lenBuf [2]byte
	for _, field := range fields {
		binary.BigEndian.PutUint16(lenBuf[:], uint16(min(len(field), 0xffff)))
		h.Write(lenBuf[:])
		h.Write(field)
	}
	var out [sha256.Size]byte
	h.Sum(out[:0])
	return out
}
