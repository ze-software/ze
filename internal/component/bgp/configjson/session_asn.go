// Design: docs/architecture/config/syntax.md -- BGP config JSON traversal helpers
// Overview: traverse.go -- ForEachPeer, whose visits hand over the layers read here
// RFC: standards/rfc/short/rfc7705.md -- the migration AS that keeps a session internal

package configjson

import (
	"errors"
	"fmt"
	"strconv"

	"github.com/ze-software/ze/internal/core/bgp/asn"
)

// errASNZero refuses AS 0, which RFC 7607 reserves.
var errASNZero = errors.New("ASN 0 is reserved (RFC 7607)")

// SessionASN reads session asn <leaf> (remote, local or migration) from the
// first of layers that sets it. A caller passes the peer, then its group, then
// the bgp block, the precedence the engine resolves a peer's config with
// (bgpconfig.ResolveBGPTree).
//
// configured is false when no layer sets it. A dynamic group never sets remote,
// because the AS of a member arrives in its OPEN: a caller MUST read that as
// unknown, never as a number. A value that is no AS number is an error.
func SessionASN(leaf string, layers []map[string]any) (number uint32, configured bool, err error) {
	for _, layer := range layers {
		session, _ := layer["session"].(map[string]any) // no session container: next layer
		asnMap, _ := session["asn"].(map[string]any)
		value, present := asnMap[leaf]
		if !present {
			continue
		}
		number, err = ParseASN(value)
		if err != nil {
			return 0, false, fmt.Errorf("session asn %s: %w", leaf, err)
		}
		return number, true, nil
	}
	return 0, false, nil
}

// ParseASN reads one AS number as a config section delivers it: a string or a
// JSON number, in any RFC 5396 notation the config accepts (asn.Parse). AS 0 is
// refused.
func ParseASN(v any) (uint32, error) {
	var text string
	switch value := v.(type) {
	case string:
		text = value
	case float64:
		text = strconv.FormatFloat(value, 'f', -1, 64)
	default:
		return 0, fmt.Errorf("ASN %v is not a number", v)
	}
	number, err := asn.Parse(text)
	if err != nil {
		return 0, fmt.Errorf("ASN %q: %w", text, err)
	}
	if number == 0 {
		return 0, errASNZero
	}
	return number, nil
}
