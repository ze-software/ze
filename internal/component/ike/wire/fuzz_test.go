// Design: docs/architecture/wire/buffer-writer.md -- IKEv2 wire format
// Related: message.go -- Message.ReadFrom

package wire

import (
	"testing"
)

// VALIDATES: no datagram makes the IKE decoders panic, and a payload that decodes writes the length it reports.
// PREVENTS: one IKE_SA_INIT from a stranger ending the dispatcher of a socket.
func FuzzReadMessage(f *testing.F) {
	header := append(make([]byte, 16), 33, 0x20, 34, 8, 0, 0, 0, 0, 0, 0, 0, 36)
	f.Add(append(header, 0, 0, 0, 8, 0, 0, 0, 0))
	f.Add([]byte{0, 0, 0, 8, 1, 1, 4, 0})
	f.Fuzz(func(_ *testing.T, data []byte) {
		var message Message
		_ = message.ReadFrom(data)
		for first := range uint8(64) {
			_, _ = ParsePayloadChain(data, first)
		}
	})
}

func FuzzDecodePayload(f *testing.F) {
	f.Add(uint8(PayloadTypeSA), []byte{0, 0, 0, 20, 1, 1, 0, 1, 0, 0, 0, 12, 1, 0, 0, 12, 0x80, 14, 1, 0})
	f.Add(uint8(PayloadTypeTSi), []byte{1, 0, 0, 0, 7, 0, 0, 16, 0, 0, 0xff, 0xff, 10, 0, 0, 0, 10, 0, 0, 255})
	f.Add(uint8(PayloadTypeCP), []byte{1, 0, 0, 0, 0, 1, 0, 0})
	f.Fuzz(func(t *testing.T, kind uint8, data []byte) {
		payload, err := decodePayload(kind, data)
		if err != nil {
			return
		}
		size := payload.Len()
		if wrote := payload.WriteTo(make([]byte, size), 0); wrote != size {
			t.Errorf("payload %d writes %d octets and reports %d", kind, wrote, size)
		}
	})
}
