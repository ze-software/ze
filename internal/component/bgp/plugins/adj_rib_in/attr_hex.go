// Design: docs/architecture/plugin/rib-storage-design.md -- what attr-hex shows of a stored route
// RFC: standards/rfc/short/rfc4271.md -- Section 4.3, the path attribute section
// Overview: rib_commands.go -- the route rows and the revalidate answer
// Related: rib_validation_config.go -- the snapshot a validator gets
// Related: compact_attributes.go -- splitBaseAttributes, which takes NEXT_HOP out

package adj_rib_in

import (
	"encoding/hex"

	"github.com/ze-software/ze/internal/core/bgp/attribute"
)

// attrHexWriter makes the attr-hex of stored routes: the attributes their source
// sent, without MP_REACH_NLRI and MP_UNREACH_NLRI. Everything that gives out
// attr-hex MUST take it from here, because the octets the store holds can lack
// the NEXT_HOP that the source sent.
//
// The zero value is ready. NOT safe for concurrent use: one walk owns one, and its
// routes share the buffer.
type attrHexWriter struct {
	buf []byte
}

// text returns the attr-hex of a route. attributes and nextHop are what the store
// holds of it (storedRoute.octets), and are only read. leftOut is the fact
// nextHopLeftOut of its UPDATE: without it the source sent no NEXT_HOP for this
// route, or the store kept it, and attributes is already the answer.
func (w *attrHexWriter) text(attributes, nextHop []byte, leftOut bool) string {
	if !leftOut {
		return hex.EncodeToString(attributes)
	}
	size := len(attributes) + attribute.NextHopAttributeOctets
	if len(w.buf) < size {
		w.buf = make([]byte, max(size, 4096))
	}
	n := attribute.WriteWithNextHop(w.buf, 0, attributes, [4]byte(nextHop))
	return hex.EncodeToString(w.buf[:n])
}
