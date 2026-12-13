// Design: docs/architecture/testing/ci-format.md — BGP Wire Expectations
// Related: checker.go — parseExpectRule and matchRule

package peer

import (
	"bytes"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"strings"
)

// parseEitherHex validates both frames before the peer accepts a connection.
// Otherwise a bad alternative can go unnoticed whenever the other one matches.
func parseEitherHex(pair string) (string, error) {
	first, second, ok := strings.Cut(pair, ",")
	if !ok {
		return "", errors.New("separate two complete frames with one comma")
	}
	for i, frame := range []string{first, second} {
		if len(frame) > 2*bgpExtMsgLen {
			return "", fmt.Errorf("frame %d exceeds the %d-byte BGP length limit", i+1, bgpExtMsgLen)
		}
		raw, err := hex.DecodeString(frame)
		if err != nil {
			return "", fmt.Errorf("write frame %d as continuous hex digits: %w", i+1, err)
		}
		if len(raw) < HeaderLen {
			return "", fmt.Errorf("frame %d needs a complete %d-byte BGP header", i+1, HeaderLen)
		}
		if !bytes.HasPrefix(raw, Marker) {
			return "", fmt.Errorf("start frame %d with the 16-byte BGP marker", i+1)
		}
		length := binary.BigEndian.Uint16(raw[len(Marker):])
		if int(length) != len(raw) {
			return "", fmt.Errorf("frame %d declares %d bytes but contains %d", i+1, length, len(raw))
		}
	}
	if strings.EqualFold(first, second) {
		return "", errors.New("the frames are identical, use hex= for a single frame")
	}
	return "either-hex:" + strings.ToUpper(pair), nil
}
