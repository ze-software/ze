// Design: docs/architecture/isis/isis-10-auth.md -- a Hello that cannot be signed.
// Related: circuit.go -- signHello

package circuit

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/ze-software/ze/internal/plugins/isis/adjacency"
	"github.com/ze-software/ze/internal/plugins/isis/packet"
)

// TestHelloTheSignerRefusesIsNotSent installs a signer that refuses, then one that
// signs.
//
// VALIDATES: SendHello reports ErrHelloNotSigned and sends no IIH, and the next
// Hello goes out once the signer signs.
// PREVENTS: an IIH sent unsigned, and a refusal nobody hears about.
func TestHelloTheSignerRefusesIsNotSent(t *testing.T) {
	for name, build := range map[string]func(*testing.T, Sender) *Circuit{"lan": lanCircuit, "p2p": p2pCircuit} {
		t.Run(name, func(t *testing.T) {
			s := &fakeSender{mtu: 1500}
			c := build(t, s)
			iihs := func() int {
				n := 0
				for _, sent := range s.sent {
					if sent.pdu[0] != packet.ESISProtocolDiscriminator {
						n++
					}
				}
				return n
			}
			c.SetSigner(func(adjacency.Level, []byte) []byte { return nil }, nil)
			require.ErrorIs(t, c.SendHello(adjacency.Level1), ErrHelloNotSigned)
			assert.Zero(t, iihs())

			c.SetSigner(func(_ adjacency.Level, pdu []byte) []byte { return pdu }, nil)
			require.NoError(t, c.SendHello(adjacency.Level1))
			assert.Equal(t, 1, iihs())
		})
	}
}
