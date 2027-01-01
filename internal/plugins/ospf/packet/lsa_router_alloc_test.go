// Design: docs/architecture/ospf/ospf-2-wire.md -- Router-LSA body codec
// Related: lsa_router.go -- DecodeRouterLSA

package packet

import "testing"

// VALIDATES: a Router-LSA that claims 65,535 links and holds none reserves no room
// for them.
// PREVENTS: a 4-octet body costing a megabyte of memory.
func TestARouterLSAReservesOnlyWhatItsBodyCanHold(t *testing.T) {
	body := []byte{0, 0, 0xff, 0xff}
	cost := testing.Benchmark(func(b *testing.B) {
		b.ReportAllocs()
		for b.Loop() {
			if _, err := DecodeRouterLSA(body); err == nil {
				b.Fatal("a truncated body decoded")
			}
		}
	})
	if got := cost.AllocedBytesPerOp(); got > 256 {
		t.Errorf("the decode of a 4-octet body allocates %d bytes", got)
	}
}
