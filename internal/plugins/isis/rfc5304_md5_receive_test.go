// Design: docs/architecture/isis/isis-10-auth.md
// Related: server.go, auth_wiring.go -- dispatcher delivery after authentication

package isis

import (
	"testing"

	"github.com/ze-software/ze/internal/plugins/isis/packet"
	"github.com/ze-software/ze/internal/plugins/isis/transport"
)

// The isolated dispatcher has one recording handler and no live interface.
const rfc5304RecordingInterface = -1

func rfc5304LSPDeliveries(t *testing.T, key packet.Key) func([]byte) int {
	t.Helper()
	e := newEngine(transport.New(nil))
	t.Cleanup(e.cancel)
	e.setKeyStore(Config{
		Level1AuthKeyChain: "area",
		KeyChains: []KeyChainConfig{{
			Name: "area",
			Keys: []KeyConfig{{KeyID: 1, Algorithm: "hmac-md5", Secret: string(key.Secret)}},
		}},
	})
	d := newDispatcher()
	d.setVerify(e.verifyFrame)
	delivered := 0
	d.register(packet.PDUTypeL1LSP, func(transport.RawFrame) { delivered++ })
	return func(pdu []byte) int {
		d.dispatch(transport.RawFrame{IfIndex: rfc5304RecordingInterface, PDU: pdu})
		return delivered
	}
}

// RFC requirement: RFC5304-2-6 negative -- an LSP with an incorrect HMAC-MD5
// authentication value must be discarded before the LSP handler sees it.
func TestRFC5304IncorrectMD5ValueDiscardedAtReceive(t *testing.T) {
	key := packet.Key{Algorithm: packet.AuthAlgoHMACMD5, Secret: []byte("current-area")}
	deliveries := rfc5304LSPDeliveries(t, key)
	lsp := authTestLSP(levelOne)
	if got := deliveries(scopeSign(t, lsp, key)); got != 1 {
		t.Fatalf("correctly authenticated LSP delivered %d times, want 1", got)
	}
	other := packet.Key{Algorithm: packet.AuthAlgoHMACMD5, Secret: []byte("other-area")}
	if got := deliveries(scopeSign(t, lsp, other)); got != 1 {
		t.Fatalf("LSP carrying an incorrect HMAC-MD5 value reached its handler: %d deliveries, want 1", got)
	}
}

// RFC requirement: RFC5304-2-8 negative -- with HMAC-MD5 configured, a purge
// without an authentication TLV must never reach the LSP handler.
func TestRFC5304UnsignedPurgeDiscardedAtReceive(t *testing.T) {
	key := packet.Key{Algorithm: packet.AuthAlgoHMACMD5, Secret: []byte("current-area")}
	deliveries := rfc5304LSPDeliveries(t, key)
	pdu, err := packet.DecodePDU(authTestLSP(levelOne))
	if err != nil {
		t.Fatalf("decode source LSP: %v", err)
	}
	defer pdu.Release()
	purge := packet.StripPurgeBody(pdu.LSP)
	buf := make([]byte, purge.EncodedLen())
	unsigned := buf[:purge.WriteTo(buf, 0)]
	if got := deliveries(scopeSign(t, unsigned, key)); got != 1 {
		t.Fatalf("authenticated purge delivered %d times, want 1", got)
	}
	if got := deliveries(unsigned); got != 1 {
		t.Fatalf("purge without an authentication TLV reached its handler: %d deliveries, want 1", got)
	}
}
